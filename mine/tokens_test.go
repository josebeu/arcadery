package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestStepTokensFromAllAgents(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, "proj")
	wt := filepath.Join(home, "proj-wt")
	other := filepath.Join(home, "other")
	for _, d := range []string{proj, wt, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	roots := []string{cleanPath(proj), cleanPath(wt)}
	from := time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 12, 22, 30, 0, 0, time.UTC)

	// 1. Claude Code: main session in proj (with duplicate message.id + out-of-window line),
	//    subagent in wt, and another session in other (must be ignored).
	claudeDir := filepath.Join(home, ".claude", "projects", "-proj")
	claudeSub := filepath.Join(claudeDir, "s1", "subagents")
	os.MkdirAll(claudeSub, 0o755)
	os.WriteFile(filepath.Join(claudeDir, "s1.jsonl"), []byte(
		`{"type":"assistant","cwd":"`+jsonIn(proj)+`","timestamp":"2026-12-12T21:55:00Z","message":{"id":"m0","usage":{"input_tokens":999,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":999}}}`+"\n"+
			`{"type":"assistant","cwd":"`+jsonIn(proj)+`","timestamp":"2026-12-12T22:05:00Z","message":{"id":"m1","usage":{"input_tokens":10,"cache_creation_input_tokens":100,"cache_read_input_tokens":500,"output_tokens":20}}}`+"\n"+
			`{"type":"assistant","cwd":"`+jsonIn(proj)+`","timestamp":"2026-12-12T22:05:01Z","message":{"id":"m1","usage":{"input_tokens":10,"cache_creation_input_tokens":100,"cache_read_input_tokens":500,"output_tokens":50}}}`+"\n",
	), 0o644)
	os.WriteFile(filepath.Join(claudeSub, "a1.jsonl"), []byte(
		`{"type":"assistant","cwd":"`+jsonIn(wt)+`/sub","timestamp":"2026-12-12T22:10:00Z","message":{"id":"m2","usage":{"input_tokens":30,"cache_creation_input_tokens":0,"cache_read_input_tokens":200,"output_tokens":40}}}`+"\n",
	), 0o644)
	os.WriteFile(filepath.Join(claudeDir, "other.jsonl"), []byte(
		`{"type":"assistant","cwd":"`+jsonIn(other)+`","timestamp":"2026-12-12T22:10:00Z","message":{"id":"m3","usage":{"input_tokens":9999,"cache_creation_input_tokens":0,"cache_read_input_tokens":9999,"output_tokens":9999}}}`+"\n",
	), 0o644)
	// Claude expected: input = (10+100) + 30 = 140, cached = 500 + 200 = 700, output = 50 + 40 = 90.

	// 2. Antigravity: parent in proj + child subagent via parent_conversation_id, plus unrelated chat.
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli")
	os.MkdirAll(filepath.Join(agyDir, "brain", "c1", ".system_generated", "logs"), 0o755)
	os.MkdirAll(filepath.Join(agyDir, "brain", "c2", ".system_generated", "logs"), 0o755)
	os.MkdirAll(filepath.Join(agyDir, "brain", "c3", ".system_generated", "logs"), 0o755)
	db := filepath.Join(agyDir, "conversation_summaries.db")
	sql := `create table conversation_summaries(conversation_id text, parent_conversation_id text, workspace_uris text, last_modified_time text);
insert into conversation_summaries values('c1', '', '` + agyWorkspaces(proj) + `', '2026-12-12 22:15:00');
insert into conversation_summaries values('c2', 'c1', '[]', '2026-12-12 22:16:00');
insert into conversation_summaries values('c3', '', '` + agyWorkspaces(other) + `', '2026-12-12 22:17:00');`
	if out, err := exec.Command(sqlite3Bin(t), db, sql).CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 setup: %v %s", err, out)
	}
	os.WriteFile(filepath.Join(agyDir, "brain", "c1", ".system_generated", "logs", "transcript.jsonl"), []byte(
		`{"type":"PLANNER_RESPONSE","created_at":"2026-12-12T21:50:00Z","input_tokens":999,"cache_read_tokens":999,"output_tokens":999}`+"\n"+
			`{"type":"PLANNER_RESPONSE","created_at":"2026-12-12T22:12:00Z","input_tokens":300,"cache_read_tokens":1000,"output_tokens":60}`+"\n",
	), 0o644)
	os.WriteFile(filepath.Join(agyDir, "brain", "c2", ".system_generated", "logs", "transcript.jsonl"), []byte(
		`{"type":"PLANNER_RESPONSE","created_at":"2026-12-12T22:13:00Z","input_tokens":100,"cache_read_tokens":400,"output_tokens":20}`+"\n",
	), 0o644)
	os.WriteFile(filepath.Join(agyDir, "brain", "c3", ".system_generated", "logs", "transcript.jsonl"), []byte(
		`{"type":"PLANNER_RESPONSE","created_at":"2026-12-12T22:14:00Z","input_tokens":8888,"cache_read_tokens":8888,"output_tokens":8888}`+"\n",
	), 0o644)
	// Antigravity expected: input = 400, cached = 1400, output = 80.

	// 3. Codex: session in wt with pre-window baseline, in-window delta, and duplicate event.
	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "12")
	os.MkdirAll(codexDir, 0o755)
	os.WriteFile(filepath.Join(codexDir, "rollout-1.jsonl"), []byte(
		`{"timestamp":"2026-12-12T21:50:00Z","type":"session_meta","payload":{"cwd":"`+jsonIn(wt)+`"}}`+"\n"+
			`{"timestamp":"2026-12-12T21:55:00Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"cached_input_tokens":800,"output_tokens":100}}}}`+"\n"+
			`{"timestamp":"2026-12-12T22:20:00Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1500,"cached_input_tokens":1200,"output_tokens":170}}}}`+"\n"+
			`{"timestamp":"2026-12-12T22:20:01Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1500,"cached_input_tokens":1200,"output_tokens":170}}}}`+"\n",
	), 0o644)
	// Codex expected: dIn=500, dCached=400 => uncached input=100, cached=400, output=70.

	got := stepTokensFrom(home, roots, from, to)
	want := tokenCount{
		Input:  140 + 400 + 100,
		Cached: 700 + 1400 + 400,
		Output: 90 + 80 + 70,
	}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// Arcadery's folder is a git project that also holds shepherd homes, so what they
