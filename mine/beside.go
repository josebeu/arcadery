package main

import (
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
)

// needs.go compares what two versions say they will change before the second one starts. This is
// what follows: whether a version really kept to that, and has what shipped beside it, each time
// its shepherd records a review, a test or a ship. Only in a git repository, and only while another
// version runs or has shipped beside this one.

// besideCheck is what was found before the roadmap was locked, since git can take a while.
type besideCheck struct {
	commit string // the whole id of the one given, "" when it doesn't matter here
	saw    string // the roadmap it was found with, as far as it matters
}

func stageOnly(v *object) string {
	st, _ := v.get("stage").(*object)
	if st == nil {
		return ""
	}
	return st.text("at")
}

// firstBuilt is when a version's first build began.
func firstBuilt(v *object) (time.Time, bool) {
	for _, h := range v.objects("history") {
		if t, err := time.Parse(time.RFC3339, h.text("started")); err == nil && h.text("step") == "build" {
			return t, true
		}
	}
	if st, _ := v.get("stage").(*object); st != nil && st.text("at") == "build" {
		if t, err := time.Parse(time.RFC3339, st.text("since")); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// shippedBeside lists the versions that went to ship or live since v's first build began, wherever
// they are now: their code may be on main from then on, and going back doesn't take it out.
func shippedBeside(r, v *object) []*object {
	began, ok := firstBuilt(v)
	if !ok {
		return nil
	}
	since := func(step, at string) bool {
		t, err := time.Parse(time.RFC3339, at)
		return err == nil && (step == "ship" || step == "live") && !t.Before(began)
	}
	var out []*object
	for _, x := range r.objects("versions") {
		if x == v {
			continue
		}
		st, _ := x.get("stage").(*object)
		did := st != nil && since(st.text("at"), st.text("since"))
		for _, h := range x.objects("history") {
			did = did || since(h.text("step"), h.text("started"))
		}
		if did {
			out = append(out, x)
		}
	}
	return out
}

// besideState is all of the roadmap that checkBeside goes by.
func besideState(r, v *object, runner string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%q %q", runner, texts(r, "shared_files"))
	if st, _ := v.get("stage").(*object); st != nil {
		fmt.Fprintf(&b, " %q %q", st.text("at"), st.text("commit"))
	}
	shipped := map[*object]bool{}
	for _, x := range shippedBeside(r, v) {
		shipped[x] = true
	}
	for _, x := range r.objects("versions") {
		fmt.Fprintf(&b, "\n%q %q %v", x.text("version"), underWay(x, runner), shipped[x])
		if x == v || underWay(x, runner) != "" {
			for _, s := range x.objects("specs") {
				fmt.Fprintf(&b, " %q %q", s.text("id"), s.get("touches"))
			}
		}
	}
	return b.String()
}

// checkBeside refuses a review, test or ship recorded by hand that would let two versions built side
// by side run over each other. It changes nothing but the project's copy of the remote's main.
func checkBeside(folder string, r *object, name, to, commit, runner string) (besideCheck, error) {
	var c besideCheck
	if to != "review" && to != "test" && to != "ship" {
		return c, nil
	}
	v, err := version(r, name)
	if err != nil {
		return c, err
	}
	if !contains(follows[to], stageOnly(v)) {
		return c, nil // refused for that
	}
	c.saw = besideState(r, v, runner)
	if to == "review" && commit != "" {
		if c.commit, err = fullCommit(folder, commit); err != nil {
			return c, err
		}
	}
	if st, _ := v.get("stage").(*object); to == "test" && st.text("at") == "review" && st.text("commit") != "" {
		if commit == "" {
			return c, fmt.Errorf("say which commit passed its review: `arcadery roadmap stage %s test --commit %s`", name, sha10(st.text("commit")))
		}
		if c.commit, err = fullCommit(folder, commit); err != nil {
			return c, err
		}
		if asked := st.text("commit"); !sameCommit(c.commit, asked) { // an older one can be short
			return c, fmt.Errorf("%s is in review with %s, not %s: give that one, or review the new one with `arcadery roadmap stage %s review --commit <sha> --why \"<why>\"`", name, sha10(asked), sha10(c.commit), name)
		}
	}
	beside, shipped := runningBeside(r, v, runner), shippedBeside(r, v)
	if len(beside) == 0 && len(shipped) == 0 {
		return c, nil
	}
	top, inGit, err := gitTop(folder)
	if err != nil || !inGit {
		return c, err
	}
	if to == "ship" {
		if err := shipsNext(r, v, beside, runner); err != nil {
			return c, err
		}
	}
	if commit == "" {
		why := "other versions run or shipped beside it, so what it changed is checked"
		return c, fmt.Errorf("say which commit is the finished build, `arcadery roadmap stage %s %s --commit <sha>`: %s", name, to, why)
	}
	if c.commit, err = fullCommit(folder, commit); err != nil {
		return c, err
	}
	branch := mainBranch(top)
	remote, err := fetchMain(top, branch)
	if err != nil && to == "ship" {
		return c, fmt.Errorf("%s can't be shipped without knowing what is on the remote: %w", name, err)
	}
	tips, err := mainTips(top, branch, c.commit)
	if err != nil {
		return c, err
	}
	if len(tips) == 0 {
		return c, fmt.Errorf("the project has no branch called %s, so what %s changed can't be told: name its main branch with `git config init.defaultBranch <branch>`", oneLine(branch), sha10(c.commit))
	}
	var known []mainTip
	for _, t := range tips {
		if t.base != "" && (remote || !t.remote) {
			known = append(known, t)
		}
	}
	if len(known) == 0 {
		return c, fmt.Errorf("%s shares no history with %s, so what it changed can't be told", sha10(c.commit), oneLine(branch))
	}
	if err := tookIn(folder, top, name, c.commit, branch, known, shipped); err != nil {
		return c, err
	}
	if to == "ship" {
		return c, nil
	}
	base, err := ownBase(top, c.commit, branch, known)
	if err != nil {
		return c, err
	}
	files, err := changedFiles(top, base, c.commit)
	if err != nil {
		return c, err
	}
	return c, keptApart(r, v, beside, files, runner)
}

// gitTop is the root of the repository a folder is in, if it is in one.
func gitTop(folder string) (top string, inGit bool, err error) {
	top, err = git(folder, "rev-parse", "--show-toplevel")
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return "", false, nil
		}
		return "", false, err
	}
	return top, true, nil
}

