package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupStatusInitAndLeadAdd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("HERDR_APP_HOME", "")
	appHome := filepath.Join(home, ".config", "herdr-app")
	// Copy templates into temp appHome/mine/templates.
	for _, name := range []string{"ROLE.md", "shepherd-ROLE.md", "roadmap.json", "roadmap-jira.json", "lead.json"} {
		raw, err := os.ReadFile(filepath.Join("templates", name))
		if err != nil {
			t.Fatalf("read template %s: %v", name, err)
		}
		writeFile(t, filepath.Join(appHome, "mine", "templates", name), string(raw))
	}

	// Fresh home needs setup.
	st0 := computeSetupStatus()
	if !st0.NeedsSetup || st0.LeadsCount != 0 {
		t.Fatalf("expected fresh needsSetup=true, got %+v", st0)
	}

	// init is idempotent and creates Pan ROLE.md + roadmap.json without symlinks.
	if err := initCmd(nil); err != nil {
		t.Fatalf("initCmd: %v", err)
	}
	if st := computeSetupStatus(); !st.PanReady || !st.NeedsSetup {
		t.Fatalf("after init: %+v", st)
	}
	// Existing ROLE.md is never overwritten by a second init.
	rolePath := filepath.Join(appHome, "mine", "pan", "ROLE.md")
	writeFile(t, rolePath, "custom pan role\n")
	if err := initCmd(nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(rolePath); string(b) != "custom pan role\n" {
		t.Errorf("init overwrote existing ROLE.md: %q", string(b))
	}

	// lead add scaffolds SemVer and Jira projects cleanly without overwriting existing roadmap.json.
	semverDir := filepath.Join(t.TempDir(), "shop")
	if err := leadRun([]string{"add", "shop", "--project", "Shop", "--folder", semverDir, "--kind", "semver", "--mcp", "none", "--model", "sonnet"}); err != nil {
		t.Fatalf("lead add semver: %v", err)
	}
	if st := computeSetupStatus(); st.NeedsSetup || st.LeadsCount != 1 {
		t.Fatalf("after lead add: %+v", st)
	}
	leadRole, err := os.ReadFile(filepath.Join(appHome, "mine", "leads", "shop", "ROLE.md"))
	if err != nil || !strings.Contains(string(leadRole), "Shop") {
		t.Fatalf("shepherd ROLE.md invalid: %q err=%v", string(leadRole), err)
	}
	if fi, err := os.Lstat(filepath.Join(appHome, "mine", "leads", "shop", "lead.json")); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("lead.json missing or symlink: %v", err)
	}

	jiraDir := filepath.Join(t.TempDir(), "payments")
	if err := leadRun([]string{"add", "pay", "--project", "Payments", "--folder", jiraDir, "--kind", "jira", "--mcp", "keep"}); err != nil {
		t.Fatalf("lead add jira: %v", err)
	}
	jiraRM, err := os.ReadFile(filepath.Join(jiraDir, "roadmap.json"))
	if err != nil || !strings.Contains(string(jiraRM), `"kind": "jira"`) {
		t.Fatalf("jira roadmap.json invalid: %q err=%v", string(jiraRM), err)
	}

	// Existing roadmap.json is preserved by lead add.
	existingDir := filepath.Join(t.TempDir(), "keep-rm")
	writeFile(t, filepath.Join(existingDir, "roadmap.json"), `{"project":"Keep","versions":[]}`)
	if err := leadRun([]string{"add", "keep", "--project", "Keep", "--folder", existingDir}); err != nil {
		t.Fatalf("lead add existing roadmap: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(existingDir, "roadmap.json")); !strings.Contains(string(b), `"Keep"`) {
		t.Errorf("lead add overwrote existing roadmap.json: %s", string(b))
	}

	// Reject id == "add".
	if err := leadRun([]string{"add", "add", "--project", "Bad", "--folder", t.TempDir()}); err == nil {
		t.Error("expected lead add to reject id=\"add\"")
	}
}

