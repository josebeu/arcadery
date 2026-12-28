package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// soloStand is a stand whose shepherd, Ada, could take a version over: on Claude Code, on Sonnet,
// with room in Claude's limits. /solo makes her confirm, unless `deaf`.
type soloStand struct {
	*stand
	deaf bool
	solo int // how often /solo reached her
}

func newSolo(t *testing.T) *soloStand {
	t.Helper()
	s := &soloStand{stand: newStand(t)}
	lead, _ := json.Marshal(map[string]string{"name": "Ada", "folder": s.folder})
	writeFile(t, filepath.Join(mineDir(), "leads", "ada", "lead.json"), string(lead))
	writeFile(t, filepath.Join(mineDir(), "leads", "ada", ".session"), adaID+"\n")
	writeFile(t, filepath.Join(s.home, ".claude", "projects", "p", adaID+".jsonl"), claudeTalk(adaID, "claude-sonnet-5-5", time.Now(), "hello", "hi"))
	s.limits(40)
	s.commanded = func(terminal, text string) error {
		if terminal != "chief" || text != "/solo 1.1.0" {
			t.Errorf("sent %q to %s", text, terminal)
		}
		s.solo++
		if !s.deaf {
			s.later(30*time.Second, func() {
				if err := roadmap([]string{"takeover", "1.1.0", "--folder", s.folder}); err != nil {
					t.Error(err)
				}
			})
		}
		return nil
	}
	return s
}

func (s *soloStand) limits(used float64) {
	text, _ := json.Marshal(Usage{Limits: []Limit{{Minutes: fiveHours, Used: used, Resets: s.clock.Add(24 * time.Hour).Unix()}}})
	writeFile(s.t, filepath.Join(cacheDir(), "claude.json"), string(text))
}

func (s *soloStand) breaks(step string, how func(a *part)) {
	s.agent = func(a *part) {
		if a.step == step {
			how(a)
			return
		}
		a.usual()
	}
}

func (s *stand) takeover() *object {
	t, _ := s.version().get("takeover").(*object)
	if t == nil {
		return &object{}
	}
	return t
}

func dies(a *part) { a.exit() }

func TestSoloTakesOverWhenBarrageBreaksDown(t *testing.T) {
	quiet := func(a *part) { a.term.status = "done" }
	for name, c := range map[string]struct {
		step, code string
		how        func(a *part)
		prepare    func(s *soloStand)
	}{
		"died in build":    {"build", "died", dies, nil},
		"died in review":   {"review", "died", dies, nil},
		"died in test":     {"test", "died", dies, nil},
		"silent in review": {"review", "silent", quiet, nil},
		"start in review": {"review", "start", nil, func(s *soloStand) {
			s.opening = func(x *standTerm) error {
				if strings.Contains(x.argv, "adversarial-review") {
					x.glance = glance{}
					return errors.New("no such program")
				}
				return nil
			}
		}},
		"error on Grok": {"review", "error", func(a *part) { a.term.status, a.term.msg = "error", "connection refused" }, func(s *soloStand) {
			roadmap([]string{"harness", "review", "grok", "--folder", s.folder})
		}},
		"harness in review": {"build", "harness", func(a *part) {
			roadmap([]string{"harness", "review", "grok", "--folder", a.s.folder})
			os.Remove(filepath.Join(a.s.home, ".grok/config.toml"))
			a.usual()
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSolo(t)
			if c.prepare != nil {
				c.prepare(s)
			}
			s.breaks(c.step, c.how)
			if err := s.start(); err != nil {
				t.Fatalf("%v\n%s", err, s.out.String())
			}
			at, _, _ := strings.Cut(strings.TrimPrefix(name[strings.Index(name, " in ")+1:], "in "), " ")
			if strings.HasPrefix(name, "error") {
				at = "review"
			}
			o, v := s.takeover(), s.version()
			if s.at() != at || v.text("way") != soloWay || o.text("code") != c.code || o.text("step") != at || o.text("from") != barrageWay || o.text("why") == "" || o.text("when") == "" || o.text("confirmed") == "" {
				t.Errorf("in %s, way %s, takeover %s", s.at(), v.text("way"), o.bytes())
			}
			r := runOf(s.folder, "1.1.0")
			if s.solo != 1 || s.waiting() != "" || r.State != "taken" || r.Waiting != "" || r.standing(placeOf(v)).Continue {
				t.Errorf("/solo %d times, waiting %q, run %s", s.solo, s.waiting(), r.State)
			}
			head := s.git(r.Worktree, "rev-parse", "HEAD")
			if o.text("commit") != head || o.text("branch") != "release/v1.1.0" || o.text("worktree") != r.Worktree {
				t.Errorf("at %s: %s", head, o.bytes())
			}
			for n, x := range s.terms {
				if x.live && !x.left {
					t.Errorf("%s is still there", n)
				}
			}
			if _, err := os.Stat(r.Worktree); err != nil {
				t.Error("the old worktree is gone")
			}
			if err := s.start(); err == nil || !strings.Contains(err.Error(), "Solo") { // it never goes back
				t.Errorf("Barrage began again: %v", err)
			}
			if s.version().text("way") != soloWay || s.solo != 1 {
				t.Error("the second start changed something")
			}
		})
	}
}

