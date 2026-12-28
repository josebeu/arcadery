package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// Limit is one usage window of one agent.
type Limit struct {
	Group   string  `json:"group,omitempty"` // other models sharing the account
	Minutes int     `json:"minutes"`         // the window's length
	Used    float64 `json:"used"`            // percent
	Resets  int64   `json:"resets"`          // unix seconds, 0 when unknown
}

// Usage is what the mod reads.
type Usage struct {
	Plan   string  `json:"plan,omitempty"`
	Limits []Limit `json:"limits"`
}

const (
	fiveHours = 300
	week      = 7 * 24 * 60
)

func cacheDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cache", "mine")
}

// A reading, by what isNews knows of it: whether a session's limits come from a reply it just had. An idle session repeats
// its last one at every redraw; one that changed since is the account as it is now, also when it
// went down: a provider can reset a limit early and keep the same reset time. The first reading of
// a session says nothing either way.
type reading int

const (
	unsure   reading = iota // merged with what is there
	news                    // put over it
	repeated                // ignored
)

func isNews(name, session string, limits []Limit, now time.Time) reading {
	if session == "" || session == "." || session == ".." || strings.ContainsAny(session, `/\`+"\x00") {
		return unsure
	}
	dir := filepath.Join(cacheDir(), "limits-seen")
	path := filepath.Join(dir, name+"-"+session+".json")
	limits = append([]Limit(nil), limits...)
	sortLimits(limits)
	text, err := json.Marshal(limits)
	if err != nil {
		return unsure
	}
	was, err := os.ReadFile(path)
	if err == nil && bytes.Equal(was, text) {
		return repeated
	}
	known := err == nil
	if os.MkdirAll(dir, 0o755) != nil || replaceFile(path, text, 0o600) != nil {
		return unsure
	}
	if !known { // a new session: take the ones long gone with it
		old, _ := os.ReadDir(dir)
		for _, f := range old {
			if i, err := f.Info(); err == nil && now.Sub(i.ModTime()) > 8*24*time.Hour {
				os.Remove(filepath.Join(dir, f.Name()))
			}
		}
	}
	if known {
		return news
	}
	return unsure
}

// update puts a reading that is the account as it is now over the old one. Windows it doesn't
// name stay until they expire.
func update(old, fresh []Limit, now time.Time) []Limit {
	var rest []Limit
	for _, o := range old {
		if !slices.ContainsFunc(fresh, func(f Limit) bool { return f.Group == o.Group && f.Minutes == o.Minutes }) {
			rest = append(rest, o)
		}
	}
	return merge(rest, fresh, now)
}

func sortLimits(l []Limit) {
	sort.SliceStable(l, func(a, b int) bool {
		if l[a].Group != l[b].Group {
			return l[a].Group < l[b].Group
		}
		return l[a].Minutes < l[b].Minutes
	})
}

// merge keeps, for each window, the reading that is further along: for one that may be an idle
// session repeating what it saw at its last reply.
func merge(old, fresh []Limit, now time.Time) []Limit {
	out := append([]Limit(nil), fresh...)
	for _, o := range old {
		if o.Resets <= now.Unix() {
			continue
		}
		found := false
		for i, f := range out {
			if f.Group != o.Group || f.Minutes != o.Minutes {
				continue
			}
			found = true
			gap := o.Resets - f.Resets
			if gap > 60 || (gap >= -60 && o.Used > f.Used) {
				out[i] = o
			}
		}
		if !found {
			out = append(out, o)
		}
	}
	sortLimits(out)
	return out
}

// save writes only when something changed, so the mod's folder watch stays quiet.
func save(name string, u Usage, what reading, now time.Time) {
	if len(u.Limits) == 0 {
		return
	}
	path := filepath.Join(cacheDir(), name+".json")
	was, _ := os.ReadFile(path)
	if what == repeated && len(was) > 0 {
		return
	}
	var old Usage
	_ = json.Unmarshal(was, &old) // missing or broken: start afresh
	if what == news {
		u.Limits = update(old.Limits, u.Limits, now)
	} else {
		u.Limits = merge(old.Limits, u.Limits, now)
	}
	if u.Plan == "" {
		u.Plan = old.Plan
	}
	text, err := json.Marshal(u)
	if err != nil || bytes.Equal(text, was) {
		return
	}
	if os.MkdirAll(filepath.Dir(path), 0o755) == nil {
		_ = replaceFile(path, text, 0o600)
	}
}

// replaceFile swaps a file in one step: a reader never sees half of it.
func replaceFile(path string, text []byte, mode fs.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".mine-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(text); err == nil {
		err = tmp.Chmod(mode)
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

const (
	dim   = "\x1b[2m"
	plain = "\x1b[0m"
)

// line joins the parts that have something to say.
func line(parts ...string) string {
	kept := parts[:0]
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, "   ")
}

func contextPart(used *float64) string {
	if used == nil {
		return ""
	}
	if *used >= 80 {
		return fmt.Sprintf("%scontext%s \x1b[31m%.0f%% · compact needed%s", dim, plain, *used, plain)
	}
	if *used >= 40 {
		return fmt.Sprintf("%scontext%s \x1b[33m%.0f%% · compact needed%s", dim, plain, *used, plain)
	}
	return fmt.Sprintf("%scontext%s %.0f%%%s", dim, plain, *used, plain)
}

func claudeLine(in []byte, now time.Time) string {
	type window struct {
		Used   float64 `json:"used_percentage"`
		Resets float64 `json:"resets_at"`
	}
	var s struct {
		SessionID string `json:"session_id"`
		Model     struct {
			Name string `json:"display_name"`
		} `json:"model"`
		Effort struct {
			Level string `json:"level"`
		} `json:"effort"`
		Context struct {
			Used *float64 `json:"used_percentage"`
		} `json:"context_window"`
		Limits struct {
			Five *window `json:"five_hour"`
			Week *window `json:"seven_day"`
		} `json:"rate_limits"`
	}
	if json.Unmarshal(in, &s) != nil {
		return ""
	}
	var u Usage
	if w := s.Limits.Five; w != nil {
		u.Limits = append(u.Limits, Limit{Minutes: fiveHours, Used: w.Used, Resets: int64(w.Resets)})
	}
	if w := s.Limits.Week; w != nil {
		u.Limits = append(u.Limits, Limit{Minutes: week, Used: w.Used, Resets: int64(w.Resets)})
	}
	save("claude", u, isNews("claude", s.SessionID, u.Limits, now), now)
	return line(s.Model.Name, s.Effort.Level, contextPart(s.Context.Used))
}

func agyContextPath(id string) (string, bool) {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\`+"\x00") {
		return "", false
	}
	return filepath.Join(cacheDir(), "agy-context", id+".json"), true
}

func saveAgyContext(id string, used float64, now time.Time) {
	if math.IsNaN(used) || math.IsInf(used, 0) || used < 0 {
		return
	}
	path, ok := agyContextPath(id)
	if !ok {
		return
	}
	type record struct {
		Used      *float64 `json:"used_percentage"`
		UpdatedAt int64    `json:"updated_at"`
	}
	if old, err := os.ReadFile(path); err == nil {
		var prev record
		if json.Unmarshal(old, &prev) == nil && prev.Used != nil && *prev.Used == used {
			return
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	data, err := json.Marshal(record{Used: &used, UpdatedAt: now.Unix()})
	if err != nil {
		return
	}
	_ = replaceFile(path, append(data, '\n'), 0o644)
}

func agyLine(in []byte, now time.Time) string {
	var s struct {
		ConversationID string `json:"conversation_id"`
		SessionID      string `json:"session_id"`
		Plan           string `json:"plan_tier"`
		Context        struct {
			Used *float64 `json:"used_percentage"`
		} `json:"context_window"`
		Quota map[string]struct {
			Left   *float64  `json:"remaining_fraction"`
			Resets time.Time `json:"reset_time"`
		} `json:"quota"`
	}
	if json.Unmarshal(in, &s) != nil {
		return ""
	}
	u := Usage{Plan: strings.TrimPrefix(s.Plan, "Google AI ")}
	for key, q := range s.Quota {
		family, span, _ := strings.Cut(key, "-")
		l := Limit{Minutes: map[string]int{"5h": fiveHours, "weekly": week}[span]}
		if l.Minutes == 0 || q.Left == nil {
			continue
		}
		if family != "gemini" {
			l.Group = "Claude/GPT"
		}
		l.Used = (1 - *q.Left) * 100
		if r := q.Resets.Unix(); r > 0 {
			l.Resets = r
		}
		u.Limits = append(u.Limits, l)
	}
	id := s.ConversationID
	if id == "" {
		id = s.SessionID
	}
	save("gemini", u, isNews("gemini", id, u.Limits, now), now)
	if s.Context.Used != nil && id != "" {
		saveAgyContext(id, *s.Context.Used, now)
	}
	return line(contextPart(s.Context.Used))
}

// codex finds the last limits Codex was told, in the newest session that has any.
func codex() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	files, _ := filepath.Glob(filepath.Join(home, ".codex", "sessions", "*", "*", "*", "*.jsonl"))
	type session struct {
		path string
		at   time.Time
	}
	var all []session
	for _, f := range files {
		if i, err := os.Stat(f); err == nil {
			all = append(all, session{f, i.ModTime()})
		}
	}
	sort.Slice(all, func(a, b int) bool { return all[a].at.After(all[b].at) })
	for i, s := range all {
		if i == 8 {
			break
		}
		if u, ok := codexTail(s.path); ok {
			save("codex", u, news, time.Now()) // the newest there is
			break
		}
	}
	return nil
}

// codexTail reads a session from its end: they run to many megabytes.
func codexTail(path string) (Usage, bool) {
	f, err := os.Open(path)
	if err != nil {
		return Usage{}, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Usage{}, false
	}
	for size := int64(256 << 10); ; size *= 8 {
		from := max(0, info.Size()-size)
		buf := make([]byte, info.Size()-from)
		if _, err := f.ReadAt(buf, from); err != nil {
			return Usage{}, false
		}
		lines := bytes.Split(buf, []byte("\n"))
		for i := len(lines) - 1; i >= 0; i-- {
			if u, ok := codexLimits(lines[i]); ok {
				return u, true
			}
		}
		if from == 0 || size >= 16<<20 {
			return Usage{}, false
		}
	}
}

func codexLimits(text []byte) (Usage, bool) {
	if !bytes.Contains(text, []byte(`"rate_limits":{`)) {
		return Usage{}, false
	}
	type window struct {
		Used    float64 `json:"used_percent"`
		Minutes int     `json:"window_minutes"`
		Resets  int64   `json:"resets_at"`
	}
	var s struct {
		Payload struct {
			Limits struct {
				Plan      string  `json:"plan_type"`
				Primary   *window `json:"primary"`
				Secondary *window `json:"secondary"`
			} `json:"rate_limits"`
		} `json:"payload"`
	}
	if json.Unmarshal(text, &s) != nil {
		return Usage{}, false
	}
	l := s.Payload.Limits
	u := Usage{}
	if l.Plan != "" {
		u.Plan = strings.ToUpper(l.Plan[:1]) + l.Plan[1:]
	}
	for _, w := range []*window{l.Primary, l.Secondary} {
		if w != nil {
			u.Limits = append(u.Limits, Limit{Minutes: w.Minutes, Used: w.Used, Resets: w.Resets})
		}
	}
	return u, len(u.Limits) > 0
}

// grokUsage asks Grok for the plan limit and stores it with the others.
// `grok usage --json` is the documented read. A weekly period is 7 days;
// a monthly one is the 30-day window the bar already labels "month".
func grokUsage() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := grokUsageCmd(ctx).Output()
	if err != nil {
		return err
	}
	u, ok := grokLimits(out)
	if !ok {
		return nil
	}
	save("grok", u, news, time.Now()) // Grok was just asked
	return nil
}

// The window's PATH is short on Unix, so a miss falls back to the login shell, where grok is installed.
func grokUsageCmd(ctx context.Context) *exec.Cmd {
	return grokCmd(ctx, "usage", "--json")
}

func grokLimits(text []byte) (Usage, bool) {
	var s struct {
		Status  string          `json:"status"`
		Plan    string          `json:"plan"`
		Period  string          `json:"period"`
		Used    float64         `json:"usedPercent"`
		Resets  string          `json:"resetsAt"`
		Partial json.RawMessage `json:"partialFailure"`
	}
	if json.Unmarshal(text, &s) != nil || s.Status != "ok" {
		return Usage{}, false
	}
	if len(s.Partial) > 0 && string(s.Partial) != "null" {
		return Usage{}, false
	}
	minutes := map[string]int{"weekly": week, "monthly": 30 * 24 * 60}[strings.ToLower(s.Period)]
	if minutes == 0 {
		return Usage{}, false
	}
	var resets int64
	if t, err := time.Parse(time.RFC3339, s.Resets); err == nil {
		resets = t.Unix()
	}
	return Usage{Plan: s.Plan, Limits: []Limit{{Minutes: minutes, Used: s.Used, Resets: resets}}}, true
}
