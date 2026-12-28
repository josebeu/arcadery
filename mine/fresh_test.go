package main

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Pan leaves his conversation only right after writing the handover, and can take it back.
func TestLeaveTalk(t *testing.T) {
	home := t.TempDir()
	hand, session := filepath.Join(home, "HANDOFF.md"), filepath.Join(home, ".session")
	os.WriteFile(session, []byte("old"), 0o600)
	if _, err := leaveTalk(home, time.Now()); err == nil {
		t.Fatal("left without a handover")
	}
	os.WriteFile(hand, []byte("x"), 0o600)
	if _, err := leaveTalk(home, time.Now().Add(time.Hour)); err == nil || !strings.Contains(err.Error(), "rewrite it") {
		t.Fatalf("left on an old handover: %v", err)
	}
	if !fileExists(session) {
		t.Fatal("a refusal took the conversation")
	}
	back, err := leaveTalk(home, time.Now())
	if err != nil || fileExists(session) {
		t.Fatalf("still on the old conversation: %v", err)
	}
	back()
	if b, _ := os.ReadFile(session); string(b) != "old" {
		t.Fatalf("not taken back: %q", b)
	}
}

// A new conversation on Claude Code is told to read the handover; one that goes on is told nothing.
func TestNewTalkReadsHandover(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	home := filepath.Join(root, "sitter")
	os.MkdirAll(home, 0o755)
	os.MkdirAll(filepath.Join(root, ".config", "herdr-app", "mine"), 0o755)
	os.WriteFile(filepath.Join(home, "HANDOFF.md"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(home, ".ran-on"), []byte(claude+"\n"), 0o600)
	s := sitter{name: "Pan", home: home, folder: home, claude: panArgs}
	c, err := s.next()
	if err != nil {
		t.Fatal(err)
	}
	if last := c.Args[len(c.Args)-1]; !strings.Contains(last, "HANDOFF.md first") {
		t.Fatalf("not told: %q", last)
	}
	id, _ := os.ReadFile(filepath.Join(home, ".session"))
	talk := filepath.Join(root, ".claude", "projects", "x")
	os.MkdirAll(talk, 0o755)
	os.WriteFile(filepath.Join(talk, strings.TrimSpace(string(id))+".jsonl"), []byte("{}"), 0o600)
	if c, err = s.next(); err != nil || strings.Contains(strings.Join(c.Args, " "), "HANDOFF.md first") {
		t.Fatalf("told again: %v %v", c, err)
	}
}

// Pan runs the restart from inside his own agent: it must still be found.
func TestKidsOfFindsAncestor(t *testing.T) {
	if kids := kidsOf(os.Getppid()); !slices.Contains(kids, strconv.Itoa(os.Getpid())) {
		t.Fatalf("this process is not among its parent's children: %v", kids)
	}
}
