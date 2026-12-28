package main

import (
	"testing"
	"time"
)

func TestElsewhere(t *testing.T) {
	now := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		said string
		ago  time.Duration
		want string
	}{{"working", 0, "working"}, {"waiting", 0, "blocked"}, {"done", time.Hour, "done"}, {"done", 48 * time.Hour, "idle"}, {"", 48 * time.Hour, "idle"}} {
		if got := state(c.said, now.Add(-c.ago), now); got != c.want {
			t.Errorf("state(%q, %v) = %q, want %q", c.said, c.ago, got, c.want)
		}
	}
	list, err := parseOrca([]byte(`{"result":{"agents":[{"orcaSessionId":"a","agent":"codex","state":"working","workspace":"w","worktreeId":"folder:1","updatedAt":1}]}}`), now)
	if err != nil || len(list) != 1 || list[0].Title != "w" || list[0].State != "working" {
		t.Fatal(list, err)
	}
	o, ok := agyOutside(agyRow{ID: "x", Title: "T", At: "2026-12-12 07:00:00.5+00:00", Folders: `["file:///"]`, Status: "CASCADE_RUN_STATUS_IDLE"}, false, now)
	if !ok || o.State != "done" || o.Folder != "/" || o.Argv != nil {
		t.Fatal(o, ok)
	}
}