func TestSoloTakesOverBeforeTheFirstBuild(t *testing.T) {
	s := newSolo(t)
	roadmap([]string{"harness", "build", "grok", "--folder", s.folder})
	os.Remove(filepath.Join(s.home, ".grok/config.toml"))
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	if o := s.takeover(); s.at() != "build" || s.version().text("way") != soloWay || o.text("commit") != s.git(s.folder, "rev-parse", "main") || o.text("worktree") != "" || len(s.opened) != 0 {
		t.Errorf("in %s: %s", s.at(), s.version().bytes())
	}
}

func TestSoloLeavesJudgementToThePerson(t *testing.T) {
	for name, how := range map[string]func(a *part){
		"no verdict":        func(a *part) { a.say("I think it is fine.") },
		"a permission":      func(a *part) { a.term.status, a.term.msg = "blocked", "run npm install?" },
		"Claude's limit":    func(a *part) { synthetic(a, "You've hit your 5-hour limit · resets 3pm") },
		"Claude is offline": func(a *part) { synthetic(a, "API Error: Can't reach the API server") },
		"a closed tab":      func(a *part) { a.term.glance = glance{} },
	} {
		t.Run(name, func(t *testing.T) {
			s := newSolo(t)
			s.breaks("review", how)
			stopsAt(s.stand, time.Hour)
			s.start()
			if s.solo != 0 || s.version().text("way") != barrageWay || s.version().get("takeover") != nil {
				t.Errorf("Solo took over: %s", s.version().bytes())
			}
		})
	}
}

func TestSoloCannotTakeOver(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(s *soloStand)
		says string
	}{
		"another harness": {func(s *soloStand) { writeFile(t, filepath.Join(mineDir(), "on"), "grok\n") }, "runs on Grok Build"},
		"another model": {func(s *soloStand) {
			writeFile(t, filepath.Join(s.home, ".claude", "projects", "p", adaID+".jsonl"), claudeTalk(adaID, "claude-haiku-5-5", time.Now(), "hello", "hi"))
		}, "Opus or Sonnet"},
		"not running": {func(s *soloStand) { s.later(150*time.Second, func() { s.chief = false }) }, "isn't running"},
		"at a prompt": {func(s *soloStand) { s.chiefGlance.status = "blocked" }, "at a prompt"},
		"at a dialog": {func(s *soloStand) { s.screens["chief"] = screenOf(t, "claude-automode") }, "at a prompt"},
		"at 90%":      {func(s *soloStand) { s.limits(90) }, "90%"},
		"no limits":   {func(s *soloStand) { os.Remove(filepath.Join(cacheDir(), "claude.json")) }, "limits can't be read"},
		"one stays":   {func(s *soloStand) { s.stays = "t13" }, "couldn't be ended"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSolo(t)
			c.set(s)
			s.breaks("review", dies)
			if name == "one stays" { // the second review session answers nothing, and can't be ended
				n := 0
				s.breaks("review", func(a *part) {
					if n++; n == 1 {
						a.exit()
						return
					}
					a.term.status = "done"
				})
			}
			stopsAt(s.stand, 2*time.Hour)
			waiting := ""
			s.later(110*time.Minute, func() { waiting = s.waiting() })
			if err := s.start(); err != nil && waiting == "" {
				waiting = s.waiting()
			}
			if !strings.Contains(waiting, "Solo can't take over") || !strings.Contains(waiting, c.says) || !strings.Contains(waiting, "review session") {
				t.Errorf("waiting %q", waiting)
			}
			if s.solo != 0 || s.version().text("way") != barrageWay || s.version().get("takeover") != nil || runOf(s.folder, "1.1.0").State == "taken" {
				t.Errorf("it was handed over: %s", s.version().bytes())
			}
		})
	}
}

