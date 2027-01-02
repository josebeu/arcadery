//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32DLL      = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = kernel32DLL.NewProc("LockFileEx")
	procUnlockFileEx = kernel32DLL.NewProc("UnlockFileEx")
)

const (
	winLockfileFailImmediately = 0x00000001
	winLockfileExclusiveLock   = 0x00000002
	winErrorLockViolation      = syscall.Errno(33)
	winErrorAccessDenied       = syscall.Errno(5)
	winProcessQueryLimitedInfo = 0x1000
	winProcessTerminate        = 0x0001
	winStillActive             = 259
	winCreateNewProcessGroup   = 0x00000200
	winDetachedProcess         = 0x00000008
	winTH32CSSnapProcess       = 0x00000002
)

func lockFileExclusive(f *os.File, nonBlocking bool) error {
	flags := uint32(winLockfileExclusiveLock)
	if nonBlocking {
		flags |= winLockfileFailImmediately
	}
	var ov syscall.Overlapped
	r1, _, e1 := procLockFileEx.Call(
		uintptr(f.Fd()),
		uintptr(flags),
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&ov)),
	)
	if r1 == 0 {
		if e1 == winErrorLockViolation {
			return fmt.Errorf("%w: %v", errLockBusy, e1)
		}
		return e1
	}
	return nil
}

func unlockFile(f *os.File) error {
	var ov syscall.Overlapped
	r1, _, e1 := procUnlockFileEx.Call(
		uintptr(f.Fd()),
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&ov)),
	)
	if r1 == 0 {
		return e1
	}
	return nil
}

// lockFolder locks a dedicated regular file under cacheDir()/locks/ on Windows because
// LockFileEx cannot lock directory handles and the lock file must not dirty project repos.
func lockFolder(folder string) (unlock func(), err error) {
	lockDir := filepath.Join(cacheDir(), "locks")
	if err := os.MkdirAll(lockDir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(lockDir, folderKey(folderID(folder))+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for began := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		err = lockFileExclusive(f, true)
		if err == nil {
			return func() {
				_ = unlockFile(f)
				_ = f.Close()
			}, nil
		}
		if !errors.Is(err, errLockBusy) || time.Since(began) > 30*time.Second {
			_ = f.Close()
			return nil, fmt.Errorf("another arcadery has roadmap.json: %w", err)
		}
	}
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := syscall.OpenProcess(winProcessQueryLimitedInfo, false, uint32(pid))
	if err != nil {
		return err == winErrorAccessDenied
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == winStillActive
}

func terminateProcess(pid int) error {
	if pid <= 0 {
		return errors.New("invalid pid")
	}
	h, err := syscall.OpenProcess(winProcessTerminate, false, uint32(pid))
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(h)
	return syscall.TerminateProcess(h, 1)
}

// stopRunner asks a runner to stop: Windows delivers no signal to it, so the request beside its
// run file is what it watches for (watchStopRequest), and the process is never killed.
func stopRunner(r *run) error { return writeStopRequest(r.stopPath(), r.Pid, r.Began) }

func terminateProcessGroup(pid int) {
	for _, k := range kidsOf(pid) {
		if n, err := strconv.Atoi(k); err == nil {
			_ = terminateProcess(n)
		}
	}
	_ = terminateProcess(pid)
}

func stopProcess(p *os.Process) error {
	return p.Kill()
}

func setProcessGroup(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: winCreateNewProcessGroup}
	c.Cancel = func() error {
		if c.Process != nil {
			return c.Process.Kill()
		}
		return nil
	}
}

func setDetached(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: winCreateNewProcessGroup | winDetachedProcess}
}

func termSignals() []os.Signal {
	return []os.Signal{os.Interrupt}
}

func renewExec(self string, args, env []string) {
	c := exec.Command(self, args[1:]...)
	c.Env = env
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err == nil {
		os.Exit(0)
	}
}

func resetTerminal() {
	fmt.Print("\x1b[?1049l\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?2004l\x1b[<u\x1b[?25h\x1b[0m\x1b[2J\x1b[H")
}

func kidsOf(pid int) []string {
	if pid <= 0 {
		return nil
	}
	snap, err := syscall.CreateToolhelp32Snapshot(winTH32CSSnapProcess, 0)
	if err != nil {
		return nil
	}
	defer syscall.CloseHandle(snap)
	var pe syscall.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := syscall.Process32First(snap, &pe); err != nil {
		return nil
	}
	var kids []string
	for {
		if int(pe.ParentProcessID) == pid {
			kids = append(kids, strconv.Itoa(int(pe.ProcessID)))
		}
		if err := syscall.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return kids
}

func processStarted(pid int) time.Time {
	if pid <= 0 {
		return time.Time{}
	}
	h, err := syscall.OpenProcess(winProcessQueryLimitedInfo, false, uint32(pid))
	if err != nil {
		return time.Time{}
	}
	defer syscall.CloseHandle(h)
	var creation, exit, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(h, &creation, &exit, &kernel, &user); err != nil {
		return time.Time{}
	}
	return time.Unix(0, creation.Nanoseconds())
}

func beganAt(pid int) string {
	t := processStarted(pid)
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("Mon Jan 2 15:04:05 2006")
}

func shellCommandContext(ctx context.Context, cmd string) *exec.Cmd {
	return exec.CommandContext(ctx, "cmd", "/c", cmd)
}

func loginShellHasCommand(name string) bool {
	return false
}

func loginShellExecCmd(ctx context.Context, script string) *exec.Cmd {
	return exec.CommandContext(ctx, "cmd", "/c", script)
}

func grokCmd(ctx context.Context, args ...string) *exec.Cmd {
	if path, err := exec.LookPath("grok"); err == nil {
		return exec.CommandContext(ctx, path, args...)
	}
	return exec.CommandContext(ctx, "grok", args...)
}

func panStartCmd(dir, exe string) *exec.Cmd {
	return exec.Command("hc", "run", "--bg", "--no-parent", "--no-notify", "--name", "pan", "--cwd", dir, "--", exe, "pan-run")
}

func opencodeHelloCmd(sessionID, hello string) *exec.Cmd {
	return exec.Command("opencode", "run", "--agent", "arcadery", "-s", sessionID, hello)
}

func sysOpenURL(rawURL string) error {
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL).Start()
}

func sysOpenApp(app string) error {
	return fmt.Errorf("opening app %q is not supported on windows", app)
}

func orcaRunning() bool {
	return false
}

func sqlite3Path() string {
	p, err := exec.LookPath("sqlite3")
	if err != nil {
		return ""
	}
	return p
}

func previewTempBase() string {
	return os.TempDir()
}

const winErrorSharingViolation = syscall.Errno(32)

func isTransientFileErr(err error) bool {
	return errors.Is(err, winErrorSharingViolation) || errors.Is(err, winErrorAccessDenied) || errors.Is(err, winErrorLockViolation)
}

func renameReplace(tmp, dst string) error {
	var err error
	for i := 0; i < 20; i++ {
		err = os.Rename(tmp, dst)
		if err == nil || !isTransientFileErr(err) {
			return err
		}
		time.Sleep(20 * time.Millisecond)
	}
	return err
}
