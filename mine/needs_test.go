package main

import (
	"strings"
	"testing"
	"time"
)

const linked = `{"current": "1.0.0", "versions": [
  {"version": "1.0.0", "status": "current", "specs": [{"id": "A-1", "status": "complete"}]},
  {"version": "1.1.0", "status": "planned", "ready": true, "specs": [{"id": "A-2", "status": "pending", "after": ["A-1"], "touches": ["src/api"]}]},
  {"version": "1.2.0", "status": "planned", "ready": true, "specs": [{"id": "A-3", "status": "pending", "after": ["A-2"], "touches": ["src/ui"]}]},
  {"version": "1.3.0", "status": "planned", "specs": [{"id": "A-4", "status": "pending", "touches": ["src/api/login.go"]}]},
  {"version": "1.4.0", "status": "proposed", "specs": [{"id": "A-5", "status": "pending", "after": ["A-3"], "touches": ["docs"]}]},
  {"version": "1.5.0", "status": "proposed", "specs": [{"id": "A-6", "status": "draft"}]}
]}`

func TestNeeds(t *testing.T) {
	r := load(t, linked)
	if p := problems(r); len(p) > 0 {
		t.Fatal(p)
	}
	if _, err := stage(r, "1.2.0", "build", "", "", false, time.Now(), nil); err == nil || !strings.Contains(err.Error(), "1.1.0 (A-3 comes after A-2)") {
		t.Fatalf("started before what it needs: %v", err)
	}
	if _, err := stage(r, "1.1.0", "build", "", "", false, time.Now(), nil); err != nil {
		t.Fatalf("what it needs has shipped: %v", err)
	}
	got := order(r)
	for _, want := range []string{
		"1.1.0 \n  no spec names another version it needs\n  needed by: 1.2.0, 1.4.0\n  changes the same things as: 1.3.0 (src/api)",
		"1.2.0 \n  needs first: 1.1.0 (A-3 comes after A-2)\n  only 1.4.0 needs it: should that be one version?\n  changes nothing in common with: 1.3.0",
		"can't tell (specs without `touches`): 1.5.0",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestWrongNeeds(t *testing.T) {
	for change, want := range map[string]string{
		`"after": ["A-9"]`: "A-9, which doesn't exist",
		`"after": ["A-5"]`: "only in 1.4.0",
		`"after": ["A-2"]`: "comes after itself",
	} {
		r := load(t, strings.Replace(linked, `"after": ["A-1"]`, change, 1))
		if p := strings.Join(problems(r), "\n"); !strings.Contains(p, want) {
			t.Errorf("%s: want %q in %q", change, want, p)
		}
	}
	// A move that puts a spec before what it needs is seen too.
	r := load(t, linked)
	if _, err := move(r, "A-2", "1.3.0"); err != nil {
		t.Fatal(err)
	}
	if len(problems(r)) == 0 {
		t.Error("the move left 1.2.0 before what it needs")
	}
}

func TestJiraNeedsAndOrder(t *testing.T) {
	const jiraLinked = `{
  "kind": "jira",
  "epics": [{"key": "PAY-10", "name": "Checkout"}],
  "versions": [
    {"version": "PAY-101", "epic": "PAY-10", "name": "Tokenize", "status": "planned", "ready": true, "specs": [{"id": "PAY-101-1", "status": "pending", "touches": ["src/pay.go"]}]},
    {"version": "PAY-102", "epic": "PAY-10", "name": "3DS", "status": "planned", "ready": true, "specs": [{"id": "PAY-102-1", "status": "pending", "after": ["PAY-101-1"], "touches": ["src/3ds.go"]}]}
  ]
}`
	r := load(t, jiraLinked)
	if p := problems(r); len(p) > 0 {
		t.Fatalf("problems: %v", p)
	}
	if got := order(r); !strings.Contains(got, "needs first: PAY-101 (PAY-102-1 comes after PAY-101-1)") {
		t.Errorf("order missing cross-story dependency:\n%s", got)
	}
	if _, err := stage(r, "PAY-102", "build", "", "", false, time.Now(), nil); err == nil || !strings.Contains(err.Error(), "PAY-101") {
		t.Errorf("PAY-102 started before PAY-101: %v", err)
	}
}
