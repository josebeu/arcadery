package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

var stepOrder = []string{"plan", "build", "review", "test", "ship", "live", "retro"}

var defaultStepSkills = map[string]string{
	"plan":   "plan-version",
	"build":  "build-spec",
	"review": "adversarial-review",
	"test":   "test-as-user",
	"ship":   "deliver",
	"live":   "test-as-user",
	"retro":  "retro",
}

func isValidStep(step string) bool {
	_, ok := defaultStepSkills[step]
	return ok
}

type discoveredSkill struct {
	Name        string `json:"name"`
	Source      string `json:"source"` // "Arcadery" | "Global" | "Project"
	Path        string `json:"path"`
	SkillMD     string `json:"skillMD"`
	Description string `json:"description,omitempty"`
}

type stepView struct {
	Step       string      `json:"step"`
	Effective  stepConfig  `json:"effective"`
	Override   stepConfig  `json:"override"`
	Default    stepConfig  `json:"default"`
	Scope      string      `json:"scope"`
	TargetPath string      `json:"targetPath"`
	GitTracked bool        `json:"gitTracked"`
	ConfigHash string      `json:"configHash"`
	Audit      auditResult `json:"audit"`
}

type stepRisk struct {
	ID         string `json:"id"`
	Step       string `json:"step"`
	Severity   string `json:"severity"` // "high" | "warning"
	Title      string `json:"title"`
	Detail     string `json:"detail"`
	ConfigHash string `json:"configHash"`
	Acked      bool   `json:"acked"`
}

type riskAckEntry struct {
	Hash    string `json:"hash"`
	AckedAt string `json:"ackedAt"`
}

func defaultStepConfigFor(step string) stepConfig {
	fr := true
	cm := false
	sc := stepConfig{
		Skill:         defaultStepSkills[step],
		MCP:           "none",
		CodeMode:      &cm,
		Parallel:      "subagents",
		FreshReviewer: &fr,
		MaxRounds:     roundsMost,
	}
	if step == "ship" {
		sc.Close = "tag"
	}
	return sc
}

func effectiveStepConfig(folder, step string, cfg projectConfig) stepConfig {
	def := defaultStepConfigFor(step)
	// Inherit project-level defaults before per-step overrides.
	if cfg.Model != "" {
		def.Model = cfg.Model
	}
	if cfg.Effort != "" {
		def.Effort = cfg.Effort
	}
	if cfg.MCP != "" {
		def.MCP = cfg.MCP
	}
	if len(cfg.SkillDirs) > 0 {
		def.SkillDirs = append([]string(nil), cfg.SkillDirs...)
	}
	// On ship, fall back to roadmap.json's close mode if present.
	if step == "ship" && folder != "" {
		if _, r, err := readRoadmapAt(filepath.Join(folder, "roadmap.json")); err == nil {
			def.Close = closeMode(r)
		}
	}
	if ov, ok := cfg.Steps[step]; ok {
		return mergeStepConfig(def, ov)
	}
	return def
}

// projectMaxRounds returns the effective maxRounds for folder (checking build/review/test overrides, else roundsMost).
func projectMaxRounds(folder string) int {
	if folder == "" {
		return roundsMost
	}
	cfg, err := loadProjectConfig(folder)
	if err != nil {
		return roundsMost
	}
	for _, s := range []string{"build", "review", "test"} {
		if sc, ok := cfg.Steps[s]; ok && sc.MaxRounds > 0 {
			return sc.MaxRounds
		}
	}
	return roundsMost
}

// projectFreshReviewer returns false only when the project explicitly sets review.freshReviewer = false.
func projectFreshReviewer(folder string) bool {
	if folder == "" {
		return true
	}
	cfg, err := loadProjectConfig(folder)
	if err != nil {
		return true
	}
	if sc, ok := cfg.Steps["review"]; ok && sc.FreshReviewer != nil {
		return *sc.FreshReviewer
	}
	return true
}

