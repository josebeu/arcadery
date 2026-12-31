package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// A lead is a project's shepherd with a character and memory of its own, in
// mine/leads/<name>: lead.json (name, project, folder, model, effort, face), ROLE.md, MEMORY.md
// and memory/. `mine lead <name>` runs it as Claude Code in the project's folder, again whenever
// it ends, and picks the same conversation up each time. Its files are read anew at each start.
type lead struct {
	Name          string                `json:"name"`
	Project       string                `json:"project"`
	Folder        string                `json:"folder"`
	Face          string                `json:"face,omitempty"`
	Model         string                `json:"model,omitempty"`
	Effort        string                `json:"effort,omitempty"`
	MCP           string                `json:"mcp,omitempty"`
	MCPServers    map[string]any        `json:"mcpServers,omitempty"`
	KeepPlugins   *bool                 `json:"keepPlugins,omitempty"`
	AllowedModels []string              `json:"allowedModels,omitempty"`
	SkillDirs     []string              `json:"skillDirs,omitempty"`
	Steps         map[string]stepConfig `json:"steps,omitempty"`
}

var leadIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

func leadRun(args []string) error {
	if len(args) > 0 && args[0] == "add" {
		return leadAdd(args[1:])
	}
	if len(args) != 1 || args[0] != filepath.Base(args[0]) {
		return errors.New("usage: arcadery lead <name> | arcadery lead add <id> --project <p> --folder <dir> [--name <n>] [--kind semver|jira] [--mcp none|keep|<path>] [--model <m>] [--effort <e>]")
	}
	root := mineDir()
	home := filepath.Join(root, "leads", args[0])
	return keepGoing(args[0], func() (*exec.Cmd, error) {
		text, err := os.ReadFile(filepath.Join(home, "lead.json"))
		if err != nil {
			return nil, err
		}
		var l lead
		if err := json.Unmarshal(text, &l); err != nil {
			return nil, err
		}
		prompt, err := leadPrompt(root, home)
		if err != nil {
			return nil, err
		}
		agyRole, err := leadAgyRole(root, home)
		if err != nil {
			return nil, err
		}
		return sitter{
			name: l.Name, home: home, folder: l.Folder,
			read:        []string{filepath.Join(root, "orchestrator.md"), filepath.Join(home, "ROLE.md"), filepath.Join(home, "MEMORY.md")},
			agyRoleText: agyRole,
			claude:      func(id string, resume bool) ([]string, error) { return leadArgs(l, id, resume, home, prompt) },
		}.next()
	})
}

func leadArgs(l lead, id string, resume bool, home, prompt string) ([]string, error) {
	cfg, err := loadLeadConfig(l, home)
	if err != nil {
		return nil, err
	}
	mcp, err := mcpArgs(cfg, home)
	if err != nil {
		return nil, err
	}
	session := "--session-id"
	if resume {
		session = "--resume"
	}
	args := []string{session, id, "--name", l.Name, "--add-dir", home, "--append-system-prompt", prompt}
	if cfg.Model != "" {
		args = append(args, "--model", cfg.Model)
	}
	if cfg.Effort != "" {
		args = append(args, "--effort", cfg.Effort)
	}
	keep := cfg.KeepPlugins != nil && *cfg.KeepPlugins
	args = append(args, sitterSettings(keep)...)
	return append(args, mcp...), nil
}

// leadPrompt is what every shepherd is told, then who this one is and what it remembers.
func leadPrompt(root, home string) (string, error) {
	var parts []string
	for _, path := range []string{filepath.Join(root, "orchestrator.md"), filepath.Join(home, "ROLE.md"), filepath.Join(home, "MEMORY.md")} {
		text, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		parts = append(parts, strings.TrimSpace(string(text)))
	}
	parts = append(parts, fmt.Sprintf("Your memory is %s/MEMORY.md: one dated line per fact, newest first, longer notes in %s/memory. Keep it current and never store secrets there.", home, home))
	return strings.Join(parts, "\n\n"), nil
}
// leadAgyRole is orchestrator.md + ROLE.md for Antigravity's persistent GEMINI.md rule.
// MEMORY.md stays read live on session start so memory updates are never stale.
func leadAgyRole(root, home string) (string, error) {
	var parts []string
	for _, path := range []string{filepath.Join(root, "orchestrator.md"), filepath.Join(home, "ROLE.md")} {
		text, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		parts = append(parts, strings.TrimSpace(string(text)))
	}
	parts = append(parts, fmt.Sprintf("Your memory is %s/MEMORY.md: one dated line per fact, newest first, longer notes in %s/memory. Keep it current and never store secrets there.", home, home))
	return strings.Join(parts, "\n\n"), nil
}