// A limit that has reset since doesn't count.
func TestSoloCountsNoLimitThatHasReset(t *testing.T) {
	s := newSolo(t)
	text, _ := json.Marshal(Usage{Limits: []Limit{{Minutes: fiveHours, Used: 100, Resets: s.clock.Add(-time.Hour).Unix()}}})
	writeFile(t, filepath.Join(cacheDir(), "claude.json"), string(text))
	s.breaks("review", dies)
	if err := s.start(); err != nil || s.solo != 1 {
		t.Errorf("%v, /solo %d times", err, s.solo)
	}
}

// Someone moves the version while its sessions are being ended: nothing is written over that.
func TestSoloGivesWayToAChangeMeanwhile(t *testing.T) {
	s := newSolo(t)
	s.breaks("review", dies)
	s.ending = func(terminal string) {
		if terminal != "t11" { // the builder's, ended for the takeover; the review's was at the retry
			return
		}
		s.ending = nil
		path := filepath.Join(s.folder, "roadmap.json")
		writeFile(t, path, strings.Replace(readFile(t, path), "\"at\": \"review\"", "\"at\": \"test\"", 1))
	}
	s.front["t11"] = true // so that the builder is still there to be ended
	err := s.start()
	if err == nil || !strings.Contains(err.Error(), "changed by someone else") || !strings.Contains(err.Error(), "Build") || s.solo != 0 || s.version().get("takeover") != nil {
		t.Errorf("%v\n%s", err, s.version().bytes())
	}
}

func TestSoloIsToldAgainOnceThenThePerson(t *testing.T) {
	s := newSolo(t)
	s.deaf = true
	s.breaks("review", dies)
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	if s.solo != 2 || !strings.Contains(s.waiting(), "/solo 1.1.0") {
		t.Errorf("/solo %d times, waiting %q", s.solo, s.waiting())
	}
	r := runOf(s.folder, "1.1.0")
	if x := r.standing(placeOf(s.version())); r.State != "taken" || r.alive() && x.Continue {
		t.Errorf("run %s", r.State)
	}
	s.deaf = false // Continue sends it again, and only that
	opened := len(s.opened)
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	if s.solo != 3 || len(s.opened) != opened || s.waiting() != "" || s.version().text("way") != soloWay || s.takeover().text("confirmed") == "" {
		t.Errorf("/solo %d times, opened %d more, waiting %q", s.solo, len(s.opened)-opened, s.waiting())
	}
}

func TestSoloTakesOverOnceWhereverBarrageIsKilled(t *testing.T) {
	for kill := 1; ; kill++ {
		s := newSolo(t)
		s.breaks("review", dies)
		done := false
		s.kills, s.counting = kill, true
		func() {
			defer func() {
				if x := recover(); x != nil && x != (killed{}) {
					panic(x)
				}
			}()
			if err := s.start(); err != nil {
				t.Fatalf("kill %d: %v", kill, err)
			}
			done = true
		}()
		if done {
			if kill < 20 {
				t.Errorf("only %d moments", kill)
			}
			return
		}
		if kill%3 != 0 && os.Getenv("JACKERY_ALL") == "" && s.version().get("takeover") == nil {
			continue
		}
		s.counting = false
		if v := s.version(); v.get("takeover") == nil { // Barrage's still, as it left it
			if way := v.text("way"); way == soloWay || s.at() != "" && way != barrageWay || !contains([]string{"", "build", "review"}, s.at()) || s.solo != 0 {
				t.Errorf("kill %d: %s before Solo was given it: %s", kill, way, v.bytes())
			}
		}
		confirmed := s.takeover().text("confirmed") != ""
		if err := s.start(); (err != nil) != confirmed {
			t.Fatalf("kill %d, run again: %v\n%s", kill, err, s.out.String())
		}
		if n := s.solo; n != 1 && n != 2 || s.version().text("way") != soloWay || s.at() != "review" || s.takeover().text("confirmed") == "" {
			t.Errorf("kill %d: /solo %d times, in %s, %s", kill, n, s.at(), s.takeover().bytes())
		}
	}
}

