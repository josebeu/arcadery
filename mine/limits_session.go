package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// What a session the runner starts loads: only what its step needs. Claude Code takes that as
// options; Antigravity has one --settings, which holds what it can be told for one session.

// keptPlugin is Claude Code's own, and is what loads a project's AGENTS.md.
const keptPlugin = "cc-plugin-agents-md@builtin"

func workerRules() string { return filepath.Join(mineDir(), "worker-rules.md") }

func skillDir(skill string) string { return filepath.Join(mineDir(), "skills", skill) }

// skillDirFor is the skill a harness's session gets. Claude Code has its own copy of some in
// skills-claude, without what only the other harnesses need.
func skillDirFor(harness, skill string) string {
	if harness == claude {
		own := filepath.Join(mineDir(), "skills-claude", skill)
		if _, err := os.Stat(filepath.Join(own, "SKILL.md")); err == nil {
			return own
		}
	}
	return skillDir(skill)
}

// skillLine is how a brief names its skill: the session may have no way to load one by name. It
// reads its own copy, never the live one: a session that can edit what it was given must not be
// able to change what every later session loads.
func skillLine(s *session) string {
	line := fmt.Sprintf("Your skill for this step is %s. Read %s and what sits beside it, and follow it.", s.Skill, filepath.Join(s.Skills, "SKILL.md"))
	if s.Step == "review" {
		if _, err := os.Stat(filepath.Join(skillDir("humanizer"), "SKILL.md")); err == nil {
			line += fmt.Sprintf(" For visible text, read %s.", filepath.Join(filepath.Dir(s.Skills), "humanizer", "SKILL.md"))
		}
	}
	return line
}

// copyDir is where in its folder a session finds its skill. Its own folder asks nothing of the
// harness: a folder of its own outside it would be a new one to trust, at every session.
const copyDir = ".arcadery"

func skillCopy(folder, skill string) string { return filepath.Join(folder, copyDir, "skills", skill) }

