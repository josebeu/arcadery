package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A project's roadmap.json (format in orchestrator.md), changed only in ways that keep it true:
// ideas go in as draft specs, a version is ready once each spec says how it is proven, and
// its work goes through the stages in order. The Roadmap panel shows it.

const roadmapUsage = `usage: arcadery roadmap <command> [--folder <project>]
  check                                  say what is wrong in roadmap.json
  order [--json]                         which version needs which, which could be built side by side, and
                                         which can start now and why not
  show <spec>|<version>                  print one spec, or a version and its specs, without reading the whole file
  draft "<title>" [--why <text>] [--version <v>]
                                         add an idea as a draft spec, down the road unless told where
  move <spec> <version>                  put a spec in another version, and count it
  ready <version>                        every spec is groomed and challenged: the person can start it
  planning <version> [--over]            the version is being planned: the Roadmap says so and Plan can't be pressed again;
                                         --over clears the mark
  plan-send <version> --terminal <t> --command <cmd> [--name <n>] [--kind plan|start|recover] [--folder <project>]
                                         send a Plan/Start/Recover command in a detached worker (marks planning only for plan)
  plan-send --status [--json] [--folder <project>]
                                         report active or recent plan-send jobs (pruning dead or expired workers)
  plan-send <version> --cancel [--kind plan|start|recover] [--folder <project>]
                                         cancel a held plan-send worker
  stage <version> build [--way flock|solo] [--session <id>] [--why <text>] [--again]
                                         start, or go back with findings (--again: the person allowed
                                         another round after two failed ones). --way, at the start only:
                                         flock or solo, the one arcadery mode prints when one is set;
                                         --session names the session that builds it, when Arcadery
                                         doesn't know the project's shepherd
  stage <version> review [--commit <sha>] [--why <text>]
                                         the build is finished. --commit is needed while another version
                                         runs or shipped beside it: what it changed is checked. From review,
                                         another commit and --why go on in the same round
  stage <version> test --commit <sha>    the review passed on this commit
  stage <version> ship --commit <sha>    the test passed on the same commit, and it may be merged
  stage <version> live                   deployed: prove it on the real site
  stage <version> retro                  proven live: makes it the current version
  stage <version> done                   the retro is finished
  stage <version> plan --why <text>      its specs are wrong or failed the sanity check: flag it and groom again
  rollback <version> --why <text> [--again]
                                         roll back a live or current version and return it to build
  worked <version> --session <id>|--mark "<text>" --skill <skill> --model <model> [--harness <agent>]
         [--reviewer <agent id>] [--verdict "<word> <commit>"] [--mode code] [--evidence <dir>]
                                         name a session that did the current step by hand, with what it used
                                         so far, as the runner does for its own. Run it just before stage;
                                         again for the same session replaces it. --mark finds the session by
                                         how its first message begins. The verdict of a review or test is read
                                         from the session; only Solo's own test is typed. --reviewer is the
                                         subagent that reviewed a Solo version. --evidence <dir> is the folder
                                         of arcadery evidence a review's PASS is checked against: it is recorded
                                         only when that bundle verifies for the commit passed, and by its digest
  takeover <version>                     Solo has a version that Barrage broke down on: prints where to go on
                                         and records it. The first act of /solo there
  waiting <version> "<what for>"         the person must do or decide something (any stage clears it)
  harness                                which harness build, review and test run on
  harness <step> <agent|default>         the harness a runner step runs on, kept at the top of
                                          roadmap.json (claude, agy, codex, grok or opencode; codex
                                          only reviews, test never grok or opencode; default
                                          follows mine/on)
  answer <version> go|stop "<text>"      answer the runner (arcadery workflow): go on, with what the session must
                                         know, or stop, with the reason
  tokens                                 fill missing step token counts from agent transcripts`

// from which stages each one can follow; "" is a ready version that hasn't begun
var follows = map[string][]string{
	"build":  {"", "review", "test", "ship", "live"},
	"review": {"build", "test", "review"},
	"test":   {"review"},
	"ship":   {"test"},
	"live":   {"ship"},
	"retro":  {"live"},
	"done":   {"retro"},
	"plan":   {"", "build", "review", "test"},
}

const roundsMost = 3 // the first build and two corrections

