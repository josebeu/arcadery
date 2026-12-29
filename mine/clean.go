package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var requiredLegalFiles = []string{
	"LICENSE",
	"LICENSES/Elastic-2.0.txt",
	"LICENSES/Apache-2.0.txt",
	"LICENSES/OFL-1.1.txt",
	"REUSE.toml",
	"TRADEMARKS.md",
	"CLA.md",
	"THIRD-PARTY-NOTICES.txt",
}

var cleanIncludedRoots = []string{
	"LICENSE",
	"LICENSES/Elastic-2.0.txt",
	"LICENSES/Apache-2.0.txt",
	"LICENSES/OFL-1.1.txt",
	"REUSE.toml",
	".gitleaks.toml",
	"TRADEMARKS.md",
	"CLA.md",
	"THIRD-PARTY-NOTICES.txt",
	"README.md",
	"CHANGELOG.md",
	"SECURITY.md",
	"CONTRIBUTING.md",
	"CODE_OF_CONDUCT.md",
	"SUPPORT.md",
	".gitattributes",
	".gitignore",
	"keys.json",
	"settings.json",
	"layouts/arcadery.json",
	"themes/umbra.json",
	"themes/cloud9.json",
	"themes/dawn.json",
}

func isHerdrShipped(rel string) bool {
	rel = filepath.ToSlash(rel)
	if strings.HasPrefix(rel, "frame/") || strings.HasPrefix(rel, "icons/") {
		return true
	}
	if rel == "AGENTS.md" || strings.HasSuffix(rel, ".d.ts") || filepath.Base(rel) == "jsconfig.json" {
		return true
	}
	switch rel {
	case "layouts/main.json", "layouts/terminals.json", "layouts/win98.json", "layouts/win98.svg",
		"themes/atom-one-dark.json", "themes/win98.json":
		return true
	}
	if strings.HasPrefix(rel, "mods/") {
		parts := strings.Split(rel, "/")
		if len(parts) >= 2 && parts[1] != "arcadery" && parts[1] != "arcadery-sidebar" && parts[1] != "arcadery-dialog" {
			return true
		}
	}
	return false
}

func isPersonalPath(rel string) bool {
	rel = filepath.ToSlash(rel)
	if strings.HasPrefix(rel, "mine/leads/") || strings.HasPrefix(rel, "mine/asks/") || strings.HasPrefix(rel, "mine/bin/") || strings.HasPrefix(rel, "mine/notes/") || strings.HasPrefix(rel, "mine/before-") {
		return true
	}
	if strings.HasPrefix(rel, "mods/arcadery/leads/") || strings.HasPrefix(rel, "data/") || strings.HasPrefix(rel, "telemetry/") || strings.HasPrefix(rel, "layouts/.state/") {
		return true
	}
	if strings.HasSuffix(rel, ".error") {
		return true
	}
	if strings.HasPrefix(rel, "mine/pan/") {
		rest := strings.TrimPrefix(rel, "mine/pan/")
		switch {
		case rest == "AGENTS.md", rest == "CLAUDE.md", rest == "ROLE.md", strings.HasPrefix(rest, "harnesses/"):
			return false
		default:
			return true
		}
	}
	if strings.HasPrefix(rel, "mine/jack/") { // migration-allow
		return true
	}
	switch rel {
	case "AGENTS.local.md", "mine/on", "mine/mode", "mine/skills-manifest.json", "shared.json", "seen.json", "view.json", "window.json", "windows.json", "installed.json":
		return true
	}
	return false
}

func shouldIncludeInCleanExport(rel string) bool {
	rel = filepath.ToSlash(rel)
	if isHerdrShipped(rel) || isPersonalPath(rel) {
		return false
	}
	for _, exact := range cleanIncludedRoots {
		if rel == exact {
			return true
		}
	}
	for _, prefix := range []string{
		".github/",
		"backgrounds/",
		"docs/",
		"security/",
		"mods/arcadery/",
		"mods/arcadery-sidebar/",
		"mods/arcadery-dialog/",
		"mine/",
	} {
		if strings.HasPrefix(rel, prefix) {
			return true
		}
	}
	return false
}

