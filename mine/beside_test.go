package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// besideStand is a project with its own repository where 1.1.0 and 1.2.0 were started beside each other.
type besideStand struct {
	*wayStand
	began time.Time
}

func besideAt(step string, since time.Time) string {
	return laneReady + fmt.Sprintf(`, "way": "flock", "stage": {"at": %q, "round": 1, "since": %q}`, step, since.Format(time.RFC3339))
}

// newBeside has 1.1.0 change a.go and 1.2.0 change b.go and docs, both in build.
func newBeside(t *testing.T) *besideStand {
	t.Helper()
	s := &besideStand{newLanes(t, ""), time.Now().Add(-time.Hour).Truncate(time.Second)}
	for _, skill := range []string{"build-spec", "adversarial-review", "test-as-user"} {
		writeFile(t, filepath.Join(mineDir(), "skills", skill, "SKILL.md"), skill)
	}
	writeFile(t, filepath.Join(s.dir, "a.go"), "a\n")
	gitIn(t, s.dir, "add", "a.go")
	gitIn(t, s.dir, "commit", "-q", "-m", "a")
	s.lanes("build", "build")
	return s
}

func (s *besideStand) lanes(one, two string) {
	s.sets(laneMap("", laneVersion("1.1.0", besideAt(one, s.began), laneSpec("A-1", `["a.go"]`, "")), laneVersion("1.2.0", besideAt(two, s.began), laneSpec("A-2", `["b.go", "docs"]`, ""))))
}

// edit changes the roadmap as an editor would.
func (s *besideStand) edit(do func(r *object)) {
	s.t.Helper()
	r := readRoadmap(s.t, s.dir)
	do(r)
	s.sets(string(r.bytes()))
}

// branch commits files on a branch of its own, begun from from; a nil text takes the file away.
func (s *besideStand) branch(name, from string, files map[string]string) string {
	s.t.Helper()
	tree := filepath.Join(s.t.TempDir(), "tree")
	if _, err := git(s.dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+name); err == nil {
		gitIn(s.t, s.dir, "worktree", "add", "-q", tree, name)
	} else {
		gitIn(s.t, s.dir, "worktree", "add", "-q", "-b", name, tree, from)
	}
	defer gitIn(s.t, s.dir, "worktree", "remove", "--force", tree)
	for file, text := range files {
		if text == "" {
			gitIn(s.t, tree, "rm", "-q", "--", file)
			continue
		}
		writeFile(s.t, filepath.Join(tree, filepath.FromSlash(file)), text)
		gitIn(s.t, tree, "add", "-f", "--", file)
	}
	gitIn(s.t, tree, "commit", "-q", "--allow-empty", "-m", name)
	return gitIn(s.t, tree, "rev-parse", "HEAD")
}

// built names a builder for 1.2.0, and passed and tested a reviewer and a tester for a commit.
func (s *besideStand) built(commit string) {
	s.t.Helper()
	s.talk("builder", "claude-sonnet-5-5", soon(), "build", "BUILT "+commit)
	s.must("worked", "1.2.0", "--session", "builder", "--skill", "build-spec", "--model", "m", "--harness", claude)
}

func (s *besideStand) judged(who, skill, word, commit string) {
	s.t.Helper()
	s.talk(who, "claude-sonnet-5-5", soon(), "judge", word+" "+commit)
	s.must("worked", "1.2.0", "--session", who, "--skill", skill, "--model", "m", "--harness", claude)
}

func (s *besideStand) review(commit string) error {
	return s.run("stage", "1.2.0", "review", "--commit", commit)
}

// toTest brings 1.2.0 from build through its review and its test, without going to ship.
func (s *besideStand) toTest(commit string) {
	s.t.Helper()
	s.built(commit)
	s.must("stage", "1.2.0", "review", "--commit", commit)
	s.judged("reviewer "+commit[:4], "adversarial-review", "PASS", commit)
	s.must("stage", "1.2.0", "test", "--commit", commit)
	s.judged("tester "+commit[:4], "test-as-user", "PASS", commit)
}

func (s *besideStand) stageObject(name string) *object {
	s.t.Helper()
	v, err := version(readRoadmap(s.t, s.dir), name)
	if err != nil {
		s.t.Fatal(err)
	}
	st, _ := v.get("stage").(*object)
	return st
}

// origin gives the project a remote, and returns its folder.
func (s *besideStand) origin() string {
	s.t.Helper()
	bare := filepath.Join(s.t.TempDir(), "origin.git")
	gitIn(s.t, s.dir, "init", "-q", "--bare", "-b", "main", bare)
	gitIn(s.t, s.dir, "remote", "add", "origin", bare)
	gitIn(s.t, s.dir, "push", "-q", "origin", "main")
	gitIn(s.t, s.dir, "fetch", "-q", "origin")
	return bare
}

