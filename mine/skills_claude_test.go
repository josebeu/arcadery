package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// Claude Code gets its own copy of a skill where there is one, and only Claude Code does.
func TestSkillDirForClaude(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	mine := filepath.Join(home, ".config", "herdr-app", "mine")
	shared, own := filepath.Join(mine, "skills"), filepath.Join(mine, "skills-claude")
	writeFile(t, filepath.Join(shared, "both", "SKILL.md"), "shared")
	writeFile(t, filepath.Join(shared, "one", "SKILL.md"), "shared")
	writeFile(t, filepath.Join(own, "both", "SKILL.md"), "claude")
	for _, c := range []struct{ harness, skill, want string }{
		{claude, "both", filepath.Join(own, "both")},
		{claude, "one", filepath.Join(shared, "one")},
		{agy, "both", filepath.Join(shared, "both")},
		{codexCLI, "both", filepath.Join(shared, "both")},
	} {
		if got := skillDirFor(c.harness, c.skill); got != c.want {
			t.Errorf("%s %s: %s, want %s", c.harness, c.skill, got, c.want)
		}
	}
}

// A Claude copy stands for a shared skill: same name, same files, and nothing about other harnesses.
func TestClaudeSkillsMatchTheShared(t *testing.T) {
	names, err := filepath.Glob("skills-claude/*")
	if err != nil || len(names) == 0 {
		t.Fatalf("no Claude skills: %v", err)
	}
	others := regexp.MustCompile("Grok|Antigravity|Codex|OpenCode|gemini|Hydrogen|Helium|Neon")
	title := regexp.MustCompile("(?m)^name: .*$")
	for _, dir := range names {
		shared := filepath.Join("skills", filepath.Base(dir))
		files, _ := filepath.Glob(dir + "/*.md")
		want, _ := filepath.Glob(shared + "/*.md")
		if len(files) != len(want) {
			t.Errorf("%s has %d files, the shared skill %d", dir, len(files), len(want))
		}
		for _, f := range files {
			text, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			other, err := os.ReadFile(filepath.Join(shared, filepath.Base(f)))
			if err != nil {
				t.Errorf("%s has no shared counterpart", f)
			}
			if m := others.Find(text); m != nil {
				t.Errorf("%s names %s", f, m)
			}
			if string(title.Find(text)) != string(title.Find(other)) {
				t.Errorf("%s: %s, the shared one %s", f, title.Find(text), title.Find(other))
			}
		}
	}
}
