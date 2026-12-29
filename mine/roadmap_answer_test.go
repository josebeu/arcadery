package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// JCK-043: `answer`, and who may move a stage while a runner carries the version.

const going = `{
  "current": "1.0.0",
  "versions": [
    {"version": "1.0.0", "status": "current", "specs": []},
    {"version": "1.1.0", "status": "planned", "ready": true, "specs": [
      {"id": "AB-1", "status": "pending", "title": "It greets", "description": "Requirements (RFC 2119 / RFC 8174):\n- It MUST greet the caller.\n\nDefinition of Done:\n- Test passes.", "proof": "GIVEN input, WHEN run, THEN it greets.", "solution": "echo", "risk": "normal", "touches": ["x"]}]}
  ]
}
`

func projectWith(t *testing.T, text string) string {
	t.Helper()
	dir := cleanPath(t.TempDir())
	writeFile(t, filepath.Join(dir, "roadmap.json"), text)
	return dir
}

func readRoadmap(t *testing.T, dir string) *object {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(dir, "roadmap.json"))
	if err != nil {
		t.Fatal(err)
	}
	return load(t, string(text))
}

func TestAnswerIsKeptOnTheVersion(t *testing.T) {
	setHome(t, t.TempDir())
	dir := projectWith(t, going)
	if err := roadmap([]string{"answer", "1.1.0", "go", "Mind the login", "--folder", dir}); err != nil {
		t.Fatal(err)
	}
	v, _ := version(readRoadmap(t, dir), "1.1.0")
	a, _ := v.get("answer").(*object)
	if a == nil || a.text("say") != "go" || a.text("text") != "Mind the login" {
		t.Errorf("kept %v", a)
	}
	if v.get("stage") != nil || v.get("ready") != true {
		t.Error("an answer is no stage, and the version stays ready")
	}
	for _, bad := range [][]string{
		{"answer", "1.1.0", "maybe", "x"}, {"answer", "1.1.0", "stop", " "}, {"answer", "1.1.0", "stop"},
		{"answer", "9.9.9", "go", "x"}, {"answer", "1.0.0", "go", "shipped already"},
	} {
		if err := roadmap(append(bad, "--folder", dir)); err == nil {
			t.Errorf("took %q", bad)
		}
	}
}

// A process that holds a run, as a runner does: it writes the run file with itself in it, and lives
// until it is killed.
func TestHelperHoldsARun(t *testing.T) {
	folder := os.Getenv("HOLD_RUN")
	if folder == "" {
		t.Skip("only as a child of another test")
	}
	r := &run{Folder: folder, Version: "1.1.0", Pid: os.Getpid(), Began: beganAt(os.Getpid()), Worktree: os.Getenv("HOLD_TREE"), State: "running"}
	if err := r.save(); err != nil {
		t.Fatal(err)
	}
	fmt.Println("holding")
	time.Sleep(time.Minute)
}

func holdRun(t *testing.T, folder, tree string) (kill func()) {
	t.Helper()
	c := exec.Command(os.Args[0], "-test.run=^TestHelperHoldsARun$", "-test.v")
	c.Env = append(os.Environ(), "HOLD_RUN="+folder, "HOLD_TREE="+tree)
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	for lines.Scan() && !strings.Contains(lines.Text(), "holding") {
	}
	done := false
	kill = func() {
		if !done {
			done = true
			c.Process.Kill()
			c.Wait()
		}
	}
	t.Cleanup(kill)
	return kill
}