// projectCloseMode returns ship.close override if configured, else roadmap.json's close mode.
func projectCloseMode(folder string, r *object) string {
	if folder != "" {
		if cfg, err := loadProjectConfig(folder); err == nil {
			if sc, ok := cfg.Steps["ship"]; ok && sc.Close != "" {
				return sc.Close
			}
		}
	}
	return closeMode(r)
}

func resolveSkillDir(folder, harness, skill string) string {
	skill = strings.TrimSpace(skill)
	if skill == "" || skill != filepath.Base(skill) {
		return ""
	}
	hasSkillMD := func(dir string) bool {
		if dir == "" {
			return false
		}
		_, err := os.Stat(filepath.Join(dir, "SKILL.md"))
		return err == nil
	}

	var extraDirs []string
	if folder != "" {
		if cfg, err := loadProjectConfig(folder); err == nil {
			extraDirs = append(extraDirs, cfg.SkillDirs...)
			for _, sc := range cfg.Steps {
				extraDirs = append(extraDirs, sc.SkillDirs...)
			}
		}
	}
	for _, d := range extraDirs {
		dir := expandUserDir(d, folder)
		cand := filepath.Join(dir, skill)
		if hasSkillMD(cand) {
			return cand
		}
	}
	if folder != "" {
		cand := filepath.Join(folder, ".claude", "skills", skill)
		if hasSkillMD(cand) {
			return cand
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		cand := filepath.Join(home, ".claude", "skills", skill)
		if hasSkillMD(cand) {
			return cand
		}
	}
	return skillDirFor(harness, skill)
}

func expandUserDir(dir, baseFolder string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	if dir == "~" || strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if dir == "~" {
				return home
			}
			return filepath.Join(home, dir[2:])
		}
	}
	if !filepath.IsAbs(dir) && baseFolder != "" {
		return filepath.Join(baseFolder, dir)
	}
	return filepath.Clean(dir)
}

func parseSkillDescription(skillMD string) string {
	raw, err := os.ReadFile(skillMD)
	if err != nil {
		return ""
	}
	lines := strings.Split(string(raw), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return ""
	}
	for _, line := range lines[1:] {
		t := strings.TrimSpace(line)
		if t == "---" {
			break
		}
		if rest, ok := strings.CutPrefix(t, "description:"); ok {
			return strings.Trim(strings.TrimSpace(rest), `"'`)
		}
	}
	return ""
}

