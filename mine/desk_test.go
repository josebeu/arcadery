package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestHelperProcess serves as a cross-platform child process for tests (sleep, output, hc shims).
func TestHelperProcess(t *testing.T) {
	mode := os.Getenv("ARCADERY_TEST_HELPER")
	if mode == "" {
		return
	}
	var args []string
	for i, a := range os.Args {
		if a == "--" {
			args = os.Args[i+1:]
			break
		}
	}
	runHelperMode(mode, args)
}

// init runs a stand-in made by writeStandIn on Windows: a copy of this program named for the command it stands in
// for, with its variables in a file beside it. It plays the mode and exits before any test starts.
func init() {
	self, err := os.Executable()
	if err != nil {
		return
	}
	raw, err := os.ReadFile(self + ".env")
	if err != nil {
		return
	}
	for _, kv := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			os.Setenv(k, v)
		}
	}
	runHelperMode(os.Getenv("ARCADERY_TEST_HELPER"), os.Args[1:])
}

// runHelperMode plays the program of mode with args, and exits.
func runHelperMode(mode string, args []string) {
	switch mode {
	case "sleep":
		time.Sleep(60 * time.Second)
		os.Exit(0)
	case "out-err":
		fmt.Fprintln(os.Stdout, "out")
		fmt.Fprintln(os.Stderr, "err")
		os.Exit(0)
	case "held-hc":
		started := os.Getenv("ARCADERY_HELPER_STARTED")
		release := os.Getenv("ARCADERY_HELPER_RELEASE")
		_ = os.WriteFile(started, []byte(strings.Join(args, " ")+"\n"), 0o644)
		for {
			if _, err := os.Stat(release); err == nil {
				os.Exit(0)
			}
			time.Sleep(25 * time.Millisecond)
		}
	case "instant-ok":
		os.Exit(0)
	case "instant-fail":
		fmt.Fprintln(os.Stderr, os.Getenv("ARCADERY_HELPER_STDERR"))
		os.Exit(1)
	case "find-hc":
		// Stands in for hc in TestFind: t1 and t2 hold the reference abc; any other call fails with what the says file holds.
		key := args
		if len(key) > 2 { // matched on the first two words, as the shell stand-in was
			key = key[:2]
		}
		switch strings.Join(key, " ") {
		case "ls --json":
			fmt.Fprintln(os.Stdout, "{\"terminals\":[{\"address\":\"t1\"},{\"address\":\"t2\"},{\"address\":\"t3\"}]}")
		case "get t1": // its agent ended
			fmt.Fprintln(os.Stdout, "{\"state\":\"live\",\"pid\":1,\"reported\":true,\"foreground\":{\"pid\":1},\"argv\":[\"zsh\",\"(ref abc)\"]}")
		case "get t2":
			fmt.Fprintln(os.Stdout, "{\"state\":\"live\",\"argv\":[\"zsh\",\"(ref abc)\"]}")
		default:
			said, _ := os.ReadFile(os.Getenv("ARCADERY_FIND_SAYS"))
			fmt.Fprintf(os.Stdout, "{\"error\":\"%s\"}\n", strings.TrimSpace(string(said)))
			os.Exit(3)
		}
		os.Exit(0)
	case "spaces-app":
		// Stands in for herdr-app in TestStopEndsALivingRunner: one space on the folder given, with the shepherd in tab t9.
		spaces, _ := json.Marshal(map[string]any{"spaces": []any{map[string]any{
			"id": "space", "folder": os.Getenv("ARCADERY_SPACES_FOLDER"), "machine": nil,
			"tabs": []any{map[string]any{"name": "Orchestrator", "terminals": []any{map[string]any{"terminal": "t9", "app": "claude-code"}}}},
		}}})
		fmt.Fprintln(os.Stdout, string(spaces))
		os.Exit(0)
	case "append-hc":
		// Stands in for hc in TestStopEndsALivingRunner: each call's words go on a line of the file it is given.
		f, err := os.OpenFile(os.Getenv("ARCADERY_SENT_FILE"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Fprintln(f, strings.Join(args, " "))
		f.Close()
		fmt.Fprintln(os.Stdout, "{}")
		os.Exit(0)
	case "record-hc":
		line := os.Getenv("HC_TERMINAL_ID") + "|" + strings.Join(args, " ") + "\n"
		_ = os.WriteFile(filepath.Join(os.Getenv("HOME"), "sent"), []byte(line), 0o644)
		os.Exit(0)
	default:
		fmt.Fprintf(os.Stderr, "unknown ARCADERY_TEST_HELPER mode: %s\n", mode)
		os.Exit(2)
	}
}

// writeStandIn puts a stand-in for the command name in dir. On Windows it is a copy of this program, not a batch
// file: cmd.exe takes a batch file's command line only up to its first line break, and a prompt has several.
func writeStandIn(t *testing.T, dir, name, mode string, extraEnv ...string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		writeShim(t, dir, name, mode, extraEnv...)
		return
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, name+".exe")
	if err := os.WriteFile(exe, raw, 0o755); err != nil {
		t.Fatal(err)
	}
	env := append([]string{"ARCADERY_TEST_HELPER=" + mode}, extraEnv...)
	writeFile(t, exe+".env", strings.Join(env, "\n")+"\n")
}

func helperSleepCmd(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
	cmd.Env = append(os.Environ(), "ARCADERY_TEST_HELPER=sleep")
	return cmd
}

func helperExitOKCmd(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
	cmd.Env = append(os.Environ(), "ARCADERY_TEST_HELPER=instant-ok")
	return cmd
}

func sqlite3Bin(t *testing.T) string {
	t.Helper()
	if p, err := exec.LookPath("sqlite3"); err == nil {
		return p
	}
	if _, err := os.Stat("/usr/bin/sqlite3"); err == nil {
		return "/usr/bin/sqlite3"
	}
	t.Skip("sqlite3 CLI not available on this host")
	return ""
}

// writeShim puts a stand-in for the command name in dir: this test binary in helper mode, with the
// variables set. It is a batch file on Windows and a shell script elsewhere, so tests that use it run on both.
func writeShim(t *testing.T, dir, name, mode string, extraEnv ...string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		var b strings.Builder
		b.WriteString("@echo off\r\n")
		b.WriteString("set \"ARCADERY_TEST_HELPER=" + mode + "\"\r\n")
		for _, kv := range extraEnv {
			b.WriteString("set \"" + kv + "\"\r\n")
		}
		// Quoted: outside quotes cmd reads ^ as an escape and drops it, so the pattern must be quoted.
		b.WriteString("\"" + os.Args[0] + "\" \"-test.run=^TestHelperProcess$\" -- %*\r\n")
		writeFile(t, filepath.Join(dir, name+".cmd"), b.String())
		return
	}
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("export ARCADERY_TEST_HELPER=" + shellQuote(mode) + "\n")
	for _, kv := range extraEnv {
		k, v, ok := strings.Cut(kv, "=")
		if ok {
			b.WriteString("export " + k + "=" + shellQuote(v) + "\n")
		}
	}
	b.WriteString("exec " + shellQuote(os.Args[0]) + " -test.run=^TestHelperProcess$ -- \"$@\"\n")
	p := filepath.Join(dir, name)
	writeFile(t, p, b.String())
	if err := os.Chmod(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeHCShim(t *testing.T, dir, mode string, extraEnv ...string) {
	t.Helper()
	writeShim(t, dir, "hc", mode, extraEnv...)
}

// program puts a shell script first in the PATH, in place of the real one.
func program(t *testing.T, dir, name, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell shim test requires Unix")
	}
	writeFile(t, filepath.Join(dir, name), "#!/bin/sh\n"+script+"\n")
	if err := os.Chmod(filepath.Join(dir, name), 0o755); err != nil {
		t.Fatal(err)
	}
	sep := string(os.PathListSeparator)
	if !strings.HasPrefix(os.Getenv("PATH"), dir+sep) {
		t.Setenv("PATH", dir+sep+os.Getenv("PATH"))
	}
}

func quick(t *testing.T, what string, do func()) {
	t.Helper()
	began := time.Now()
	do()
	if d := time.Since(began); d > 8*time.Second {
		t.Errorf("%s held the runner up for %s", what, d)
	}
}

func TestFind(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "says"), "not_found")
	writeShim(t, dir, "hc", "find-hc", "ARCADERY_FIND_SAYS="+filepath.Join(dir, "says"))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	d := theDesk{context.Background()}
	for ref, want := range map[string]string{"abc": "t2", "xyz": "", "": ""} {
		if got, err := d.find(ref); got != want || err != nil {
			t.Errorf("%q is in %q (%v), want %q", ref, got, err, want)
		}
	}
	writeFile(t, filepath.Join(dir, "says"), "busy")
	if _, err := d.find("xyz"); err == nil {
		t.Error("takes a terminal it couldn't read for another one")
	}
	if got, _ := d.find("abc"); got != "t2" {
		t.Errorf("%q", got)
	}
}