// spend there belongs to their own project and not to Arcadery's.
func TestArcaderyDoesNotCountItsLeads(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	app := filepath.Join(home, ".config", "herdr-app")
	pan := filepath.Join(app, "mine", "pan")
	ada := filepath.Join(app, "mine", "leads", "ada")
	alpha := filepath.Join(home, "alpha")
	wt := filepath.Join(home, "arcadery-wt")
	for _, d := range []string{pan, ada, alpha} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(ada, "lead.json"), []byte(`{"folder":"`+jsonIn(alpha)+`"}`), 0o644)
	os.WriteFile(filepath.Join(pan, "CLAUDE.md"), []byte("# Pan\n"), 0o644)
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-qm", "x"},
		{"worktree", "add", "-q", wt},
	} {
		if out, err := exec.Command("git", append([]string{"-C", app}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}

	logs := filepath.Join(home, ".claude", "projects", "p")
	os.MkdirAll(logs, 0o755)
	for name, s := range map[string]struct {
		cwd    string
		output string
	}{"pan": {pan, "1"}, "ada": {ada, "20"}, "worktree": {filepath.Join(wt, "mine", "pan"), "300"}} {
		os.WriteFile(filepath.Join(logs, name+".jsonl"), []byte(
			`{"type":"assistant","cwd":"`+jsonIn(s.cwd)+`","timestamp":"2026-12-12T22:10:00Z","message":{"id":"`+name+`","usage":{"output_tokens":`+s.output+`}}}`+"\n",
		), 0o644)
	}
	from := time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC)
	to := from.Add(30 * time.Minute)

	// Pan's own session and the one in a worktree elsewhere, not Ada's.
	if got := stepTokens(pan, from, to).Output; got != 301 {
		t.Errorf("Arcadery counted %d output tokens, want 301", got)
	}
	if got := stepTokens(alpha, from, to).Output; got != 20 {
		t.Errorf("Alpha counted %d output tokens, want 20", got)
	}
}