// Proofs 1 and 2.
func TestAReviewBesideAnotherNamesItsCommit(t *testing.T) {
	s := newBeside(t)
	good := s.branch("two", "main", map[string]string{"b.go": "b\n", "docs/x.md": "x\n"})
	s.built(good)
	s.refuses("say which commit is the finished build", "stage", "1.2.0", "review")
	before := readFile(t, filepath.Join(s.dir, "roadmap.json"))
	for _, as := range []string{good, good[:9], "two"} {
		s.sets(before)
		s.must("stage", "1.2.0", "review", "--commit", as)
		if got := s.stageObject("1.2.0").text("commit"); got != good || s.stageOf("1.2.0") != "review" {
			t.Errorf("%s: in %s with %q", as, s.stageOf("1.2.0"), got)
		}
	}
	s.sets(before)
	more := s.branch("two", "", map[string]string{"c.go": "c\n"})
	s.refuses("1.2.0 changed what none of its specs names: c.go.", "stage", "1.2.0", "review", "--commit", more)
	s.sets(strings.Replace(before, `"b.go"`, `"b.go", "c.go"`, 1))
	if err := s.review(more); err != nil {
		t.Errorf("c.go is declared now: %v", err)
	}
}

// Proof 3, and 19's other order.
func TestAFileOfAnotherRunningVersion(t *testing.T) {
	s := newBeside(t)
	changed := s.branch("changed", "main", map[string]string{"a.go": "mine\n", "b.go": "b\n"})
	moved := s.branch("moved", "main", map[string]string{"a.go": "", "docs/a.go": "a\n"})
	s.built(changed)
	before := readFile(t, filepath.Join(s.dir, "roadmap.json"))
	say := "1.2.0 changed a.go, which 1.1.0 is changing too: undo it, or wait until 1.1.0 is in retro and take in main"
	for _, as := range []string{`"a.go"`, `"A.go"`, `"./a.go"`} {
		for _, declared := range []bool{false, true} {
			text := strings.Replace(before, `"a.go"`, as, 1)
			if declared {
				text = strings.Replace(text, `"b.go"`, `"b.go", "a.go"`, 1)
			}
			s.sets(text)
			s.refuses(say, "stage", "1.2.0", "review", "--commit", changed)
			s.refuses(say, "stage", "1.2.0", "review", "--commit", moved)
		}
	}
	s.sets(strings.Replace(before, `"versions"`, `"shared_files": ["a.go"], "versions"`, 1))
	if err := s.review(changed); err != nil {
		t.Errorf("a.go is shared: %v", err)
	}
	for _, wrong := range []string{"", "mine/*"} {
		s.sets(before)
		s.edit(func(r *object) {
			v, _ := version(r, "1.1.0")
			list := []any{}
			if wrong != "" {
				list = append(list, wrong)
			}
			v.objects("specs")[0].set("touches", list)
		})
		s.refuses("what 1.1.0 changes can't be told: A-1", "stage", "1.2.0", "review", "--commit", changed)
	}

	// The earlier one can't wait for the later one, which waits for it to ship.
	s.sets(before)
	s.talk("builder one", "claude-sonnet-5-5", soon(), "build", "BUILT "+changed)
	s.must(workedArgs("builder one", "build-spec", "--harness", claude)...)
	err := s.run("stage", "1.1.0", "review", "--commit", changed)
	if err == nil || !strings.Contains(err.Error(), "which 1.2.0 is changing too: undo it, or send 1.2.0 back to planning") || strings.Contains(err.Error(), "wait") {
		t.Errorf("1.1.0 first: %v", err)
	}
	for _, at := range []string{"ship", "live"} {
		s.edit(func(r *object) {
			v, _ := version(r, "1.2.0")
			st, _ := v.get("stage").(*object)
			st.set("at", at)
		})
		err := s.run("stage", "1.1.0", "review", "--commit", changed)
		if err == nil || !strings.Contains(err.Error(), "wait until 1.2.0 is in retro") || strings.Contains(err.Error(), "planning") {
			t.Errorf("the later one in %s: %v", at, err)
		}
	}
}

// Proof 4: the person's git settings and folder make no difference.
func TestChangedFilesWhateverTheSettings(t *testing.T) {
	s := newBeside(t)
	top := s.dir
	sub := filepath.Join(top, "app")
	sha := s.branch("two", "main", map[string]string{"docs/ação.md": "x\n", " lead.txt": "x\n", "b.go": "b\n", "a.go": ""})
	gitIn(t, top, "config", "diff.relative", "true")
	gitIn(t, top, "config", "diff.renames", "copies")
	gitIn(t, top, "config", "diff.external", "false")
	gitIn(t, top, "config", "log.showSignature", "true")
	base := gitIn(t, top, "rev-parse", "main")
	got, err := changedFiles(top, base, sha)
	if err != nil || strings.Join(got, "|") != " lead.txt|a.go|b.go|docs/ação.md" {
		t.Fatalf("%q, %v", got, err)
	}
	text := readFile(t, filepath.Join(top, "roadmap.json"))
	writeFile(t, filepath.Join(sub, "roadmap.json"), text)
	_, err = checkBeside(sub, readRoadmap(t, sub), "1.2.0", "review", sha, "")
	if err == nil || !strings.Contains(err.Error(), "names:  lead.txt, a.go. Undo") || !strings.Contains(err.Error(), "changed a.go, which 1.1.0") {
		t.Errorf("from a subfolder: %v", err)
	}
}