func TestRoadmapTakeover(t *testing.T) {
	s := newWay(t)
	s.refuses("no takeover", "takeover", "1.1.0")
	taken := `"ready": true, "way": "solo", "stage": {"at": "review", "round": 2, "since": "2026-12-14T10:00:00Z", "waiting": "x"}, "takeover": {"from": "barrage", "code": "died", "why": "the review session ended", "step": "review", "round": 2, "commit": "abcdef1234", "branch": "release/v1.1.0", "worktree": "/nowhere", "when": "2026-12-14T11:00:00Z", "findings": "It greets nobody.\nLine two."}`
	writeFile(t, filepath.Join(s.dir, "roadmap.json"), strings.Replace(going, `"ready": true`, taken, 1))
	said := captured(t, func() { s.must("takeover", "1.1.0") })
	for _, want := range []string{"review, round 2", "abcdef1234", "release/v1.1.0", "/nowhere", "the review session ended", "It greets nobody.\nLine two."} {
		if !strings.Contains(said, want) {
			t.Errorf("it doesn't say %q:\n%s", want, said)
		}
	}
	o, _ := s.version().get("takeover").(*object)
	st, _ := s.version().get("stage").(*object)
	when := o.text("confirmed")
	if when == "" || st.get("waiting") != nil {
		t.Errorf("%s", s.version().bytes())
	}
	before := readFile(t, filepath.Join(s.dir, "roadmap.json"))
	if said := captured(t, func() { s.must("takeover", "1.1.0") }); !strings.Contains(said, "already") || !strings.Contains(said, "since "+when) || !strings.Contains(said, "nothing a second time") {
		t.Errorf("the second time: %s", said)
	} else {
		for _, want := range []string{"review, round 2", "abcdef1234", "release/v1.1.0", "/nowhere", "the review session ended", "It greets nobody.\nLine two."} {
			if !strings.Contains(said, want) {
				t.Errorf("the second time it doesn't say %q:\n%s", want, said)
			}
		}
	}
	if readFile(t, filepath.Join(s.dir, "roadmap.json")) != before {
		t.Error("the second time wrote")
	}
	// Solo's own gates hold from here: Barrage's sessions don't count for it.
	s.refuses("no review of", "stage", "1.1.0", "test", "--commit", okCommit)
	s.sub(adaID, "good", "claude-sonnet-5-5", soon(), "PASS "+okCommit)
	s.must(workedArgs(adaID, "adversarial-review", "--reviewer", "good")...)
	s.must("stage", "1.1.0", "test", "--commit", okCommit)
	// Back in planning it is over, kept, and any way can be picked.
	s.must("stage", "1.1.0", "plan", "--why", "wrong")
	if o, _ := s.version().get("takeover").(*object); o == nil || o.text("over") == "" {
		t.Error("the record isn't marked as over")
	}
	s.refuses("no takeover", "takeover", "1.1.0")
	s.must("ready", "1.1.0")
	s.must("stage", "1.1.0", "build", "--way", "flock")
	if got := s.version().text("way"); got != flockWay {
		t.Errorf("way %q", got)
	}
}

func captured(t *testing.T, do func()) string {
	t.Helper()
	was := os.Stdout
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = f
	defer func() { os.Stdout = was }()
	do()
	f.Close()
	return readFile(t, f.Name())
}

// A runner that only waits for Solo doesn't stand in its way.
func TestTakenIsHandedOver(t *testing.T) {
	if !(&run{State: "taken"}).handedOver() {
		t.Error("a taken run still holds its version")
	}
}

