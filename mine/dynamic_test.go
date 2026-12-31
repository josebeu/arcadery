package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDynamicSettingCLIAndCleanExport(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)

	if dynamicEnabled() {
		t.Fatal("missing mine/dynamic-workflows must mean off")
	}
	if err := dynamicCmd([]string{"bogus"}); err == nil {
		t.Fatal("bogus argument must fail")
	}
	if _, err := os.Stat(dynamicFile()); !os.IsNotExist(err) {
		t.Fatalf("bogus argument must not create %s", dynamicFile())
	}
	if err := dynamicCmd([]string{"on", "extra"}); err == nil {
		t.Fatal("extra argument must fail")
	}
	if err := dynamicCmd([]string{"on"}); err != nil {
		t.Fatalf("dynamic on: %v", err)
	}
	if !dynamicEnabled() {
		t.Fatal("expected dynamicEnabled() true after dynamic on")
	}
	if err := dynamicCmd([]string{"maybe"}); err == nil {
		t.Fatal("invalid argument must fail even while on")
	}
	if !dynamicEnabled() {
		t.Fatal("invalid argument must leave setting unchanged")
	}
	if !isPersonalPath("mine/dynamic-workflows") {
		t.Fatal("mine/dynamic-workflows must be excluded from clean export")
	}
	if err := dynamicCmd([]string{"off"}); err != nil {
		t.Fatalf("dynamic off: %v", err)
	}
	if dynamicEnabled() {
		t.Fatal("expected dynamicEnabled() false after dynamic off")
	}
	// Unreadable/garbage content means off.
	if err := os.WriteFile(dynamicFile(), []byte("weird\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if dynamicEnabled() {
		t.Fatal("unrecognized file content must mean off")
	}
	// Verify previewLeft skips mine/dynamic-workflows.
	if !slices.Contains(previewLeft, "mine/dynamic-workflows") {
		t.Fatal("previewLeft must include mine/dynamic-workflows")
	}
}

