package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A project whose shepherd, Ada, has a home, with the skills `worked` fingerprints.
type wayStand struct {
	t         *testing.T
	home, dir string
}

const adaID = "ada-session"

func newWay(t *testing.T) *wayStand {
	t.Helper()
	s := &wayStand{t: t, home: t.TempDir()}
	setHome(t, s.home)
	s.dir = projectWith(t, going)
	for _, skill := range []string{"build-spec", "adversarial-review", "test-as-user"} {
		writeFile(t, filepath.Join(mineDir(), "skills", skill, "SKILL.md"), skill)
	}
	lead, _ := json.Marshal(map[string]string{"name": "Ada", "folder": s.dir})
	writeFile(t, filepath.Join(mineDir(), "leads", "ada", "lead.json"), string(lead))
	writeFile(t, filepath.Join(mineDir(), "leads", "ada", ".session"), adaID+"\n")
	s.talk(adaID, "claude-sonnet-5-5", time.Now(), "hello", "hi")
	return s
}

func (s *wayStand) run(args ...string) error {
	return roadmap(append(args, "--folder", s.dir))
}

func (s *wayStand) must(args ...string) {
	s.t.Helper()
	if err := s.run(args...); err != nil {
		s.t.Fatalf("%v: %v", args, err)
	}
}

func (s *wayStand) refuses(want string, args ...string) {
	s.t.Helper()
	before := readFile(s.t, filepath.Join(s.dir, "roadmap.json"))
	err := s.run(args...)
	if err == nil || !strings.Contains(err.Error(), want) {
		s.t.Errorf("%v: %v, want %q", args, err, want)
	}
	if readFile(s.t, filepath.Join(s.dir, "roadmap.json")) != before {
		s.t.Errorf("%v was refused and still wrote", args)
	}
}

func (s *wayStand) version() *object {
	s.t.Helper()
	v, err := version(readRoadmap(s.t, s.dir), "1.1.0")
	if err != nil {
		s.t.Fatal(err)
	}
	return v
}

func (s *wayStand) at() string {
	st, _ := s.version().get("stage").(*object)
	if st == nil {
		return ""
	}
	return st.text("at")
}

func claudeTalk(session, model string, at time.Time, asked, said string) string {
	stamp := at.UTC().Format(time.RFC3339Nano)
	u, _ := json.Marshal(map[string]any{"type": "user", "sessionId": session, "timestamp": stamp, "message": map[string]any{"content": asked}})
	a, _ := json.Marshal(map[string]any{"type": "assistant", "sessionId": session, "timestamp": stamp, "message": map[string]any{"id": "m" + stamp, "model": model,
		"content": []any{map[string]string{"type": "text", "text": said}}, "usage": map[string]int{"input_tokens": 3, "output_tokens": 1}}})
	note, _ := json.Marshal(map[string]any{"type": "assistant", "sessionId": session, "timestamp": stamp, "message": map[string]any{"model": "<synthetic>", "content": "a limit"}})
	return string(u) + "\n" + string(a) + "\n" + string(note) + "\n"
}

func (s *wayStand) talk(id, model string, at time.Time, asked, said string) {
	s.t.Helper()
	path := filepath.Join(s.home, ".claude", "projects", "p", id+".jsonl")
	had, _ := os.ReadFile(path)
	writeFile(s.t, path, string(had)+claudeTalk(id, model, at, asked, said))
}

func (s *wayStand) sub(session, id, model string, at time.Time, said string) {
	s.t.Helper()
	writeFile(s.t, filepath.Join(s.home, ".claude", "projects", "p", session, "subagents", "agent-"+id+".jsonl"), claudeTalk(session, model, at, "review it", said))
}

func soon() time.Time { return time.Now() }

const okCommit, otherCommit = "abcdef1234", "1234567abc"

func workedArgs(session, skill string, more ...string) []string {
	return append([]string{"worked", "1.1.0", "--session", session, "--skill", skill, "--model", "m"}, more...)
}