// Proof 5: the same checks before the test, and another commit in the same round.
func TestANewCommitInTheSameReview(t *testing.T) {
	s := newBeside(t)
	a := s.branch("two", "main", map[string]string{"b.go": "b\n", "a.go": "mine\n"})
	s.edit(func(r *object) { // 1.2.0 runs alone and declares both
		one, _ := version(r, "1.1.0")
		one.drop("stage")
		two, _ := version(r, "1.2.0")
		two.objects("specs")[0].set("touches", []any{"b.go", "a.go"})
	})
	s.built(a)
	s.must("stage", "1.2.0", "review")
	s.judged("first", "adversarial-review", "PASS", a)
	s.edit(func(r *object) { // what an editor can do and a start can't
		one, _ := version(r, "1.1.0")
		st := &object{}
		st.set("at", "build")
		st.set("since", time.Now().Format(time.RFC3339))
		one.set("stage", st)
	})
	s.refuses("which 1.1.0 is changing too", "stage", "1.2.0", "test", "--commit", a)
	b := s.branch("two", "", map[string]string{"a.go": "a\n"})
	s.refuses("say why", "stage", "1.2.0", "review", "--commit", b)
	s.must("stage", "1.2.0", "review", "--commit", b, "--why", "undid a.go")
	if st := s.stageObject("1.2.0"); fmt.Sprint(st.get("round")) != "1" || st.text("commit") != b || st.get("by") != nil {
		t.Errorf("stage %s", st.bytes())
	}
	s.refuses("is in review with "+b[:10], "stage", "1.2.0", "test", "--commit", a)
	s.refuses("no review of "+b[:10], "stage", "1.2.0", "test", "--commit", b)
	s.refuses("already in review with", "stage", "1.2.0", "review", "--commit", b, "--why", "again")
	s.judged("first", "adversarial-review", "PASS", a) // late
	s.refuses("is in review with "+b[:10], "stage", "1.2.0", "test", "--commit", a)
	s.refuses("no review of "+b[:10], "stage", "1.2.0", "test", "--commit", b)
	s.judged("second", "adversarial-review", "PASS", b)
	s.must("stage", "1.2.0", "test", "--commit", b)
}

// Proof 18: what was found wrong goes back to build.
func TestABlockedReviewDoesNotMoveOn(t *testing.T) {
	s := newBeside(t)
	a := s.branch("two", "main", map[string]string{"b.go": "b\n"})
	b := s.branch("two", "", map[string]string{"b.go": "b2\n"})
	s.built(a)
	s.must("stage", "1.2.0", "review", "--commit", a)
	s.judged("first", "adversarial-review", "BLOCKED", a)
	s.refuses("stage 1.2.0 build --why", "stage", "1.2.0", "review", "--commit", b, "--why", "x")
	// Passing the next commit doesn't take back what was said of this one.
	s.judged("first", "adversarial-review", "PASS", b)
	s.refuses("stage 1.2.0 build --why", "stage", "1.2.0", "review", "--commit", b, "--why", "x")
	// Passing this one does.
	s.judged("first", "adversarial-review", "PASS", a)
	s.must("stage", "1.2.0", "review", "--commit", b, "--why", "x")
}

// Proofs 6 and 16: one at a time, in the order of the roadmap.
func TestVersionsShipInOrder(t *testing.T) {
	s := newBeside(t)
	sha := s.branch("two", "main", map[string]string{"b.go": "b\n"})
	s.toTest(sha)
	s.refuses("1.1.0 comes first and is being built", "stage", "1.2.0", "ship", "--commit", sha)
	tested := readFile(t, filepath.Join(s.dir, "roadmap.json"))
	for _, at := range []string{"ship", "live"} {
		s.edit(func(r *object) {
			one, _ := version(r, "1.1.0")
			st, _ := one.get("stage").(*object)
			st.set("at", at)
		})
		err := s.run("stage", "1.2.0", "ship", "--commit", sha)
		if err == nil || !strings.Contains(err.Error(), "can't be shipped yet: 1.1.0 is being") || strings.Contains(err.Error(), "planning") {
			t.Errorf("1.1.0 in %s: %v", at, err)
		}
	}
	s.sets(tested)
	s.must("stage", "1.1.0", "plan", "--why", "later")
	s.must("stage", "1.2.0", "ship", "--commit", sha)

	// A later one doesn't hold it up.
	s.sets(strings.Replace(tested, `"1.1.0"`, `"1.3.0"`, 1))
	s.edit(func(r *object) {
		list := r.get("versions").([]any)
		r.set("versions", []any{list[0], list[2], list[1]})
	})
	s.must("stage", "1.2.0", "ship", "--commit", sha)
	s.must("stage", "1.2.0", "live")
	s.edit(func(r *object) {
		two, _ := version(r, "1.2.0")
		two.objects("specs")[0].set("status", "complete")
	})
	gitIn(t, s.dir, "tag", "v1.2.0")
	s.must("stage", "1.2.0", "retro")
	s.must("rollback", "1.2.0", "--why", "it broke")
	if got := readRoadmap(t, s.dir).text("current"); got != "1.0.0" {
		t.Errorf("current %s", got)
	}
}

