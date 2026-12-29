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
	case "record-hc":
		line := os.Getenv("HC_TERMINAL_ID") + "|" + strings.Join(args, " ") + "\n"
		_ = os.WriteFile(filepath.Join(os.Getenv("HOME"), "sent"), []byte(line), 0o644)
		os.Exit(0)
	default:
		fmt.Fprintf(os.Stderr, "unknown ARCADERY_TEST_HELPER mode: %s\n", mode)
		os.Exit(2)
	}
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

func writeHCShim(t *testing.T, dir, mode string, extraEnv ...string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		var b strings.Builder
		b.WriteString("@echo off\r\n")
		b.WriteString("set \"ARCADERY_TEST_HELPER=" + mode + "\"\r\n")
		for _, kv := range extraEnv {
			b.WriteString("set \"" + kv + "\"\r\n")
		}
		b.WriteString("\"" + os.Args[0] + "\" -test.run=^TestHelperProcess$ -- %*\r\n")
		writeFile(t, filepath.Join(dir, "hc.cmd"), b.String())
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
	p := filepath.Join(dir, "hc")
	writeFile(t, p, b.String())
	if err := os.Chmod(p, 0o755); err != nil {
		t.Fatal(err)
	}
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
	program(t, dir, "hc", `case "$1 $2" in
"ls --json") echo '{"terminals":[{"address":"t1"},{"address":"t2"},{"address":"t3"}]}';;
"get t1") echo '{"state":"live","pid":1,"reported":true,"foreground":{"pid":1},"argv":["zsh","(ref abc)"]}';; # its agent ended
"get t2") echo '{"state":"live","argv":["zsh","(ref abc)"]}';;
*) echo "{\"error\":\"$(cat `+dir+`/says)\"}"; exit 3;;
esac`)
	d := theDesk{context.Background()}
	writeFile(t, filepath.Join(dir, "says"), "not_found")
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
	program(t, bin, "herdr-app", `echo '{"spaces":[{"id":"space","folder":"`+jsonIn(s.folder)+`","machine":null,"tabs":[{"name":"Orchestrator","terminals":[{"terminal":"t9","app":"claude-code"}]}]}]}'`)
	program(t, bin, "hc", `echo "$@" >>`+s.home+`/sent; echo '{}'`)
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
	if n := strings.Count(readFile(t, filepath.Join(s.home, "sent")), "sanity check"); n != 1 {
		t.Errorf("the shepherd was asked %d times", n)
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