func TestWayIsKeptFromTheFirstBuild(t *testing.T) {
	s := newWay(t)
	s.refuses("--way is solo or flock", "stage", "1.1.0", "build", "--way", "barrage")
	s.refuses("--way is solo or flock", "stage", "1.1.0", "build", "--way", "swarm")
	s.must("stage", "1.1.0", "build", "--way", "solo")
	if got := s.version().text("way"); got != soloWay {
		t.Fatalf("way %q", got)
	}
	s.talk(adaID, "claude-sonnet-5-5", soon(), "build", "BUILT "+okCommit)
	s.must(workedArgs(adaID, "build-spec")...)
	s.refuses("first build", "stage", "1.1.0", "review", "--way", "flock")
	s.must("stage", "1.1.0", "review")
	s.refuses("first build", "stage", "1.1.0", "build", "--why", "x", "--way", "flock")
	s.must("stage", "1.1.0", "build", "--why", "findings")
	if got := s.version().text("way"); got != soloWay {
		t.Errorf("going back to build lost the way: %q", got)
	}
	s.must("stage", "1.1.0", "plan", "--why", "wrong")
	if v := s.version(); v.get("way") != nil {
		t.Error("back in planning it should pick again")
	}
	s.must("ready", "1.1.0")
	s.refuses("--way flock or --way solo", "stage", "1.1.0", "build")
	s.must("stage", "1.1.0", "build", "--way", "flock")
	if got := s.version().text("way"); got != flockWay {
		t.Errorf("%q, want flock", got)
	}
	bad := load(t, strings.Replace(going, `"ready": true`, `"ready": true, "way": "swarm"`, 1))
	if p := strings.Join(problems(bad), "\n"); !strings.Contains(p, "unknown way swarm") {
		t.Errorf("check: %s", p)
	}
	r := load(t, strings.Replace(going, `"ready": true`, `"way": "solo", "stage": {"at": "live", "round": 1}`, 1))
	if _, err := rollback(r, "1.1.0", "broke", false, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if v, _ := version(r, "1.1.0"); v.text("way") != soloWay {
		t.Error("rollback lost the way")
	}
}

func TestSoloNeedsClaudeCodeOnOpusOrSonnet(t *testing.T) {
	s := newWay(t)
	start := []string{"stage", "1.1.0", "build", "--way", "solo"}
	writeFile(t, filepath.Join(mineDir(), "on"), "grok\n") // .session is still there
	s.refuses("runs on Grok Build now", start...)
	writeFile(t, filepath.Join(mineDir(), "on"), "claude\n")
	s.talk(adaID, "claude-haiku-5-5", time.Now(), "and now", "yes")
	s.refuses("/model", start...)
	s.refuses("isn't Ada's", append(start, "--session", "other")...)
	s.talk(adaID, "claude-opus-5-6", time.Now(), "and now", "yes")
	s.must(start...)
}

func TestSoloWithoutAShepherdsHome(t *testing.T) {
	s := newWay(t)
	os.RemoveAll(filepath.Join(mineDir(), "leads"))
	start := []string{"stage", "1.1.0", "build", "--way", "solo"}
	s.refuses("--session <id>", start...)
	s.refuses("no answer to read its model from", append(start, "--session", "nobody")...)
	s.talk("weak", "claude-haiku-5-5", time.Now(), "x", "y")
	s.refuses("/model", append(start, "--session", "weak")...)
	s.must(append(start, "--session", adaID)...)
	if got := s.version().text("session"); got != adaID {
		t.Errorf("session kept: %q", got)
	}
}

func TestShepherdOfArcaderyIsPan(t *testing.T) {
	newWay(t)
	if s, ok := shepherdOf(panDir()); !ok || s.name != "Pan" {
		t.Errorf("%v %v", s.name, ok)
	}
	if _, ok := shepherdOf(t.TempDir()); ok {
		t.Error("a folder nobody leads has a shepherd")
	}
}

func TestFlockGates(t *testing.T) {
	s := newWay(t)
	on := []string{"--harness", claude}
	s.must("stage", "1.1.0", "build", "--way", "flock")
	named := " --model <model> --harness " + claude + "`" // the command it names is one Flock takes
	s.refuses("--skill build-spec"+named, "stage", "1.1.0", "review")
	s.talk("builder", "claude-sonnet-5-5", soon(), "build", "BUILT "+okCommit)
	s.must(workedArgs("builder", "build-spec", on...)...)
	s.must("stage", "1.1.0", "review")

	s.refuses("no review of "+okCommit, "stage", "1.1.0", "test", "--commit", okCommit)
	s.talk("builder", "claude-sonnet-5-5", soon(), "review", "PASS "+okCommit)
	s.refuses("built this version", workedArgs("builder", "adversarial-review", on...)...)
	s.talk(adaID, "claude-sonnet-5-5", soon(), "review", "PASS "+okCommit)
	s.refuses("is Ada's own", workedArgs(adaID, "adversarial-review", on...)...)
	s.talk("reviewer", "claude-sonnet-5-5", soon(), "review", "Looks good")
	s.refuses("must begin with PASS <commit> or BLOCKED <commit>", workedArgs("reviewer", "adversarial-review", on...)...)
	s.talk("reviewer", "claude-sonnet-5-5", soon(), "form", "BLOCKED "+okCommit+"\nit breaks")
	s.refuses("the session says BLOCKED", workedArgs("reviewer", "adversarial-review", append(on, "--verdict", "PASS")...)...)
	s.refuses("--reviewer names", workedArgs("reviewer", "adversarial-review", append(on, "--reviewer", "x")...)...)
	s.must(workedArgs("reviewer", "adversarial-review", on...)...)
	s.refuses("is BLOCKED", "stage", "1.1.0", "test", "--commit", okCommit)

	// The same builder, in the same conversation, is the next round's build once named again.
	s.must("stage", "1.1.0", "build", "--why", "it breaks")
	s.refuses("nobody is named for this build", "stage", "1.1.0", "review")
	const okCommit, otherCommit = "fedcba4321", "7654321fed" // the fix is a new commit
	s.talk("builder", "claude-sonnet-5-5", soon(), "fix", "BUILT "+okCommit)
	s.must(workedArgs("builder", "build-spec", on...)...)
	s.must("stage", "1.1.0", "review")
	s.talk("second", "claude-sonnet-5-5", soon(), "review", "**PASS** `"+okCommit+"`")
	s.must(workedArgs("second", "adversarial-review", on...)...)
	s.refuses("no review of "+otherCommit, "stage", "1.1.0", "test", "--commit", otherCommit)
	s.must("stage", "1.1.0", "test", "--commit", okCommit)

	s.refuses("--skill test-as-user"+named, "stage", "1.1.0", "ship", "--commit", okCommit)
	s.refuses("no test of "+okCommit, "stage", "1.1.0", "ship", "--commit", okCommit)
	s.talk("tester", "claude-sonnet-5-5", soon(), "test", "PASS "+otherCommit)
	s.refuses("test that one", workedArgs("tester", "test-as-user", on...)...)
	s.talk("tester", "claude-sonnet-5-5", soon(), "again", "PASS "+okCommit)
	s.refuses("built this version", workedArgs("builder", "test-as-user", on...)...)
	s.must(workedArgs("tester", "test-as-user", on...)...)
	s.must("stage", "1.1.0", "ship", "--commit", okCommit)
	if s.at() != "ship" {
		t.Errorf("at %s", s.at())
	}
}

func TestGoingBackIsNeverBlocked(t *testing.T) {
	for _, to := range []string{"build", "review", "plan"} {
		r := load(t, strings.Replace(going, `"ready": true`, `"way": "flock", "stage": {"at": "test", "round": 1, "reviewed": "abcdef1", "since": "2026-12-14T10:00:00Z"}`, 1))
		if _, err := stageByHand(r, t.TempDir(), "1.1.0", to, map[string]string{"why": "main moved"}, time.Now(), nil); err != nil {
			t.Errorf("%s: %v", to, err)
		}
	}
}

func TestAVersionWithoutAWayMovesAsBefore(t *testing.T) {
	s := newWay(t)
	writeFile(t, filepath.Join(s.dir, "roadmap.json"), strings.Replace(going, `"ready": true`, `"stage": {"at": "build", "round": 1, "since": "2026-12-14T10:00:00Z"}`, 1))
	s.must("stage", "1.1.0", "review")
	s.must("stage", "1.1.0", "test", "--commit", okCommit)
	s.must("stage", "1.1.0", "ship", "--commit", okCommit)
	if s.version().get("way") != nil {
		t.Error("it was given a way")
	}
}

func TestSoloGates(t *testing.T) {
	s := newWay(t)
	s.must("stage", "1.1.0", "build", "--way", "solo")
	s.talk(adaID, "claude-sonnet-5-5", soon(), "build", "BUILT")
	s.sub(adaID, "early", "claude-sonnet-5-5", time.Now().Add(-time.Hour), "PASS "+okCommit)
	s.must(workedArgs(adaID, "build-spec")...)
	s.must("stage", "1.1.0", "review")

	review := func(id string) []string {
		return workedArgs(adaID, "adversarial-review", "--reviewer", id)
	}
	s.talk(adaID, "claude-sonnet-5-5", soon(), "review", "PASS "+okCommit) // the shepherd's word isn't a review
	s.refuses("name the subagent", workedArgs(adaID, "adversarial-review")...)
	s.refuses("its transcript isn't there", review("nobody")...)
	s.refuses("isn't a subagent's id", review("../x")...)
	s.sub("elsewhere", "theirs", "claude-sonnet-5-5", soon(), "PASS "+okCommit)
	s.refuses("belongs to another session", review("theirs")...)
	s.refuses("began before this review did", review("early")...)
	for id, model := range map[string]string{"small": "claude-haiku-5-5", "large": "claude-opus-5-6"} {
		s.sub(adaID, id, model, soon(), "PASS "+okCommit)
		s.refuses("answered on "+model, review(id)...)
	}
	s.sub(adaID, "vague", "claude-sonnet-5-5", soon(), "all good")
	s.refuses("must begin with PASS <commit>", review("vague")...)
	s.sub(adaID, "good", "claude-sonnet-5-5", soon(), "PASS "+okCommit+"\nnothing found")
	s.must(review("agent-good")...)
	st, _ := s.version().get("stage").(*object)
	if b := st.objects("by"); len(b) != 1 || b[0].text("reviewer") != "agent-good" || b[0].text("commit") != okCommit || b[0].text("verdict") != "PASS" {
		t.Errorf("by: %s", st.bytes())
	}
	s.must("stage", "1.1.0", "test", "--commit", okCommit)

	test := func(verdict string) []string {
		return workedArgs(adaID, "test-as-user", "--verdict", verdict)
	}
	s.talk(adaID, "claude-sonnet-5-5", soon(), "test", "tested")
	s.refuses("say how the test went", workedArgs(adaID, "test-as-user")...)
	s.refuses("--verdict must begin with PASS <commit>", test("PASS")...)
	s.refuses("test that one", test("PASS "+otherCommit)...)
	s.must(test("BROKEN " + okCommit)...)
	s.refuses("is BROKEN", "stage", "1.1.0", "ship", "--commit", okCommit)
	s.must(test("PASS " + okCommit)...)
	s.must("stage", "1.1.0", "ship", "--commit", okCommit)
}

func nobody(string) bool { return false }

// Newer Claude Code has a subagent hand its report back through a tool.
func TestSoloReviewHandedBack(t *testing.T) {
	s := newWay(t)
	at := time.Now()
	a, _ := json.Marshal(map[string]any{"type": "assistant", "sessionId": adaID, "timestamp": at.UTC().Format(time.RFC3339Nano), "message": map[string]any{"model": "claude-sonnet-5-6",
		"content": []any{map[string]any{"type": "tool_use", "name": "SubagentHandback", "input": map[string]string{"message": "PASS " + okCommit}}}}})
	writeFile(t, filepath.Join(s.home, ".claude", "projects", "p", adaID, "subagents", "agent-h.jsonl"), string(a)+"\n")
	if said, err := soloReview(s.dir, adaID, "h", at.Add(-time.Second), nobody); err != nil || said != "PASS "+okCommit {
		t.Errorf("%q %v", said, err)
	}
}

// A message that reached the shepherd in the middle of its turn is copied ahead of a new subagent's
// brief, with the time it was sent.
func TestSoloReviewerBeganWithItsBrief(t *testing.T) {
	s := newWay(t)
	since := time.Date(2026, 12, 22, 14, 11, 14, 0, time.UTC)
	line := func(kind string, at time.Time, more map[string]any) string {
		l := map[string]any{"type": kind, "sessionId": adaID, "timestamp": at.Format(time.RFC3339Nano)}
		for k, v := range more {
			l[k] = v
		}
		text, _ := json.Marshal(l)
		return string(text) + "\n"
	}
	for id, c := range map[string]struct {
		brief time.Time
		fresh bool
	}{"fresh": {since.Add(11 * time.Second), true}, "reused": {since.Add(-time.Minute), false}} {
		writeFile(t, filepath.Join(s.home, ".claude", "projects", "p", adaID, "subagents", "agent-"+id+".jsonl"),
			line("attachment", since.Add(-2*time.Minute), map[string]any{"attachment": map[string]string{"type": "queued_command"}})+
				line("user", c.brief, map[string]any{"message": map[string]string{"role": "user", "content": "Review it"}})+
				line("user", since.Add(time.Minute), map[string]any{"message": map[string]string{"role": "user", "content": "Again"}})+
				line("assistant", since.Add(2*time.Minute), map[string]any{"message": map[string]any{"model": "claude-sonnet-5-6", "content": []any{map[string]string{"type": "text", "text": "PASS " + okCommit}}}}))
		said, err := soloReview(s.dir, adaID, id, since, nobody)
		if c.fresh && (err != nil || said != "PASS "+okCommit) {
			t.Errorf("%s: %q %v", id, said, err)
		}
		if !c.fresh && (err == nil || !strings.Contains(err.Error(), "began before this review did")) {
			t.Errorf("%s: %q %v", id, said, err)
		}
	}
}

// subAnswer is one answer of a subagent's transcript: handed back through the tool, or said as plain text.
func subAnswer(at time.Time, model, said string, handedBack bool) string {
	part := map[string]any{"type": "text", "text": said}
	if handedBack {
		part = map[string]any{"type": "tool_use", "name": "SubagentHandback", "input": map[string]string{"message": said}}
	}
	a, _ := json.Marshal(map[string]any{"type": "assistant", "sessionId": adaID, "timestamp": at.UTC().Format(time.RFC3339Nano), "message": map[string]any{"model": model, "content": []any{part}}})
	return string(a) + "\n"
}

// A hand-back is the verdict even when the subagent writes after it; without one, its last text is.
func TestSoloReviewVerdictIsTheHandBack(t *testing.T) {
	s := newWay(t)
	since := time.Date(2026, 12, 22, 14, 11, 14, 0, time.UTC)
	at := func(n int) time.Time { return since.Add(time.Duration(n) * time.Second) }
	const sonnet = "claude-sonnet-5-6"
	for _, c := range []struct{ id, lines, want string }{
		{"closing", subAnswer(at(1), sonnet, "PASS "+okCommit, true) + subAnswer(at(2), sonnet, "Done.", false), "PASS " + okCommit},
		{"later", subAnswer(at(1), sonnet, "PASS "+okCommit, true) + subAnswer(at(2), sonnet, "BLOCKED "+okCommit, true), "BLOCKED " + okCommit},
		{"said-after", subAnswer(at(1), sonnet, "BLOCKED "+okCommit, true) + subAnswer(at(2), sonnet, "PASS "+okCommit, false), "BLOCKED " + okCommit},
		{"untooled", subAnswer(at(1), sonnet, "PASS "+okCommit+"\nnothing found", false), "PASS " + okCommit + "\nnothing found"},
	} {
		writeFile(t, filepath.Join(s.home, ".claude", "projects", "p", adaID, "subagents", "agent-"+c.id+".jsonl"), c.lines)
		if said, err := soloReview(s.dir, adaID, c.id, since, nobody); err != nil || said != c.want {
			t.Errorf("%s: %q %v, want %q", c.id, said, err, c.want)
		}
	}
}

// A hand-back from before this review began stays old when a closing word comes after it.
func TestSoloReviewOldHandBackStaysOld(t *testing.T) {
	s := newWay(t)
	since := time.Date(2026, 12, 22, 14, 11, 14, 0, time.UTC)
	writeFile(t, filepath.Join(s.home, ".claude", "projects", "p", adaID, "subagents", "agent-old.jsonl"),
		subAnswer(since.Add(-time.Minute), "claude-sonnet-5-6", "PASS "+okCommit, true)+subAnswer(since.Add(time.Second), "claude-sonnet-5-6", "Done.", false))
	if _, err := soloReview(s.dir, adaID, "old", since, func(commit string) bool { return commit == okCommit }); err == nil || !strings.Contains(err.Error(), "has said nothing since this review began") {
		t.Errorf("%v", err)
	}
}

func TestWayAllowedModels(t *testing.T) {
	s := newWay(t)
	since := time.Now().Add(-time.Minute)
	// Custom corporate/Bedrock/Vertex model ID without "opus" or "sonnet".
	const customModel = "corp-claude-v4"
	s.talk(adaID, customModel, time.Now(), "hello", "ready")
	writeFile(t, filepath.Join(s.home, ".claude", "projects", "p", adaID, "subagents", "agent-c.jsonl"),
		subAnswer(time.Now(), customModel, "PASS "+okCommit, true))

	// Refused by both canSolo and soloReview when unconfigured.
	if err := canSolo(s.dir, ""); err == nil {
		t.Error("expected canSolo to reject unconfigured corp-claude-v4")
	}
	if _, err := soloReview(s.dir, adaID, "c", since, nobody); err == nil {
		t.Error("expected soloReview to reject unconfigured corp-claude-v4")
	}

	// Accepted by both when listed in project .arcadery.json allowedModels.
	writeFile(t, filepath.Join(s.dir, ".arcadery.json"), `{"allowedModels":["corp-claude-v4"]}`)
	if err := canSolo(s.dir, ""); err != nil {
		t.Errorf("canSolo rejected configured allowedModel: %v", err)
	}
	if said, err := soloReview(s.dir, adaID, "c", since, nobody); err != nil || said != "PASS "+okCommit {
		t.Errorf("soloReview rejected configured allowedModel: said=%q err=%v", said, err)
	}
}

// Where Arcadery doesn't know the project's shepherd, its errors and usage say so and which --session to give.
func TestNoShepherdSaysWhichSessionToGive(t *testing.T) {
	s := newWay(t)
	os.RemoveAll(filepath.Join(mineDir(), "leads"))
	s.refuses("doesn't know the project's shepherd: name the session that leads it with --session <id>", "stage", "1.1.0", "build", "--way", "flock")
	s.refuses("doesn't know the project's shepherd: name the session that builds it with --session <id>", "stage", "1.1.0", "build", "--way", "solo")
	if !strings.Contains(roadmapUsage, "doesn't know the project's shepherd") {
		t.Errorf("usage: %s", roadmapUsage)
	}
	for _, word := range []string{"shepherd's home", "has no home"} {
		if strings.Contains(roadmapUsage, word) {
			t.Errorf("usage says %q", word)
		}
	}
}

// With no shepherd's home, the session given with --session builds the version and reviews and tests
// it, and the version keeps that session.
func TestSessionGivenStaysOnTheVersion(t *testing.T) {
	s := newWay(t)
	os.RemoveAll(filepath.Join(mineDir(), "leads"))
	s.must("stage", "1.1.0", "build", "--way", "solo", "--session", adaID)
	s.talk(adaID, "claude-sonnet-5-5", soon(), "build", "BUILT "+okCommit)
	s.must(workedArgs(adaID, "build-spec")...)
	s.must("stage", "1.1.0", "review")
	s.sub(adaID, "rev", "claude-sonnet-5-5", soon(), "PASS "+okCommit)
	s.must(workedArgs(adaID, "adversarial-review", "--reviewer", "rev")...)
	s.must("stage", "1.1.0", "test", "--commit", okCommit)
	s.must(workedArgs(adaID, "test-as-user", "--verdict", "PASS "+okCommit)...)
	s.must("stage", "1.1.0", "ship", "--commit", okCommit)
	if got := s.version().text("session"); got != adaID {
		t.Errorf("session %q, want %q", got, adaID)
	}
}

// A session that built round 1 is refused as reviewer in round 2, though another session built round 2.
func TestRoundOneBuilderIsRefusedInRoundTwo(t *testing.T) {
	s := newWay(t)
	on := []string{"--harness", claude}
	s.must("stage", "1.1.0", "build", "--way", "flock")
	s.talk("first", "claude-sonnet-5-5", soon(), "build", "BUILT "+okCommit)
	s.must(workedArgs("first", "build-spec", on...)...)
	s.must("stage", "1.1.0", "review")
	s.talk("r1", "claude-sonnet-5-5", soon(), "review", "BLOCKED "+okCommit+"\nit breaks")
	s.must(workedArgs("r1", "adversarial-review", on...)...)
	s.must("stage", "1.1.0", "build", "--why", "it breaks")
	s.talk("second", "claude-sonnet-5-5", soon(), "fix", "BUILT "+otherCommit)
	s.must(workedArgs("second", "build-spec", on...)...)
	s.must("stage", "1.1.0", "review")
	s.talk("first", "claude-sonnet-5-5", soon(), "review", "PASS "+otherCommit)
	s.refuses("built this version", workedArgs("first", "adversarial-review", on...)...)
	s.talk("r2", "claude-sonnet-5-5", soon(), "review", "PASS "+otherCommit)
	s.must(workedArgs("r2", "adversarial-review", on...)...)
	s.must("stage", "1.1.0", "test", "--commit", otherCommit)
}

func TestUnreadTokensAreRecorded(t *testing.T) {
	newWay(t) // its own HOME and skills, as newWay() gives, so the skills it reads are not the machine's
	r := load(t, strings.Replace(going, `"ready": true`, `"stage": {"at": "build", "round": 1, "since": "2026-12-14T10:00:00Z"}`, 1))
	flags := map[string]string{"session": "s", "skill": "build-spec", "model": "m", "harness": opencodeCLI}
	if _, err := worked(r, "1.1.0", flags, func(string, string, time.Time) (tokenCount, error) { return tokenCount{Unread: true}, nil }); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(r.bytes()), `"unread": true`) {
		t.Errorf("%s", r.bytes())
	}
}

