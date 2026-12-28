package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLead(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "leads", "alpha")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{filepath.Join(root, "orchestrator.md"): "rules", filepath.Join(home, "ROLE.md"): "role", filepath.Join(home, "MEMORY.md"): "facts"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p, err := leadPrompt(root, home)
	if err != nil || !strings.HasPrefix(p, "rules\n\nrole\n\nfacts\n\n") {
		t.Fatal(p, err)
	}
	l := lead{Name: "Alpha", Model: "m", Effort: "high"}
	a1, err := leadArgs(l, "x", true, home, p)
	if err != nil {
		t.Fatal(err)
	}
	if a := strings.Join(a1, " "); !strings.HasPrefix(a, "--resume x ") || !strings.Contains(a, " --model m --effort high") || !strings.HasSuffix(a, " --strict-mcp-config --mcp-config {\"mcpServers\":{}}") {
		t.Error(a)
	}
	a2, err := leadArgs(lead{}, "x", false, home, p)
	if err != nil {
		t.Fatal(err)
	}
	if a := strings.Join(a2, " "); !strings.HasPrefix(a, "--session-id x ") || strings.Contains(a, "--model") {
		t.Error(a)
	}
	if leadRun([]string{"../jack"}) == nil {
		t.Error("left its folder")
	}
}