func roadmap(args []string) error {
	folder, _ := os.Getwd()
	var words []string
	flags := map[string]string{}
	var folders []string // `working` takes several
	for i := 0; i < len(args); i++ {
		name, isFlag := strings.CutPrefix(args[i], "--")
		switch {
		case !isFlag:
			words = append(words, args[i])
		case name == "again" || name == "over" || name == "status" || name == "json" || name == "cancel" || name == "worker":
			flags[name] = "yes"
		case (name == "folder" || name == "why" || name == "version" || name == "commit" || name == "way" || name == "pr" || name == "terminal" || name == "command" || name == "name" || name == "run-id" || name == "kind" || workedFlags[name]) && i+1 < len(args):
			i++
			flags[name] = args[i]
			if name == "folder" {
				folders = append(folders, args[i])
			}
		default:
			return errors.New(roadmapUsage)
		}
	}
	if len(words) == 1 && words[0] == "working" {
		for name := range flags {
			if name != "folder" && name != "json" {
				return errors.New(roadmapUsage)
			}
		}
		if flags["json"] == "" {
			return errors.New(roadmapUsage)
		}
		if len(folders) == 0 {
			folders = []string{folder}
		}
		fmt.Print(string(workingNow(folders, time.Now())))
		return nil
	}
	if len(folders) > 1 {
		return errors.New("only `roadmap working` takes more than one --folder")
	}
	explicitFolder := flags["folder"]
	if explicitFolder != "" {
		folder = explicitFolder
	}
	if len(words) == 0 {
		return errors.New(roadmapUsage)
	}
	if words[0] == "plan-send" {
		return roadmapPlanSend(words[1:], folder, explicitFolder, flags)
	}
	path := filepath.Join(folder, "roadmap.json")
	if len(words) == 2 && words[0] == "show" {
		_, r, err := readRoadmapAt(path)
		if err != nil {
			return err
		}
		text, err := show(r, words[1])
		if err != nil {
			return err
		}
		fmt.Print(text)
		return nil
	}
	if len(words) == 1 && (words[0] == "check" || words[0] == "order" || words[0] == "harness") {
		_, r, err := readRoadmapAt(path)
		if err != nil {
			return err
		}
		if words[0] == "order" {
			runner, hasGit := runnerOf(folder), sync.OnceValue(func() bool { return inGit(folder) })
			if flags["json"] != "" {
				fmt.Print(string(orderJSON(r, runner, hasGit)))
			} else {
				fmt.Println(order(r, runner, hasGit))
			}
			return nil
		}
		if words[0] == "harness" {
			fmt.Print(listHarness(r))
			return nil
		}
		if wrong := problems(r); len(wrong) > 0 {
			return fmt.Errorf("%s:\n  %s", path, strings.Join(wrong, "\n  "))
		}
		fmt.Println("roadmap.json is right")
		return nil
	}
	for name := range flags {
		if workedFlags[name] && words[0] != "worked" && !(name == "session" && words[0] == "stage") ||
			name == "way" && words[0] != "stage" ||
			name == "pr" && !(words[0] == "stage" && len(words) == 3 && words[2] == "retro") ||
			name == "over" && words[0] != "planning" ||
			(name == "status" || name == "json" || name == "cancel" || name == "worker" || name == "terminal" || name == "command" || name == "name" || name == "run-id" || name == "kind") {
			return errors.New(roadmapUsage)
		}
	}
	if prURL := strings.TrimSpace(flags["pr"]); prURL != "" && !isHTTPURL(prURL) {
		return fmt.Errorf("--pr %q must be an http:// or https:// URL", prURL)
	}
	say, tries := "", 0
	if words[0] == "answer" { // it says the same whatever else changed
		tries = 20
	}
	now := time.Now()
	usedBy := func(agent, id string, from time.Time) (tokenCount, error) {
		return sessionTokens(agent, id, from, now), nil
	}
	var found besideCheck // by a stage that looks at what runs beside it
	change := func(r *object, count func(from, to time.Time) tokenCount) (changed bool, err error) {
		switch {
		case words[0] == "draft" && len(words) == 2:
			say, err = draft(r, words[1], flags["why"], flags["version"])
		case words[0] == "move" && len(words) == 3:
			say, err = move(r, words[1], words[2])
		case words[0] == "ready" && len(words) == 2:
			say, err = ready(r, words[1])
		case words[0] == "planning" && len(words) == 2:
			say, changed, err = planning(r, words[1], flags["over"] != "", now)
			return changed, err
		case (words[0] == "stage" && len(words) == 3 || words[0] == "rollback" && len(words) == 2 || words[0] == "worked" && len(words) == 2) && carriedBy(folder, words[1]) != nil:
			return false, fmt.Errorf("the runner is carrying %s and records its steps itself. Answer it with `arcadery roadmap answer %s go|stop \"<text>\"`; only the person stops it, in the Roadmap", words[1], words[1])
		case words[0] == "stage" && len(words) == 3:
			say, err = stageChecked(r, folder, words[1], words[2], flags, found, now, count)
		case words[0] == "rollback" && len(words) == 2:
			say, err = rollbackWithMaxRounds(r, words[1], flags["why"], flags["again"] != "", projectMaxRounds(folder), now, count)
		case words[0] == "worked" && len(words) == 2:
			say, err = workedIn(folder, r, words[1], flags, usedBy)
		case words[0] == "takeover" && len(words) == 2:
			say, changed, err = takeover(r, words[1], now)
			return changed, err
		case words[0] == "answer" && len(words) == 4:
			say, err = answer(r, words[1], words[2], words[3], now)
		case words[0] == "waiting" && len(words) == 3:
			say, err = waiting(r, words[1], words[2])
		case words[0] == "harness" && len(words) == 3:
			say, err = setHarness(r, words[1], words[2])
		case words[0] == "tokens" && len(words) == 1:
			var changed int
			changed, say = fillTokens(r, count)
			return changed > 0, nil
		default:
			return false, errors.New(roadmapUsage)
		}
		return true, err
	}
	// Counting tokens reads many megabytes, so it is done on a copy first, and only looked up once
	// the roadmap is locked. A step that changed in between stays without, for `tokens` to fill.
	counted := map[[2]int64]tokenCount{}
	if words[0] == "worked" && len(words) == 2 { // the same: counted before the lock, for the step it was counted in
		_, r, err := readRoadmapAt(path)
		if err != nil {
			return err
		}
		if carriedBy(folder, words[1]) == nil {
			if err := checkWorked(r, folder, words[1], flags); err != nil {
				return err
			}
		}
		count := usedBy
		var began time.Time
		var used tokenCount
		if _, err := workedIn(folder, r, words[1], flags, func(agent, id string, from time.Time) (tokenCount, error) {
			began = from
			used, err = count(agent, id, from)
			return used, err
		}); err != nil {
			return err
		}
		usedBy = func(_, _ string, from time.Time) (tokenCount, error) {
			if !from.Equal(began) {
				return tokenCount{}, errMeanwhile
			}
			return used, nil
		}
	}
	var preRead *object
	if words[0] == "stage" || words[0] == "rollback" || words[0] == "tokens" {
		_, r, err := readRoadmapAt(path)
		if err != nil {
			return err
		}
		preRead = r
		if words[0] == "stage" && len(words) == 3 && carriedBy(folder, words[1]) == nil {
			if found, err = checkBeside(folder, r, words[1], words[2], flags["commit"], runnerOf(folder)); err != nil {
				return err
			}
		}
		if _, err := change(r, func(from, to time.Time) tokenCount {
			n := stepTokens(folder, from, to)
			counted[[2]int64{from.UnixNano(), to.UnixNano()}] = n
			return n
		}); err != nil {
			return err
		}
	}
	var closed closeResult
	if words[0] == "stage" && len(words) == 3 && words[2] == "build" && flags["session"] != "" {
		if _, home := shepherdOf(folder); !home {
			if err := isThere(runsOn(), flags["session"]); err != nil {
				return err
			}
		}
	}
	if words[0] == "stage" && len(words) == 3 && words[2] == "retro" {
		_, r, err := readRoadmapAt(path)
		if err != nil {
			return err
		}
		preRead = r
		opts := closeOpts{
			fetch:  true,
			commit: strings.TrimSpace(flags["commit"]),
			pr:     strings.TrimSpace(flags["pr"]),
		}
		if v, verr := version(preRead, words[1]); verr == nil {
			if st, _ := v.get("stage").(*object); st != nil {
				opts.reviewed = st.text("reviewed")
			}
			if opts.pr == "" {
				opts.pr = v.text("pr")
			}
		}
		if closed, err = closableFor(folder, words[1], projectCloseMode(folder, preRead), opts); err != nil {
			return err
		}
	}
	err := changeRoadmap(path, tries, time.Now, time.Sleep, func(r *object) (bool, error) {
		if closed.tag != "" || closed.pr != "" || closed.mergeCommit != "" {
			if v, err := version(r, words[1]); err == nil {
				if closed.tag != "" {
					v.set("tag", closed.tag)
				}
				if closed.pr != "" {
					v.set("pr", closed.pr)
				}
				if closed.mergeCommit != "" {
					v.set("merge_commit", closed.mergeCommit)
				}
			}
		}
		return change(r, func(from, to time.Time) tokenCount { return counted[[2]int64{from.UnixNano(), to.UnixNano()}] })
	})
	if err != nil {
		return err
	}
	fmt.Println(say)
	return nil
}

// workedFlags are the flags only `worked` takes.
var workedFlags = map[string]bool{"session": true, "skill": true, "model": true, "harness": true, "verdict": true, "mode": true, "mark": true, "reviewer": true, "evidence": true}

// worked names a session that did the current step without the runner, in the shape the runner's
// own by() records, so both kinds of run compare in history. recordStep sums their tokens.
func worked(r *object, name string, flags map[string]string, used func(agent, id string, from time.Time) (tokenCount, error)) (string, error) {
	return workedIn("", r, name, flags, used)
}

func workedIn(folder string, r *object, name string, flags map[string]string, used func(agent, id string, from time.Time) (tokenCount, error)) (string, error) {
	v, err := version(r, name)
	if err != nil {
		return "", err
	}
	st, _ := v.get("stage").(*object)
	if st == nil || st.text("at") == "" || st.text("at") == "done" {
		return "", fmt.Errorf("%s has no step under way", name)
	}
	for _, need := range []string{"session", "skill", "model"} {
		if flags[need] == "" {
			return "", fmt.Errorf("worked needs --%s", need)
		}
	}
	agent := flags["harness"]
	if agent == "" {
		agent = claude
	}
	if agentNames[agent] == "" {
		return "", fmt.Errorf("%q isn't claude, agy, codex, grok or opencode", agent)
	}
	if m := flags["mode"]; m != "" && m != "code" {
		return "", fmt.Errorf("--mode is code, or left out")
	}
	skillDir := resolveSkillDir(folder, agent, flags["skill"])
	print := skillFingerprint(skillDir)
	if print == "" {
		return "", fmt.Errorf("there is no skill %q in project, global, or mine/skills directories", flags["skill"])
	}
	since, err := time.Parse(time.RFC3339, st.text("since"))
	if err != nil {
		return "", fmt.Errorf("%s doesn't say when its step began", name)
	}
	n, err := used(agent, flags["session"], since)
	if err != nil {
		return "", err
	}
	if n.zero() && !n.Unread {
		return "", fmt.Errorf("session %s used nothing on %s since the step began: is the id right?", flags["session"], agent)
	}
	b := &object{}
	b.set("skill", flags["skill"])
	b.set("fingerprint", print)
	b.set("harness", agent)
	b.set("model", flags["model"])
	b.set("session", flags["session"])
	b.set("verdict", flags["verdict"])
	for _, key := range []string{"commit", "reviewer", "evidence_digest"} {
		if flags[key] != "" {
			b.set(key, flags[key])
		}
	}
	if flags["mode"] != "" {
		b.set("mode", flags["mode"])
	}
	b.set("tokens", n.object())
	// One entry for each verdict of each reviewer. A session's count is all it used since the step began,
	// so only its newest entry has one.
	var by []any
	for _, x := range st.objects("by") {
		if x.text("session") == flags["session"] {
			if judgeOf(x) == judgeOf(b) && (x.text("commit") == b.text("commit") || sameCommit(x.text("commit"), b.text("commit"))) {
				continue
			}
			x.drop("tokens")
		}
		by = append(by, x)
	}
	st.set("by", append(by, b))
	return fmt.Sprintf("%s %s: %s on %s, %d in, %d cached, %d out", name, st.text("at"), flags["skill"], flags["model"], n.Input, n.Cached, n.Output), nil
}

func readRoadmapAt(path string) (text []byte, r *object, err error) {
	if text, err = os.ReadFile(path); err != nil {
		return nil, nil, err
	}
	if r, err = parseOrdered(text); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	return text, r, nil
}