// shippedOne says 1.1.0 went to ship and is now at step; "" is done with it.
func (s *besideStand) shippedOne(step string) {
	s.t.Helper()
	s.edit(func(r *object) {
		one, _ := version(r, "1.1.0")
		h := &object{}
		h.set("step", "ship")
		h.set("started", time.Now().Format(time.RFC3339))
		one.set("history", []any{h})
		switch step {
		case "", "retro":
			one.drop("stage")
			if step == "retro" {
				st := &object{}
				st.set("at", step)
				one.set("stage", st)
			}
			was, _ := version(r, "1.0.0")
			was.set("status", "released")
			one.set("status", "current")
			r.set("current", "1.1.0")
		default:
			st, _ := one.get("stage").(*object)
			st.set("at", step)
		}
	})
}

// Proofs 7, 8 and 21.
func TestWhatShippedBesideIsTakenIn(t *testing.T) {
	for _, step := range []string{"retro", ""} {
		s := newBeside(t)
		old := s.branch("two", "main", map[string]string{"b.go": "b\n"})
		s.toTest(old)
		writeFile(t, filepath.Join(s.dir, "a.go"), "one\n")
		gitIn(t, s.dir, "commit", "-q", "-am", "1.1.0 is merged")
		merged := gitIn(t, s.dir, "rev-parse", "main")
		s.shippedOne(step)
		for _, say := range []string{"1.1.0 shipped while 1.2.0 was under way", merged[:10] + " 1.1.0 is merged", `stage 1.2.0 review --commit <new sha> --why "took in 1.1.0"`} {
			s.refuses(say, "stage", "1.2.0", "ship", "--commit", old)
			s.refuses(say, "stage", "1.2.0", "review", "--commit", old)
		}
		s.branch("two", "", nil)
		tree := filepath.Join(t.TempDir(), "two")
		gitIn(t, s.dir, "worktree", "add", "-q", tree, "two")
		gitIn(t, tree, "merge", "-q", "--no-edit", "main")
		took := gitIn(t, tree, "rev-parse", "HEAD")
		s.must("stage", "1.2.0", "review", "--commit", took, "--why", "took in 1.1.0")
		s.judged("again", "adversarial-review", "PASS", took)
		s.must("stage", "1.2.0", "test", "--commit", took)
		s.judged("tester again", "test-as-user", "PASS", took)
		tested := readFile(t, filepath.Join(s.dir, "roadmap.json"))
		// Only the roadmap changed on main since.
		gitIn(t, s.dir, "add", "roadmap.json")
		gitIn(t, s.dir, "commit", "-q", "-m", "roadmap")
		s.must("stage", "1.2.0", "ship", "--commit", took)
		if got := fmt.Sprint(s.stageObject("1.2.0").get("round")); got != "1" {
			t.Errorf("round %s", got)
		}
		// A note counts, and its subject is made safe to print.
		s.sets(tested)
		writeFile(t, filepath.Join(s.dir, "HANDOFF.md"), "note\n")
		gitIn(t, s.dir, "add", "HANDOFF.md")
		gitIn(t, s.dir, "commit", "-q", "-m", "a\x1b[31mnote "+strings.Repeat("n", 300))
		note := gitIn(t, s.dir, "rev-parse", "HEAD")
		err := s.run("stage", "1.2.0", "ship", "--commit", took)
		want := note[:10] + ` a\x1b[31mnote nnn`
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "\x1b") || strings.Contains(err.Error(), strings.Repeat("n", 200)) {
			t.Errorf("a note: %v", err)
		}
	}
}

