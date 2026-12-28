package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// flowRun prints the live Barrage pipeline configuration as JSON so Pan's Flow tab
// reads real Go constants, harness resolution, skills, isolation flags, line counts,
// internal decisions, and transition edges directly (no duplicated JS copy).
func flowRun(args []string) error {
	folder := panDir()
	for i := 0; i < len(args); i++ {
		if args[i] == "--folder" && i+1 < len(args) {
			folder = args[i+1]
			i++
		}
	}
	spec := buildFlowSpec(folder)
	out, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	return nil
}

type flowSpec struct {
	Folder        string            `json:"folder"`
	DefaultAgent  string            `json:"defaultAgent"`
	DefaultName   string            `json:"defaultName"`
	WorkerRules   flowFile          `json:"workerRules"`
	Limits        flowLimits        `json:"limits"`
	Preflight     []flowCheck       `json:"preflight"`
	Steps         []flowStep        `json:"steps"`
	Gates         []flowNode        `json:"gates"`
	Engine        []flowNode        `json:"engine"`
	HarnessConfig map[string]string `json:"harnessConfig"`
}

// flowNode describes a decision gate, exit, or shared runtime engine stage drawn in Pan's Flow tab.
type flowNode struct {
	Key       string     `json:"key"`
	Label     string     `json:"label"`
	Lane      string     `json:"lane"` // barrage | engine | exits
	Kind      string     `json:"kind"` // gate | engine | person | stop
	Badge     string     `json:"badge"`
	Summary   string     `json:"summary"`
	Detail    string     `json:"detail"`
	Source    string     `json:"source"`
	Decisions []string   `json:"decisions"`
	Edges     []flowEdge `json:"edges"`
}

type flowFile struct {
	Path  string `json:"path"`
	Lines int    `json:"lines"`
	Bytes int    `json:"bytes"`
	Text  string `json:"text,omitempty"`
}

type flowLimits struct {
	RoundsMost int    `json:"roundsMost"`
	StopMost   int    `json:"stopMost"`
	ArriveIn   string `json:"arriveIn"`
	AnswerIn   string `json:"answerIn"`
	AgainIn    string `json:"againIn"`
	OpenIn     string `json:"openIn"`
	QuietFor   string `json:"quietFor"`
	TakenIn    string `json:"takenIn"`
}

type flowCheck struct {
	Harness string `json:"harness"`
	Name    string `json:"name"`
	Rule    string `json:"rule"`
	Status  string `json:"status"`
}

type flowSkill struct {
	Name   string   `json:"name"`
	Role   string   `json:"role"`
	Path   string   `json:"path"`
	Exists bool     `json:"exists"`
	Lines  int      `json:"lines"`
	Files  []string `json:"files,omitempty"`
}

type flowEdge struct {
	On   string `json:"on"`
	To   string `json:"to"`
	Kind string `json:"kind"` // next | gate | back | stop
	Note string `json:"note,omitempty"`
}

type flowStep struct {
	Index       int         `json:"index"`
	Key         string      `json:"key"`
	Label       string      `json:"label"`
	Owner       string      `json:"owner"` // shepherd | barrage
	Harness     string      `json:"harness"`
	HarnessName string      `json:"harnessName"`
	ModelNormal string      `json:"modelNormal"`
	ModelStrong string      `json:"modelStrong"`
	Note        string      `json:"note,omitempty"`
	Skills      []flowSkill `json:"skills"`
	Tools       []string    `json:"tools"`
	Isolation   []string    `json:"isolation"`
	Unlimited   []string    `json:"unlimited"`
	Prompt      string      `json:"prompt"`
	Verdict     string      `json:"verdict"`
	Decisions   []string    `json:"decisions"`
	Edges       []flowEdge  `json:"edges"`
}

func fileStats(path string, includeText bool) flowFile {
	f := flowFile{Path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		return f
	}
	f.Bytes = len(data)
	if len(data) > 0 {
		f.Lines = strings.Count(string(data), "\n")
		if !strings.HasSuffix(string(data), "\n") {
			f.Lines++
		}
	}
	if includeText {
		f.Text = strings.TrimSpace(string(data))
	}
	return f
}