func TestArcaderyProjectRootsBothDirections(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	app := filepath.Join(home, ".config", "herdr-app")
	pan := filepath.Join(app, "mine", "pan")
	ada := filepath.Join(app, "mine", "leads", "ada")
	ben := filepath.Join(app, "mine", "leads", "ben")
	alpha := filepath.Join(home, "alpha")
	beta := filepath.Join(home, "beta")
	wt := filepath.Join(home, "arcadery-wt")
	for _, d := range []string{pan, ada, ben, alpha, beta} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(ada, "lead.json"), []byte(`{"folder":"`+jsonIn(alpha)+`"}`), 0o644)
	os.WriteFile(filepath.Join(ben, "lead.json"), []byte(`{"folder":"`+jsonIn(beta)+`"}`), 0o644)
	os.WriteFile(filepath.Join(pan, "CLAUDE.md"), []byte("# Pan\n"), 0o644)
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-qm", "x"},
		{"worktree", "add", "-q", wt},
	} {
		if out, err := exec.Command("git", append([]string{"-C", app}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}

	logs := filepath.Join(home, ".claude", "projects", "p")
	os.MkdirAll(logs, 0o755)
	sessions := map[string]struct {
		cwd    string
		output string
	}{
		"pan-main":     {pan, "1"},
		"wt-builder":   {wt, "20"},
		"wt-pan":       {filepath.Join(wt, "mine", "pan"), "300"},
		"ada-main":     {ada, "4000"},
		"ben-main":     {ben, "50000"},
		"ada-wt-leads": {filepath.Join(wt, "mine", "leads", "ada"), "600000"},
		"ben-wt-leads": {filepath.Join(wt, "mine", "leads", "ben"), "7000000"},
	}
	for name, s := range sessions {
		os.WriteFile(filepath.Join(logs, name+".jsonl"), []byte(
			`{"type":"assistant","cwd":"`+jsonIn(s.cwd)+`","timestamp":"2026-12-12T22:10:00Z","message":{"id":"`+name+`","usage":{"output_tokens":`+s.output+`}}}`+"\n",
		), 0o644)
	}
	from := time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC)
	to := from.Add(30 * time.Minute)

	// Arcadery asked from main checkout AND from worktree/mine/pan:
	// must count pan-main (1) + wt-builder (20) + wt-pan (300) = 321,
	if sc := projectRoots(pan); !slices.Contains(sc.include, cleanPath(filepath.Join(home, ".cache", "mine", "pan-cwd"))) {
		t.Fatalf("projectRoots(pan) missing pan-cwd: %v", sc.include)
	}
	// and exclude all mine/leads sessions in both main and worktree.
	for _, dir := range []string{pan, filepath.Join(wt, "mine", "pan")} {
		if got := stepTokens(dir, from, to).Output; got != 321 {
			t.Errorf("stepTokens(%s) = %d, want 321", dir, got)
		}
	}
	if got := stepTokens(alpha, from, to).Output; got != 4000 {
		t.Errorf("Alpha counted %d output tokens, want 4000", got)
	}
	if got := stepTokens(beta, from, to).Output; got != 50000 {
		t.Errorf("Beta counted %d output tokens, want 50000", got)
	}
}

