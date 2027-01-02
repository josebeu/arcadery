package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVibeTurns(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	id := "11111111-2222-4333-8444-555555555555"
	if vibeTalked(id) {
		t.Fatal("a new id has not talked")
	}
	dir := filepath.Join(home, ".vibe", "logs", "session", "unified", id)
	put := func(name, text string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("chunks/b.json", `[{"type":"reasoning","id":"r","createdAt":1500,"text":"hidden"},{"type":"message","role":"assistant","id":"a1","createdAt":2000,"content":[{"type":"text","text":"Hello back"}]},{"message":{"role":"tool","content":[{"type":"text","text":"tool"}]}}]`)
	put("chunks/a.json", `[{"type":"message","role":"user","id":"u1","createdAt":1000,"content":[{"type":"text","text":"You are Pan"}]}]`)
	put("journal/1.jsonl", `{"type":"projection_delta","payload":{"delta":[{"op":"append_entry","entry":{"type":"message","role":"user","id":"u2","createdAt":3000,"content":[{"type":"text","text":"And now?"}]}},{"op":"append_entry","entry":{"type":"message","role":"assistant","id":"a1","createdAt":2000,"content":[{"type":"text","text":"Hello back"}]}}]}}`+"\nbroken\n")
	var got []string
	for _, turn := range turnsOf(vibeCLI, id) {
		who := "user"
		if turn.mine {
			who = "vibe"
		}
		got = append(got, who+": "+turn.text)
	}
	if want := "user: You are Pan|vibe: Hello back|user: And now?"; strings.Join(got, "|") != want {
		t.Errorf("got %q, want %q", strings.Join(got, "|"), want)
	}
	if !talked(vibeCLI, id) || vibeTurns("../"+id) != nil {
		t.Error("talked, or an id that is a path")
	}
}

func TestVibeStarts(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	s := sitter{name: "Ada", home: filepath.Join(home, "leads", "ada"), agyRoleText: "ADA ROLE"}
	dir, err := s.vibeRole()
	if err != nil {
		t.Fatal(err)
	}
	if text, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md")); string(text) != "ADA ROLE\n" {
		t.Errorf("role is %q", text)
	}
	ids := map[string]string{vibeCLI: "the-id"}
	args, err := s.commandArgs(vibeCLI, ids, true, "hello")
	if got, want := strings.Join(args, " "), "--approval-policy smart-approve --trust --add-dir "+dir+" --session-id the-id hello"; err != nil || got != want {
		t.Errorf("new: %q, want %q (%v)", got, want, err)
	}
	args, _ = s.commandArgs(vibeCLI, ids, false, "")
	if got := strings.Join(args, " "); !strings.HasSuffix(got, "--resume the-id") || strings.Contains(got, "--session-id") {
		t.Errorf("resumed: %q", got)
	}
	s.home = panDir()
	args, _ = s.commandArgs(vibeCLI, ids, false, "")
	if strings.Contains(strings.Join(args, " "), "--add-dir") {
		t.Errorf("Pan must not get Herdr's manual: %q", args)
	}
}

func TestVibeRunsNoSteps(t *testing.T) {
	r, err := parseOrdered([]byte(`{"harness":{"build":"vibe"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if h := stepHarness(r, "build"); h != claude {
		t.Errorf("build runs on %s", h)
	}
	if _, err := setHarness(r, "review", vibeCLI); err == nil {
		t.Error("a step was set to Vibe")
	}
}