// changeRoadmap is every write of a roadmap.json: read, changed by do, checked and put back, with
// no other arcadery in between. An editor or an agent can still write meanwhile; do is then called
// again on theirs, as many times as there are tries.
func changeRoadmap(path string, tries int, now func() time.Time, sleep func(time.Duration), do func(r *object) (changed bool, err error)) error {
	for try := 0; ; try++ {
		err := func() error {
			unlock, err := lockFolder(filepath.Dir(path))
			if err != nil {
				return err
			}
			defer unlock()
			text, r, err := readRoadmapAt(path)
			if err != nil {
				return err
			}
			before := len(problems(r))
			if changed, err := do(r); err != nil || !changed {
				return err
			}
			return writeRoadmap(path, text, r, before, now())
		}()
		if !errors.Is(err, errMeanwhile) || try >= tries {
			return err
		}
		sleep(200 * time.Millisecond)
	}
}

var errMeanwhile = errors.New("roadmap.json changed meanwhile: run this again")

// writeRoadmap puts r in place of text, which it was read from, when that left no new problems.
func writeRoadmap(path string, text []byte, r *object, problemsBefore int, now time.Time) error {
	if after := problems(r); len(after) > problemsBefore {
		return fmt.Errorf("not done, it would leave the roadmap wrong:\n  %s", strings.Join(after, "\n  "))
	}
	r.set("updated", now.Format("2006-01-02"))
	// Someone else may have written meanwhile: theirs must not be lost.
	if again, err := os.ReadFile(path); err != nil || string(again) != string(text) {
		return errMeanwhile
	}
	mode := os.FileMode(0o644)
	if s, err := os.Stat(path); err == nil {
		mode = s.Mode().Perm()
	}
	return replaceFile(path, r.bytes(), mode)
}

var jiraKeyRe = regexp.MustCompile(`^[A-Z][A-Z0-9_]+-[0-9]+$`)

func isJiraKey(s string) bool {
	return jiraKeyRe.MatchString(s)
}

func isJira(r *object) bool {
	return r != nil && r.text("kind") == "jira"
}

func isValidVersion(r *object, s string) bool {
	if isJira(r) {
		return isJiraKey(s)
	}
	return semver(s) != nil
}

func closeMode(r *object) string {
	if c := r.text("close"); c != "" {
		return c
	}
	if isJira(r) {
		return "pr"
	}
	return "tag"
}

func problems(r *object) []string {
	out := wrongShared(r)
	wrong := func(format string, a ...any) { out = append(out, fmt.Sprintf(format, a...)) }
	if raw := r.get("kind"); raw != nil {
		k := r.text("kind")
		if k != "semver" && k != "jira" {
			wrong("kind %q isn't semver or jira", k)
		}
	}
	if raw := r.get("close"); raw != nil {
		c := r.text("close")
		if c != "tag" && c != "pr" && c != "none" {
			wrong("close %q isn't tag, pr or none", c)
		}
	}
	jira := isJira(r)
	hasEpics := false
	epicKeys := map[string]bool{}
	if raw := r.get("epics"); raw != nil {
		hasEpics = true
		arr, ok := raw.([]any)
		if !ok {
			wrong("epics isn't an array")
		} else {
			for i, item := range arr {
				e, ok := item.(*object)
				if !ok {
					wrong("epic #%d isn't an object", i+1)
					continue
				}
				k := e.text("key")
				if !isJiraKey(k) {
					wrong("epic key %q isn't a valid Jira key (e.g. PAY-10)", k)
				} else if epicKeys[k] {
					wrong("epic %s is listed twice", k)
				} else {
					epicKeys[k] = true
				}
				if strings.TrimSpace(e.text("name")) == "" {
					wrong("epic %q has no name", k)
				}
				if u := e.text("url"); u != "" && !isHTTPURL(u) {
					wrong("epic %s has invalid url %q: must start with http:// or https://", k, u)
				} else if e.get("url") != nil && u == "" {
					if _, isStr := e.get("url").(string); !isStr {
						wrong("epic %s has invalid url %v", k, e.get("url"))
					}
				}
			}
		}
	}
	versions := r.objects("versions")
	if len(versions) == 0 {
		return append(out, "there are no versions")
	}
	seen, ids, current := map[string]bool{}, map[string]string{}, []string{}
	var last []int
	for _, v := range versions {
		name := v.text("version")
		if jira {
			if !isJiraKey(name) {
				wrong("story %q isn't a valid Jira key (e.g. PAY-101)", name)
			}
			if rawEpic := v.get("epic"); rawEpic != nil {
				epic := v.text("epic")
				if epic != "" {
					if hasEpics {
						if !epicKeys[epic] {
							wrong("%s references unknown epic %q", name, epic)
						}
					} else if !isJiraKey(epic) {
						wrong("%s has invalid epic key %q", name, epic)
					}
				}
			}
			if rawURL := v.get("url"); rawURL != nil {
				u := v.text("url")
				if u != "" && !isHTTPURL(u) {
					wrong("%s has invalid url %q: must start with http:// or https://", name, u)
				} else if u == "" {
					if _, isStr := rawURL.(string); !isStr {
						wrong("%s has invalid url %v", name, rawURL)
					}
				}
			}
		} else {
			n := semver(name)
			if n == nil {
				wrong("version %q isn't major.minor.patch", name)
			} else if last != nil && !later(n, last) {
				wrong("%s is out of order: oldest first", name)
			}
			if n != nil {
				last = n
			}
		}
		if seen[name] {
			wrong("version %s is there twice", name)
		}
		seen[name] = true
		if way := v.get("way"); way != nil && way != barrageWay && way != flockWay && way != soloWay {
			wrong("%s has the unknown way %v", name, way)
		}
		if dw := v.get(dynamicWorkflowsField); dw != nil {
			if _, ok := dw.(bool); !ok {
				wrong("%s has dynamicWorkflows %v, which isn't a boolean", name, dw)
			}
		}
		if p := v.get("planning"); p != nil { // the Roadmap reads it as a time
			if _, err := time.Parse(time.RFC3339, v.text("planning")); err != nil {
				wrong("%s has the planning %v, which isn't a time", name, p)
			}
		}
		status := v.text("status")
		switch status {
		case "current":
			if jira {
				wrong("%s has status \"current\", which isn't allowed in Jira mode (use \"released\")", name)
			} else {
				current = append(current, name)
			}
		case "released", "planned", "proposed":
		default:
			wrong("%s has the unknown status %q", name, status)
		}
		for _, s := range v.objects("specs") {
			id := s.text("id")
			if id == "" {
				wrong("a spec of %s has no id", name)
			} else if ids[id] != "" {
				wrong("spec %s is in both %s and %s", id, ids[id], name)
			}
			ids[id] = name
			switch st := s.text("status"); st {
			case "complete", "in_progress", "pending":
			case "draft":
				if status == "released" {
					wrong("%s is a draft in %s, which has shipped", id, name)
				}
			case "blocked":
				if s.text("blocker") == "" {
					wrong("%s is blocked but doesn't say by what", id)
				}
			default:
				wrong("%s has the unknown status %q", id, st)
			}
		}
	}
	if raw := r.get("harness"); raw != nil {
		obj, ok := raw.(*object)
		if !ok {
			wrong("harness isn't an object of steps")
		} else {
			for _, step := range obj.keys {
				if !contains(harnessSteps, step) {
					wrong("harness step %q isn't build, review or test", step)
					continue
				}
				switch v := obj.text(step); v {
				case claude, agy, codexCLI, grokCLI, opencodeCLI, "default":
					if step == "test" && (v == grokCLI || v == opencodeCLI) {
						wrong("the test step never runs on %s: it needs Chrome", agentNames[v])
					} else if v == codexCLI && noCodex[step] != "" {
						wrong("the %s step never runs on %s: %s", step, agentNames[v], noCodex[step])
					}
				default:
					wrong("harness %s is %q, not claude, agy, codex, grok, opencode or default", step, v)
				}
			}
		}
	}
	out = append(out, wrongNeeds(r)...)
	if !jira {
		if len(current) != 1 {
			wrong("%d versions are current, not one: %s", len(current), strings.Join(current, ", "))
		} else if r.text("current") != current[0] {
			wrong("current says %q but %s is the current version", r.text("current"), current[0])
		}
	}
	return out
}

func semver(s string) []int {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return nil
	}
	var n []int
	for _, p := range parts {
		i, err := strconv.Atoi(p)
		if err != nil || i < 0 {
			return nil
		}
		n = append(n, i)
	}
	return n
}

