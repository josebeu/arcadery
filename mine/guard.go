package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// panGuard is a Claude Code hook on Pan's file edits (pan/.claude/settings.json): Herdr's
// folder and his own memory are his, everything else belongs to the agents he sends.
func panGuard(in io.Reader, out io.Writer) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	var call struct {
		Cwd   string `json:"cwd"`
		Input struct {
			File     string `json:"file_path"`
			Notebook string `json:"notebook_path"`
		} `json:"tool_input"`
	}
	path := ""
	if json.NewDecoder(in).Decode(&call) == nil {
		path = call.Input.File + call.Input.Notebook
	}
	if path != "" && !filepath.IsAbs(path) && call.Cwd != "" {
		// Join with raw os.PathSeparator (not filepath.Join) so resolve() checks symlink
		// components BEFORE collapsing ".." (preserving symlink-escape protection).
		path = strings.TrimRight(call.Cwd, "/\\") + string(os.PathSeparator) + path
	}
	if path != "" && allowed(home, path) {
		return nil
	}
	return json.NewEncoder(out).Encode(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": "PreToolUse", "permissionDecision": "deny",
		"permissionDecisionReason": fmt.Sprintf("Pan only edits Arcadery (~/.config/herdr-app). Give %s to an agent in its project.", path),
	}})
}

func claudeProjectSlug(p string) string {
	return strings.NewReplacer("/", "-", "\\", "-", ":", "-", ".", "-").Replace(p)
}

func pathHasDirPrefix(path, dir string, sep byte, caseInsensitive bool) bool {
	if path == "" || dir == "" {
		return false
	}
	prefix := strings.TrimRight(dir, "/\\") + string(sep)
	if len(path) < len(prefix) {
		return false
	}
	head := path[:len(prefix)]
	if caseInsensitive {
		return strings.EqualFold(head, prefix)
	}
	return head == prefix
}

func allowed(home, path string) bool {
	realPath, err := resolve(path)
	if err != nil || realPath == "" {
		return false
	}
	herdrApp := appHomeFor(home)
	panFolder := filepath.Join(herdrApp, "mine", "pan")
	if _, err := os.Stat(panFolder); err != nil {
		legacy := filepath.Join(herdrApp, "mine", "jack") // migration-allow
		if _, lerr := os.Stat(legacy); lerr == nil {
			panFolder = legacy
		}
	}
	ci := runtime.GOOS == "windows"
	for _, dir := range []string{
		herdrApp,
		herdrApp + "-worktrees",
		filepath.Join(home, ".claude", "projects", claudeProjectSlug(panFolder)),
		filepath.Join(home, ".claude", "projects", claudeProjectSlug(filepath.Join(herdrApp, "mine", "jack"))), // migration-allow
		filepath.Join(home, ".claude", "projects", claudeProjectSlug(herdrApp)),
	} {
		realDir, err := resolve(dir)
		if err != nil || realDir == "" {
			continue
		}
		if pathHasDirPrefix(realPath, realDir, os.PathSeparator, ci) {
			return true
		}
	}
	return false
}

const maxSymlinkHops = 40

func splitPathComponents(rest string, windows bool) []string {
	if windows {
		return strings.FieldsFunc(rest, func(r rune) bool { return r == '/' || r == '\\' })
	}
	return strings.Split(rest, string(os.PathSeparator))
}

func isAbsForOS(path string, windows bool) bool {
	if !windows {
		return filepath.IsAbs(path)
	}
	if len(path) >= 3 && ((path[0] >= 'A' && path[0] <= 'Z') || (path[0] >= 'a' && path[0] <= 'z')) && path[1] == ':' && (path[2] == '\\' || path[2] == '/') {
		return true
	}
	if strings.HasPrefix(path, `\\`) {
		return true
	}
	return false
}