func discoverSkills(folder, harness string, extraDirs []string) []discoveredSkill {
	seen := map[string]discoveredSkill{}
	addDir := func(root, source string) {
		if root == "" {
			return
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			dir := filepath.Join(root, name)
			md := filepath.Join(dir, "SKILL.md")
			if _, err := os.Stat(md); err != nil {
				continue
			}
			seen[name] = discoveredSkill{
				Name:        name,
				Source:      source,
				Path:        dir,
				SkillMD:     md,
				Description: parseSkillDescription(md),
			}
		}
	}

	// Lowest precedence first so Project overrides Global overrides Arcadery.
	addDir(filepath.Join(mineDir(), "skills"), "Arcadery")
	if harness == claude {
		addDir(filepath.Join(mineDir(), "skills-claude"), "Arcadery")
	}
	managed := readSkillsManifest(mineDir())
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		globalRoot := filepath.Join(home, ".claude", "skills")
		if entries, err := os.ReadDir(globalRoot); err == nil {
			for _, e := range entries {
				if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				name := e.Name()
				if managed[name] {
					if _, exists := seen[name]; exists {
						continue // Keep Arcadery badge for Arcadery-managed copies.
					}
				}
				dir := filepath.Join(globalRoot, name)
				md := filepath.Join(dir, "SKILL.md")
				if _, err := os.Stat(md); err != nil {
					continue
				}
				seen[name] = discoveredSkill{
					Name:        name,
					Source:      "Global",
					Path:        dir,
					SkillMD:     md,
					Description: parseSkillDescription(md),
				}
			}
		}
	}
	if folder != "" {
		addDir(filepath.Join(folder, ".claude", "skills"), "Project")
		if cfg, err := loadProjectConfig(folder); err == nil {
			for _, d := range cfg.SkillDirs {
				addDir(expandUserDir(d, folder), "Project")
			}
			for _, sc := range cfg.Steps {
				for _, d := range sc.SkillDirs {
					addDir(expandUserDir(d, folder), "Project")
				}
			}
		}
	}
	for _, d := range extraDirs {
		addDir(expandUserDir(d, folder), "Project")
	}

	out := make([]discoveredSkill, 0, len(seen))
	for _, s := range seen {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			order := map[string]int{"Project": 0, "Global": 1, "Arcadery": 2}
			return order[out[i].Source] < order[out[j].Source]
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func stepTargetPath(folder, scope string) (string, string, error) {
	if scope == "" {
		scope = "repo"
	}
	if scope != "repo" && scope != "local" {
		return "", "", fmt.Errorf("invalid --scope %q: must be repo or local", scope)
	}
	clean := cleanPath(folder)
	if scope == "repo" {
		if clean == "" {
			return "", "", errors.New("--folder is required")
		}
		return filepath.Join(clean, ".arcadery.json"), "repo", nil
	}
	// local scope: Pan uses mine/pan/project.json (isolated from global mine/pan/config.json);
	// led projects use mine/leads/<id>/lead.json; unled projects fall back to <folder>/.arcadery.json.
	if clean == cleanPath(panDir()) {
		return filepath.Join(panDir(), "project.json"), "local", nil
	}
	if s, ok := shepherdOf(clean); ok && s.home != "" && cleanPath(s.home) != cleanPath(panDir()) {
		return filepath.Join(s.home, "lead.json"), "local", nil
	}
	if clean == "" {
		return "", "", errors.New("--folder is required")
	}
	return filepath.Join(clean, ".arcadery.json"), "repo", nil
}

func isGitTrackedFile(path string) bool {
	if path == "" {
		return false
	}
	dir := filepath.Dir(path)
	if _, err := os.Stat(dir); err != nil {
		return false
	}
	top, err := gitTopLevel(dir)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(top, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return false
	}
	// If explicitly tracked in git index, return true.
	if err := exec.Command("git", "-C", top, "ls-files", "--error-unmatch", rel).Run(); err == nil {
		return true
	}
	// If ignored by .gitignore, not tracked.
	if err := exec.Command("git", "-C", top, "check-ignore", "-q", rel).Run(); err == nil {
		return false
	}
	// Inside a repo and not ignored: if inside mine/leads or mine/pan/project.json, local-only.
	slash := filepath.ToSlash(rel)
	if strings.HasPrefix(slash, "mine/leads/") || slash == "mine/pan/project.json" || slash == "mine/pan/config.json" {
		return false
	}
	return filepath.Base(path) == ".arcadery.json"
}

func stepConfigHash(folder, step string, eff stepConfig, skillMD string) string {
	h := sha256.New()
	raw, _ := json.Marshal(eff)
	h.Write([]byte(step))
	h.Write([]byte{0})
	h.Write(raw)
	h.Write([]byte{0})
	if skillMD != "" {
		if data, err := os.ReadFile(skillMD); err == nil {
			sum := sha256.Sum256(data)
			h.Write(sum[:])
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func riskAcksPath() string {
	return filepath.Join(cacheDir(), "risk-acks.json")
}

func loadRiskAcks() map[string]riskAckEntry {
	out := map[string]riskAckEntry{}
	raw, err := os.ReadFile(riskAcksPath())
	if err != nil {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}

func riskAckKey(folder, step, riskID string) string {
	return filepath.ToSlash(cleanPath(folder)) + "|" + step + "|" + riskID
}

func saveRiskAck(folder, step, riskID, hash string, unack bool) error {
	acks := loadRiskAcks()
	key := riskAckKey(folder, step, riskID)
	if unack {
		delete(acks, key)
	} else {
		acks[key] = riskAckEntry{Hash: hash, AckedAt: time.Now().UTC().Format(time.RFC3339)}
	}
	if err := os.MkdirAll(filepath.Dir(riskAcksPath()), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(acks, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(riskAcksPath(), append(data, '\n'), 0o600)
}

func computeProjectRisks(folder, harness string, includeAcked bool) ([]stepRisk, error) {
	cfg, err := loadProjectConfig(folder)
	if err != nil {
		return nil, err
	}
	acks := loadRiskAcks()
	var out []stepRisk
	add := func(step, id, severity, title, detail, hash string) {
		entry, ok := acks[riskAckKey(folder, step, id)]
		acked := ok && entry.Hash == hash && hash != ""
		if acked && !includeAcked {
			return
		}
		out = append(out, stepRisk{
			ID:         id,
			Step:       step,
			Severity:   severity,
			Title:      title,
			Detail:     detail,
			ConfigHash: hash,
			Acked:      acked,
		})
	}

	for _, step := range stepOrder {
		eff := effectiveStepConfig(folder, step, cfg)
		ar := auditStep(folder, step, eff, harness)
		hash := stepConfigHash(folder, step, eff, ar.SkillMD)

		if step == "review" && eff.FreshReviewer != nil && !*eff.FreshReviewer {
			add("review", "fresh-reviewer-disabled", "high",
				"Fresh reviewer disabled on Review",
				"Review may accept verdicts from the builder/shepherd without a fresh independent subagent.",
				hash)
		}
		if step == "review" && eff.MCP != "" && eff.MCP != "none" {
			add("review", "review-mcp-enabled", "warning",
				"MCP enabled on Review",
				fmt.Sprintf("Review step runs with mcp=%q instead of read-only \"none\".", eff.MCP),
				hash)
		}
		if step == "ship" && eff.Close == "none" {
			add("ship", "ship-close-none", "warning",
				"Release close check disabled on Ship",
				"Ship step uses close=\"none\" and skips tag/PR merge verification before Retro.",
				hash)
		}
		if ar.Status == auditStatusWarning {
			var msgs []string
			for _, f := range ar.Findings {
				if f.Severity == "warning" {
					msgs = append(msgs, f.Message)
				}
			}
			add(step, "audit-warning-"+step, "high",
				fmt.Sprintf("Skill Audit static warning on %s (%s)", step, eff.Skill),
				strings.Join(msgs, " "),
				hash)
		}
	}
	return out, nil
}

func stepsRun(args []string) error {
	const usage = `usage: arcadery steps <list|get|set|reset|audit|risks|ack> [--folder <dir>] [--json]
  list   [--folder <f>] [--harness <h>] [--json]
  get    [<step>] [--folder <f>] [--scope repo|local] [--harness <h>] [--json]
  set    <step> [--folder <f>] [--scope repo|local] [--skill <s>] [--companions a,b]
         [--skill-dirs d1,d2] [--guardrails g1,g2] [--model <m>] [--effort <e>]
         [--mcp none|keep|<path>] [--code-mode true|false] [--parallel subagents|swarm|off]
         [--fresh-reviewer true|false] [--max-rounds N] [--close tag|pr|none] [--json-patch <json>] [--json]
  reset  <step> [--folder <f>] [--scope repo|local] [--json]
  audit  [<step>] [--folder <f>] [--skill <s>] [--harness <h>] [--json]
  risks  [--folder <f>] [--harness <h>] [--include-acked] [--json]
  ack    --folder <f> --step <step> --risk <id> --hash <sha> [--unack] [--json]`
	if len(args) == 0 {
		return errors.New(usage)
	}
	sub := args[0]
	rest := args[1:]
	folder := "."
	scope := "repo"
	harness := runsOn()
	asJSON := false
	includeAcked := false
	unack := false
	var pos []string
	flags := map[string]string{}

	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		if !strings.HasPrefix(arg, "--") {
			pos = append(pos, arg)
			continue
		}
		switch arg {
		case "--json":
			asJSON = true
		case "--include-acked":
			includeAcked = true
		case "--unack":
			unack = true
		default:
			if i+1 >= len(rest) {
				return fmt.Errorf("missing value for %s\n%s", arg, usage)
			}
			val := rest[i+1]
			i++
			switch arg {
			case "--folder":
				folder = val
			case "--scope":
				scope = val
			case "--harness":
				harness = val
			default:
				flags[strings.TrimPrefix(arg, "--")] = val
			}
		}
	}
	absFolder, err := filepath.Abs(folder)
	if err != nil {
		return err
	}
	folder = cleanPath(absFolder)

	printJSON := func(v any) error {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}

	switch sub {
	case "list":
		skills := discoverSkills(folder, harness, nil)
		if asJSON {
			return printJSON(map[string]any{"folder": folder, "skills": skills})
		}
		for _, s := range skills {
			fmt.Printf("%-24s %-10s %s\n", s.Name, s.Source, s.Path)
		}
		return nil

	case "get":
		cfg, err := loadProjectConfig(folder)
		if err != nil {
			return err
		}
		targetPath, resolvedScope, err := stepTargetPath(folder, scope)
		if err != nil {
			return err
		}
		tracked := isGitTrackedFile(targetPath)
		var targetCfg projectConfig
		if tc, ok, err := readConfigFile(targetPath); err == nil && ok {
			targetCfg = tc
		}
		buildView := func(step string) stepView {
			eff := effectiveStepConfig(folder, step, cfg)
			ar := auditStep(folder, step, eff, harness)
			return stepView{
				Step:       step,
				Effective:  eff,
				Override:   targetCfg.Steps[step],
				Default:    defaultStepConfigFor(step),
				Scope:      resolvedScope,
				TargetPath: targetPath,
				GitTracked: tracked,
				ConfigHash: stepConfigHash(folder, step, eff, ar.SkillMD),
				Audit:      ar,
			}
		}
		if len(pos) == 1 {
			if !isValidStep(pos[0]) {
				return fmt.Errorf("unknown step %q", pos[0])
			}
			v := buildView(pos[0])
			if asJSON {
				return printJSON(v)
			}
			fmt.Printf("%s: skill=%s audit=%s target=%s\n", v.Step, v.Effective.Skill, v.Audit.Status, v.TargetPath)
			return nil
		}
		if len(pos) > 1 {
			return errors.New(usage)
		}
		views := make([]stepView, 0, len(stepOrder))
		for _, s := range stepOrder {
			views = append(views, buildView(s))
		}
		if asJSON {
			return printJSON(map[string]any{
				"folder":     folder,
				"scope":      resolvedScope,
				"targetPath": targetPath,
				"gitTracked": tracked,
				"steps":      views,
			})
		}
		for _, v := range views {
			fmt.Printf("%-8s %-20s %-18s\n", v.Step, v.Effective.Skill, v.Audit.Status)
		}
		return nil

	case "set":
		if len(pos) != 1 || !isValidStep(pos[0]) {
			return fmt.Errorf("specify a valid step (%s)", strings.Join(stepOrder, ", "))
		}
		step := pos[0]
		targetPath, resolvedScope, err := stepTargetPath(folder, scope)
		if err != nil {
			return err
		}
		var patch stepConfig
		if rawPatch := strings.TrimSpace(flags["json-patch"]); rawPatch != "" {
			if err := json.Unmarshal([]byte(rawPatch), &patch); err != nil {
				return fmt.Errorf("--json-patch: %w", err)
			}
		}
		if v, ok := flags["skill"]; ok {
			patch.Skill = strings.TrimSpace(v)
		}
		if v, ok := flags["companions"]; ok {
			patch.Companions = splitCSV(v)
		}
		if v, ok := flags["skill-dirs"]; ok {
			patch.SkillDirs = splitCSV(v)
		}
		if v, ok := flags["guardrails"]; ok {
			patch.Guardrails = splitCSV(v)
		}
		if v, ok := flags["model"]; ok {
			patch.Model = strings.TrimSpace(v)
		}
		if v, ok := flags["effort"]; ok {
			patch.Effort = strings.TrimSpace(v)
		}
		if v, ok := flags["mcp"]; ok {
			patch.MCP = strings.TrimSpace(v)
		}
		if v, ok := flags["code-mode"]; ok {
			b, err := strconv.ParseBool(strings.TrimSpace(v))
			if err != nil {
				return fmt.Errorf("--code-mode: %w", err)
			}
			patch.CodeMode = &b
		}
		if v, ok := flags["parallel"]; ok {
			p := strings.TrimSpace(v)
			if p != "" && p != "subagents" && p != "swarm" && p != "off" {
				return fmt.Errorf("--parallel must be subagents, swarm, or off, not %q", p)
			}
			patch.Parallel = p
		}
		if v, ok := flags["fresh-reviewer"]; ok {
			b, err := strconv.ParseBool(strings.TrimSpace(v))
			if err != nil {
				return fmt.Errorf("--fresh-reviewer: %w", err)
			}
			patch.FreshReviewer = &b
		}
		if v, ok := flags["max-rounds"]; ok {
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil || n < 1 || n > 20 {
				return fmt.Errorf("--max-rounds must be 1..20, not %q", v)
			}
			patch.MaxRounds = n
		}
		if v, ok := flags["close"]; ok {
			c := strings.TrimSpace(v)
			if c != "" && c != "tag" && c != "pr" && c != "none" {
				return fmt.Errorf("--close must be tag, pr, or none, not %q", c)
			}
			patch.Close = c
		}
		if err := writeStepOverride(targetPath, step, patch, flags["json-patch"] != ""); err != nil {
			return err
		}
		cfg, err := loadProjectConfig(folder)
		if err != nil {
			return err
		}
		eff := effectiveStepConfig(folder, step, cfg)
		ar := auditStep(folder, step, eff, harness)
		res := stepView{
			Step:       step,
			Effective:  eff,
			Override:   patch,
			Default:    defaultStepConfigFor(step),
			Scope:      resolvedScope,
			TargetPath: targetPath,
			GitTracked: isGitTrackedFile(targetPath),
			ConfigHash: stepConfigHash(folder, step, eff, ar.SkillMD),
			Audit:      ar,
		}
		if asJSON {
			return printJSON(res)
		}
		fmt.Printf("updated %s in %s\n", step, targetPath)
		return nil

	case "reset":
		if len(pos) != 1 || !isValidStep(pos[0]) {
			return fmt.Errorf("specify a valid step (%s)", strings.Join(stepOrder, ", "))
		}
		step := pos[0]
		targetPath, resolvedScope, err := stepTargetPath(folder, scope)
		if err != nil {
			return err
		}
		if err := deleteStepOverride(targetPath, step); err != nil {
			return err
		}
		cfg, _ := loadProjectConfig(folder)
		eff := effectiveStepConfig(folder, step, cfg)
		ar := auditStep(folder, step, eff, harness)
		res := stepView{
			Step:       step,
			Effective:  eff,
			Default:    defaultStepConfigFor(step),
			Scope:      resolvedScope,
			TargetPath: targetPath,
			GitTracked: isGitTrackedFile(targetPath),
			ConfigHash: stepConfigHash(folder, step, eff, ar.SkillMD),
			Audit:      ar,
		}
		if asJSON {
			return printJSON(res)
		}
		fmt.Printf("reset %s in %s\n", step, targetPath)
		return nil

	case "audit":
		cfg, err := loadProjectConfig(folder)
		if err != nil {
			return err
		}
		if len(pos) == 1 {
			if !isValidStep(pos[0]) {
				return fmt.Errorf("unknown step %q", pos[0])
			}
			eff := effectiveStepConfig(folder, pos[0], cfg)
			if sk := strings.TrimSpace(flags["skill"]); sk != "" {
				eff.Skill = sk
			}
			ar := auditStep(folder, pos[0], eff, harness)
			if asJSON {
				return printJSON(ar)
			}
			fmt.Printf("%s (%s): %s\n", ar.Step, ar.Skill, ar.Status)
			for _, f := range ar.Findings {
				fmt.Printf("  [%s] %s: %s\n", f.Severity, f.Code, f.Message)
			}
			return nil
		}
		if len(pos) > 1 {
			return errors.New(usage)
		}
		var all []auditResult
		for _, s := range stepOrder {
			eff := effectiveStepConfig(folder, s, cfg)
			all = append(all, auditStep(folder, s, eff, harness))
		}
		if asJSON {
			return printJSON(map[string]any{"folder": folder, "audits": all})
		}
		for _, ar := range all {
			fmt.Printf("%-8s %-20s %s\n", ar.Step, ar.Skill, ar.Status)
		}
		return nil

	case "risks":
		risks, err := computeProjectRisks(folder, harness, includeAcked)
		if err != nil {
			return err
		}
		if asJSON {
			if risks == nil {
				risks = []stepRisk{}
			}
			return printJSON(map[string]any{"folder": folder, "risks": risks})
		}
		if len(risks) == 0 {
			fmt.Println("no active risks")
			return nil
		}
		for _, r := range risks {
			fmt.Printf("[%s] %s (%s): %s\n", r.Severity, r.Step, r.ID, r.Title)
		}
		return nil

	case "ack":
		step := strings.TrimSpace(flags["step"])
		riskID := strings.TrimSpace(flags["risk"])
		hash := strings.TrimSpace(flags["hash"])
		if !isValidStep(step) || riskID == "" || (!unack && hash == "") {
			return errors.New("usage: arcadery steps ack --folder <f> --step <step> --risk <id> --hash <sha> [--unack] [--json]")
		}
		if err := saveRiskAck(folder, step, riskID, hash, unack); err != nil {
			return err
		}
		if asJSON {
			return printJSON(map[string]any{"ok": true, "step": step, "risk": riskID, "acked": !unack})
		}
		if unack {
			fmt.Printf("cleared ack for %s/%s\n", step, riskID)
		} else {
			fmt.Printf("acknowledged %s/%s\n", step, riskID)
		}
		return nil

	default:
		return errors.New(usage)
	}
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func writeStepOverride(targetPath, step string, patch stepConfig, replaceStep bool) error {
	return updateJSONFile(targetPath, func(m map[string]any) error {
		stepsMap := map[string]any{}
		if raw, ok := m["steps"].(map[string]any); ok {
			for k, v := range raw {
				stepsMap[k] = v
			}
		}
		var next stepConfig
		if !replaceStep {
			if existingRaw, ok := stepsMap[step]; ok {
				if b, err := json.Marshal(existingRaw); err == nil {
					_ = json.Unmarshal(b, &next)
				}
			}
			next = mergeStepConfig(next, patch)
		} else {
			next = patch
		}
		b, err := json.Marshal(next)
		if err != nil {
			return err
		}
		var obj map[string]any
		if err := json.Unmarshal(b, &obj); err != nil {
			return err
		}
		if len(obj) == 0 {
			delete(stepsMap, step)
		} else {
			stepsMap[step] = obj
		}
		if len(stepsMap) == 0 {
			delete(m, "steps")
		} else {
			m["steps"] = stepsMap
		}
		return nil
	})
}

func deleteStepOverride(targetPath, step string) error {
	if _, err := os.Stat(targetPath); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return updateJSONFile(targetPath, func(m map[string]any) error {
		raw, ok := m["steps"].(map[string]any)
		if !ok {
			return nil
		}
		delete(raw, step)
		if len(raw) == 0 {
			delete(m, "steps")
		} else {
			m["steps"] = raw
		}
		return nil
	})
}
