package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const plan = `{
  "project": "A & <B> é",
  "current": "1.0.0",
  "versions": [
    {
      "version": "1.0.0",
      "status": "current",
      "specs": []
    },
    {
      "version": "1.1.0",
      "status": "planned",
      "specs": [
        {
          "id": "AB-007",
          "status": "pending",
          "n": 1.50
        }
      ]
    },
    {
      "version": "1.2.0",
      "status": "proposed",
      "specs": []
    }
  ]
}
`

func load(t *testing.T, text string) *object {
	t.Helper()
	r, err := parseOrdered([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestOrderedRoundTrip(t *testing.T) {
	if got := string(load(t, plan).bytes()); got != plan {
		t.Errorf("changed:\n%s", got)
	}
	if _, err := parseOrdered([]byte(plan + "x")); err == nil {
		t.Error("took text after the end")
	}
}

func TestProblems(t *testing.T) {
	if p := problems(load(t, plan)); p != nil {
		t.Errorf("%v", p)
	}
	for old, change := range map[string]string{
		`"current": "1.0.0"`:  `"current": "1.1.0"`,
		`"status": "current"`: `"status": "released"`,
		`"status": "planned"`: `"status": "soon"`,
		`"status": "pending"`: `"status": "blocked"`,
		`"version": "1.2.0"`:  `"version": "1.0.5"`,
		`"version": "1.1.0"`:  `"version": "1.1"`,
		`"id": "AB-007"`:      `"id": ""`,
	} {
		if p := problems(load(t, strings.Replace(plan, old, change, 1))); len(p) == 0 {
			t.Errorf("%s: not noticed", change)
		}
	}
}

func TestDraft(t *testing.T) {
	r := load(t, plan)
	if say, err := draft(r, " An  idea ", "because", ""); err != nil || say != "AB-008 is a draft in 1.2.0" {
		t.Errorf("%s %v", say, err)
	}
	if _, err := draft(r, "x", "", "1.0.0"); err == nil {
		t.Error("drafted into a shipped version")
	}
	// Nothing proposed ahead: a new version at the end.
	r = load(t, strings.Replace(plan, "proposed", "planned", 1))
	if say, err := draft(r, "x", "", ""); err != nil || say != "AB-008 is a draft in 1.3.0" {
		t.Errorf("%s %v", say, err)
	}
	if p := problems(r); p != nil {
		t.Errorf("%v", p)
	}
}

func TestStages(t *testing.T) {
	r := load(t, plan)
	clock := time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC)
	fakeCount := func(from, to time.Time) tokenCount {
		return tokenCount{Input: 1000, Cached: 5000, Output: 250}
	}
	step := func(to, commit string, again, ok bool) {
		t.Helper()
		clock = clock.Add(5 * time.Minute)
		if say, err := stage(r, "1.1.0", to, commit, "", again, clock, fakeCount); (err == nil) != ok {
			t.Errorf("%s: %q %v", to, say, err)
		}
	}
	step("build", "", false, false) // not groomed
	if _, err := ready(r, "1.1.0"); err == nil {
		t.Error("ready without proof")
	}
	spec := r.objects("versions")[1].objects("specs")[0]
	spec.set("description", "Requirements (RFC 2119 / RFC 8174):\n- It MUST show the output.\n\nDefinition of Done:\n- Test passes.")
	spec.set("proof", "GIVEN input, WHEN run, THEN it shows.")
	if _, err := ready(r, "1.1.0"); err == nil {
		t.Error("ready without a solution")
	}
	spec.set("solution", "reuse it")
	spec.set("risk", "normal")
	if _, err := ready(r, "1.1.0"); err == nil {
		t.Error("ready without saying what it touches")
	}
	spec.set("touches", []any{"src"})
	if _, err := ready(r, "1.1.0"); err != nil {
		t.Error(err)
	}
	// Failed the sanity check: flagged until it is ready again.
	if _, err := stage(r, "1.1.0", "plan", "", "", false, clock, fakeCount); err == nil {
		t.Error("flagged without a reason")
	}
	if _, err := stage(r, "1.1.0", "plan", "", "too vague", false, clock, fakeCount); err != nil || r.objects("versions")[1].text("flagged") == "" {
		t.Error("not flagged", err)
	}
	step("build", "", false, false)
	if _, err := ready(r, "1.1.0"); err != nil || r.objects("versions")[1].get("flagged") != nil {
		t.Error("still flagged", err)
	}
	step("build", "", false, true)
	step("test", "abcdef1", false, false) // no review
	step("review", "", false, true)
	step("build", "", false, false) // loopback without --why must fail
	clock = clock.Add(5 * time.Minute)
	if _, err := stage(r, "1.1.0", "build", "", "review findings", false, clock, fakeCount); err != nil {
		t.Fatalf("round 2 loopback failed: %v", err)
	}
	step("review", "", false, true)
	step("test", "", false, false)
	step("test", "abcdef1", false, true)
	step("ship", "1234567", false, false) // another commit
	clock = clock.Add(5 * time.Minute)
	if _, err := stage(r, "1.1.0", "build", "", "test failed", false, clock, fakeCount); err != nil {
		t.Fatalf("round 3 loopback failed: %v", err)
	}
	step("review", "", false, true)
	clock = clock.Add(5 * time.Minute)
	if _, err := stage(r, "1.1.0", "build", "", "still failing", false, clock, fakeCount); err == nil {
		t.Error("allowed round 4 without --again")
	}
	if _, err := waiting(r, "1.1.0", "a decision"); err != nil {
		t.Error(err)
	}
	clock = clock.Add(5 * time.Minute)
	if _, err := stage(r, "1.1.0", "build", "", "person approved", true, clock, fakeCount); err != nil {
		t.Fatalf("round 4 with --again failed: %v", err)
	}
	step("review", "", false, true)
	step("test", "abcdef1", false, true)
	// Main moved before ship: re-review from test without burning a correction round.
	clock = clock.Add(5 * time.Minute)
	if _, err := stage(r, "1.1.0", "review", "", "rebased on main", false, clock, fakeCount); err != nil {
		t.Fatalf("re-review from test failed: %v", err)
	}
	step("test", "abcdef1", false, true)
	step("ship", "abcdef1234", false, true)
	step("live", "", false, true)
	step("retro", "", false, false) // spec not complete
	spec.set("status", "complete")
	// The round survives being written and read.
	r = load(t, string(r.bytes()))
	step("retro", "", false, true)
	step("done", "", false, true)
	if p := problems(r); p != nil || r.text("current") != "1.1.0" {
		t.Errorf("%v %s", p, r.text("current"))
	}
	hist := r.objects("versions")[1].objects("history")
	if len(hist) != 15 {
		t.Fatalf("got %d history entries, want 15", len(hist))
	}
	if hist[0].text("step") != "build" || hist[0].text("next") != "review" || hist[0].get("seconds") == nil {
		t.Errorf("bad first history entry: %s", string(hist[0].bytes()))
	}
	tok, _ := hist[0].get("tokens").(*object)
	if tok == nil || fmt.Sprint(tok.get("input")) != "1000" || fmt.Sprint(tok.get("cached")) != "5000" || fmt.Sprint(tok.get("output")) != "250" {
		t.Errorf("bad tokens in history: %s", string(hist[0].bytes()))
	}
	if hist[len(hist)-1].text("step") != "retro" || hist[len(hist)-1].text("next") != "done" {
		t.Errorf("bad last history entry: %s", string(hist[len(hist)-1].bytes()))
	}
	if !json.Valid(r.bytes()) {
		t.Error("not JSON")
	}
}

func TestRollback(t *testing.T) {
	r := load(t, plan)
	clock := time.Date(2026, 12, 13, 21, 0, 0, 0, time.UTC)
	spec := r.objects("versions")[1].objects("specs")[0]
	spec.set("description", "Requirements (RFC 2119 / RFC 8174):\n- It MUST show the output.\n\nDefinition of Done:\n- Test passes.")
	spec.set("proof", "GIVEN input, WHEN run, THEN it shows.")
	spec.set("solution", "build it")
	spec.set("risk", "normal")
	spec.set("touches", []any{"src"})
	if _, err := ready(r, "1.1.0"); err != nil {
		t.Fatal(err)
	}
	// Cannot roll back before it is live/current.
	if _, err := rollback(r, "1.1.0", "too early", false, clock, nil); err == nil {
		t.Error("rolled back a version that isn't live or current")
	}
	// Advance 1.1.0 all the way to done (current).
	for _, s := range []struct{ to, commit string }{
		{"build", ""}, {"review", ""}, {"test", "abcdef1"}, {"ship", "abcdef1"}, {"live", ""},
	} {
		clock = clock.Add(time.Minute)
		if _, err := stage(r, "1.1.0", s.to, s.commit, "", false, clock, nil); err != nil {
			t.Fatalf("%s: %v", s.to, err)
		}
	}
	spec.set("status", "complete")
	clock = clock.Add(time.Minute)
	if _, err := stage(r, "1.1.0", "retro", "", "", false, clock, nil); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(time.Minute)
	if _, err := stage(r, "1.1.0", "done", "", "", false, clock, nil); err != nil {
		t.Fatal(err)
	}
	if r.text("current") != "1.1.0" {
		t.Fatalf("current=%s, want 1.1.0", r.text("current"))
	}
	// Rollback requires --why.
	if _, err := rollback(r, "1.1.0", "", false, clock, nil); err == nil {
		t.Error("rolled back without --why")
	}
	// Rollback from done restores 1.0.0 as current, resets specs to in_progress, puts 1.1.0 in build from live.
	clock = clock.Add(time.Minute)
	say, err := rollback(r, "1.1.0", "unstyled SSR flash on cold load", false, clock, nil)
	if err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
	if !strings.Contains(say, "current is 1.0.0") {
		t.Errorf("unexpected message: %s", say)
	}
	if r.text("current") != "1.0.0" {
		t.Errorf("current=%s, want 1.0.0", r.text("current"))
	}
	if r.objects("versions")[0].text("status") != "current" {
		t.Errorf("1.0.0 status=%s, want current", r.objects("versions")[0].text("status"))
	}
	v11 := r.objects("versions")[1]
	if v11.text("status") != "planned" {
		t.Errorf("1.1.0 status=%s, want planned", v11.text("status"))
	}
	if spec.text("status") != "in_progress" {
		t.Errorf("spec status=%s, want in_progress", spec.text("status"))
	}
	st, _ := v11.get("stage").(*object)
	if st == nil || st.text("at") != "build" || st.text("from") != "live" || st.text("why") != "rollback: unstyled SSR flash on cold load" {
		t.Errorf("unexpected stage after rollback: %v", st)
	}
	if p := problems(r); p != nil {
		t.Errorf("roadmap invalid after rollback: %v", p)
	}
}

func TestMove(t *testing.T) {
	r := load(t, plan)
	for _, c := range []struct{ to, say string }{
		{"1.2.0", "AB-007 is in 1.2.0"},
		{"1.1.0", "AB-007 is in 1.1.0"}, // sooner isn't putting off
		{"1.2.0", "AB-007 is in 1.2.0. Put off 2 times: suggest to the person to drop it"},
	} {
		if say, err := move(r, "AB-007", c.to); err != nil || say != c.say {
			t.Errorf("%q %v", say, err)
		}
		r = load(t, string(r.bytes()))
	}
	for _, to := range []string{"1.0.0", "1.2.0", "9.0.0"} {
		if _, err := move(r, "AB-007", to); err == nil {
			t.Errorf("moved to %s", to)
		}
	}
}

func TestFillTokens(t *testing.T) {
	r := load(t, plan)
	v := r.objects("versions")[1]
	e1 := &object{}
	e1.set("step", "build")
	e1.set("started", "2026-12-13T08:00:00Z")
	e1.set("ended", "2026-12-13T08:10:00Z")
	e2 := &object{}
	e2.set("step", "review")
	e2.set("started", "2026-12-13T08:10:00Z")
	e2.set("ended", "2026-12-13T08:10:00Z") // 0s: skipped
	v.set("history", []any{e1, e2})

	n, _ := fillTokens(r, func(from, to time.Time) tokenCount {
		return tokenCount{Input: 500, Cached: 1200, Output: 100}
	})
	if n != 1 || e1.get("tokens") == nil || e2.get("tokens") != nil {
		t.Fatalf("got n=%d e1=%v e2=%v", n, e1.get("tokens"), e2.get("tokens"))
	}
	// Idempotent second run.
	if n2, _ := fillTokens(r, func(from, to time.Time) tokenCount {
		return tokenCount{Input: 500, Cached: 1200, Output: 100}
	}); n2 != 0 {
		t.Fatalf("second run filled %d, want 0", n2)
	}
}

// The planning mark says a version is being planned: the Roadmap shows it and Plan can't be pressed
// twice. A refused or no-op call leaves the roadmap as it was, byte for byte.
func TestPlanningMark(t *testing.T) {
	setHome(t, t.TempDir())
	run := func(dir string, args ...string) error { return roadmap(append(args, "--folder", dir)) }
	mark := func(dir string) string {
		v, err := version(load(t, readFile(t, filepath.Join(dir, "roadmap.json"))), "1.1.0")
		if err != nil {
			t.Fatal(err)
		}
		return v.text("planning")
	}
	dir := projectWith(t, going)
	file := filepath.Join(dir, "roadmap.json")
	was := readFile(t, file)
	for _, args := range [][]string{{"planning"}, {"planning", "1.0.0"}, {"planning", "9.9.9"}, {"ready", "1.1.0", "--over"}} {
		if run(dir, args...) == nil {
			t.Errorf("%v: accepted", args)
		}
		if readFile(t, file) != was {
			t.Fatalf("%v: changed the roadmap", args)
		}
	}
	// A version that has shipped or doesn't exist is refused with its reason, not with the usage.
	for _, name := range []string{"1.0.0", "9.9.9"} {
		if err := run(dir, "planning", name); err == nil || strings.HasPrefix(err.Error(), "usage") {
			t.Errorf("planning %s: %v", name, err)
		}
	}
	if err := run(dir, "planning", "1.1.0", "--over"); err != nil || readFile(t, file) != was {
		t.Errorf("--over with no mark: %v", err)
	}
	// Planning marks it with the time in UTC, and planning again renews the mark.
	if err := run(dir, "planning", "1.1.0"); err != nil {
		t.Fatal(err)
	}
	if at, err := time.Parse(time.RFC3339, mark(dir)); err != nil || !strings.HasSuffix(mark(dir), "Z") || time.Since(at) > time.Minute {
		t.Errorf("planning gave %q: %v", mark(dir), err)
	}
	old := projectWith(t, strings.Replace(going, `"ready": true,`, `"ready": true, "planning": "2000-01-01T00:00:00Z",`, 1))
	if err := run(old, "planning", "1.1.0"); err != nil {
		t.Fatal(err)
	}
	if at, err := time.Parse(time.RFC3339, mark(old)); err != nil || time.Since(at) > time.Minute {
		t.Errorf("planning again kept the old mark: %q %v", mark(old), err)
	}
	// A version that has begun, or has shipped, can't be planned; --over only clears a mark.
	begun := strings.Replace(going, `"ready": true,`, `"ready": true, "stage": {"at": "build", "round": 1, "since": "2026-12-12T22:00:00Z"},`, 1)
	begunDir := projectWith(t, begun)
	begunWas := readFile(t, filepath.Join(begunDir, "roadmap.json"))
	if err := run(begunDir, "planning", "1.1.0"); err == nil || strings.HasPrefix(err.Error(), "usage") || readFile(t, filepath.Join(begunDir, "roadmap.json")) != begunWas {
		t.Errorf("planned a version that has begun: %v", err)
	}
	if err := run(begunDir, "planning", "1.1.0", "--over"); err != nil || readFile(t, filepath.Join(begunDir, "roadmap.json")) != begunWas {
		t.Errorf("--over on a begun version with no mark: %v", err)
	}
	cleared := projectWith(t, strings.Replace(begun, `"ready": true,`, `"ready": true, "planning": "2000-01-01T00:00:00Z",`, 1))
	if err := run(cleared, "planning", "1.1.0", "--over"); err != nil || mark(cleared) != "" {
		t.Errorf("--over on a begun version: %v, mark %q", err, mark(cleared))
	}
	// Ready takes the mark away, and so do a build and a plan.
	unready := projectWith(t, strings.Replace(going, `"ready": true,`, `"planning": "2000-01-01T00:00:00Z",`, 1))
	if err := run(unready, "ready", "1.1.0"); err != nil || mark(unready) != "" {
		t.Errorf("ready: %v, mark %q", err, mark(unready))
	}
	marked := strings.Replace(going, `"ready": true,`, `"ready": true, "planning": "2000-01-01T00:00:00Z",`, 1)
	for _, next := range []string{"build", "plan"} {
		r := load(t, marked)
		why := ""
		if next == "plan" {
			why = "too vague"
		}
		if _, err := stage(r, "1.1.0", next, "", why, false, time.Now(), func(from, to time.Time) tokenCount { return tokenCount{} }); err != nil {
			t.Fatalf("%s: %v", next, err)
		}
		if v, _ := version(r, "1.1.0"); v.get("planning") != nil {
			t.Errorf("%s left the planning mark", next)
		}
	}
}

// A planning that isn't a time is a problem, as a broken date is.
func TestPlanningIsATime(t *testing.T) {
	for value, ok := range map[string]bool{`"2026-12-23T10:00:00Z"`: true, `"soon"`: false, `12`: false, `"2026-12-23"`: false} {
		text := strings.Replace(going, `"ready": true,`, `"ready": true, "planning": `+value+`,`, 1)
		if p := problems(load(t, text)); (p == nil) != ok {
			t.Errorf("planning %s: %v", value, p)
		}
	}
}

func TestRoadmapShow(t *testing.T) {
	r, err := parseOrdered([]byte(`{"versions":[{"version":"1.0.0","name":"One","status":"proposed","specs":[{"id":"X-1","title":"Do it","status":"pending","risk":"small","proof":"P","touches":["a.go"]},{"id":"X-2","title":"Other","status":"draft"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	one, err := show(r, "X-1")
	if err != nil || !strings.Contains(one, "X-1 (1.0.0, pending) Do it") || !strings.Contains(one, "PROOF: P") || !strings.Contains(one, "TOUCHES: [a.go]") || strings.Contains(one, "X-2") {
		t.Fatalf("spec: %v\n%s", err, one)
	}
	all, err := show(r, "1.0.0")
	if err != nil || !strings.Contains(all, "1.0.0 One (proposed)") || !strings.Contains(all, "X-2 (1.0.0, draft) Other") {
		t.Fatalf("version: %v\n%s", err, all)
	}
	if _, err := show(r, "nope"); err == nil {
		t.Fatal("an unknown id should fail")
	}
}

// JCK-063 (f): the per-step harness choice, kept at the top of roadmap.json.
func TestRoadmapHarness(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	dir := projectWith(t, going)
	run := func(args ...string) error {
		return roadmap(append(args, "--folder", dir))
	}
	if err := run("harness", "review", "grok"); err != nil {
		t.Fatal(err)
	}
	if err := run("harness", "build", "opencode"); err != nil {
		t.Fatal(err)
	}
	r := readRoadmap(t, dir)
	h, _ := r.get("harness").(*object)
	if h == nil || h.text("review") != "grok" || h.text("build") != "opencode" {
		t.Fatalf("harness field: %s", r.bytes())
	}
	if w := sStepHarness(t, dir, "review"); w != grokCLI {
		t.Errorf("review resolves to %s, want grok", w)
	}
	if err := run("harness", "review", "codex"); err != nil {
		t.Fatalf("harness review codex: %v", err)
	}
	if w := sStepHarness(t, dir, "review"); w != codexCLI {
		t.Errorf("review resolves to %s, want codex", w)
	}
	if err := run("harness", "review", "grok"); err != nil {
		t.Fatal(err)
	}
	for step, want := range map[[2]string]string{
		{"test", "grok"}:     "never runs on Grok",
		{"test", "opencode"}: "never runs on OpenCode",
		{"test", "codex"}:    "headless Chrome",
		{"build", "codex"}:   "blocks git commit in a worktree",
		{"bogus", "claude"}:  "there is no step",
		{"review", "else"}:   "isn't claude, agy, codex, grok, opencode or default",
	} {
		if err := run("harness", step[0], step[1]); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("harness %s %s: %v, want %q", step[0], step[1], err, want)
		}
	}
	if err := run("harness", "test", "codex"); err == nil || !strings.Contains(err.Error(), "seatbelt") {
		t.Errorf("harness test codex error should mention seatbelt: %v", err)
	}
	// When mine/on is codex with no roadmap.json override, only review runs on it.
	writeFile(t, filepath.Join(home, ".config/herdr-app/mine/on"), "codex\n")
	for step, want := range map[string]string{"build": claude, "review": codexCLI, "test": claude} {
		if got := stepHarness(load(t, going), step); got != want {
			t.Errorf("stepHarness(%s) with mine/on=codex = %s, want %s", step, got, want)
		}
	}
	writeFile(t, filepath.Join(home, ".config/herdr-app/mine/on"), "claude\n")
	if err := run("harness", "review", "default"); err != nil {
		t.Fatal(err)
	}
	r = readRoadmap(t, dir)
	if h, _ := r.get("harness").(*object); h == nil || h.text("review") != "" || h.text("build") != "opencode" {
		t.Fatalf("after default: %s", r.bytes())
	}
	if err := run("harness", "build", "default"); err != nil {
		t.Fatal(err)
	}
	if got := readRoadmap(t, dir).get("harness"); got != nil {
		t.Errorf("empty harness left behind: %v", got)
	}
	// A hand-edited field is called out by check, step by step.
	bad := load(t, strings.Replace(going, `"current": "1.0.0",`, `"current": "1.0.0", "harness": {"test": "grok", "bogus": "claude", "build": "codex", "review": "codex"},`, 1))
	joined := strings.Join(problems(bad), "\n")
	for _, want := range []string{"test step never runs on Grok", "build step never runs on Codex", `harness step "bogus"`} {
		if !strings.Contains(joined, want) {
			t.Errorf("problems lack %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "harness review") || strings.Contains(joined, "review step never") {
		t.Errorf("problems should allow codex for review:\n%s", joined)
	}
	badTestCodex := load(t, strings.Replace(going, `"current": "1.0.0",`, `"current": "1.0.0", "harness": {"test": "codex"},`, 1))
	if got := strings.Join(problems(badTestCodex), "\n"); !strings.Contains(got, "headless Chrome") || !strings.Contains(got, "seatbelt") {
		t.Errorf("problems for test=codex should mention headless Chrome and seatbelt:\n%s", got)
	}
}

func sStepHarness(t *testing.T, dir, step string) string {
	t.Helper()
	return stepHarness(readRoadmap(t, dir), step)
}

func TestReadyStandards(t *testing.T) {
	goodDesc := "Requirements (RFC 2119 / RFC 8174):\n- The system MUST validate inputs.\n\nDefinition of Done:\n- Unit tests pass."
	goodProof := "GIVEN valid inputs, WHEN checked, THEN validation passes."

	makeSpec := func(desc, proof string, dod []any) *object {
		r := load(t, plan)
		s := r.objects("versions")[1].objects("specs")[0]
		s.set("description", desc)
		s.set("proof", proof)
		s.set("solution", "implement cleanly")
		s.set("risk", "small")
		s.set("touches", []any{"src"})
		if dod != nil {
			s.set("dod", dod)
		}
		return r
	}

	// (a) lowercase 'must' only
	r := makeSpec("Requirements:\n- The system must validate inputs.\n\nDefinition of Done:\n- Tests pass.", goodProof, nil)
	if _, err := ready(r, "1.1.0"); err == nil || !strings.Contains(err.Error(), "RFC 2119") {
		t.Errorf("expected RFC 2119 error for lowercase must, got: %v", err)
	}

	// (b) 'MUST' only in proof with empty description
	r = makeSpec("", "GIVEN valid inputs, WHEN checked, THEN it MUST pass. Definition of Done: tests.", nil)
	if _, err := ready(r, "1.1.0"); err == nil || !strings.Contains(err.Error(), "RFC 2119") {
		t.Errorf("expected RFC 2119 error when description empty, got: %v", err)
	}

	// (c) missing uppercase GIVEN/WHEN/THEN in proof
	for _, badProof := range []string{
		"it works cleanly",
		"given x, when y, then z",
		"GIVEN x, WHEN y, it works",
		"WHEN y, THEN z",
	} {
		r = makeSpec(goodDesc, badProof, nil)
		if _, err := ready(r, "1.1.0"); err == nil || !strings.Contains(err.Error(), "GIVEN") {
			t.Errorf("expected GIVEN/WHEN/THEN error for %q, got: %v", badProof, err)
		}
	}

	// (d) missing Definition of Done (and no dod array)
	r = makeSpec("Requirements (RFC 2119 / RFC 8174):\n- The system MUST validate inputs.\n- Another line.", goodProof, nil)
	if _, err := ready(r, "1.1.0"); err == nil || !strings.Contains(err.Error(), "Definition of Done") {
		t.Errorf("expected Definition of Done error, got: %v", err)
	}

	// (d2) non-empty dod array satisfies Definition of Done
	r = makeSpec("Requirements (RFC 2119 / RFC 8174):\n- The system MUST validate inputs.\n- Another line.", goodProof, []any{"Unit tests pass"})
	if _, err := ready(r, "1.1.0"); err != nil {
		t.Errorf("expected ready with dod array to succeed, got: %v", err)
	}

	// (e) single-paragraph wall-of-text >300 chars with fewer than 2 newlines
	blob := "Requirements (RFC 2119 / RFC 8174): The system MUST validate every field carefully and reject malformed inputs cleanly across all boundaries without swallowing errors or silently falling back to unsafe defaults while keeping every error message clear and actionable for callers. Definition of Done: Unit tests cover every branch and pass completely."
	if len(blob) <= 300 {
		t.Fatalf("test fixture blob must be >300 chars, got %d", len(blob))
	}
	r = makeSpec(blob, goodProof, nil)
	if _, err := ready(r, "1.1.0"); err == nil || !strings.Contains(err.Error(), "multi-line") {
		t.Errorf("expected multi-line formatting error for blob, got: %v", err)
	}

	// (e2) >300 chars with >=2 newlines but no list item or heading
	plainLines := strings.Repeat("The system MUST validate every field carefully and reject malformed inputs cleanly across all boundaries.\n", 4) + "Definition of Done: done."
	r = makeSpec(plainLines, goodProof, nil)
	if _, err := ready(r, "1.1.0"); err == nil || !strings.Contains(err.Error(), "multi-line") {
		t.Errorf("expected structured formatting error when >300 chars lacks bullets/headings, got: %v", err)
	}

	// All four present -> ready succeeds
	r = makeSpec(goodDesc, goodProof, nil)
	if _, err := ready(r, "1.1.0"); err != nil {
		t.Errorf("expected ready to succeed with full standards, got: %v", err)
	}

	// Historical released/current versions without RFC 2119/GWT and draft specs still pass roadmap check.
	if p := problems(load(t, plan)); p != nil {
		t.Errorf("roadmap check failed on historical/draft specs: %v", p)
	}
}

func TestRoadmapPlanSend(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "roadmap.json"), plan)

	// 1) Fake held hc script: blocks until a release file appears, proving lockFolder is NOT held while waiting.
	binDir := t.TempDir()
	releaseFile := filepath.Join(dir, "release-hc")
	startedFile := filepath.Join(dir, "hc-started")
	writeHCShim(t, binDir, "held-hc",
		"ARCADERY_HELPER_STARTED="+startedFile,
		"ARCADERY_HELPER_RELEASE="+releaseFile,
	)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	// Start worker asynchronously in-process via runPlanSendWorker (matching detached --worker).
	done := make(chan error, 1)
	go func() {
		done <- runPlanSendWorker(dir, "1.1.0", "t1", "/plan-version 1.1.0", "Alpha", time.Now())
	}()

	// Wait until fake hc is running and state file is written.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(startedFile); err == nil {
			entries, err := planSendStatus(dir, time.Now())
			if err == nil && len(entries) == 1 && entries[0].Status == "sending" {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for held hc and sending state file")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// While hc is held, another roadmap draft (which acquires lockFolder) MUST NOT block.
	if err := roadmap([]string{"draft", "Non-blocking idea", "--folder", dir}); err != nil {
		t.Fatalf("roadmap draft blocked or failed while hc send was held: %v", err)
	}

	// Release hc; worker finishes, acquires lockFolder AFTER hc exits 0, and marks planning in roadmap.json.
	writeFile(t, releaseFile, "go\n")
	if err := <-done; err != nil {
		t.Fatalf("plan-send worker failed: %v", err)
	}
	r := readRoadmap(t, dir)
	if r.objects("versions")[1].text("planning") == "" {
		t.Error("expected planning mark in roadmap.json after hc exited 0")
	}
	entries, err := planSendStatus(dir, time.Now())
	if err != nil || len(entries) != 1 || entries[0].Status != "sent" {
		t.Fatalf("expected sent status entry, got %+v err=%v", entries, err)
	}

	// 2) Failing hc records the error reason and does NOT mark planning.
	writeFile(t, filepath.Join(dir, "roadmap.json"), plan)
	writeHCShim(t, binDir, "instant-fail", `ARCADERY_HELPER_STDERR={"error":{"kind":"timeout","message":"draft held too long"}}`)
	_ = runPlanSendWorker(dir, "1.1.0", "t1", "/plan-version 1.1.0", "Alpha", time.Now())
	if readRoadmap(t, dir).objects("versions")[1].text("planning") != "" {
		t.Error("planning should not be set when hc send failed")
	}
	entries, err = planSendStatus(dir, time.Now())
	if err != nil || len(entries) != 1 || entries[0].Status != "failed" || !strings.Contains(entries[0].Error, "draft held too long") {
		t.Fatalf("expected failed entry with reason, got %+v err=%v", entries, err)
	}

	// 3) --cancel stops a held worker and removes its state file.
	sleepCmd := helperSleepCmd(t)
	setDetached(sleepCmd)
	if err := sleepCmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sleepCmd.Wait() }()
	st := planSendState{
		Folder:    filepath.Clean(dir),
		Version:   "1.1.0",
		Terminal:  "t1",
		Command:   "/plan-version 1.1.0",
		Name:      "Alpha",
		Status:    "sending",
		PID:       sleepCmd.Process.Pid,
		StartedAt: time.Now().UnixMilli(),
	}
	if err := writePlanSendState(st); err != nil {
		t.Fatal(err)
	}
	if err := roadmap([]string{"plan-send", "1.1.0", "--cancel", "--folder", dir}); err != nil {
		t.Fatalf("--cancel failed: %v", err)
	}
	entries, _ = planSendStatus(dir, time.Now())
	if len(entries) != 0 {
		t.Errorf("expected 0 entries after --cancel, got %+v", entries)
	}

	// 4) Dead-PID and >600s expired state files are pruned on --status.
	deadSt := st
	deadSt.Version = "1.1.0"
	deadSt.PID = 99999999
	if err := writePlanSendState(deadSt); err != nil {
		t.Fatal(err)
	}
	oldSt := st
	oldSt.Version = "1.2.0"
	oldSt.PID = os.Getpid()
	oldSt.StartedAt = time.Now().Add(-605 * time.Second).UnixMilli()
	if err := writePlanSendState(oldSt); err != nil {
		t.Fatal(err)
	}
	entries, err = planSendStatus(dir, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("expected dead-PID and >600s entries pruned, got %+v", entries)
	}
	if matches, _ := filepath.Glob(filepath.Join(cacheDir(), "sending", "*.json")); len(matches) != 0 {
		t.Errorf("expected sending dir pruned on disk, still found %v", matches)
	}
}

// Regression test for R1 review blocking finding: spawning a detached plan-send worker against
// an instant-exiting hc MUST NEVER overwrite the fast worker's "sent"/"failed" terminal state.
func TestRoadmapPlanSendFastWorkerNoRace(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	bin := filepath.Join(t.TempDir(), "arcadery-bin")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build arcadery test binary: %v\n%s", err, out)
	}
	fakeBin := t.TempDir()
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))

	for _, tc := range []struct {
		name   string
		mode   string
		stderr string
		want   string
	}{
		{"instant-ok", "instant-ok", "", "sent"},
		{"instant-fail", "instant-fail", `{"error":{"kind":"not_found","message":"gone"}}`, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.stderr != "" {
				writeHCShim(t, fakeBin, tc.mode, "ARCADERY_HELPER_STDERR="+tc.stderr)
			} else {
				writeHCShim(t, fakeBin, tc.mode)
			}
			for i := 0; i < 8; i++ {
				dir := t.TempDir()
				writeFile(t, filepath.Join(dir, "roadmap.json"), plan)
				cmd := exec.Command(bin, "roadmap", "plan-send", "1.1.0",
					"--folder", dir, "--terminal", "t1", "--command", "/plan-version 1.1.0", "--name", "Ada")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("iter %d plan-send failed: %v\n%s", i, err, out)
				}
				deadline := time.Now().Add(5 * time.Second)
				for {
					entries, err := planSendStatus(dir, time.Now())
					if err != nil {
						t.Fatalf("iter %d status: %v", i, err)
					}
					if len(entries) == 1 && entries[0].Status == tc.want {
						break
					}
					if len(entries) == 0 {
						t.Fatalf("iter %d terminal state %q was overwritten and pruned", i, tc.want)
					}
					if time.Now().After(deadline) {
						t.Fatalf("iter %d timed out waiting for %q, last=%+v", i, tc.want, entries)
					}
					time.Sleep(15 * time.Millisecond)
				}
			}
		})
	}
}

func TestPlanSendStatusPreservesTransientReadErrorAndPrunesCorrupt(t *testing.T) {
	setHome(t, t.TempDir())
	now := time.Now()
	valid := planSendState{
		Folder:     "/proj",
		Version:    "1.2.0",
		Kind:       "plan",
		Terminal:   "t1",
		Command:    "/plan-version 1.2.0",
		Status:     "sent",
		StartedAt:  now.Add(-5 * time.Second).UnixMilli(),
		FinishedAt: now.UnixMilli(),
	}
	if err := writePlanSendState(valid); err != nil {
		t.Fatal(err)
	}
	validPath := planSendFileFor("/proj", "1.2.0", "plan")

	// Transient read error MUST NOT delete the valid state file.
	transientErr := errors.New("simulated sharing violation")
	entries, err := planSendStatusWithReader("", now, func(p string) (planSendState, error) {
		if p == validPath {
			return planSendState{}, transientErr
		}
		return readPlanSendFile(p)
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected 0 entries during transient error, got %+v", entries)
	}
	if _, err := os.Stat(validPath); err != nil {
		t.Fatalf("valid state file was deleted on transient read error: %v", err)
	}

	// Corrupt JSON read cleanly MUST be pruned.
	corruptPath := filepath.Join(planSendDir(), "corrupt-test.json")
	if err := os.WriteFile(corruptPath, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := planSendStatus("", now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(corruptPath); !os.IsNotExist(err) {
		t.Fatalf("expected corrupt state file pruned, stat err=%v", err)
	}
	// Valid file is still intact and visible on the next read.
	entries, err = planSendStatus("", now)
	if err != nil || len(entries) != 1 || entries[0].Status != "sent" {
		t.Fatalf("expected valid sent entry after recovery, got entries=%+v err=%v", entries, err)
	}
}

func TestPlanSendKindsIsolateStateAndGateStage(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	fakeBin := t.TempDir()
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
	writeHCShim(t, fakeBin, "instant-ok")

	// Distinct state files for plan, start, and recover on the same (folder, version).
	pf := planSendFileFor("/proj", "1.2.1", "plan")
	sf := planSendFileFor("/proj", "1.2.1", "start")
	rf := planSendFileFor("/proj", "1.2.1", "recover")
	if pf == sf || pf == rf || sf == rf {
		t.Fatalf("expected distinct state files per kind: plan=%s start=%s recover=%s", pf, sf, rf)
	}

	// --kind start must succeed when stage == nil and MUST NOT write the planning mark.
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "roadmap.json"), plan)
	if err := runPlanSendWorkerFor(dir, "1.1.0", "start", "t1", "/solo 1.1.0", "Ada", "", time.Now()); err != nil {
		t.Fatalf("start worker failed: %v", err)
	}
	_, r, err := readRoadmapAt(filepath.Join(dir, "roadmap.json"))
	if err != nil {
		t.Fatal(err)
	}
	v, _ := version(r, "1.1.0")
	if v.get("planning") != nil {
		t.Fatalf("expected --kind start NOT to write planning mark, got %v", v.get("planning"))
	}
	// --kind recover must be refused when stage == nil.
	if err := startPlanSendFor(dir, "1.1.0", "recover", "t1", "Continue 1.1.0", "Ada", time.Now()); err == nil || !strings.Contains(err.Error(), "has not begun") {
		t.Fatalf("expected recover before stage refused with 'has not begun', got %v", err)
	}
	// Once stage is set, --kind start and --kind plan are refused while --kind recover is allowed.
	startedPlan := strings.Replace(plan, `"status": "planned",`, `"status": "planned", "way": "solo", "stage": {"at": "build", "round": 2, "since": "2026-12-30T00:00:00Z"},`, 1)
	dir2 := t.TempDir()
	writeFile(t, filepath.Join(dir2, "roadmap.json"), startedPlan)
	if err := startPlanSendFor(dir2, "1.1.0", "start", "t1", "/solo 1.1.0", "Ada", time.Now()); err == nil || !strings.Contains(err.Error(), "has already begun") {
		t.Fatalf("expected start after stage refused with 'has already begun', got %v", err)
	}
	if err := runPlanSendWorkerFor(dir2, "1.1.0", "recover", "t1", "Continue 1.1.0", "Ada", "", time.Now()); err != nil {
		t.Fatalf("recover worker failed: %v", err)
	}
	entries, err := planSendStatus(dir2, time.Now())
	if err != nil || len(entries) != 1 || entries[0].Kind != "recover" || entries[0].Status != "sent" {
		t.Fatalf("expected sent recover entry, got %+v err=%v", entries, err)
	}
	if say, err := cancelPlanSendFor(dir2, "1.1.0", "recover"); err != nil || say != "cancelled" {
		t.Fatalf("expected recover cancel to succeed, got %q %v", say, err)
	}
}

const jiraPlan = `{
  "project": "Payments",
  "kind": "jira",
  "epics": [
    {"key": "PAY-10", "name": "Checkout v2", "goal": "Modernize checkout", "url": "https://jira.example.com/browse/PAY-10"}
  ],
  "versions": [
    {
      "version": "PAY-101",
      "epic": "PAY-10",
      "url": "https://jira.example.com/browse/PAY-101",
      "name": "Card tokenization",
      "status": "planned",
      "ready": true,
      "specs": [
        {
          "id": "PAY-101-1",
          "title": "Tokenize card inputs",
          "status": "pending",
          "risk": "small",
          "touches": ["src/pay.go"],
          "description": "Requirements (RFC 2119 / RFC 8174):\n- Checkout MUST tokenize card inputs.\n\nDefinition of Done:\n- Unit tests pass.",
          "proof": "GIVEN a card payload, WHEN submitted, THEN a token is returned."
        }
      ]
    },
    {
      "version": "PAY-102",
      "epic": "PAY-10",
      "name": "3DS challenge",
      "status": "proposed",
      "specs": [
        {
          "id": "PAY-102-1",
          "title": "Handle 3DS redirect",
          "status": "pending",
          "after": ["PAY-101-1"],
          "touches": ["src/3ds.go"]
        }
      ]
    },
    {
      "version": "PAY-103",
      "name": "Ungrouped cleanup",
      "status": "proposed",
      "specs": []
    }
  ]
}`

func TestJiraSchemaDraftMoveStageAndRollback(t *testing.T) {
	r := load(t, jiraPlan)
	if p := problems(r); len(p) > 0 {
		t.Fatalf("valid jiraPlan failed problems(): %v", p)
	}
	if closeMode(r) != "pr" {
		t.Fatalf("default Jira closeMode = %q, want pr", closeMode(r))
	}

	// nextIDFor: story-scoped PAY-101-1 -> PAY-101-2, and empty PAY-103 -> PAY-103-1.
	said, err := draft(r, "Log token failures", "Observability", "PAY-101")
	if err != nil || !strings.Contains(said, "PAY-101-2 is a draft in PAY-101") {
		t.Fatalf("draft PAY-101 = %q, %v", said, err)
	}
	said, err = draft(r, "Prune dead flags", "", "PAY-103")
	if err != nil || !strings.Contains(said, "PAY-103-1 is a draft in PAY-103") {
		t.Fatalf("draft PAY-103 = %q, %v", said, err)
	}

	// move counts deferrals by array index (PAY-101 index 0 -> PAY-102 index 1 increments moved).
	if _, err := move(r, "PAY-101-2", "PAY-102"); err != nil {
		t.Fatalf("move PAY-101-2 -> PAY-102: %v", err)
	}
	v102, _ := version(r, "PAY-102")
	var movedSpec *object
	for _, s := range v102.objects("specs") {
		if s.text("id") == "PAY-101-2" {
			movedSpec = s
		}
	}
	if movedSpec == nil || fmt.Sprint(movedSpec.get("moved")) != "1" {
		t.Fatalf("expected moved=1 on deferred Jira spec, got %+v", movedSpec)
	}
	// Moving back to an earlier index does NOT increment moved.
	if _, err := move(r, "PAY-101-2", "PAY-101"); err != nil {
		t.Fatalf("move back PAY-101-2 -> PAY-101: %v", err)
	}
	v101, _ := version(r, "PAY-101")
	for _, s := range v101.objects("specs") {
		if s.text("id") == "PAY-101-2" && fmt.Sprint(s.get("moved")) != "1" {
			t.Fatalf("moving earlier should keep moved=1, got %v", s.get("moved"))
		}
	}

	// Stage PAY-101 through retro -> status becomes "released", top-level current stays absent.
	r2 := load(t, jiraPlan)
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	for _, step := range []struct{ to, commit string }{
		{"build", ""},
		{"review", ""},
		{"test", "abcdef1"},
		{"ship", "abcdef1"},
		{"live", ""},
	} {
		if _, err := stage(r2, "PAY-101", step.to, step.commit, "", false, now, nil); err != nil {
			t.Fatalf("stage %s: %v", step.to, err)
		}
	}
	vShip, _ := version(r2, "PAY-101")
	vShip.objects("specs")[0].set("status", "complete")
	vShip.set("pr", "https://github.com/org/repo/pull/42")
	vShip.set("merge_commit", "abcdef1")
	if _, err := stage(r2, "PAY-101", "retro", "", "", false, now, nil); err != nil {
		t.Fatalf("stage retro: %v", err)
	}
	if vShip.text("status") != "released" {
		t.Fatalf("PAY-101 status after retro = %q, want released", vShip.text("status"))
	}
	if r2.get("current") != nil {
		t.Fatalf("Jira roadmap must not set top-level current, got %v", r2.get("current"))
	}
	if _, err := stage(r2, "PAY-101", "done", "", "", false, now, nil); err != nil {
		t.Fatalf("stage done: %v", err)
	}
	if p := problems(r2); len(p) > 0 {
		t.Fatalf("Jira roadmap after shipping PAY-101 failed problems(): %v", p)
	}

	// Rollback released Jira story returns to build cleanly without "; current is " and clears pr/merge_commit/date.
	rbMsg, err := rollback(r2, "PAY-101", "regression in prod", false, now, nil)
	if err != nil {
		t.Fatalf("rollback released Jira story: %v", err)
	}
	if strings.Contains(rbMsg, "current is") {
		t.Fatalf("Jira rollback message must not include 'current is': %q", rbMsg)
	}
	if vShip.text("status") != "planned" || vShip.get("pr") != nil || vShip.get("merge_commit") != nil || vShip.get("date") != nil {
		t.Fatalf("rollback did not reset Jira story fields: status=%q pr=%v merge_commit=%v date=%v",
			vShip.text("status"), vShip.get("pr"), vShip.get("merge_commit"), vShip.get("date"))
	}
	if vShip.objects("specs")[0].text("status") != "in_progress" {
		t.Fatalf("rollback should reopen completed specs to in_progress, got %q", vShip.objects("specs")[0].text("status"))
	}
}

func TestJiraInvalidFixturesRejected(t *testing.T) {
	cases := map[string]string{
		"bad kind":       `{"kind": "linear", "versions": [{"version": "PAY-1", "status": "planned", "specs": []}]}`,
		"bad close":      `{"kind": "jira", "close": "branch", "versions": [{"version": "PAY-1", "status": "planned", "specs": []}]}`,
		"lowercase key":  `{"kind": "jira", "versions": [{"version": "pay-1", "status": "planned", "specs": []}]}`,
		"unknown epic":   `{"kind": "jira", "epics": [{"key": "PAY-10", "name": "Checkout"}], "versions": [{"version": "PAY-101", "epic": "PAY-99", "status": "planned", "specs": []}]}`,
		"bad story url":  `{"kind": "jira", "versions": [{"version": "PAY-101", "url": "javascript:alert(1)", "status": "planned", "specs": []}]}`,
		"bad epic url":   `{"kind": "jira", "epics": [{"key": "PAY-10", "name": "Checkout", "url": "file:///etc/passwd"}], "versions": [{"version": "PAY-101", "epic": "PAY-10", "status": "planned", "specs": []}]}`,
		"current status": `{"kind": "jira", "versions": [{"version": "PAY-101", "status": "current", "specs": []}]}`,
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			r := load(t, text)
			if p := problems(r); len(p) == 0 {
				t.Errorf("%s: expected problems(), got none", name)
			}
		})
	}

	// draft without --version on an all-shipped Jira roadmap returns a clear error instead of panicking or calling semver.
	allShipped := load(t, `{"kind": "jira", "versions": [{"version": "PAY-101", "status": "released", "specs": []}]}`)
	if _, err := draft(allShipped, "New idea", "", ""); err == nil || !strings.Contains(err.Error(), "--version") {
		t.Fatalf("draft on all-shipped Jira roadmap = %v, want --version error", err)
	}
}

// A version that starts has its specs in progress, in every way of building, and to do again once
// it is planned again.
func TestSpecsFollowTheVersion(t *testing.T) {
	statuses := func(v *object) string {
		var out []string
		for _, s := range v.objects("specs") {
			out = append(out, s.text("status"))
		}
		return strings.Join(out, " ")
	}
	text := strings.Replace(going, `"specs": [
`, `"specs": [{"id": "AB-9", "status": "complete", "title": "Done"}, {"id": "AB-8", "status": "rejected", "title": "No"},
`, 1)
	if text == going {
		t.Fatal("the roadmap of these tests looks different now")
	}
	for _, way := range []string{"solo", "flock"} {
		s := newWay(t)
		s.sets(text)
		s.must("stage", "1.1.0", "build", "--way", way)
		if got := statuses(s.version()); got != "complete rejected in_progress" {
			t.Errorf("%s started: %s", way, got)
		}
		s.must("stage", "1.1.0", "plan", "--why", "not yet")
		if got := statuses(s.version()); got != "complete rejected pending" {
			t.Errorf("%s planned again: %s", way, got)
		}
	}
	d := newStand(t) // Barrage
	if err := d.start(); err != nil {
		t.Fatal(err)
	}
	if got := statuses(d.version()); got != "in_progress" {
		t.Errorf("barrage: %s", got)
	}
}