func TestFlockStepsRunOnTheirHarness(t *testing.T) {
	s := newWay(t)
	s.must("harness", "review", "grok")
	before := readFile(t, filepath.Join(s.dir, "roadmap.json"))
	s.must("harness")
	if readFile(t, filepath.Join(s.dir, "roadmap.json")) != before {
		t.Error("printing changed the roadmap")
	}
	if got := listHarness(readRoadmap(t, s.dir)); got != "build: claude (Claude Code)\nreview: grok (Grok Build)\ntest: claude (Claude Code)\n" {
		t.Errorf("%q", got)
	}
	s.must("stage", "1.1.0", "build", "--way", "flock")
	s.talk("builder", "claude-sonnet-5-5", soon(), "build", "BUILT "+okCommit)
	s.refuses("--harness claude is the one set", workedArgs("builder", "build-spec")...)
	s.refuses("set to run on claude, not on grok", workedArgs("builder", "build-spec", "--harness", grokCLI)...)
	s.must(workedArgs("builder", "build-spec", "--harness", claude)...)
	s.must("stage", "1.1.0", "review")
	s.talk("r", "claude-sonnet-5-5", soon(), "review", "PASS "+okCommit)
	s.refuses("set to run on grok, not on claude", workedArgs("r", "adversarial-review", "--harness", claude)...)
}

func TestWorkedByMark(t *testing.T) {
	s := newWay(t)
	s.must("stage", "1.1.0", "build", "--way", "flock")
	mark := func(more ...string) []string {
		return append([]string{"worked", "1.1.0", "--mark", "Build 1.1.0 R1", "--skill", "build-spec", "--model", "m", "--harness", claude}, more...)
	}
	s.talk("old", "claude-sonnet-5-5", time.Now().Add(-time.Hour), "Build 1.1.0 R1", "earlier")
	s.refuses("no conversation on Claude Code", mark()...)
	s.talk("new", "claude-sonnet-5-5", soon(), `<hc from="t1">Build 1.1.0 R1: do it`, "BUILT "+okCommit)
	s.refuses("not both", mark("--session", "new")...)
	s.must(mark()...)
	st, _ := s.version().get("stage").(*object)
	if b := st.objects("by"); len(b) != 1 || b[0].text("session") != "new" {
		t.Errorf("%s", st.bytes())
	}
	s.talk("twin", "claude-sonnet-5-5", soon(), "Build 1.1.0 R1", "BUILT")
	s.refuses("2 conversations", mark()...)
}

