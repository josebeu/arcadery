package main

import (
	"fmt"
	"strings"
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
		out = append(out, fmt.Sprintf("%s (%s comes after %s)", n.version, n.spec, n.on))
	}
	return strings.Join(out, ", ")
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

// overlap is the first thing both versions change; known is false when an open spec doesn't say.
func overlap(a, b *object) (what string, known bool) {
	known = true
	all := func(v *object) []string {
		var out []string
		for _, s := range v.objects("specs") {
			if s.text("status") == "complete" {
				continue
			}
			t := texts(s, "touches")
			if len(t) == 0 {
				known = false
			}
			out = append(out, t...)
		}
		return out
	}
	one, two := all(a), all(b)
	for _, x := range one {
		for _, y := range two {
			p, q := strings.ToLower(strings.TrimRight(x, "/")), strings.ToLower(strings.TrimRight(y, "/"))
			if p == q || strings.HasPrefix(p, q+"/") || strings.HasPrefix(q, p+"/") {
				return x, known
			}
		}
	}
	return "", known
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

// order shows, for every version ahead, what it needs and what could be built beside it.
func order(r *object) string {
	var ahead []*object
	for _, v := range r.objects("versions") {
		if !shipped(v) {
			ahead = append(ahead, v)
		}
	}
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
			switch what, known := overlap(v, x); {
			case what != "":
				clash = append(clash, fmt.Sprintf("%s (%s)", x.text("version"), what))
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
	}
	return strings.TrimRight(b.String(), "\n")
}