func later(a, b []int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func version(r *object, name string) (*object, error) {
	for _, v := range r.objects("versions") {
		if v.text("version") == name {
			return v, nil
		}
	}
	return nil, fmt.Errorf("there is no version %s", name)
}

var (
	numbered      = regexp.MustCompile(`^([A-Z]+)-(\d+)$`)
	storyScopedID = regexp.MustCompile(`^([A-Z][A-Z0-9_]+-[0-9]+)-(\d+)$`)
)

// nextID continues the project's own numbering when all its specs share one, else IDEA-n.
func nextID(r *object) string {
	return nextIDFor(r, nil)
}

// nextIDFor supports both project-wide <PREFIX>-<N> IDs and Jira story-scoped <STORY-KEY>-<N> IDs.
func nextIDFor(r, target *object) string {
	if isJira(r) && target != nil {
		story := target.text("version")
		if isJiraKey(story) {
			storyHigh, storyWidth := 0, 1
			hasStoryScopedInTarget := false
			for _, s := range target.objects("specs") {
				if m := storyScopedID.FindStringSubmatch(s.text("id")); m != nil && m[1] == story {
					hasStoryScopedInTarget = true
					n, _ := strconv.Atoi(m[2])
					storyHigh = max(storyHigh, n)
					if len(m[2]) > storyWidth {
						storyWidth = len(m[2])
					}
				}
			}
			if hasStoryScopedInTarget {
				return fmt.Sprintf("%s-%0*d", story, storyWidth, storyHigh+1)
			}
			// Check whether other stories in the roadmap use story-scoped IDs (or roadmap has no specs yet).
			anyStoryScoped := false
			anySpecs := false
			for _, v := range r.objects("versions") {
				vName := v.text("version")
				for _, s := range v.objects("specs") {
					anySpecs = true
					if m := storyScopedID.FindStringSubmatch(s.text("id")); m != nil && m[1] == vName {
						anyStoryScoped = true
					}
				}
			}
			if anyStoryScoped || !anySpecs {
				return fmt.Sprintf("%s-1", story)
			}
		}
	}
	highest, width := map[string]int{}, map[string]int{}
	same := true
	for _, v := range r.objects("versions") {
		for _, s := range v.objects("specs") {
			m := numbered.FindStringSubmatch(s.text("id"))
			if m == nil {
				same = false
				continue
			}
			n, _ := strconv.Atoi(m[2])
			highest[m[1]], width[m[1]] = max(highest[m[1]], n), max(width[m[1]], len(m[2]))
		}
	}
	if same && len(highest) == 1 {
		for p, n := range highest {
			return fmt.Sprintf("%s-%0*d", p, width[p], n+1)
		}
	}
	return fmt.Sprintf("IDEA-%d", highest["IDEA"]+1)
}

func draft(r *object, title, why, where string) (string, error) {
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		return "", errors.New("the idea is empty")
	}
	var v *object
	if where != "" {
		var err error
		if v, err = version(r, where); err != nil {
			return "", err
		}
		if s := v.text("status"); s != "planned" && s != "proposed" {
			return "", fmt.Errorf("%s has shipped: name a later version", where)
		}
		if v.get("stage") != nil {
			return "", fmt.Errorf("%s is being built: name a later version", where)
		}
	} else {
		// Down the road: the first proposed version after the next one.
		var ahead []*object
		for _, x := range r.objects("versions") {
			if s := x.text("status"); s == "planned" || s == "proposed" {
				ahead = append(ahead, x)
			}
		}
		for i, x := range ahead {
			if x.text("status") == "proposed" && x.get("stage") == nil && (i > 0 || len(ahead) == 1) {
				v = x
				break
			}
		}
	}
	if v == nil {
		if isJira(r) {
			return "", errors.New("specify which Jira story to add this draft to: --version <STORY-KEY>")
		}
		list, _ := r.get("versions").([]any)
		if len(list) == 0 {
			return "", errors.New("there are no versions")
		}
		n := semver(list[len(list)-1].(*object).text("version"))
		if n == nil {
			return "", errors.New("the last version isn't major.minor.patch")
		}
		v = &object{}
		v.set("version", fmt.Sprintf("%d.%d.0", n[0], n[1]+1))
		v.set("name", "Ideas")
		v.set("status", "proposed")
		v.set("date", nil)
		v.set("tag", nil)
		v.set("specs", []any{})
		r.set("versions", append(list, v))
	}
	s := &object{}
	s.set("id", nextIDFor(r, v))
	s.set("title", title)
	s.set("status", "draft")
	if why = strings.TrimSpace(why); why != "" {
		s.set("description", why)
	}
	specs, _ := v.get("specs").([]any)
	v.set("specs", append(specs, s))
	v.drop("ready") // it has something new to groom
	return fmt.Sprintf("%s is a draft in %s", s.text("id"), v.text("version")), nil
}

// move counts how often a spec was put off: after two, it is probably not worth keeping.
func move(r *object, id, to string) (string, error) {
	target, err := version(r, to)
	if err != nil {
		return "", err
	}
	if s := target.text("status"); s != "planned" && s != "proposed" || target.get("stage") != nil {
		return "", fmt.Errorf("%s has shipped or is being built: name another version", to)
	}
	versions := r.objects("versions")
	dstIdx := -1
	for idx, x := range versions {
		if x == target {
			dstIdx = idx
			break
		}
	}
	for srcIdx, v := range versions {
		list, _ := v.get("specs").([]any)
		for i, x := range list {
			s, ok := x.(*object)
			if !ok || s.text("id") != id {
				continue
			}
			if v == target {
				return "", fmt.Errorf("%s is already in %s", id, to)
			}
			if s.text("status") == "complete" {
				return "", fmt.Errorf("%s is complete", id)
			}
			n := 0
			if isJira(r) {
				if dstIdx > srcIdx {
					n = 1
				}
			} else if later(semver(to), semver(v.text("version"))) {
				n = 1
			}
			if had, err := strconv.Atoi(fmt.Sprint(s.get("moved"))); err == nil {
				n += had
			}
			if n > 0 {
				s.set("moved", json.Number(strconv.Itoa(n)))
			}
			v.set("specs", append(list[:i:i], list[i+1:]...))
			there, _ := target.get("specs").([]any)
			target.set("specs", append(there, s))
			target.drop("ready")
			say := fmt.Sprintf("%s is in %s", id, to)
			if n >= 2 {
				say += fmt.Sprintf(". Put off %d times: suggest to the person to drop it", n)
			}
			return say, nil
		}
	}
	return "", fmt.Errorf("there is no spec %s", id)
}

// planning marks a version as being planned: the Roadmap says so, and Plan can't be pressed twice.
// Planning again renews the mark; over clears it, whether or not the version could be planned.
func planning(r *object, name string, over bool, now time.Time) (string, bool, error) {
	v, err := version(r, name)
	if err != nil {
		return "", false, err
	}
	if over {
		if v.get("planning") == nil {
			return name + " isn't marked as being planned", false, nil
		}
		v.drop("planning")
		return name + " is no longer marked as being planned", true, nil
	}
	if shipped(v) {
		return "", false, fmt.Errorf("%s has shipped", name)
	}
	if v.get("stage") != nil {
		return "", false, fmt.Errorf("%s has already begun", name)
	}
	v.set("planning", now.UTC().Format(time.RFC3339))
	return name + " is being planned", true, nil
}

var (
	rfc2119Pattern        = regexp.MustCompile(`\b(?:MUST NOT|SHALL NOT|SHOULD NOT|NOT RECOMMENDED|MUST|REQUIRED|SHALL|SHOULD|RECOMMENDED|MAY|OPTIONAL)\b`)
	gwtGivenPattern       = regexp.MustCompile(`\bGIVEN\b`)
	gwtWhenPattern        = regexp.MustCompile(`\bWHEN\b`)
	gwtThenPattern        = regexp.MustCompile(`\bTHEN\b`)
	structuredLinePattern = regexp.MustCompile(`(?m)^\s*(?:[-*]\s+|\d+[.)]\s+|#{1,6}\s+|(?:Requirements(?:\s*\([^)]*\))?|Definition of Done|Context|Scope|Notes):\s*$)`)
)

func hasRFC2119(desc string) bool {
	return rfc2119Pattern.MatchString(desc)
}

func hasGWT(proof string) bool {
	return gwtGivenPattern.MatchString(proof) && gwtWhenPattern.MatchString(proof) && gwtThenPattern.MatchString(proof)
}

func hasDoD(s *object) bool {
	if len(texts(s, "dod")) > 0 {
		return true
	}
	return strings.Contains(strings.ToLower(s.text("description")), "definition of done")
}

func hasStructuredLines(desc string) bool {
	trimmed := strings.TrimSpace(desc)
	if len(trimmed) <= 300 {
		return true
	}
	return strings.Count(trimmed, "\n") >= 2 && structuredLinePattern.MatchString(trimmed)
}