var (
	privateUnixHomePat = regexp.MustCompile(`/(?:Users|home)/([A-Za-z0-9._-]+)/`)
	privateWinHomePat  = regexp.MustCompile(`(?i)[A-Z]:[\\/]Users[\\/]([A-Za-z0-9._-]+)[\\/]`)
	secretPatterns     = []*regexp.Regexp{
		regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`),
		regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`),
		regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]{16,}`),
		regexp.MustCompile(`sk-[A-Za-z0-9]{24,}`),
		regexp.MustCompile(`AIza[0-9A-Za-z_-]{35}`),
		regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
		regexp.MustCompile(`-----BEGIN (?:[A-Z0-9 ]+ )?PRIVATE KEY-----`),
	}
	neutralUserNames = map[string]bool{
		"me": true, "person": true, "user": true, "you": true, "example": true, "alice": true, "bob": true,
	}
)

func exportCleanCmd(args []string) error {
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		return errors.New("usage: arcadery export-clean <dir>")
	}
	src, err := gitTopLevel(".")
	if err != nil {
		src = filepath.Dir(mineDir())
	}
	dest, err := filepath.Abs(args[0])
	if err != nil {
		return err
	}
	if err := exportClean(src, dest); err != nil {
		return err
	}
	fmt.Printf("clean export created at %s\n", dest)
	return nil
}

func checkCleanCmd(args []string) error {
	dir := "."
	if len(args) > 1 {
		return errors.New("usage: arcadery check-clean [dir]")
	}
	if len(args) == 1 {
		dir = args[0]
	}
	top, err := gitTopLevel(dir)
	if err != nil {
		return err
	}
	issues, err := checkClean(top)
	if err != nil {
		return err
	}
	if len(issues) > 0 {
		return fmt.Errorf("check-clean failed:\n  %s", strings.Join(issues, "\n  "))
	}
	fmt.Println("check-clean passed")
	return nil
}

func gitTopLevel(dir string) (string, error) {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", fmt.Errorf("not a git repository: %s", dir)
	}
	return strings.TrimSpace(string(out)), nil
}

func exportClean(srcRepo, destDir string) error {
	if info, err := os.Stat(destDir); err == nil {
		if !info.IsDir() {
			return fmt.Errorf("%s exists and is not a directory", destDir)
		}
		entries, err := os.ReadDir(destDir)
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			return fmt.Errorf("%s already exists and is not empty", destDir)
		}
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}

	out, err := exec.Command("git", "-C", srcRepo, "ls-files", "-s", "-z").Output()
	if err != nil {
		return fmt.Errorf("git ls-files %s: %w", srcRepo, err)
	}
	var copied int
	for _, entry := range strings.Split(string(out), "\x00") {
		if entry == "" {
			continue
		}
		meta, raw, ok := strings.Cut(entry, "\t")
		if !ok || raw == "" {
			continue
		}
		mode := strings.Fields(meta)[0]
		rel := filepath.ToSlash(raw)
		if !shouldIncludeInCleanExport(rel) {
			continue
		}
		if mode == "120000" {
			return fmt.Errorf("refusing to export symlink %s", rel)
		}
		srcPath := filepath.Join(srcRepo, filepath.FromSlash(rel))
		if rel == "mine/pan/ROLE.md" {
			// Replace personal Pan ROLE.md with the neutral starter template.
			srcPath = filepath.Join(srcRepo, "mine", "templates", "ROLE.md")
		}
		info, err := os.Lstat(srcPath)
		if err != nil {
			return fmt.Errorf("read %s: %w", rel, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to export symlink %s", rel)
		}
		dstPath := filepath.Join(destDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return err
		}
		data, err := os.ReadFile(srcPath)
		if err != nil {
			return err
		}
		if err := os.WriteFile(dstPath, data, info.Mode().Perm()); err != nil {
			return err
		}
		copied++
	}
	if copied == 0 {
		return errors.New("no files matched clean export")
	}

	// Initialize standalone git repo with clean history.
	for _, argv := range [][]string{
		{"init", "-b", "main"},
		{"add", "-A"},
		{"-c", "user.name=Arcadery", "-c", "user.email=arcadery@localhost", "commit", "-m", "Initial clean export"},
	} {
		cmd := exec.Command("git", append([]string{"-C", destDir}, argv...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %v\n%s", strings.Join(argv, " "), err, strings.TrimSpace(string(out)))
		}
	}
	issues, err := checkClean(destDir)
	if err != nil {
		return fmt.Errorf("verify clean export: %w", err)
	}
	if len(issues) > 0 {
		return fmt.Errorf("clean export failed self-check:\n  %s", strings.Join(issues, "\n  "))
	}
	return nil
}

func checkClean(repoDir string) ([]string, error) {
	out, err := exec.Command("git", "-C", repoDir, "ls-files", "-s", "-z").Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files %s: %w", repoDir, err)
	}
	tracked := map[string]bool{}
	modes := map[string]string{}
	var files []string
	for _, raw := range strings.Split(string(out), "\x00") {
		if raw == "" {
			continue
		}
		meta, pathPart, ok := strings.Cut(raw, "\t")
		if !ok || pathPart == "" {
			continue
		}
		fields := strings.Fields(meta)
		mode := ""
		if len(fields) > 0 {
			mode = fields[0]
		}
		rel := filepath.ToSlash(pathPart)
		if !tracked[rel] {
			tracked[rel] = true
			files = append(files, rel)
		}
		modes[rel] = mode
	}
	sort.Strings(files)

	var issues []string
	for _, req := range requiredLegalFiles {
		if !tracked[req] {
			issues = append(issues, fmt.Sprintf("%s:1: missing required legal/notice file", req))
		}
	}
	for _, rel := range files {
		if modes[rel] == "120000" {
			issues = append(issues, fmt.Sprintf("%s:1: tracked symlink must not be committed (breaks Windows without admin)", rel))
			continue
		}
		if isHerdrShipped(rel) {
			issues = append(issues, fmt.Sprintf("%s:1: Herdr-shipped file must not be tracked in public repo", rel))
			continue
		}
		if isPersonalPath(rel) {
			issues = append(issues, fmt.Sprintf("%s:1: personal lead, memory, handoff, or runtime state file must not be tracked", rel))
			continue
		}
		if rel == "mine/clean_test.go" {
			continue // contains intentional negative test fixture strings
		}
		full := filepath.Join(repoDir, filepath.FromSlash(rel))
		if info, err := os.Lstat(full); err == nil && info.Mode()&os.ModeSymlink != 0 {
			issues = append(issues, fmt.Sprintf("%s:1: symlink must not be tracked in public repo", rel))
			continue
		}
		data, err := os.ReadFile(full)
		if err != nil || isBinaryBytes(data) {
			continue
		}
		for i, line := range strings.Split(string(data), "\n") {
			lineNo := i + 1
			for _, m := range privateUnixHomePat.FindAllStringSubmatch(line, -1) {
				if len(m) > 1 && !neutralUserNames[strings.ToLower(m[1])] {
					issues = append(issues, fmt.Sprintf("%s:%d: private Unix home path %q", rel, lineNo, m[0]))
				}
			}
			for _, m := range privateWinHomePat.FindAllStringSubmatch(line, -1) {
				if len(m) > 1 && !neutralUserNames[strings.ToLower(m[1])] {
					issues = append(issues, fmt.Sprintf("%s:%d: private Windows home path %q", rel, lineNo, m[0]))
				}
			}
			for _, pat := range secretPatterns {
				if pat.MatchString(line) {
					issues = append(issues, fmt.Sprintf("%s:%d: possible secret/token matched %s", rel, lineNo, pat.String()))
				}
			}
		}
	}
	return issues, nil
}

func isBinaryBytes(data []byte) bool {
	limit := len(data)
	if limit > 8000 {
		limit = 8000
	}
	for i := 0; i < limit; i++ {
		if data[i] == 0 {
			return true
		}
	}
	return false
}
