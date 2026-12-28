package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The flow must describe the flags a session really gets: Codex has no --add-dir (it grants
// write access to the main checkout), Antigravity keeps its own.
func TestHarnessDetailsAddDir(t *testing.T) {
	for _, step := range []string{"build", "review"} {
		for harness, want := range map[string]bool{codexCLI: false, agy: true} {
			_, isolation, _ := harnessDetails(step, harness)
			if got := slices.Contains(isolation, "--add-dir <project>"); got != want {
				t.Errorf("%s %s lists --add-dir: %v, want %v: %q", harness, step, got, want, isolation)
			}
		}
	}
}

// Codex reviews and does nothing else, and the flow says why.
func TestHarnessDetailsCodexReviewOnly(t *testing.T) {
	_, isolation, unlimited := harnessDetails("review", codexCLI)
	for _, want := range []string{"-s workspace-write", "-c sandbox_workspace_write.network_access=true"} {
		if !slices.Contains(isolation, want) {
			t.Errorf("codex review isolation lacks %s: %q", want, isolation)
		}
	}
	said := strings.Join(unlimited, "\n")
	for _, want := range []string{"build", "git commit", "test", "headless Chrome"} {
		if !strings.Contains(said, want) {
			t.Errorf("codex limits don't mention %q: %q", want, unlimited)
		}
	}
}

func TestBuildFlowSpecReadsLiveConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	base := filepath.Join(home, ".config", "herdr-app", "mine")
	writeFile(t, filepath.Join(base, "worker-rules.md"), "# Rules\n- Rule one\n- Rule two\n")
	writeFile(t, filepath.Join(base, "skills", "adversarial-review", "SKILL.md"), "# Review\nline 2\n")
	writeFile(t, filepath.Join(base, "skills", "humanizer", "SKILL.md"), "# Humanizer\n")
	writeFile(t, filepath.Join(base, "skills", "build-spec", "SKILL.md"), "# Build\n")
	writeFile(t, filepath.Join(base, "on"), "agy\n")

	proj := t.TempDir()
	writeFile(t, filepath.Join(proj, "roadmap.json"), `{"harness":{"build":"agy","review":"grok","test":"claude"}}`)
	writeFile(t, filepath.Join(home, ".grok", "config.toml"), "[models]\ndefault = \"grok-4.7\"\nallowed_models = [\"grok-4.7\"]\n")

	spec := buildFlowSpec(proj)
	if len(spec.Steps) != 7 {
		t.Fatalf("steps = %d, want 7", len(spec.Steps))
	}
	if len(spec.Gates) < 6 {
		t.Fatalf("gates = %d, want >= 6", len(spec.Gates))
	}
	if len(spec.Engine) != 4 {
		t.Fatalf("engine = %d, want 4", len(spec.Engine))
	}
	if spec.WorkerRules.Lines != 3 {
		t.Fatalf("workerRules lines = %d, want 3", spec.WorkerRules.Lines)
	}
	if spec.Limits.RoundsMost != roundsMost || spec.Limits.StopMost != stopMost {
		t.Fatalf("limits mismatch: %+v", spec.Limits)
	}
	byKey := map[string]flowStep{}
	for _, s := range spec.Steps {
		byKey[s.Key] = s
	}
	if byKey["build"].Harness != agy || byKey["review"].Harness != grokCLI || byKey["test"].Harness != claude {
		t.Fatalf("harnesses mismatch: build=%s review=%s test=%s", byKey["build"].Harness, byKey["review"].Harness, byKey["test"].Harness)
	}
	if len(byKey["review"].Skills) != 2 || byKey["review"].Skills[1].Name != "humanizer" || !byKey["review"].Skills[1].Exists {
		t.Fatalf("review skills missing humanizer: %+v", byKey["review"].Skills)
	}
	if spec.Preflight[0].Status != "ok" {
		t.Fatalf("expected grok preflight ok, got %q", spec.Preflight[0].Status)
	}
	foundCodex, foundOC := false, false
	for _, chk := range spec.Preflight {
		if chk.Harness == "codex" && strings.Contains(chk.Rule, "enabled for review") && strings.Contains(chk.Rule, "build blocked") {
			foundCodex = true
		}
		if chk.Harness == "opencode" && chk.Name == "Splash /v1/models" {
			foundOC = true
		}
	}
	if !foundCodex {
		t.Fatalf("missing codex runner support preflight check in %+v", spec.Preflight)
	}
	if !foundOC {
		t.Fatalf("missing opencode Splash /v1/models preflight check in %+v", spec.Preflight)
	}
	if got := modelFor(opencodeCLI, false); got != "splash/unsloth/Qwen4-35B-A3B-GGUF:UD-IQ4_XS" {
		t.Fatalf("modelFor(opencode) = %q, want splash/unsloth/Qwen4-35B-A3B-GGUF:UD-IQ4_XS", got)
	}
	if os.Getenv("HOME") != home {
		t.Fatalf("HOME mutated")
	}
}
