package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Solo takes a version over from Barrage, once, when Barrage's machinery breaks down (failureCodes) and
// not when the work needs judgement. The running runner decides, never an agent. The version's
// `takeover` in roadmap.json is what counts, not the run file: a kill can come between the two.

const (
	takenState   = "taken" // a run whose version Solo has
	soloLimitMax = 90      // percent of a limit of Claude's, from which Solo doesn't begin
)

// takeoverOf is a version's takeover, nil when there is none or a new plan or the end closed it.
func takeoverOf(v *object) *object {
	o, _ := v.get("takeover").(*object)
	if o == nil || o.text("over") != "" {
		return nil
	}
	return o
}

// soloCanHelp says whether a failure is one Solo gets past. The shepherd harness's own limit, login
// and connection are Solo's too.
func soloCanHelp(f failure) bool {
	switch f.code {
	case harnessCode, startCode, silentCode, diedCode:
		return true
	case errorCode:
		return f.harness != runsOn()
	}
	return false
}

// soloMissing is why Solo can't take the version over now, "" when it can.
func (w *workflow) soloMissing(v *object) string {
	if takeoverOf(v) != nil {
		return "it did already, once"
	}
	if err := canSolo(w.folder, ""); err != nil {
		return err.Error()
	}
	terminal, _ := w.desk.orchestrator(w.folder)
	if terminal == "" {
		return "the project's shepherd isn't running"
	}
	g, err := w.desk.look(terminal)
	if err != nil || !g.live || g.left {
		return "the project's shepherd isn't running"
	}
	if g.status != "working" {
		screen, err := w.desk.screen(terminal)
		if err != nil {
			return "the shepherd's screen can't be read"
		}
		if line, _ := dialog(screen); line != "" || g.status == "blocked" {
			return "the shepherd is at a prompt"
		}
	}
	return soloSpent(runsOn(), w.desk.now())
}

// soloSpent names a limit of the Solo harness that is nearly used up, or says that they can't be read.
func soloSpent(on string, now time.Time) string {
	file, label := "claude.json", "Claude"
	if on == agy {
		file, label = "gemini.json", "Antigravity"
	}
	var u Usage
	text, err := os.ReadFile(filepath.Join(cacheDir(), file))
	if err != nil || json.Unmarshal(text, &u) != nil || len(u.Limits) == 0 {
		return fmt.Sprintf("%s's limits can't be read", label)
	}
	for _, l := range u.Limits {
		if l.Used >= soloLimitMax && (l.Resets == 0 || l.Resets > now.Unix()) {
			return fmt.Sprintf("%s is at %.0f%% of a limit", label, l.Used)
		}
	}
	return ""
}

// stoppedFor is a Stop while Solo is being given the version: ended are the sessions ended so far.
type stoppedFor struct{ ended []string }

func (e stoppedFor) Error() string        { return errStopped.Error() }
func (e stoppedFor) Is(target error) bool { return target == errStopped }

