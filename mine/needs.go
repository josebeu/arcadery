package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Which version needs which. Nobody writes that down: it follows from each spec's `after`, so it
// can't go stale when a spec moves. `touches` (files, folders or shared things such as "database")
// says what a spec changes, to see which versions could be built side by side.

type need struct{ spec, on, version string } // spec needs `on`, which is in `version`

func texts(o *object, key string) []string {
	list, _ := o.get(key).([]any)
	var out []string
	for _, x := range list {
		if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

func shipped(v *object) bool {
	s := v.text("status")
	return s == "released" || s == "current"
}

// specHomes says in which version each spec is.
func specHomes(r *object) map[string]*object {
	homes := map[string]*object{}
	for _, v := range r.objects("versions") {
		for _, s := range v.objects("specs") {
			homes[s.text("id")] = v
		}
	}
	return homes
}

// needs lists what v waits for in other versions that haven't shipped.
func needs(r, v *object) []need {
	homes := specHomes(r)
	var out []need
	for _, s := range v.objects("specs") {
		if s.text("status") == "complete" {
			continue
		}
		for _, id := range texts(s, "after") {
			if home := homes[id]; home != nil && home != v && !shipped(home) {
				out = append(out, need{s.text("id"), id, home.text("version")})
			}
		}
	}
	return out
}

func needsText(list []need) string {
	var out []string
	for _, n := range list {
		out = append(out, fmt.Sprintf("%s (%s comes after %s)", oneLine(n.version), oneLine(n.spec), oneLine(n.on)))
	}
	return tenOf(out, ", ")
}

// wrongNeeds finds an `after` that can't hold: no such spec, a later version, or a circle.
func wrongNeeds(r *object) []string {
	var out []string
	homes, place, after := specHomes(r), map[*object]int{}, map[string][]string{}
	for i, v := range r.objects("versions") {
		place[v] = i
	}
	for _, v := range r.objects("versions") {
		for _, s := range v.objects("specs") {
			id := s.text("id")
			after[id] = texts(s, "after")
			if s.text("status") == "complete" {
				continue
			}
			for _, on := range after[id] {
				if home := homes[on]; home == nil {
					out = append(out, fmt.Sprintf("%s comes after %s, which doesn't exist", id, on))
				} else if place[home] > place[v] {
					out = append(out, fmt.Sprintf("%s in %s comes after %s, which is only in %s: move one of them", id, v.text("version"), on, home.text("version")))
				}
			}
		}
	}
	state := map[string]int{} // 1: being followed, 2: done
	var follow func(id string) bool
	follow = func(id string) bool {
		if state[id] == 1 {
			return true
		}
		if state[id] == 2 {
			return false
		}
		state[id] = 1
		for _, on := range after[id] {
			if follow(on) {
				state[id] = 2
				return true
			}
		}
		state[id] = 2
		return false
	}
	for _, v := range r.objects("versions") {
		for _, s := range v.objects("specs") {
			if id := s.text("id"); state[id] == 0 && follow(id) {
				out = append(out, fmt.Sprintf("%s comes after itself, through others", id))
			}
		}
	}
	return out
}

// --- paths

// cleanTouch is a path as it is compared, before case: with / between its parts, and without a
// leading ./ or a trailing /. Spaces stay: a file's name may end in one.
func cleanTouch(path string) string {
	path = strings.ReplaceAll(path, "\\", "/")
	return strings.TrimSuffix(strings.TrimPrefix(path, "./"), "/")
}

// neverAFile says that a `touches` entry can't match any file of a project.
func neverAFile(entry string) bool {
	p := cleanTouch(entry)
	if strings.Contains(p, "*") || strings.HasPrefix(p, "~") || driveLetter.MatchString(p) {
		return true
	}
	for _, part := range strings.Split(p, "/") { // an empty part is //, a leading / or nothing at all
		if part == "" || part == "." || part == ".." {
			return true
		}
	}
	return false
}

var driveLetter = regexp.MustCompile("^[A-Za-z]:")

func samePath(a, b string) bool { return strings.EqualFold(cleanTouch(a), cleanTouch(b)) }

// meet is where two paths meet, when they are equal or one is a folder that holds the other: the
// longer one, spelled as in a as far as a goes.
func meet(a, b string) (string, bool) {
	one, two := strings.Split(cleanTouch(a), "/"), strings.Split(cleanTouch(b), "/")
	for i := range min(len(one), len(two)) {
		if !strings.EqualFold(one[i], two[i]) {
			return "", false
		}
	}
	if len(two) > len(one) {
		one = append(one, two[len(one):]...)
	}
	return strings.Join(one, "/"), true
}

// isShared says whether a path is one of the roadmap's `shared_files`.
func isShared(r *object, path string) bool {
	for _, s := range texts(r, "shared_files") {
		if samePath(s, path) {
			return true
		}
	}
	return false
}

// inTouches says whether a file is one of these paths or lies in one.
func inTouches(file string, touches []string) bool {
	for _, t := range touches {
		if at, ok := meet(t, file); ok && !neverAFile(t) && samePath(at, file) {
			return true
		}
	}
	return false
}

// wrongShared says what is wrong in `shared_files`.
func wrongShared(r *object) []string {
	raw := r.get("shared_files")
	if raw == nil {
		return nil
	}
	list, ok := raw.([]any)
	if !ok {
		return []string{"shared_files isn't a list of files"}
	}
	var out, seen []string
	for i, x := range list {
		s, ok := x.(string)
		if !ok {
			out = append(out, fmt.Sprintf("shared_files: entry %d isn't a text", i+1))
			continue
		}
		why := ""
		switch {
		case strings.HasPrefix(s, "/") || strings.HasPrefix(s, "\\") || driveLetter.MatchString(s):
			why = "is absolute: write it from the project's folder"
		case strings.Contains(s, ".."):
			why = "has `..`"
		case strings.Contains(s, "*"):
			why = "has `*`: name each file"
		case strings.Contains(s, "\\"):
			why = "has `\\`: write /"
		case strings.HasSuffix(s, "/"):
			why = "ends in `/`: name a file, not a folder"
		case contains([]string{"database", "sign-in", "design"}, strings.ToLower(cleanTouch(strings.TrimSpace(s)))):
			why = "isn't a file"
		case strings.TrimSpace(s) == "" || neverAFile(s):
			why = "can't be a file"
		case slices.ContainsFunc(seen, func(had string) bool { return samePath(strings.TrimSpace(had), strings.TrimSpace(s)) }):
			why = "is there twice"
		}
		if why != "" {
			out = append(out, fmt.Sprintf("shared_files: \"%s\" %s", oneLine(s), why))
		}
		seen = append(seen, s)
	}
	return out
}

// oneLine is something a roadmap or git names, safe to print: on one line, with what can't be seen
// written out, and cut to 200 characters.
func oneLine(s string) string {
	var b strings.Builder
	n := 0
	for len(s) > 0 {
		c, size := utf8.DecodeRuneInString(s)
		part := s[:size]
		if c == utf8.RuneError && size == 1 {
			part = fmt.Sprintf("\\x%02x", s[0])
		} else if !strconv.IsPrint(c) {
			part = strings.Trim(strconv.QuoteRuneToASCII(c), "'")
		}
		if n += utf8.RuneCountInString(part); n > 199 && (n > 200 || size < len(s)) {
			b.WriteString("…")
			break
		}
		b.WriteString(part)
		s = s[size:]
	}
	return b.String()
}

// shortList is names safe to print, at most ten of them.
func shortList(names []string) string {
	out := make([]string, len(names))
	for i, s := range names {
		out[i] = oneLine(s)
	}
	return tenOf(out, ", ")
}

// tenOf joins the first ten of what is safe to print already, and says how many more there are.
func tenOf(list []string, between string) string {
	if more := len(list) - 10; more > 0 {
		return fmt.Sprintf("%s and %d more", strings.Join(list[:10], between), more)
	}
	return strings.Join(list, between)
}

// --- side by side

// underWay says where a version is between its first build and its merge being proven, or that a
// runner has it: "" when it doesn't run.
func underWay(v *object, runner string) string {
	if st, _ := v.get("stage").(*object); st != nil {
		switch at := st.text("at"); at {
		case "build":
			return "is being built"
		case "review":
			return "is in review"
		case "test":
			return "is being tested"
		case "ship":
			return "is being shipped"
		case "live":
			return "is being proven live"
		default:
			return ""
		}
	}
	if runner != "" && v.text("version") == runner {
		return "is carried by Barrage"
	}
	return ""
}

// runningBeside lists the versions that run now besides v, which may be nil.
func runningBeside(r, v *object, runner string) []*object {
	var out []*object
	for _, x := range r.objects("versions") {
		if x != v && underWay(x, runner) != "" {
			out = append(out, x)
		}
	}
	return out
}

// countedSpecs are the specs that say what a version changes. What is complete in a running one
// isn't merged yet, so there all of them count.
func countedSpecs(v *object, runner string) []*object {
	var out []*object
	for _, s := range v.objects("specs") {
		if underWay(v, runner) != "" || s.text("status") != "complete" {
			out = append(out, s)
		}
	}
	return out
}

// untold says for each of these specs that doesn't tell what it changes, which and why.
func untold(specs []*object) []string {
	var out []string
	for _, s := range specs {
		touches := texts(s, "touches")
		if len(touches) == 0 {
			out = append(out, oneLine(s.text("id"))+" doesn't say what it touches")
		}
		raw, _ := s.get("touches").([]any)
		if len(touches) > 0 && len(raw) != len(touches) {
			out = append(out, oneLine(s.text("id"))+" has an entry in `touches` that is blank or isn't a text")
		}
		for _, t := range touches {
			if neverAFile(t) {
				out = append(out, fmt.Sprintf("%s touches \"%s\", which can't be a file of the project", oneLine(s.text("id")), oneLine(t)))
			}
		}
	}
	return out
}

// overlap is every place where both versions change something, spelled as in a, without what is
// shared; known is false when a spec of either doesn't say.
func overlap(r, a, b *object, runner string) (places []string, known bool) {
	one, two := countedSpecs(a, runner), countedSpecs(b, runner)
	for _, s := range one {
		for _, x := range texts(s, "touches") {
			for _, t := range two {
				for _, y := range texts(t, "touches") {
					at, ok := meet(x, y)
					if !ok || neverAFile(x) || neverAFile(y) || isShared(r, at) ||
						slices.ContainsFunc(places, func(had string) bool { return samePath(had, at) }) {
						continue
					}
					places = append(places, at)
				}
			}
		}
	}
	return places, len(untold(one)) == 0 && len(untold(two)) == 0
}

const runMost = 2 // how many versions may run at once

type whyNot struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
	plan bool   // planning the version settles it
}

// mayStart is every reason why v can't be started now by hand, none when it can. runner is the
// version a living Barrage runner of the project has; hasGit is asked only when it matters.
func mayStart(r, v *object, runner string, hasGit func() bool) []whyNot {
	out := []whyNot{}
	add := func(kind, format string, a ...any) {
		out = append(out, whyNot{Kind: kind, Text: fmt.Sprintf(format, a...)})
	}
	if v.get("ready") != true {
		add("not-ready", "it isn't ready: groom it, then run `arcadery roadmap ready %s`", oneLine(v.text("version")))
		out[len(out)-1].plan = true
	}
	if list := needs(r, v); len(list) > 0 {
		add("needs", "it needs %s", needsText(list))
	}
	beside := runningBeside(r, v, runner)
	if len(beside) == 0 {
		return out
	}
	mine := countedSpecs(v, runner)
	for _, x := range beside {
		name := oneLine(x.text("version"))
		if places, _ := overlap(r, v, x, runner); len(places) > 0 {
			add("clash", "%s %s and changes %s too", name, underWay(x, runner), shortList(places))
		}
		for _, say := range untold(countedSpecs(x, runner)) {
			add("unknown", "%s %s and %s", name, underWay(x, runner), say)
		}
	}
	for _, say := range untold(mine) {
		add("unknown", "%s", say)
		out[len(out)-1].plan = true
	}
	risky := func(name string, specs []*object) {
		for _, s := range specs {
			why := ""
			if s.text("risk") == "high" {
				why = "is high risk"
			} else if slices.ContainsFunc(texts(s, "touches"), func(t string) bool { return samePath(t, "database") }) {
				why = "changes the database"
			}
			if why != "" {
				add("risk", "%s in %s %s, so it is built with nothing beside it", oneLine(s.text("id")), name, why)
			}
		}
	}
	risky(oneLine(v.text("version")), mine)
	var names []string
	for _, x := range beside {
		names = append(names, oneLine(x.text("version")))
		risky(names[len(names)-1], countedSpecs(x, runner))
	}
	if len(beside) >= runMost {
		add("limit", "%d versions already run: %s", len(beside), strings.Join(names, ", "))
	}
	if runner != "" && runner != v.text("version") {
		add("barrage", "Barrage is carrying %s, and builds one version at a time", oneLine(runner))
	}
	if !hasGit() {
		add("no-git", "%s already, and without a git repository what each version changed can't be told apart", runNames(names))
	}
	return out
}

// mayPlan is every reason why the panels don't offer Plan now: all that holds Start back, except that v isn't
// ready or doesn't say what it touches, which is what planning is for. What a running version doesn't say counts.
func mayPlan(r, v *object, runner string, hasGit func() bool) []whyNot {
	out := []whyNot{}
	for _, x := range mayStart(r, v, runner, hasGit) {
		if !x.plan {
			out = append(out, x)
		}
	}
	return out
}

func runNames(names []string) string {
	if len(names) == 1 {
		return names[0] + " runs"
	}
	return strings.Join(names, " and ") + " run"
}

func cantStart(name string, why []whyNot) string { return cantYet(name, "start", why) }

func cantYet(name, do string, why []whyNot) string {
	var say []string
	for _, x := range why {
		say = append(say, x.Text)
	}
	return fmt.Sprintf("%s can't %s yet: %s", name, do, strings.Join(say, "; "))
}

// notBeside is why Barrage can't carry v now because of other versions, "" when it can.
func notBeside(r, v *object, runner string) string {
	for _, x := range r.objects("versions") {
		if st, _ := x.get("stage").(*object); st != nil && x != v {
			return fmt.Sprintf("%s is in %s: one version at a time", oneLine(x.text("version")), st.text("at"))
		}
	}
	if runner != "" && runner != v.text("version") {
		return fmt.Sprintf("a runner is already carrying %s here", oneLine(runner))
	}
	return ""
}

// waitsFor says whether a can't start until b shipped, also through versions in between.
func waitsFor(r, a, b *object) bool {
	seen := map[string]bool{}
	var follow func(v *object) bool
	follow = func(v *object) bool {
		for _, n := range needs(r, v) {
			if n.version == b.text("version") {
				return true
			}
			if !seen[n.version] {
				seen[n.version] = true
				if next, err := version(r, n.version); err == nil && follow(next) {
					return true
				}
			}
		}
		return false
	}
	return follow(a)
}

type orderNeed struct {
	Spec    string `json:"spec"`
	On      string `json:"on"`
	Version string `json:"version"`
}

type orderClash struct {
	Version string   `json:"version"`
	Paths   []string `json:"paths"`
}

type orderStart struct {
	OK      bool     `json:"ok"`
	Reasons []whyNot `json:"reasons"`
}

type orderVersion struct {
	Version  string       `json:"version"`
	Needs    []orderNeed  `json:"needs"`
	NeededBy []string     `json:"needed_by"`
	Clashes  []orderClash `json:"clashes"`
	Unknown  []string     `json:"unknown"`
	Start    orderStart   `json:"start"`
	Plan     orderStart   `json:"plan"`
	Barrage  string       `json:"barrage"`
}

type orderAnswer struct {
	Schema   int            `json:"schema"`
	Most     int            `json:"most"`
	Running  []string       `json:"running"`
	Versions []orderVersion `json:"versions"`
}

// orderJSON is what the panels read: for every version ahead what it needs, what it can't be built
// beside, and whether it may start now. One that has begun can't start and needs no reason.
func orderJSON(r *object, runner string, hasGit func() bool) []byte {
	out := orderAnswer{Schema: 1, Most: runMost, Running: []string{}, Versions: []orderVersion{}}
	for _, x := range runningBeside(r, nil, runner) {
		out.Running = append(out.Running, oneLine(x.text("version")))
	}
	ahead := ahead(r)
	for _, v := range ahead {
		o := orderVersion{Version: oneLine(v.text("version")), Needs: []orderNeed{}, NeededBy: []string{}, Clashes: []orderClash{}, Unknown: []string{}}
		for _, n := range needs(r, v) {
			o.Needs = append(o.Needs, orderNeed{oneLine(n.spec), oneLine(n.on), oneLine(n.version)})
		}
		for _, x := range ahead {
			if x == v {
				continue
			}
			if waitsFor(r, x, v) {
				o.NeededBy = append(o.NeededBy, oneLine(x.text("version")))
			}
			places, known := overlap(r, v, x, runner)
			if len(places) > 0 {
				for i := range places {
					places[i] = oneLine(places[i])
				}
				o.Clashes = append(o.Clashes, orderClash{oneLine(x.text("version")), places})
			}
			if !known {
				o.Unknown = append(o.Unknown, oneLine(x.text("version")))
			}
		}
		if begun(v, runner) {
			o.Start.Reasons, o.Plan.Reasons = []whyNot{}, []whyNot{}
		} else {
			o.Plan.Reasons = mayPlan(r, v, runner, hasGit)
			o.Plan.OK = len(o.Plan.Reasons) == 0
			o.Start.Reasons = mayStart(r, v, runner, hasGit)
			o.Start.OK = len(o.Start.Reasons) == 0
		}
		o.Barrage = notBeside(r, v, runner)
		if o.Barrage == "" && !hasGit() {
			o.Barrage = "Barrage needs a git repository"
		}
		out.Versions = append(out.Versions, o)
	}
	var b bytes.Buffer
	to := json.NewEncoder(&b)
	to.SetEscapeHTML(false)
	to.Encode(out)
	return b.Bytes()
}

func begun(v *object, runner string) bool {
	return v.get("stage") != nil || runner != "" && runner == v.text("version")
}

// ahead lists the versions that haven't shipped.
func ahead(r *object) []*object {
	var out []*object
	for _, v := range r.objects("versions") {
		if !shipped(v) {
			out = append(out, v)
		}
	}
	return out
}

// order is orderJSON for people.
func order(r *object, runner string, hasGit func() bool) string {
	ahead := ahead(r)
	if len(ahead) == 0 {
		return "nothing is ahead"
	}
	var b strings.Builder
	for _, v := range ahead {
		fmt.Fprintf(&b, "%s %s\n", v.text("version"), v.text("name"))
		if list := needs(r, v); len(list) > 0 {
			fmt.Fprintf(&b, "  needs first: %s\n", needsText(list))
		} else {
			b.WriteString("  no spec names another version it needs\n")
		}
		var by []string
		for _, x := range ahead {
			if x != v && waitsFor(r, x, v) {
				by = append(by, x.text("version"))
			}
		}
		if len(by) == 1 {
			fmt.Fprintf(&b, "  only %s needs it: should that be one version?\n", by[0])
		} else if len(by) > 1 {
			fmt.Fprintf(&b, "  needed by: %s\n", strings.Join(by, ", "))
		}
		var beside, unsure, clash []string
		for _, x := range ahead {
			if x == v || waitsFor(r, x, v) || waitsFor(r, v, x) {
				continue
			}
			switch places, known := overlap(r, v, x, runner); {
			case len(places) > 0:
				for i := range places {
					places[i] = oneLine(places[i])
				}
				clash = append(clash, fmt.Sprintf("%s (%s)", x.text("version"), strings.Join(places, ", ")))
			case !known:
				unsure = append(unsure, x.text("version"))
			default:
				beside = append(beside, x.text("version"))
			}
		}
		for _, l := range []struct {
			say  string
			list []string
		}{{"changes nothing in common with", beside}, {"changes the same things as", clash}, {"can't tell (specs without `touches`)", unsure}} {
			if len(l.list) > 0 {
				fmt.Fprintf(&b, "  %s: %s\n", l.say, strings.Join(l.list, ", "))
			}
		}
		if begun(v, runner) {
			fmt.Fprintf(&b, "  has begun\n")
		} else if why := mayStart(r, v, runner, hasGit); len(why) > 0 {
			_, say, _ := strings.Cut(cantStart("", why), " ")
			fmt.Fprintf(&b, "  %s\n", say)
		} else {
			b.WriteString("  can start now\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
