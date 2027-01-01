package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The commit hook warns when AGENTS.local.md is over 8000 bytes, and never stops the commit.
func TestHookWarnsWhenLocalNotesGrow(t *testing.T) {
	hooks, err := filepath.Abs("hooks")
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=T", "-c", "user.email=t@example.com",
			"-c", "core.hooksPath=" + filepath.ToSlash(hooks)}, args...)...)
		for _, e := range os.Environ() {
			if !strings.HasPrefix(e, "GIT_") {
				cmd.Env = append(cmd.Env, e)
			}
		}
		cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	run("init", "-q", "-b", "main")
	const warning = "AGENTS.local.md is 8001 bytes, over 8000"
	for _, c := range []struct {
		name string
		size int
		want bool
	}{{"no notes", 0, false}, {"at the limit", 8000, false}, {"over it", 8001, true}, {"cut again", 7999, false}} {
		if c.size > 0 {
			writeFile(t, filepath.Join(repo, "AGENTS.local.md"), strings.Repeat("a", c.size))
			run("add", "AGENTS.local.md")
		}
		out := run("commit", "--allow-empty", "-m", c.name)
		if c.want && !strings.Contains(out, warning) {
			t.Errorf("%s: no warning in %q", c.name, out)
		}
		if !c.want && strings.Contains(out, "AGENTS.local.md is") {
			t.Errorf("%s: warned in %q", c.name, out)
		}
	}
	run("rev-parse", "HEAD~3") // all four commits stand
}