// handOver gives the version to Solo, or returns the failure with what stood in the way.
func (w *workflow) handOver(broke failure) error {
	not := func(why string) error {
		broke.text = fmt.Sprintf("%s. Solo can't take over: %s", strings.TrimRight(broke.text, ". "), strings.TrimRight(why, ". "))
		return broke
	}
	_, _, v, err := w.read()
	if err != nil {
		return err
	}
	p := placeOf(v)
	if !contains([]string{"", "build", "review", "test"}, p.at) {
		return broke
	}
	if missing := w.soloMissing(v); missing != "" {
		return not(missing)
	}
	worktree := ""
	if w.r.Worktree != "" {
		if _, err := os.Stat(w.r.Worktree); err == nil {
			worktree = w.r.Worktree
		}
	}
	noCommit := func(err error, ended []string) error {
		if err != nil {
			return not(clean(err.Error()))
		}
		return not(fmt.Sprintf("the built commit can't be found; ended: %s", orNone(ended)))
	}
	if commit, err := w.builtAt(p, v, worktree); err != nil || commit == "" { // known before any session is ended
		return noCommit(err, nil)
	}
	if w.stopped() { // that may have taken a while
		return stoppedFor{}
	}
	w.say("Barrage broke down: %s. Solo takes over.", reasonOnly(broke.text))
	ended1, stays, err := w.endAll(true)
	if err != nil {
		return err
	}
	if stays != "" {
		return not(fmt.Sprintf("the %s session couldn't be ended", stays))
	}
	// Only now: a builder at work could have committed until it ended.
	commit, err := w.builtAt(p, v, worktree)
	if err != nil || commit == "" {
		return noCommit(err, ended1)
	}
	found := p.why
	if w.r.Findings != nil && w.r.Findings.Round == p.round {
		found = w.r.Findings.Text
	}
	var by []any
	if p.at != "" {
		by = w.by(p)
	}
	now := w.desk.now()
	if w.stopped() {
		return stoppedFor{ended1}
	}
	err = w.change(func(r, v *object) (bool, error) {
		if !p.still(v) || takeoverOf(v) != nil {
			return false, errMoved
		}
		if p.at == "" {
			if _, err := stage(r, w.version, "build", "", "", false, now, func(from, to time.Time) tokenCount { return stepTokens(w.folder, from, to) }); err != nil {
				return false, err
			}
		}
		at := placeOf(v)
		if st, _ := v.get("stage").(*object); st != nil {
			st.drop("waiting")
		}
		o := &object{}
		for _, x := range [][2]string{{"from", barrageWay}, {"code", broke.code}, {"why", reasonOnly(broke.text)}, {"step", at.at}} {
			o.set(x[0], x[1])
		}
		o.set("round", at.round)
		for _, x := range [][2]string{{"commit", commit}, {"branch", w.r.Branch}, {"worktree", worktree}, {"when", now.Format(time.RFC3339)}, {"findings", found}} {
			if x[1] != "" {
				o.set(x[0], x[1])
			}
		}
		if len(by) > 0 {
			o.set("by", by)
		}
		v.set("takeover", o)
		v.set("way", soloWay)
		if allowDynamicWorkflow(w.folder) {
			v.set(dynamicWorkflowsField, true)
		} else {
			v.drop(dynamicWorkflowsField)
		}
		return true, nil
	})
	if errors.Is(err, errMoved) {
		return ended(fmt.Sprintf("%s while Solo was taking over, so nothing was handed over. Ended meanwhile: %s. Continue opens the current one again", errMoved, orNone(ended1)))
	}
	if err != nil {
		return ended(fmt.Sprintf("Solo couldn't take over, because the roadmap couldn't be written: %s. Ended meanwhile: %s. Put it right, then press Continue", strings.TrimRight(clean(err.Error()), ". "), orNone(ended1)))
	}
	return w.taken()
}

// builtAt is the commit Solo starts from, "" when there is none: the one under review in review and
// test; else the worktree's head while it is there, Barrage's branch, the run's commit, and latest main
// only in round 1 before any build.
func (w *workflow) builtAt(p place, v *object, worktree string) (string, error) {
	switch {
	case p.at == "review" || p.at == "test":
		return w.r.Commit, nil
	case worktree != "":
		return git(worktree, "rev-parse", "HEAD")
	}
	if w.r.Branch != "" {
		if head, err := git(w.repoRoot(), "rev-parse", "--verify", "--quiet", "refs/heads/"+w.r.Branch); err == nil {
			return head, nil
		}
	}
	if w.r.Commit != "" {
		return w.r.Commit, nil
	}
	if p.round == 1 && !buildInHistory(v) {
		return latestMain(w.repoRoot())
	}
	return "", nil
}

func buildInHistory(v *object) bool {
	for _, h := range v.objects("history") {
		if h.text("step") == "build" {
			return true
		}
	}
	return false
}

func orNone(list []string) string {
	if len(list) == 0 {
		return "no session"
	}
	return strings.Join(list, ", ")
}

// taken writes the run down as Solo's.
func (w *workflow) taken() error {
	w.r.State, w.r.Waiting, w.r.Code, w.r.Left, w.r.Ending, w.r.Open = takenState, "", "", "", "", nil
	return w.over(func(*session) bool { return true })
}

// endAll ends every session of the run that still has its agent, also one at work or in front of the
// person, and looks whether it is gone. stays is the one that isn't. A stoppable one stops with
// stoppedFor after a session when a Stop has come.
func (w *workflow) endAll(stoppable bool) (did []string, stays string, err error) {
	for _, s := range w.r.Sessions {
		if s.Closed {
			continue
		}
		if s.Terminal == "" && s.Sent && s.Ref != "" { // opened, and the runner ended before it knew
			if found, err := w.desk.find(s.Ref); err != nil {
				return did, s.Step, nil
			} else if found != "" {
				w.at(s, found)
			}
		}
		if s.Terminal == "" {
			continue
		}
		if _, here := w.here(s); !here {
			continue
		}
		if !w.kill(s) {
			return did, s.Step, nil
		}
		did = append(did, fmt.Sprintf("%s, round %d", s.tab(), s.Round))
		if stoppable && w.stopped() {
			return did, "", stoppedFor{did}
		}
	}
	return did, "", nil
}