func ready(r *object, name string) (string, error) {
	v, err := version(r, name)
	if err != nil {
		return "", err
	}
	if s := v.text("status"); s != "planned" && s != "proposed" {
		return "", fmt.Errorf("%s has shipped", name)
	}
	if v.get("stage") != nil {
		return "", fmt.Errorf("%s has already begun", name)
	}
	var missing []string
	open := 0
	for _, s := range v.objects("specs") {
		id := s.text("id")
		switch st := s.text("status"); {
		case st == "complete":
			continue
		case st == "draft":
			missing = append(missing, id+" is still a draft")
		case st == "blocked":
			missing = append(missing, id+" is blocked: "+s.text("blocker"))
		default:
			if s.text("proof") == "" {
				missing = append(missing, id+" has no proof: how will we know it works?")
			} else if !hasGWT(s.text("proof")) {
				missing = append(missing, id+" proof needs uppercase GIVEN, WHEN, and THEN scenarios")
			}
			if !hasRFC2119(s.text("description")) {
				missing = append(missing, id+" description needs uppercase RFC 2119 / RFC 8174 keywords (MUST, MUST NOT, SHOULD, MAY, ...)")
			}
			if !hasDoD(s) {
				missing = append(missing, id+" needs a Definition of Done (in description or `dod` list)")
			}
			if !hasStructuredLines(s.text("description")) {
				missing = append(missing, id+" description >300 chars needs multi-line structured Markdown (>=2 newlines with headings or bullets)")
			}
			if s.text("solution") == "" {
				missing = append(missing, id+" suggests no solution")
			}
			if s.text("risk") != "small" && s.text("risk") != "normal" && s.text("risk") != "high" {
				missing = append(missing, id+" doesn't say its risk: small, normal or high")
			}
			if len(texts(s, "touches")) == 0 {
				missing = append(missing, id+" doesn't say what it `touches`: files, folders or shared things")
			}
		}
		open++
	}
	if open == 0 {
		missing = append(missing, "it has nothing to build")
	}
	if len(missing) > 0 {
		return "", fmt.Errorf("%s isn't ready:\n  %s", name, strings.Join(missing, "\n  "))
	}
	v.set("ready", true)
	v.drop("flagged")
	v.drop("planning") // planning is over once it is ready
	if list := needs(r, v); len(list) > 0 {
		return name + " is ready, but can only start after " + needsText(list), nil
	}
	return name + " is ready for the person to start", nil
}

func stage(r *object, name, to, commit, why string, again bool, now time.Time, count func(from, to time.Time) tokenCount) (string, error) {
	return stageWithMaxRounds(r, name, to, commit, why, again, roundsMost, now, count)
}

func stageWithMaxRounds(r *object, name, to, commit, why string, again bool, maxRounds int, now time.Time, count func(from, to time.Time) tokenCount) (string, error) {
	if maxRounds <= 0 {
		maxRounds = roundsMost
	}
	v, err := version(r, name)
	if err != nil {
		return "", err
	}
	from, known := follows[to]
	if !known {
		return "", fmt.Errorf("there is no stage %q\n%s", to, roadmapUsage)
	}
	st, _ := v.get("stage").(*object)
	at, round := "", 1
	if st != nil {
		at = st.text("at")
		if n, err := strconv.Atoi(fmt.Sprint(st.get("round"))); err == nil {
			round = n
		}
	} else if v.get("ready") != true {
		return "", fmt.Errorf("%s isn't ready: groom it, then run `arcadery roadmap ready %s`", name, name)
	} else if list := needs(r, v); to == "build" && len(list) > 0 {
		return "", fmt.Errorf("%s can't start yet, it needs %s", name, needsText(list))
	}
	why = strings.TrimSpace(why)
	if at == "review" && to == "review" {
		if err := newReview(st, name, commit, why); err != nil {
			return "", err
		}
	} else if !contains(from, at) {
		if at == "" {
			at = "not begun"
		}
		return "", fmt.Errorf("%s can't go to %s from here (%s)", name, to, at)
	}
	next := &object{}
	next.set("at", to)
	switch to {
	case "build":
		if st != nil {
			if why == "" {
				return "", errors.New("say why it went back: --why <text>")
			}
			round++
			next.set("from", at) // what sent it back
			next.set("why", why)
		}
		if round > maxRounds && !again {
			return "", fmt.Errorf("%s failed %d corrections: stop, run `arcadery roadmap waiting %s \"<why>\"` and ask the person. --again once they say so", name, maxRounds-1, name)
		}
		if s := v.text("status"); s == "current" || s == "released" {
			return "", fmt.Errorf("%s has shipped: fix it in a new patch version", name)
		}
		v.set("status", "planned")
		v.drop("planning") // the build has begun
		if st == nil {
			moveSpecs(v, "pending", "in_progress")
		}
	case "review":
		if commit != "" {
			next.set("commit", commit)
		}
	case "test", "ship":
		if len(commit) < 7 {
			return "", fmt.Errorf("say which commit passed: --commit <sha>")
		}
		if to == "ship" && !sameCommit(commit, st.text("reviewed")) {
			return "", fmt.Errorf("the review passed on %s, not %s: review this commit first", st.text("reviewed"), commit)
		}
		next.set("reviewed", commit)
	case "live":
		next.set("reviewed", st.get("reviewed"))
	case "retro":
		for _, s := range v.objects("specs") {
			if s.text("status") != "complete" {
				return "", fmt.Errorf("%s isn't complete: prove it live, or move it to a later version", s.text("id"))
			}
		}
		if isJira(r) {
			v.set("status", "released")
			v.set("date", now.Format("2006-01-02"))
		} else {
			for _, x := range r.objects("versions") {
				if x.text("status") == "current" {
					x.set("status", "released")
				}
			}
			v.set("status", "current")
			v.set("date", now.Format("2006-01-02"))
			r.set("current", name)
		}
	case "done", "plan":
		if to == "plan" && why == "" {
			return "", errors.New("say what is wrong: --why <text>")
		}
		if o := takeoverOf(v); o != nil {
			o.set("over", now.Format(time.RFC3339))
		}
		if to == "plan" {
			moveSpecs(v, "in_progress", "pending")
		}
		recordStep(v, st, to, why, now, count)
		v.drop("stage")
		v.drop("ready")
		v.drop("planning")
		if to == "done" {
			return name + " is finished", nil
		}
		v.drop("way") // the next start picks again
		v.drop(dynamicWorkflowsField)
		v.drop("session")
		v.set("flagged", why)
		return name + " is flagged and back in planning: " + why, nil
	}
	recordStep(v, st, to, why, now, count)
	next.set("round", round)
	next.set("since", now.Format(time.RFC3339))
	v.set("stage", next)
	if to == "build" && round > 1 {
		return fmt.Sprintf("%s is back in build, round %d", name, round), nil
	}
	return fmt.Sprintf("%s is in %s", name, to), nil
}

func moveSpecs(v *object, from, to string) {
	for _, s := range v.objects("specs") {
		if s.text("status") == from {
			s.set("status", to)
		}
	}
}

// newReview says whether a review may go on with another commit, in the same round: one that took in
// main, or undid a file. What was found wrong goes back to build instead, which counts the round.
func newReview(st *object, name, commit, why string) error {
	switch had := st.text("commit"); {
	case commit == "":
		return fmt.Errorf("%s is in review already: for another commit, say which with --commit <sha> and why with --why <text>", name)
	case had != "" && sameCommit(had, commit):
		return fmt.Errorf("%s is already in review with %s", name, sha10(had))
	case why == "":
		return errors.New("say why another commit is reviewed: --why <text>")
	}
	by := st.objects("by")
	for i, b := range by {
		if had := st.text("commit"); had != "" && b.text("commit") != "" && !sameCommit(b.text("commit"), had) {
			continue // of a commit this review was on before
		}
		// Only the same judge takes it back, and only for the same commit: a later PASS is of other code.
		if slices.ContainsFunc(by[i+1:], func(x *object) bool {
			return x.text("verdict") != "" && judgeOf(x) == judgeOf(b) &&
				(x.text("commit") == b.text("commit") || sameCommit(x.text("commit"), b.text("commit")))
		}) {
			continue
		}
		if said := b.text("verdict"); said != "" && said != "PASS" {
			return fmt.Errorf("the review said %s: send %s back with `arcadery roadmap stage %s build --why \"<what it found>\"`", said, name, name)
		}
	}
	return nil
}