func TestMarkedTalkOnEachHarness(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	since := time.Now().UTC().Truncate(time.Second)
	at := since.Add(time.Second)
	stamp := at.Format(time.RFC3339)
	id := func(n int) string { return fmt.Sprintf("00000000-0000-0000-0000-%012d", n) }
	writeFile(t, filepath.Join(home, ".claude/projects/p", id(1)+".jsonl"), claudeTalk(id(1), "claude-sonnet-5-5", at, "MARK go", "ok"))
	writeFile(t, filepath.Join(home, ".gemini/antigravity-cli/brain", id(2), ".system_generated/logs/transcript.jsonl"),
		`{"type":"USER_INPUT","created_at":"`+stamp+`","content":"<USER_REQUEST>\nMARK go\n</USER_REQUEST>"}`+"\n")
	writeFile(t, filepath.Join(home, ".codex/sessions/2026/12/22", "rollout-2026-12-22T10-00-00-"+id(3)+".jsonl"),
		`{"type":"response_item","timestamp":"`+stamp+`","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>x"}]}}`+"\n"+
			`{"type":"response_item","timestamp":"`+stamp+`","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"MARK go"}]}}`+"\n")
	grok := filepath.Join(home, ".grok/agent-host/projects/p/agent-transcripts", id(4), id(4)+".jsonl")
	clock := at.Format("Monday, Jan 2, 2006, 3:04 PM (MST)")
	writeFile(t, grok, `{"role":"user","message":{"content":"<timestamp>`+clock+`</timestamp><user_query>MARK go</user_query>"}}`+"\n")
	oldSince, oldExport := opencodeSince, opencodeExportBytes
	defer func() { opencodeSince, opencodeExportBytes = oldSince, oldExport }()
	opencodeSince = func(time.Time) []string { return []string{"ses_5"} }
	created := at.UnixMilli()
	opencodeExportBytes = func(string) []byte {
		return []byte(fmt.Sprintf(`{"messages":[{"type":"user","text":"MARK go","time":{"created":%d}}]}`, created))
	}
	for agent, want := range map[string]string{claude: id(1), agy: id(2), codexCLI: id(3), grokCLI: id(4), opencodeCLI: "ses_5"} {
		if got, err := markedTalk(agent, "MARK", since); err != nil || got != want {
			t.Errorf("%s: %q %v, want %s", agent, got, err, want)
		}
		if _, err := markedTalk(agent, "OTHER", since); err == nil || !strings.Contains(err.Error(), "--session") {
			t.Errorf("%s found another mark: %v", agent, err)
		}
	}
	writeFile(t, grok, `{"role":"user","message":{"content":"<user_query>MARK go</user_query>"}}`+"\n")
	created = 0
	for _, agent := range []string{grokCLI, opencodeCLI} {
		if _, err := markedTalk(agent, "MARK", since); err == nil || !strings.Contains(err.Error(), "doesn't say when") {
			t.Errorf("%s without a time: %v", agent, err)
		}
	}
}

func TestWorkflowWritesBarrage(t *testing.T) {
	s := newStand(t)
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	if got := s.version().text("way"); got != barrageWay {
		t.Fatalf("way %q", got)
	}
	// Its shepherd ships what the runner tested, with the runner's own record as the proof.
	commit := s.git(s.folder, "rev-parse", "release/v1.1.0")
	if err := roadmap([]string{"stage", "1.1.0", "ship", "--commit", commit, "--folder", s.folder}); err != nil {
		t.Fatal(err)
	}
}

func (s *wayStand) mode(way string) {
	s.t.Helper()
	if err := mode([]string{way}); err != nil {
		s.t.Fatal(err)
	}
}

func TestAVersionStartsInThePersonsMode(t *testing.T) {
	s := newWay(t)
	build := func(way string) []string { return []string{"stage", "1.1.0", "build", "--way", way} }
	s.mode("solo")
	s.refuses("your mode is Solo", "stage", "1.1.0", "build")
	s.refuses("your mode is Solo, not Flock", build("flock")...)
	s.refuses("the person changes it in the start box", build("flock")...)
	s.refuses("--way is solo or flock", build("swarm")...)
	s.mode("flock")
	s.refuses("your mode is Flock, not Solo", build("solo")...)
	s.mode("barrage")
	for _, args := range [][]string{build("flock"), build("solo"), {"stage", "1.1.0", "build"}} {
		s.refuses("the person starts 1.1.0 in the start box", args...)
	}
	s.mode("solo")
	s.must(build("solo")...)

	// Under way, a changed mode stops nothing.
	s.talk(adaID, "claude-sonnet-5-5", soon(), "build", "BUILT "+okCommit)
	s.must(workedArgs(adaID, "build-spec")...)
	s.must("stage", "1.1.0", "review")
	s.mode("barrage")
	s.must("stage", "1.1.0", "build", "--why", "findings")
	if got := s.version().text("way"); got != soloWay {
		t.Errorf("way %q", got)
	}
}

func TestBarrageStartsOnlyInItsMode(t *testing.T) {
	for _, way := range []string{flockWay, soloWay} {
		s := newStand(t)
		if err := mode([]string{way}); err != nil {
			t.Fatal(err)
		}
		if err := s.start(); err == nil || !strings.Contains(err.Error(), "your mode is "+wayNames[way]) {
			t.Errorf("%s: %v", way, err)
		}
		if s.version().get("stage") != nil || runOf(s.folder, "1.1.0") != nil {
			t.Errorf("%s: it began all the same", way)
		}
	}
	s := newStand(t)
	mode([]string{barrageWay})
	if err := s.start(); err != nil {
		t.Error(err)
	}
}

// A run that ended before its first session is no way around the mode, and the row offers Start again.
func TestBarrageLeftoverKeepsToTheMode(t *testing.T) {
	for _, state := range []string{"stopped", "ended"} {
		s := newStand(t)
		if err := (&run{Folder: s.folder, Version: "1.1.0", State: state}).save(); err != nil {
			t.Fatal(err)
		}
		offers := func() bool { return runOf(s.folder, "1.1.0").standing(placeOf(s.version())).Continue }
		if !offers() {
			t.Errorf("%s, no mode: no Continue", state)
		}
		for _, way := range []string{flockWay, soloWay} {
			if err := mode([]string{way}); err != nil {
				t.Fatal(err)
			}
			if err := s.start(); err == nil || !strings.Contains(err.Error(), "your mode is "+wayNames[way]) {
				t.Errorf("%s, %s: %v", state, way, err)
			}
			if s.version().get("stage") != nil || offers() {
				t.Errorf("%s, %s: it began or offers Continue", state, way)
			}
		}
		mode([]string{barrageWay})
		if !offers() {
			t.Errorf("%s, barrage: no Continue", state)
		}
		if err := s.start(); err != nil {
			t.Errorf("%s, barrage: %v", state, err)
		}
	}
}

// released is a project at `live`, in a git repository with an origin, its roadmap in a folder below the top as Arcadery's is.
type released struct {
	t                *testing.T
	top, dir, origin string
}

func newReleased(t *testing.T) *released {
	t.Helper()
	setHome(t, t.TempDir())
	s := &released{t: t, top: cleanPath(t.TempDir()), origin: cleanPath(t.TempDir())}
	s.dir = filepath.Join(s.top, "mine", "pan")
	writeFile(t, filepath.Join(s.dir, "roadmap.json"), strings.NewReplacer(`"ready": true`, `"stage": {"at": "live", "round": 1, "since": "2026-12-14T10:00:00Z"}`, `"in_progress"`, `"complete"`, `"pending"`, `"complete"`).Replace(going))
	s.git(s.origin, "init", "-q", "--bare", "-b", "main")
	s.git(s.top, "init", "-q", "-b", "main")
	s.git(s.top, "remote", "add", "origin", s.origin)
	s.commit("start")
	return s
}

