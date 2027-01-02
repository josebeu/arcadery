package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreviewArgs(t *testing.T) {
	good := t.TempDir()
	os.MkdirAll(filepath.Join(good, "mods", "arcadery"), 0o755)
	pics := t.TempDir()
	shot, first, second := filepath.Join(pics, "a.png"), filepath.Join(pics, "a-1.png"), filepath.Join(pics, "a-2.png")
	a, err := previewArgs([]string{good, "--panel", "roadmap", "--width", "280", "--do", "ask 1.1.0", "--do", "cancel", "--shot", shot})
	if err != nil || a.width != 280 || len(a.do) != 2 || strings.Join(a.shots(), " ") != first+" "+second {
		t.Errorf("%v %+v", err, a)
	}
	if one, err := previewArgs([]string{good, "--panel", "delivery", "--do", "ask 1.1.0", "--shot", shot}); err != nil || strings.Join(one.shots(), " ") != shot {
		t.Errorf("%v %+v", err, one)
	}
	for _, args := range [][]string{
		{}, {good}, {good, "--panel", "sidebar"}, {t.TempDir(), "--panel", "roadmap"}, {good, "--panel", "roadmap", "--width", "9"},
		{good, "--panel", "roadmap", "--do", "jump 1.1.0"}, {good, "--panel", "roadmap", "--do", "ask"}, {good, "--panel", "roadmap", "--do", "cancel 1.1.0"},
		{good, "--panel", "roadmap", "--do", "wait 0"}, {good, "--panel", "roadmap", "--do", "pick jackery"}, {good, "--panel", "roadmap", "--mode", "fast"},
		{good, "--panel", "roadmap", "--alive"}, {good, "--panel", "roadmap", "--do", "shepherd asleep"}, {good, "--panel", "roadmap", "--do", "agents many"}, {good, "--panel", "roadmap", "--do", "agents -1"}, {good, "--panel"},
	} {
		if _, err := previewArgs(args); err == nil {
			t.Errorf("%v is accepted", args)
		}
	}
	// Alone it lists every action.
	_, err = previewArgs(nil)
	for name := range previewActions {
		if !strings.Contains(err.Error(), "\n  "+name) {
			t.Errorf("the usage doesn't list %s", name)
		}
	}
}

// Nothing in a preview leads to the person's own app, core or files.
func TestPreviewEnv(t *testing.T) {
	env := previewEnv([]string{"HOME=/Users/me", "USERPROFILE=/Users/me", "PATH=/usr/bin", "HC_TERMINAL_ID=t1", "HC_SESSION=mine", "HERDR_APP_HOME=/Users/me/app", "XDG_STATE_HOME=/Users/me/s", "CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=x", "LANG=en"}, "/tmp/arc1", "/opt/hc")
	got := map[string]string{}
	for _, x := range env {
		name, value, _ := strings.Cut(x, "=")
		if _, twice := got[name]; twice {
			t.Errorf("%s twice", name)
		}
		if strings.Contains(value, "/Users/me") {
			t.Errorf("%s", x)
		}
		got[name] = value
	}
	for name, want := range map[string]string{
		"HOME": "/tmp/arc1", "USERPROFILE": "/tmp/arc1", "PATH": filepath.FromSlash("/tmp/arc1/bin") + string(os.PathListSeparator) + "/usr/bin",
		"HC_SESSION": "arc1", "HERDR_APP_HOME": filepath.FromSlash("/tmp/arc1/.config/herdr-app"),
		"HERDR_APP_NO_UPDATE": "1", "ARCADERY_PREVIEW_GUARD": "1", "DO_NOT_TRACK": "1",
		"LANG": "en", "PREVIEW_HC": "/opt/hc",
		"XDG_CONFIG_HOME": filepath.FromSlash("/tmp/arc1/.config"), "XDG_STATE_HOME": filepath.FromSlash("/tmp/arc1/.local/state"),
		"XDG_DATA_HOME": filepath.FromSlash("/tmp/arc1/.local/share"), "XDG_CACHE_HOME": filepath.FromSlash("/tmp/arc1/.cache"),
		"XDG_RUNTIME_DIR": filepath.FromSlash("/tmp/arc1/.run"),
	} {
		if got[name] != want {
			t.Errorf("%s is %q, want %q", name, got[name], want)
		}
	}
	for _, name := range []string{"HC_TERMINAL_ID", "CLAUDECODE", "CLAUDE_CODE_SESSION_ID"} {
		if _, ok := got[name]; ok {
			t.Errorf("%s is there", name)
		}
	}

	// Windows-specific Path casing, USERPROFILE stripping, and semicolon PathListSeparator.
	winEnv := previewEnvForOS("windows", []string{"USERPROFILE=C:\\Users\\me", "Path=C:\\Windows\\System32", "LANG=en"}, "/tmp/arcwin", "C:\\hc.exe")
	winGot := map[string]string{}
	for _, x := range winEnv {
		k, v, _ := strings.Cut(x, "=")
		winGot[k] = v
	}
	if winGot["USERPROFILE"] != "/tmp/arcwin" || winGot["HOME"] != "/tmp/arcwin" || winGot["ARCADERY_PREVIEW_GUARD"] != "1" {
		t.Errorf("windows previewEnv: %+v", winGot)
	}
	if !strings.HasSuffix(winGot["PATH"], ";C:\\Windows\\System32") {
		t.Errorf("windows PATH = %q, want semicolon-joined Path", winGot["PATH"])
	}
}

