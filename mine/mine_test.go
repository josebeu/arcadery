package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var now = time.Unix(1_000_000, 0)

func TestMergeKeepsTheFurtherReading(t *testing.T) {
	l := func(used float64, resets int64) []Limit {
		return []Limit{{Minutes: 300, Used: used, Resets: resets}}
	}
	for name, c := range map[string]struct{ old, fresh, want []Limit }{
		"idle session repeats less":  {l(40, 1_009_000), l(10, 1_009_000), l(40, 1_009_000)},
		"more used":                  {l(40, 1_009_000), l(50, 1_009_030), l(50, 1_009_030)},
		"new window starts over":     {l(90, 1_000_500), l(2, 1_018_000), l(2, 1_018_000)},
		"stale window loses":         {l(2, 1_018_000), l(90, 1_000_500), l(2, 1_018_000)},
		"expired reading is dropped": {l(90, 999_999), l(5, 0), l(5, 0)},
		"missing window is kept":     {l(40, 1_009_000), nil, l(40, 1_009_000)},
	} {
		if got := merge(c.old, c.fresh, now); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
}

// Claude reset the week early on 2026-12-21 and kept its reset time: 99% stayed on the bar.
func TestAnEarlyResetIsSeen(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	says := func(session string, used float64) float64 {
		claudeLine([]byte(fmt.Sprintf(`{"session_id":%q,"rate_limits":{"seven_day":{"used_percentage":%v,"resets_at":1500000}}}`, session, used)), now)
		var u Usage
		text, _ := os.ReadFile(filepath.Join(cacheDir(), "claude.json"))
		json.Unmarshal(text, &u)
		return u.Limits[0].Used
	}
	for _, c := range []struct {
		session    string
		used, want float64
	}{
		{"busy", 99, 99},
		{"idle", 98, 99}, // an idle session's older reading
		{"busy", 4, 4},   // it had a reply after the reset
		{"idle", 98, 4},  // still only repeating itself
		{"new", 3, 4},    // a session never seen may be an old one
		{"idle", 5, 5},   // it had a reply of its own
	} {
		if got := says(c.session, c.used); got != c.want {
			t.Errorf("%s says %v: the bar shows %v, want %v", c.session, c.used, got, c.want)
		}
	}
}

func TestConnectRoundTrip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	os.MkdirAll(filepath.Join(home, ".gemini", "antigravity-cli"), 0o755)
	os.MkdirAll(filepath.Join(home, ".config", "herdr-app", "mine"), 0o755)
	claude, agy := targets()[0].settings, targets()[1].settings
	was := "{\n  \"z\": {\"b\": 1, \"a\": \"<&>\"},\n  \"statusLine\": {\"type\": \"command\", \"command\": \"cat >/dev/null; echo theirs\"},\n  \"a\": [1,  2]\n}\n"
	os.WriteFile(claude, []byte(was), 0o644)
	os.WriteFile(agy, []byte("{\n  \"colorScheme\": \"x\"\n}\n"), 0o644)
	for range 2 { // twice: the second must not save our own line as theirs
		if err := connect(); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{claude, agy} {
		text, _ := os.ReadFile(f)
		if !json.Valid(text) || !strings.Contains(string(text), "statusLine") {
			t.Fatalf("%s: %s", f, text)
		}
	}
	if err := disconnect(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(claude); string(got) != was {
		t.Errorf("claude settings not restored:\n%s", got)
	}
	if got, _ := os.ReadFile(agy); string(got) != "{\n  \"colorScheme\": \"x\"\n}\n" {
		t.Errorf("agy settings not restored:\n%s", got)
	}
}

func TestReaders(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	read := func(name string) (u Usage) {
		text, _ := os.ReadFile(filepath.Join(cacheDir(), name+".json"))
		json.Unmarshal(text, &u)
		return
	}
	got := claudeLine([]byte(`{"model":{"display_name":"Opus"},"effort":{"level":"medium"},"context_window":{"used_percentage":42.4},"rate_limits":{"five_hour":{"used_percentage":8,"resets_at":1009000}}}`), now)
	if !strings.Contains(got, "Opus   medium") || !strings.Contains(got, "\x1b[33m42% · compact needed") {
		t.Errorf("line: %q", got)
	}
	if low := agyLine([]byte(`{"context_window":{"used_percentage":39.4}}`), now); !strings.Contains(low, "39%") || strings.Contains(low, "compact needed") {
		t.Errorf("agy low context: %q", low)
	}
	if warn := agyLine([]byte(`{"context_window":{"used_percentage":40}}`), now); !strings.Contains(warn, "\x1b[33m40% · compact needed") {
		t.Errorf("agy warn context: %q", warn)
	}
	if high := agyLine([]byte(`{"context_window":{"used_percentage":82}}`), now); !strings.Contains(high, "\x1b[31m82% · compact needed") {
		t.Errorf("agy high context: %q", high)
	}
	if u := read("claude"); len(u.Limits) != 1 || u.Limits[0] != (Limit{Minutes: 300, Used: 8, Resets: 1009000}) {
		t.Errorf("claude: %+v", u)
	}
	agyLine([]byte(`{"plan_tier":"Google AI Pro","quota":{"gemini-weekly":{"remaining_fraction":0.25,"reset_time":"2026-12-12T22:02:43Z"},"3p-5h":{"remaining_fraction":1,"reset_time":"1970-01-01T00:00:00Z"}}}`), now)
	if u := read("gemini"); u.Plan != "Pro" || len(u.Limits) != 2 || u.Limits[0].Used != 75 || u.Limits[1].Group == "" {
		t.Errorf("gemini: %+v", u)
	}
	if u, ok := codexLimits([]byte(`{"payload":{"rate_limits":{"plan_type":"free","primary":{"used_percent":81,"window_minutes":43200,"resets_at":5},"secondary":null}}}`)); !ok || u.Plan != "Free" || len(u.Limits) != 1 {
		t.Errorf("codex: %+v", u)
	}
	u, ok := grokLimits([]byte(`{"status":"ok","plan":"Premium","period":"weekly","usedPercent":8,"resetsAt":"2026-12-19T17:29:17Z","payAsYouGo":{"mode":"unlimited","usedCents":0},"partialFailure":null}`))
	wantReset := time.Date(2026, 12, 19, 17, 29, 17, 0, time.UTC).Unix()
	if !ok || u.Plan != "Premium" || len(u.Limits) != 1 || u.Limits[0] != (Limit{Minutes: week, Used: 8, Resets: wantReset}) {
		t.Errorf("grok: %+v ok=%v", u, ok)
	}
	month, ok := grokLimits([]byte(`{"status":"ok","plan":"Premium","period":"monthly","usedPercent":3,"resetsAt":"2026-12-19T17:29:17Z"}`))
	if !ok || month.Limits[0].Minutes != 30*24*60 {
		t.Errorf("grok month: %+v", month)
	}
	for _, bad := range []string{
		`{"status":"error","period":"weekly","usedPercent":1,"resetsAt":"2026-12-19T17:29:17Z"}`,
		`{"status":"ok","period":"whenever","usedPercent":1,"resetsAt":"2026-12-19T17:29:17Z"}`,
		`{"status":"ok","period":"weekly","usedPercent":1,"resetsAt":"2026-12-19T17:29:17Z","partialFailure":{"why":"short"}}`,
		"",
	} {
		if _, ok := grokLimits([]byte(bad)); ok {
			t.Errorf("grok kept %s", bad)
		}
	}
	for _, bad := range []string{"", "null", "[]", "{"} {
		claudeLine([]byte(bad), now)
		agyLine([]byte(bad), now)
	}
	// JCK-117: agyLine persists used_percentage per conversation_id (with session_id fallback).
	readCtx := func(id string) (float64, int64, bool) {
		text, err := os.ReadFile(filepath.Join(cacheDir(), "agy-context", id+".json"))
		if err != nil {
			return 0, 0, false
		}
		var rec struct {
			Used      *float64 `json:"used_percentage"`
			UpdatedAt int64    `json:"updated_at"`
		}
		if json.Unmarshal(text, &rec) != nil || rec.Used == nil {
			return 0, 0, false
		}
		return *rec.Used, rec.UpdatedAt, true
	}
	agyLine([]byte(`{"conversation_id":"conv-1","context_window":{"used_percentage":60}}`), now)
	if used, ts, ok := readCtx("conv-1"); !ok || used != 60 || ts != now.Unix() {
		t.Errorf("agy-context conv-1 = (%v, %v, %v), want (60, %v, true)", used, ts, ok, now.Unix())
	}
	// Unchanged percentage must not rewrite the file.
	agyLine([]byte(`{"conversation_id":"conv-1","context_window":{"used_percentage":60}}`), now.Add(time.Minute))
	if _, ts, ok := readCtx("conv-1"); !ok || ts != now.Unix() {
		t.Errorf("unchanged percentage rewrote conv-1: ts=%v, want %v", ts, now.Unix())
	}
	// Compaction overwrites 60 -> 25.
	later := now.Add(2 * time.Minute)
	agyLine([]byte(`{"conversation_id":"conv-1","context_window":{"used_percentage":25}}`), later)
	if used, ts, ok := readCtx("conv-1"); !ok || used != 25 || ts != later.Unix() {
		t.Errorf("compacted conv-1 = (%v, %v, %v), want (25, %v, true)", used, ts, ok, later.Unix())
	}
	// Fallback to session_id when conversation_id is empty.
	agyLine([]byte(`{"session_id":"sess-2","context_window":{"used_percentage":42.5}}`), now)
	if used, ts, ok := readCtx("sess-2"); !ok || used != 42.5 || ts != now.Unix() {
		t.Errorf("fallback sess-2 = (%v, %v, %v), want (42.5, %v, true)", used, ts, ok, now.Unix())
	}
	// Ignores empty/unsafe ids, nil used_percentage, and negative used_percentage.
	for _, ignore := range []string{
		`{"context_window":{"used_percentage":50}}`,
		`{"conversation_id":"","session_id":"","context_window":{"used_percentage":50}}`,
		`{"conversation_id":".","context_window":{"used_percentage":50}}`,
		`{"conversation_id":"..","context_window":{"used_percentage":50}}`,
		`{"conversation_id":"../escape","context_window":{"used_percentage":50}}`,
		`{"conversation_id":"a/b","context_window":{"used_percentage":50}}`,
		`{"conversation_id":"a\\b","context_window":{"used_percentage":50}}`,
		`{"conversation_id":"conv-nil","context_window":{}}`,
		`{"conversation_id":"conv-neg","context_window":{"used_percentage":-5}}`,
	} {
		agyLine([]byte(ignore), now)
	}
	if _, _, ok := readCtx("conv-nil"); ok {
		t.Errorf("nil used_percentage was persisted")
	}
	if _, _, ok := readCtx("conv-neg"); ok {
		t.Errorf("negative used_percentage was persisted")
	}
	if entries, _ := os.ReadDir(filepath.Join(cacheDir(), "agy-context")); len(entries) != 2 {
		t.Errorf("expected exactly 2 agy-context files (conv-1, sess-2), got %d", len(entries))
	}
}