// The real runner in a process of its own, with stand-ins for hc and herdr-app.
func TestHelperIsARunner(t *testing.T) {
	folder := os.Getenv("RUN_FOLDER")
	if folder == "" {
		t.Skip("only as a child of another test")
	}
	if err := workflowRun([]string{"1.1.0", "--folder", folder}); err != nil {
		t.Fatal(err)
	}
}

func TestStopEndsALivingRunner(t *testing.T) {
	s := newStand(t)
	bin := filepath.Join(s.home, "bin")
	writeStandIn(t, bin, "herdr-app", "spaces-app", "ARCADERY_SPACES_FOLDER="+s.folder)
	writeStandIn(t, bin, "hc", "append-hc", "ARCADERY_SENT_FILE="+filepath.Join(s.home, "sent"))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	c := exec.Command(os.Args[0], "-test.run=^TestHelperIsARunner$", "-test.v")
	c.Env = append(os.Environ(), "RUN_FOLDER="+s.folder)
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer c.Process.Kill()
	lines := bufio.NewScanner(out)
	for lines.Scan() && !strings.Contains(lines.Text(), "Asking the shepherd") {
	}
	for i := 0; i < 100; i++ {
		if r := runOf(s.folder, "1.1.0"); r != nil && r.Asked != nil && r.Asked.Sent {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := roadmap([]string{"stage", "1.1.0", "build", "--folder", s.folder}); err == nil {
		t.Error("someone else moved the stage while it lives")
	}
	said, over := "", make(chan bool)
	go func() { // as the shell in its tab does
		for lines.Scan() {
			said += lines.Text() + "\n"
		}
		c.Wait()
		close(over)
	}()
	if err := workflowStop(s.folder, "1.1.0"); err != nil {
		t.Fatal(err)
	}
	<-over
	r := runOf(s.folder, "1.1.0")
	if r.alive() || r.State != "stopped" || !r.standing(placeOf(s.version())).Continue || !strings.Contains(said, "Stopped.") {
		t.Errorf("%+v\n%s", r, said)
	}
	if sent := readFile(t, filepath.Join(s.home, "sent")); strings.Count(sent, "sanity check") != 1 {
		t.Errorf("the shepherd was asked %d times; hc received:\n%s", strings.Count(sent, "sanity check"), sent)
	}
	writeFile(t, filepath.Join(s.home, ".claude", "projects", "p", "lead.jsonl"), claudeTalk("lead", "claude-sonnet-5-5", time.Now(), "hello", "hi"))
	if err := roadmap([]string{"stage", "1.1.0", "build", "--way", "flock", "--session", "lead", "--folder", s.folder}); err != nil {
		t.Errorf("still refused once it is gone: %v", err)
	}
}

// Two projects can have the same name, and a run file can be damaged: neither is lost.
func TestRunFilesAreNotOverwritten(t *testing.T) {
	setHome(t, t.TempDir())
	path := filepath.Join(runsDir(), "toy-1.1.0.json")
	writeFile(t, path, `{"folder": "/a/toy", "vers`)
	for _, folder := range []string{"/a/toy", "/b/toy"} {
		if err := (&run{Folder: folder, Version: "1.1.0", State: "running"}).save(); err != nil {
			t.Fatal(err)
		}
	}
	if readFile(t, path) != `{"folder": "/a/toy", "vers` {
		t.Error("the unreadable file is gone")
	}
	if runOf("/a/toy", "1.1.0") == nil || runOf("/b/toy", "1.1.0") == nil || len(allRuns()) != 2 {
		t.Errorf("%d runs", len(allRuns()))
	}
}

// The Roadmap knows a project by the folder its space has, which may be a link.
func TestStatusThroughALink(t *testing.T) {
	s := newStand(t)
	link := filepath.Join(s.home, "link")
	if err := os.Symlink(s.folder, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink privilege unavailable on Windows: %v", err)
		}
		t.Fatal(err)
	}
	if err := (&run{Folder: s.folder, Version: "1.1.0", State: "stopped"}).save(); err != nil {
		t.Fatal(err)
	}
	for want, folders := range map[string][]string{
		fmt.Sprint([]string{link}):           {link, s.home},
		fmt.Sprint([]string{link, s.folder}): {link, s.folder},
		fmt.Sprint([]string{s.folder}):       nil,
	} {
		var b strings.Builder
		if err := workflowStatus(folders, &b); err != nil {
			t.Fatal(err)
		}
		var list []standing
		json.Unmarshal([]byte(b.String()), &list)
		got := []string{}
		for _, x := range list {
			got = append(got, x.Folder)
		}
		if fmt.Sprint(got) != want {
			t.Errorf("asked for %v: %v", folders, got)
		}
	}
}

// It may already have been waiting for that very thing.
func TestHowARunEndedIsSaved(t *testing.T) {
	s := newStand(t)
	w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, stopped: func() bool { return false },
		r: &run{Folder: s.folder, Version: "1.1.0", State: "running", Waiting: "look in its tab"}}
	if err := w.r.save(); err != nil {
		t.Fatal(err)
	}
	if err := w.finish(ended("look in its tab")); err == nil {
		t.Error("no reason")
	}
	if x := runOf(s.folder, "1.1.0"); x.State != "ended" {
		t.Errorf("state %q", x.State)
	}
}