func TestCommandGoesOutAsThePersons(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HC_TERMINAL_ID", "t9")
	bin := t.TempDir()
	writeFile(t, filepath.Join(bin, "hc"), "#!/bin/sh\necho \"$HC_TERMINAL_ID|$*\" > \"$HOME/sent\"\n")
	os.Chmod(filepath.Join(bin, "hc"), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := (theDesk{}).command("t1", "/solo 1.1.0"); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(readFile(t, filepath.Join(os.Getenv("HOME"), "sent"))); got != "|send t1 /solo 1.1.0" {
		t.Errorf("%q", got)
	}
}

func TestSoloTakesBarragesBranchWhenItsWorktreeIsGone(t *testing.T) {
	s, built := newSolo(t), ""
	s.agent = func(a *part) {
		if a.step != "build" {
			a.usual()
			return
		}
		if built == "" { // what is committed stays on the branch when the worktree goes
			built = a.commit()
		} else {
			os.RemoveAll(a.term.folder)
		}
		a.exit()
	}
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	if o := s.takeover(); o.text("commit") != built || o.text("branch") != "release/v1.1.0" || o.text("worktree") != "" {
		t.Errorf("from %s, built %s: %s", o.text("commit"), built, o.bytes())
	}
}

// The branch of a correction round holds the work built before, and the fix.
func TestSoloTakesTheBranchInACorrectionRound(t *testing.T) {
	s, built := newSolo(t), ""
	reviews, builds := 0, 0
	s.agent = func(a *part) {
		switch a.step {
		case "review":
			if reviews++; reviews == 1 {
				a.say("BLOCKED " + a.head() + "\n\n## Blocking\n- It greets nobody at night.")
				return
			}
		case "build":
			switch builds++; builds {
			case 2:
				built = a.commit()
				a.exit()
				return
			case 3:
				os.RemoveAll(a.term.folder)
				a.exit()
				return
			}
		}
		a.usual()
	}
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	if o := s.takeover(); o.text("commit") != built || o.text("worktree") != "" || built == s.git(s.folder, "rev-parse", "main") {
		t.Errorf("from %s, built %s: %s", o.text("commit"), built, o.bytes())
	}
}

// Without the branch, the run's own commit is what was reviewed, not the latest main.
func TestSoloTakesTheRunsCommitWhenTheBranchIsGone(t *testing.T) {
	s, reviewed := newSolo(t), ""
	reviews, builds := 0, 0
	s.agent = func(a *part) {
		switch a.step {
		case "review":
			if reviews++; reviews == 1 {
				reviewed = a.head()
				a.say("BLOCKED " + reviewed + "\n\n## Blocking\n- It greets nobody at night.")
				return
			}
		case "build":
			switch builds++; builds {
			case 2:
				a.commit()
				a.exit()
				return
			case 3:
				os.RemoveAll(a.term.folder)
				s.git(s.folder, "worktree", "prune")
				s.git(s.folder, "branch", "-D", "release/v1.1.0")
				a.exit()
				return
			}
		}
		a.usual()
	}
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	if o := s.takeover(); o.text("commit") != reviewed || o.text("branch") != "release/v1.1.0" {
		t.Errorf("from %s, reviewed %s: %s", o.text("commit"), reviewed, o.bytes())
	}
}

// Before anything was built, latest main is the commit to start from.
func TestSoloTakesMainBeforeAnyBuild(t *testing.T) {
	s, builds := newSolo(t), 0
	s.agent = func(a *part) {
		if a.step != "build" {
			a.usual()
			return
		}
		if builds++; builds > 1 {
			os.RemoveAll(a.term.folder)
			s.git(s.folder, "worktree", "prune")
			s.git(s.folder, "branch", "-D", "release/v1.1.0")
		}
		a.exit()
	}
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	if o := s.takeover(); o.text("commit") != s.git(s.folder, "rev-parse", "main") {
		t.Errorf("from %s: %s", o.text("commit"), o.bytes())
	}
}

// With no commit to start from, nothing is ended and nothing is handed over.
func TestSoloNamesAMissingCommitBeforeEndingAnything(t *testing.T) {
	s := newSolo(t)
	writeFile(t, filepath.Join(s.folder, "roadmap.json"), strings.Replace(going, `"ready": true`, `"ready": true, "stage": {"at": "build", "round": 2, "since": "2026-12-14T10:00:00Z"}`, 1))
	s.terms["t11"] = &standTerm{name: "t11", harness: claude, folder: s.folder, glance: glance{live: true, status: "idle", born: 1}}
	w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, r: &run{Folder: s.folder, Version: "1.1.0", Sessions: []*session{{Step: "build", Round: 2, Harness: claude, Terminal: "t11", Born: 1, Sent: true}}}}
	var ended []string
	s.ending = func(terminal string) { ended = append(ended, terminal) }
	err := w.handOver(failure{code: diedCode, text: "the build session ended without a verdict"})
	if err == nil || !strings.Contains(err.Error(), "can't be found") || !strings.Contains(err.Error(), "ended: no session") || len(ended) != 0 {
		t.Errorf("%v, ended %v", err, ended)
	}
	if s.version().get("takeover") != nil || s.at() != "build" {
		t.Errorf("handed over: %s", s.version().bytes())
	}
}

// A shepherd at a prompt is asked about again 5 minutes after the person was told, and Solo takes over once it is free.
func TestSoloAsksAgainWhenTheShepherdIsFree(t *testing.T) {
	s := newSolo(t)
	s.chiefGlance.status = "blocked"
	s.breaks("review", quietReview)
	refused, sent := time.Time{}, time.Time{}
	s.stopAt = func() bool {
		if refused.IsZero() && strings.Contains(s.waiting(), "Solo can't take over: the shepherd is at a prompt") {
			refused = s.clock
			s.later(time.Minute, func() { s.chiefGlance.status = "idle" })
		}
		return false
	}
	was := s.commanded
	s.commanded = func(terminal, text string) error { sent = s.clock; return was(terminal, text) }
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	if refused.IsZero() || sent.Sub(refused) < againIn || s.version().text("way") != soloWay {
		t.Errorf("told at %v, Solo told at %v, way %s", refused, sent, s.version().text("way"))
	}
}

