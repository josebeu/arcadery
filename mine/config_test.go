package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestConfigMCPAndPrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	// 1) mcp: "none" (and omitted) produces strict empty mcpServers.
	for _, cfg := range []projectConfig{{}, {MCP: "none"}} {
		args, err := mcpArgs(cfg, home)
		if err != nil {
			t.Fatalf("mcpArgs(%+v) error: %v", cfg, err)
		}
		want := []string{"--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`}
		if !slices.Equal(args, want) {
			t.Errorf("mcpArgs(%+v) = %q, want %q", cfg, args, want)
		}
	}

	// 2) mcp: "keep" omits --strict-mcp-config and --mcp-config.
	args, err := mcpArgs(projectConfig{MCP: "keep"}, home)
	if err != nil || len(args) != 0 {
		t.Fatalf("mcp=keep got args=%q err=%v, want empty nil", args, err)
	}

	// 3) Relative mcp path resolves relative to the declaring file (.arcadery.json).
	proj := filepath.Join(home, "proj")
	jiraFile := filepath.Join(proj, "jira-mcp.json")
	writeFile(t, jiraFile, `{"mcpServers":{"jira":{"command":"npx","args":["jira-mcp"]}}}`)
	writeFile(t, filepath.Join(proj, ".arcadery.json"), `{"mcp":"./jira-mcp.json"}`)

	leadHome := filepath.Join(home, ".config", "herdr-app", "mine", "leads", "ada")
	writeFile(t, filepath.Join(leadHome, "lead.json"), `{"name":"Ada","folder":"`+proj+`","mcp":"keep"}`)

	l := lead{Name: "Ada", Folder: proj, MCP: "keep"}
	largs, err := leadArgs(l, "sess-1", false, leadHome, "prompt")
	if err != nil {
		t.Fatalf("leadArgs with .arcadery.json override failed: %v", err)
	}
	wantPair := []string{"--strict-mcp-config", "--mcp-config", jiraFile}
	joined := strings.Join(largs, " ")
	if !strings.Contains(joined, strings.Join(wantPair, " ")) {
		t.Errorf(".arcadery.json did not override lead.json with resolved path:\n  got:  %s\n  want: %s", joined, strings.Join(wantPair, " "))
	}

	// 4) Inline mcpServers serializes to --strict-mcp-config --mcp-config <json>.
	inlineArgs, err := mcpArgs(projectConfig{
		MCPServers: map[string]any{"jira": map[string]any{"command": "jira-mcp"}},
	}, proj)
	if err != nil {
		t.Fatalf("inline mcpServers failed: %v", err)
	}
	if len(inlineArgs) != 3 || inlineArgs[0] != "--strict-mcp-config" || inlineArgs[1] != "--mcp-config" || !strings.Contains(inlineArgs[2], `"jira"`) {
		t.Errorf("unexpected inline mcpServers args: %q", inlineArgs)
	}

	// 5) Missing MCP file returns a non-nil error before spawn.
	if _, err := mcpArgs(projectConfig{MCP: "./missing-mcp.json"}, proj); err == nil {
		t.Error("expected error for missing MCP file")
	}

	// 6) Mutually exclusive mcp + mcpServers returns a non-nil error before spawn.
	if _, err := mcpArgs(projectConfig{MCP: "keep", MCPServers: map[string]any{"a": map[string]any{}}}, proj); err == nil {
		t.Error("expected error when both mcp and mcpServers are set")
	}
	writeFile(t, filepath.Join(proj, ".arcadery.json"), `{"mcp":"keep","mcpServers":{"a":{}}}`)
	if _, err := leadArgs(l, "sess-1", false, leadHome, "prompt"); err == nil {
		t.Error("leadArgs should fail loudly when .arcadery.json sets both mcp and mcpServers")
	}

	// 7) Pan config.json fail-loud on bad MCP file.
	panHome := filepath.Join(home, ".config", "herdr-app", "mine", "pan")
	writeFile(t, filepath.Join(panHome, "config.json"), `{"mcp":"./does-not-exist.json"}`)
	if _, err := panArgs("sess-pan", true); err == nil {
		t.Error("panArgs should fail loudly on missing mcp config file")
	}
	// Valid pan config with mcp: keep omits --strict-mcp-config.
	writeFile(t, filepath.Join(panHome, "config.json"), `{"mcp":"keep","model":"corp-claude-v4"}`)
	pargs, err := panArgs("sess-pan", true)
	if err != nil {
		t.Fatalf("panArgs valid config failed: %v", err)
	}
	if slices.Contains(pargs, "--strict-mcp-config") {
		t.Errorf("panArgs with mcp=keep should omit --strict-mcp-config: %q", pargs)
	}
	if !slices.Contains(pargs, "corp-claude-v4") {
		t.Errorf("panArgs with model should include --model corp-claude-v4: %q", pargs)
	}
	os.Remove(filepath.Join(panHome, "config.json"))
}

