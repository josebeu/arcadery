package main

import (
	"testing"
	"time"
)

func TestUnderBots(t *testing.T) {
	now := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	at := now.Add(-time.Hour)
	all := underBots([]Outside{{ID: "home", State: "idle"}, {ID: "other", State: "idle"}},
		[]botChat{{Bot: "Ada", ID: "run", Title: "Alpha · Run 5", Updated: at.UnixMilli()}, {Bot: "Ada", ID: "home", Home: true}, {Bot: "Ada", ID: "old", Updated: 1}, {Bot: "Ada", ID: "w9", Title: "Review", Updated: at.UnixMilli()}},
		[]workerRow{{ID: "w9", Title: "Review", State: "succeeded"}, {ID: "w1", Chat: "run", State: "started", Updated: at.Format(time.RFC3339)}, {ID: "w2", Chat: "run", State: "failed", Updated: "2026-12-12 07:00:00"}, {ID: "w3", Chat: "home", State: "succeeded", Updated: "2026-12-12 07:00:00"}}, now)
	ada := all[0]
	if ada.State != "working" || ada.Project != "Alpha" || len(ada.Kids) != 1 || ada.Kids[0].Title != "Run 5" || ada.Kids[0].State != "working" || ada.Kids[0].Kids != nil {
		t.Fatalf("%+v", ada)
	}
	if all[1].Bot != "" || all[1].Kids != nil {
		t.Errorf("%+v", all[1])
	}
}