func (s *released) git(dir string, args ...string) string {
	s.t.Helper()
	out, err := git(dir, append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func (s *released) commit(what string) {
	s.t.Helper()
	s.git(s.top, "add", "-A")
	s.git(s.top, "commit", "-q", "--allow-empty", "-m", what)
}

func (s *released) changelog(text string) { writeFile(s.t, filepath.Join(s.top, "CHANGELOG.md"), text) }

func (s *released) refuses(want ...string) {
	s.t.Helper()
	path := filepath.Join(s.dir, "roadmap.json")
	before := readFile(s.t, path)
	err := roadmap([]string{"stage", "1.1.0", "retro", "--folder", s.dir})
	for _, w := range want {
		if err == nil || !strings.Contains(err.Error(), w) {
			s.t.Errorf("%v, want %q", err, w)
		}
	}
	if readFile(s.t, path) != before {
		s.t.Error("refused and still wrote")
	}
}

func (s *released) passes(tag any) {
	s.t.Helper()
	if err := roadmap([]string{"stage", "1.1.0", "retro", "--folder", s.dir}); err != nil {
		s.t.Error(err)
		return
	}
	if v, _ := version(readRoadmap(s.t, s.dir), "1.1.0"); v.text("status") != "current" || v.get("tag") != tag {
		s.t.Errorf("status %q, tag %v, want %v", v.text("status"), v.get("tag"), tag)
	}
}

func TestRetroNeedsTheTagAndTheEntry(t *testing.T) {
	s := newReleased(t)
	s.refuses("no tag v1.1.0 or 1.1.0", "origin")
	s.git(s.top, "tag", "v1.1.0")
	s.changelog("# News\n\n## 1.1.01\n\n## 1.1.0-beta\n\n## 11.1.0\n\n### 1.1.0\n")
	s.commit("other entries")
	s.refuses("no heading for 1.1.0", "CHANGELOG.md", "main")
	s.changelog("# News\n\n## 1.1.0 (2026-12-22)\n")
	s.refuses("no heading for 1.1.0") // not committed
	s.commit("entry")
	s.passes("v1.1.0")
	if err := roadmap([]string{"stage", "1.1.0", "done", "--folder", s.dir}); err != nil {
		t.Error(err)
	}
}

func TestRetroTakesEachKindOfHeading(t *testing.T) {
	for _, head := range []string{"## 1.1.0", "## 1.1.0 (2026-12-22)", "## [1.1.0] - 2026-12-22", "## v1.1.0", "## [v1.1.0](https://x)", "## 1.1.0\r"} {
		s := newReleased(t)
		s.git(s.top, "tag", "1.1.0")
		s.changelog("# News\n" + head + "\n- x\n")
		s.commit("entry")
		s.passes("1.1.0")
	}
}

func TestRetroReadsTheNewestMain(t *testing.T) {
	behind := func(entry bool) *released { // origin is one commit ahead
		s := newReleased(t)
		s.changelog("# News\n")
		s.commit("news")
		start := s.git(s.top, "rev-parse", "HEAD")
		if entry {
			s.changelog("# News\n## 1.1.0\n")
		} else {
			writeFile(t, filepath.Join(s.top, "x"), "x")
		}
		s.commit("ahead")
		s.git(s.top, "tag", "v1.1.0")
		s.git(s.top, "push", "-q", "origin", "main", "v1.1.0")
		s.git(s.top, "tag", "-d", "v1.1.0")
		s.git(s.top, "reset", "-q", "--hard", start)
		s.git(s.top, "update-ref", "-d", "refs/remotes/origin/main")
		return s
	}
	behind(true).passes("v1.1.0") // the tag, too, was only on origin
	behind(false).refuses("no heading for 1.1.0")

	s := behind(true) // different ways: either is enough
	writeFile(t, filepath.Join(s.top, "y"), "y")
	s.commit("here")
	s.passes("v1.1.0")

	s = behind(true) // the newest is here, and lost the entry
	s.git(s.top, "pull", "-q", "origin", "main")
	s.changelog("# News\n")
	s.commit("lost")
	s.refuses("no heading for 1.1.0")

	s = behind(true) // without a network, what is here decides
	if err := os.RemoveAll(s.origin); err != nil {
		t.Fatal(err)
	}
	s.refuses("no tag v1.1.0")
	s.git(s.top, "tag", "v1.1.0")
	s.refuses("no heading for 1.1.0")
	s.changelog("# News\n## 1.1.0\n")
	s.commit("entry")
	s.passes("v1.1.0")
}

func TestRetroAsksOnlyForWhatAProjectHas(t *testing.T) {
	s := newReleased(t) // no changelog
	s.git(s.top, "tag", "v1.1.0")
	s.passes("v1.1.0")

	s = newReleased(t) // on master
	s.git(s.top, "branch", "-m", "main", "master")
	s.changelog("# News\n")
	s.commit("news")
	s.git(s.top, "tag", "v1.1.0")
	s.refuses("no heading for 1.1.0", "master")
	s.changelog("# News\n## 1.1.0\n")
	s.commit("entry")
	s.passes("v1.1.0")

	s = newReleased(t)
	if err := os.RemoveAll(filepath.Join(s.top, ".git")); err != nil {
		t.Fatal(err)
	}
	s.passes(nil)

	r := load(t, strings.Replace(going, `"ready": true`, `"tag": "v1.1.0", "stage": {"at": "retro", "round": 1}`, 1))
	if _, err := rollback(r, "1.1.0", "broke", false, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if v, _ := version(r, "1.1.0"); v.get("tag") != nil {
		t.Errorf("rolled back and still tagged %v", v.get("tag"))
	}
}

// The check itself on projects that shipped, which it changes nothing in: ARCADERY_REAL="<folder>=<version>,..."
func TestClosableOnRealProjects(t *testing.T) {
	real := os.Getenv("ARCADERY_REAL")
	if real == "" {
		t.Skip("asked for with ARCADERY_REAL")
	}
	for _, x := range strings.Split(real, ",") {
		folder, name, _ := strings.Cut(x, "=")
		if tag, err := closable(folder, name, false); err != nil || tag != "v"+name {
			t.Errorf("%s: %q %v", x, tag, err)
		}
	}
}

// by is who the step that is under way names, and history who the finished ones did.
func (s *wayStand) by() []*object {
	st, _ := s.version().get("stage").(*object)
	return st.objects("by")
}

func TestABlockedReviewStands(t *testing.T) {
	on := []string{"--harness", claude}
	flock := func(t *testing.T) *wayStand {
		s := newWay(t)
		s.must("stage", "1.1.0", "build", "--way", "flock")
		s.talk("builder", "claude-sonnet-5-5", soon(), "build", "BUILT "+okCommit)
		s.must(workedArgs("builder", "build-spec", on...)...)
		s.must("stage", "1.1.0", "review")
		s.talk("a", "claude-sonnet-5-5", soon(), "review", "BLOCKED "+okCommit[:7])
		s.must(workedArgs("a", "adversarial-review", on...)...)
		return s
	}
	toTest := []string{"stage", "1.1.0", "test", "--commit", okCommit}
	second := func(s *wayStand) {
		s.talk("b", "claude-sonnet-5-5", soon(), "review", "PASS "+okCommit)
		s.must(workedArgs("b", "adversarial-review", on...)...)
	}

	s := flock(t)
	second(s)
	s.refuses("is BLOCKED by session a", toTest...)
	s.refuses("passes it itself", toTest...)
	s.refuses("a new commit is reviewed", toTest...)
	s.talk("a", "claude-sonnet-5-5", soon(), "look again", "PASS "+okCommit)
	s.must(workedArgs("a", "adversarial-review", on...)...)
	s.must(toTest...)

	// Going round without a new commit changes nothing; a new commit does.
	s = flock(t)
	s.must("stage", "1.1.0", "build", "--why", "it breaks")
	s.talk("builder", "claude-sonnet-5-5", soon(), "fix", "BUILT")
	s.must(workedArgs("builder", "build-spec", on...)...)
	s.must("stage", "1.1.0", "review")
	second(s)
	s.refuses("is BLOCKED by session a", toTest...)
	s.talk("c", "claude-sonnet-5-5", soon(), "review", "PASS "+otherCommit)
	s.must(workedArgs("c", "adversarial-review", on...)...)
	s.must("stage", "1.1.0", "test", "--commit", otherCommit)

	// A test's BROKEN stands the same way.
	for who, verdict := range map[string]string{"t1": "BROKEN ", "t2": "PASS "} {
		s.talk(who, "claude-sonnet-5-5", soon(), "test", verdict+otherCommit)
		s.must(workedArgs(who, "test-as-user", on...)...)
	}
	s.refuses("is BROKEN by session t1", "stage", "1.1.0", "ship", "--commit", otherCommit)
}

func TestABlockedSoloReviewStands(t *testing.T) {
	s := newWay(t)
	review := func(id, said string) {
		s.t.Helper()
		s.sub(adaID, id, "claude-sonnet-5-5", soon(), said)
		s.must(workedArgs(adaID, "adversarial-review", "--reviewer", id)...)
	}
	round := func() {
		s.t.Helper()
		s.talk(adaID, "claude-sonnet-5-5", soon(), "build", "BUILT")
		s.must(workedArgs(adaID, "build-spec")...)
		s.must("stage", "1.1.0", "review")
		s.talk(adaID, "claude-sonnet-5-5", soon(), "review", "asked for one")
	}
	toTest := []string{"stage", "1.1.0", "test", "--commit", okCommit}
	s.must("stage", "1.1.0", "build", "--way", "solo")
	round()
	review("a", "BLOCKED "+okCommit)
	once := tokensOf(s.by()[0])
	review("b", "PASS "+okCommit)
	s.refuses("is BLOCKED by subagent a", toTest...)
	review("b", "BLOCKED "+otherCommit) // the same reviewer on another commit
	if by := s.by(); len(by) != 3 || by[0].text("reviewer") != "a" || by[0].text("verdict") != "BLOCKED" || by[1].text("commit") != okCommit || by[2].text("commit") != otherCommit {
		t.Fatalf("by: %v", by)
	}
	s.must("stage", "1.1.0", "build", "--why", "it breaks")
	var step *object
	for _, h := range s.version().objects("history") {
		if h.text("step") == "review" {
			step = h
		}
	}
	if len(step.objects("by")) != 3 {
		t.Errorf("history lost a review: %s", step.bytes())
	}
	// The shepherd's own count, with a's and b's one answer in it: counted once, not three times.
	if got := tokensOf(step); got.Output != once.Output+1 || got != tokensOf(step.objects("by")[2]) {
		t.Errorf("tokens %+v, one review %+v", got, once)
	}

	// Back in review without a new commit: a still stands, and a's old word is no new one.
	time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second))) // a step's start is kept in whole seconds
	s.sub(adaID, "never-asked", "claude-sonnet-5-5", time.Now().Add(-time.Hour), "PASS "+okCommit)
	round()
	s.refuses("began before this review did", workedArgs(adaID, "adversarial-review", "--reviewer", "never-asked")...)
	s.refuses("has said nothing since", workedArgs(adaID, "adversarial-review", "--reviewer", "a")...)
	review("c", "PASS "+okCommit)
	s.refuses("is BLOCKED by subagent a", toTest...)
	path := filepath.Join(s.home, ".claude", "projects", "p", adaID, "subagents", "agent-a.jsonl")
	had := readFile(t, path)
	writeFile(t, path, had+claudeTalk(adaID, "claude-sonnet-5-5", soon(), "again", "PASS "+otherCommit)) // one it never judged
	s.refuses("began before this review did", workedArgs(adaID, "adversarial-review", "--reviewer", "a")...)
	writeFile(t, path, had+claudeTalk(adaID, "claude-sonnet-5-5", soon(), "again", "PASS "+okCommit))
	s.must(workedArgs(adaID, "adversarial-review", "--reviewer", "agent-a")...)
	s.must(toTest...)
}