// Claude nearly out of a limit is asked about again 5 minutes after the person was told.
func TestSoloAsksAgainWhenClaudeIsFree(t *testing.T) {
	s := newSolo(t)
	s.limits(95)
	s.breaks("review", quietReview)
	refused, sent := time.Time{}, time.Time{}
	s.stopAt = func() bool {
		if refused.IsZero() && strings.Contains(s.waiting(), "Solo can't take over: Claude is at 95% of a limit") {
			refused = s.clock
			s.later(time.Minute, func() { s.limits(40) })
		}
		return false
	}
	was := s.commanded
	s.commanded = func(terminal, text string) error { sent = s.clock; return was(terminal, text) }
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	if refused.IsZero() || sent.Sub(refused) < againIn || s.version().text("way") != soloWay {
		t.Errorf("told at %v, Solo told at %v, way %s", refused, sent, s.version().text("way"))
	}
}

// A session that answers before Solo can begin leaves the version to Barrage: nothing is handed over.
func TestSoloGoesOnWhenTheSessionAnswersFirst(t *testing.T) {
	s := newSolo(t)
	s.chiefGlance.status = "blocked"
	var late *part
	s.agent = func(a *part) {
		if a.step != "review" {
			a.usual()
			return
		}
		late = a
		a.term.status = "done" // no verdict, twice
	}
	refused := time.Time{}
	s.stopAt = func() bool {
		if refused.IsZero() && strings.Contains(s.waiting(), "Solo can't take over: the shepherd is at a prompt") {
			refused = s.clock
			s.later(3*time.Minute, func() { late.say("PASS `" + late.head() + "`\n\nMinor: a typo.") })
		}
		return false
	}
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	if refused.IsZero() || s.solo != 0 || s.version().get("takeover") != nil || runOf(s.folder, "1.1.0").State == "taken" {
		t.Errorf("told at %v, /solo %d times: %s", refused, s.solo, s.version().bytes())
	}
	s.readyToShip("build1 review1")
}

// quietReview ends its turn without a verdict, so the session is there and silent.
func quietReview(a *part) { a.term.status = "done" }

// A session whose status is error and whose task never arrived is Claude's own error: opened once more, then the person's, not Solo's. On Grok it is Solo's.
func TestArriveErrorOnItsTaskIsThePersons(t *testing.T) {
	for _, harness := range []string{claude, grokCLI} {
		t.Run(harness, func(t *testing.T) {
			s := newSolo(t)
			if harness == grokCLI {
				roadmap([]string{"harness", "review", "grok", "--folder", s.folder})
			}
			h := s.stand.deliverHook(func(x *standTerm, text string) bool {
				if !strings.Contains(x.argv, "adversarial-review") {
					return true
				}
				x.status, x.msg = "error", "connection refused"
				return false
			})
			w := &workflow{desk: h, folder: s.folder, version: "1.1.0", out: &s.out, stopped: func() bool { return s.clock.Sub(s.began) > 2*time.Hour }}
			err := w.run()
			reviews := 0
			for _, o := range s.opened {
				if strings.Contains(o.Task, "adversarial-review") || strings.Contains(strings.Join(o.Argv, " "), "adversarial-review") {
					reviews++
				}
			}
			if harness == grokCLI {
				if err != nil || s.solo != 1 || s.takeover().text("code") != errorCode {
					t.Errorf("%v, /solo %d times, takeover %s", err, s.solo, s.takeover().bytes())
				}
				return
			}
			if err != nil || s.solo != 0 || s.version().get("takeover") != nil || s.code() != errorCode || !strings.Contains(s.waiting(), "never got its task") || reviews != 2 {
				t.Errorf("%v, /solo %d times, code %q, opened review %d times, waiting %q\n%s", err, s.solo, s.code(), reviews, s.waiting(), s.out.String())
			}
		})
	}
}