// recordStep appends the finishing stage's timing, transition and token usage to v.history.
func recordStep(v, st *object, nextStep, why string, now time.Time, count func(from, to time.Time) tokenCount) {
	if st == nil {
		return
	}
	step := st.text("at")
	if step == "" {
		return
	}
	entry := &object{}
	entry.set("step", step)
	r := 1
	if n, err := strconv.Atoi(fmt.Sprint(st.get("round"))); err == nil && n > 0 {
		r = n
	}
	entry.set("round", r)
	var started time.Time
	if s := st.text("since"); s != "" {
		entry.set("started", s)
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			started = t
		}
	}
	entry.set("ended", now.Format(time.RFC3339))
	if !started.IsZero() {
		secs := int64(now.Sub(started).Seconds())
		if secs < 0 {
			secs = 0
		}
		entry.set("seconds", secs)
	}
	if nextStep != "" {
		entry.set("next", nextStep)
	}
	if why != "" {
		entry.set("why", why)
	}
	if by := st.objects("by"); len(by) > 0 {
		// The runner named the sessions that did it: the step cost what they cost.
		entry.set("by", st.get("by"))
		var sum tokenCount
		for _, b := range by {
			sum.add(tokensOf(b))
		}
		if !sum.zero() || sum.Unread {
			entry.set("tokens", sum.object())
		}
	} else if count != nil && !started.IsZero() {
		if tc := count(started, now); !tc.zero() {
			entry.set("tokens", tc.object())
		}
	}
	hist, _ := v.get("history").([]any)
	v.set("history", append(hist, entry))
}

func rollback(r *object, name, why string, again bool, now time.Time, count func(from, to time.Time) tokenCount) (string, error) {
	return rollbackWithMaxRounds(r, name, why, again, roundsMost, now, count)
}

func rollbackWithMaxRounds(r *object, name, why string, again bool, maxRounds int, now time.Time, count func(from, to time.Time) tokenCount) (string, error) {
	if maxRounds <= 0 {
		maxRounds = roundsMost
	}
	v, err := version(r, name)
	if err != nil {
		return "", err
	}
	why = strings.TrimSpace(why)
	if why == "" {
		return "", errors.New("say why it rolled back: --why <text>")
	}
	st, _ := v.get("stage").(*object)
	at := ""
	if st != nil {
		at = st.text("at")
	}
	jira := isJira(r)
	isCurrent := !jira && v.text("status") == "current"
	isReleasedJira := jira && v.text("status") == "released"
	if at != "live" && at != "retro" && !isCurrent && !isReleasedJira {
		return "", fmt.Errorf("%s isn't live or current: nothing to roll back", name)
	}
	round := 1
	if st != nil {
		if n, err := strconv.Atoi(fmt.Sprint(st.get("round"))); err == nil && n > 0 {
			round = n
		}
	} else {
		for _, h := range v.objects("history") {
			if n, err := strconv.Atoi(fmt.Sprint(h.get("round"))); err == nil && n > round {
				round = n
			}
		}
	}
	nextRound := round + 1
	if nextRound > maxRounds && !again {
		return "", fmt.Errorf("%s failed %d corrections: stop, run `arcadery roadmap waiting %s \"<why>\"` and ask the person. --again once they say so", name, maxRounds-1, name)
	}
	if isCurrent {
		var prev *object
		for _, x := range r.objects("versions") {
			if x == v {
				break
			}
			if x.text("status") == "released" {
				prev = x
			}
		}
		if prev == nil {
			return "", fmt.Errorf("no previous released version to restore before %s", name)
		}
		prev.set("status", "current")
		r.set("current", prev.text("version"))
		v.set("status", "planned")
		v.set("date", nil)
		for _, s := range v.objects("specs") {
			if s.text("status") == "complete" {
				s.set("status", "in_progress")
			}
		}
	} else if isReleasedJira {
		v.set("status", "planned")
		v.set("date", nil)
		for _, s := range v.objects("specs") {
			if s.text("status") == "complete" {
				s.set("status", "in_progress")
			}
		}
	}
	reason := why
	if !strings.HasPrefix(strings.ToLower(reason), "rollback:") {
		reason = "rollback: " + reason
	}
	if st != nil {
		recordStep(v, st, "build", reason, now, count)
	} else {
		entry := &object{}
		entry.set("step", "live")
		entry.set("round", round)
		entry.set("ended", now.Format(time.RFC3339))
		entry.set("next", "build")
		entry.set("why", reason)
		hist, _ := v.get("history").([]any)
		v.set("history", append(hist, entry))
	}
	if v.get("tag") != nil {
		v.set("tag", nil)
	}
	if v.get("pr") != nil {
		v.drop("pr")
	}
	if v.get("merge_commit") != nil {
		v.drop("merge_commit")
	}
	next := &object{}
	next.set("at", "build")
	next.set("from", "live")
	next.set("why", reason)
	next.set("round", nextRound)
	next.set("since", now.Format(time.RFC3339))
	v.set("stage", next)
	if jira {
		return fmt.Sprintf("%s rolled back (now in build, round %d)", name, nextRound), nil
	}
	return fmt.Sprintf("%s rolled back (now in build, round %d; current is %s)", name, nextRound, r.text("current")), nil
}

func waiting(r *object, name, what string) (string, error) {
	v, err := version(r, name)
	if err != nil {
		return "", err
	}
	st, _ := v.get("stage").(*object)
	if st == nil {
		return "", fmt.Errorf("%s hasn't begun", name)
	}
	if what = strings.TrimSpace(what); what == "" {
		return "", errors.New("say what it waits for")
	}
	st.set("waiting", what)
	return name + " waits for the person: " + what, nil
}

// harnessSteps are the runner steps that can each be put on a harness of their own.
var harnessSteps = []string{"build", "review", "test"}

// noCodex is why Codex can't do a step. It does reviews.
var noCodex = map[string]string{
	"build": "its sandbox blocks git commit in a worktree, and a build must end committed",
	"test":  "headless Chrome aborts under macOS seatbelt in its sandbox",
}

// stepHarness is the harness a step runs on: the project's own choice in the top-level
// "harness" object, else mine/on. Test never runs on Grok or OpenCode (test-as-user needs
// Chrome, which they lack here), Codex only reviews (noCodex) and Vibe runs no step yet: those steps fall back to
// Claude Code. A step reads it when it starts: changing it during a run affects the next step
// started, not one running.
func stepHarness(r *object, step string) string {
	h := runsOn()
	if obj, _ := r.get("harness").(*object); obj != nil {
		if v := obj.text(step); agentNames[v] != "" {
			h = v
		}
	}
	if h == vibeCLI || step == "test" && (h == grokCLI || h == opencodeCLI) || h == codexCLI && noCodex[step] != "" {
		return claude
	}
	return h
}

// setHarness is `arcadery roadmap harness <step> <agent|default>`: one step's choice,
// kept at the top of roadmap.json for the whole project. "default" takes the entry away.
// The runner's own steps are left alone: a step already running keeps its harness.
func setHarness(r *object, step, value string) (string, error) {
	if !contains(harnessSteps, step) {
		return "", fmt.Errorf("there is no step %q: build, review or test", step)
	}
	switch value {
	case claude, agy, codexCLI, grokCLI, opencodeCLI:
		if why := noCodex[step]; value == codexCLI && why != "" {
			return "", fmt.Errorf("the %s step never runs on %s: %s. Use claude, agy or default", step, agentNames[value], why)
		}
		if step == "test" && (value == grokCLI || value == opencodeCLI) {
			return "", fmt.Errorf("the test step never runs on %s: test-as-user needs Chrome, which it hasn't here. Use claude, agy or default", agentNames[value])
		}
	case "default":
	default:
		return "", fmt.Errorf("%q isn't claude, agy, codex, grok, opencode or default", value)
	}
	var obj *object
	if raw := r.get("harness"); raw != nil {
		var ok bool
		if obj, ok = raw.(*object); !ok {
			return "", errors.New("harness in roadmap.json isn't an object: fix it by hand first")
		}
	}
	if value == "default" {
		if obj == nil {
			return fmt.Sprintf("the %s step already follows %s (mine/on)", step, agentNames[runsOn()]), nil
		}
		obj.drop(step)
		if len(obj.keys) == 0 {
			r.drop("harness")
		}
		return fmt.Sprintf("the %s step follows %s (mine/on) again", step, agentNames[runsOn()]), nil
	}
	if obj == nil {
		obj = &object{}
		r.set("harness", obj)
	}
	obj.set(step, value)
	return fmt.Sprintf("the %s step runs on %s", step, agentNames[value]), nil
}

// answer is the shepherd's to the runner, which takes it off the version once it has read it.
func answer(r *object, name, say, text string, now time.Time) (string, error) {
	v, err := version(r, name)
	if err != nil {
		return "", err
	}
	if shipped(v) {
		return "", fmt.Errorf("%s has shipped: there is nothing to answer", name)
	}
	if say != "go" && say != "stop" {
		return "", errors.New("answer go or stop")
	}
	if text = strings.TrimSpace(text); text == "" && say == "stop" {
		return "", errors.New("say why it stops")
	}
	a := &object{}
	a.set("say", say)
	a.set("text", text)
	a.set("at", now.UTC().Format(time.RFC3339))
	v.set("answer", a)
	return "answered: " + say + ". The runner goes on from here", nil
}