// Proofs 8 and 9: however it was merged, and when it went back after.
func TestEveryWayOfMergingCounts(t *testing.T) {
	for how, steps := range map[string][]string{"merge": {"retro", "build", "live"}, "squash": {"retro"}, "rebase": {"retro"}, "remote": {"retro", "build"}} {
		for _, now := range steps {
			s := newBeside(t)
			bare := s.origin()
			old := s.branch("two", "main", map[string]string{"b.go": "b\n"})
			one := s.branch("one", "main", map[string]string{"a.go": "one\n"})
			s.built(old)
			switch how {
			case "merge":
				gitIn(t, s.dir, "merge", "-q", "--no-ff", "--no-edit", one)
			case "squash":
				gitIn(t, s.dir, "merge", "-q", "--squash", one)
				gitIn(t, s.dir, "commit", "-q", "-m", "squashed")
			case "rebase":
				gitIn(t, s.dir, "cherry-pick", one)
			case "remote":
				gitIn(t, s.dir, "push", "-q", bare, one+":refs/heads/main")
			}
			s.shippedOne(now)
			s.refuses("1.1.0 shipped while 1.2.0 was under way", "stage", "1.2.0", "review", "--commit", old)
		}
	}
}

// Proof 10: a base is found or refused, never guessed.
func TestTheBaseIsNeverGuessed(t *testing.T) {
	s := newBeside(t)
	good := s.branch("two", "main", map[string]string{"b.go": "b\n"})
	s.built(good)
	s.refuses("is no commit", "stage", "1.2.0", "review", "--commit", "0123456789abcdef0123456789abcdef01234567")
	tree := gitIn(t, s.dir, "rev-parse", good+"^{tree}")
	alone := gitIn(t, s.dir, "commit-tree", "-m", "alone", tree)
	s.refuses("shares no history with main", "stage", "1.2.0", "review", "--commit", alone)
	if err := func() error {
		_, err := checkBeside(s.dir, readRoadmap(t, s.dir), "1.2.0", "review", good, "")
		return err
	}(); err != nil {
		t.Errorf("without a remote: %v", err)
	}
	// Two commits already on main.
	was := gitIn(t, s.dir, "rev-parse", "main")
	gitIn(t, s.dir, "merge", "-q", "--ff-only", good)
	s.refuses("is on main already", "stage", "1.2.0", "review", "--commit", good)
	bare := s.origin()
	s.refuses("is on main already", "stage", "1.2.0", "review", "--commit", good)
	// main here and there went different ways, and the branch took in both.
	gitIn(t, s.dir, "update-ref", "refs/heads/main", was)
	gitIn(t, s.dir, "push", "-q", "--force", "origin", was+":main")
	gitIn(t, s.dir, "reset", "-q", "--hard")
	s.lanes("build", "build")
	s.built(good)
	there := s.branch("there", was, map[string]string{"docs/there.md": "x\n"})
	here := s.branch("here", was, map[string]string{"docs/here.md": "x\n"})
	both := s.branch("both", there, nil)
	work := filepath.Join(t.TempDir(), "both")
	gitIn(t, s.dir, "worktree", "add", "-q", work, "both")
	gitIn(t, work, "merge", "-q", "--no-edit", here)
	both = gitIn(t, work, "rev-parse", "HEAD")
	both = gitIn(t, s.dir, "commit-tree", "-m", "more", "-p", both, both+"^{tree}")
	gitIn(t, s.dir, "push", "-q", bare, there+":refs/heads/main")
	gitIn(t, s.dir, "update-ref", "refs/heads/main", here)
	s.refuses("main here and on the remote went different ways", "stage", "1.2.0", "review", "--commit", both)
	// A remote with a history of its own is no measure.
	gitIn(t, s.dir, "update-ref", "refs/heads/main", was)
	gitIn(t, s.dir, "push", "-q", "--force", bare, alone+":refs/heads/main")
	if err := s.review(good); err != nil {
		t.Errorf("a remote with its own history: %v", err)
	}
}

// Proofs 11 and 17: nothing new for one version, nor without git.
func TestNothingNewIsAskedOfOneVersion(t *testing.T) {
	s := newWay(t)
	s.must("stage", "1.1.0", "build", "--way", "flock")
	on := []string{"--harness", claude}
	s.talk("builder", "claude-sonnet-5-5", soon(), "build", "BUILT "+okCommit)
	s.must(workedArgs("builder", "build-spec", on...)...)
	text := readFile(t, filepath.Join(s.dir, "roadmap.json"))
	// 1.0.0 shipped beside it, and there is no git.
	r := load(t, text)
	was, _ := version(r, "1.0.0")
	h := &object{}
	h.set("step", "ship")
	h.set("started", time.Now().Add(time.Hour).Format(time.RFC3339))
	was.set("history", []any{h})
	for _, text := range []string{text, string(r.bytes())} {
		s.sets(text)
		s.must("stage", "1.1.0", "review")
		s.talk("reviewer", "claude-sonnet-5-5", soon(), "review", "PASS "+okCommit)
		s.must(workedArgs("reviewer", "adversarial-review", on...)...)
		s.must("stage", "1.1.0", "test", "--commit", okCommit)
		s.talk("tester", "claude-sonnet-5-5", soon(), "test", "PASS "+okCommit)
		s.must(workedArgs("tester", "test-as-user", on...)...)
		s.must("stage", "1.1.0", "ship", "--commit", okCommit)
	}
}