// The copy has the checkout's own files, and nothing that is the person's or their agents'.
func TestPreviewCopy(t *testing.T) {
	from, home := t.TempDir(), t.TempDir()
	stay := []string{"mods/arcadery/main.js", "layouts/arcadery.json", "mine/main.go", "settings.json"}
	left := []string{".git/HEAD", "mine/leads/ada/lead.json", "mine/asks/a.json", "mine/pan/.claude/settings.json", "mine/pan/roadmap.json", "mine/bin/arcadery", "mine/mode", "shared.json", "telemetry/id", "layout.error", "mods/arcadery/main.error"}
	for _, name := range append(append([]string{}, stay...), left...) {
		writeFile(t, filepath.Join(from, name), "x")
	}
	p := &preview{home: home, app: filepath.Join(home, "app"), env: os.Environ()}
	if err := os.MkdirAll(p.app, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := p.copy(t.Context(), from); err != nil {
		t.Fatal(err)
	}
	for _, name := range stay {
		if p.read(name) != "x" {
			t.Errorf("%s isn't there", name)
		}
	}
	for _, name := range left {
		if p.read(name) != "" {
			t.Errorf("%s was copied", name)
		}
	}
}

// A window that is kept goes on printing after the command has ended, so nothing it prints goes through it.
func TestPreviewWindowPrintsIntoAFile(t *testing.T) {
	p := &preview{home: t.TempDir(), env: append(os.Environ(), "ARCADERY_TEST_HELPER=out-err")}
	if err := p.start(os.Args[0], "-test.run=^TestHelperProcess$"); err != nil {
		t.Fatal(err)
	}
	<-p.died
	if got := strings.ReplaceAll(p.said(), "\r\n", "\n"); got != "out\nerr" {
		t.Errorf("%q", got)
	}
	for _, x := range []any{p.window.Stdout, p.window.Stderr} {
		if _, ok := x.(*os.File); !ok {
			t.Errorf("it prints into a %T, which ends with this command", x)
		}
	}
}

// The helper of a preview starts no agent and no runner when ARCADERY_PREVIEW_GUARD=1; what only looks or stops goes through.
func TestPreviewRefusesToStartAgents(t *testing.T) {
	for _, args := range []string{"pan", "pan-run", "pan-restart", "pan-view", "jack", "jack-restart", "lead ada", "on claude", "codex", "grok", "connect", "disconnect", "workflow 1.1.0 --folder /x"} {
		err := previewGuardCheck(strings.Fields(args))
		if err == nil || !strings.Contains(err.Error(), "this is a preview") {
			t.Errorf("previewGuardCheck(%q) = %v, want refusal", args, err)
		}
	}
	for _, args := range []string{"workflow status", "workflow stop 1.1.0", "workflow dismiss 1.1.0", "mode solo", "roadmap planning 1.1.0"} {
		if err := previewGuardCheck(strings.Fields(args)); err != nil {
			t.Errorf("previewGuardCheck(%q) = %v, want allowed", args, err)
		}
	}
	// Verify PREVIEW_HOLD delay behavior for mode.
	holdPath := filepath.Join(t.TempDir(), "hold")
	writeFile(t, holdPath, "0.05")
	t.Setenv("PREVIEW_HOLD", holdPath)
	if err := previewGuardCheck([]string{"mode", "solo"}); err != nil {
		t.Fatalf("mode with PREVIEW_HOLD failed: %v", err)
	}
	if _, err := os.Stat(holdPath); !os.IsNotExist(err) {
		t.Errorf("PREVIEW_HOLD file was not consumed")
	}
}

// Stop ends the process a run file names, so the one in a copied file is never kept.
func TestPreviewRunFile(t *testing.T) {
	file := []byte(`{"folder": "/real", "version": "1.1.0", "pid": 4242, "began": "then", "state": "ended", "waiting": "x"}`)
	for _, c := range []struct {
		pid   int
		began string
	}{{0, ""}, {77, "now"}} {
		out, version, err := previewRunFile(file, "/copy", c.pid, c.began)
		var r run
		if json.Unmarshal(out, &r); err != nil || version != "1.1.0" || r.Folder != "/copy" || r.Pid != c.pid || r.Began != c.began || r.Waiting != "x" {
			t.Errorf("%v %+v", err, r)
		}
	}
	for _, bad := range []string{"{", `{"folder": "/x"}`, `{"version": "../../x"}`} {
		if _, _, err := previewRunFile([]byte(bad), "/copy", 0, ""); err == nil {
			t.Errorf("%s is accepted", bad)
		}
	}
}

// Arcadery's own layout still has every part the preview takes from it, and what would start Pan isn't kept.
func TestPreviewLayout(t *testing.T) {
	text := readFile(t, filepath.Join("..", "layouts", "arcadery.json"))
	for _, panel := range []string{"roadmap", "delivery"} {
		out, err := previewLayout([]byte(text), panel, 280)
		if err != nil {
			t.Fatal(err)
		}
		var root map[string]any
		if err := json.Unmarshal(out, &root); err != nil {
			t.Fatal(err)
		}
		sized := map[string]string{"roadmap": "panel", "delivery": "stage"}[panel]
		if size, _ := find(root, sized)["size"].(map[string]any); size["px"] != 280.0 {
			t.Errorf("%s: %s is %v", panel, sized, size)
		}
		for _, gone := range []string{"pan-terminal", "main", "sidebar"} {
			if find(root, gone) != nil {
				t.Errorf("%s: %s is still there", panel, gone)
			}
		}
	}
	if _, err := previewLayout([]byte(`{"id": "sheet"}`), "roadmap", 280); err == nil {
		t.Error("a layout without its parts is accepted")
	}
}

// All three preview views still have the line the driver goes after.
func TestPreviewFindsWhereTheDriverGoes(t *testing.T) {
	for file, anchor := range map[string]string{
		"roadmap.js":  previewAnchor,
		"diagram.js":  previewAnchor,
		"overview.js": previewOverviewAnchor,
	} {
		if n := strings.Count(readFile(t, filepath.Join("..", "mods", "arcadery", file)), anchor); n != 1 {
			t.Errorf("%s has anchor %d times, want 1", file, n)
		}
	}
}

func TestPreviewEndCommandQuotesPaths(t *testing.T) {
	p := &preview{
		home:   `/tmp/arc with spaces/dir'1`,
		env:    []string{`HOME=/tmp/arc with spaces/dir'1`, `XDG_STATE_HOME=C:\Users\me\state`, `HC_SESSION=arc1`},
		window: &exec.Cmd{Process: &os.Process{Pid: 1234}},
	}
	got := p.endCommand()
	for _, want := range []string{
		`HOME='/tmp/arc with spaces/dir'\''1'`,
		`XDG_STATE_HOME='C:\Users\me\state'`,
		`HC_SESSION=arc1`,
		`rm -rf '/tmp/arc with spaces/dir'\''1'`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("endCommand() = %q, missing %q", got, want)
		}
	}
}