func TestStageIsRefusedWhileARunnerLives(t *testing.T) {
	setHome(t, t.TempDir())
	dir := projectWith(t, strings.Replace(going, `"ready": true`, `"ready": true, "stage": {"at": "build", "round": 1, "since": "2026-12-14T10:00:00Z"}`, 1))
	tree := projectWith(t, readFile(t, filepath.Join(dir, "roadmap.json")))
	kill := holdRun(t, dir, tree)
	before := readFile(t, filepath.Join(dir, "roadmap.json"))
	for _, words := range [][]string{{"stage", "1.1.0", "review"}, {"rollback", "1.1.0", "--why", "x"}} {
		err := roadmap(append(words, "--folder", dir))
		if err == nil || !strings.Contains(err.Error(), "runner") {
			t.Errorf("%v: %v", words, err)
		}
	}
	if err := roadmap([]string{"stage", "1.1.0", "review", "--folder", tree}); err == nil {
		t.Error("a session moved the stage in its own worktree's copy")
	}
	if readFile(t, filepath.Join(dir, "roadmap.json")) != before {
		t.Error("the refused command changed the file")
	}
	// What the shepherd still has to do while it runs.
	for _, words := range [][]string{{"answer", "1.1.0", "go", "fine"}, {"draft", "An idea"}, {"check"}} {
		if err := roadmap(append(words, "--folder", dir)); err != nil {
			t.Errorf("%v: %v", words, err)
		}
	}
	kill()
	if err := roadmap([]string{"stage", "1.1.0", "review", "--folder", dir}); err != nil {
		t.Errorf("still refused once the runner is gone: %v", err)
	}
}