// A Stop between two sessions being ended hands over nothing, and says which sessions were ended.
func TestSoloStopsBetweenTwoSessionsEnded(t *testing.T) {
	s := newSolo(t)
	reopened, ended := false, 0
	s.agent = func(a *part) {
		if a.step == "review" {
			reopened = reopened || strings.Contains(a.text, "opened again")
			quietReview(a)
			return
		}
		a.usual()
	}
	s.ending = func(string) {
		if reopened {
			ended++
		}
	}
	s.stopAt = func() bool { return ended > 0 }
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	said := s.out.String()
	if ended != 1 || runOf(s.folder, "1.1.0").State != "stopped" || s.solo != 0 || s.version().get("takeover") != nil || s.version().text("way") != barrageWay {
		t.Errorf("ended %d, /solo %d times, run %s, takeover %s", ended, s.solo, runOf(s.folder, "1.1.0").State, s.version().bytes())
	}
	if left := runOf(s.folder, "1.1.0").Left; !strings.Contains(left, "Ended: Review, round 1") { // what the Roadmap shows
		t.Errorf("left %q", left)
	}
	if !strings.Contains(said, "Stopped before Solo took 1.1.0 over. Ended: ") || strings.Contains(said, "left as they are") {
		t.Errorf("it says:\n%s", said)
	}
	s.stopAt, s.ending, s.agent = nil, nil, func(a *part) { a.usual() }
	if err := s.start(); err != nil {
		t.Fatalf("Continue: %v\n%s", err, s.out.String())
	}
	s.readyToShip("build1 review1")
}

// A Stop that comes before the version is written to Solo hands over nothing.
func TestSoloStoppedBeforeTheWriteHandsOverNothing(t *testing.T) {
	s := newSolo(t)
	writeFile(t, filepath.Join(s.folder, "roadmap.json"), strings.Replace(going, `"ready": true`, `"ready": true, "stage": {"at": "review", "round": 1, "since": "2026-12-14T10:00:00Z"}`, 1))
	w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, stopped: func() bool { return true }, r: &run{Folder: s.folder, Version: "1.1.0", Commit: s.git(s.folder, "rev-parse", "main")}}
	var stopped stoppedFor
	if err := w.handOver(failure{code: diedCode, text: "the review session ended without a verdict"}); !errors.As(err, &stopped) || s.version().get("takeover") != nil || s.solo != 0 {
		t.Errorf("%v, handed over: %s", err, s.version().bytes())
	}
}

// A Stop while the built commit is looked up ends no session.
func TestSoloStoppedWhileTheCommitIsLookedUp(t *testing.T) {
	s := newSolo(t)
	writeFile(t, filepath.Join(s.folder, "roadmap.json"), strings.Replace(going, `"ready": true`, `"ready": true, "stage": {"at": "review", "round": 1, "since": "2026-12-14T10:00:00Z"}`, 1))
	s.terms["t11"] = &standTerm{name: "t11", harness: claude, folder: s.folder, glance: glance{live: true, status: "idle", born: 1}}
	s.ending = func(terminal string) { t.Errorf("ended %s", terminal) }
	w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, stopped: func() bool { return true }, r: &run{Folder: s.folder, Version: "1.1.0", Commit: s.git(s.folder, "rev-parse", "main"),
		Sessions: []*session{{Step: "review", Round: 1, Harness: claude, Terminal: "t11", Born: 1, Sent: true}}}}
	var stopped stoppedFor
	if err := w.handOver(failure{code: diedCode, text: "the review session ended"}); !errors.As(err, &stopped) || len(stopped.ended) != 0 || s.version().get("takeover") != nil {
		t.Errorf("%v: %s", err, s.version().bytes())
	}
}

// What a Stop during the handover says to press is what the Roadmap offers then.
func TestStopDuringTheHandoverNamesTheRightButton(t *testing.T) {
	for at, want := range map[string]string{"": "Press Start", "review": "Continue goes on in Barrage"} {
		s := newSolo(t)
		if at != "" {
			writeFile(t, filepath.Join(s.folder, "roadmap.json"), strings.Replace(going, `"ready": true`, `"ready": true, "stage": {"at": "review", "round": 1, "since": "2026-12-14T10:00:00Z"}`, 1))
		}
		w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, r: &run{Folder: s.folder, Version: "1.1.0", State: "running", Worktree: s.folder, Sessions: []*session{{Step: "build", Round: 1, Harness: claude, Closed: true}}}}
		if err := w.finish(stoppedFor{[]string{"Build, round 1"}}); err != nil {
			t.Fatal(err)
		}
		got := statusOf(t, s.stand)
		if !strings.Contains(got.Say, want) || !strings.Contains(got.Say, "Ended: Build, round 1.") || got.Continue != (at != "") || !got.Continue && !strings.Contains(got.Left, want) || !got.Continue && strings.Contains(got.Say, "Continue") {
			t.Errorf("in %q: %+v", at, got)
		}
	}
}