func TestDynamicSitterSettingsSingleFlagAndKeepPlugins(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	if err := os.MkdirAll(filepath.Join(mineDir(), "pan"), 0o755); err != nil {
		t.Fatal(err)
	}

	writeKeep := func(keep bool) {
		t.Helper()
		cfg := fmtKeepJSON(keep)
		if err := os.WriteFile(filepath.Join(mineDir(), "pan", "config.json"), []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
		leadDir := filepath.Join(mineDir(), "leads", "alpha")
		if err := os.MkdirAll(leadDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(leadDir, "config.json"), []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(name string, args []string, wantCount int, wantEnable bool, wantNoMods bool) {
		t.Helper()
		got := valuesOf(args, "--settings")
		if len(got) != wantCount {
			t.Fatalf("%s: got %d --settings (%q), want %d", name, len(got), got, wantCount)
		}
		if wantCount == 0 {
			return
		}
		raw := got[0]
		if strings.Contains(raw, "disableWorkflows") || strings.Contains(raw, "workflowSizeGuideline") {
			t.Fatalf("%s: forbidden workflow key in %s", name, raw)
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(raw), &obj); err != nil {
			t.Fatalf("%s: invalid --settings JSON %q: %v", name, raw, err)
		}
		en, hasEn := obj["enableWorkflows"]
		if wantEnable && (!hasEn || en != true) {
			t.Fatalf("%s: want enableWorkflows:true, got %s", name, raw)
		}
		if !wantEnable && hasEn {
			t.Fatalf("%s: unexpected enableWorkflows in %s", name, raw)
		}
		_, hasEnv := obj["env"]
		if wantNoMods && !hasEnv {
			t.Fatalf("%s: want CLAUDE_CODE_PLUGIN_DIRS env override, got %s", name, raw)
		}
		if !wantNoMods && strings.Contains(raw, "CLAUDE_CODE_PLUGIN_DIRS") {
			t.Fatalf("%s: must not include CLAUDE_CODE_PLUGIN_DIRS when keepPlugins is true, got %s", name, raw)
		}
	}

	leadHome := filepath.Join(mineDir(), "leads", "alpha")
	l := lead{Name: "Alpha"}

	// Case 1: dynamic off, keepPlugins false -> identical to before.
	writeKeep(false)
	pArgs, err := panArgs("s1", false)
	if err != nil {
		t.Fatal(err)
	}
	lArgs, err := leadArgs(l, "s1", true, leadHome, "p")
	if err != nil {
		t.Fatal(err)
	}
	check("pan off/!keep", pArgs, 1, false, true)
	check("lead off/!keep", lArgs, 1, false, true)

	// Case 2: dynamic off, keepPlugins true -> no --settings.
	writeKeep(true)
	pArgs, _ = panArgs("s1", false)
	lArgs, _ = leadArgs(l, "s1", true, leadHome, "p")
	check("pan off/keep", pArgs, 0, false, false)
	check("lead off/keep", lArgs, 0, false, false)

	// Case 3: dynamic on, keepPlugins false -> one --settings with both.
	if err := dynamicCmd([]string{"on"}); err != nil {
		t.Fatal(err)
	}
	writeKeep(false)
	pArgs, _ = panArgs("s1", false)
	lArgs, _ = leadArgs(l, "s1", true, leadHome, "p")
	check("pan on/!keep", pArgs, 1, true, true)
	check("lead on/!keep", lArgs, 1, true, true)

	// Case 4: dynamic on, keepPlugins true -> one --settings with enableWorkflows only.
	writeKeep(true)
	pArgs, _ = panArgs("s1", false)
	lArgs, _ = leadArgs(l, "s1", true, leadHome, "p")
	check("pan on/keep", pArgs, 1, true, false)
	check("lead on/keep", lArgs, 1, true, false)
}

func fmtKeepJSON(keep bool) string {
	if keep {
		return `{"keepPlugins":true}`
	}
	return `{"keepPlugins":false}`
}

func TestDynamicRoadmapRecordingValidationAndDrop(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	if err := os.MkdirAll(mineDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	proj := t.TempDir()
	now := time.Date(2026, 12, 31, 8, 0, 0, 0, time.UTC)

	newMap := func() *object {
		raw := `{
			"project": "Demo",
			"current": "1.0.0",
			"versions": [
				{"version":"1.0.0","name":"Base","status":"current","date":"2026-12-01","tag":"v1.0.0","specs":[{"id":"DM-001","title":"Base","size":"small","status":"complete"}]},
				{"version":"1.1.0","name":"Next","status":"planned","ready":true,"specs":[{"id":"DM-002","title":"Next","size":"small","status":"pending"}]}
			]
		}`
		m, err := parseOrdered([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}

	// Dynamic on + Claude + solo -> sets dynamicWorkflows:true and says workflow may be used.
	claudeProj := filepath.Join(home, ".claude", "projects", "-tmp-demo")
	if err := os.MkdirAll(claudeProj, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeProj, "sid-1.jsonl"),
		[]byte(`{"type":"assistant","timestamp":"2026-12-31T08:00:00Z","message":{"id":"m1","model":"claude-sonnet-5-5","content":[{"type":"text","text":"ok"}]}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	agyLog := filepath.Join(home, ".gemini", "antigravity-cli", "brain", "sid-agy", ".system_generated", "logs")
	if err := os.MkdirAll(agyLog, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agyLog, "transcript.jsonl"),
		[]byte(`{"type":"PLANNER_RESPONSE","created_at":"2026-12-31T08:00:00Z","model":"Gemini Helium (Medium)","content":"ok"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := dynamicCmd([]string{"on"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mineDir(), "on"), []byte("claude\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(modeFile(), []byte("solo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := newMap()
	say, err := stageByHand(r, proj, "1.1.0", "build", map[string]string{"way": "solo", "session": "sid-1"}, now, nil)
	if err != nil {
		t.Fatalf("solo build: %v", err)
	}
	v, _ := version(r, "1.1.0")
	if v.get("dynamicWorkflows") != true {
		t.Fatalf("want dynamicWorkflows:true, got %#v", v.get("dynamicWorkflows"))
	}
	if !strings.Contains(strings.ToLower(say), "workflow") {
		t.Fatalf("expected output to allow a workflow, got %q", say)
	}

	// Flagging back to planning drops dynamicWorkflows.
	if _, err := stageByHand(r, proj, "1.1.0", "plan", map[string]string{"why": "re-scope"}, now.Add(time.Minute), nil); err != nil {
		t.Fatalf("flag to plan: %v", err)
	}
	if v.get("dynamicWorkflows") != nil {
		t.Fatalf("dynamicWorkflows must be dropped when returning to plan, got %#v", v.get("dynamicWorkflows"))
	}

	// Validation rejects non-boolean dynamicWorkflows.
	v.set("dynamicWorkflows", "yes")
	if errs := problems(r); len(errs) == 0 {
		t.Fatal("problems() must reject non-boolean dynamicWorkflows")
	}
	v.drop("dynamicWorkflows")

	// With --way flock -> no field and no workflow sentence.
	if err := os.WriteFile(modeFile(), []byte("flock\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r2 := newMap()
	say, err = stageByHand(r2, proj, "1.1.0", "build", map[string]string{"way": "flock", "session": "sid-1"}, now, nil)
	if err != nil {
		t.Fatalf("flock build: %v", err)
	}
	v2, _ := version(r2, "1.1.0")
	if v2.get("dynamicWorkflows") != nil || strings.Contains(strings.ToLower(say), "workflow") {
		t.Fatalf("flock must not set dynamicWorkflows or mention workflow: %#v / %q", v2.get("dynamicWorkflows"), say)
	}

	// With another harness (agy) -> no field and no workflow sentence.
	if err := os.WriteFile(modeFile(), []byte("solo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mineDir(), "on"), []byte("agy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r3 := newMap()
	say, err = stageByHand(r3, proj, "1.1.0", "build", map[string]string{"way": "solo", "session": "sid-agy"}, now, nil)
	if err != nil {
		t.Fatalf("agy solo build: %v", err)
	}
	v3, _ := version(r3, "1.1.0")
	if v3.get("dynamicWorkflows") != nil || strings.Contains(strings.ToLower(say), "workflow") {
		t.Fatalf("agy solo must not set dynamicWorkflows or mention workflow: %#v / %q", v3.get("dynamicWorkflows"), say)
	}

	// With build.parallel == "off" -> no field and no workflow sentence.
	if err := os.WriteFile(filepath.Join(mineDir(), "on"), []byte("claude\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	projOff := t.TempDir()
	if err := os.WriteFile(filepath.Join(projOff, ".arcadery.json"), []byte(`{"steps":{"build":{"parallel":"off"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r4 := newMap()
	say, err = stageByHand(r4, projOff, "1.1.0", "build", map[string]string{"way": "solo", "session": "sid-1"}, now, nil)
	if err != nil {
		t.Fatalf("parallel:off solo build: %v", err)
	}
	v4, _ := version(r4, "1.1.0")
	if v4.get("dynamicWorkflows") != nil || strings.Contains(strings.ToLower(say), "workflow") {
		t.Fatalf("parallel:off must not set dynamicWorkflows or mention workflow: %#v / %q", v4.get("dynamicWorkflows"), say)
	}
}

func TestDynamicWorkflowTokenAndPromptCountingWithDedup(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, "proj")
	ts := time.Date(2026, 12, 31, 8, 2, 35, 0, time.UTC)
	from := ts.Add(-time.Hour)
	to := ts.Add(time.Hour)

	// Copy exact probed layout from Claude Code 2.1.358:
	//   <proj>/<session>.jsonl
	//   <proj>/<session>/subagents/workflows/<wf_id>/agent-<agentId>.jsonl
	//   <proj>/<session>/subagents/workflows/<wf_id>/agent-<agentId>.meta.json
	//   <proj>/<session>/subagents/workflows/<wf_id>/journal.jsonl
	//   <proj>/<session>/workflows/<wf_id>.json
	//   <proj>/<session>/workflows/scripts/wf-probe-<wf_id>.js
	sessID := "aa8d106b-6168-4b2d-ab98-c75dc8e504a5"
	wfID := "wf_4e57290e-43a"
	projKey := filepath.Join(home, ".claude", "projects", "-tmp-proj")
	wfSub := filepath.Join(projKey, sessID, "subagents", "workflows", wfID)
	wfMeta := filepath.Join(projKey, sessID, "workflows", "scripts")
	if err := os.MkdirAll(wfSub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wfMeta, 0o755); err != nil {
		t.Fatal(err)
	}
	writeLine := func(p, s string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, ts, ts)
	}

	projJSONBytes, err := json.Marshal(proj)
	if err != nil {
		t.Fatal(err)
	}
	projJSON := string(projJSONBytes)

	// Main session has msg_main (100 in, 50 cache_read, 10 out) AND msg_dup (20 in, 30 cache_read, 5 out).
	writeLine(filepath.Join(projKey, sessID+".jsonl"),
		`{"type":"assistant","cwd":`+projJSON+`,"timestamp":"2026-12-31T08:02:30Z","message":{"id":"msg_main","usage":{"input_tokens":100,"cache_creation_input_tokens":0,"cache_read_input_tokens":50,"output_tokens":10}}}`+"\n"+
			`{"type":"assistant","cwd":`+projJSON+`,"timestamp":"2026-12-31T08:02:31Z","message":{"id":"msg_dup","usage":{"input_tokens":20,"cache_creation_input_tokens":0,"cache_read_input_tokens":30,"output_tokens":5}}}`+"\n")
	// Agent 1 has msg_wf1 (10 in, 100 cache_create, 200 cache_read, 4 out) AND the same msg_dup (bigger values to prove max dedupe across files).
	writeLine(filepath.Join(wfSub, "agent-a1.jsonl"),
		`{"type":"assistant","cwd":`+projJSON+`,"timestamp":"2026-12-31T08:02:34Z","message":{"id":"msg_wf1","usage":{"input_tokens":10,"cache_creation_input_tokens":100,"cache_read_input_tokens":200,"output_tokens":4}}}`+"\n"+
			`{"type":"assistant","cwd":`+projJSON+`,"timestamp":"2026-12-31T08:02:34Z","message":{"id":"msg_dup","usage":{"input_tokens":25,"cache_creation_input_tokens":0,"cache_read_input_tokens":30,"output_tokens":8}}}`+"\n")
	writeLine(filepath.Join(wfSub, "agent-a1.meta.json"), `{"agentType":"workflow-subagent","inWorkflowRun":true}`)
	// Agent 2 has msg_wf2 (2 in, 50 cache_create, 0 cache_read, 5 out).
	writeLine(filepath.Join(wfSub, "agent-a2.jsonl"),
		`{"type":"assistant","cwd":`+projJSON+`,"timestamp":"2026-12-31T08:02:35Z","message":{"id":"msg_wf2","usage":{"input_tokens":2,"cache_creation_input_tokens":50,"cache_read_input_tokens":0,"output_tokens":5}}}`+"\n")
	writeLine(filepath.Join(wfSub, "agent-a2.meta.json"), `{"agentType":"workflow-subagent","inWorkflowRun":true}`)
	writeLine(filepath.Join(wfSub, "journal.jsonl"), `{"type":"launched","inputSha256":"abc"}`+"\n")
	writeLine(filepath.Join(projKey, sessID, "workflows", wfID+".json"), `{"runId":"`+wfID+`"}`)
	writeLine(filepath.Join(wfMeta, "wf-probe-"+wfID+".js"), `export const meta = {};`)

	// Expected unique messages:
	//   msg_main: in=100, cached=50,  out=10
	//   msg_dup:  in=25,  cached=30,  out=8   (deduped across main + agent-a1 using max)
	//   msg_wf1:  in=110, cached=200, out=4
	//   msg_wf2:  in=52,  cached=0,   out=5
	//   TOTAL:    in=287, cached=280, out=27
	want := tokenCount{Input: 287, Cached: 280, Output: 27}

	if got := sessionTokensFrom(home, claude, sessID, from, to); got != want {
		t.Fatalf("sessionTokensFrom = %+v, want %+v", got, want)
	}
	if got := claudeTokens(home, rootScope{include: []string{cleanPath(proj)}}, from, to); got != want {
		t.Fatalf("claudeTokens = %+v, want %+v", got, want)
	}
	samples, _ := claudePromptSamples(home, from, to)
	if len(samples) != 4 {
		t.Fatalf("claudePromptSamples count = %d, want 4 (deduped msg_dup once)", len(samples))
	}
	var sumUncached, sumCached int64
	for _, s := range samples {
		sumUncached += s.uncached
		sumCached += s.cached
	}
	if sumUncached != 287 || sumCached != 280 {
		t.Fatalf("claudePromptSamples totals = (%d, %d), want (287, 280)", sumUncached, sumCached)
	}
}

func TestDynamicTakeoverOutputAndHelper(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	if err := os.MkdirAll(mineDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mineDir(), "on"), []byte("claude\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := dynamicCmd([]string{"on"}); err != nil {
		t.Fatal(err)
	}
	proj := t.TempDir()
	if !allowDynamicWorkflow(proj) {
		t.Fatal("expected allowDynamicWorkflow true when dynamic on, claude, default parallel")
	}
	if err := os.WriteFile(filepath.Join(proj, ".arcadery.json"), []byte(`{"steps":{"build":{"parallel":"off"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if allowDynamicWorkflow(proj) {
		t.Fatal("expected allowDynamicWorkflow false when build.parallel is off")
	}

	raw := `{
		"project": "Demo",
		"current": "1.0.0",
		"versions": [
			{"version":"1.0.0","name":"Base","status":"current","date":"2026-12-01","tag":"v1.0.0","specs":[{"id":"DM-001","title":"Base","size":"small","status":"complete"}]},
			{"version":"1.1.0","name":"Next","status":"planned","way":"solo","dynamicWorkflows":true,"stage":{"at":"build","round":1,"since":"2026-12-31T08:00:00Z"},"takeover":{"from":"barrage","code":"died","why":"stopped","step":"build","round":1,"commit":"abc123"},"specs":[{"id":"DM-002","title":"Next","size":"small","status":"pending"}]}
		]
	}`
	r, err := parseOrdered([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	say, changed, err := takeover(r, "1.1.0", time.Date(2026, 12, 31, 8, 5, 0, 0, time.UTC))
	if err != nil || !changed {
		t.Fatalf("takeover: changed=%v err=%v", changed, err)
	}
	if !strings.Contains(say, dynamicWorkflowAllowLine) {
		t.Fatalf("takeover output must include workflow allow line when dynamicWorkflows is true, got %q", say)
	}

	// Verify takeover without dynamicWorkflows does not print the line.
	v, _ := version(r, "1.1.0")
	v.drop("dynamicWorkflows")
	say, _, err = takeover(r, "1.1.0", time.Date(2026, 12, 31, 8, 6, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(say, dynamicWorkflowAllowLine) {
		t.Fatalf("takeover output must not mention workflow when dynamicWorkflows is absent, got %q", say)
	}
}