// Proofs 14 and 20: the remote is asked first, and a ship needs its answer.
func TestTheRemoteIsAsked(t *testing.T) {
	s := newBeside(t)
	sha := s.branch("two", "main", map[string]string{"b.go": "b\n"})
	bare := s.origin()
	s.built(sha)
	away := bare + ".away"
	if err := os.Rename(bare, away); err != nil {
		t.Fatal(err)
	}
	if err := s.review(sha); err != nil {
		t.Fatalf("a review goes by what is here: %v", err)
	}
	s.judged("reviewer", "adversarial-review", "PASS", sha)
	s.must("stage", "1.2.0", "test", "--commit", sha)
	s.judged("tester", "test-as-user", "PASS", sha)
	s.edit(func(r *object) { // a later one runs, and the earlier one shipped
		list := r.get("versions").([]any)
		r.set("versions", []any{list[0], list[2], list[1]})
	})
	s.refuses("can't be shipped without knowing what is on the remote: git ls-remote", "stage", "1.2.0", "ship", "--commit", sha)
	tested := readFile(t, filepath.Join(s.dir, "roadmap.json"))
	gitIn(t, s.dir, "remote", "set-url", "origin", away)
	gitIn(t, away, "branch", "-m", "main", "elsewhere")
	for _, remote := range []bool{true, false} {
		for _, shipped := range []bool{false, true} {
			s.sets(tested)
			if shipped {
				s.shippedOne("")
			}
			s.must("stage", "1.2.0", "ship", "--commit", sha)
		}
		if remote {
			gitIn(t, s.dir, "remote", "remove", "origin")
		}
	}

	// A clone that only follows another branch holds an old main.
	gitIn(t, away, "branch", "-m", "elsewhere", "main")
	gitIn(t, s.dir, "remote", "add", "origin", away)
	gitIn(t, s.dir, "fetch", "-q", "origin", "main:refs/remotes/origin/main")
	gitIn(t, s.dir, "config", "remote.origin.fetch", "+refs/heads/other:refs/remotes/origin/other")
	one := s.branch("one", "main", map[string]string{"a.go": "one\n"})
	gitIn(t, s.dir, "push", "-q", away, one+":refs/heads/main")
	s.sets(tested)
	s.shippedOne("")
	s.refuses("1.1.0 shipped while 1.2.0 was under way, and "+sha[:10]+" doesn't have what is on main on the remote since: "+one[:10], "stage", "1.2.0", "ship", "--commit", sha)
}

// Proof 7's end: git that can't answer is never a yes.
func TestGitThatFailsIsARefusal(t *testing.T) {
	s := newBeside(t)
	sha := s.branch("two", "main", map[string]string{"b.go": "b\n"})
	s.built(sha)
	blob := gitIn(t, s.dir, "rev-parse", sha+"^{tree}")
	path := filepath.Join(s.dir, ".git", "objects", blob[:2], blob[2:])
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	s.refuses("git diff", "stage", "1.2.0", "review", "--commit", sha)
}

// Proof 13: a version Barrage built is shipped under the same rules.
func TestAShipAfterBarrageIsChecked(t *testing.T) {
	s := newBeside(t)
	sha := s.branch("two", "main", map[string]string{"b.go": "b\n"})
	s.edit(func(r *object) {
		two, _ := version(r, "1.2.0")
		two.set("way", barrageWay)
		st, _ := two.get("stage").(*object)
		st.set("at", "test")
		st.set("reviewed", sha)
		b := &object{}
		b.set("session", "runner")
		b.set("verdict", "PASS")
		b.set("commit", sha)
		st.set("by", []any{b})
		h := &object{}
		h.set("step", "build")
		h.set("started", s.began.Format(time.RFC3339))
		two.set("history", []any{h})
	})
	tested := readFile(t, filepath.Join(s.dir, "roadmap.json"))
	s.shippedOne("ship")
	s.refuses("1.1.0 is being shipped", "stage", "1.2.0", "ship", "--commit", sha)
	s.sets(tested)
	writeFile(t, filepath.Join(s.dir, "a.go"), "one\n")
	gitIn(t, s.dir, "commit", "-q", "-am", "1.1.0 is merged")
	s.shippedOne("")
	s.refuses("1.1.0 shipped while", "stage", "1.2.0", "ship", "--commit", sha)
}