// resumeTakeover is a runner started on a version that Solo was given and hasn't confirmed: it only ends
// what is still open and tells Solo.
func (w *workflow) resumeTakeover(o *object) error {
	if at := o.text("confirmed"); at != "" {
		return fmt.Errorf("Solo has %s since %s: its shepherd carries it", w.version, at)
	}
	if w.r = runOf(w.folder, w.version); w.r == nil {
		w.r = &run{Folder: w.folder, Version: w.version}
	} else if w.r.Pid != os.Getpid() && w.r.alive() {
		return fmt.Errorf("a runner is already handing %s to Solo", w.version)
	}
	w.r.Pid, w.r.Began, w.r.Terminal = os.Getpid(), beganAt(os.Getpid()), os.Getenv("HC_TERMINAL_ID")
	if _, stays, _ := w.endAll(false); stays != "" {
		w.r.State = takenState
		text := fmt.Sprintf("Solo has %s, but the old %s session couldn't be ended. Close its tab, then press Tell it again", w.version, stays)
		if err := w.wait(text); err != nil {
			return err
		}
		w.r.save()
		return errors.New(text)
	}
	return w.taken()
}

// askSolo tells the shepherd to begin, as the person's own button does, until it confirms with
// `arcadery roadmap takeover`. Told twice without an answer, the person is.
func (w *workflow) askSolo() error {
	command := "/solo " + w.version
	for told := 0; ; {
		if w.ceded() {
			return nil
		}
		_, _, v, err := w.read()
		if err != nil {
			return err
		}
		o := takeoverOf(v)
		if o == nil || o.text("confirmed") != "" {
			w.r.Waiting, w.r.Code = "", ""
			w.say("Solo has %s.", w.version)
			return w.r.save()
		}
		sent, _ := time.Parse(time.RFC3339Nano, o.text("sent"))
		if w.desk.now().Sub(sent) >= againIn {
			terminal, _ := w.desk.orchestrator(w.folder)
			if w.ceded() { // a newer runner has come meanwhile
				return nil
			}
			if told == 2 || terminal == "" {
				return w.wait(fmt.Sprintf("Barrage broke down and Solo hasn't begun: type %s in the shepherd's session", command))
			}
			// Written first: whoever goes on after a kill waits out the same time.
			if err := w.change(func(_, v *object) (bool, error) {
				o := takeoverOf(v)
				if o == nil {
					return false, nil
				}
				o.set("sent", w.desk.now().Format(time.RFC3339Nano))
				return true, nil
			}); err != nil {
				return err
			}
			told++
			w.say("Telling the shepherd: %s", command)
			w.desk.command(terminal, command) // it may arrive all the same: only the confirmation counts
		}
		// Not pause(): it closes tabs and saves the run, also over a newer runner's.
		w.desk.sleep(tick)
		if w.ceded() {
			return nil
		}
		if w.stopped() {
			return errStopped
		}
		w.sweep()
	}
}

// takeover is `arcadery roadmap takeover`: Solo's first act. It says where to go on, and records that
// Solo has it. A second time it says the same and records nothing.
func takeover(r *object, name string, now time.Time) (say string, changed bool, err error) {
	v, err := version(r, name)
	if err != nil {
		return "", false, err
	}
	o := takeoverOf(v)
	if o == nil {
		return "", false, fmt.Errorf("%s has no takeover: start it as usual", name)
	}
	p := placeOf(v)
	var b strings.Builder
	since := o.text("confirmed")
	if since != "" {
		fmt.Fprintf(&b, "Solo already has %s, since %s: carry on, begin nothing a second time. Barrage broke down: %s (%s)\n", name, since, o.text("why"), o.text("code"))
	} else {
		o.set("confirmed", now.Format(time.RFC3339))
		if st, _ := v.get("stage").(*object); st != nil {
			st.drop("waiting")
		}
		fmt.Fprintf(&b, "Solo takes %s over from Barrage, which broke down: %s (%s)\n", name, o.text("why"), o.text("code"))
	}
	fmt.Fprintf(&b, "Go on at: %s, round %d\n", p.at, p.round)
	fmt.Fprintf(&b, "From commit: %s\n", o.text("commit"))
	if branch := o.text("branch"); branch != "" {
		fmt.Fprintf(&b, "Barrage's branch: %s (make your own, with another name)\n", branch)
	}
	if tree := o.text("worktree"); tree != "" {
		fmt.Fprintf(&b, "Barrage's worktree: %s (leave it as it is)\n", tree)
		files, err := git(tree, "status", "--porcelain", "--untracked-files=all")
		switch {
		case err != nil:
			fmt.Fprintf(&b, "Uncommitted there: can't be read, %s\n", clean(err.Error()))
		case files == "":
			b.WriteString("Uncommitted there: nothing\n")
		default:
			fmt.Fprintf(&b, "Uncommitted there:\n%s\n", files)
		}
	}
	if found := o.text("findings"); found != "" {
		fmt.Fprintf(&b, "Findings of this round:\n%s\n", found)
	}
	if dw, ok := v.get(dynamicWorkflowsField).(bool); ok && dw {
		fmt.Fprintf(&b, "%s\n", dynamicWorkflowAllowLine)
	}
	return strings.TrimRight(b.String(), "\n"), since == "", nil
}
