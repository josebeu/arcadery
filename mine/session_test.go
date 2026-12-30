package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// JCK-047: tokens read by session instead of by folder.

// setHome makes dir the home folder: Windows reads USERPROFILE, everything else HOME. With only one of them
// set, a test would read and write the real home folder.
func setHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

// jsonIn is a path as it stands between the quotes of a JSON string: Windows' backslashes escaped.
func jsonIn(path string) string {
	quoted, _ := json.Marshal(path)
	return string(quoted[1 : len(quoted)-1])
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func claudeUsage(cwd, at, id string, in, cached, out int) string {
	return `{"type":"assistant","cwd":"` + jsonIn(cwd) + `","timestamp":"` + at + `","message":{"id":"` + id + `","usage":{"input_tokens":` +
		itoa(in) + `,"cache_creation_input_tokens":0,"cache_read_input_tokens":` + itoa(cached) + `,"output_tokens":` + itoa(out) + `}}}` + "\n"
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestSessionTokensClaudeCountsOnlyThatSessionAndItsSubagents(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, "proj")
	dir := filepath.Join(home, ".claude", "projects", "-proj")
	from := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	to := from.Add(time.Hour)
	writeFile(t, filepath.Join(dir, "s1.jsonl"),
		claudeUsage(proj, "2026-12-14T09:00:00Z", "m0", 999, 999, 999)+ // before the step
			claudeUsage(proj, "2026-12-14T10:05:00Z", "m1", 10, 100, 20))
	writeFile(t, filepath.Join(dir, "s1", "subagents", "a.jsonl"), claudeUsage(proj, "2026-12-14T10:10:00Z", "m2", 5, 50, 7))
	// Another session in the same project, at the same time: none of it counts.
	writeFile(t, filepath.Join(dir, "other.jsonl"), claudeUsage(proj, "2026-12-14T10:10:00Z", "m3", 7777, 7777, 7777))
	got := sessionTokensFrom(home, claude, "s1", from, to)
	if want := (tokenCount{Input: 15, Cached: 150, Output: 27}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got := sessionTokensFrom(home, claude, "", from, to); !got.zero() {
		t.Errorf("no session should count nothing, got %+v", got)
	}
}

func TestSessionTokensAntigravityCountsConversationAndChildren(t *testing.T) {
	home := t.TempDir()
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli")
	for _, c := range []string{"c1", "c2", "c3", "c4"} {
		os.MkdirAll(filepath.Join(agyDir, "brain", c, ".system_generated", "logs"), 0o755)
	}
	db := filepath.Join(agyDir, "conversation_summaries.db")
	sql := `create table conversation_summaries(conversation_id text, parent_conversation_id text, workspace_uris text, last_modified_time text);
insert into conversation_summaries values('c1', '', '["file:///p"]', '2026-12-14 10:15:00');
insert into conversation_summaries values('c2', 'c1', '[]', '2026-12-14 10:16:00');
insert into conversation_summaries values('c4', 'c2', '[]', '2026-12-14 10:16:00');
insert into conversation_summaries values('c3', '', '["file:///p"]', '2026-12-14 10:17:00');`
	if out, err := exec.Command(sqlite3Bin(t), db, sql).CombinedOutput(); err != nil {
		t.Fatalf("sqlite3: %v %s", err, out)
	}
	line := func(at string, in, cached, out int) string {
		return `{"type":"PLANNER_RESPONSE","created_at":"` + at + `","input_tokens":` + itoa(in) + `,"cache_read_tokens":` + itoa(cached) + `,"output_tokens":` + itoa(out) + "}\n"
	}
	tr := func(c string) string {
		return filepath.Join(agyDir, "brain", c, ".system_generated", "logs", "transcript.jsonl")
	}
	writeFile(t, tr("c1"), line("2026-12-14T09:00:00Z", 999, 999, 999)+line("2026-12-14T10:12:00Z", 300, 1000, 60))
	writeFile(t, tr("c2"), line("2026-12-14T10:13:00Z", 100, 400, 20))
	writeFile(t, tr("c4"), line("2026-12-14T10:14:00Z", 1, 2, 3))
	writeFile(t, tr("c3"), line("2026-12-14T10:14:00Z", 8888, 8888, 8888)) // same folder, another session
	from := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	got := sessionTokensFrom(home, agy, "c1", from, from.Add(time.Hour))
	if want := (tokenCount{Input: 401, Cached: 1402, Output: 83}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestSkillFingerprintFollowsItsFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "build-spec")
	writeFile(t, filepath.Join(dir, "SKILL.md"), "# Build\n\n1. Read.\n")
	writeFile(t, filepath.Join(dir, "agents", "x.yaml"), "a: 1\n")
	a := skillFingerprint(dir)
	if len(a) < 12 {
		t.Fatalf("fingerprint %q too short", a)
	}
	if b := skillFingerprint(dir); b != a {
		t.Errorf("same files, another fingerprint: %s %s", a, b)
	}
	writeFile(t, filepath.Join(dir, "SKILL.md"), "# Build\n\n1. Read it all.\n")
	if b := skillFingerprint(dir); b == a {
		t.Error("a changed line kept the same fingerprint")
	}
	writeFile(t, filepath.Join(dir, "SKILL.md"), "# Build\n\n1. Read.\n")
	if b := skillFingerprint(dir); b != a {
		t.Error("putting the line back should give the first fingerprint again")
	}
	if skillFingerprint(filepath.Join(dir, "missing")) != "" {
		t.Error("a missing skill has no fingerprint")
	}
}

func TestAgyTestPlugin(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	folder := t.TempDir()
	pluginsPath := filepath.Join(folder, ".agents", "plugins.json")

	// Missing scoped plugin: nothing written.
	if err := placeAgyTestPlugin(folder); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(pluginsPath); !os.IsNotExist(err) {
		t.Fatalf("expected no plugins.json when scoped plugin missing, got err=%v", err)
	}

	// Present scoped plugin: writes chrome-devtools-plugin entry.
	pluginDir := filepath.Join(home, ".gemini", "scoped-plugins", "chrome-devtools-plugin")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := placeAgyTestPlugin(folder); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(pluginsPath)
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"entries\": [\n    { \"path\": \"~/.gemini/scoped-plugins\", \"include_only\": [\"chrome-devtools-plugin\"] }\n  ]\n}\n"
	if string(data) != want {
		t.Fatalf("plugins.json = %q, want %q", data, want)
	}

	// restoreSkill only mounts it for agy test steps, never build/review.
	initGit := func(dir string) {
		t.Helper()
		if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
			t.Fatalf("git init: %v %s", err, out)
		}
	}
	skillSrc := filepath.Join(home, ".config", "herdr-app", "mine", "skills", "build-spec")
	writeFile(t, filepath.Join(skillSrc, "SKILL.md"), "# Build\n")
	for _, step := range []string{"build", "review"} {
		f := t.TempDir()
		initGit(f)
		s := &session{Harness: agy, Step: step, Skill: "build-spec", Folder: f, Skills: skillCopy(f, "build-spec")}
		w := &workflow{r: &run{Sessions: []*session{s}}}
		if err := w.restoreSkill(s); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if _, err := os.Stat(filepath.Join(f, ".agents", "plugins.json")); !os.IsNotExist(err) {
			t.Fatalf("%s step must not get plugins.json, got err=%v", step, err)
		}
	}

	// agy test step gets it on restoreSkill and removes it on dropSkill.
	tf := t.TempDir()
	initGit(tf)
	ts := &session{Harness: agy, Step: "test", Skill: "build-spec", Folder: tf, Skills: skillCopy(tf, "build-spec")}
	tw := &workflow{r: &run{Sessions: []*session{ts}}}
	if err := tw.restoreSkill(ts); err != nil {
		t.Fatalf("test: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tf, ".agents", "plugins.json")); err != nil {
		t.Fatalf("test step missing plugins.json: %v", err)
	}
	tw.dropSkill(ts)
	if _, err := os.Stat(filepath.Join(tf, ".agents", "plugins.json")); !os.IsNotExist(err) {
		t.Fatalf("dropSkill did not remove plugins.json, got err=%v", err)
	}
}

func TestReviewCopiesAndDropsHumanizer(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	skills := filepath.Join(home, ".config", "herdr-app", "mine", "skills")
	writeFile(t, filepath.Join(skills, "adversarial-review", "SKILL.md"), "# Review\n")
	writeFile(t, filepath.Join(skills, "humanizer", "SKILL.md"), "# Humanizer\n")
	initGit := func(dir string) {
		t.Helper()
		if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
			t.Fatalf("git init: %v %s", err, out)
		}
	}

	// Build step does not copy humanizer or mention it in skillLine.
	bf := t.TempDir()
	initGit(bf)
	bs := &session{Harness: claude, Step: "build", Skill: "adversarial-review", Folder: bf, Skills: skillCopy(bf, "adversarial-review")}
	bw := &workflow{r: &run{Sessions: []*session{bs}}}
	if err := bw.restoreSkill(bs); err != nil {
		t.Fatalf("build restoreSkill: %v", err)
	}
	if _, err := os.Stat(filepath.Join(bf, copyDir, "skills", "humanizer", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatalf("build step must not copy humanizer, err=%v", err)
	}
	if strings.Contains(skillLine(bs), "humanizer") {
		t.Fatalf("build skillLine should not mention humanizer: %q", skillLine(bs))
	}

	// Review step copies humanizer beside adversarial-review, mentions it in skillLine, and drops both on cleanup.
	rf := t.TempDir()
	initGit(rf)
	rs := &session{Harness: claude, Step: "review", Skill: "adversarial-review", Folder: rf, Skills: skillCopy(rf, "adversarial-review")}
	rw := &workflow{r: &run{Sessions: []*session{rs}}}
	if err := rw.restoreSkill(rs); err != nil {
		t.Fatalf("review restoreSkill: %v", err)
	}
	wantHumanizer := filepath.Join(rf, copyDir, "skills", "humanizer", "SKILL.md")
	if _, err := os.Stat(wantHumanizer); err != nil {
		t.Fatalf("review step missing humanizer copy: %v", err)
	}
	if !strings.Contains(skillLine(rs), wantHumanizer) {
		t.Fatalf("review skillLine missing %q: %q", wantHumanizer, skillLine(rs))
	}
	rw.dropSkill(rs)
	if _, err := os.Stat(filepath.Join(rf, copyDir)); !os.IsNotExist(err) {
		t.Fatalf("dropSkill left %s behind, err=%v", copyDir, err)
	}
}