// Proof 15: names from git are printed on one clean line.
func TestStrangeFileNamesArePrintedSafely(t *testing.T) {
	var files []string
	files = append(files, "a\n\x1b[31mred")
	for i := range 12 {
		files = append(files, fmt.Sprintf("f%02d", i))
	}
	r := load(t, laneMap("", laneVersion("1.1.0", laneAt("build"), laneSpec("A-1", `["x"]`, ""))))
	v, _ := version(r, "1.1.0")
	err := keptApart(r, v, nil, files, "")
	want := `names: a\n\x1b[31mred, f00, f01, f02, f03, f04, f05, f06, f07, f08 and 3 more. Undo`
	if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "\n") {
		t.Errorf("%v, want %s", err, want)
	}
}

// What is read before the roadmap is locked must still hold once it is.
func TestTheCheckHoldsUnderTheLock(t *testing.T) {
	s := newBeside(t)
	sha := s.branch("two", "main", map[string]string{"b.go": "b\n"})
	s.built(sha)
	r := readRoadmap(t, s.dir)
	found, err := checkBeside(s.dir, r, "1.2.0", "review", sha, "")
	if err != nil {
		t.Fatal(err)
	}
	one, _ := version(r, "1.1.0")
	one.objects("specs")[0].set("touches", []any{"b.go"})
	if _, err := stageChecked(r, s.dir, "1.2.0", "review", map[string]string{"commit": sha}, found, time.Now(), nil); err != errMeanwhile {
		t.Errorf("1.1.0 touches b.go now: %v", err)
	}
}

// Another commit of a version in review gets the same checks as its first.
func TestAnotherCommitInReviewIsCheckedToo(t *testing.T) {
	s := newBeside(t)
	first := s.branch("two", "main", map[string]string{"b.go": "b\n"})
	s.built(first)
	s.must("stage", "1.2.0", "review", "--commit", first)
	again := func(commit string) []string {
		return []string{"stage", "1.2.0", "review", "--commit", commit, "--why", "another one"}
	}
	s.refuses("which 1.1.0 is changing too", again(s.branch("shared", "two", map[string]string{"a.go": "mine\n"}))...)
	s.refuses("c.go", again(s.branch("undeclared", "two", map[string]string{"c.go": "c\n"}))...)
	s.refuses("nowhere", again("nowhere")...)
	s.refuses("already in review with", again(first[:9])...)
	if got := s.stageObject("1.2.0").text("commit"); got != first {
		t.Fatalf("a refused commit was recorded: %s", got)
	}
	second := s.branch("two", "", map[string]string{"b.go": "b2\n"})
	writeFile(t, filepath.Join(s.dir, "a.go"), "one\n")
	gitIn(t, s.dir, "commit", "-q", "-am", "1.1.0 is merged")
	s.shippedOne("retro")
	s.refuses("1.1.0 shipped while 1.2.0 was under way", again(second)...)
}

// A short sha or a branch is kept as the full sha, so the version can go on, also when it runs alone.
func TestAnotherCommitInReviewIsKeptInFull(t *testing.T) {
	for _, alone := range []bool{false, true} {
		s := newBeside(t)
		if alone {
			s.edit(func(r *object) {
				one, _ := version(r, "1.1.0")
				one.drop("stage")
			})
		}
		first := s.branch("two", "main", map[string]string{"b.go": "b\n"})
		s.built(first)
		s.must("stage", "1.2.0", "review", "--commit", first[:9])
		for i, short := range []bool{true, false} {
			sha := s.branch("two", "", map[string]string{"b.go": fmt.Sprint("b", i, "\n")})
			typed := "two"
			if short {
				typed = sha[:9]
			}
			s.must("stage", "1.2.0", "review", "--commit", typed, "--why", "another one")
			if got := s.stageObject("1.2.0").text("commit"); got != sha {
				t.Fatalf("alone %v: %q was kept as %q, not %s", alone, typed, got, sha)
			}
			first = sha
		}
		// One that an older Arcadery kept short.
		s.edit(func(r *object) {
			v, _ := version(r, "1.2.0")
			v.get("stage").(*object).set("commit", first[:9])
		})
		s.judged("reviewer", "adversarial-review", "PASS", first)
		s.must("stage", "1.2.0", "test", "--commit", first)
	}
}

// Proof 15, for spec ids: a running version with many specs that don't say what they touch.
func TestSpecsThatDoNotSayAreCutAtTen(t *testing.T) {
	s := newBeside(t)
	s.edit(func(r *object) {
		one, _ := version(r, "1.1.0")
		var specs []any
		for i := range 14 {
			spec := &object{}
			spec.set("id", fmt.Sprintf("N-%d", i+1))
			spec.set("title", "t")
			spec.set("status", "in_progress")
			specs = append(specs, spec)
		}
		one.set("specs", specs)
	})
	sha := s.branch("two", "main", map[string]string{"b.go": "b\n"})
	s.built(sha)
	s.refuses("N-10 doesn't say what it touches and 4 more. Correct", "stage", "1.2.0", "review", "--commit", sha)
}

