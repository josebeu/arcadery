//go:build !windows

package main

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A program that ended but left another one holding its output, or that never ends.
func TestCommandsCantHoldTheRunnerUp(t *testing.T) {
	dir := t.TempDir()
	left := filepath.Join(dir, "left")
	program(t, dir, "hc", `sleep 20 & echo $! >`+left+`; echo '{"state":"live","created_ms":7}'`)
	quick(t, "what hc left behind", func() {
		if x, err := terminalOf("t1"); err != nil || x.State != "live" || x.Created != 7 {
			t.Errorf("%+v %v", x, err)
		}
	})
	pid, _ := strconv.Atoi(strings.TrimSpace(readFile(t, left)))
	if syscall.Kill(pid, 0) != nil {
		t.Error("ended what a finished command left in the background") // it may be herdr-core itself
	}
	syscall.Kill(pid, syscall.SIGKILL)

	program(t, dir, "hc", `sleep 20 & echo $! >`+left+`; wait`)
	quick(t, "hc", func() {
		if _, err := whole(300*time.Millisecond, "hc", "ls"); err == nil || !strings.Contains(err.Error(), "didn't end") {
			t.Errorf("%v", err)
		}
	})
	pid, _ = strconv.Atoi(strings.TrimSpace(readFile(t, left)))
	time.Sleep(100 * time.Millisecond)
	if syscall.Kill(pid, 0) == nil {
		t.Error("what it had started still runs")
	}

	waitMost = 300 * time.Millisecond
	defer func() { waitMost = 5 * time.Minute }()
	quick(t, "hc wait", func() { theDesk{context.Background()}.wait("t1") })

	program(t, dir, "git", `sleep 20 & echo abc`)
	quick(t, "what git left behind", func() {
		if out, err := git(dir, "fetch"); err != nil || out != "abc" {
			t.Errorf("%q %v", out, err)
		}
	})
}

// Without a start time that matches, the process may be anyone's.
func TestStopSignalsOnlyTheRunner(t *testing.T) {
	for name, set := range map[string]func(r *run){
		"no start time written down": func(r *run) { r.Began = "" },
		"ps says nothing":            func(*run) { psPath = "/usr/bin/false" },
	} {
		t.Run(name, func(t *testing.T) {
			s := newStand(t)
			holdRun(t, s.folder, "")
			defer func() { psPath = "/bin/ps" }()
			r := runOf(s.folder, "1.1.0")
			set(r)
			if err := r.save(); err != nil {
				t.Fatal(err)
			}
			if err := workflowStop(s.folder, "1.1.0"); err == nil {
				t.Error("stopped it")
			}
			time.Sleep(100 * time.Millisecond)
			// It is this process's child: asked for this way, one that was ended says so, though it still has its number.
			if pid, err := syscall.Wait4(r.Pid, nil, syscall.WNOHANG, nil); pid != 0 || err != nil {
				t.Errorf("ended the process (%d, %v)", pid, err)
			}
		})
	}
}
