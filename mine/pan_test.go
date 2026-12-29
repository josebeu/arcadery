package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestPanKeepsOneSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pan-session")
	a, err := panSession(path)
	if err != nil || !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(a) {
		t.Fatalf("%q %v", a, err)
	}
	if b, _ := panSession(path); b != a {
		t.Errorf("a second id: %q, %q", a, b)
	}
	resumeArgs, err := panArgs(a, true)
	if err != nil {
		t.Fatal(err)
	}
	freshArgs, err := panArgs(a, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(resumeArgs, "--strict-mcp-config") || !slices.Contains(resumeArgs, "--resume") || !slices.Contains(freshArgs, "--session-id") {
		t.Error("wrong session flag")
	}
}

// The desktop app's mods are listed in the settings every Claude Code reads (sessions in a terminal
// showed them on 21 Dec).
func TestSittersLoadNoDesktopMods(t *testing.T) {
	setHome(t, t.TempDir())
	want := []string{`{"env":{"CLAUDE_CODE_PLUGIN_DIRS":""}}`}
	pArgs, err := panArgs("x", true)
	if err != nil {
		t.Fatal(err)
	}
	lArgs, err := leadArgs(lead{Name: "Alpha"}, "x", true, "/h", "p")
	if err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"Pan": pArgs, "a lead": lArgs,
	} {
		if got := valuesOf(args, "--settings"); !slices.Equal(got, want) {
			t.Errorf("%s: --settings %q, want %q", name, got, want)
		}
	}
}

func TestCleanEnv(t *testing.T) {
	got := cleanEnv([]string{"PATH=/bin", "CLAUDECODE=1", "CLAUDE_CODE_X=1", "HC_TERMINAL_ID=t1", "CLAUDE_CONFIG_DIR=/c"})
	if !slices.Equal(got, []string{"PATH=/bin", "CLAUDE_CONFIG_DIR=/c"}) {
		t.Error(got)
	}
}

func TestPanRestartNeedsARunner(t *testing.T) {
	setHome(t, t.TempDir())
	if err := panRestart(nil); err == nil {
		t.Fatal("restart with no runner file should say Pan isn't running")
	}
}

func TestPanDotfileMigration(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	base := filepath.Join(home, ".config", "herdr-app", "mine")
	legacy := filepath.Join(base, "jack") // migration-allow
	pan := filepath.Join(base, "pan")
	writeFile(t, filepath.Join(legacy, ".session"), "old-session-id\n")
	writeFile(t, filepath.Join(legacy, ".runner"), "12345\n")
	writeFile(t, filepath.Join(legacy, "LAST.md"), "legacy last\n")
	// Before mine/pan exists, panDir falls back to legacy mine/jack.
	if got := panDir(); got != legacy {
		t.Fatalf("panDir fallback = %q, want %q", got, legacy)
	}
	// Once mine/pan exists with a newer .runner, migration copies missing dotfiles without overwriting newer ones.
	writeFile(t, filepath.Join(pan, ".runner"), "99999\n")
	if got := panDir(); got != pan {
		t.Fatalf("panDir = %q, want %q", got, pan)
	}
	if data, err := os.ReadFile(filepath.Join(pan, ".session")); err != nil || strings.TrimSpace(string(data)) != "old-session-id" {
		t.Errorf("migrated .session = %q err=%v", string(data), err)
	}
	if data, err := os.ReadFile(filepath.Join(pan, "LAST.md")); err != nil || strings.TrimSpace(string(data)) != "legacy last" {
		t.Errorf("migrated LAST.md = %q err=%v", string(data), err)
	}
	if data, err := os.ReadFile(filepath.Join(pan, ".runner")); err != nil || strings.TrimSpace(string(data)) != "99999" {
		t.Errorf("existing .runner was overwritten: %q err=%v", string(data), err)
	}
}

