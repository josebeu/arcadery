package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A version is carried one of three ways, kept in its `way` from its first build on: barrage (the
// runner), flock (the shepherd leads sessions on several harnesses) or solo (the shepherd builds it
// itself, helped only by its own harness's subagents). The runner's gates are its own; here are those
// of the two ways done by hand: who built it, and that a fresh pair of eyes passed that commit.

const barrageWay, flockWay, soloWay = "barrage", "flock", "solo"

// stageByHand is `arcadery roadmap stage`: the step itself, then what its way asks for.
func stageByHand(r *object, folder, name, to string, flags map[string]string, now time.Time, count func(from, to time.Time) tokenCount) (string, error) {
	found, err := checkBeside(folder, r, name, to, flags["commit"], runnerOf(folder))
	if err != nil {
		return "", err
	}
	return stageChecked(r, folder, name, to, flags, found, now, count)
}

// runnerOf is the version a living Barrage runner of the project has, "" when there is none.
func runnerOf(folder string) string {
	if x := busyWith(folder); x != nil {
		return x.Version
	}
	return ""
}

func inGit(folder string) bool {
	_, in, err := gitTop(folder)
	return in && err == nil
}

// stageChecked is stageByHand with what checkBeside found, which must still hold.
func stageChecked(r *object, folder, name, to string, flags map[string]string, found besideCheck, now time.Time, count func(from, to time.Time) tokenCount) (string, error) {
	v, err := version(r, name)
	if err != nil {
		return "", err
	}
	runner := runnerOf(folder)
	if found.saw != "" && found.saw != besideState(r, v, runner) {
		return "", errMeanwhile
	}
	was, _ := v.get("stage").(*object)
	if to == "build" && was == nil {
		if why := mayStart(r, v, runner, func() bool { return inGit(folder) }); len(why) > 0 {
			return "", errors.New(cantStart(name, why))
		}
	}
	commit := flags["commit"]
	if found.commit != "" {
		commit = found.commit
	}
	say, err := stageWithMaxRounds(r, name, to, commit, flags["why"], flags["again"] != "", projectMaxRounds(folder), now, count)
	if err != nil {
		return "", err
	}
	way, session := flags["way"], flags["session"]
	if to != "build" || was != nil {
		if way != "" || session != "" {
			return "", errors.New("--way and --session go with a version's first build: after that the way stays")
		}
		return say, passed(r, v, was, name, to, commit)
	}
	if way != "" && way != flockWay && way != soloWay {
		return "", fmt.Errorf("--way is solo or flock, not %q (the runner writes barrage itself)", way)
	}
	switch set := modeSet(); {
	case set == barrageWay:
		return "", fmt.Errorf("your mode is Barrage: the person starts %s in the start box", name)
	case way == "" && set != "":
		return "", fmt.Errorf("your mode is %s: say --way %s", wayNames[set], set)
	case way == "":
		return "", errors.New("no mode is set: say --way flock or --way solo")
	case set != "" && way != set:
		return "", fmt.Errorf("your mode is %s, not %s: the person changes it in the start box", wayNames[set], wayNames[way])
	}
	if way == soloWay {
		if err := canSolo(folder, session); err != nil {
			return "", err
		}
	}
	v.set("way", way)
	extra := ""
	if way == soloWay && allowDynamicWorkflow(folder) {
		v.set(dynamicWorkflowsField, true)
		extra = "\n" + dynamicWorkflowAllowLine
	} else {
		v.drop(dynamicWorkflowsField)
	}
	if _, home := shepherdOf(folder); !home && session == "" {
		return "", errors.New("Arcadery doesn't know the project's shepherd: name the session that leads it with --session <id>")
	}
	if session != "" {
		v.set("session", session)
	}
	return say + ", " + way + extra, nil
}

// passed refuses to leave a step nobody is named for. Going back is never refused, nor is a version
// that began before ways were kept.
func passed(r, v, was *object, name, to, commit string) error {
	if v.text("way") == "" || was == nil {
		return nil
	}
	at := was.text("at")
	by := was.objects("by")
	how := func(skill, more string) string {
		if v.text("way") == flockWay {
			more = " --harness " + stepHarness(r, at) + more
		}
		return fmt.Sprintf("`arcadery roadmap worked %s --session <id> --skill %s --model <model>%s`", name, skill, more)
	}
	switch {
	case at == "build" && to == "review":
		if len(by) == 0 {
			return fmt.Errorf("nobody is named for this build: run %s first", how("build-spec", ""))
		}
	case at == "review" && to == "test", at == "test" && to == "ship":
		skill, more := "adversarial-review", ""
		if at == "test" {
			skill = "test-as-user"
		}
		if v.text("way") == soloWay {
			if more = " --reviewer <agent id>"; at == "test" {
				more = " --verdict \"PASS <commit>\""
			}
		}
		judged := verdictsOn(by, commit)
		if len(judged) == 0 {
			return fmt.Errorf("no %s of %s is recorded: run %s first", at, sha10(commit), how(skill, more))
		}
		if v.text("way") == barrageWay { // the runner chose who judges
			judged = judged[len(judged)-1:]
		} else {
			judged = verdictsOn(judgesOf(v, at), commit)
		}
		// Each one's last word counts, and nobody passes what another refused.
		last := map[string]*object{}
		for _, b := range judged {
			last[judgeOf(b)] = b
		}
		for _, b := range judged {
			if last[judgeOf(b)] != b || b.text("verdict") == "PASS" {
				continue
			}
			who := "session " + b.text("session")
			if x := b.text("reviewer"); x != "" {
				who = "subagent " + strings.TrimPrefix(x, "agent-")
			}
			return fmt.Errorf("the %s of %s is %s by %s. It goes on when that one passes it itself and is recorded again, or a new commit is reviewed: send it back with `arcadery roadmap stage %s build --why \"<what it found>\"`", at, sha10(commit), b.text("verdict"), who, name)
		}
	}
	return nil
}

// judgesOf lists everyone named for a step of this version, in all its rounds, oldest first.
func judgesOf(v *object, step string) (all []*object) {
	for _, h := range v.objects("history") {
		if h.text("step") == step {
			all = append(all, h.objects("by")...)
		}
	}
	if st, _ := v.get("stage").(*object); st != nil && st.text("at") == step {
		all = append(all, st.objects("by")...)
	}
	return all
}

// verdictsOn is what those said about one commit.
func verdictsOn(by []*object, commit string) (said []*object) {
	for _, b := range by {
		if b.text("verdict") != "" && sameCommit(b.text("commit"), commit) {
			said = append(said, b)
		}
	}
	return said
}

// judgeOf is who gave a verdict: a session, or in Solo its subagent.
func judgeOf(b *object) string {
	return b.text("session") + " " + strings.TrimPrefix(b.text("reviewer"), "agent-")
}

type closeOpts struct {
	fetch    bool
	reviewed string
	commit   string
	pr       string
}

type closeResult struct {
	tag         string
	pr          string
	mergeCommit string
}

// closable refuses to close a version that isn't written down as released, and returns its tag as it was
// found. A project that isn't a git repository has neither, and one without CHANGELOG.md only the tag.
func closable(folder, name string, fetch bool) (tag string, err error) {
	res, err := closableFor(folder, name, "tag", closeOpts{fetch: fetch})
	return res.tag, err
}

// remoteOf is the remote that the default branch is kept on: origin, or the only one there is. It is ""
// when there is none.
func remoteOf(top string) (string, error) {
	said, err := git(top, "remote")
	if err != nil {
		return "", err
	}
	switch names := strings.Fields(said); {
	case contains(names, "origin"):
		return "origin", nil
	case len(names) == 1:
		return names[0], nil
	case len(names) > 1:
		return "", errors.New("the project has several remotes and none is called origin: call the one its releases go to origin, with `git remote rename <name> origin`")
	}
	return "", nil
}

// remoteHead is the default branch of a remote as it was last written down here, "" when it wasn't.
func remoteHead(top, remote string) string {
	ref, err := git(top, "symbolic-ref", "--quiet", "refs/remotes/"+remote+"/HEAD")
	if b, ok := strings.CutPrefix(strings.TrimSpace(ref), "refs/remotes/"+remote+"/"); err == nil && ok {
		return b
	}
	return ""
}

func defaultBranch(top string) string {
	remote, _ := remoteOf(top)
	if remote == "" {
		remote = "origin" // one that is gone may have left its branches
	}
	if b := remoteHead(top, remote); b != "" {
		return b
	}
	names := []string{"main", "master"}
	if set, err := git(top, "config", "--get", "init.defaultBranch"); err == nil && strings.TrimSpace(set) != "" {
		names = append(names, strings.TrimSpace(set))
	}
	for _, b := range names {
		for _, ref := range []string{"refs/heads/" + b, "refs/remotes/" + remote + "/" + b} {
			if sha, err := git(top, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err == nil && strings.TrimSpace(sha) != "" {
				return b
			}
		}
	}
	return "main"
}

func closableFor(folder, name, mode string, opts closeOpts) (closeResult, error) {
	if mode == "none" {
		return closeResult{pr: opts.pr, mergeCommit: opts.commit}, nil
	}
	top, err := git(folder, "rev-parse", "--show-toplevel")
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return closeResult{pr: opts.pr}, nil
		}
		return closeResult{}, err
	}
	commit := func(ref string) string {
		sha, _ := git(top, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
		return strings.TrimSpace(sha)
	}
	if mode == "pr" {
		if opts.pr != "" && !isHTTPURL(opts.pr) {
			return closeResult{}, fmt.Errorf("--pr %q must be an http:// or https:// URL", opts.pr)
		}
		if opts.fetch {
			git(top, "fetch", "--quiet", "origin") // without a network, local refs decide
		}
		defBranch := defaultBranch(top)
		var tips []string
		for _, ref := range []string{"refs/heads/" + defBranch, "refs/remotes/origin/" + defBranch} {
			if sha := commit(ref); sha != "" {
				tips = append(tips, sha)
			}
		}
		if len(tips) == 0 {
			return closeResult{}, fmt.Errorf("default branch %s has no commits in %s or on origin", defBranch, top)
		}
		ancestorOfDefault := func(sha string) (string, bool) {
			if sha == "" {
				return "", false
			}
			resolved := commit(sha)
			if resolved == "" {
				return "", false
			}
			for _, tip := range tips {
				if _, err := git(top, "merge-base", "--is-ancestor", resolved, tip); err == nil {
					return resolved, true
				}
			}
			return "", false
		}
		if resolved, ok := ancestorOfDefault(opts.reviewed); ok {
			return closeResult{pr: opts.pr, mergeCommit: resolved}, nil
		}
		if resolved, ok := ancestorOfDefault(opts.commit); ok {
			return closeResult{pr: opts.pr, mergeCommit: resolved}, nil
		}
		if opts.pr != "" {
			keyRe := regexp.MustCompile(`(^|[^A-Z0-9_])` + regexp.QuoteMeta(name) + `([^0-9]|$)`)
			for _, tip := range tips {
				out, err := git(top, "log", "-n", "100", "--format=%H\x1f%B\x1e", tip)
				if err != nil {
					continue
				}
				for _, rec := range strings.Split(out, "\x1e") {
					rec = strings.TrimSpace(rec)
					if rec == "" {
						continue
					}
					sha, body, ok := strings.Cut(rec, "\x1f")
					if !ok {
						continue
					}
					if keyRe.MatchString(body) {
						return closeResult{pr: opts.pr, mergeCommit: strings.TrimSpace(sha)}, nil
					}
				}
			}
		}
		return closeResult{}, fmt.Errorf("%s isn't merged on %s: merge the reviewed commit, pass --commit <merge-sha> (for squash/rebase), or pass --pr <url> with %s in the merge commit message", name, defBranch, name)
	}
	if mode != "tag" {
		return closeResult{}, fmt.Errorf("unknown close mode %q", mode)
	}
	if opts.fetch {
		git(top, "fetch", "--quiet", "--tags", "origin") // without a network, what is here decides
	}
	tag := ""
	for _, t := range []string{"v" + name, name} {
		if tag == "" && commit("refs/tags/"+t) != "" {
			tag = t
		}
	}
	if tag == "" {
		return closeResult{}, fmt.Errorf("there is no tag v%s or %s, in %s or on its origin: tag the released commit first", name, name, top)
	}
	entry := regexp.MustCompile(`(?m)^##[ \t]+\[?v?` + regexp.QuoteMeta(name) + `(?:[\]\s(:]|$)`)
	for _, branch := range []string{"main", "master"} {
		here, there := commit("refs/heads/"+branch), commit("refs/remotes/origin/"+branch)
		if here == "" && there == "" {
			continue
		}
		if here != "" && there != "" { // only the newest, or both when they went different ways
			if _, err := git(top, "merge-base", "--is-ancestor", here, there); err == nil {
				here = ""
			} else if _, err := git(top, "merge-base", "--is-ancestor", there, here); err == nil {
				there = ""
			}
		}
		kept := false
		for _, at := range []string{here, there} {
			if at == "" {
				continue
			}
			file, err := git(top, "ls-tree", "--name-only", at, "CHANGELOG.md")
			if err != nil {
				return closeResult{}, err
			}
			if file == "" {
				continue
			}
			kept = true
			text, err := git(top, "show", at+":CHANGELOG.md")
			if err != nil {
				return closeResult{}, err
			}
			if entry.MatchString(text) {
				return closeResult{tag: tag}, nil
			}
		}
		if kept {
			return closeResult{}, fmt.Errorf("CHANGELOG.md has no heading for %s on %s, in %s or on its origin: write \"## %s (<date>)\" and commit it there first", name, branch, top, name)
		}
		break
	}
	return closeResult{tag: tag}, nil
}

// --- the shepherd

// shepherdOf is the home and names of a project's own shepherd: Pan for Arcadery, else the lead whose
// lead.json names the folder. ok is false for a project without one.
func shepherdOf(folder string) (s sitter, ok bool) {
	folder = cleanPath(folder)
	if sameFolder(folder, panDir()) {
		return sitter{name: "Pan", legacyName: "Jack", home: panDir()}, true
	}
	files, _ := filepath.Glob(filepath.Join(mineDir(), "leads", "*", "lead.json"))
	for _, f := range files {
		var l lead
		if text, err := os.ReadFile(f); err == nil && json.Unmarshal(text, &l) == nil && l.Folder != "" && sameFolder(l.Folder, folder) {
			return sitter{name: l.Name, home: filepath.Dir(f)}, true
		}
	}
	return sitter{}, false
}

// talkID is the shepherd's own conversation on a harness, or "". Unlike next() it makes none.
func (s sitter) talkID(agent string) string {
	file := map[string]string{claude: ".session", grokCLI: ".grok", opencodeCLI: ".opencode-session", vibeCLI: ".vibe-session"}[agent]
	if file == "" {
		return s.findID(agent)
	}
	text, _ := os.ReadFile(filepath.Join(s.home, file))
	return strings.TrimSpace(string(text))
}

// canSolo says why a project's shepherd can't build a version itself. The harness is asked of mine/on:
// a .session is there whichever one it runs on.
func canSolo(folder, session string) error {
	on := runsOn()
	if on != claude && on != agy {
		return fmt.Errorf("Solo needs the shepherd on Claude Code or Antigravity, and it runs on %s now", agentNames[on])
	}
	s, home := shepherdOf(folder)
	switch {
	case home:
		id := s.talkID(on)
		if session != "" && session != id {
			return fmt.Errorf("session %s isn't %s's", session, s.name)
		}
		session = id
	case session == "":
		return errors.New("Arcadery doesn't know the project's shepherd: name the session that builds it with --session <id>")
	}
	model := lastModel(on, session)
	if model == "" {
		return fmt.Errorf("session %q has no answer to read its model from", session)
	}
	if on == claude {
		if !strings.Contains(model, "opus") && !strings.Contains(model, "sonnet") && !modelAllowed(model, claudeAllowedModels(folder)) {
			return fmt.Errorf("Solo needs the shepherd on Opus or Sonnet (or a configured allowedModel), and its last answer came from %s: switch with /model, say something to it, then start again", model)
		}
		return nil
	}
	if !agySoloModel(model) {
		return fmt.Errorf("Solo needs the shepherd on Helium or Neon, and its last answer came from %s: switch models, say something to it, then start again", model)
	}
	return nil
}

func agySoloModel(model string) bool {
	m := strings.ToLower(model)
	for _, ok := range []string{"helium", "neon"} {
		if strings.Contains(m, ok) {
			return true
		}
	}
	return false
}

func agyReviewModel(model string) bool {
	return agySoloModel(model) || strings.Contains(strings.ToLower(model), "hydrogen")
}

// lastModel is the model a Claude Code or Antigravity conversation answered on last.
func lastModel(agent, id string) string {
	if id == "" || id != filepath.Base(id) {
		return ""
	}
	model := ""
	for _, path := range talkFiles(agent, id) {
		if agent == agy {
			eachAgyAnswer(path, func(a agyAnswered) { model = a.Model })
		} else {
			eachAnswer(path, func(a answered) { model = a.Message.Model })
		}
	}
	return model
}

type agyAnswered struct {
	Type      string    `json:"type"`
	CreatedAt time.Time `json:"created_at"`
	Model     string    `json:"model"`
	Content   json.RawMessage
	ToolCalls []struct {
		Name string            `json:"name"`
		Args map[string]string `json:"args"`
	} `json:"tool_calls"`
}

// eachAgyAnswer calls do for each PLANNER_RESPONSE of an Antigravity conversation, and returns
// the file's first dated message.
func eachAgyAnswer(path string, do func(a agyAnswered)) (first agyAnswered) {
	f, err := os.Open(path)
	if err != nil {
		return first
	}
	defer f.Close()
	lines := bufio.NewReader(f)
	for {
		line, err := lines.ReadBytes('\n')
		var a agyAnswered
		if json.Unmarshal(line, &a) == nil {
			if first.CreatedAt.IsZero() && !a.CreatedAt.IsZero() && (a.Type == "SYSTEM_MESSAGE" || a.Type == "USER_INPUT" || a.Type == "PLANNER_RESPONSE") {
				first = a
			}
			if a.Type == "PLANNER_RESPONSE" && a.Model != "" {
				do(a)
			}
		}
		if err != nil {
			return first
		}
	}
}

type answered struct {
	Type      string
	SessionID string `json:"sessionId"`
	Timestamp time.Time
	Message   struct {
		Model   string
		Content json.RawMessage
	}
}

// eachAnswer calls do for each answer of a Claude Code conversation, leaving out the program's own
// notes, and returns the file's first dated message. What was attached ahead of it can be older.
func eachAnswer(path string, do func(a answered)) (first answered) {
	f, err := os.Open(path)
	if err != nil {
		return first
	}
	defer f.Close()
	lines := bufio.NewReader(f)
	for {
		line, err := lines.ReadBytes('\n')
		var a answered
		if json.Unmarshal(line, &a) == nil {
			if first.Timestamp.IsZero() && (a.Type == "user" || a.Type == "assistant") {
				first = a
			}
			if a.Type == "assistant" && a.Message.Model != "" && a.Message.Model != "<synthetic>" {
				do(a)
			}
		}
		if err != nil {
			return first
		}
	}
}

// --- naming who worked

// checkWorked reads what `worked` is told against the conversations themselves, and fills in flags:
// the session a mark stands for, the verdict and its commit.
func checkWorked(r *object, folder, name string, flags map[string]string) error {
	delete(flags, "commit")          // read from the verdict below, never typed on its own
	delete(flags, "evidence_digest") // set below from the bundle, never typed
	v, err := version(r, name)
	if err != nil {
		return err
	}
	st, _ := v.get("stage").(*object)
	at := ""
	if st != nil {
		at = st.text("at")
	}
	if err := evidenceAsked(name, v, at, flags); err != nil {
		return err
	}
	if st == nil {
		return nil // worked says so
	}
	since, err := time.Parse(time.RFC3339, st.text("since"))
	if err != nil {
		return nil // the same
	}
	way, agent := v.text("way"), flags["harness"]
	if way == flockWay && contains(harnessSteps, at) {
		want := stepHarness(r, at)
		if agent == "" {
			return fmt.Errorf("say which harness did it: --harness %s is the one set for the %s step", want, at)
		}
		if agent != want {
			return fmt.Errorf("the %s step is set to run on %s, not on %s: `arcadery roadmap harness` prints them", at, want, agent)
		}
	}
	if agent == "" {
		if way == soloWay && runsOn() == agy {
			agent = agy
			flags["harness"] = agy
		} else {
			agent = claude
		}
	}
	if mark := flags["mark"]; mark != "" {
		if flags["session"] != "" {
			return errors.New("give --mark or --session, not both")
		}
		if agentNames[agent] == "" {
			return nil // worked says so
		}
		if flags["session"], err = markedTalk(agent, mark, since); err != nil {
			return err
		}
		delete(flags, "mark")
	}
	session, reviewer := flags["session"], flags["reviewer"]
	if session != "" && agentNames[agent] != "" {
		if err := isThere(agent, session); err != nil {
			return err
		}
	}
	if reviewer != "" && (way != soloWay || at != "review") {
		return errors.New("--reviewer names the subagent that did a Solo version's review, and nothing else")
	}
	if way == "" || session == "" || at != "review" && at != "test" {
		return nil
	}
	bad := "BLOCKED"
	if at == "test" {
		bad = "BROKEN"
	}
	fresh := true
	if at == "review" {
		fresh = projectFreshReviewer(folder)
	}
	said, whose := "", "its last message"
	switch {
	case way == soloWay && at == "test":
		if said, whose = flags["verdict"], "--verdict"; said == "" {
			return errors.New("say how the test went: --verdict \"PASS <commit>\" or \"BROKEN <commit>\"")
		}
	case way == soloWay && !fresh && reviewer == "":
		if said, whose = flags["verdict"], "--verdict"; said == "" {
			return errors.New("say how the review went: --verdict \"PASS <commit>\" or \"BLOCKED <commit>\"")
		}
	case way == soloWay:
		if agent != claude && agent != agy {
			return errors.New("a Solo version is reviewed by a subagent of its shepherd, on Claude Code or Antigravity")
		}
		if reviewer == "" {
			return errors.New("name the subagent that reviewed it: --reviewer <agent id>")
		}
		if said, err = soloReviewFor(agent, folder, session, reviewer, since, func(commit string) bool {
			if !fresh {
				return true
			}
			for _, b := range verdictsOn(judgesOf(v, at), commit) {
				if b.text("session") == session && strings.TrimPrefix(b.text("reviewer"), "agent-") == strings.TrimPrefix(reviewer, "agent-") {
					return true
				}
			}
			return false
		}); err != nil {
			return err
		}
	default:
		if fresh {
			if builtBy(v, session) {
				return fmt.Errorf("session %s built this version: a fresh one does the %s", session, at)
			}
			if session == v.text("session") {
				return fmt.Errorf("session %s is this version's shepherd: a fresh one does the %s", session, at)
			}
			if s, ok := shepherdOf(folder); ok && session == s.talkID(agent) {
				return fmt.Errorf("session %s is %s's own: a fresh one does the %s", session, s.name, at)
			}
		}
		for _, t := range turnsOf(agent, session) {
			if t.mine {
				said = t.text
			}
		}
	}
	word, commit := verdictOn(said, "PASS", bad)
	if word == "" || commit == "" {
		return fmt.Errorf("%s must begin with PASS <commit> or %s <commit>", whose, bad)
	}
	if typed := flags["verdict"]; typed != "" {
		w, c := verdictOn(typed, "PASS", bad)
		if w != word || c != "" && !sameCommit(c, commit) {
			return fmt.Errorf("the session says %s %s, not %q: leave --verdict out", word, sha10(commit), typed)
		}
	}
	if at == "test" && !sameCommit(commit, st.text("reviewed")) {
		return fmt.Errorf("the test was of %s, and the review passed on %s: test that one", sha10(commit), sha10(st.text("reviewed")))
	}
	flags["verdict"], flags["commit"] = word, commit
	if _, ok := flags["evidence"]; ok && word == "PASS" {
		if err := evidenceChecked(folder, flags["evidence"], commit, flags); err != nil {
			return fmt.Errorf("the review isn't recorded: %w", err)
		}
	}
	return nil
}

// evidenceAsked refuses --evidence where nothing could check its bundle. Only a review's PASS is
// checked, against the commit it passed, and a session or a mark is what says which review that is.
func evidenceAsked(name string, v *object, at string, flags map[string]string) error {
	dir, ok := flags["evidence"]
	switch {
	case !ok:
		return nil
	case dir == "":
		return errors.New("--evidence needs the folder of the evidence")
	case at != "review":
		return fmt.Errorf("--evidence checks the PASS of a review, and %s is not in review", name)
	case v.text("way") == "":
		return fmt.Errorf("--evidence needs a version with a way, and %s has none", name)
	case flags["session"] == "" && flags["mark"] == "":
		return errors.New("--evidence needs --session or --mark, to say which review it checks")
	}
	return nil
}

// evidenceChecked lets a PASS of a review stand only if its evidence verifies for that commit, and
// keeps the digest of the evidence file, not the folder or what the logs say.
func evidenceChecked(folder, dir, commit string, flags map[string]string) error {
	full, err := fullCommit(folder, commit)
	if err != nil {
		return err
	}
	digest, err := verifyEvidenceBundle(dir, full)
	if err != nil {
		return err
	}
	flags["evidence_digest"] = digest
	return nil
}

func verdictOn(text string, words ...string) (word, commit string) {
	word, rest := verdictIn(text, words...)
	return word, commitIn.FindString(rest)
}

// builtBy says whether a session is named for a build of this version, in any round.
func builtBy(v *object, session string) bool {
	for _, h := range v.objects("history") {
		if h.text("step") != "build" {
			continue
		}
		for _, b := range h.objects("by") {
			if b.text("session") == session {
				return true
			}
		}
	}
	return false
}

// soloReview is what a Claude Code Solo version's reviewer said last.
func soloReview(folder, session, reviewer string, since time.Time, judged func(commit string) bool) (string, error) {
	return soloReviewFor(claude, folder, session, reviewer, since, judged)
}

// soloReviewFor is what a Solo version's reviewer said last: a subagent of that session, begun after
// the review step did, on an allowed review model. One that judged the same commit before may do so again.
func soloReviewFor(agent, folder, session, reviewer string, since time.Time, judged func(commit string) bool) (string, error) {
	if agent == agy {
		return agySoloReview(session, reviewer, since, judged)
	}
	id := strings.TrimPrefix(reviewer, "agent-")
	if id == "" || id != filepath.Base(id) || strings.ContainsAny(id, "*?[\\") {
		return "", fmt.Errorf("%q isn't a subagent's id", reviewer)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	file, path := "agent-"+id+".jsonl", ""
	for _, f := range sessionFiles(home, claude, session) {
		if filepath.Base(f) == file {
			path = f
		}
	}
	if path == "" {
		if other, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", "*", "subagents", file)); len(other) > 0 {
			return "", fmt.Errorf("subagent %s belongs to another session, not to %s", id, session)
		}
		return "", fmt.Errorf("session %s has no subagent %s: its transcript isn't there", session, id)
	}
	allowed := claudeAllowedModels(folder)
	said, wrong, answers := "", "", 0
	var when time.Time
	handed, handedAt := "", time.Time{}
	first := eachAnswer(path, func(a answered) {
		answers++
		if !strings.Contains(a.Message.Model, "sonnet") && !modelAllowed(a.Message.Model, allowed) {
			wrong = a.Message.Model
		}
		// A hand-back is the verdict whatever the subagent writes after it; its own words count only without one.
		if text := handedBack(a.Message.Content); text != "" {
			handed, handedAt = text, a.Timestamp
		} else if text := textOf(a.Message.Content); text != "" {
			said, when = text, a.Timestamp
		}
	})
	if handed != "" {
		said, when = handed, handedAt
	}
	_, commit := verdictOn(said, "PASS", "BLOCKED")
	early := first.Timestamp.Before(since)
	switch {
	case first.SessionID != "" && first.SessionID != session:
		return "", fmt.Errorf("subagent %s belongs to another session, not to %s", id, session)
	case early && judged(commit) && when.Before(since):
		return "", fmt.Errorf("subagent %s has said nothing since this review began: ask it again, or have a fresh one review a new commit", id)
	case early && !judged(commit):
		return "", fmt.Errorf("subagent %s began before this review did: a fresh one reviews each round", id)
	case answers == 0:
		return "", fmt.Errorf("subagent %s hasn't answered yet", id)
	case wrong != "":
		return "", fmt.Errorf("subagent %s answered on %s: a Solo version is reviewed on Sonnet", id, wrong)
	}
	return said, nil
}

// agySoloReview reads an Antigravity subagent's verdict, verifying it belongs to `session` via
// conversation_summaries.db and reading its send_message report (or final text fallback).
func agySoloReview(session, reviewer string, since time.Time, judged func(commit string) bool) (string, error) {
	id := reviewer
	if id == "" || id != filepath.Base(id) || strings.ContainsAny(id, "*?[\\") {
		return "", fmt.Errorf("%q isn't a subagent's id", reviewer)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".gemini", "antigravity-cli")
	logsDir := filepath.Join(dir, "brain", id, ".system_generated", "logs")
	path := filepath.Join(logsDir, "transcript_full.jsonl")
	if st, err := os.Stat(path); err != nil || st.IsDir() {
		path = filepath.Join(logsDir, "transcript.jsonl")
		if _, err := os.Stat(path); err != nil {
			return "", fmt.Errorf("session %s has no subagent %s: its transcript isn't there", session, id)
		}
	}
	parentOf := map[string]string{}
	if db := filepath.Join(dir, "conversation_summaries.db"); fileExists(db) {
		var rows []struct {
			ID     string `json:"id"`
			Parent string `json:"parent"`
		}
		query(db, `select conversation_id id, parent_conversation_id parent from conversation_summaries
			where coalesce(parent_conversation_id,'') != ''`, &rows)
		for _, r := range rows {
			parentOf[r.ID] = r.Parent
		}
	}
	owned := false
	seen := map[string]bool{id: true}
	for cur := parentOf[id]; cur != "" && !seen[cur]; cur = parentOf[cur] {
		if cur == session {
			owned = true
			break
		}
		seen[cur] = true
	}
	if !owned {
		return "", fmt.Errorf("subagent %s belongs to another session, not to %s", id, session)
	}
	said, fallback, wrong, answers := "", "", "", 0
	var when, fallbackWhen time.Time
	first := eachAgyAnswer(path, func(a agyAnswered) {
		answers++
		if !agyReviewModel(a.Model) {
			wrong = a.Model
		}
		if msg := agyReported(a, session); msg != "" {
			said, when = msg, a.CreatedAt
		}
		if text := textOf(a.Content); text != "" {
			fallback, fallbackWhen = text, a.CreatedAt
		}
	})
	if said == "" {
		said, when = fallback, fallbackWhen
	}
	_, commit := verdictOn(said, "PASS", "BLOCKED")
	early := first.CreatedAt.Before(since)
	switch {
	case early && judged(commit) && when.Before(since):
		return "", fmt.Errorf("subagent %s has said nothing since this review began: ask it again, or have a fresh one review a new commit", id)
	case early && !judged(commit):
		return "", fmt.Errorf("subagent %s began before this review did: a fresh one reviews each round", id)
	case answers == 0:
		return "", fmt.Errorf("subagent %s hasn't answered yet", id)
	case wrong != "":
		return "", fmt.Errorf("subagent %s answered on %s: a Solo review on Antigravity runs on Helium, Hydrogen or Neon", id, wrong)
	}
	return said, nil
}

// agyReported extracts the report text an Antigravity subagent sent via send_message.
func agyReported(a agyAnswered, recipient string) string {
	out := ""
	for _, tc := range a.ToolCalls {
		if tc.Name != "send_message" {
			continue
		}
		to := unquoteArg(tc.Args["Recipient"])
		if to != "" && recipient != "" && to != recipient {
			continue
		}
		if msg := strings.TrimSpace(unquoteArg(tc.Args["Message"])); msg != "" {
			out = msg
		}
	}
	return out
}

func unquoteArg(s string) string {
	if u, err := strconv.Unquote(s); err == nil {
		return u
	}
	return s
}

// handedBack is the report a subagent's message hands back through a tool, or "". Newer Claude Code has
// it hand its report back that way instead of saying it.
func handedBack(content json.RawMessage) string {
	var parts []struct {
		Type, Name string
		Input      struct{ Message string }
	}
	json.Unmarshal(content, &parts)
	for _, p := range parts {
		if p.Type == "tool_use" && p.Name == "SubagentHandback" && p.Input.Message != "" {
			return strings.TrimSpace(p.Input.Message)
		}
	}
	return ""
}

// listHarness is `arcadery roadmap harness` alone: which harness each step runs on.
func listHarness(r *object) string {
	var b strings.Builder
	for _, step := range harnessSteps {
		h := stepHarness(r, step)
		fmt.Fprintf(&b, "%s: %s (%s)\n", step, h, agentNames[h])
	}
	return b.String()
}