func volumeForOS(path string, windows bool) string {
	if !windows {
		return filepath.VolumeName(path)
	}
	if len(path) >= 2 && ((path[0] >= 'A' && path[0] <= 'Z') || (path[0] >= 'a' && path[0] <= 'z')) && path[1] == ':' {
		return path[:2]
	}
	if strings.HasPrefix(path, `\\`) {
		rest := path[2:]
		parts := strings.SplitN(rest, `\`, 3)
		if len(parts) >= 2 && parts[0] != "" && parts[1] != "" {
			return `\\` + parts[0] + `\` + parts[1]
		}
	}
	return ""
}

// resolveForWindowsPath normalizes a Windows path (pure string resolution for cross-OS unit tests
// and Windows non-existent segments) without collapsing ".." before handling drive roots.
func resolveWindowsVirtual(path string) (string, error) {
	if path == "" || !isAbsForOS(path, true) {
		return "", errors.New("path must be non-empty and absolute")
	}
	vol := volumeForOS(path, true)
	rest := strings.TrimPrefix(path, vol)
	parts := splitPathComponents(rest, true)
	var stack []string
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			continue
		}
		stack = append(stack, part)
	}
	if len(stack) == 0 {
		return vol + `\`, nil
	}
	return vol + `\` + strings.Join(stack, `\`), nil
}

// allowedWindowsPath tests Windows path-containment rules deterministically on any OS.
func allowedWindowsPath(home, appHome, path string) bool {
	realPath, err := resolveWindowsVirtual(path)
	if err != nil {
		return false
	}
	panFolder := appHome + `\mine\pan`
	for _, dir := range []string{
		appHome,
		appHome + "-worktrees",
		home + `\.claude\projects\` + claudeProjectSlug(panFolder),
		home + `\.claude\projects\` + claudeProjectSlug(appHome+`\mine\jack`), // migration-allow
		home + `\.claude\projects\` + claudeProjectSlug(appHome),
	} {
		realDir, err := resolveWindowsVirtual(dir)
		if err != nil {
			continue
		}
		if pathHasDirPrefix(realPath, realDir, '\\', true) {
			return true
		}
	}
	return false
}

// resolve walks path components left-to-right using os.Lstat and os.Readlink BEFORE
// collapsing "." or "..", so neither a broken symlink nor "link/.." can hide a target
// outside the allowed roots. Fails closed on non-ENOENT errors, loops, and non-abs paths.
func resolve(path string) (string, error) {
	if path == "" || !filepath.IsAbs(path) {
		return "", errors.New("path must be non-empty and absolute")
	}
	isWin := runtime.GOOS == "windows"
	vol := filepath.VolumeName(path)
	rest := strings.TrimPrefix(path, vol)
	parts := splitPathComponents(rest, isWin)
	resolved := vol + string(os.PathSeparator)
	missing := false
	hops := 0
	for len(parts) > 0 {
		part := parts[0]
		parts = parts[1:]
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			resolved = filepath.Dir(resolved)
			continue
		}
		next := filepath.Join(resolved, part)
		if missing {
			resolved = next
			continue
		}
		info, err := os.Lstat(next)
		if err != nil {
			if os.IsNotExist(err) {
				resolved = next
				missing = true
				continue
			}
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			hops++
			if hops > maxSymlinkHops {
				return "", errSymlinkLoop
			}
			target, err := os.Readlink(next)
			if err != nil {
				return "", err
			}
			targetRest := target
			if filepath.IsAbs(target) {
				tVol := filepath.VolumeName(target)
				resolved = tVol + string(os.PathSeparator)
				targetRest = strings.TrimPrefix(target, tVol)
			}
			targetParts := splitPathComponents(targetRest, isWin)
			parts = append(targetParts, parts...)
			continue
		}
		if len(parts) > 0 && !info.IsDir() {
			for _, rem := range parts {
				if rem != "" {
					return "", errNotDir
				}
			}
		}
		resolved = next
	}
	return resolved, nil
}
