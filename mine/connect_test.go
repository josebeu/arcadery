package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConnectCmdQuotingWindows(t *testing.T) {
	exe := `C:\Users\user\.config\herdr-app\mine\bin\arcadery.exe`
	got := formatOursForOS("windows", exe, "claude")
	want := `"C:\Users\user\.config\herdr-app\mine\bin\arcadery.exe" claude`
	if got != want {
		t.Fatalf("windows formatOursForOS = %q, want %q", got, want)
	}
	if strings.Contains(got, `\\`) {
		t.Fatalf("windows command must not double-escape backslashes: %q", got)
	}
	unixGot := formatOursForOS("darwin", "/Users/user/arcadery", "claude")
	if unixGot != `"/Users/user/arcadery" claude` {
		t.Fatalf("unix formatOursForOS = %q", unixGot)
	}
}

func TestInstallSkillsNoSymlinksAndDisconnect(t *testing.T) {
	home := t.TempDir()
	app := filepath.Join(home, ".config", "herdr-app")
	mDir := filepath.Join(app, "mine")
	t.Setenv("HOME", home)
	t.Setenv("HERDR_APP_HOME", app)

	// Claude Code installed with a pre-existing company skill that MUST NOT be overwritten or deleted.
	claudeSkills := filepath.Join(home, ".claude", "skills")
	writeFile(t, filepath.Join(claudeSkills, "custom-co", "SKILL.md"), "company-custom\n")
	writeFile(t, filepath.Join(claudeSkills, "shared-skill", "SKILL.md"), "user-owned-do-not-touch\n")

	// Managed skills: skills/ and skills-claude/ (skills-claude overrides skills).
	writeFile(t, filepath.Join(mDir, "skills", "shared-skill", "SKILL.md"), "arcadery-shared\n")
	writeFile(t, filepath.Join(mDir, "skills", "solo", "SKILL.md"), "generic-solo\n")
	writeFile(t, filepath.Join(mDir, "skills-claude", "solo", "SKILL.md"), "claude-solo\n")
	writeFile(t, filepath.Join(mDir, "skills-claude", "solo", "extra.md"), "claude-extra\n")
	writeFile(t, filepath.Join(mDir, "skills", "build-spec", "SKILL.md"), "generic-build-spec\n")

	if err := installSkills(home, mDir); err != nil {
		t.Fatalf("installSkills: %v", err)
	}

	// 1) skills-claude wins over skills, copied as real files (no symlinks).
	soloDir := filepath.Join(claudeSkills, "solo")
	info, err := os.Lstat(soloDir)
	if err != nil {
		t.Fatalf("solo missing: %v", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("solo must not be a symlink")
	}
	if got := readFile(t, filepath.Join(soloDir, "SKILL.md")); got != "claude-solo\n" {
		t.Errorf("solo SKILL.md = %q, want claude-solo", got)
	}
	if got := readFile(t, filepath.Join(soloDir, "extra.md")); got != "claude-extra\n" {
		t.Errorf("solo extra.md = %q, want claude-extra", got)
	}

	// 2) Generic skill from mine/skills is also copied without symlinks.
	if got := readFile(t, filepath.Join(claudeSkills, "build-spec", "SKILL.md")); got != "generic-build-spec\n" {
		t.Errorf("build-spec SKILL.md = %q", got)
	}

	// 3) Pre-existing user skills (even with colliding name!) are untouched and NOT recorded in manifest.
	if got := readFile(t, filepath.Join(claudeSkills, "shared-skill", "SKILL.md")); got != "user-owned-do-not-touch\n" {
		t.Errorf("pre-existing shared-skill was overwritten: %q", got)
	}
	if got := readFile(t, filepath.Join(claudeSkills, "custom-co", "SKILL.md")); got != "company-custom\n" {
		t.Errorf("pre-existing custom-co was modified: %q", got)
	}

	// 4) Re-running installSkills updates managed copies cleanly.
	writeFile(t, filepath.Join(mDir, "skills-claude", "solo", "SKILL.md"), "claude-solo-v2\n")
	if err := installSkills(home, mDir); err != nil {
		t.Fatalf("second installSkills: %v", err)
	}
	if got := readFile(t, filepath.Join(soloDir, "SKILL.md")); got != "claude-solo-v2\n" {
		t.Errorf("updated solo SKILL.md = %q, want claude-solo-v2", got)
	}

	// 5) disconnect / uninstallSkills removes ONLY manifest-tracked skills and deletes the manifest.
	if err := uninstallSkills(home, mDir); err != nil {
		t.Fatalf("uninstallSkills: %v", err)
	}
	for _, removed := range []string{"solo", "build-spec"} {
		if _, err := os.Stat(filepath.Join(claudeSkills, removed)); !os.IsNotExist(err) {
			t.Errorf("managed skill %s still exists after uninstall", removed)
		}
	}
	if _, err := os.Stat(skillsManifestPath(mDir)); !os.IsNotExist(err) {
		t.Errorf("skills-manifest.json still exists after uninstall")
	}
	if got := readFile(t, filepath.Join(claudeSkills, "shared-skill", "SKILL.md")); got != "user-owned-do-not-touch\n" {
		t.Errorf("pre-existing shared-skill was removed on uninstall: %q", got)
	}
	if got := readFile(t, filepath.Join(claudeSkills, "custom-co", "SKILL.md")); got != "company-custom\n" {
		t.Errorf("pre-existing custom-co was removed on uninstall: %q", got)
	}
}
