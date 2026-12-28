//go:build !windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Counting tokens reads many megabytes: meanwhile others can write, and what they wrote stays.
func TestCountingDoesNotHoldTheRoadmap(t *testing.T) {
	staged := func(at string) string {
		return strings.Replace(going, `"ready": true`, `"ready": true, "stage": {"at": "`+at+`", "round": 1, "since": "2026-12-14T10:00:00Z"}`, 1)
	}
	entry := `{"step": "build", "round": 1, "started": "2026-12-14T10:00:00Z", "ended": "2099-12-14T11:00:00Z"}`
	for name, c := range map[string]struct {
		text  string
		words []string
	}{
		"tokens":   {strings.Replace(going, `"ready": true`, `"ready": true, "history": [`+entry+`, `+strings.Replace(entry, `"round": 1, "started": "2026-12-14T10`, `"round": 2, "started": "2026-12-14T12`, 1)+`]`, 1), []string{"tokens"}},
		"stage":    {staged("build"), []string{"stage", "1.1.0", "review"}},
		"rollback": {staged("live"), []string{"rollback", "1.1.0", "--why", "broken"}},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			dir := projectWith(t, c.text)
			path := filepath.Join(dir, "roadmap.json")
			// A conversation that takes as long to read as the test likes.
			slow := filepath.Join(home, ".claude", "projects", "x", "slow.jsonl")
			if err := os.MkdirAll(filepath.Dir(slow), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(slow, 0o600); err != nil {
				t.Fatal(err)
			}
			over := make(chan error, 1)
			go func() { over <- roadmap(append(c.words, "--folder", dir)) }()
			f, err := os.OpenFile(slow, os.O_WRONLY, 0) // returns once the counting has begun
			if err != nil {
				t.Fatal(err)
			}
			unlock := make(chan error, 1)
			go func() { unlock <- roadmap([]string{"answer", "1.1.0", "go", "fine", "--folder", dir}) }()
			select {
			case err := <-unlock:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(3 * time.Second):
				t.Error("an answer had to wait for the counting")
			}
			if name == "tokens" { // someone else filled one of them meanwhile
				writeFile(t, path, strings.Replace(readFile(t, path), `"round": 2`, `"round": 2, "tokens": {"input": 999}`, 1))
			}
			fmt.Fprintf(f, `{"type":"assistant","cwd":%q,"timestamp":"2026-12-14T10:30:00Z","message":{"id":"m","usage":{"input_tokens":7,"output_tokens":1}}}`+"\n", cleanPath(dir))
			said, err := os.ReadFile(path)
			if err != nil || strings.Contains(string(said), `"input": 7`) {
				t.Errorf("written before it was counted: %v", err)
			}
			os.Remove(slow)
			f.Close()
			if err := <-over; err != nil {
				t.Fatal(err)
			}
			text := readFile(t, path)
			v, err := version(readRoadmap(t, dir), "1.1.0")
			if err != nil {
				t.Fatal(err)
			}
			h := v.objects("history")
			if len(h) == 0 || tokensOf(h[0]).Input != 7 || v.get("answer") == nil {
				t.Errorf("a count or the answer is missing: %s", text)
			}
			if name == "tokens" && tokensOf(h[1]).Input != 999 {
				t.Errorf("replaced a count that was there: %s", text)
			}
		})
	}
}