func TestModeLabelsAndAliases(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("HERDR_APP_HOME", "")
	panHome := filepath.Join(home, ".config", "herdr-app", "mine", "pan")
	writeFile(t, filepath.Join(panHome, "config.json"), `{"model":"sonnet","keepKey":true}`)

	// Defaults when unconfigured.
	labels, custom := effectiveModeLabels()
	if labels[barrageWay] != "Pipeline" || labels[flockWay] != "Multi-Harness" || labels[soloWay] != "Single-Harness" {
		t.Fatalf("unexpected default labels: %+v", labels)
	}
	if custom[barrageWay] || custom[flockWay] || custom[soloWay] {
		t.Fatalf("expected all custom=false initially: %+v", custom)
	}

	// Custom label persists without clobbering sibling keys.
	if err := mode([]string{"label", "barrage", "Auto Flow"}); err != nil {
		t.Fatalf("mode label set: %v", err)
	}
	labels, custom = effectiveModeLabels()
	if labels[barrageWay] != "Auto Flow" || !custom[barrageWay] {
		t.Fatalf("after set: labels=%+v custom=%+v", labels, custom)
	}
	raw, _ := os.ReadFile(filepath.Join(panHome, "config.json"))
	if !strings.Contains(string(raw), `"keepKey": true`) || !strings.Contains(string(raw), `"model": "sonnet"`) {
		t.Errorf("sibling keys clobbered: %s", string(raw))
	}

	// Validation rejects empty, >32 runes, and control chars.
	for _, bad := range []string{"", "   ", "bad\nlabel", "123456789012345678901234567890123"} {
		if err := mode([]string{"label", "barrage", bad}); err == nil {
			t.Errorf("expected rejection for %q", bad)
		}
	}

	// Reset single & reset all.
	if err := mode([]string{"label", "flock", "Team"}); err != nil {
		t.Fatal(err)
	}
	if err := mode([]string{"label", "barrage", "--reset"}); err != nil {
		t.Fatal(err)
	}
	labels, _ = effectiveModeLabels()
	if labels[barrageWay] != "Pipeline" || labels[flockWay] != "Team" {
		t.Fatalf("after single reset: %+v", labels)
	}
	if err := mode([]string{"label", "--reset-all"}); err != nil {
		t.Fatal(err)
	}
	labels, _ = effectiveModeLabels()
	if labels[flockWay] != "Multi-Harness" {
		t.Fatalf("after reset-all: %+v", labels)
	}

	// Aliases normalize to canonical slugs in mine/mode.
	for alias, want := range map[string]string{
		"pipeline":       barrageWay,
		"multi-harness":  flockWay,
		"single-harness": soloWay,
		"barrage":        barrageWay,
	} {
		if err := mode([]string{alias}); err != nil {
			t.Fatalf("mode %s: %v", alias, err)
		}
		if got := modeSet(); got != want {
			t.Fatalf("mode %s -> modeSet() = %q, want %q", alias, got, want)
		}
	}
}
