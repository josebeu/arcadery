package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestAppHomeEnvOverride(t *testing.T) {
	home := t.TempDir()
	custom := filepath.Join(t.TempDir(), "custom-herdr")
	setHome(t, home)
	t.Setenv("HERDR_APP_HOME", "")
	if got, want := appHomeDir(), filepath.Join(home, ".config", "herdr-app"); got != want {
		t.Fatalf("default appHomeDir() = %q, want %q", got, want)
	}
	t.Setenv("HERDR_APP_HOME", custom)
	if got := appHomeDir(); got != custom {
		t.Fatalf("HERDR_APP_HOME override = %q, want %q", got, custom)
	}
	if got, want := mineDir(), filepath.Join(custom, "mine"); got != want {
		t.Fatalf("mineDir() = %q, want %q", got, want)
	}
	if got, want := before("claude"), filepath.Join(custom, "mine", "before-claude.json"); got != want {
		t.Fatalf("before() = %q, want %q", got, want)
	}
}

func TestGuardWindowsPathsAndSlugs(t *testing.T) {
	home := `C:\Users\user`
	appHome := `C:\Users\user\.config\herdr-app`
	if got := claudeProjectSlug(appHome); got != "C--Users-user--config-herdr-app" {
		t.Fatalf("claudeProjectSlug = %q", got)
	}
	cases := []struct {
		name string
		path string
		want bool
	}{
		{"inside appHome", `C:\Users\user\.config\herdr-app\mods\arcadery\bar.js`, true},
		{"case-insensitive drive & dir", `c:\users\user\.config\HERDR-APP\mine\pan\HANDOFF.md`, true},
		{"forward slashes inside appHome", `C:/Users/user/.config/herdr-app/mine/roadmap.go`, true},
		{"worktree", `C:\Users\user\.config\herdr-app-worktrees\0.9.0\mine\sys.go`, true},
		{"claude pan memory slug", `C:\Users\user\.claude\projects\C--Users-user--config-herdr-app-mine-pan\memory\MEMORY.md`, true},
		{"claude root memory slug", `C:\Users\user\.claude\projects\C--Users-user--config-herdr-app\memory\MEMORY.md`, true},
		{"appHome itself denied", `C:\Users\user\.config\herdr-app`, false},
		{"prefix collision denied", `C:\Users\user\.config\herdr-app2\foo.txt`, false},
		{"traversal escape denied", `C:\Users\user\.config\herdr-app\..\..\shop\main.go`, false},
		{"other drive denied", `D:\work\secret.txt`, false},
		{"relative path denied", `mods\arcadery\bar.js`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := allowedWindowsPath(home, appHome, tc.path); got != tc.want {
				t.Errorf("allowedWindowsPath(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}

func TestOpenURLValidation(t *testing.T) {
	for _, bad := range []string{
		"",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"ftp://example.com/file",
		"ssh://git@github.com/org/repo",
		"C:\\Windows\\System32\\calc.exe",
		"https://example.com/foo bar",
	} {
		if err := openCmd([]string{bad}); err == nil {
			t.Errorf("openCmd(%q) succeeded, want rejection", bad)
		}
	}
	if !isHTTPURL("https://jira.example.com/browse/PAY-101") {
		t.Error("expected https URL to be valid")
	}
	if !isHTTPURL("http://localhost:8080/browse/PAY-101") {
		t.Error("expected http URL to be valid")
	}
}

func TestListLeadsAndAsks(t *testing.T) {
	app := t.TempDir()
	t.Setenv("HERDR_APP_HOME", app)

	// Empty lists return valid JSON arrays.
	var leadsBuf bytes.Buffer
	if err := listLeadsCmd(&leadsBuf); err != nil {
		t.Fatalf("listLeadsCmd empty: %v", err)
	}
	if strings.TrimSpace(leadsBuf.String()) != "[]" {
		t.Fatalf("empty leads = %q, want []", leadsBuf.String())
	}

	writeFile(t, filepath.Join(app, "mine", "leads", "alpha", "lead.json"), `{"name":"Alpha","folder":"/proj/alpha"}`)
	writeFile(t, filepath.Join(app, "mine", "leads", "beta", "lead.json"), `{"name":"Beta","folder":"/proj/beta"}`)
	writeFile(t, filepath.Join(app, "mine", "leads", "broken", "lead.json"), `{invalid`)

	leadsBuf.Reset()
	if err := listLeadsCmd(&leadsBuf); err != nil {
		t.Fatalf("listLeadsCmd: %v", err)
	}
	var leads []map[string]any
	if err := json.Unmarshal(leadsBuf.Bytes(), &leads); err != nil {
		t.Fatalf("invalid leads json: %v (%s)", err, leadsBuf.String())
	}
	if len(leads) != 2 || leads[0]["id"] != "alpha" || leads[1]["id"] != "beta" {
		t.Fatalf("leads = %+v", leads)
	}

	writeFile(t, filepath.Join(app, "mine", "asks", "a1.json"), `{"id":"a1","question":"Proceed?"}`)
	writeFile(t, filepath.Join(app, "mine", "asks", "bad.json"), `not json`)
	writeFile(t, filepath.Join(app, "mine", "asks", "ignore.txt"), `hi`)

	var asksBuf bytes.Buffer
	if err := listAsksCmd(&asksBuf); err != nil {
		t.Fatalf("listAsksCmd: %v", err)
	}
	var asks []map[string]any
	if err := json.Unmarshal(asksBuf.Bytes(), &asks); err != nil {
		t.Fatalf("invalid asks json: %v (%s)", err, asksBuf.String())
	}
	if len(asks) != 1 || asks[0]["id"] != "a1" {
		t.Fatalf("asks = %+v", asks)
	}
}

func TestNoHardcodedUnixTools(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	forbidden := regexp.MustCompile(`/(?:usr/)?bin/(?:ls|cat|mkdir|zsh|ps|sh|open|rsync|sleep|sqlite3|pgrep)\b`)
	var files []string
	for _, pat := range []string{"mods/arcadery/*.js", "mods/arcadery-sidebar/*.js", "mods/arcadery-dialog/*.js", "mine/*.go", "mine/testdata/preview/*.js"} {
		matches, _ := filepath.Glob(filepath.Join(root, pat))
		files = append(files, matches...)
	}
	var hits []string
	for _, path := range files {
		base := filepath.Base(path)
		if strings.HasSuffix(base, "_test.go") || strings.HasSuffix(base, "_unix.go") {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel) // Windows separators would never match the slash paths below
		for i, line := range strings.Split(string(data), "\n") {
			// Skip Go/JS comment-only lines.
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "//") {
				continue
			}
			// Allow fallback default PATH string in previewEnvForOS (not a tool call).
			if rel == "mine/preview.go" && strings.Contains(line, `path := "/usr/bin:/bin"`) {
				continue
			}
			if forbidden.MatchString(line) {
				hits = append(hits, rel+":"+strconvItoa(i+1)+": "+trimmed)
			}
		}
	}
	if len(hits) > 0 {
		t.Errorf("hardcoded Unix tool paths found:\n  %s", strings.Join(hits, "\n  "))
	}
}