func skillInfo(harness, name, role string) flowSkill {
	dir := skillDirFor(harness, name)
	sk := flowSkill{Name: name, Role: role, Path: filepath.Join(dir, "SKILL.md")}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return sk
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		sk.Files = append(sk.Files, e.Name())
		if e.Name() == "SKILL.md" {
			sk.Exists = true
		}
		f := fileStats(filepath.Join(dir, e.Name()), false)
		sk.Lines += f.Lines
	}
	return sk
}

func harnessDetails(step, harness string) (tools, isolation, unlimited []string) {
	switch harness {
	case claude:
		chrome := "--no-chrome"
		tools = []string{"Read", "Grep", "Bash", "Edit/Write (build only)"}
		if step == "test" {
			chrome = "--chrome"
			tools = []string{"Chrome browser", "Bash", "Read", "Grep"}
		} else if step == "review" {
			tools = []string{"Read-only worktree", "Read", "Grep", "Bash"}
		}
		isolation = []string{
			"--disable-slash-commands",
			"--strict-mcp-config",
			`--mcp-config {"mcpServers":{}}`,
			chrome,
			"plugins disabled except " + keptPlugin,
			"--append-system-prompt-file worker-rules.md",
		}
		unlimited = []string{"Built-in AGENTS.md plugin stays on."}
	case agy:
		tools = []string{"Read", "Edit/Write (build only)", "Bash", "Subagents"}
		if step == "review" {
			tools = []string{"Read-only worktree", "Read", "Grep", "Bash", "Subagents"}
		} else if step == "test" {
			tools = []string{"chrome-devtools-plugin (scoped)", "Read", "Grep", "Bash"}
		}
		isolation = []string{
			"--mode auto",
			"--add-dir <project>",
			`--settings {"trustedWorkspaces":[<worktree>]}`,
		}
		if step == "test" {
			isolation = append(isolation, ".agents/plugins.json mounts chrome-devtools-plugin")
		}
		unlimited = append([]string(nil), agyUnlimited...)
	case codexCLI:
		// Review is all it does here (noCodex).
		tools = []string{"Own worktree (writes there and in the temp folder only)", "Read", "Grep", "Bash"}
		isolation = []string{
			"-c project_doc_max_bytes=0",
			"-c developer_instructions=worker-rules.md",
			"-c model_reasoning_effort=medium|high",
			"-m gpt-6-luna",
			"-a never",
			"-s workspace-write",
			"-c sandbox_workspace_write.network_access=true",
			"-c shell_environment_policy.set.GOCACHE=<temp folder>",
		}
		unlimited = []string{"No build step: " + noCodex["build"] + ".", "No test step: " + noCodex["test"] + "."}
	case grokCLI:
		tools = []string{"Read", "Grep", "Bash", "Task subagents (grok-4.7 only)"}
		if step == "review" {
			tools = []string{"Read-only worktree", "Read", "Grep", "Bash", "Task subagents (grok-4.7 only)"}
		}
		isolation = []string{
			"--permission-mode auto",
			"--effort medium|high (risk-based)",
			"--rules (worker-rules.md + grok-4.7 subagent lock)",
			"preflight enforces ~/.grok/config.toml allowed_models = [\"grok-4.7\"]",
		}
		unlimited = append([]string(nil), grokUnlimited...)
	case opencodeCLI:
		tools = []string{"Read", "Grep", "Bash", "Edit (worktree only)"}
		if step == "review" {
			tools = []string{"Read-only worktree", "Read", "Grep", "Bash"}
		}
		isolation = []string{
			"--standalone",
			"OPENCODE_CONFIG file (agent: arcadery, skill: deny)",
			"edit allowed only under worktree/**",
		}
		unlimited = append([]string(nil), opencodeUnlimited...)
	default:
		tools = []string{"Interactive shepherd harness"}
		isolation = []string{"None (shepherd session)"}
	}
	return tools, isolation, unlimited
}