// While the version is Solo's, a text that names a button names the one that is there.
func TestSoloTextsNameTellItAgain(t *testing.T) {
	s := newSolo(t)
	writeFile(t, filepath.Join(s.folder, "roadmap.json"), strings.Replace(going, `"ready": true`, `"ready": true, "way": "solo", "stage": {"at": "review", "round": 1, "since": "2026-12-14T10:00:00Z"}, "takeover": {"from": "barrage", "code": "died", "why": "it ended", "step": "review", "round": 1, "commit": "abcdef1234", "when": "2026-12-14T11:00:00Z"}`, 1))
	w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, r: &run{Folder: s.folder, Version: "1.1.0", State: takenState}}
	if err := w.finish(errStopped); err != nil || !strings.Contains(w.r.Say, "Tell it again") || strings.Contains(w.r.Say, "Continue") {
		t.Errorf("%v: %q", err, w.r.Say)
	}
	// Its session can't be ended.
	s.terms["t11"] = &standTerm{name: "t11", harness: claude, folder: s.folder, glance: glance{live: true, status: "idle", born: 1}}
	s.stays = "t11"
	if err := (&run{Folder: s.folder, Version: "1.1.0", State: takenState, Sessions: []*session{{Step: "review", Round: 1, Harness: claude, Terminal: "t11", Born: 1, Sent: true}}}).save(); err != nil {
		t.Fatal(err)
	}
	if err := s.start(); err == nil || !strings.Contains(err.Error(), "Tell it again") || strings.Contains(err.Error(), "Continue") {
		t.Errorf("%v", err)
	}
}

// A roadmap that can't be written during the handover: the sessions that were ended are named.
func TestSoloNamesWhatItEndedWhenTheRoadmapCannotBeWritten(t *testing.T) {
	s := newSolo(t)
	s.breaks("review", dies)
	path := filepath.Join(s.folder, "roadmap.json")
	s.ending = func(terminal string) {
		if terminal == "t11" { // the builder's, ended for the takeover
			s.ending = nil
			writeFile(t, path, "{")
		}
	}
	s.front["t11"] = true
	if err := s.start(); err == nil || !strings.Contains(err.Error(), "Ended meanwhile: Build, round 1") || s.solo != 0 {
		t.Errorf("%v", err)
	}
}

// A second runner that has the version while this one waits for Solo: this one sends and writes nothing more.
func TestSoloGivesWayToASecondRunner(t *testing.T) {
	other := exec.Command("sleep", "60")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Process.Kill(); other.Wait() })
	s := newSolo(t)
	s.deaf = true
	s.breaks("review", dies)
	sentAt := time.Time{}
	was := s.commanded
	s.commanded = func(terminal, text string) error {
		if sentAt.IsZero() { // a runner begins while this one waits for Solo
			s.later(2*time.Minute, func() {
				r := runOf(s.folder, "1.1.0")
				r.Pid, r.Began, r.State = other.Process.Pid, beganAt(other.Process.Pid), "running"
				if err := r.save(); err != nil {
					t.Error(err)
				}
			})
		}
		sentAt = s.clock
		return was(terminal, text)
	}
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	if s.solo != 1 || s.takeover().text("sent") != sentAt.Format(time.RFC3339Nano) || runOf(s.folder, "1.1.0").Pid != other.Process.Pid {
		t.Errorf("/solo %d times, last at %s: %s", s.solo, sentAt, s.takeover().bytes())
	}
}

// It gives way too when a tab it still has to close can be closed only then, and when it is stopped then.
func TestSoloGivesWayWithoutTouchingTheRun(t *testing.T) {
	for _, stop := range []bool{false, true} {
		other := exec.Command("sleep", "60")
		if err := other.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { other.Process.Kill(); other.Wait() })
		s := newSolo(t)
		s.deaf = true
		s.agent = func(a *part) {
			if a.step == "review" {
				a.exit()
				return
			}
			s.front[a.term.name] = true // its tab stays until the person leaves it
			a.usual()
		}
		written, taken := "", false
		path := ""
		was := s.commanded
		s.commanded = func(terminal, text string) error {
			s.later(2*time.Minute, func() {
				r := runOf(s.folder, "1.1.0")
				r.Pid, r.Began = other.Process.Pid, beganAt(other.Process.Pid)
				r.Say = "the newer one"
				if err := r.save(); err != nil {
					t.Error(err)
				}
				path = r.path
				written, taken = readFile(t, path), true
				clear(s.front)
			})
			return was(terminal, text)
		}
		s.stopAt = func() bool { return stop && taken }
		if err := s.start(); err != nil {
			t.Fatalf("%v\n%s", err, s.out.String())
		}
		if !taken || readFile(t, path) != written || s.solo != 1 {
			t.Errorf("stop %v: /solo %d times, the newer runner's file was changed: %v", stop, s.solo, readFile(t, path) != written)
		}
	}
}