func TestBesideNonOriginRemoteAndMultipleRemotes(t *testing.T) {
	s := newBeside(t)
	bare := filepath.Join(t.TempDir(), "remote.git")
	gitIn(t, t.TempDir(), "init", "--bare", "-q", bare)
	gitIn(t, bare, "symbolic-ref", "HEAD", "refs/heads/main") // whatever this computer calls a first branch
	gitIn(t, s.dir, "remote", "add", "upstream", bare)
	gitIn(t, s.dir, "push", "-q", "upstream", "main")
	gitIn(t, s.dir, "fetch", "-q", "upstream")
	sha := s.branch("two", "main", map[string]string{"b.go": "b\n"})
	s.toTest(sha)

	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, t.TempDir(), "clone", "-q", bare, other)
	gitIn(t, other, "config", "user.email", "t@example.com")
	gitIn(t, other, "config", "user.name", "t")
	writeFile(t, filepath.Join(other, "a.go"), "shipped\n")
	gitIn(t, other, "add", "a.go")
	gitIn(t, other, "commit", "-q", "-m", "ship 1.1.0")
	gitIn(t, other, "push", "-q", "origin", "main")

	s.edit(func(r *object) {
		one, _ := version(r, "1.1.0")
		one.get("stage").(*object).set("at", "retro")
		one.set("history", []any{&object{keys: []string{"step", "started"}, vals: map[string]any{"step": "ship", "started": time.Now().UTC().Format(time.RFC3339)}}})
	})
	s.refuses("doesn't have what is on main on the remote since", "stage", "1.2.0", "ship", "--commit", sha)

	// Multiple remotes without origin must refuse rather than silently skipping the remote.
	bare2 := filepath.Join(t.TempDir(), "remote2.git")
	gitIn(t, t.TempDir(), "init", "--bare", "-q", bare2)
	gitIn(t, s.dir, "remote", "add", "mirror", bare2)
	s.refuses("several remotes and none is called origin", "stage", "1.2.0", "ship", "--commit", sha)
}

func TestBesideNonMainDefaultBranch(t *testing.T) {
	// Without a remote: renamed default branch gives actionable guidance, then passes with init.defaultBranch.
	s := newBeside(t)
	gitIn(t, s.dir, "branch", "-m", "main", "trunk")
	sha := s.branch("two", "trunk", map[string]string{"b.go": "b\n"})
	s.built(sha)
	s.refuses("git config init.defaultBranch", "stage", "1.2.0", "review", "--commit", sha)
	gitIn(t, s.dir, "config", "init.defaultBranch", "trunk")
	s.must("stage", "1.2.0", "review", "--commit", sha)

	// With a remote added via `git remote add` (no origin/HEAD): ls-remote --symref finds trunk.
	s2 := newBeside(t)
	gitIn(t, s2.dir, "branch", "-m", "main", "trunk")
	bare := filepath.Join(t.TempDir(), "trunk.git")
	gitIn(t, t.TempDir(), "init", "--bare", "-q", bare)
	gitIn(t, bare, "symbolic-ref", "HEAD", "refs/heads/trunk")
	gitIn(t, s2.dir, "remote", "add", "origin", bare)
	gitIn(t, s2.dir, "push", "-q", "origin", "trunk")
	sha2 := s2.branch("two", "trunk", map[string]string{"b.go": "b\n"})
	s2.built(sha2)
	s2.must("stage", "1.2.0", "review", "--commit", sha2)
}

func TestBesideTrailingSpaceFileAndMissingTestCommitAndOldBlocked(t *testing.T) {
	s := newBeside(t)
	if runtime.GOOS != "windows" { // it drops a space at the end of a name
		bad := s.branch("space", "main", map[string]string{"b.go": "b\n", "b.go ": "sneaky\n"})
		s.built(bad)
		s.refuses("b.go . Undo that", "stage", "1.2.0", "review", "--commit", bad)
	}

	a := s.branch("two", "main", map[string]string{"b.go": "b1\n"})
	s.built(a)
	s.must("stage", "1.2.0", "review", "--commit", a)
	// Missing --commit on test names the reviewed commit clearly.
	s.refuses("--commit "+sha10(a), "stage", "1.2.0", "test")

	// Late BLOCKED on old commit A after review moved to B does not block moving to C.
	b := s.branch("two", "", map[string]string{"b.go": "b2\n"})
	s.must("stage", "1.2.0", "review", "--commit", b, "--why", "rebased")
	s.judged("old-judge", "adversarial-review", "BLOCKED", a)
	s.judged("new-judge", "adversarial-review", "PASS", b)
	c := s.branch("two", "", map[string]string{"b.go": "b3\n"})
	s.must("stage", "1.2.0", "review", "--commit", c, "--why", "took in main")
}