func TestNoLegacyJackReferences(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	// Pattern matches legacy identifiers disallowed in active code, mods, layouts, keys, skills, and open roadmap specs.
	legacyPat := regexp.MustCompile(`\b(?:jackery|jack-view|jack-body|jack-terminal|mine-side|JCK-\d+)\b|mine/jack\b|mine/bin/mine\b|mods/mine\b|layouts/mine\.json`)
	allowLine := func(rel, line string) bool {
		if strings.Contains(line, "deprecated alias:") || strings.Contains(line, "migration-allow") || strings.Contains(line, "legacy-token-compat") {
			return true
		}
		// Allow Unix transition symlink in rebuild.sh and build comment in main.go.
		if rel == "mine/hooks/rebuild.sh" && strings.Contains(line, `ln -sf arcadery "$top/mine/bin/jackery"`) {
			return true
		}
		if rel == "mine/main.go" && strings.Contains(line, "ln -sf arcadery bin/jackery") {
			return true
		}
		// Allow this test's own pattern/allowlist definitions.
		if rel == "mine/pan_test.go" {
			return true
		}
		return false
	}

	var files []string
	addGlob := func(pat string) {
		matches, _ := filepath.Glob(filepath.Join(root, pat))
		files = append(files, matches...)
	}
	addGlob("mine/*.go")
	addGlob("mine/hooks/*")
	addGlob("mine/skills/*/SKILL.md")
	addGlob("mine/skills-claude/*/SKILL.md")
	addGlob("mods/arcadery/*.js")
	addGlob("mods/arcadery-sidebar/*.js")
	addGlob("mods/arcadery-dialog/*.js")
	for _, single := range []string{"layouts/arcadery.json", "keys.json", "settings.json"} {
		files = append(files, filepath.Join(root, single))
	}

	var hits []string
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for i, line := range strings.Split(string(data), "\n") {
			if legacyPat.MatchString(line) && !allowLine(rel, line) {
				hits = append(hits, rel+":"+strconvItoa(i+1)+": "+strings.TrimSpace(line))
			}
		}
	}

	// Scan mine/pan/roadmap.json: ALL spec IDs, after arrays, and open/future spec prose (skipping released/current historical prose and ARC-195's own rename description/proof).
	rmPath := filepath.Join(root, "mine", "pan", "roadmap.json")
	if raw, err := os.ReadFile(rmPath); err == nil {
		var doc struct {
			Versions []struct {
				Version string `json:"version"`
				Status  string `json:"status"`
				Specs   []struct {
					ID          string   `json:"id"`
					Title       string   `json:"title"`
					After       []string `json:"after"`
					Touches     []string `json:"touches"`
					Description string   `json:"description"`
					Proof       string   `json:"proof"`
					Solution    string   `json:"solution"`
				} `json:"specs"`
			} `json:"versions"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("parse roadmap.json: %v", err)
		}
		for _, v := range doc.Versions {
			hist := v.Status == "released" || v.Status == "current"
			for _, s := range v.Specs {
				if strings.HasPrefix(s.ID, "JCK-") {
					hits = append(hits, "mine/pan/roadmap.json: spec id "+s.ID)
				}
				for _, a := range s.After {
					if strings.HasPrefix(a, "JCK-") {
						hits = append(hits, "mine/pan/roadmap.json: "+s.ID+" after "+a)
					}
				}
				if hist {
					continue
				}
				for _, tPath := range s.Touches {
					if legacyPat.MatchString(tPath) {
						hits = append(hits, "mine/pan/roadmap.json: "+s.ID+" touches "+tPath)
					}
				}
				if s.ID == "ARC-195" || s.ID == "ARC-200" {
					continue // allowlisted: these specs' own prose names the legacy paths being removed
				}
				for name, text := range map[string]string{
					"title": s.Title, "description": s.Description, "proof": s.Proof, "solution": s.Solution,
				} {
					if m := legacyPat.FindString(text); m != "" {
						hits = append(hits, "mine/pan/roadmap.json: "+s.ID+"."+name+" contains "+m)
					}
				}
			}
		}
	}

	if len(hits) > 0 {
		t.Errorf("found legacy references:\n  %s", strings.Join(hits, "\n  "))
	}
}

func strconvItoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
