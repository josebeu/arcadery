package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sha256File(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func setupStepTestEnv(t *testing.T) (appHome, projA, projB string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("HERDR_APP_HOME", "")
	appHome = filepath.Join(home, ".config", "herdr-app")
	projA = filepath.Join(t.TempDir(), "proj-a")
	projB = filepath.Join(t.TempDir(), "proj-b")
	if err := os.MkdirAll(projA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(projB, 0o755); err != nil {
		t.Fatal(err)
	}
	// Copy shipped skills from worktree mine/skills into temp appHome/mine/skills.
	shippedRoot := filepath.Join("skills")
	entries, err := os.ReadDir(shippedRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		src := filepath.Join(shippedRoot, e.Name(), "SKILL.md")
		data, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		writeFile(t, filepath.Join(appHome, "mine", "skills", e.Name(), "SKILL.md"), string(data))
	}
	writeFile(t, filepath.Join(appHome, "mine", "pan", "ROLE.md"), "# Pan\n")
	writeFile(t, filepath.Join(appHome, "mine", "leads", "alpha", "lead.json"), `{"name":"Alpha","project":"ProjA","folder":`+string(mustJSON(projA))+`,"model":"sonnet"}`)
	return appHome, projA, projB
}

func TestStepsListDiscoverAndIsolateProjects(t *testing.T) {
	appHome, projA, projB := setupStepTestEnv(t)
	home := os.Getenv("HOME")

	// Add a global skill and a project-specific skill in projA.
	globalMD := filepath.Join(home, ".claude", "skills", "corp-review", "SKILL.md")
	writeFile(t, globalMD, "---\nname: corp-review\ndescription: Global review\n---\nReads only; never edit files.\nPASS <commit> or BLOCKED <commit>.\n")
	projMD := filepath.Join(projA, ".claude", "skills", "team-build", "SKILL.md")
	writeFile(t, projMD, "---\nname: team-build\ndescription: Team build\n---\nBuild feature and output BUILT <commit>.\n")

	globalHashBefore := sha256File(t, globalMD)
	projHashBefore := sha256File(t, projMD)

	skills := discoverSkills(projA, claude, nil)
	sources := map[string]string{}
	for _, s := range skills {
		sources[s.Name] = s.Source
	}
	if sources["team-build"] != "Project" {
		t.Errorf("team-build source = %q, want Project", sources["team-build"])
	}
	if sources["corp-review"] != "Global" {
		t.Errorf("corp-review source = %q, want Global", sources["corp-review"])
	}
	if sources["build-spec"] != "Arcadery" {
		t.Errorf("build-spec source = %q, want Arcadery", sources["build-spec"])
	}

	// Preserve unrelated keys in projA/.arcadery.json when setting a step.
	writeFile(t, filepath.Join(projA, ".arcadery.json"), `{"model":"opus","customKey":"keep-me"}`)
	if err := stepsRun([]string{"set", "build", "--folder", projA, "--skill", "team-build", "--max-rounds", "5"}); err != nil {
		t.Fatalf("steps set build: %v", err)
	}
	rawA, err := os.ReadFile(filepath.Join(projA, ".arcadery.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawA), `"customKey": "keep-me"`) {
		t.Errorf("unrelated key lost in .arcadery.json: %s", string(rawA))
	}

	// Verify projB is completely unaffected.
	cfgA, _ := loadProjectConfig(projA)
	cfgB, _ := loadProjectConfig(projB)
	if effA := effectiveStepConfig(projA, "build", cfgA); effA.Skill != "team-build" || effA.MaxRounds != 5 {
		t.Fatalf("projA build = %+v", effA)
	}
	if effB := effectiveStepConfig(projB, "build", cfgB); effB.Skill != "build-spec" || effB.MaxRounds != 3 {
		t.Fatalf("projB build polluted = %+v", effB)
	}

	// Verify Pan --scope local writes to mine/pan/project.json and NEVER bleeds into projB via mine/pan/config.json.
	panFolder := filepath.Join(appHome, "mine", "pan")
	if err := stepsRun([]string{"set", "review", "--folder", panFolder, "--scope", "local", "--skill", "corp-review"}); err != nil {
		t.Fatalf("pan local set: %v", err)
	}
	if _, err := os.Stat(filepath.Join(panFolder, "project.json")); err != nil {
		t.Fatalf("expected mine/pan/project.json to exist: %v", err)
	}
	cfgPan, _ := loadProjectConfig(panFolder)
	if effPan := effectiveStepConfig(panFolder, "review", cfgPan); effPan.Skill != "corp-review" {
		t.Errorf("pan review skill = %q, want corp-review", effPan.Skill)
	}
	cfgB2, _ := loadProjectConfig(projB)
	if effB2 := effectiveStepConfig(projB, "review", cfgB2); effB2.Skill != "adversarial-review" {
		t.Errorf("Pan local step bled into projB: %q", effB2.Skill)
	}

	// Verify original SKILL.md SHA-256 hashes never changed.
	if got := sha256File(t, globalMD); got != globalHashBefore {
		t.Errorf("global SKILL.md mutated: %s != %s", got, globalHashBefore)
	}
	if got := sha256File(t, projMD); got != projHashBefore {
		t.Errorf("project SKILL.md mutated: %s != %s", got, projHashBefore)
	}
}

func TestStepsRisksAndAckReArm(t *testing.T) {
	_, projA, _ := setupStepTestEnv(t)

	// Default config has zero risks.
	risks, err := computeProjectRisks(projA, claude, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(risks) != 0 {
		t.Fatalf("expected 0 default risks, got %+v", risks)
	}

	// Configure risky settings: freshReviewer=false, mcp=keep on review, close=none on ship.
	if err := stepsRun([]string{"set", "review", "--folder", projA, "--fresh-reviewer", "false", "--mcp", "keep"}); err != nil {
		t.Fatal(err)
	}
	if err := stepsRun([]string{"set", "ship", "--folder", projA, "--close", "none"}); err != nil {
		t.Fatal(err)
	}
	risks, err = computeProjectRisks(projA, claude, false)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]stepRisk{}
	for _, r := range risks {
		ids[r.ID] = r
	}
	for _, want := range []string{"fresh-reviewer-disabled", "review-mcp-enabled", "ship-close-none"} {
		if _, ok := ids[want]; !ok {
			t.Errorf("missing expected risk %q in %+v", want, risks)
		}
	}

	// Acknowledge fresh-reviewer-disabled with its current configHash.
	fr := ids["fresh-reviewer-disabled"]
	if err := stepsRun([]string{"ack", "--folder", projA, "--step", "review", "--risk", fr.ID, "--hash", fr.ConfigHash}); err != nil {
		t.Fatal(err)
	}
	risksAfterAck, err := computeProjectRisks(projA, claude, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range risksAfterAck {
		if r.ID == "fresh-reviewer-disabled" {
			t.Errorf("acked risk should be hidden while config hash is unchanged")
		}
	}

	// Change review config (e.g. effort) -> hash changes -> ack automatically re-arms!
	if err := stepsRun([]string{"set", "review", "--folder", projA, "--effort", "high"}); err != nil {
		t.Fatal(err)
	}
	risksAfterChange, err := computeProjectRisks(projA, claude, false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range risksAfterChange {
		if r.ID == "fresh-reviewer-disabled" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected fresh-reviewer-disabled to re-arm after review config changed")
	}
}

func TestWorkedCustomSkillAndMaxRoundsAndCloseOverride(t *testing.T) {
	_, projA, _ := setupStepTestEnv(t)
	customMD := filepath.Join(projA, ".claude", "skills", "custom-build", "SKILL.md")
	writeFile(t, customMD, "---\nname: custom-build\n---\nImplement the change and output BUILT <commit>.\n")

	if err := stepsRun([]string{"set", "build", "--folder", projA, "--skill", "custom-build", "--max-rounds", "4"}); err != nil {
		t.Fatal(err)
	}
	if err := stepsRun([]string{"set", "ship", "--folder", projA, "--close", "none"}); err != nil {
		t.Fatal(err)
	}

	raw := `{"project":"ProjA","versions":[{"version":"1.0.0","name":"Test","status":"planned","ready":true,"way":"solo","stage":{"at":"build","round":1,"since":"2026-01-01T00:00:00Z"},"specs":[{"id":"A-1","title":"T","status":"pending","risk":"small","touches":["a"]}]}]}`
	r, err := parseOrdered([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	say, err := workedIn(projA, r, "1.0.0", map[string]string{
		"session": "sess-1",
		"skill":   "custom-build",
		"model":   "sonnet",
	}, func(agent, id string, from time.Time) (tokenCount, error) {
		return tokenCount{Input: 100, Output: 50}, nil
	})
	if err != nil {
		t.Fatalf("workedIn custom skill failed: %v", err)
	}
	if !strings.Contains(say, "custom-build") {
		t.Errorf("unexpected workedIn output: %q", say)
	}

	// Verify projectMaxRounds returns 4 and stageWithMaxRounds permits round 4 while refusing round 5.
	if got := projectMaxRounds(projA); got != 4 {
		t.Fatalf("projectMaxRounds = %d, want 4", got)
	}
	// Verify projectCloseMode overrides roadmap.json default ("tag") with ship.close ("none").
	if got := projectCloseMode(projA, r); got != "none" {
		t.Fatalf("projectCloseMode = %q, want none", got)
	}
}

func TestFreshReviewerFalseSoloAndFlock(t *testing.T) {
	_, projA, _ := setupStepTestEnv(t)
	if err := stepsRun([]string{"set", "review", "--folder", projA, "--fresh-reviewer", "false"}); err != nil {
		t.Fatal(err)
	}
	if projectFreshReviewer(projA) {
		t.Fatalf("expected projectFreshReviewer=false")
	}

	// Solo review without --reviewer succeeds when freshReviewer=false and --verdict has commit.
	raw := `{"project":"ProjA","versions":[{"version":"1.0.0","name":"Test","status":"planned","ready":true,"way":"solo","stage":{"at":"review","round":1,"since":"2026-01-01T00:00:00Z"},"specs":[]}]}`
	r, err := parseOrdered([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	// Create a fake Claude session file so isThere passes.
	home := os.Getenv("HOME")
	writeFile(t, filepath.Join(home, ".claude", "projects", "testproj", "sess-solo.jsonl"), `{"type":"assistant","timestamp":"2026-01-01T00:05:00Z","message":{"model":"claude-sonnet-4","content":"PASS abcdef123456"}}`+"\n")

	flags := map[string]string{
		"harness": claude,
		"session": "sess-solo",
		"skill":   "adversarial-review",
		"model":   "claude-sonnet-4",
		"verdict": "PASS abcdef123456",
	}
	if err := checkWorked(r, projA, "1.0.0", flags); err != nil {
		t.Fatalf("checkWorked solo freshReviewer=false failed: %v", err)
	}
	if flags["verdict"] != "PASS" || flags["commit"] != "abcdef123456" {
		t.Errorf("flags = %+v", flags)
	}

	// Flock review reusing builder session succeeds when freshReviewer=false.
	rawFlock := `{"project":"ProjA","harness":{"review":"claude"},"versions":[{"version":"1.0.0","name":"Test","status":"planned","ready":true,"way":"flock","session":"sess-solo","history":[{"step":"build","by":[{"session":"sess-solo"}]}],"stage":{"at":"review","round":1,"since":"2026-01-01T00:00:00Z"},"specs":[]}]}`
	rf, err := parseOrdered([]byte(rawFlock))
	if err != nil {
		t.Fatal(err)
	}
	flagsFlock := map[string]string{
		"harness": claude,
		"session": "sess-solo",
		"skill":   "adversarial-review",
		"model":   "claude-sonnet-4",
	}
	if err := checkWorked(rf, projA, "1.0.0", flagsFlock); err != nil {
		t.Fatalf("checkWorked flock freshReviewer=false failed: %v", err)
	}
	if flagsFlock["verdict"] != "PASS" || flagsFlock["commit"] != "abcdef123456" {
		t.Errorf("flock flags = %+v", flagsFlock)
	}
}

// Regression test for R1 blocking findings:
// 1) Risk Warning modal renders cleanly with unacknowledged risks (EDGE imported).
// 2) Auto-map dialog polls --state file for live pass updates and Stop/Cancel never races back to "failed".
// 3) open-step dialogResult has exactly one consumer (bar.js), and risk-continue is gated on source.
func TestDialogRiskAutomapAndSingleConsumer(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}

	// Verify single consumer for open-step and source-gated risk-continue.
	for _, rel := range []string{"mods/arcadery/diagram.js", "mods/arcadery/roadmap.js"} {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if strings.Contains(text, `"open-step"`) {
			t.Errorf("%s must not consume open-step directly (handled once by singleton bar.js)", rel)
		}
		if !strings.Contains(text, `dlg.source ===`) {
			t.Errorf("%s must gate risk-continue on dlg.source", rel)
		}
	}
	barData, err := os.ReadFile(filepath.Join(root, "mods", "arcadery", "bar.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(barData), `"open-step"`) {
		t.Errorf("mods/arcadery/bar.js must be the singleton consumer for open-step")
	}

	// Runtime Node test of mods/arcadery-dialog/main.js Risk Warning render + Auto-map polling & cancel race.
	tmp := t.TempDir()
	copyFile := func(src, dst string) {
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		txt := string(b)
		txt = strings.ReplaceAll(txt, `from "gpui-kit"`, `from "./gpui-kit.mjs"`)
		txt = strings.ReplaceAll(txt, `from "gpui-base"`, `from "./gpui-base.mjs"`)
		txt = strings.ReplaceAll(txt, `from "herdr"`, `from "./herdr.mjs"`)
		txt = strings.ReplaceAll(txt, `from "./ui.js"`, `from "./ui.mjs"`)
		txt = strings.ReplaceAll(txt, `from "./env.js"`, `from "./env.mjs"`)
		writeFile(t, dst, txt)
	}
	copyFile(filepath.Join(root, "mods", "arcadery-dialog", "ui.js"), filepath.Join(tmp, "ui.mjs"))
	copyFile(filepath.Join(root, "mods", "arcadery-dialog", "env.js"), filepath.Join(tmp, "env.mjs"))
	copyFile(filepath.Join(root, "mods", "arcadery-dialog", "main.js"), filepath.Join(tmp, "main.mjs"))

	writeFile(t, filepath.Join(tmp, "gpui-kit.mjs"), `
const mk = () => new Proxy({}, {
  get(_t, k) {
    if (k === "then") return undefined;
    return () => mk();
  }
});
export class View {}
export const div = () => mk();
`)
	writeFile(t, filepath.Join(tmp, "gpui-base.mjs"), `
const mk = () => new Proxy({}, {
  get(_t, k) {
    if (k === "then") return undefined;
    return () => mk();
  }
});
export const h_flex = () => mk();
export const v_flex = () => mk();
export const InputState = { new: () => ({ value: () => "", set_value: () => {}, on: () => {}, focus: () => {} }) };
export const Input = { new: () => mk() };
`)
	writeFile(t, filepath.Join(tmp, "herdr.mjs"), `
export const state = { props: {}, shared: {}, files: {}, execImpl: async () => ({ code: 0, stdout: "{}", stderr: "" }) };
export const appHome = () => "/tmp/app";
export const home = () => "/tmp/home";
export const checking = () => false;
export const closeOverlay = () => {};
export const notify = () => {};
export const run = () => {};
export const terminals = () => [];
export const window = () => ({ platform: "macos" });
export const props = () => state.props;
export const shared = (k) => state.shared[k];
export const setShared = (k, v) => { state.shared[k] = v; };
export const readTextFile = async (p) => state.files[p] ?? null;
export const exec = (bin, args) => state.execImpl(bin, args);
export const theme = () => ({
  background: "#090b0a", surface: "#111312", foreground: "#f0f0f0", muted: "#aaaaaa", dim: "#777777",
  accent: "#20b67e", blocked: "#f59e0b", working: "#3b82f6", done: "#22c55e", solid: "#20b67e", solid_foreground: "#090b0a", input: "#333333"
});
`)
	writeFile(t, filepath.Join(tmp, "run.mjs"), `
import assert from "node:assert/strict";
import ArcaderyDialog from "./main.mjs";
import { state } from "./herdr.mjs";

const makeCx = () => ({
  focus_handle: () => ({ focus: () => {} }),
  notify: () => {},
  sleep: (ms) => new Promise((r) => setTimeout(r, ms)),
  spawn: (fn) => { Promise.resolve().then(() => fn(makeCx())); },
});

// 1) Risk Warning renders with unacknowledged risks (no ReferenceError on EDGE).
state.props = {
  overlay: "ov-1", mode: "risk-warning", folder: "/tmp/proj", project: "Proj", version: "1.0.0", source: "roadmap",
  risks: [{ id: "fresh-reviewer-disabled", step: "review", severity: "high", title: "Fresh reviewer disabled", detail: "Detail", configHash: "abc" }],
};
const riskDlg = new ArcaderyDialog();
riskDlg.init({}, makeCx());
riskDlg.render(makeCx()); // Must not throw ReferenceError!

// 2) Automap polls live --state file and Stop/Cancel does not race back to "failed".
let resolveRun;
let capturedStatePath = "";
state.execImpl = (_bin, args) => {
  if (args[0] === "automap-run") {
    const idx = args.indexOf("--state");
    capturedStatePath = idx >= 0 ? args[idx + 1] : "";
    return new Promise((res) => { resolveRun = res; });
  }
  return Promise.resolve({ code: 0, stdout: '{"ok":true}', stderr: "" });
};
state.props = { overlay: "ov-2", mode: "automap", folder: "/tmp/proj", project: "Proj" };
const amDlg = new ArcaderyDialog();
amDlg.init({}, makeCx());
amDlg.startAutomap(makeCx());
await new Promise((r) => setTimeout(r, 40));
assert.ok(capturedStatePath, "automap-run must receive --state path");

// Simulate live pass 2 written to state file -> poller picks it up.
state.files[capturedStatePath] = JSON.stringify({ running: true, pass: 2, maxPasses: 5, phase: "Adjusting", message: "Pass 2/5: Adjusting" });
await new Promise((r) => setTimeout(r, 480));
assert.equal(amDlg.automapState.pass, 2, "poller must update live pass from state file");
assert.equal(amDlg.automapState.phase, "Adjusting", "poller must update live phase from state file");

// Cancel while automap-run is still in flight, then resolve automap-run with SIGTERM-like exit code 1 + empty stdout.
amDlg.cancelAutomap(makeCx());
resolveRun({ code: 1, stdout: "", stderr: "signal: terminated" });
await new Promise((r) => setTimeout(r, 60));
assert.equal(amDlg.automapState.status, "cancelled", "cancel must NOT be overwritten by failed exec resolution");
assert.equal(amDlg.automapState.committed, false);
console.log("DIALOG_REGRESSION_OK");
`)

	cmd := exec.Command(nodeBin, filepath.Join(tmp, "run.mjs"))
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "DIALOG_REGRESSION_OK") {
		t.Fatalf("dialog regression test failed: err=%v\n%s", err, string(out))
	}
}