// JCK-063 (e): a Grok session's tokens come from `grok usage <id>`, by the turns in the
// window; when they cannot be read the count is marked unread, never a silent 0.
func TestGrokSessionTokens(t *testing.T) {
	orig := grokSessionUsage
	t.Cleanup(func() { grokSessionUsage = orig })
	usage := []byte(`{"session":{"inputTokens":999,"cachedReadTokens":888,"outputTokens":777},"turns":[
		{"endedAt":"2026-12-12T21:00:00Z","inputTokens":3,"cachedReadTokens":2,"outputTokens":3},
		{"endedAt":"2026-12-12T22:05:00Z","inputTokens":110,"cachedReadTokens":100,"outputTokens":20},
		{"endedAt":"2026-12-12T22:10:00Z","inputTokens":330,"cachedReadTokens":300,"outputTokens":40}]}`)
	grokSessionUsage = func(context.Context, string) ([]byte, error) { return usage, nil }
	from := time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC)
	to := from.Add(30 * time.Minute)
	if got, want := grokSessionTokens("some-uuid", from, to), (tokenCount{Input: 40, Cached: 400, Output: 60}); got != want {
		t.Errorf("grok tokens %+v, want %+v (the session totals are not the window's; inputTokens includes cachedReadTokens)", got, want)
	}
	// Without turns, session totals also subtract cachedReadTokens from inputTokens.
	grokSessionUsage = func(context.Context, string) ([]byte, error) {
		return []byte(`{"session":{"inputTokens":999,"cachedReadTokens":888,"outputTokens":777}}`), nil
	}
	if got, want := grokSessionTokens("some-uuid", from, to), (tokenCount{Input: 111, Cached: 888, Output: 777}); got != want {
		t.Errorf("grok session-only tokens %+v, want %+v", got, want)
	}
	grokSessionUsage = func(context.Context, string) ([]byte, error) { return nil, errors.New("no route") }
	if got := grokSessionTokens("some-uuid", from, to); !got.Unread || !got.zero() {
		t.Errorf("unread grok tokens %+v, want Unread with no counts", got)
	}
	if got := grokSessionTokens("", from, to); !got.Unread {
		t.Errorf("no id: %+v, want Unread", got)
	}
	if tc := (tokenCount{Unread: true}).object(); tc.get("unread") != true {
		t.Errorf("unread object %s lacks the mark", tc.bytes())
	}
	if got := tokensOf(func() *object { o := &object{}; o.set("tokens", tokenCount{Unread: true}.object()); return o }()); !got.Unread {
		t.Errorf("tokensOf lost the unread mark: %+v", got)
	}
}

// OpenCode's export carries each assistant message's tokens: the window's sum is counted,
// and an unreadable export is marked, never a silent 0.
func TestOpencodeSessionTokens(t *testing.T) {
	orig := opencodeExportBytes
	t.Cleanup(func() { opencodeExportBytes = orig })
	export := []byte(`{"messages":[
		{"type":"assistant","time":{"created":1790000000000},"tokens":{"input":999,"output":999,"reasoning":0,"cache":{"read":999,"write":0}}},
		{"type":"assistant","time":{"created":1797312300000},"tokens":{"input":10,"output":20,"reasoning":5,"cache":{"read":100,"write":7}}},
		{"type":"assistant","time":{"created":1797312600000},"tokens":{"input":30,"output":40,"reasoning":0,"cache":{"read":300,"write":0}}}]}`)
	opencodeExportBytes = func(string) []byte { return export }
	from := time.UnixMilli(1797312000000)
	to := from.Add(30 * time.Minute)
	// Cache writes count as input and reasoning as output, as on Claude.
	if got, want := opencodeSessionTokens("ses_x", from, to), (tokenCount{Input: 47, Cached: 400, Output: 65}); got != want {
		t.Errorf("opencode tokens %+v, want %+v", got, want)
	}
	opencodeExportBytes = func(string) []byte { return nil }
	if got := opencodeSessionTokens("ses_x", from, to); !got.Unread {
		t.Errorf("no export: %+v, want Unread", got)
	}
}