// A number is used again: another program with the runner's old one is not the runner.
func TestAnotherProcessWithTheSameNumberIsNotTheRunner(t *testing.T) {
	r := &run{Pid: os.Getpid(), Began: "Mon Jan  1 00:00:00 2001"}
	if r.alive() {
		t.Error("took this process for a runner that began in 2001")
	}
	r.Began = beganAt(os.Getpid())
	if r.Began == "" || !r.alive() {
		t.Errorf("doesn't know this process (%q)", r.Began)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// JCK-047: the sessions the runner names become the entry's `by`, and its tokens their sum.
func TestStepNamesItsSessions(t *testing.T) {
	r := load(t, going)
	clock := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	everything := func(from, to time.Time) tokenCount { return tokenCount{Input: 1_000_000} }
	if _, err := stage(r, "1.1.0", "build", "", "", false, clock, everything); err != nil {
		t.Fatal(err)
	}
	v, _ := version(r, "1.1.0")
	st := v.get("stage").(*object)
	who := func(in, cached, out int64) *object {
		b, tok := &object{}, &object{}
		tok.set("input", in)
		tok.set("cached", cached)
		tok.set("output", out)
		b.set("skill", "build-spec")
		b.set("tokens", tok)
		return b
	}
	st.set("by", []any{who(1, 2, 3), who(10, 20, 30)})
	if _, err := stage(r, "1.1.0", "review", "", "", false, clock.Add(time.Minute), everything); err != nil {
		t.Fatal(err)
	}
	r = load(t, string(r.bytes()))
	v, _ = version(r, "1.1.0")
	h := v.objects("history")[0]
	if len(h.objects("by")) != 2 || h.objects("by")[0].text("skill") != "build-spec" {
		t.Errorf("by: %s", r.bytes())
	}
	if got := tokensOf(h); got != (tokenCount{Input: 11, Cached: 22, Output: 33}) {
		t.Errorf("tokens %+v, want the sum of `by`", got)
	}
	if v.get("stage").(*object).get("by") != nil {
		t.Error("the next step already has sessions")
	}
	// The next one is done by hand: recorded as before.
	if _, err := stage(r, "1.1.0", "test", "abcdef1", "", false, clock.Add(2*time.Minute), everything); err != nil {
		t.Fatal(err)
	}
	if h := v.objects("history")[1]; h.get("by") != nil || tokensOf(h).Input != 1_000_000 {
		t.Error("a step without the runner is recorded as before")
	}
}

func TestFillTokensLeavesNamedSessionsAlone(t *testing.T) {
	text := strings.Replace(going, `"ready": true`, `"history": [
	  {"step": "build", "started": "2026-12-14T10:00:00Z", "ended": "2026-12-14T10:05:00Z", "by": [{"skill": "build-spec"}]},
	  {"step": "review", "started": "2026-12-14T10:05:00Z", "ended": "2026-12-14T10:06:00Z"}]`, 1)
	r := load(t, text)
	n, _ := fillTokens(r, func(from, to time.Time) tokenCount { return tokenCount{Input: 5} })
	v, _ := version(r, "1.1.0")
	if n != 1 || v.objects("history")[0].get("tokens") != nil || v.objects("history")[1].get("tokens") == nil {
		t.Errorf("filled %d: %s", n, r.bytes())
	}
}

// Several at once, as the runner, the shepherd and the Roadmap are: nobody's change is lost.
func TestRoadmapChangesAtOnce(t *testing.T) {
	setHome(t, t.TempDir())
	dir := projectWith(t, going)
	var all sync.WaitGroup
	for i := range 12 {
		all.Go(func() {
			if err := roadmap([]string{"draft", fmt.Sprintf("Idea number %d.", i), "--folder", dir}); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	text := readFile(t, filepath.Join(dir, "roadmap.json"))
	for i := range 12 {
		if !strings.Contains(text, fmt.Sprintf("Idea number %d.", i)) {
			t.Errorf("idea %d is lost", i)
		}
	}
}

// An editor or an agent doesn't ask for the lock: what it wrote stays, and the change is made on it.
func TestChangeRoadmapTriesAgain(t *testing.T) {
	dir := projectWith(t, going)
	path := filepath.Join(dir, "roadmap.json")
	change := func(tries int) (int, error) {
		n := 0
		return n, changeRoadmap(path, tries, time.Now, func(time.Duration) {}, func(r *object) (bool, error) {
			if n++; n == 1 {
				writeFile(t, path, strings.Replace(readFile(t, path), "{", `{"editor": "here",`, 1))
			}
			_, err := answer(r, "1.1.0", "go", "fine", time.Now())
			return true, err
		})
	}
	if _, err := change(0); err != errMeanwhile {
		t.Errorf("%v", err)
	}
	writeFile(t, path, going)
	if _, err := change(20); err != nil {
		t.Fatal(err)
	}
	if text := readFile(t, path); !strings.Contains(text, `"editor"`) || !strings.Contains(text, `"answer"`) {
		t.Errorf("one of the two is lost: %s", text)
	}
}

// A step done without the runner names its sessions in the shape the runner records.
func TestWorkedNamesASessionByHand(t *testing.T) {
	setHome(t, t.TempDir()) // not the skills of whoever runs the test
	writeFile(t, filepath.Join(mineDir(), "skills", "build-spec", "SKILL.md"), "---\nname: build-spec\n---\n")
	r := load(t, going)
	clock := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	none := func(from, to time.Time) tokenCount { return tokenCount{Input: 1_000_000} }
	flags := map[string]string{"session": "s1", "skill": "build-spec", "model": "claude-opus-5-6", "verdict": "BUILT", "mode": "code"}
	n := tokenCount{Input: 1, Cached: 2, Output: 3}
	used := func(agent, id string, from time.Time) (tokenCount, error) {
		if want := map[string]string{"s1": claude, "s2": codexCLI}[id]; agent != want || !from.Equal(clock) {
			t.Errorf("counted %s from %v", agent, from)
		}
		return n, nil
	}
	if _, err := worked(r, "1.1.0", flags, used); err == nil {
		t.Error("no step is under way yet")
	}
	if _, err := stage(r, "1.1.0", "build", "", "", false, clock, none); err != nil {
		t.Fatal(err)
	}
	for _, in := range []int64{1, 5} { // the second time replaces the first
		n.Input = in
		if _, err := worked(r, "1.1.0", flags, used); err != nil {
			t.Fatal(err)
		}
	}
	flags["session"], flags["harness"] = "s2", codexCLI
	if _, err := worked(r, "1.1.0", flags, used); err != nil {
		t.Fatal(err)
	}
	n = tokenCount{}
	if _, err := worked(r, "1.1.0", flags, used); err == nil {
		t.Error("a session that used nothing is a wrong id")
	}
	if _, err := stage(r, "1.1.0", "review", "", "", false, clock.Add(time.Minute), none); err != nil {
		t.Fatal(err)
	}
	v, _ := version(r, "1.1.0")
	h := v.objects("history")[0]
	by := h.objects("by")
	if len(by) != 2 || by[0].text("mode") != "code" || by[0].text("verdict") != "BUILT" || by[0].text("fingerprint") == "" {
		t.Errorf("by: %s", r.bytes())
	}
	if got := tokensOf(h); got != (tokenCount{Input: 10, Cached: 4, Output: 6}) {
		t.Errorf("tokens %+v, want the sum of both", got)
	}
}