func TestFlockWithoutAShepherdsHome(t *testing.T) {
	s := newWay(t)
	os.RemoveAll(filepath.Join(mineDir(), "leads"))
	on := []string{"--harness", claude}
	start := []string{"stage", "1.1.0", "build", "--way", "flock"}
	s.refuses("--session <id>", start...)
	s.refuses("no conversation", append(start, "--session", "made-up")...)
	s.must(append(start, "--session", adaID)...)
	s.talk("builder", "claude-sonnet-5-5", soon(), "build", "BUILT "+okCommit)
	s.must(workedArgs("builder", "build-spec", on...)...)
	s.must("stage", "1.1.0", "review")
	s.talk(adaID, "claude-sonnet-5-5", soon(), "review", "PASS "+okCommit)
	s.refuses("this version's shepherd", workedArgs(adaID, "adversarial-review", on...)...)
	s.talk("r", "claude-sonnet-5-5", soon(), "review", "PASS "+okCommit)
	s.must(workedArgs("r", "adversarial-review", on...)...)
	s.must("stage", "1.1.0", "test", "--commit", okCommit)
	s.talk(adaID, "claude-sonnet-5-5", soon(), "test", "PASS "+okCommit)
	s.refuses("this version's shepherd", workedArgs(adaID, "test-as-user", on...)...)
}

func TestAMadeUpSessionIsRefused(t *testing.T) {
	oldExport, oldUsage := opencodeExportBytes, grokSessionUsage
	defer func() { opencodeExportBytes, grokSessionUsage = oldExport, oldUsage }()
	opencodeExportBytes = func(string) []byte { return nil }
	grokSessionUsage = func(context.Context, string) ([]byte, error) { return nil, errors.New("no answer") }

	s := newWay(t)
	steps := map[string]string{
		"build":  `"stage": {"at": "build", "round": 1, "since": "2026-12-14T10:00:00Z"}`,
		"review": `"stage": {"at": "review", "round": 1, "since": "2026-12-14T10:00:00Z"}`,
		"test":   `"stage": {"at": "test", "round": 1, "reviewed": "` + okCommit + `", "since": "2026-12-14T10:00:00Z"}`,
	}
	db := filepath.Join(s.home, ".local", "share", "opencode", "opencode.db")
	os.MkdirAll(filepath.Dir(db), 0o755)
	sql := func(text string) {
		t.Helper()
		if out, err := exec.Command(sqlite3Bin(t), db, text).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	at := func(step, agent string) {
		harness := ""
		if step == "build" || step == "review" {
			harness = `"harness": {"build": "` + agent + `", "review": "` + agent + `"}, `
			if agent == codexCLI {
				harness = `"harness": {"review": "codex"}, `
			}
		}
		text := strings.Replace(going, `"ready": true`, `"way": "flock", `+steps[step], 1)
		writeFile(t, filepath.Join(s.dir, "roadmap.json"), strings.Replace(text, "{", "{"+harness, 1))
	}
	worked := func(id, agent string) []string { return workedArgs(id, "build-spec", "--harness", agent) }

	at("build", opencodeCLI)
	s.refuses("couldn't be checked", worked("ses_1", opencodeCLI)...) // neither its export nor its database
	sql("create table session (id text); insert into session values ('ses_old'); create table session_v2 (id text); insert into session_v2 values ('ses_new');")
	for _, agent := range []string{claude, agy, codexCLI, grokCLI, opencodeCLI} {
		for step := range steps {
			if step == "test" && (agent == grokCLI || agent == opencodeCLI) || agent == codexCLI && step != "review" {
				continue // never runs there
			}
			at(step, agent)
			if step == "test" {
				writeFile(t, filepath.Join(mineDir(), "on"), agent+"\n")
			}
			for _, id := range []string{"made-up", "*", "..", "x' or '1'='1"} {
				s.refuses("no conversation", worked(id, agent)...)
			}
		}
	}
	for _, id := range []string{"ses_old", "ses_new"} {
		at("build", opencodeCLI)
		s.must(worked(id, opencodeCLI)...)
		if !tokensOf(s.by()[0]).Unread {
			t.Errorf("%s: %s", id, s.by()[0].bytes())
		}
	}
	sql("drop table session")
	at("build", opencodeCLI)
	s.must(worked("ses_new", opencodeCLI)...) // an OpenCode without the older store
	os.MkdirAll(filepath.Join(s.home, ".grok", "agent-host", "sessions", "g1"), 0o755)
	at("build", grokCLI)
	s.must(worked("g1", grokCLI)...)
	if !tokensOf(s.by()[0]).Unread {
		t.Errorf("%s", s.by()[0].bytes())
	}
}

func TestSoloOnAntigravity(t *testing.T) {
	s := newWay(t)
	writeFile(t, filepath.Join(mineDir(), "on"), "agy\n")

	agyDir := filepath.Join(s.home, ".gemini", "antigravity-cli")
	db := filepath.Join(agyDir, "conversation_summaries.db")
	runSQL := func(q string) {
		t.Helper()
		os.MkdirAll(agyDir, 0o755)
		if out, err := exec.Command(sqlite3Bin(t), db, q).CombinedOutput(); err != nil {
			t.Fatalf("sqlite3 %s: %v (%s)", q, err, out)
		}
	}
	runSQL(`create table conversation_summaries (conversation_id text, parent_conversation_id text, workspace_uris text, last_modified_time datetime);`)

	writeAgy := func(id, parent string, at time.Time, model, msg, content string) {
		t.Helper()
		runSQL(fmt.Sprintf(`insert into conversation_summaries values ('%s', '%s', '%s', '%s');`,
			id, parent, agyWorkspaces(s.dir), at.UTC().Format("2006-01-02 15:04:05")))
		u, _ := json.Marshal(map[string]any{
			"type": "USER_INPUT", "created_at": at.UTC().Format(time.RFC3339),
			"content": "You are Ada, running on Antigravity.",
		})
		pr := map[string]any{
			"type": "PLANNER_RESPONSE", "created_at": at.UTC().Format(time.RFC3339),
			"model": model, "content": content, "input_tokens": 10, "output_tokens": 5,
		}
		if msg != "" {
			qMsg, _ := json.Marshal(msg)
			qRec, _ := json.Marshal(parent)
			pr["tool_calls"] = []any{map[string]any{
				"name": "send_message",
				"args": map[string]string{"Message": string(qMsg), "Recipient": string(qRec)},
			}}
		}
		p, _ := json.Marshal(pr)
		path := filepath.Join(agyDir, "brain", id, ".system_generated", "logs", "transcript.jsonl")
		writeFile(t, path, string(u)+"\n"+string(p)+"\n")
	}

	const agyAda = "agy-ada-1"
	writeAgy(agyAda, "", time.Now(), "gemini-flash", "", "hi")
	s.refuses("Helium or Neon", "stage", "1.1.0", "build", "--way", "solo")

	writeAgy(agyAda, "", time.Now(), "gemini-helium-medium", "", "hi")
	s.must("stage", "1.1.0", "build", "--way", "solo")
	// A step counts what its session used from the step's start, which the roadmap keeps to the
	// second. The transcript is written after each stage starts, so it is never in the second before it.
	writeAgy(agyAda, "", time.Now(), "gemini-helium-medium", "", "hi")
	if got := s.version().text("way"); got != soloWay {
		t.Fatalf("way: %q", got)
	}
	// worked defaults harness to agy in Solo when mine/on is agy.
	s.must(workedArgs(agyAda, "build-spec")...)
	if got := s.by()[0].text("harness"); got != agy {
		t.Fatalf("build harness: %q, want agy", got)
	}
	s.must("stage", "1.1.0", "review")

	review := func(id string) []string {
		return workedArgs(agyAda, "adversarial-review", "--reviewer", id)
	}
	writeAgy("agy-early", agyAda, time.Now().Add(-time.Hour), "gemini-helium-medium", "PASS "+okCommit, "sent")
	writeAgy("agy-other", "someone-else", soon(), "gemini-helium-medium", "PASS "+okCommit, "sent")
	writeAgy("agy-flash", agyAda, soon(), "gemini-flash", "PASS "+okCommit, "sent")
	writeAgy("agy-good", agyAda, soon(), "gemini-4-hydrogen-medium", "PASS "+okCommit+"\nall clean", "Reported PASS to parent.")

	s.refuses("began before this review did", review("agy-early")...)
	s.refuses("belongs to another session", review("agy-other")...)
	s.refuses("answered on gemini-flash", review("agy-flash")...)
	s.must(review("agy-good")...)
	if got := s.by()[0]; got.text("harness") != agy || got.text("reviewer") != "agy-good" || got.text("verdict") != "PASS" || got.text("commit") != okCommit {
		t.Errorf("review by: %s", got.bytes())
	}
	s.must("stage", "1.1.0", "test", "--commit", okCommit)
	writeAgy(agyAda, "", time.Now(), "gemini-helium-medium", "", "hi")
	s.must(workedArgs(agyAda, "test-as-user", "--verdict", "PASS "+okCommit)...)
	s.must("stage", "1.1.0", "ship", "--commit", okCommit)
}

// Antigravity's compact transcript.jsonl truncates long send_message arguments (cutting off the
// closing quote). agySoloReview must prefer transcript_full.jsonl beside it so long reports parse.
func TestAgySoloReviewPrefersFullTranscript(t *testing.T) {
	s := newWay(t)
	agyDir := filepath.Join(s.home, ".gemini", "antigravity-cli")
	os.MkdirAll(agyDir, 0o755)
	db := filepath.Join(agyDir, "conversation_summaries.db")
	if out, err := exec.Command(sqlite3Bin(t), db,
		`create table conversation_summaries (conversation_id text, parent_conversation_id text, workspace_uris text, last_modified_time datetime);
		 insert into conversation_summaries values ('agy-rev-full', 'agy-parent', '`+agyWorkspaces(s.dir)+`', '2026-12-26 21:00:00');`,
	).CombinedOutput(); err != nil {
		t.Fatalf("sqlite3: %v (%s)", err, out)
	}
	now := time.Now().UTC()
	stamp := now.Format(time.RFC3339)
	logsDir := filepath.Join(agyDir, "brain", "agy-rev-full", ".system_generated", "logs")
	// Compact transcript.jsonl with a truncated Message arg (no closing quote, as Antigravity writes).
	compact := fmt.Sprintf(`{"type":"USER_INPUT","created_at":%q,"content":"Review it"}`+"\n"+
		`{"type":"PLANNER_RESPONSE","created_at":%q,"model":"gemini-helium-medium","truncated_fields":["tool_calls"],"tool_calls":[{"name":"send_message","args":{"Recipient":"\"agy-parent\"","Message":"\"PASS %s\\nlong report cut off"}}]}`+"\n",
		stamp, stamp, okCommit)
	qMsg, _ := json.Marshal("PASS " + okCommit + "\n\nFull review report with findings.")
	full := fmt.Sprintf(`{"type":"USER_INPUT","created_at":%q,"content":"Review it"}`+"\n"+
		`{"type":"PLANNER_RESPONSE","created_at":%q,"model":"gemini-helium-medium","tool_calls":[{"name":"send_message","args":{"Recipient":"\"agy-parent\"","Message":%s}}]}`+"\n",
		stamp, stamp, string(qMsg))
	writeFile(t, filepath.Join(logsDir, "transcript.jsonl"), compact)
	writeFile(t, filepath.Join(logsDir, "transcript_full.jsonl"), full)

	said, err := agySoloReview("agy-parent", "agy-rev-full", now.Add(-time.Minute), nobody)
	if err != nil {
		t.Fatalf("agySoloReview: %v", err)
	}
	if word, commit := verdictOn(said, "PASS", "BLOCKED"); word != "PASS" || commit != okCommit {
		t.Fatalf("verdictOn(%q) = %q, %q; want PASS, %s", said, word, commit, okCommit)
	}
}

// Pan on Antigravity prepends ROLE.md before "You are Pan, running on Antigravity." in the opening
// message, which compact transcript.jsonl can also truncate. findID must still find that session
// instead of falling back to an older Jack conversation.
func TestAgyFindIDMatchesPrependedRole(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli", "brain")

	oldLogs := filepath.Join(agyDir, "old-jack-id", ".system_generated", "logs")
	writeFile(t, filepath.Join(oldLogs, "transcript.jsonl"),
		`{"type":"USER_INPUT","created_at":"2026-12-12T10:00:00Z","content":"<USER_REQUEST>\nYou are Jack, running on Antigravity. Read HANDOFF.md.\n</USER_REQUEST>"}`+"\n")
	oldTime := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(oldLogs, "transcript.jsonl"), oldTime, oldTime)

	newLogs := filepath.Join(agyDir, "new-pan-id", ".system_generated", "logs")
	// Compact transcript truncated before the mark; full transcript holds the whole opener.
	writeFile(t, filepath.Join(newLogs, "transcript.jsonl"),
		`{"type":"USER_INPUT","created_at":"2026-12-26T21:11:16Z","truncated_fields":["content"],"content":"<USER_REQUEST>\n## Role & Boundaries\nYou are Pan..."}`+"\n")
	writeFile(t, filepath.Join(newLogs, "transcript_full.jsonl"),
		`{"type":"USER_INPUT","created_at":"2026-12-26T21:11:16Z","content":"<USER_REQUEST>\n## Role & Boundaries\nYou are Pan, the head of Arcadery.\n\nYou are Pan, running on Antigravity. Read HANDOFF.md first.\n</USER_REQUEST>"}`+"\n")

	pan := sitter{name: "Pan", legacyName: "Jack"}
	if got := pan.findID(agy); got != "new-pan-id" {
		t.Fatalf("findID(agy) = %q, want new-pan-id", got)
	}
}

