//go:build !windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func lockFileExclusive(f *os.File, nonBlocking bool) error {
	flags := syscall.LOCK_EX
	if nonBlocking {
		flags |= syscall.LOCK_NB
	}
	err := syscall.Flock(int(f.Fd()), flags)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EINTR) {
		return fmt.Errorf("%w: %v", errLockBusy, err)
	}
	return err
}

func unlockFile(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}

// lockFolder keeps every other arcadery that asks out of a project's roadmap. On Unix it locks
// the folder itself: the file is replaced, and an agent's sandbox may allow no other place.
func lockFolder(folder string) (unlock func(), err error) {
	f, err := os.Open(folder)
	if err != nil {
		return nil, err
	}
	for began := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		err = lockFileExclusive(f, true)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, errLockBusy) || time.Since(began) > 30*time.Second {
			f.Close()
			return nil, fmt.Errorf("another arcadery has roadmap.json: %w", err)
		}
	}
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func terminateProcess(pid int) error {
	return syscall.Kill(pid, syscall.SIGTERM)
}

// stopRunner asks a runner to stop: its signal handler takes the signal.
func stopRunner(r *run) error { return terminateProcess(r.Pid) }

func terminateProcessGroup(pid int) {
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	_ = syscall.Kill(pid, syscall.SIGTERM)
}

func stopProcess(p *os.Process) error {
	return p.Signal(syscall.SIGTERM)
}

func setProcessGroup(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
}

func setDetached(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func termSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}
}

func renewExec(self string, args, env []string) {
	_ = syscall.Exec(self, args, env) // comes back only if it fails
}

func resetTerminal() {
	// What a full-screen program may leave behind: its screen, mouse and paste modes.
	fmt.Print("\x1b[?1049l\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?2004l\x1b[<u\x1b[?25h\x1b[0m\x1b[2J\x1b[H")
	if stty, err := exec.LookPath("stty"); err == nil {
		sane := exec.Command(stty, "sane")
		sane.Stdin = os.Stdin
		_ = sane.Run()
	}
}

// kidsOf names a process's children. -a: without it pgrep leaves out its own ancestors, and Pan
// runs the restart himself, so his agent is one.
func kidsOf(pid int) []string {
	pgrep, err := exec.LookPath("pgrep")
	if err != nil {
		return nil
	}
	out, _ := exec.Command(pgrep, "-a", "-P", strconv.Itoa(pid)).Output()
	return strings.Fields(string(out))
}

var psPath = "/bin/ps"

// beganAt says when a process started, the same way whoever asks.
func beganAt(pid int) string {
	out, err := bounded(context.Background(), 5*time.Second, []string{"LC_ALL=C", "TZ=UTC"}, psPath, "-o", "lstart=", "-p", strconv.Itoa(pid))
	if err != nil {
		return ""
	}
	return strings.Join(strings.Fields(string(out)), " ")
}

func processStarted(pid int) time.Time {
	if pid <= 0 {
		return time.Time{}
	}
	cmd := exec.Command(psPath, "-p", strconv.Itoa(pid), "-o", "lstart=")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return time.Time{}
	}
	return parseStarted(string(out))
}

func shellCommandContext(ctx context.Context, cmd string) *exec.Cmd {
	return exec.CommandContext(ctx, "/bin/sh", "-c", cmd)
}

func userLoginShell() string {
	if shell := os.Getenv("SHELL"); shell != "" {
		return shell
	}
	return "/bin/zsh"
}

func loginShellHasCommand(name string) bool {
	return exec.Command(userLoginShell(), "-lic", "command -v "+name).Run() == nil
}

func loginShellExecCmd(ctx context.Context, script string) *exec.Cmd {
	return exec.CommandContext(ctx, userLoginShell(), "-lic", script)
}

func grokCmd(ctx context.Context, args ...string) *exec.Cmd {
	if path, err := exec.LookPath("grok"); err == nil {
		return exec.CommandContext(ctx, path, args...)
	}
	return loginShellExecCmd(ctx, "exec grok "+strings.Join(args, " "))
}

func panStartCmd(dir, exe string) *exec.Cmd {
	// Through the login shell, for the PATH the person's own terminals have.
	return exec.Command("hc", "run", "--bg", "--no-parent", "--no-notify", "--name", "pan", "--cwd", dir, "--",
		userLoginShell(), "-lic", `exec "$@"`, "pan", exe, "pan-run")
}

func opencodeHelloCmd(sessionID, hello string) *exec.Cmd {
	return exec.Command("/bin/sh", "-c", opencodeHelloScript(sessionID, hello))
}

func sysOpenURL(rawURL string) error {
	if runtime.GOOS == "darwin" {
		openBin, err := exec.LookPath("open")
		if err != nil {
			return err
		}
		return exec.Command(openBin, rawURL).Start()
	}
	xdg, err := exec.LookPath("xdg-open")
	if err != nil {
		return err
	}
	return exec.Command(xdg, rawURL).Start()
}

func sysOpenApp(app string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("opening app %q is not supported on %s", app, runtime.GOOS)
	}
	openBin, err := exec.LookPath("open")
	if err != nil {
		return err
	}
	return exec.Command(openBin, "-a", app).Start()
}

func orcaRunning() bool {
	pgrep, err := exec.LookPath("pgrep")
	if err != nil {
		return false
	}
	return exec.Command(pgrep, "-x", "Orca").Run() == nil
}

func sqlite3Path() string {
	p, err := exec.LookPath("sqlite3")
	if err != nil {
		return ""
	}
	return p
}

func previewTempBase() string {
	return cleanPath("/tmp")
}

func isTransientFileErr(err error) bool {
	return errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EINTR) || errors.Is(err, syscall.EBUSY)
}

func renameReplace(tmp, dst string) error {
	return os.Rename(tmp, dst)
}