// shipsNext keeps versions in the order of the roadmap, one at a time.
func shipsNext(r, v *object, beside []*object, runner string) error {
	name := v.text("version")
	for _, x := range beside {
		if at := stageOnly(x); at == "ship" || at == "live" {
			return fmt.Errorf("%s can't be shipped yet: %s %s. Wait until it is in retro", name, oneLine(x.text("version")), underWay(x, runner))
		}
	}
	for _, x := range beside {
		if !comesBefore(r, x, v) {
			continue
		}
		other := oneLine(x.text("version"))
		say := fmt.Sprintf("%s can't be shipped yet: %s comes first and %s. Wait until it is in retro", name, other, underWay(x, runner))
		if stageOnly(x) != "" {
			say += fmt.Sprintf(", or send it back to planning: `arcadery roadmap stage %s plan --why \"<why>\"`", other)
		}
		return errors.New(say)
	}
	return nil
}

func comesBefore(r, a, b *object) bool {
	for _, x := range r.objects("versions") {
		if x == a || x == b {
			return x == a && a != b
		}
	}
	return false
}

// mainBranch is the default branch. A remote that was only added, not cloned, left no note here of which
// one it is, so it is asked.
func mainBranch(top string) string {
	if remote, err := remoteOf(top); err == nil && remote != "" && remoteHead(top, remote) == "" {
		said, err := git(top, "ls-remote", "--symref", remote, "HEAD")
		if ref, ok := strings.CutPrefix(said, "ref: refs/heads/"); err == nil && ok {
			if b, _, ok := strings.Cut(ref, "\t"); ok && b != "" {
				return b
			}
		}
	}
	return defaultBranch(top)
}

// fetchMain brings the remote's default branch here. remote is false when there is none to go by.
func fetchMain(top, branch string) (remote bool, err error) {
	from, err := remoteOf(top)
	if err != nil {
		return true, err
	}
	if from == "" {
		return false, nil
	}
	if _, there, err := gitAsk(top, "config", "--get", "remote."+from+".url"); err != nil || !there {
		return false, err
	}
	ref := "refs/heads/" + branch
	said, err := git(top, "ls-remote", from, ref)
	if err != nil {
		return true, err // what was fetched before still counts
	}
	if said == "" {
		return false, nil
	}
	// Where it goes is named: a clone of another branch alone would fetch it and keep the old one.
	_, err = git(top, "fetch", "--quiet", "--no-tags", from, "+"+ref+":refs/remotes/"+from+"/"+branch)
	return true, err
}