func buildFlowSpec(folder string) flowSpec {
	var root *object
	rmPath := filepath.Join(folder, "roadmap.json")
	if _, r, err := readRoadmapAt(rmPath); err == nil {
		root = r
	} else {
		root = &object{}
	}
	def := runsOn()
	hc := map[string]string{}
	if obj, _ := root.get("harness").(*object); obj != nil {
		for _, k := range []string{"build", "review", "test"} {
			if v := obj.text(k); v != "" {
				hc[k] = v
			}
		}
	}

	home, _ := os.UserHomeDir()
	grokStatus := "ok"
	if err := checkGrokModelLock(home); err != nil {
		grokStatus = "fail: " + err.Error()
	}

	preflight := []flowCheck{
		{Harness: "grok", Name: "checkGrokModelLock", Rule: `~/.grok/config.toml sets [models] default = "grok-4.7" and allowed_models = ["grok-4.7"]`, Status: grokStatus},
		{Harness: "opencode", Name: "Splash /v1/models", Rule: fmt.Sprintf("GET %s/models lists %s (3s timeout)", opencodeSplashBaseURL, opencodeSplashModelID), Status: "enforced"},
		{Harness: "all", Name: "binary freshness", Rule: "refuses to start a step when mine/bin/arcadery is older than mine/*.go", Status: "enforced"},
		{Harness: "codex", Name: "runner support", Rule: "enabled for review (rollout JSONL verdicts); build blocked (can't commit from a worktree); test blocked (headless Chrome / macOS seatbelt)", Status: "ok"},
	}

	stepHarnessOf := func(step string) string {
		if step == "build" || step == "review" || step == "test" {
			return stepHarness(root, step)
		}
		return def
	}

	makeStep := func(idx int, key, label, owner, note string, skills []flowSkill, prompt, verdict string, decisions []string, edges []flowEdge) flowStep {
		h := stepHarnessOf(key)
		tools, iso, unl := harnessDetails(key, h)
		if owner == "shepherd" {
			tools = []string{"arcadery roadmap", "arcadery ask", "git / gh", "hc send"}
			iso = []string{"Runs inside the project's shepherd session (no worktree copy)"}
			unl = nil
		}
		return flowStep{
			Index:       idx,
			Key:         key,
			Label:       label,
			Owner:       owner,
			Harness:     h,
			HarnessName: agentNames[h],
			ModelNormal: modelFor(h, false),
			ModelStrong: modelFor(h, true),
			Note:        note,
			Skills:      skills,
			Tools:       tools,
			Isolation:   iso,
			Unlimited:   unl,
			Prompt:      prompt,
			Verdict:     verdict,
			Decisions:   decisions,
			Edges:       edges,
		}
	}

	steps := []flowStep{
		makeStep(1, "plan", "Plan", "shepherd",
			"Grooms specs, checks order/touches, and marks version ready before Barrage starts.",
			[]flowSkill{skillInfo(stepHarnessOf("plan"), "plan-version", "primary"), skillInfo(stepHarnessOf("plan"), "groom-version", "companion")},
			"Shepherd grooms roadmap.json via `arcadery roadmap` and confirms scope with the person.",
			"version.ready = true",
			[]string{
				"Check unmet `after` dependencies across versions (`roadmap order`).",
				"Keep version buildable in one session (12–16 pts target).",
				"Ask the person for priority/scope/drop calls via `arcadery ask`.",
			},
			[]flowEdge{
				{On: "ready = true", To: "build", Kind: "next", Note: "Start Barrage"},
				{On: "flagged", To: "plan", Kind: "gate", Note: "Fix plan / ask person"},
			}),
		makeStep(2, "build", "Build", "barrage",
			"Round 1 runs on normal model (or strong if any incomplete spec is high risk). Fix rounds (r>1) reuse the builder conversation on strong model.",
			[]flowSkill{skillInfo(stepHarnessOf("build"), "build-spec", "primary")},
			"Skill line + version id/goal + worktree path + base SHA + `roadmap show <v>` command + optional shepherd brief / prior review findings + build verdict contract.",
			"BUILT <commit> | STOPPED <why>",
			[]string{
				"Preflight passes before worktree/branch creation (`checkGrokModelLock`, binary freshness).",
				"Worktree dirty or untracked files fail `judgeBuild()` (`--untracked-files=all`).",
				fmt.Sprintf("If STOPPED fewer than %d times, consult shepherd (`%s` timeout) and retry.", stopMost, answerIn),
				fmt.Sprintf("After %d stops, pause for the person.", stopMost),
				"Reuse builder conversation on r>1 fix rounds with strong model.",
			},
			[]flowEdge{
				{On: "BUILT <sha>", To: "review", Kind: "next", Note: "Clean commit verified"},
				{On: fmt.Sprintf("STOPPED (< %d)", stopMost), To: "build", Kind: "gate", Note: "Shepherd answer → retry"},
				{On: fmt.Sprintf("STOPPED (%d)", stopMost), To: "person", Kind: "stop", Note: "Needs you"},
			}),
		makeStep(3, "review", "Review", "barrage",
			"Fresh read-only worktree at the BUILT commit. Copies `humanizer` alongside `adversarial-review` (ARC-084).",
			[]flowSkill{skillInfo(stepHarnessOf("review"), "adversarial-review", "primary"), skillInfo(stepHarnessOf("review"), "humanizer", "companion (visible text)")},
			"Skill line (incl. humanizer path) + `git diff <base>...<commit>` + `roadmap show <v>` + optional prior findings + PASS/BLOCKED contract.",
			"PASS <commit> | BLOCKED <commit>",
			[]string{
				"Checks commit SHA matches reviewed HEAD; branch moving invalidates pass.",
				"If BLOCKED: sends blocking findings only to `back()` (minor findings stay for roadmap).",
				fmt.Sprintf("If round >= %d (%d corrections used), stop runner and notify shepherd/person.", roundsMost, roundsMost-1),
				fmt.Sprintf("If PASS: consult shepherd (`read <sha>`, %s timeout) to inspect diff & minors.", answerIn),
				"Shepherd answers `go` (advance to test) or `stop` (send back via `back()`).",
			},
			[]flowEdge{
				{On: "PASS → shepherd go", To: "test", Kind: "next", Note: "Branch unchanged"},
				{On: "PASS → shepherd stop", To: "build", Kind: "back", Note: fmt.Sprintf("r+1 (up to %d)", roundsMost)},
				{On: fmt.Sprintf("BLOCKED (r < %d)", roundsMost), To: "build", Kind: "back", Note: "Blocking findings only"},
				{On: fmt.Sprintf("BLOCKED (r >= %d)", roundsMost), To: "person", Kind: "stop", Note: "Allow --again or stop"},
				{On: "branch moved", To: "review", Kind: "gate", Note: "Re-review new commit"},
			}),
		makeStep(4, "test", "Test", "barrage",
			"Fresh read-only worktree at the reviewed commit. On Claude, enables `--chrome`; on Antigravity, mounts `chrome-devtools-plugin`.",
			[]flowSkill{skillInfo(stepHarnessOf("test"), "test-as-user", "primary")},
			"Skill line + commit SHA + `roadmap show <v>` + instruction to run the app as a user and fix nothing + PASS/BROKEN contract.",
			"PASS <commit> | BROKEN <commit>",
			[]string{
				"Runs against the exact commit SHA approved by Review.",
				"If BROKEN: sends failure report to `back()` for another build round.",
				fmt.Sprintf("If round >= %d, stop runner and notify shepherd/person.", roundsMost),
				"If PASS: hands off to shepherd for Ship and records tokens/history.",
			},
			[]flowEdge{
				{On: "PASS <sha>", To: "ship", Kind: "next", Note: "Handed to shepherd"},
				{On: fmt.Sprintf("BROKEN (r < %d)", roundsMost), To: "build", Kind: "back", Note: "Fix round r+1"},
				{On: fmt.Sprintf("BROKEN (r >= %d)", roundsMost), To: "person", Kind: "stop", Note: "Allow --again or stop"},
			}),
		makeStep(5, "ship", "Ship", "shepherd",
			"Merge/tag/deploy/release with the person's explicit approval (one-way door).",
			[]flowSkill{skillInfo(stepHarnessOf("ship"), "deliver", "primary")},
			"Shepherd checks CI, merge approval, tag, release, and rollback target.",
			"merged & deployed",
			[]string{
				"Hard gate: never merge, push, tag, or deploy without explicit person yes.",
				"Verify CI green and exact tested commit/tree matches.",
			},
			[]flowEdge{
				{On: "shipped", To: "live", Kind: "next", Note: "Run live check"},
				{On: "rollback", To: "build", Kind: "back", Note: "Revert & fix"},
			}),
		makeStep(6, "live", "Live", "shepherd",
			"Checks the running production/live app with user eyes after deploy.",
			[]flowSkill{skillInfo(stepHarnessOf("live"), "test-as-user", "primary")},
			"Run live HTTP/UI/hash/auth probes against production and record rollback ID.",
			"live ok | rollback",
			[]string{
				"Verify changed behavior live + unchanged critical paths.",
				"Rollback immediately if production regresses.",
			},
			[]flowEdge{
				{On: "live ok", To: "retro", Kind: "next", Note: "Close release"},
				{On: "broken", To: "ship", Kind: "back", Note: "Rollback first"},
			}),
		makeStep(7, "retro", "Retro", "shepherd",
			"Record lessons, clean worktrees, close roadmap version, and groom next version.",
			[]flowSkill{skillInfo(stepHarnessOf("retro"), "retro", "primary")},
			"Capture recurring findings as deterministic checks/tests/specs (not prose bloat), clean up worktrees, update MEMORY.md.",
			"stage done",
			[]string{
				"Turn repeated failures into code/test/lint checks, never growing SKILL.md indefinitely.",
				"Remove temporary worktrees and update next version's readiness.",
			},
			[]flowEdge{
				{On: "done", To: "plan", Kind: "next", Note: "Next version"},
			}),
	}

	// Reflect project-configured per-step primary skill and maxRounds in Flow view.
	if projCfg, err := loadProjectConfig(folder); err == nil {
		for i := range steps {
			eff := effectiveStepConfig(folder, steps[i].Key, projCfg)
			if eff.Skill != "" && (len(steps[i].Skills) == 0 || steps[i].Skills[0].Name != eff.Skill) {
				dir := resolveSkillDir(folder, steps[i].Harness, eff.Skill)
				sk := flowSkill{Name: eff.Skill, Role: "primary", Path: filepath.Join(dir, "SKILL.md")}
				if dir != "" {
					if entries, rerr := os.ReadDir(dir); rerr == nil {
						for _, e := range entries {
							if e.IsDir() {
								continue
							}
							sk.Files = append(sk.Files, e.Name())
							if e.Name() == "SKILL.md" {
								sk.Exists = true
							}
							sk.Lines += fileStats(filepath.Join(dir, e.Name()), false).Lines
						}
					}
				}
				if len(steps[i].Skills) > 0 {
					steps[i].Skills[0] = sk
				} else {
					steps[i].Skills = []flowSkill{sk}
				}
			}
		}
	}

	return flowSpec{
		Folder:       folder,
		DefaultAgent: def,
		DefaultName:  agentNames[def],
		WorkerRules:  fileStats(workerRules(), true),
		Limits: flowLimits{
			RoundsMost: projectMaxRounds(folder),
			StopMost:   stopMost,
			ArriveIn:   arriveIn.String(),
			AnswerIn:   answerIn.String(),
			AgainIn:    againIn.String(),
			OpenIn:     openIn.String(),
			QuietFor:   quietFor.String(),
			TakenIn:    takenIn.String(),
		},
		Preflight:     preflight,
		Steps:         steps,
		Gates:         buildFlowGates(),
		Engine:        buildFlowEngine(),
		HarnessConfig: hc,
	}
}