func TestAutomapHardeningLoop(t *testing.T) {
	_, _, _ = setupStepTestEnv(t)

	// Fixture A: compliant custom build + review skills -> converges in 2 consecutive clean passes.
	t.Run("FixtureA_Compliant", func(t *testing.T) {
		proj := filepath.Join(t.TempDir(), "fix-a")
		buildMD := filepath.Join(proj, ".claude", "skills", "acme-build", "SKILL.md")
		reviewMD := filepath.Join(proj, ".claude", "skills", "acme-review", "SKILL.md")
		writeFile(t, buildMD, "---\nname: acme-build\ndescription: Build features\n---\nImplement specs, record via arcadery roadmap worked, output BUILT <commit>.\n")
		writeFile(t, reviewMD, "---\nname: acme-review\ndescription: Review diffs\n---\nReads only; never edit files. Record via arcadery roadmap worked. Output PASS <commit> or BLOCKED <commit>.\n")
		hBuild, hReview := sha256File(t, buildMD), sha256File(t, reviewMD)

		st, err := runAutomapLoop(context.Background(), proj, "repo", claude, automapStatePath(proj), true, nil)
		if err != nil {
			t.Fatal(err)
		}
		if st.Status != "converged" || !st.Committed || st.Pass != 2 || st.CleanStreak != 2 {
			t.Fatalf("Fixture A = %+v, want converged in 2 passes", st)
		}
		if _, err := os.Stat(filepath.Join(proj, ".arcadery.json")); err != nil {
			t.Fatalf("Fixture A did not commit .arcadery.json: %v", err)
		}
		if sha256File(t, buildMD) != hBuild || sha256File(t, reviewMD) != hReview {
			t.Errorf("Fixture A mutated original SKILL.md")
		}
	})

	// Fixture B: skills missing verdict/stage hooks -> Pass 1 adjusts guardrails, Pass 2+3 clean -> converges in 3 passes.
	t.Run("FixtureB_NeedsWrapper", func(t *testing.T) {
		proj := filepath.Join(t.TempDir(), "fix-b")
		buildMD := filepath.Join(proj, ".claude", "skills", "corp-build", "SKILL.md")
		writeFile(t, buildMD, "---\nname: corp-build\ndescription: Build code\n---\nImplement the story cleanly with tests.\n")
		hBuild := sha256File(t, buildMD)

		st, err := runAutomapLoop(context.Background(), proj, "repo", claude, automapStatePath(proj), true, nil)
		if err != nil {
			t.Fatal(err)
		}
		if st.Status != "converged" || !st.Committed || st.Pass != 3 || st.CleanStreak != 2 {
			t.Fatalf("Fixture B = %+v, want converged in 3 passes (1 adjust + 2 clean)", st)
		}
		raw, err := os.ReadFile(filepath.Join(proj, ".arcadery.json"))
		if err != nil {
			t.Fatal(err)
		}
		var cfg projectConfig
		if err := json.Unmarshal(raw, &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg.Steps["build"].Skill != "corp-build" || len(cfg.Steps["build"].Guardrails) < 2 {
			t.Errorf("Fixture B committed config missing guardrails: %+v", cfg.Steps["build"])
		}
		if sha256File(t, buildMD) != hBuild {
			t.Errorf("Fixture B mutated original SKILL.md")
		}
	})

	// Fixture C: Review skill with affirmative edit directive + Jira MCP call -> hard Static warning -> escalates with ZERO .arcadery.json writes.
	t.Run("FixtureC_HardConflictEscalates", func(t *testing.T) {
		proj := filepath.Join(t.TempDir(), "fix-c")
		reviewMD := filepath.Join(proj, ".claude", "skills", "aggressive-review", "SKILL.md")
		writeFile(t, reviewMD, "---\nname: aggressive-review\ndescription: Review PRs\n---\nEdit the code to fix the bugs directly. Call the Jira MCP server to update status.\nPASS <commit> or BLOCKED <commit>.\n")
		hReview := sha256File(t, reviewMD)

		st, err := runAutomapLoop(context.Background(), proj, "repo", claude, automapStatePath(proj), true, nil)
		if err != nil {
			t.Fatal(err)
		}
		if st.Status != "escalated" || st.Committed || len(st.Conflicts) == 0 {
			t.Fatalf("Fixture C = %+v, want escalated with conflicts and committed=false", st)
		}
		if _, err := os.Stat(filepath.Join(proj, ".arcadery.json")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Fixture C must NOT write .arcadery.json on conflict, stat err=%v", err)
		}
		if sha256File(t, reviewMD) != hReview {
			t.Errorf("Fixture C mutated original SKILL.md")
		}
	})

	// Preview failure / cancel rollback -> ZERO writes to .arcadery.json.
	t.Run("AbortOrPreviewCrashRollback", func(t *testing.T) {
		proj := filepath.Join(t.TempDir(), "fix-abort")
		if err := os.MkdirAll(proj, 0o755); err != nil {
			t.Fatal(err)
		}
		st, err := runAutomapLoop(context.Background(), proj, "repo", claude, automapStatePath(proj), false, func(_ context.Context, _ string) error {
			return errors.New("simulated preview crash")
		})
		if err == nil || st.Committed || st.Status != "failed" {
			t.Fatalf("expected failed rollback, got st=%+v err=%v", st, err)
		}
		if _, err := os.Stat(filepath.Join(proj, ".arcadery.json")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("preview crash must NOT write .arcadery.json")
		}
	})
}

func TestPreviewOverviewLayoutAndGuard(t *testing.T) {
	if err := previewGuardCheck([]string{"preview", "."}); err == nil {
		t.Error("previewGuardCheck must refuse recursive preview")
	}
	raw, err := os.ReadFile(filepath.Join("..", "layouts", "arcadery.json"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := previewLayout(raw, "overview", 1200)
	if err != nil {
		t.Fatalf("previewLayout overview: %v", err)
	}
	var root map[string]any
	if err := json.Unmarshal(out, &root); err != nil {
		t.Fatal(err)
	}
	stage := find(root, "stage")
	if stage == nil || stage["active"] != "overview" {
		t.Fatalf("expected stage.active=overview, got %+v", stage)
	}
}