func TestCodexSessionTokensAndFiles(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	id := "019a0000-0000-7000-8000-000000000121"
	dir := filepath.Join(home, ".codex", "sessions", "2026", "12", "21")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "rollout-2026-12-21T12-00-00-"+id+".jsonl")
	from := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	to := from.Add(30 * time.Minute)
	lines := strings.Join([]string{
		`{"type":"session_meta","timestamp":"2026-12-21T12:00:00Z","payload":{"cwd":"/some/other/worktree"}}`,
		`{"type":"event_msg","timestamp":"2026-12-21T12:05:00Z","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":150,"cached_input_tokens":100,"output_tokens":20}}}}`,
		`{"type":"event_msg","timestamp":"2026-12-21T12:10:00Z","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":450,"cached_input_tokens":300,"output_tokens":60}}}}`,
		`{"type":"event_msg","timestamp":"2026-12-21T12:45:00Z","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":999,"cached_input_tokens":800,"output_tokens":99}}}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	files := sessionFiles(home, codexCLI, id)
	if len(files) != 1 || files[0] != path {
		t.Fatalf("sessionFiles(codex) = %v, want [%s]", files, path)
	}
	// Delta inside window: (150-100) + (300-200) = 150 input, 300 cached, 60 output.
	got := sessionTokens(codexCLI, id, from, to)
	want := tokenCount{Input: 150, Cached: 300, Output: 60}
	if got != want {
		t.Errorf("sessionTokens(codex) = %+v, want %+v", got, want)
	}
	w := &workflow{}
	if w.lastWrite(&session{Harness: codexCLI, ID: id}).IsZero() {
		t.Error("lastWrite(codex) returned zero")
	}
}

// agyWorkspaces is a conversation's workspace_uris as Antigravity keeps them: a JSON list of folder
// URIs, file:///path on Unix and file:///C:/path on Windows, quoted for the SQL that stores it.
func agyWorkspaces(folders ...string) string {
	uris := make([]string, 0, len(folders))
	for _, f := range folders {
		u := url.URL{Scheme: "file", Path: filepath.ToSlash(f)}
		if !strings.HasPrefix(u.Path, "/") {
			u.Path = "/" + u.Path
		}
		uris = append(uris, u.String())
	}
	b, _ := json.Marshal(uris)
	return string(b)
}

// A file URI names a folder as the system writes paths. The Windows forms are read on any system.
func TestFileURIPathOnEachSystem(t *testing.T) {
	for _, c := range []struct {
		goos, raw, want string
		ok              bool
	}{
		{"windows", "file:///C:/Work/app", "C:\\Work\\app", true},
		{"windows", "file:///c:/Work/app", "C:\\Work\\app", true},
		{"windows", "file:///c%3A/x", "C:\\x", true},
		{"windows", "file:///C%3a/My%20Docs", "C:\\My Docs", true},
		{"windows", "file:///C:/", "C:\\", true},
		{"windows", "file:///C:", "C:\\", true},
		{"windows", "file://localhost/D:/x", "D:\\x", true},
		{"windows", "file://C:/x", "", false},
		{"windows", "file://server/share/x", "", false},
		{"windows", "file://C:\\x", "", false},
		{"windows", "https:///C:/x", "", false},
		{"unix", "file:///tmp/x", "/tmp/x", true},
		{"unix", "file:///", "/", true},
		{"unix", "file:///C:/x", "/C:/x", true},
		{"unix", "file:///c%3A/x", "/c:/x", true},
		{"unix", "file://localhost/tmp/x", "/tmp/x", true},
		{"unix", "file://C:/x", "", false},
	} {
		got, ok := fileURIPathOS(c.raw, c.goos)
		if got != c.want || ok != c.ok {
			t.Errorf("%s %q: got %q %v, want %q %v", c.goos, c.raw, got, ok, c.want, c.ok)
		}
	}
}

// A drive letter in another case is the same folder on Windows, and only there.
func TestUnderAnyFoldsWindowsDriveCase(t *testing.T) {
	roots := []string{"C:\\Work\\app"}
	if !underAnyFold("c:\\work\\app\\sub", roots, true, "\\") {
		t.Error("on Windows a drive letter in lower case should still be under the folder")
	}
	if underAnyFold("c:\\Work\\app\\sub", roots, false, "\\") {
		t.Error("without folding, a drive in another case should not match")
	}
	if underAnyFold("C:\\Work\\app2", roots, true, "\\") {
		t.Error("a sibling folder that shares a name's start must not match")
	}
	if !underAnyFold("/tmp/a/b", []string{"/tmp/a"}, false, "/") || underAnyFold("/tmp/ab", []string{"/tmp/a"}, false, "/") {
		t.Error("Unix paths match whole folder names only")
	}
}
