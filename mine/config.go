package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// projectConfig holds unified optional configuration supported across:
//   1. mine/pan/config.json (lowest precedence, global base)
//   2. mine/leads/<name>/lead.json (local-only for led projects) or mine/pan/project.json (local-only for Pan)
//   3. <repo>/.arcadery.json (highest precedence, repo-level)
type stepConfig struct {
	Skill         string   `json:"skill,omitempty"`
	Companions    []string `json:"companions,omitempty"`
	SkillDirs     []string `json:"skillDirs,omitempty"`
	Guardrails    []string `json:"guardrails,omitempty"`
	Model         string   `json:"model,omitempty"`
	Effort        string   `json:"effort,omitempty"`
	MCP           string   `json:"mcp,omitempty"`
	CodeMode      *bool    `json:"codeMode,omitempty"`
	Parallel      string   `json:"parallel,omitempty"`
	FreshReviewer *bool    `json:"freshReviewer,omitempty"`
	MaxRounds     int      `json:"maxRounds,omitempty"`
	Close         string   `json:"close,omitempty"`
}

type projectConfig struct {
	MCP           string                `json:"mcp,omitempty"`
	MCPServers    map[string]any        `json:"mcpServers,omitempty"`
	KeepPlugins   *bool                 `json:"keepPlugins,omitempty"`
	Model         string                `json:"model,omitempty"`
	Effort        string                `json:"effort,omitempty"`
	AllowedModels []string              `json:"allowedModels,omitempty"`
	SkillDirs     []string              `json:"skillDirs,omitempty"`
	Steps         map[string]stepConfig `json:"steps,omitempty"`
	ModeLabels    map[string]string     `json:"modeLabels,omitempty"`

	mcpBaseDir string
}

func readConfigFile(path string) (projectConfig, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return projectConfig{}, false, nil
		}
		return projectConfig{}, false, err
	}
	var cfg projectConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return projectConfig{}, false, fmt.Errorf("%s: %w", path, err)
	}
	if strings.TrimSpace(cfg.MCP) != "" && len(cfg.MCPServers) > 0 {
		return projectConfig{}, false, fmt.Errorf("%s: mcp and mcpServers are mutually exclusive", path)
	}
	cfg.mcpBaseDir = filepath.Dir(path)
	return cfg, true, nil
}

func mergeStepConfig(base, over stepConfig) stepConfig {
	out := base
	if over.Skill != "" {
		out.Skill = over.Skill
	}
	if len(over.Companions) > 0 {
		out.Companions = append([]string(nil), over.Companions...)
	}
	if len(over.SkillDirs) > 0 {
		out.SkillDirs = append([]string(nil), over.SkillDirs...)
	}
	if len(over.Guardrails) > 0 {
		out.Guardrails = append([]string(nil), over.Guardrails...)
	}
	if over.Model != "" {
		out.Model = over.Model
	}
	if over.Effort != "" {
		out.Effort = over.Effort
	}
	if over.MCP != "" {
		out.MCP = over.MCP
	}
	if over.CodeMode != nil {
		v := *over.CodeMode
		out.CodeMode = &v
	}
	if over.Parallel != "" {
		out.Parallel = over.Parallel
	}
	if over.FreshReviewer != nil {
		v := *over.FreshReviewer
		out.FreshReviewer = &v
	}
	if over.MaxRounds > 0 {
		out.MaxRounds = over.MaxRounds
	}
	if over.Close != "" {
		out.Close = over.Close
	}
	return out
}

func mergeConfig(base, over projectConfig) projectConfig {
	out := base
	if strings.TrimSpace(over.MCP) != "" {
		out.MCP = over.MCP
		out.MCPServers = nil
		out.mcpBaseDir = over.mcpBaseDir
	} else if len(over.MCPServers) > 0 {
		out.MCPServers = over.MCPServers
		out.MCP = ""
		out.mcpBaseDir = over.mcpBaseDir
	}
	if over.KeepPlugins != nil {
		v := *over.KeepPlugins
		out.KeepPlugins = &v
	}
	if over.Model != "" {
		out.Model = over.Model
	}
	if over.Effort != "" {
		out.Effort = over.Effort
	}
	if len(over.AllowedModels) > 0 {
		out.AllowedModels = append([]string(nil), over.AllowedModels...)
	}
	if len(over.SkillDirs) > 0 {
		out.SkillDirs = append([]string(nil), over.SkillDirs...)
	}
	if len(over.Steps) > 0 {
		merged := map[string]stepConfig{}
		for k, v := range out.Steps {
			merged[k] = v
		}
		for k, v := range over.Steps {
			merged[k] = mergeStepConfig(merged[k], v)
		}
		out.Steps = merged
	}
	if len(over.ModeLabels) > 0 {
		merged := map[string]string{}
		for k, v := range out.ModeLabels {
			merged[k] = v
		}
		for k, v := range over.ModeLabels {
			merged[k] = v
		}
		out.ModeLabels = merged
	}
	return out
}

func loadPanConfig() (projectConfig, error) {
	cfg, _, err := readConfigFile(filepath.Join(panDir(), "config.json"))
	return cfg, err
}