func buildFlowGates() []flowNode {
	return []flowNode{
		{
			Key:     "prepare",
			Label:   "00 Prepare & Preflight",
			Lane:    "barrage",
			Kind:    "gate",
			Badge:   "before build",
			Summary: "Verifies git root, single version in flight, model lock, binary freshness, and creates the branch/worktree.",
			Detail:  "Runs in workflow.go prepare() and begin() before opening any agent session.",
			Source:  "mine/workflow.go:prepare(), begin(), preflight()",
			Decisions: []string{
				"Project must be the git repo root and not already shipped.",
				"Only one version may be active in the roadmap and no other runner busy.",
				"Refuses Codex for build (can't commit from a worktree) and test (headless Chrome / macOS seatbelt); falls back to Claude when unset.",
				"Requires version.ready = true, unmet `after` dependencies empty, and live shepherd running.",
				"Runs checkGrokModelLock (allowed_models = [\"grok-4.7\"]) and checkBinaryStale (rebuilt after mine/*.go).",
				"Calls latestMain() and creates a dedicated release branch + worktree.",
			},
			Edges: []flowEdge{
				{On: "checks pass", To: "build", Kind: "next", Note: "Open builder"},
				{On: "check fails", To: "person", Kind: "stop", Note: "Refuse to start"},
			},
		},
		{
			Key:     "read",
			Label:   "Read diff?",
			Lane:    "barrage",
			Kind:    "gate",
			Badge:   fmt.Sprintf("wait %s", answerIn),
			Summary: "After Review PASS, Barrage asks the shepherd to read the full diff and minor findings before Test runs.",
			Detail:  "consult(\"read <sha>\") pauses Barrage until the shepherd answers `go` or `stop` (or `answerIn` elapses).",
			Source:  "mine/workflow.go:review() → consult()",
			Decisions: []string{
				"Shepherd inspects `git diff <base>...<commit>` and every minor finding from Review.",
				"`roadmap answer <v> go` advances to the Branch moved? check.",
				"`roadmap answer <v> stop \"<why>\"` sends the version back to Build via back().",
				fmt.Sprintf("If no answer arrives within %s, runner waits on the shepherd.", answerIn),
			},
			Edges: []flowEdge{
				{On: "go", To: "moved", Kind: "next", Note: "Check branch HEAD"},
				{On: "stop", To: "back", Kind: "back", Note: "Send back to Build"},
			},
		},
		{
			Key:     "moved",
			Label:   "Branch moved?",
			Lane:    "barrage",
			Kind:    "gate",
			Badge:   "SHA guard",
			Summary: "Re-reads refs/heads/<branch> right after shepherd `go` so unreviewed commits never reach Test.",
			Detail:  "Guarantees Test and Ship inspect the exact commit SHA approved by Review.",
			Source:  "mine/workflow.go:review()",
			Decisions: []string{
				"Compares `git rev-parse refs/heads/<branch>` against `s.Commit`.",
				"If unchanged, records reviewed SHA and advances to 04 Test.",
				"If moved (new commit landed during consult), loops back and re-reviews the new HEAD.",
			},
			Edges: []flowEdge{
				{On: "same SHA", To: "test", Kind: "next", Note: "Approved commit"},
				{On: "new SHA", To: "review", Kind: "gate", Note: "Re-review HEAD"},
			},
		},
		{
			Key:     "consult",
			Label:   "Shepherd consult",
			Lane:    "exits",
			Kind:    "gate",
			Badge:   fmt.Sprintf("STOPPED · %s", answerIn),
			Summary: "Handles builder STOPPED verdicts: retry with guidance, flag wrong specs back to Plan, or escalate to Person.",
			Detail:  "Tracks both total STOPPED count (`stopMost`) and duplicate stop reason (`LastStop`).",
			Source:  "mine/workflow.go:build() → consult(), flag()",
			Decisions: []string{
				"If the builder stopped twice for the exact same reason, end run and escalate to Person immediately.",
				fmt.Sprintf("If Stops >= %d (stopMost), end run and escalate to Person.", stopMost),
				"`roadmap answer <v> go \"<guidance>\"` sends guidance into the same builder session and retries.",
				"`roadmap answer <v> stop \"<why>\"` calls flag() and returns the version to 01 Plan.",
			},
			Edges: []flowEdge{
				{On: "answer go", To: "build", Kind: "next", Note: "Retry builder"},
				{On: "answer stop", To: "plan", Kind: "back", Note: "flag() → Plan"},
				{On: fmt.Sprintf("same ×2 or ×%d", stopMost), To: "person", Kind: "stop", Note: "Escalate"},
			},
		},
		{
			Key:     "back",
			Label:   "Send back (back())",
			Lane:    "exits",
			Kind:    "gate",
			Badge:   fmt.Sprintf("r < %d", roundsMost),
			Summary: "Shared correction router for Review BLOCKED, Shepherd Read stop, and Test BROKEN.",
			Detail:  "Reuses the builder conversation on the strong model up to `roundsMost`, then stops for the person.",
			Source:  "mine/workflow.go:back()",
			Decisions: []string{
				fmt.Sprintf("If round < %d (%d corrections max), bumps round to r+1 and attaches findings.", roundsMost, roundsMost-1),
				"Reuses the existing builder session on its strong model tier with blocking findings only.",
				fmt.Sprintf("If round >= %d, pauses the runner and asks Person whether to allow `--again` or stop.", roundsMost),
			},
			Edges: []flowEdge{
				{On: fmt.Sprintf("r < %d", roundsMost), To: "build", Kind: "back", Note: "Fix round r+1 (strong)"},
				{On: fmt.Sprintf("r ≥ %d", roundsMost), To: "person", Kind: "stop", Note: "Round cap reached"},
			},
		},
		{
			Key:     "person",
			Label:   "Person · Needs you",
			Lane:    "exits",
			Kind:    "person",
			Badge:   "hard stop",
			Summary: "Every one-way door and cap pauses here and asks the person via `arcadery ask` or Roadmap controls.",
			Detail:  "Barrage never merges, pushes, tags, deploys, answers unknown permission prompts, or bypasses caps silently.",
			Source:  "mine/workflow.go + mine/ask.go",
			Decisions: []string{
				fmt.Sprintf("Builder stopped twice for the same reason, or %d times total (stopMost).", stopMost),
				fmt.Sprintf("Correction rounds reached %d (roundsMost) — person decides Continue --again or stop.", roundsMost),
				"Unknown permission or trust dialog appeared in a session terminal.",
				"Preflight failure (`checkGrokModelLock`, stale binary, dirty worktree).",
				"Ship one-way door: explicit yes required for merge, tag, push, or deploy.",
			},
			Edges: []flowEdge{
				{On: "Continue --again", To: "build", Kind: "gate", Note: "Grant extra round"},
				{On: "fix spec / stop", To: "plan", Kind: "back", Note: "Return to Plan"},
				{On: "approve ship", To: "ship", Kind: "next", Note: "Proceed to Ship"},
			},
		},
		{
			Key:     "stop",
			Label:   "Stop / Dismiss",
			Lane:    "exits",
			Kind:    "stop",
			Badge:   "manual",
			Summary: "Graceful runner stop keeps worktrees and sessions intact for Continue; Dismiss clears superseded stopped runs.",
			Detail:  "Available from the Roadmap card, Delivery, and `arcadery workflow stop|dismiss`.",
			Source:  "mine/workflow.go:workflowStop(), workflowDismiss()",
			Decisions: []string{
				"Stop terminates the runner loop cleanly while leaving worktrees and session state intact.",
				"Continue resumes from the saved step and session without repeating finished steps.",
				"Dismiss hides a stopped runner that was superseded by manual shepherd work.",
			},
			Edges: []flowEdge{
				{On: "Continue", To: "build", Kind: "next", Note: "Resume saved step"},
			},
		},
	}
}