// JCK-083: a long non-dialog footer (>12 non-empty lines) below an active input box is not a dialog.
func TestDialogIgnoresLongFooter(t *testing.T) {
	if line, folder := dialog(screenOf(t, "long-footer")); line != "" || folder != "" {
		t.Fatalf("long-footer: got (%q, %q), want no dialog", line, folder)
	}
}

// startLivingRunner starts the real runner in a process of its own, as TestStopEndsALivingRunner
// does, and waits until it has asked the shepherd. beforeStart, when set, runs before it starts.
func startLivingRunner(t *testing.T, beforeStart func(s *stand)) (*stand, *exec.Cmd, *bufio.Scanner) {
	t.Helper()
	s := newStand(t)
	bin := filepath.Join(s.home, "bin")
	writeStandIn(t, bin, "herdr-app", "spaces-app", "ARCADERY_SPACES_FOLDER="+s.folder)
	writeStandIn(t, bin, "hc", "append-hc", "ARCADERY_SENT_FILE="+filepath.Join(s.home, "sent"))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if beforeStart != nil {
		beforeStart(s)
	}
	c := exec.Command(os.Args[0], "-test.run=^TestHelperIsARunner$", "-test.v")
	c.Env = append(os.Environ(), "RUN_FOLDER="+s.folder)
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Process.Kill() })
	lines := bufio.NewScanner(out)
	for lines.Scan() && !strings.Contains(lines.Text(), "Asking the shepherd") {
	}
	for i := 0; i < 100; i++ {
		if r := runOf(s.folder, "1.1.0"); r != nil && r.Asked != nil && r.Asked.Sent {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	return s, c, lines
}

// drain reads what the runner prints and reaps it once it has ended, so it isn't left a zombie
// that still looks alive: the text comes on the channel then.
func drain(c *exec.Cmd, lines *bufio.Scanner) <-chan string {
	said := make(chan string, 1)
	go func() {
		text := ""
		for lines.Scan() {
			text += lines.Text() + "\n"
		}
		c.Wait()
		said <- text
	}()
	return said
}

// untilEnds waits for what drain reads, and fails the test if the runner takes too long to end.
func untilEnds(t *testing.T, said <-chan string) string {
	t.Helper()
	select {
	case text := <-said:
		return text
	case <-time.After(30 * time.Second):
		t.Fatal("the runner didn't end")
	}
	return ""
}

// A stop request beside the run file ends the living runner as a signal does, on every system.
func TestStopRequestEndsALivingRunner(t *testing.T) {
	s, c, lines := startLivingRunner(t, nil)
	r := runOf(s.folder, "1.1.0")
	if r == nil || !r.alive() {
		t.Fatal("no living runner to stop")
	}
	reaped := drain(c, lines)
	if err := writeStopRequest(r.stopPath(), r.Pid, r.Began); err != nil {
		t.Fatal(err)
	}
	said := untilEnds(t, reaped)
	r = runOf(s.folder, "1.1.0")
	if r == nil || r.alive() || r.State != "stopped" || !strings.Contains(said, "Stopped.") {
		t.Errorf("%+v\n%s", r, said)
	}
	if _, err := os.Stat(r.stopPath()); !os.IsNotExist(err) {
		t.Errorf("the stop request was left behind: %v", err)
	}
}

// A request for another process does nothing to the runner: the next runner clears it at its start,
// and a request for another process written while it runs is still ignored.
func TestStopRequestForAnotherProcess(t *testing.T) {
	var leftover string
	s, c, lines := startLivingRunner(t, func(s *stand) {
		leftover = filepath.Join(runsDir(), filepath.Base(s.folder)+"-1.1.0.json") + stopSuffix
		if err := os.MkdirAll(runsDir(), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := writeStopRequest(leftover, os.Getpid(), ""); err != nil {
			t.Fatal(err)
		}
	})
	r := runOf(s.folder, "1.1.0")
	if r == nil || !r.alive() {
		t.Fatal("no living runner")
	}
	if r.stopPath() != leftover {
		t.Fatalf("the run file is at %s, so the request was written beside another file", r.path)
	}
	gone := false
	for i := 0; i < 50 && !gone; i++ {
		_, err := os.Stat(leftover)
		gone = os.IsNotExist(err)
		time.Sleep(100 * time.Millisecond)
	}
	if !gone {
		t.Fatal("the runner didn't clear the request for another process when it started")
	}
	if err := writeStopRequest(leftover, os.Getpid(), ""); err != nil {
		t.Fatal(err)
	}
	time.Sleep(600 * time.Millisecond) // several looks at it
	if r := runOf(s.folder, "1.1.0"); r == nil || !r.alive() {
		t.Fatal("a request for another process stopped the runner")
	}
	reaped := drain(c, lines)
	if err := workflowStop(s.folder, "1.1.0"); err != nil {
		t.Fatal(err)
	}
	said := untilEnds(t, reaped)
	if r := runOf(s.folder, "1.1.0"); r == nil || r.alive() || !strings.Contains(said, "Stopped.") {
		t.Errorf("%+v\n%s", r, said)
	}
}