// tookIn refuses a commit without the newest one on main, once another version shipped beside it.
// What only changes the roadmap doesn't count: every step of every version does that.
func tookIn(folder, top, name, commit, branch string, tips []mainTip, shipped []*object) error {
	if len(shipped) == 0 {
		return nil
	}
	prefix, err := gitWhole(folder, "rev-parse", "--show-prefix")
	if err != nil {
		return err
	}
	own := path.Join(strings.TrimRight(prefix, "\r\n"), "roadmap.json")
	for _, t := range tips {
		newest, err := git(top, "rev-list", "-1", t.tip, "--", ".", ":(exclude,literal)"+own)
		if err != nil {
			return err
		}
		if newest == "" {
			continue
		}
		if _, has, err := gitAsk(top, "merge-base", "--is-ancestor", newest, commit); err != nil {
			return err
		} else if has {
			continue
		}
		subject, err := git(top, "show", "-s", "--no-show-signature", "--format=%s", newest)
		if err != nil {
			return err
		}
		var names []string
		for _, x := range shipped {
			names = append(names, x.text("version"))
		}
		others, where := shortList(names), oneLine(branch)
		if t.remote {
			where += " on the remote"
		}
		return fmt.Errorf("%s shipped while %s was under way, and %s doesn't have what is on %s since: %s %s\nTake in the new %s, then run `arcadery roadmap stage %s review --commit <new sha> --why \"took in %s\"`: it is reviewed and tested again, and that isn't a failed round",
			others, name, sha10(commit), where, sha10(newest), oneLine(subject), oneLine(branch), name, others)
	}
	return nil
}

// ownBase is where the commit's branch left main, here or on the remote, whichever is later. It is
// never guessed: a wrong one would hide files.
func ownBase(top, commit, branch string, tips []mainTip) (string, error) {
	var bases []string
	for _, t := range tips {
		if t.base == commit {
			return "", fmt.Errorf("%s is on %s already: this is checked on its own branch, before it is merged", sha10(commit), oneLine(branch))
		}
		bases = append(bases, t.base)
	}
	base, ok, err := latestOf(top, bases)
	if err == nil && !ok {
		err = fmt.Errorf("%s here and on the remote went different ways: bring them together first", oneLine(branch))
	}
	return base, err
}

// changedFiles lists what differs between two commits, from the repository's root and whatever the
// person's git settings are.
func changedFiles(top, from, to string) ([]string, error) {
	out, err := gitWhole(top, "diff", "-z", "--name-only", "--no-renames", "--no-relative", "--no-ext-diff", "--ignore-submodules=none", from, to)
	if err != nil {
		return nil, err
	}
	if out = strings.TrimSuffix(out, "\x00"); out == "" {
		return nil, nil
	}
	return strings.Split(out, "\x00"), nil
}

// undeclared are the files no spec names and the project doesn't share.
func undeclared(r *object, files, touches []string) []string {
	var out []string
	for _, f := range files {
		if !inTouches(f, touches) && !isShared(r, f) {
			out = append(out, f)
		}
	}
	return out
}

// keptApart refuses files that no spec of v names, and files that another running version changes.
func keptApart(r, v *object, beside []*object, files []string, runner string) error {
	name := v.text("version")
	var wrong []string
	if list := undeclared(r, files, versionTouches(v)); len(list) > 0 {
		wrong = append(wrong, fmt.Sprintf("%s changed what none of its specs names: %s. Undo that, or add it to a spec's `touches`", name, shortList(list)))
	}
	for _, x := range beside {
		other := oneLine(x.text("version"))
		if list := untold(x.objects("specs")); len(list) > 0 {
			wrong = append(wrong, fmt.Sprintf("what %s changes can't be told: %s. Correct its `touches`", other, tenOf(list, "; ")))
		}
		var both []string
		for _, f := range files {
			if inTouches(f, versionTouches(x)) && !isShared(r, f) {
				both = append(both, f)
			}
		}
		if len(both) == 0 {
			continue
		}
		way := fmt.Sprintf("wait until %s is in retro and take in main", other)
		if at := stageOnly(x); comesBefore(r, v, x) && at != "ship" && at != "live" { // it waits for this one to ship
			way = fmt.Sprintf("send %s back to planning", other)
		}
		wrong = append(wrong, fmt.Sprintf("%s changed %s, which %s is changing too: undo it, or %s", name, shortList(both), other, way))
	}
	if len(wrong) == 0 {
		return nil
	}
	return errors.New(strings.Join(wrong, "\n"))
}