func buildFlowEngine() []flowNode {
	return []flowNode{
		{
			Key:     "engine-start",
			Label:   "Start & Isolation",
			Lane:    "engine",
			Kind:    "engine",
			Badge:   "argv()",
			Summary: "Spawns the step's harness in its worktree with strict MCP, plugin, rules, and config flags.",
			Detail:  "Each harness gets explicit isolation flags from harnessDetails(); Build uses the release worktree, Review/Test get fresh read-only copies.",
			Source:  "mine/workflow.go:start(), argv(), open()",
			Decisions: []string{
				"Claude: --disable-slash-commands, --strict-mcp-config, empty mcpServers, --no-chrome (or --chrome on Test).",
				"Antigravity: --mode auto, --add-dir <project>, trustedWorkspaces, scoped chrome-devtools-plugin on Test.",
				"Grok: --permission-mode auto, --effort medium|high (risk-based), worker-rules.md + grok-4.7 subagent lock.",
				"OpenCode: --standalone, OPENCODE_CONFIG (agent: arcadery, skill: deny), worktree-only edit.",
				"Review copies `humanizer` alongside `adversarial-review` and removes it on close (ARC-084).",
			},
			Edges: []flowEdge{
				{On: "spawned", To: "engine-arrive", Kind: "next", Note: "Watch startup"},
			},
		},
		{
			Key:     "engine-arrive",
			Label:   "Arrive & Quiet",
			Lane:    "engine",
			Kind:    "engine",
			Badge:   fmt.Sprintf("%s / %s", arriveIn, quietFor),
			Summary: "Confirms the agent actually started, catches fast startup crashes, and waits for quiet before reading a verdict.",
			Detail:  "Prevents Barrage from trusting partial output or hanging forever on a broken CLI flag.",
			Source:  "mine/workflow.go:arrive(), failedStart(), quiet()",
			Decisions: []string{
				fmt.Sprintf("Waits up to %s (arriveIn) for the harness to acknowledge the prompt.", arriveIn),
				fmt.Sprintf("Detects startup failure output (`failedStart`) within %s (openIn) and reports immediately.", openIn),
				fmt.Sprintf("Requires %s (quietFor) of quiet before accepting a final verdict from talk().", quietFor),
			},
			Edges: []flowEdge{
				{On: "working", To: "engine-dialog", Kind: "next", Note: "Monitor live loop"},
				{On: "failed start", To: "person", Kind: "stop", Note: "Surface error"},
			},
		},
		{
			Key:     "engine-dialog",
			Label:   "Dialog / Trust?",
			Lane:    "engine",
			Kind:    "engine",
			Badge:   "trust()",
			Summary: "Auto-accepts known workspace-trust prompts for the worktree; pauses for Person on any unknown dialog.",
			Detail:  "Stops a session from burning hours stuck on a permission prompt (like 1.12.16 R1).",
			Source:  "mine/workflow.go:dialogOn(), atDialog(), trust()",
			Decisions: []string{
				"Known workspace trust matching the active worktree path is answered automatically.",
				"Any unknown permission, command, or credential prompt pauses the runner and sets Waiting.",
				"Never auto-answers prompts outside the worktree boundary.",
			},
			Edges: []flowEdge{
				{On: "known trust", To: "engine-wait", Kind: "next", Note: "Keep watching"},
				{On: "unknown prompt", To: "person", Kind: "stop", Note: "Pause & notify"},
			},
		},
		{
			Key:     "engine-wait",
			Label:   "Wait & Verdict",
			Lane:    "engine",
			Kind:    "engine",
			Badge:   "hear()",
			Summary: "Polls live status, waits cleanly on rate limits/blocks, nudges once if needed, then parses the strict verdict line.",
			Detail:  "Runs identically for Build (`judgeBuild`), Review (`PASS|BLOCKED`), and Test (`PASS|BROKEN`).",
			Source:  "mine/workflow.go:hear(), settle(), judgeBuild()",
			Decisions: []string{
				"While status is working, stays in the loop and waits up to 5m per look.",
				"On rate-limit or can't-go-on, sets Waiting and holds until the session resumes working.",
				"On idle with no verdict, nudges once (`againIn = " + againIn.String() + "`) for the strict verdict line.",
				"Build verdict also verifies clean git worktree (`--untracked-files=all`) and valid commit SHA.",
				"Review/Test verdicts require the exact reviewed commit SHA on line 1.",
			},
			Edges: []flowEdge{
				{On: "valid verdict", To: "review", Kind: "next", Note: "Step transition"},
				{On: "limit / blocked", To: "person", Kind: "stop", Note: "Wait or intervene"},
			},
		},
	}
}