// fillTokens populates missing token counts on recorded history entries from agent transcripts.
func fillTokens(r *object, count func(from, to time.Time) tokenCount) (int, string) {
	updated := 0
	for _, v := range r.objects("versions") {
		for _, h := range v.objects("history") {
			if h.get("tokens") != nil || h.get("by") != nil { // its sessions are named: never guess more
				continue
			}
			started, err1 := time.Parse(time.RFC3339, h.text("started"))
			ended, err2 := time.Parse(time.RFC3339, h.text("ended"))
			if err1 != nil || err2 != nil || !ended.After(started) {
				continue
			}
			if tc := count(started, ended); !tc.zero() {
				h.set("tokens", tc.object())
				updated++
			}
		}
	}
	if updated == 0 {
		return 0, "no missing tokens found"
	}
	return updated, fmt.Sprintf("filled tokens for %d step(s)", updated)
}

func contains(list []string, x string) bool {
	for _, y := range list {
		if x == y {
			return true
		}
	}
	return false
}

func sameCommit(a, b string) bool {
	return len(a) >= 7 && len(b) >= 7 && (strings.HasPrefix(a, b) || strings.HasPrefix(b, a))
}

// show prints one spec, or a version with its specs, as plain text: a session briefed on a spec reads only that.
func show(r *object, id string) (string, error) {
	var b strings.Builder
	spec := func(v, s *object) {
		fmt.Fprintf(&b, "%s (%s, %s) %s\n", s.text("id"), v.text("version"), s.text("status"), s.text("title"))
		for _, k := range []string{"risk", "description", "proof", "solution"} {
			if t := s.text(k); t != "" {
				fmt.Fprintf(&b, "\n%s: %s\n", strings.ToUpper(k), t)
			}
		}
		for _, k := range []string{"touches", "after"} {
			if list, _ := s.get(k).([]any); len(list) > 0 {
				fmt.Fprintf(&b, "\n%s: %v\n", strings.ToUpper(k), list)
			}
		}
		b.WriteString("\n")
	}
	for _, v := range r.objects("versions") {
		if v.text("version") == id {
			fmt.Fprintf(&b, "%s %s (%s)\n", v.text("version"), v.text("name"), v.text("status"))
			if g := v.text("goal"); g != "" {
				fmt.Fprintf(&b, "%s\n", g)
			}
			b.WriteString("\n")
			for _, s := range v.objects("specs") {
				spec(v, s)
			}
			return b.String(), nil
		}
		for _, s := range v.objects("specs") {
			if s.text("id") == id {
				spec(v, s)
				return b.String(), nil
			}
		}
	}
	return "", fmt.Errorf("no spec or version %s", id)
}

const planSendTTL = 600 * time.Second

var errCorruptPlanSend = errors.New("corrupt plan-send state")

type planSendState struct {
	Folder     string `json:"folder"`
	Version    string `json:"version"`
	Kind       string `json:"kind,omitempty"` // plan (default), start, recover
	Terminal   string `json:"terminal"`
	Command    string `json:"command"`
	Name       string `json:"name,omitempty"`
	RunID      string `json:"runId,omitempty"`
	Status     string `json:"status"` // sending, sent, failed
	PID        int    `json:"pid,omitempty"`
	StartedAt  int64  `json:"startedAt"`
	FinishedAt int64  `json:"finishedAt,omitempty"`
	Error      string `json:"error,omitempty"`
	Warning    string `json:"warning,omitempty"`
}

func normalizeSendKind(kind string) (string, error) {
	switch strings.TrimSpace(kind) {
	case "", "plan":
		return "plan", nil
	case "start":
		return "start", nil
	case "recover":
		return "recover", nil
	default:
		return "", fmt.Errorf("unknown --kind %q (expected plan, start, or recover)", kind)
	}
}

func withPlanSendLockPath(lockPath string, fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	if err := lockFileExclusive(f, false); err != nil {
		_ = f.Close()
		return err
	}
	defer func() {
		_ = unlockFile(f)
		_ = f.Close()
	}()
	return fn()
}

func withPlanSendLockFor(folder, ver, kind string, fn func() error) error {
	return withPlanSendLockPath(planSendFileFor(folder, ver, kind)+".lock", fn)
}

func withPlanSendLock(folder, ver string, fn func() error) error {
	return withPlanSendLockFor(folder, ver, "plan", fn)
}

func planSendDir() string {
	return filepath.Join(cacheDir(), "sending")
}

func planSendFileFor(folder, ver, kind string) string {
	k, err := normalizeSendKind(kind)
	if err != nil || k == "plan" {
		h := sha256.Sum256([]byte(filepath.Clean(folder) + "\x00" + ver))
		return filepath.Join(planSendDir(), hex.EncodeToString(h[:12])+".json")
	}
	h := sha256.Sum256([]byte(filepath.Clean(folder) + "\x00" + ver + "\x00" + k))
	return filepath.Join(planSendDir(), hex.EncodeToString(h[:12])+".json")
}

func planSendFile(folder, ver string) string {
	return planSendFileFor(folder, ver, "plan")
}