func leadAdd(args []string) error {
	const usage = "usage: arcadery lead add <id> --project <p> --folder <dir> [--name <n>] [--kind semver|jira] [--mcp none|keep|<path>] [--model <m>] [--effort <e>] [--json]"
	var id, project, folder, displayName, kind, mcp, model, effort string
	asJSON := false
	kind = "semver"
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			if id != "" {
				return errors.New(usage)
			}
			id = strings.TrimSpace(arg)
			continue
		}
		if arg == "--json" {
			asJSON = true
			continue
		}
		if i+1 >= len(args) {
			return errors.New(usage)
		}
		val := strings.TrimSpace(args[i+1])
		i++
		switch arg {
		case "--project":
			project = val
		case "--folder":
			folder = val
		case "--name":
			displayName = val
		case "--kind":
			kind = strings.ToLower(val)
		case "--mcp":
			mcp = val
		case "--model":
			model = val
		case "--effort":
			effort = val
		default:
			return fmt.Errorf("unknown flag %s\n%s", arg, usage)
		}
	}
	if id == "" || id == "add" || id != filepath.Base(id) || !leadIDRe.MatchString(id) {
		return fmt.Errorf("invalid lead id %q: use lowercase letters, digits, '-' or '_' (not \"add\")", id)
	}
	if project == "" || folder == "" {
		return errors.New(usage)
	}
	if kind != "semver" && kind != "jira" {
		return fmt.Errorf("invalid --kind %q: must be semver or jira", kind)
	}
	absFolder, err := filepath.Abs(folder)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absFolder, 0o755); err != nil {
		return err
	}
	if displayName == "" {
		displayName = strings.ToUpper(id[:1]) + id[1:]
	}
	if mcp == "" {
		mcp = "none"
	}
	root := mineDir()
	home := filepath.Join(root, "leads", id)
	if _, err := os.Stat(filepath.Join(home, "lead.json")); err == nil {
		return fmt.Errorf("lead %q already exists at %s", id, home)
	}
	if err := os.MkdirAll(filepath.Join(home, "memory"), 0o755); err != nil {
		return err
	}
	l := lead{
		Name:    displayName,
		Project: project,
		Folder:  absFolder,
		Face:    "mods/arcadery/pan",
		MCP:     mcp,
		Model:   model,
		Effort:  effort,
	}
	leadData, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	leadData = append(leadData, '\n')
	if err := replaceFile(filepath.Join(home, "lead.json"), leadData, 0o644); err != nil {
		return err
	}

	roleTemplate, err := readTemplateFile(root, "shepherd-ROLE.md")
	if err != nil {
		roleTemplate = "# {{NAME}}\n\nYou are {{NAME}}, the shepherd for {{PROJECT}} (`{{FOLDER}}`).\n"
	}
	roleText := strings.NewReplacer(
		"{{NAME}}", displayName,
		"{{ID}}", id,
		"{{PROJECT}}", project,
		"{{FOLDER}}", absFolder,
	).Replace(roleTemplate)
	if err := replaceFile(filepath.Join(home, "ROLE.md"), []byte(roleText), 0o644); err != nil {
		return err
	}
	memText := fmt.Sprintf("# %s Memory\n\n- %s: Initialized shepherd for %s (`%s`).\n", displayName, time.Now().Format("2006-01-02"), project, absFolder)
	if err := replaceFile(filepath.Join(home, "MEMORY.md"), []byte(memText), 0o644); err != nil {
		return err
	}

	roadmapPath := filepath.Join(absFolder, "roadmap.json")
	createdRoadmap := false
	if _, err := os.Stat(roadmapPath); errors.Is(err, os.ErrNotExist) {
		tplName := "roadmap.json"
		if kind == "jira" {
			tplName = "roadmap-jira.json"
		}
		raw, err := readTemplateFile(root, tplName)
		if err != nil {
			if kind == "jira" {
				raw = `{"project":"` + project + `","kind":"jira","close":"pr","epics":[],"versions":[]}` + "\n"
			} else {
				raw = `{"project":"` + project + `","current":"0.1.0","versions":[{"version":"0.1.0","name":"Initial Setup","status":"current","date":"` + time.Now().Format("2006-01-02") + `","tag":"v0.1.0","goal":"Initial working baseline.","specs":[]}]}` + "\n"
			}
		} else {
			var doc map[string]any
			if json.Unmarshal([]byte(raw), &doc) == nil {
				doc["project"] = project
				if b, merr := json.MarshalIndent(doc, "", "  "); merr == nil {
					raw = string(b) + "\n"
				}
			}
		}
		if err := replaceFile(roadmapPath, []byte(raw), 0o644); err != nil {
			return err
		}
		createdRoadmap = true
	}

	if asJSON {
		out, _ := json.MarshalIndent(map[string]any{
			"id":             id,
			"name":           displayName,
			"project":        project,
			"folder":         absFolder,
			"home":           home,
			"kind":           kind,
			"createdRoadmap": createdRoadmap,
		}, "", "  ")
		fmt.Println(string(out))
		return nil
	}
	fmt.Printf("added lead %s (%s) for %s at %s\n", id, displayName, project, home)
	return nil
}

func readTemplateFile(mineRoot, name string) (string, error) {
	data, err := os.ReadFile(filepath.Join(mineRoot, "templates", name))
	if err != nil {
		return "", err
	}
	return string(data), nil
}