func loadLeadConfig(l lead, leadHome string) (projectConfig, error) {
	cfg, err := loadPanConfig()
	if err != nil {
		return projectConfig{}, err
	}
	if strings.TrimSpace(l.MCP) != "" && len(l.MCPServers) > 0 {
		return projectConfig{}, errors.New("lead config: mcp and mcpServers are mutually exclusive")
	}
	leadCfg := projectConfig{
		MCP:           l.MCP,
		MCPServers:    l.MCPServers,
		KeepPlugins:   l.KeepPlugins,
		Model:         l.Model,
		Effort:        l.Effort,
		AllowedModels: l.AllowedModels,
		SkillDirs:     l.SkillDirs,
		Steps:         l.Steps,
		mcpBaseDir:    leadHome,
	}
	cfg = mergeConfig(cfg, leadCfg)
	if l.Folder != "" {
		projCfg, ok, err := readConfigFile(filepath.Join(l.Folder, ".arcadery.json"))
		if err != nil {
			return projectConfig{}, err
		}
		if ok {
			cfg = mergeConfig(cfg, projCfg)
		}
	}
	return cfg, nil
}

// loadProjectConfig merges pan/config.json -> lead.json (or pan/project.json for Pan) -> <folder>/.arcadery.json.
func loadProjectConfig(folder string) (projectConfig, error) {
	cfg, err := loadPanConfig()
	if err != nil {
		return projectConfig{}, err
	}
	if folder == "" {
		return cfg, nil
	}
	clean := cleanPath(folder)
	if clean == cleanPath(panDir()) {
		if panLocal, exists, err := readConfigFile(filepath.Join(panDir(), "project.json")); err != nil {
			return projectConfig{}, err
		} else if exists {
			cfg = mergeConfig(cfg, panLocal)
		}
	} else if s, ok := shepherdOf(clean); ok && s.home != "" && cleanPath(s.home) != cleanPath(panDir()) {
		if leadCfg, exists, err := readConfigFile(filepath.Join(s.home, "lead.json")); err != nil {
			return projectConfig{}, err
		} else if exists {
			cfg = mergeConfig(cfg, leadCfg)
		}
	}
	if projCfg, exists, err := readConfigFile(filepath.Join(clean, ".arcadery.json")); err != nil {
		return projectConfig{}, err
	} else if exists {
		cfg = mergeConfig(cfg, projCfg)
	}
	return cfg, nil
}

// updateJSONFile atomically updates a JSON object file while preserving all unrelated keys.
func updateJSONFile(path string, mutate func(m map[string]any) error) error {
	m := map[string]any{}
	if data, err := os.ReadFile(path); err == nil {
		trimmed := strings.TrimSpace(string(data))
		if trimmed != "" {
			if err := json.Unmarshal(data, &m); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := mutate(m); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	return replaceFile(path, out, 0o644)
}

// mcpArgs validates cfg's MCP configuration and returns the exact Claude CLI flags before spawn.
func mcpArgs(cfg projectConfig, baseDir string) ([]string, error) {
	mcp := strings.TrimSpace(cfg.MCP)
	if mcp != "" && len(cfg.MCPServers) > 0 {
		return nil, errors.New("mcp and mcpServers are mutually exclusive")
	}
	if len(cfg.MCPServers) > 0 {
		data, err := json.Marshal(map[string]any{"mcpServers": cfg.MCPServers})
		if err != nil {
			return nil, fmt.Errorf("encode mcpServers: %w", err)
		}
		return []string{"--strict-mcp-config", "--mcp-config", string(data)}, nil
	}
	switch mcp {
	case "", "none":
		return append([]string(nil), noConnectors...), nil
	case "keep":
		return nil, nil
	default:
		dir := cfg.mcpBaseDir
		if dir == "" {
			dir = baseDir
		}
		target := mcp
		if !filepath.IsAbs(target) {
			if dir == "" {
				return nil, fmt.Errorf("relative mcp config path %q has no base directory", target)
			}
			target = filepath.Join(dir, target)
		}
		target = filepath.Clean(target)
		info, err := os.Stat(target)
		if err != nil {
			return nil, fmt.Errorf("mcp config %q: %w", target, err)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("mcp config %q is a directory, expected a JSON file", target)
		}
		data, err := os.ReadFile(target)
		if err != nil {
			return nil, fmt.Errorf("read mcp config %q: %w", target, err)
		}
		if !json.Valid(data) {
			return nil, fmt.Errorf("mcp config %q is not valid JSON", target)
		}
		return []string{"--strict-mcp-config", "--mcp-config", target}, nil
	}
}

func modelAllowed(model string, allowed []string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return false
	}
	for _, entry := range allowed {
		e := strings.ToLower(strings.TrimSpace(entry))
		if e != "" && (m == e || strings.Contains(m, e)) {
			return true
		}
	}
	return false
}

func claudeAllowedModels(folder string) []string {
	cfg, err := loadProjectConfig(folder)
	if err != nil {
		return nil
	}
	return cfg.AllowedModels
}