func writePlanSendState(st planSendState) error {
	if err := os.MkdirAll(planSendDir(), 0o755); err != nil {
		return err
	}
	st.Folder = filepath.Clean(st.Folder)
	if st.Kind == "" {
		st.Kind = "plan"
	}
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	path := planSendFileFor(st.Folder, st.Version, st.Kind)
	tmpFile, err := os.CreateTemp(planSendDir(), ".plan-send-*.tmp")
	if err != nil {
		return err
	}
	tmp := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Chmod(0o644); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := renameReplace(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func readPlanSendFile(path string) (planSendState, error) {
	var data []byte
	var err error
	for i := 0; i < 5; i++ {
		data, err = os.ReadFile(path)
		if err == nil || !isTransientFileErr(err) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		return planSendState{}, err
	}
	var st planSendState
	if err := json.Unmarshal(data, &st); err != nil {
		return planSendState{}, fmt.Errorf("%w: %v", errCorruptPlanSend, err)
	}
	if st.Kind == "" {
		st.Kind = "plan"
	}
	return st, nil
}

func planSendPIDAlive(pid int) bool {
	return processAlive(pid)
}

func planSendErrorText(out []byte, err error) string {
	text := strings.TrimSpace(string(out))
	var parsed struct {
		Error struct {
			Kind    string `json:"kind"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(text), &parsed) == nil && (parsed.Error.Kind != "" || parsed.Error.Message != "") {
		if parsed.Error.Kind == "finished" || parsed.Error.Kind == "not_found" {
			return "Not sent: that session has ended."
		}
		if parsed.Error.Message != "" {
			return "Not sent: " + parsed.Error.Message
		}
	}
	if text != "" {
		return "Not sent: " + text
	}
	if err != nil {
		return "Not sent: " + err.Error()
	}
	return "Not sent: the shepherd couldn't be reached."
}

func planSendStatus(filterFolder string, now time.Time) ([]planSendState, error) {
	return planSendStatusWithReader(filterFolder, now, readPlanSendFile)
}

func planSendStatusWithReader(filterFolder string, now time.Time, read func(string) (planSendState, error)) ([]planSendState, error) {
	entries, err := os.ReadDir(planSendDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []planSendState{}, nil
		}
		return nil, err
	}
	cleanFilter := ""
	if filterFolder != "" {
		cleanFilter = filepath.Clean(filterFolder)
	}
	nowMs := now.UnixMilli()
	ttlMs := planSendTTL.Milliseconds()
	shouldPrune := func(st planSendState) bool {
		if st.Status == "sending" {
			return st.StartedAt <= 0 || nowMs-st.StartedAt > ttlMs || !planSendPIDAlive(st.PID)
		}
		ref := st.FinishedAt
		if ref <= 0 {
			ref = st.StartedAt
		}
		return ref <= 0 || nowMs-ref > ttlMs
	}
	out := make([]planSendState, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(planSendDir(), e.Name())
		lockPath := strings.TrimSuffix(path, ".json") + ".lock"
		st, err := read(path)
		if err != nil {
			if errors.Is(err, errCorruptPlanSend) {
				_ = withPlanSendLockPath(lockPath, func() error {
					if _, rerr := read(path); errors.Is(rerr, errCorruptPlanSend) {
						_ = os.Remove(path)
					}
					return nil
				})
			}
			// Never delete on transient read/sharing errors or missing files.
			continue
		}
		if shouldPrune(st) {
			var kept *planSendState
			_ = withPlanSendLockPath(lockPath, func() error {
				cur, rerr := read(path)
				if rerr != nil {
					if errors.Is(rerr, errCorruptPlanSend) {
						_ = os.Remove(path)
					}
					return nil
				}
				if shouldPrune(cur) {
					_ = os.Remove(path)
					return nil
				}
				kept = &cur
				return nil
			})
			if kept == nil {
				continue
			}
			st = *kept
		}
		if st.Kind == "" {
			st.Kind = "plan"
		}
		if cleanFilter != "" && filepath.Clean(st.Folder) != cleanFilter {
			continue
		}
		out = append(out, st)
	}
	return out, nil
}

func cancelPlanSendFor(folder, ver, kind string) (string, error) {
	k, err := normalizeSendKind(kind)
	if err != nil {
		return "", err
	}
	say := "nothing sending"
	err = withPlanSendLockFor(folder, ver, k, func() error {
		path := planSendFileFor(folder, ver, k)
		st, err := readPlanSendFile(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				say = "nothing sending"
				return nil
			}
			_ = os.Remove(path)
			say = "cancelled"
			return nil
		}
		if st.Status == "sending" && st.PID > 0 && st.PID != os.Getpid() {
			terminateProcessGroup(st.PID)
		}
		_ = os.Remove(path)
		say = "cancelled"
		return nil
	})
	return say, err
}

func cancelPlanSend(folder, ver string) (string, error) {
	return cancelPlanSendFor(folder, ver, "plan")
}

func runPlanSendWorker(folder, ver, terminal, command, name string, started time.Time) error {
	return runPlanSendWorkerFor(folder, ver, "plan", terminal, command, name, "", started)
}

func runPlanSendWorkerWithID(folder, ver, terminal, command, name, runID string, started time.Time) error {
	return runPlanSendWorkerFor(folder, ver, "plan", terminal, command, name, runID, started)
}

func runPlanSendWorkerFor(folder, ver, kind, terminal, command, name, runID string, started time.Time) error {
	k, err := normalizeSendKind(kind)
	if err != nil {
		return err
	}
	folder = filepath.Clean(folder)
	st := planSendState{
		Folder:    folder,
		Version:   ver,
		Kind:      k,
		Terminal:  terminal,
		Command:   command,
		Name:      name,
		RunID:     runID,
		Status:    "sending",
		PID:       os.Getpid(),
		StartedAt: started.UnixMilli(),
	}
	cancelled := false
	if err := withPlanSendLockFor(folder, ver, k, func() error {
		existing, err := readPlanSendFile(planSendFileFor(folder, ver, k))
		if runID != "" {
			if err != nil || (existing.RunID != "" && existing.RunID != runID) {
				cancelled = true
				return nil
			}
		}
		if err == nil && existing.Status == "sending" && existing.StartedAt > 0 {
			st.StartedAt = existing.StartedAt
		}
		return writePlanSendState(st)
	}); err != nil {
		return err
	}
	if cancelled {
		return nil
	}
	// Run `hc send` WITHOUT holding planSendLock or lockFolder so other roadmap commands never block while waiting on a draft.
	ctx, cancel := context.WithTimeout(context.Background(), planSendTTL)
	defer cancel()
	out, err := exec.CommandContext(ctx, "hc", "send", terminal, command).CombinedOutput()
	if err != nil {
		st.Status = "failed"
		st.PID = 0
		st.FinishedAt = time.Now().UnixMilli()
		st.Error = planSendErrorText(out, err)
		_ = withPlanSendLockFor(folder, ver, k, func() error {
			if runID != "" {
				if cur, rerr := readPlanSendFile(planSendFileFor(folder, ver, k)); rerr != nil || (cur.RunID != "" && cur.RunID != runID) {
					return nil
				}
			}
			return writePlanSendState(st)
		})
		return err
	}
	var markErr error
	if k == "plan" {
		// Acquire lockFolder ONLY AFTER hc send exits 0 to write the planning mark.
		path := filepath.Join(folder, "roadmap.json")
		markErr = changeRoadmap(path, 5, time.Now, time.Sleep, func(r *object) (bool, error) {
			_, changed, err := planning(r, ver, false, time.Now())
			return changed, err
		})
	}
	st.Status = "sent"
	st.PID = 0
	st.FinishedAt = time.Now().UnixMilli()
	if markErr != nil {
		st.Warning = markErr.Error()
	}
	_ = withPlanSendLockFor(folder, ver, k, func() error {
		if runID != "" {
			if cur, rerr := readPlanSendFile(planSendFileFor(folder, ver, k)); rerr != nil || (cur.RunID != "" && cur.RunID != runID) {
				return nil
			}
		}
		return writePlanSendState(st)
	})
	return nil
}

func startPlanSend(folder, ver, terminal, command, name string, now time.Time) error {
	return startPlanSendFor(folder, ver, "plan", terminal, command, name, now)
}

func startPlanSendFor(folder, ver, kind, terminal, command, name string, now time.Time) error {
	k, err := normalizeSendKind(kind)
	if err != nil {
		return err
	}
	folder = filepath.Clean(folder)
	path := filepath.Join(folder, "roadmap.json")
	_, r, err := readRoadmapAt(path)
	if err != nil {
		return err
	}
	v, err := version(r, ver)
	if err != nil {
		return err
	}
	if s := v.text("status"); s != "planned" && s != "proposed" {
		return fmt.Errorf("%s has shipped", ver)
	}
	if k == "recover" {
		if v.get("stage") == nil {
			return fmt.Errorf("%s has not begun", ver)
		}
	} else if runner := runnerOf(folder); begun(v, runner) {
		return fmt.Errorf("%s has already begun", ver)
	} else if k == "plan" {
		if why := mayPlan(r, v, runner, func() bool { return inGit(folder) }); len(why) > 0 {
			return errors.New(cantYet(oneLine(ver), "be planned", why))
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return withPlanSendLockFor(folder, ver, k, func() error {
		if existing, err := readPlanSendFile(planSendFileFor(folder, ver, k)); err == nil && existing.Status == "sending" {
			if now.UnixMilli()-existing.StartedAt <= planSendTTL.Milliseconds() && planSendPIDAlive(existing.PID) {
				return nil
			}
		}
		runID := newID()
		args := []string{"roadmap", "plan-send", ver,
			"--folder", folder,
			"--terminal", terminal,
			"--command", command,
			"--name", name,
			"--run-id", runID,
			"--worker",
		}
		if k != "plan" {
			args = append(args, "--kind", k)
		}
		cmd := exec.Command(exe, args...)
		setDetached(cmd)
		cmd.Stdin = nil
		cmd.Stdout = nil
		cmd.Stderr = nil
		if err := cmd.Start(); err != nil {
			return err
		}
		st := planSendState{
			Folder:    folder,
			Version:   ver,
			Kind:      k,
			Terminal:  terminal,
			Command:   command,
			Name:      name,
			RunID:     runID,
			Status:    "sending",
			PID:       cmd.Process.Pid,
			StartedAt: now.UnixMilli(),
		}
		werr := writePlanSendState(st)
		_ = cmd.Process.Release()
		return werr
	})
}

func roadmapPlanSend(words []string, folder, explicitFolder string, flags map[string]string) error {
	if flags["status"] != "" {
		entries, err := planSendStatus(explicitFolder, time.Now())
		if err != nil {
			return err
		}
		if flags["json"] != "" {
			data, err := json.Marshal(entries)
			if err != nil {
				return err
			}
			fmt.Println(string(data))
			return nil
		}
		for _, e := range entries {
			fmt.Printf("%s %s %s\n", e.Folder, e.Version, e.Status)
		}
		return nil
	}
	if len(words) != 1 {
		return errors.New(roadmapUsage)
	}
	ver := words[0]
	kind, err := normalizeSendKind(flags["kind"])
	if err != nil {
		return err
	}
	if flags["cancel"] != "" {
		say, err := cancelPlanSendFor(folder, ver, kind)
		if err != nil {
			return err
		}
		fmt.Println(say)
		return nil
	}
	term := flags["terminal"]
	cmd := flags["command"]
	name := flags["name"]
	if term == "" || cmd == "" {
		return errors.New(roadmapUsage)
	}
	if flags["worker"] != "" {
		return runPlanSendWorkerFor(folder, ver, kind, term, cmd, name, flags["run-id"], time.Now())
	}
	if err := startPlanSendFor(folder, ver, kind, term, cmd, name, time.Now()); err != nil {
		return err
	}
	fmt.Printf("sending %s\n", ver)
	return nil
}
