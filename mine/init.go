package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
)

type setupStatus struct {
	NeedsSetup bool `json:"needsSetup"`
	LeadsCount int  `json:"leadsCount"`
	PanReady   bool `json:"panReady"`
}

func computeSetupStatus() setupStatus {
	files, _ := filepath.Glob(filepath.Join(mineDir(), "leads", "*", "lead.json"))
	count := 0
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var l lead
		if json.Unmarshal(raw, &l) == nil && strings.TrimSpace(l.Name) != "" && strings.TrimSpace(l.Folder) != "" {
			count++
		}
	}
	_, roleErr := os.Stat(filepath.Join(panDir(), "ROLE.md"))
	_, rmErr := os.Stat(filepath.Join(panDir(), "roadmap.json"))
	return setupStatus{
		NeedsSetup: count == 0,
		LeadsCount: count,
		PanReady:   roleErr == nil && rmErr == nil,
	}
}

func setupStatusCmd(args []string) error {
	asJSON := false
	for _, a := range args {
		if a == "--json" {
			asJSON = true
		} else {
			return errors.New("usage: arcadery setup-status [--json]")
		}
	}
	st := computeSetupStatus()
	if asJSON {
		b, err := json.MarshalIndent(st, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	if st.NeedsSetup {
		fmt.Printf("needs setup (leads=%d, panReady=%v)\n", st.LeadsCount, st.PanReady)
	} else {
		fmt.Printf("ready (leads=%d, panReady=%v)\n", st.LeadsCount, st.PanReady)
	}
	return nil
}

func initCmd(args []string) error {
	asJSON := false
	for _, a := range args {
		if a == "--json" {
			asJSON = true
		} else {
			return errors.New("usage: arcadery init [--json]")
		}
	}
	root := mineDir()
	panHome := filepath.Join(root, "pan")
	leadsRoot := filepath.Join(root, "leads")
	if err := os.MkdirAll(panHome, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(leadsRoot, 0o755); err != nil {
		return err
	}
	var created []string
	ensureFromTemplate := func(dst, tplName, fallback string) error {
		if _, err := os.Stat(dst); err == nil {
			return nil
		}
		text, err := readTemplateFile(root, tplName)
		if err != nil {
			text = fallback
		}
		if err := replaceFile(dst, []byte(text), 0o644); err != nil {
			return err
		}
		created = append(created, dst)
		return nil
	}
	if err := ensureFromTemplate(
		filepath.Join(panHome, "ROLE.md"),
		"ROLE.md",
		"# Pan\n\nYou are Pan, head of Arcadery.\n",
	); err != nil {
		return err
	}
	if err := ensureFromTemplate(
		filepath.Join(panHome, "roadmap.json"),
		"roadmap.json",
		"{\"project\":\"Arcadery\",\"current\":\"0.1.0\",\"versions\":[]}\n",
	); err != nil {
		return err
	}
	if asJSON {
		if created == nil {
			created = []string{}
		}
		b, _ := json.MarshalIndent(map[string]any{
			"ok":      true,
			"panDir":  panHome,
			"created": created,
			"status":  computeSetupStatus(),
		}, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	fmt.Printf("initialized Arcadery at %s (%d files created)\n", panHome, len(created))
	return nil
}

// --- Auto-map bounded hardening loop

const automapMaxPasses = 5

type automapConflict struct {
	Step    string `json:"step"`
	Skill   string `json:"skill"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type automapState struct {
	Running     bool                  `json:"running"`
	Folder      string                `json:"folder"`
	Pass        int                   `json:"pass"`
	MaxPasses   int                   `json:"maxPasses"`
	Phase       string                `json:"phase"`  // "Discovering" | "Auditing" | "Adjusting" | "Re-testing" | "Preview" | "Done"
	Status      string                `json:"status"` // "running" | "converged" | "escalated" | "cancelled" | "failed"
	Message     string                `json:"message"`
	CleanStreak int                   `json:"cleanStreak"`
	Committed   bool                  `json:"committed"`
	TargetPath  string                `json:"targetPath,omitempty"`
	PID         int                   `json:"pid,omitempty"`
	StartedAt   string                `json:"startedAt"`
	UpdatedAt   string                `json:"updatedAt"`
	Steps       map[string]stepConfig `json:"steps,omitempty"`
	Conflicts   []automapConflict     `json:"conflicts"`
}

func automapSlug(folder string) string {
	sum := sha256.Sum256([]byte(filepath.ToSlash(cleanPath(folder))))
	return hex.EncodeToString(sum[:])[:12]
}

func automapStatePath(folder string) string {
	return filepath.Join(cacheDir(), "automap", automapSlug(folder)+".json")
}

func automapCancelPath(folder string) string {
	return filepath.Join(cacheDir(), "automap", automapSlug(folder)+".cancel")
}

func writeAutomapState(path string, st automapState) {
	if path == "" {
		return
	}
	st.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if st.Conflicts == nil {
		st.Conflicts = []automapConflict{}
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if b, err := json.MarshalIndent(st, "", "  "); err == nil {
		_ = replaceFile(path, append(b, '\n'), 0o600)
	}
}

// mapSkillsToSteps proposes an initial step mapping from discovered project/global skills
// without ever modifying any skill file. Project skills take priority over defaults when
// their name or description matches a step.
func mapSkillsToSteps(folder, harness string, base projectConfig) map[string]stepConfig {
	skills := discoverSkills(folder, harness, nil)
	stepKeywords := map[string][]string{
		"plan":   {"plan", "groom", "spec", "refine", "backlog"},
		"build":  {"build", "implement", "code", "dev", "feature"},
		"review": {"review", "audit", "pr-review", "adversarial"},
		"test":   {"test", "qa", "e2e", "verify", "playwright", "cypress"},
		"ship":   {"ship", "release", "deploy", "deliver", "merge"},
		"live":   {"live", "smoke", "post-deploy", "canary"},
		"retro":  {"retro", "postmortem", "learn"},
	}

	out := map[string]stepConfig{}
	for _, step := range stepOrder {
		eff := effectiveStepConfig(folder, step, base)
		// Only override default if a non-Arcadery skill explicitly matches this step and no custom skill is already configured.
		if base.Steps[step].Skill == "" {
			best := ""
			for _, sk := range skills {
				if sk.Source == "Arcadery" {
					continue
				}
				hay := strings.ToLower(sk.Name + " " + sk.Description)
				for _, kw := range stepKeywords[step] {
					if strings.Contains(hay, kw) {
						best = sk.Name
						break
					}
				}
				if best != "" {
					break
				}
			}
			if best != "" {
				eff.Skill = best
			}
		}
		out[step] = eff
	}
	return out
}

func addUnique(list []string, val string) ([]string, bool) {
	for _, x := range list {
		if strings.EqualFold(x, val) {
			return list, false
		}
	}
	return append(list, val), true
}

func runAutomapLoop(ctx context.Context, folder, scope, harness, statePath string, noPreview bool, previewFn func(ctx context.Context, folder string) error) (automapState, error) {
	targetPath, _, err := stepTargetPath(folder, scope)
	if err != nil {
		return automapState{}, err
	}
	cancelFile := automapCancelPath(folder)
	_ = os.Remove(cancelFile)

	baseCfg, err := loadProjectConfig(folder)
	if err != nil {
		return automapState{}, err
	}

	st := automapState{
		Running:   true,
		Folder:    folder,
		Pass:      0,
		MaxPasses: automapMaxPasses,
		Phase:     "Discovering",
		Status:    "running",
		Message:   "Discovering skills and staging initial mapping",
		TargetPath: targetPath,
		PID:       os.Getpid(),
		StartedAt: time.Now().UTC().Format(time.RFC3339),
		Conflicts: []automapConflict{},
	}
	writeAutomapState(statePath, st)

	staged := mapSkillsToSteps(folder, harness, baseCfg)
	isCancelled := func() bool {
		if ctx.Err() != nil {
			return true
		}
		if _, err := os.Stat(cancelFile); err == nil {
			return true
		}
		return false
	}

	cleanStreak := 0
	var lastConflicts []automapConflict

	for pass := 1; pass <= automapMaxPasses; pass++ {
		if isCancelled() {
			st.Running = false
			st.Phase = "Done"
			st.Status = "cancelled"
			st.Message = "Cancelled by user; no configuration was written."
			st.Committed = false
			writeAutomapState(statePath, st)
			return st, nil
		}

		st.Pass = pass
		st.Phase = "Auditing"
		st.Message = fmt.Sprintf("Pass %d/%d: Auditing mapped skills", pass, automapMaxPasses)
		writeAutomapState(statePath, st)

		adjusted := false
		var hardConflicts []automapConflict

		for _, step := range stepOrder {
			eff := staged[step]
			ar := auditStep(folder, step, eff, harness)
			for _, f := range ar.Findings {
				switch f.Code {
				case "missing-verdict":
					nextG, added := addUnique(eff.Guardrails, "verdict-contract")
					if added {
						eff.Guardrails = nextG
						adjusted = true
					}
				case "missing-stage-hook":
					nextG, added := addUnique(eff.Guardrails, "stage-recording")
					if added {
						eff.Guardrails = nextG
						adjusted = true
					}
				case "mcp-disabled-tool", "mcp-disabled-reference":
					// Resolve MCP mismatch ONLY if project explicitly provides a local .mcp.json file (and never on read-only review).
					mcpPath := filepath.Join(folder, ".mcp.json")
					if step != "review" && eff.MCP == "none" {
						if info, statErr := os.Stat(mcpPath); statErr == nil && !info.IsDir() {
							eff.MCP = ".mcp.json"
							adjusted = true
							continue
						}
					}
					hardConflicts = append(hardConflicts, automapConflict{
						Step:    step,
						Skill:   eff.Skill,
						Code:    f.Code,
						Message: f.Message,
					})
				default:
					// Hard Static warning (e.g. affirmative edit directive on review/test) is NEVER silently suppressed.
					if f.Severity == "warning" {
						hardConflicts = append(hardConflicts, automapConflict{
							Step:    step,
							Skill:   eff.Skill,
							Code:    f.Code,
							Message: f.Message,
						})
					}
				}
			}
			staged[step] = eff
		}

		lastConflicts = hardConflicts
		if adjusted {
			cleanStreak = 0
			st.CleanStreak = 0
			st.Phase = "Adjusting"
			st.Message = fmt.Sprintf("Pass %d/%d: Adjusting deterministic guardrails", pass, automapMaxPasses)
			st.Conflicts = hardConflicts
			writeAutomapState(statePath, st)
			continue
		}

		if len(hardConflicts) > 0 {
			cleanStreak = 0
			st.CleanStreak = 0
			st.Conflicts = hardConflicts
			st.Phase = "Re-testing"
			st.Message = fmt.Sprintf("Pass %d/%d: Found %d unresolvable static warning(s)", pass, automapMaxPasses, len(hardConflicts))
			writeAutomapState(statePath, st)
			continue
		}

		// Clean audit pass: run isolated preview check if GUI preview is enabled.
		if !noPreview && previewFn != nil {
			st.Phase = "Preview"
			st.Message = fmt.Sprintf("Pass %d/%d: Re-testing in isolated preview window", pass, automapMaxPasses)
			writeAutomapState(statePath, st)
			if err := previewFn(ctx, folder); err != nil {
				st.Running = false
				st.Phase = "Done"
				if isCancelled() {
					st.Status = "cancelled"
					st.Message = "Cancelled during preview; no configuration was written."
				} else {
					st.Status = "failed"
					st.Message = fmt.Sprintf("Preview verification failed: %v; no configuration was written.", err)
				}
				st.Committed = false
				writeAutomapState(statePath, st)
				return st, err
			}
		}

		cleanStreak++
		st.CleanStreak = cleanStreak
		st.Phase = "Re-testing"
		st.Message = fmt.Sprintf("Pass %d/%d: Clean pass (%d/2 consecutive)", pass, automapMaxPasses, cleanStreak)
		writeAutomapState(statePath, st)

		if cleanStreak >= 2 {
			// Converged: commit staged step overrides atomically via replaceFile.
			commitSteps := map[string]stepConfig{}
			for _, step := range stepOrder {
				eff := staged[step]
				def := defaultStepConfigFor(step)
				var ov stepConfig
				if eff.Skill != def.Skill {
					ov.Skill = eff.Skill
				}
				if len(eff.Guardrails) > 0 {
					ov.Guardrails = append([]string(nil), eff.Guardrails...)
				}
				if eff.MCP != "" && eff.MCP != def.MCP {
					ov.MCP = eff.MCP
				}
				if len(eff.Companions) > 0 {
					ov.Companions = append([]string(nil), eff.Companions...)
				}
				if ov.Skill != "" || len(ov.Guardrails) > 0 || ov.MCP != "" || len(ov.Companions) > 0 {
					commitSteps[step] = ov
				}
			}
			if err := updateJSONFile(targetPath, func(m map[string]any) error {
				if len(commitSteps) == 0 {
					// Still write an empty steps map or preserve existing file cleanly on clean convergence.
					if _, exists := m["steps"]; !exists {
						m["steps"] = map[string]any{}
					}
					return nil
				}
				existing := map[string]any{}
				if raw, ok := m["steps"].(map[string]any); ok {
					for k, v := range raw {
						existing[k] = v
					}
				}
				for step, ov := range commitSteps {
					b, err := json.Marshal(ov)
					if err != nil {
						return err
					}
					var obj map[string]any
					if err := json.Unmarshal(b, &obj); err != nil {
						return err
					}
					existing[step] = obj
				}
				m["steps"] = existing
				return nil
			}); err != nil {
				st.Running = false
				st.Phase = "Done"
				st.Status = "failed"
				st.Message = fmt.Sprintf("Failed to commit config: %v", err)
				st.Committed = false
				writeAutomapState(statePath, st)
				return st, err
			}
			st.Running = false
			st.Phase = "Done"
			st.Status = "converged"
			st.Committed = true
			st.Steps = staged
			st.Conflicts = []automapConflict{}
			st.Message = fmt.Sprintf("Hardened and committed after %d passes (%d consecutive clean passes).", pass, cleanStreak)
			writeAutomapState(statePath, st)
			return st, nil
		}
	}

	// Exhausted max passes without 2 consecutive clean passes: ZERO writes to targetPath.
	st.Running = false
	st.Phase = "Done"
	st.Status = "escalated"
	st.Committed = false
	st.Conflicts = lastConflicts
	st.Message = fmt.Sprintf("Escalated after %d passes with %d unresolvable conflict(s); no configuration was written.", automapMaxPasses, len(lastConflicts))
	writeAutomapState(statePath, st)
	return st, nil
}

func defaultAutomapPreview(ctx context.Context, folder string) error {
	checkout := appHomeDir()
	shot := filepath.Join(cacheDir(), "automap", automapSlug(folder)+"-preview.png")
	args := []string{"preview", checkout, "--panel", "delivery", "--width", "1000", "--shot", shot}
	if _, err := os.Stat(filepath.Join(folder, "roadmap.json")); err == nil {
		args = append(args, "--roadmap", filepath.Join(folder, "roadmap.json"))
	}
	cmd := exec.CommandContext(ctx, arcaderyBin(), args...)
	out, err := cmd.CombinedOutput()
	_ = os.Remove(shot)
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func automapRunCmd(args []string) error {
	const usage = "usage: arcadery automap-run --folder <f> [--no-preview] [--scope repo|local] [--harness <h>] [--state <file>] [--json]"
	folder := "."
	scope := "repo"
	harness := runsOn()
	statePath := ""
	noPreview := false
	asJSON := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--no-preview":
			noPreview = true
		case "--json":
			asJSON = true
		case "--folder", "--scope", "--harness", "--state":
			if i+1 >= len(args) {
				return errors.New(usage)
			}
			val := args[i+1]
			switch args[i] {
			case "--folder":
				folder = val
			case "--scope":
				scope = val
			case "--harness":
				harness = val
			case "--state":
				statePath = val
			}
			i++
		default:
			return errors.New(usage)
		}
	}
	absFolder, err := filepath.Abs(folder)
	if err != nil {
		return err
	}
	folder = cleanPath(absFolder)
	if statePath == "" {
		statePath = automapStatePath(folder)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), termSignals()...)
	defer cancel()

	st, runErr := runAutomapLoop(ctx, folder, scope, harness, statePath, noPreview, defaultAutomapPreview)
	if asJSON {
		b, _ := json.MarshalIndent(st, "", "  ")
		fmt.Println(string(b))
		if runErr != nil {
			return runErr
		}
		return nil
	}
	if runErr != nil {
		return runErr
	}
	fmt.Printf("%s: %s\n", st.Status, st.Message)
	return nil
}

func automapCancelCmd(args []string) error {
	const usage = "usage: arcadery automap-cancel --folder <f> [--json]"
	folder := "."
	asJSON := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--json":
			asJSON = true
		case "--folder":
			if i+1 >= len(args) {
				return errors.New(usage)
			}
			folder = args[i+1]
			i++
		default:
			return errors.New(usage)
		}
	}
	absFolder, err := filepath.Abs(folder)
	if err != nil {
		return err
	}
	folder = cleanPath(absFolder)
	cancelFile := automapCancelPath(folder)
	_ = os.MkdirAll(filepath.Dir(cancelFile), 0o755)
	_ = replaceFile(cancelFile, []byte("cancel\n"), 0o600)

	// Also signal any running automap worker recorded in state file.
	stoppedPID := 0
	if raw, err := os.ReadFile(automapStatePath(folder)); err == nil {
		var st automapState
		if json.Unmarshal(raw, &st) == nil && st.Running && st.PID > 0 && st.PID != os.Getpid() {
			if p, err := os.FindProcess(st.PID); err == nil {
				_ = stopProcess(p)
				stoppedPID = st.PID
			}
			st.Running = false
			st.Status = "cancelled"
			st.Phase = "Done"
			st.Message = "Cancelled by user; no configuration was written."
			writeAutomapState(automapStatePath(folder), st)
		}
	}
	if asJSON {
		b, _ := json.MarshalIndent(map[string]any{"ok": true, "folder": folder, "stoppedPid": stoppedPID}, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	fmt.Printf("cancelled automap for %s\n", folder)
	return nil
}
