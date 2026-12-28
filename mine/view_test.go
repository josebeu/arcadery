package main

import (
	"encoding/json"
	"testing"
)

func TestAddPan(t *testing.T) {
	var root map[string]any
	json.Unmarshal([]byte(`{"type":"column","children":[{"id":"stage","type":"stack","children":[{"id":"main"}]}]}`), &root)
	if changed, err := addPan(root, "pan"); !changed || err != nil {
		t.Fatal(changed, err)
	}
	if v := find(root, "pan-view"); v == nil || len(v["children"].([]any)) != 2 {
		t.Error("no whole view", v)
	}
	if changed, _ := addPan(root, "pan"); changed {
		t.Error("added twice")
	}
	if _, err := addPan(map[string]any{}, "pan"); err == nil {
		t.Error("no stage should be an error")
	}
}

func TestPanViewLegacyTerminal(t *testing.T) {
	var root map[string]any
	json.Unmarshal([]byte(`{"type":"column","children":[{"id":"stage","type":"stack","children":[{"id":"main"}]}]}`), &root)
	// During upgrade when legacy "jack" terminal is still live, pan-terminal binds to "jack" and doesn't loop.
	if changed, err := addPan(root, "jack"); !changed || err != nil {
		t.Fatalf("expected bind to legacy jack: changed=%v err=%v", changed, err)
	}
	term := find(root, "pan-terminal")
	if term == nil {
		t.Fatal("missing pan-terminal")
	}
	if got := term["content"].(map[string]any)["terminal"]; got != "jack" {
		t.Fatalf("terminal = %v, want jack", got)
	}
	if changed, err := addPan(root, "jack"); changed || err != nil {
		t.Fatalf("re-running with same legacy terminal should not loop: changed=%v err=%v", changed, err)
	}
	// Once Pan restarts as "pan", addPan updates the binding cleanly without duplicating the block.
	if changed, err := addPan(root, "pan"); !changed || err != nil {
		t.Fatalf("expected rebind to pan: changed=%v err=%v", changed, err)
	}
	if got := find(root, "pan-terminal")["content"].(map[string]any)["terminal"]; got != "pan" {
		t.Fatalf("terminal = %v, want pan", got)
	}
	if changed, err := addPan(root, "pan"); changed || err != nil {
		t.Fatalf("idempotent re-run on pan failed: changed=%v err=%v", changed, err)
	}
}