func TestPreviewAcceptsJiraKeys(t *testing.T) {
	good := t.TempDir()
	os.MkdirAll(filepath.Join(good, "mods", "arcadery"), 0o755)
	a, err := previewArgs([]string{good, "--panel", "roadmap", "--do", "ask PAY-101", "--do", "plan PAY-102", "--do", "continue PAY-101", "--do", "stop PAY-101", "--do", "dismiss PAY-101"})
	if err != nil || len(a.do) != 5 {
		t.Fatalf("previewArgs rejected Jira keys: %v %+v", err, a)
	}
	out, ver, err := previewRunFile([]byte(`{"folder":"/real","version":"PAY-101","pid":1,"began":"t"}`), "/copy", 0, "")
	if err != nil || ver != "PAY-101" || !strings.Contains(string(out), `"PAY-101"`) {
		t.Fatalf("previewRunFile rejected Jira key: ver=%q err=%v out=%s", ver, err, out)
	}
}

func TestPreviewAsksAndDecide(t *testing.T) {
	good := t.TempDir()
	os.MkdirAll(filepath.Join(good, "mods", "arcadery"), 0o755)
	asksFile := filepath.Join(t.TempDir(), "asks.json")

	a, err := previewArgs([]string{good, "--panel", "overview", "--asks", asksFile, "--do", "decide demo-ask"})
	if err != nil || a.asks != asksFile || len(a.do) != 1 || a.do[0][0] != "decide" || a.do[0][1] != "demo-ask" {
		t.Fatalf("previewArgs rejected --asks / decide: err=%v a=%+v", err, a)
	}
	for _, bad := range [][]string{
		{good, "--panel", "roadmap", "--do", "decide"},
		{good, "--panel", "roadmap", "--do", "decide ../escape"},
		{good, "--panel", "roadmap", "--asks"},
	} {
		if _, err := previewArgs(bad); err == nil {
			t.Errorf("previewArgs(%v) accepted, want error", bad)
		}
	}

	// Single ask object: defaults lead to "pan" and fills asked timestamp.
	single := `{"id":"demo-1","version":"1.1.0","questions":[{"text":"Pick one?","options":[{"label":"A","best":true},{"label":"B"}]}]}`
	list, err := previewAsksFile([]byte(single))
	if err != nil || len(list) != 1 || list[0].ID != "demo-1" || list[0].Lead != "pan" || list[0].Asked.IsZero() {
		t.Fatalf("single ask parse failed: err=%v list=%+v", err, list)
	}

	// Array of asks.
	multi := `[{"id":"a1","questions":[{"text":"Q1","options":[{"label":"Yes"},{"label":"No"}]}]},{"id":"a2","lead":"pan","questions":[{"text":"Q2","options":[{"label":"X"},{"label":"Y"}]}]}]`
	list, err = previewAsksFile([]byte(multi))
	if err != nil || len(list) != 2 || list[0].ID != "a1" || list[1].ID != "a2" {
		t.Fatalf("array ask parse failed: err=%v list=%+v", err, list)
	}

	// Invalid asks are rejected.
	for _, bad := range []string{
		`{`,
		`[]`,
		`{"id":"../bad","questions":[{"text":"Q","options":[{"label":"A"},{"label":"B"}]}]}`,
		`{"id":"","questions":[{"text":"Q","options":[{"label":"A"},{"label":"B"}]}]}`,
		`{"id":"empty-q","questions":[]}`,
	} {
		if _, err := previewAsksFile([]byte(bad)); err == nil {
			t.Errorf("previewAsksFile(%s) accepted, want error", bad)
		}
	}

	// seedAsks writes normalized JSON files under <app>/mine/asks/<id>.json.
	writeFile(t, asksFile, single)
	p := &preview{app: t.TempDir()}
	if err := p.seedAsks(asksFile); err != nil {
		t.Fatalf("seedAsks failed: %v", err)
	}
	gotRaw, err := os.ReadFile(filepath.Join(p.app, "mine", "asks", "demo-1.json"))
	if err != nil {
		t.Fatalf("expected seeded ask file: %v", err)
	}
	var seeded ask
	if err := json.Unmarshal(gotRaw, &seeded); err != nil || seeded.ID != "demo-1" || seeded.Lead != "pan" || seeded.Asked.IsZero() {
		t.Fatalf("bad seeded ask json: err=%v ask=%+v", err, seeded)
	}
}