func TestJiraClosableModesAndBoundaryMatching(t *testing.T) {
	runGit := func(dir string, args ...string) string {
		t.Helper()
		out, err := git(dir, args...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(out)
	}
	repo := t.TempDir()
	runGit(repo, "init", "-b", "main")
	runGit(repo, "config", "user.email", "t@example.com")
	runGit(repo, "config", "user.name", "Test")
	writeFile(t, filepath.Join(repo, "a.txt"), "init\n")
	runGit(repo, "add", ".")
	runGit(repo, "commit", "-m", "init")

	// Branch for story/PAY-101 (fast-forward/merge ancestor check).
	runGit(repo, "checkout", "-b", "story/PAY-101")
	writeFile(t, filepath.Join(repo, "a.txt"), "pay-101\n")
	runGit(repo, "add", ".")
	runGit(repo, "commit", "-m", "work on payment")
	reviewedSHA := runGit(repo, "rev-parse", "HEAD")

	// Before merge to main: pr mode MUST fail.
	runGit(repo, "checkout", "main")
	if _, err := closableFor(repo, "PAY-101", "pr", closeOpts{reviewed: reviewedSHA}); err == nil {
		t.Fatal("unmerged PAY-101 should fail pr close")
	}

	// close: "none" succeeds without tag or merge.
	if _, err := closableFor(repo, "PAY-101", "none", closeOpts{}); err != nil {
		t.Fatalf("close=none should pass: %v", err)
	}

	// (i) Fast-forward / merge ancestor passes via reviewedSHA.
	runGit(repo, "merge", "--ff-only", "story/PAY-101")
	res, err := closableFor(repo, "PAY-101", "pr", closeOpts{reviewed: reviewedSHA})
	if err != nil || res.mergeCommit != reviewedSHA {
		t.Fatalf("ff merge close failed: res=%+v err=%v", res, err)
	}

	// (ii) Squash-merge passes via --commit <squash-sha> even when reviewedSHA is NOT an ancestor.
	runGit(repo, "checkout", "-b", "story/PAY-102")
	writeFile(t, filepath.Join(repo, "b.txt"), "pay-102\n")
	runGit(repo, "add", ".")
	runGit(repo, "commit", "-m", "wip")
	unmergedReviewed := runGit(repo, "rev-parse", "HEAD")
	runGit(repo, "checkout", "main")
	writeFile(t, filepath.Join(repo, "b.txt"), "pay-102\n")
	runGit(repo, "add", ".")
	runGit(repo, "commit", "-m", "squash commit for PAY-1010 and PAY-102 (#7)")
	squashSHA := runGit(repo, "rev-parse", "HEAD")

	res, err = closableFor(repo, "PAY-102", "pr", closeOpts{reviewed: unmergedReviewed, commit: squashSHA})
	if err != nil || res.mergeCommit != squashSHA {
		t.Fatalf("squash --commit close failed: res=%+v err=%v", res, err)
	}

	// (iii) --pr + commit-log boundary scan: PAY-102 matches, while PAY-10 MUST NOT match PAY-1010!
	prURL := "https://github.com/org/repo/pull/7"
	res, err = closableFor(repo, "PAY-102", "pr", closeOpts{reviewed: unmergedReviewed, pr: prURL})
	if err != nil || res.pr != prURL || res.mergeCommit != squashSHA {
		t.Fatalf("pr + log scan for PAY-102 failed: res=%+v err=%v", res, err)
	}
	if _, err := closableFor(repo, "PAY-10", "pr", closeOpts{pr: prURL}); err == nil {
		t.Fatal("PAY-10 MUST NOT match PAY-1010 in git log scan")
	}
	if _, err := closableFor(repo, "PAY-102", "pr", closeOpts{pr: "ftp://bad.example/pr/1"}); err == nil {
		t.Fatal("non-http(s) --pr URL must be rejected")
	}

	// End-to-end roadmap stage retro persists pr and merge_commit in roadmap.json.
	rmJSON := `{
  "project": "Payments",
  "kind": "jira",
  "close": "pr",
  "versions": [{
    "version": "PAY-102",
    "status": "planned",
    "ready": true,
    "stage": {"at": "live", "round": 1, "since": "2026-12-27T10:00:00Z", "reviewed": "` + unmergedReviewed[:7] + `"},
    "specs": [{"id": "PAY-102-1", "status": "complete", "title": "Done"}]
  }]
}`
	writeFile(t, filepath.Join(repo, "roadmap.json"), rmJSON)
	if err := roadmap([]string{"stage", "PAY-102", "retro", "--pr", prURL, "--folder", repo}); err != nil {
		t.Fatalf("roadmap stage PAY-102 retro --pr failed: %v", err)
	}
	r := readRoadmap(t, repo)
	v, _ := version(r, "PAY-102")
	if v.text("status") != "released" || v.text("pr") != prURL || v.text("merge_commit") != squashSHA {
		t.Fatalf("persisted Jira close fields wrong: status=%q pr=%q merge_commit=%q", v.text("status"), v.text("pr"), v.text("merge_commit"))
	}
}

// wayEvidenceMarker is in the attached file, so a test can see that no log text reaches roadmap.json.
const wayEvidenceMarker = "TABLE-MARKER-7f3a"

// gitIn runs git in dir with a committer identity, and fails the test on an error.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git(dir, append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// wayEvidence is a flock version in review whose project is a git repository, with a bundle of
// one attached file for the commit it was built as. It returns that commit and the bundle folder.
func wayEvidence(t *testing.T) (s *wayStand, sha, bundle string) {
	t.Helper()
	s = newWay(t)
	s.must("stage", "1.1.0", "build", "--way", "flock")
	s.talk("builder", "claude-sonnet-5-5", soon(), "build", "BUILT "+okCommit)
	s.must(workedArgs("builder", "build-spec", "--harness", claude)...)
	s.must("stage", "1.1.0", "review")
	gitIn(t, s.dir, "init", "-q", "-b", "main")
	gitIn(t, s.dir, "add", "-A")
	gitIn(t, s.dir, "commit", "-q", "-m", "built")
	sha = gitIn(t, s.dir, "rev-parse", "HEAD")
	note := filepath.Join(t.TempDir(), "table.md")
	writeFile(t, note, "| claim | proof |\n|---|---|\n| it greets | "+wayEvidenceMarker+" |\n")
	bundle = filepath.Join(t.TempDir(), "bundle")
	if err := evidenceCmd([]string{"attach", "--repo", s.dir, "--commit", sha, "--out", bundle, "--name", "table", "--file", note}, io.Discard); err != nil {
		t.Fatal(err)
	}
	return s, sha, bundle
}

// reviewWith is a flock review's worked command, given the bundle when evidence is non-empty.
func reviewWith(session string, evidence ...string) []string {
	args := workedArgs(session, "adversarial-review", "--harness", claude)
	if len(evidence) > 0 {
		args = append(args, "--evidence", evidence[0])
	}
	return args
}

func wayFileSHA(t *testing.T, path string) string {
	t.Helper()
	sum := sha256.Sum256([]byte(readFile(t, path)))
	return hex.EncodeToString(sum[:])
}

func TestWorkedEvidenceIsRecordedOnAPass(t *testing.T) {
	s, sha, bundle := wayEvidence(t)
	s.talk("rev-a", "claude-sonnet-5-5", soon(), "review", "PASS "+sha)
	s.must(reviewWith("rev-a", bundle)...)

	digest := wayFileSHA(t, filepath.Join(bundle, "evidence.json"))
	if by := s.by(); len(by) != 1 || by[0].text("evidence_digest") != digest || by[0].text("commit") != sha {
		t.Fatalf("by: %s, want evidence_digest %s", s.version().get("stage").(*object).bytes(), digest)
	}

	// A short commit is resolved to the full one before the bundle is checked.
	s.talk("rev-b", "claude-sonnet-5-5", soon(), "review", "PASS "+sha[:10])
	s.must(reviewWith("rev-b", bundle)...)
	if by := s.by(); len(by) != 2 || by[1].text("evidence_digest") != digest {
		t.Errorf("short commit: by %s", s.version().get("stage").(*object).bytes())
	}

	// The folder and what the logs say stay out of roadmap.json: only the digest is kept.
	raw := readFile(t, filepath.Join(s.dir, "roadmap.json"))
	quoted, _ := json.Marshal(bundle)
	for _, leak := range []string{string(quoted[1 : len(quoted)-1]), wayEvidenceMarker, "table.log"} {
		if strings.Contains(raw, leak) {
			t.Errorf("roadmap.json holds %q", leak)
		}
	}
	if !strings.Contains(raw, digest) {
		t.Error("roadmap.json lacks the digest")
	}
}

func TestWorkedEvidenceIsOptionalOnAPass(t *testing.T) {
	s, sha, _ := wayEvidence(t)
	s.talk("rev-a", "claude-sonnet-5-5", soon(), "review", "PASS "+sha)
	s.must(reviewWith("rev-a")...)
	if by := s.by(); len(by) != 1 || by[0].get("evidence_digest") != nil {
		t.Errorf("by: %s", s.version().get("stage").(*object).bytes())
	}
}

func TestWorkedEvidenceRefusesABundleThatDoesNotVerify(t *testing.T) {
	// A changed log: the PASS is refused and nothing is written.
	s, sha, bundle := wayEvidence(t)
	writeFile(t, filepath.Join(bundle, "table.log"), readFile(t, filepath.Join(bundle, "table.log"))+"edited\n")
	s.talk("rev-a", "claude-sonnet-5-5", soon(), "review", "PASS "+sha)
	s.refuses("doesn't verify", reviewWith("rev-a", bundle)...)

	// A bundle of another commit: a PASS of a second commit is refused with the first one's evidence.
	s, _, bundle = wayEvidence(t)
	gitIn(t, s.dir, "commit", "-q", "--allow-empty", "-m", "more")
	second := gitIn(t, s.dir, "rev-parse", "HEAD")
	s.talk("rev-b", "claude-sonnet-5-5", soon(), "review", "PASS "+second)
	s.refuses("doesn't verify", reviewWith("rev-b", bundle)...)

	// A folder that is not there.
	s, sha, _ = wayEvidence(t)
	s.talk("rev-c", "claude-sonnet-5-5", soon(), "review", "PASS "+sha)
	s.refuses("doesn't verify", reviewWith("rev-c", filepath.Join(t.TempDir(), "missing"))...)
}

func TestWorkedEvidenceIsNotCheckedOnABlock(t *testing.T) {
	s, sha, _ := wayEvidence(t)
	s.talk("rev-a", "claude-sonnet-5-5", soon(), "review", "BLOCKED "+sha)
	s.must(reviewWith("rev-a", filepath.Join(t.TempDir(), "missing"))...)
	if by := s.by(); len(by) != 1 || by[0].text("verdict") != "BLOCKED" || by[0].get("evidence_digest") != nil {
		t.Errorf("by: %s", s.version().get("stage").(*object).bytes())
	}
}

func TestWorkedEvidenceIsRefusedWhereNothingChecksIt(t *testing.T) {
	s, sha, bundle := wayEvidence(t)
	s.talk("rev-a", "claude-sonnet-5-5", soon(), "review", "PASS "+sha)
	s.refuses("needs --session or --mark", "worked", "1.1.0", "--skill", "adversarial-review", "--model", "m", "--harness", claude, "--evidence", bundle)
	s.refuses("needs the folder of the evidence", append(reviewWith("rev-a"), "--evidence", "")...)
	s.refuses("usage: arcadery roadmap", append(reviewWith("rev-a"), "--evidence_digest", "abc")...)

	// Only a review's PASS is checked: a test is not, and neither is a step that is not under way.
	s.must(reviewWith("rev-a")...)
	s.must("stage", "1.1.0", "test", "--commit", sha)
	s.refuses("is not in review", workedArgs("rev-a", "test-as-user", "--harness", claude, "--evidence", bundle)...)

	// A version with no way has no review to check the bundle against.
	s = newWay(t)
	writeFile(t, filepath.Join(s.dir, "roadmap.json"), strings.Replace(going, `"ready": true`, `"stage": {"at": "review", "round": 1, "since": "2026-12-14T10:00:00Z"}`, 1))
	s.refuses("has none", "worked", "1.1.0", "--session", "rev-a", "--skill", "adversarial-review", "--model", "m", "--evidence", bundle)

	// A Solo version in build is not in review either.
	s = newWay(t)
	s.must("stage", "1.1.0", "build", "--way", "solo")
	s.refuses("is not in review", workedArgs(adaID, "build-spec", "--evidence", bundle)...)
}

func TestWorkedEvidenceOnASoloReview(t *testing.T) {
	s := newWay(t)
	s.must("stage", "1.1.0", "build", "--way", "solo")
	s.talk(adaID, "claude-sonnet-5-5", soon(), "build", "BUILT")
	s.must(workedArgs(adaID, "build-spec")...)
	s.must("stage", "1.1.0", "review")
	gitIn(t, s.dir, "init", "-q", "-b", "main")
	gitIn(t, s.dir, "add", "-A")
	gitIn(t, s.dir, "commit", "-q", "-m", "built")
	sha := gitIn(t, s.dir, "rev-parse", "HEAD")
	note := filepath.Join(t.TempDir(), "table.md")
	writeFile(t, note, "| claim | proof |\n|---|---|\n| it greets | "+wayEvidenceMarker+" |\n")
	bundle := filepath.Join(t.TempDir(), "bundle")
	if err := evidenceCmd([]string{"attach", "--repo", s.dir, "--commit", sha, "--out", bundle, "--name", "table", "--file", note}, io.Discard); err != nil {
		t.Fatal(err)
	}

	s.sub(adaID, "good", "claude-sonnet-5-5", soon(), "PASS "+sha)
	s.must(append(workedArgs(adaID, "adversarial-review", "--reviewer", "agent-good"), "--evidence", bundle)...)
	digest := wayFileSHA(t, filepath.Join(bundle, "evidence.json"))
	if by := s.by(); len(by) != 1 || by[0].text("evidence_digest") != digest || by[0].text("reviewer") != "agent-good" {
		t.Errorf("by: %s", s.version().get("stage").(*object).bytes())
	}
}

// checkWorked, not the command line, decides what evidence_digest is: a caller's value is dropped.
func TestWorkedEvidenceDigestIsNeverTakenAsGiven(t *testing.T) {
	s := newWay(t)
	s.must("stage", "1.1.0", "build", "--way", "flock")
	flags := map[string]string{"evidence_digest": "forged", "commit": "forged", "harness": claude}
	if err := checkWorked(readRoadmap(t, s.dir), s.dir, "1.1.0", flags); err != nil {
		t.Fatal(err)
	}
	if _, ok := flags["evidence_digest"]; ok {
		t.Error("the caller's evidence_digest was kept")
	}
	if _, ok := flags["commit"]; ok {
		t.Error("the caller's commit was kept")
	}
}