// restoreSkill puts the copy where the brief says it is, if it isn't there, and keeps it out of git
// with the folder's info/exclude: never with a file of the project's.
func (w *workflow) restoreSkill(s *session) error {
	if s.Skills == "" {
		return nil
	}
	exclude, err := git(s.Folder, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	if err == nil {
		err = excluded(exclude, "/"+copyDir+"/")
	}
	if err == nil {
		if _, e := os.Stat(filepath.Join(s.Skills, "SKILL.md")); e != nil {
			err = copyTree(skillDirFor(s.Harness, s.Skill), s.Skills)
		}
	}
	if err == nil && s.Step == "review" {
		if _, e := os.Stat(filepath.Join(skillDir("humanizer"), "SKILL.md")); e == nil {
			dst := filepath.Join(filepath.Dir(s.Skills), "humanizer")
			if _, e2 := os.Stat(filepath.Join(dst, "SKILL.md")); e2 != nil {
				err = copyTree(skillDir("humanizer"), dst)
			}
		}
	}
	if err == nil && s.Harness == agy && s.Step == "test" {
		err = placeAgyTestPlugin(s.Folder)
	}
	if err != nil {
		return ended(fmt.Sprintf("the %s skill can't be copied into its session's folder (%v): put %s right, then press Continue", s.Skill, clean(err.Error()), skillDirFor(s.Harness, s.Skill)))
	}
	return nil
}

// placeAgyTestPlugin mounts chrome-devtools-plugin in an Antigravity test worktree only.
func placeAgyTestPlugin(folder string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini", "scoped-plugins", "chrome-devtools-plugin")); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if exclude, err := git(folder, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude"); err == nil {
		if err := excluded(exclude, ".agents/plugins.json"); err != nil {
			return err
		}
	}
	path := filepath.Join(folder, ".agents", "plugins.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	const cfg = "{\n  \"entries\": [\n    { \"path\": \"~/.gemini/scoped-plugins\", \"include_only\": [\"chrome-devtools-plugin\"] }\n  ]\n}\n"
	return os.WriteFile(path, []byte(cfg), 0o644)
}

// excluded adds a pattern to an exclude file that doesn't have it.
func excluded(file, pattern string) error {
	had, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, line := range strings.Split(string(had), "\n") {
		if strings.TrimSpace(line) == pattern {
			return nil
		}
	}
	if len(had) > 0 && had[len(had)-1] != '\n' {
		had = append(had, '\n')
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, append(had, pattern+"\n"...), 0o644)
}

// dropSkill takes a session's copy away, unless a later round of the same conversation reads it.
func (w *workflow) dropSkill(s *session) {
	if s.Skills == "" || filepath.Base(filepath.Dir(filepath.Dir(s.Skills))) != copyDir ||
		slices.ContainsFunc(w.r.Sessions, func(x *session) bool { return x != s && !x.Closed && x.Skills == s.Skills }) {
		return
	}
	os.RemoveAll(s.Skills)
	if s.Step == "review" {
		os.RemoveAll(filepath.Join(filepath.Dir(s.Skills), "humanizer"))
	}
	os.Remove(filepath.Dir(s.Skills))               // skills, if nothing else is in it
	os.Remove(filepath.Dir(filepath.Dir(s.Skills))) // .arcadery
	if s.Harness == agy && s.Step == "test" &&
		!slices.ContainsFunc(w.r.Sessions, func(x *session) bool { return x != s && !x.Closed && x.Folder == s.Folder }) {
		os.Remove(filepath.Join(s.Folder, ".agents", "plugins.json"))
		os.Remove(filepath.Join(s.Folder, ".agents")) // only if empty
	}
}

// copyTree copies a folder with what links in it, its files read-only.
func copyTree(from, to string) error {
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range entries {
		src, dst := filepath.Join(from, e.Name()), filepath.Join(to, e.Name())
		info, err := os.Stat(src) // through a link
		if err != nil {
			return err
		}
		if info.IsDir() {
			if err := copyTree(src, dst); err != nil {
				return err
			}
			continue
		}
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, 0o444); err != nil {
			return err
		}
	}
	return nil
}

// agySettings is the one object an Antigravity session gets: its worktree, trusted for that session.
// Nothing else goes in: Antigravity has been seen to save what it was given here into the person's
// settings, when it saves something of its own.
func agySettings(folder string) string {
	text, _ := json.Marshal(map[string]any{"trustedWorkspaces": []string{folder}})
	return string(text)
}

// claudeLimits are the options that keep a Claude session to its step. unlimited is what they
// couldn't keep out.
func (w *workflow) claudeLimits(s *session) (args, unlimited []string) {
	chrome := "--no-chrome"
	if s.Step == "test" { // the browser a test needs
		chrome = "--chrome"
	}
	// Read-only Barrage review (and default Barrage workers in 0.8.0) keep mcp: "none".
	args = []string{"--disable-slash-commands", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`, chrome}
	unlimited = []string{"The built-in AGENTS.md plugin stays on: it is what loads the project's AGENTS.md."}
	plugins, err := w.desk.plugins(s.Folder)
	if err != nil {
		unlimited = append(unlimited, "No plugin is turned off, they couldn't be listed: "+clean(err.Error()))
	}
	off := map[string]bool{}
	for _, id := range plugins {
		if id != keptPlugin {
			off[id] = false
		}
	}
	settings := map[string]any{"env": noMods}
	if len(off) > 0 {
		settings["enabledPlugins"] = off
	}
	text, _ := json.Marshal(settings)
	args = append(args, "--settings", string(text))
	return append(args, "--append-system-prompt-file", workerRules()), unlimited
}

var agyUnlimited = []string{
	"Antigravity has no setting for one session that turns off skills, plugins, MCP servers or the browser: this session loads all of yours.",
	"Antigravity has no option for the system prompt: the worker rules are at the top of the brief.",
}

var grokUnlimited = []string{
	"Grok loads your own skills, MCP servers and memory: there is no per-session switch to turn them off.",
	"The workers' rules reach Grok as --rules text, and the brief is typed into its tab like a person's first message.",
}

var opencodeUnlimited = []string{
	"OpenCode loads its built-in Code Mode catalog (execute, automation and the like) all the same: there is no per-session switch to turn it off. No MCP server is configured for it.",
}

// opencodeConfigPath is where one OpenCode session's config file lives, under the cache.
func opencodeConfigPath(id string) string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cache", "mine", "opencode", id+".json")
}

// opencodeSessionConfigFile writes one runner session's config and says where: tab.new
// joins argv into its shell, so a JSON config riding in an env argument splinters on its
// spaces and quotes. A file path has neither. The session's own close takes it away.
func opencodeSessionConfigFile(s *session) (string, error) {
	path := opencodeConfigPath(s.ID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err := replaceFile(path, []byte(opencodeRunnerConfig(s)+"\n"), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// opencodeRunnerConfig is one runner session's config on OpenCode: the workers' rules as
// its agent's system prompt (as Claude gets them appended), edits only in its own folder,
// and no skill loadable by name: the brief names the skill's file, as on Claude. The
// isolation env (opencodeIsolationEnv) keeps the rest out.
func opencodeRunnerConfig(s *session) string {
	rules, _ := os.ReadFile(workerRules())
	config := map[string]any{
		"model":         s.Model,
		"default_agent": "arcadery",
		"agents": map[string]any{
			"arcadery": map[string]any{
				"description": "Arcadery worker",
				"mode":        "primary",
				"model":       s.Model,
				"system":      string(rules),
				"permissions": []any{
					map[string]any{"action": "edit", "resource": "*", "effect": "deny"},
					map[string]any{"action": "edit", "resource": filepath.Join(s.Folder, "**"), "effect": "allow"},
					map[string]any{"action": "skill", "resource": "*", "effect": "deny"},
				},
			},
		},
	}
	b, _ := json.Marshal(config)
	return string(b)
}

// briefed writes a session's first message. Without a system prompt to hold them, the rules lead it.
func briefed(s *session, text string) error {
	rules, err := os.ReadFile(workerRules())
	if err != nil {
		return ended(fmt.Sprintf("the workers' rules can't be read (%v): put %s back, then press Continue", err, workerRules()))
	}
	if s.Harness == agy {
		text = strings.TrimSpace(string(rules)) + "\n\n" + text
	}
	s.write(text)
	return nil
}
