package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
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
	rel = strings.ToLower(filepath.ToSlash(rel))
	if strings.HasPrefix(rel, "frame/") || strings.HasPrefix(rel, "icons/") {
		return true
	}
	if rel == "agents.md" || strings.HasSuffix(rel, ".d.ts") || filepath.Base(rel) == "jsconfig.json" {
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
	rel = strings.ToLower(filepath.ToSlash(rel))
	padded := "/" + rel + "/"
	if strings.Contains(padded, "/node_modules/") || strings.Contains(padded, "/__pycache__/") || filepath.Base(rel) == ".ds_store" {
		return true
	}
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
		case rest == "agents.md", rest == "claude.md", rest == "role.md", strings.HasPrefix(rest, "harnesses/"):
			return false
		default:
			return true
		}
	}
	if strings.HasPrefix(rel, "mine/jack/") { // migration-allow
		return true
	}
	switch rel {
	case "agents.local.md", "mine/on", "mine/mode", "mine/dynamic-workflows", "mine/skills-manifest.json", "shared.json", "seen.json", "view.json", "window.json", "windows.json", "installed.json":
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
	privateUnixHomePats = []*regexp.Regexp{
		regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9._-])/(?:Users|home)/([A-Za-z0-9._-]+ [A-Za-z0-9._-]+)/`),
		regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9._-])/(?:Users|home)/([A-Za-z0-9._-]+)(?:[/'\"\s,;:)\]}]|$)`),
	}
	privateWinHomePats = []*regexp.Regexp{
		regexp.MustCompile(`(?i)[A-Z]:(?:\\{1,2}|/)Users(?:\\{1,2}|/)([A-Za-z0-9._-]+ [A-Za-z0-9._-]+)(?:\\{1,2}|/)`),
		regexp.MustCompile(`(?i)[A-Z]:(?:\\{1,2}|/)Users(?:\\{1,2}|/)([A-Za-z0-9._-]+)(?:[\\/'\"\s,;:)\]}]|$)`),
	}
	secretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`),
		regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`),
		regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]{16,}`),
		regexp.MustCompile(`sk-(?:proj|svcacct|admin)-[A-Za-z0-9_-]{20,}`),
		regexp.MustCompile(`sk-[A-Za-z0-9]{24,}`),
		regexp.MustCompile(`AIza[0-9A-Za-z_-]{35}`),
		regexp.MustCompile(`A[SK]IA[0-9A-Z]{16}`),
		regexp.MustCompile(`-----BEGIN (?:[A-Z0-9 ]+ )?PRIVATE KEY-----`),
	}
	neutralUserNames = map[string]bool{
		"me": true, "person": true, "user": true, "you": true, "example": true, "alice": true, "bob": true,
	}
	binaryExtensions = map[string]bool{
		".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".ico": true, ".bmp": true,
		".ttf": true, ".otf": true, ".woff": true, ".woff2": true,
		".zip": true, ".gz": true, ".tar": true, ".exe": true, ".dll": true, ".so": true, ".dylib": true,
		".pdf": true, ".mp3": true, ".wav": true, ".mp4": true, ".webm": true, ".bin": true, ".db": true, ".sqlite": true,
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

type indexEntry struct {
	mode string
	sha  string
	rel  string
}

func readIndexEntries(repoDir string) ([]indexEntry, error) {
	out, err := exec.Command("git", "-C", repoDir, "ls-files", "-s", "-z").Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files %s: %w", repoDir, err)
	}
	var entries []indexEntry
	for _, raw := range strings.Split(string(out), "\x00") {
		if raw == "" {
			continue
		}
		meta, pathPart, ok := strings.Cut(raw, "\t")
		if !ok || pathPart == "" {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) < 2 {
			continue
		}
		entries = append(entries, indexEntry{
			mode: fields[0],
			sha:  fields[1],
			rel:  filepath.ToSlash(pathPart),
		})
	}
	return entries, nil
}

func readGitBlobs(repoDir string, shas []string) (map[string][]byte, error) {
	blobs := map[string][]byte{}
	if len(shas) == 0 {
		return blobs, nil
	}
	seen := map[string]bool{}
	var req strings.Builder
	for _, sha := range shas {
		if sha == "" || seen[sha] {
			continue
		}
		seen[sha] = true
		req.WriteString(sha)
		req.WriteByte('\n')
	}
	if req.Len() == 0 {
		return blobs, nil
	}
	cmd := exec.Command("git", "-C", repoDir, "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(req.String())
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git cat-file --batch %s: %w (%s)", repoDir, err, strings.TrimSpace(stderr.String()))
	}
	r := bufio.NewReader(&stdout)
	for {
		header, err := r.ReadString('\n')
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read git cat-file header: %w", err)
		}
		header = strings.TrimSuffix(header, "\n")
		parts := strings.Split(header, " ")
		if len(parts) < 2 || parts[1] == "missing" {
			continue
		}
		if len(parts) < 3 {
			return nil, fmt.Errorf("unexpected git cat-file header %q", header)
		}
		size, err := strconv.Atoi(parts[2])
		if err != nil || size < 0 {
			return nil, fmt.Errorf("invalid git cat-file size in %q", header)
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(r, data); err != nil {
			return nil, fmt.Errorf("read git blob %s: %w", parts[0], err)
		}
		// Consume trailing newline delimiter after blob payload.
		if _, err := r.ReadByte(); err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if parts[1] == "blob" {
			blobs[parts[0]] = data
		}
	}
	return blobs, nil
}

func hasSymlinkParent(root, rel string) (string, bool) {
	dir := filepath.Dir(filepath.ToSlash(rel))
	if dir == "." || dir == "" {
		return "", false
	}
	cur := root
	for _, seg := range strings.Split(dir, "/") {
		cur = filepath.Join(cur, seg)
		if info, err := os.Lstat(cur); err == nil && info.Mode()&os.ModeSymlink != 0 {
			relBad, _ := filepath.Rel(root, cur)
			return filepath.ToSlash(relBad), true
		}
	}
	return "", false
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

	entries, err := readIndexEntries(srcRepo)
	if err != nil {
		return err
	}
	byRel := map[string]indexEntry{}
	var shas []string
	var templateSHA string
	for _, e := range entries {
		if e.rel == "mine/templates/ROLE.md" && e.mode != "120000" && e.mode != "160000" {
			templateSHA = e.sha
		}
		if !shouldIncludeInCleanExport(e.rel) {
			continue
		}
		if e.mode == "120000" {
			return fmt.Errorf("refusing to export symlink %s", e.rel)
		}
		if e.mode == "160000" {
			return fmt.Errorf("refusing to export gitlink %s", e.rel)
		}
		if badParent, ok := hasSymlinkParent(srcRepo, e.rel); ok {
			return fmt.Errorf("refusing to export through symlinked directory %s", badParent)
		}
		srcPath := filepath.Join(srcRepo, filepath.FromSlash(e.rel))
		if info, err := os.Lstat(srcPath); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to export symlink %s", e.rel)
		}
		byRel[e.rel] = e
		shas = append(shas, e.sha)
	}
	if _, ok := byRel["mine/pan/ROLE.md"]; ok {
		if templateSHA == "" {
			return errors.New("missing tracked mine/templates/ROLE.md needed to neutralize mine/pan/ROLE.md")
		}
		if badParent, ok := hasSymlinkParent(srcRepo, "mine/templates/ROLE.md"); ok {
			return fmt.Errorf("refusing to export through symlinked directory %s", badParent)
		}
		shas = append(shas, templateSHA)
	}
	blobs, err := readGitBlobs(srcRepo, shas)
	if err != nil {
		return err
	}

	var exported []string
	for rel := range byRel {
		exported = append(exported, rel)
	}
	sort.Strings(exported)
	if len(exported) == 0 {
		return errors.New("no files matched clean export")
	}
	// Before anything is written: the export is what everyone gets to see.
	names, err := privateNames(srcRepo)
	if err != nil {
		return err
	}
	var named []string
	for _, rel := range exported {
		sha := byRel[rel].sha
		if rel == "mine/pan/ROLE.md" {
			sha = templateSHA
		}
		named = append(named, namesIn(rel, blobs[sha], names)...)
	}
	if len(named) > 0 {
		return fmt.Errorf("refusing to export the names of your own projects or shepherds:\n  %s", strings.Join(named, "\n  "))
	}
	for _, rel := range exported {
		e := byRel[rel]
		sha := e.sha
		if rel == "mine/pan/ROLE.md" {
			// Replace personal Pan ROLE.md with the neutral starter template blob.
			sha = templateSHA
		}
		data, ok := blobs[sha]
		if !ok {
			return fmt.Errorf("missing git blob %s for %s", sha, rel)
		}
		perm := os.FileMode(0o644)
		if e.mode == "100755" {
			perm = 0o755
		}
		dstPath := filepath.Join(destDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dstPath, data, perm); err != nil {
			return err
		}
	}

	// Initialize standalone git repo with clean history using the exact exported path list.
	initCmd := exec.Command("git", "-C", destDir, "init", "-b", "main")
	if out, err := initCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git init -b main: %v\n%s", err, strings.TrimSpace(string(out)))
	}
	addCmd := exec.Command("git", "-C", destDir, "-c", "core.excludesFile=/dev/null", "add", "-f", "--pathspec-from-file=-", "--pathspec-file-nul")
	addCmd.Stdin = strings.NewReader(strings.Join(exported, "\x00"))
	if out, err := addCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git add: %v\n%s", err, strings.TrimSpace(string(out)))
	}
	commitCmd := exec.Command("git", "-C", destDir, "-c", "user.name=Arcadery", "-c", "user.email=arcadery@localhost", "commit", "--no-gpg-sign", "-m", "Initial clean export")
	if out, err := commitCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git commit: %v\n%s", err, strings.TrimSpace(string(out)))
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

// privateNames match the projects and shepherds set up on this computer, read from their lead.json,
// so no list of them is ever in the code. A long name also counts inside a word; a short one, like
// "Ann", only as a word of its own.
func privateNames(repo string) (map[string]*regexp.Regexp, error) {
	files, err := filepath.Glob(filepath.Join(repo, "mine", "leads", "*", "lead.json"))
	if err != nil {
		return nil, err
	}
	names := map[string]*regexp.Regexp{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		var l lead
		if err := json.Unmarshal(data, &l); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		folder := filepath.Base(filepath.FromSlash(strings.ReplaceAll(l.Folder, "\\", "/")))
		for _, name := range []string{filepath.Base(filepath.Dir(file)), l.Name, l.Project, folder} {
			name = strings.ToLower(strings.TrimSpace(name))
			switch name {
			case "", ".", "/", "arcadery", "pan", "pane", "shepherd", "herdr", "herdr-app", "mine":
				continue // what the product itself is called
			}
			pat := regexp.QuoteMeta(name)
			if len([]rune(name)) < 6 {
				pat = `(?:^|[^\p{L}\p{N}])` + pat + `(?:[^\p{L}\p{N}]|$)`
			}
			if names[name], err = regexp.Compile("(?i)" + pat); err != nil {
				return nil, err
			}
		}
	}
	return names, nil
}

// namesIn says where a file's path or text has one of the names.
func namesIn(rel string, data []byte, names map[string]*regexp.Regexp) []string {
	lines := []string{rel}
	if !binaryExtensions[strings.ToLower(filepath.Ext(rel))] {
		lines = append(lines, strings.Split(decodeTextForScan(data), "\n")...)
	}
	var found []string
	for i, line := range lines {
		for name, pat := range names {
			if pat.MatchString(line) {
				found = append(found, fmt.Sprintf("%s:%d: %q", rel, max(i, 1), name))
			}
		}
	}
	sort.Strings(found)
	return found
}

func checkClean(repoDir string) ([]string, error) {
	entries, err := readIndexEntries(repoDir)
	if err != nil {
		return nil, err
	}
	tracked := map[string]bool{}
	hasSymlink := map[string]bool{}
	hasGitlink := map[string]bool{}
	blobSHAs := map[string][]string{}
	seenSHA := map[string]bool{}
	var files []string
	var allSHAs []string
	for _, e := range entries {
		if !tracked[e.rel] {
			tracked[e.rel] = true
			files = append(files, e.rel)
		}
		switch e.mode {
		case "120000":
			hasSymlink[e.rel] = true
		case "160000":
			hasGitlink[e.rel] = true
		default:
			key := e.rel + "\x00" + e.sha
			if !seenSHA[key] {
				seenSHA[key] = true
				blobSHAs[e.rel] = append(blobSHAs[e.rel], e.sha)
				allSHAs = append(allSHAs, e.sha)
			}
		}
	}
	sort.Strings(files)
	blobs, err := readGitBlobs(repoDir, allSHAs)
	if err != nil {
		return nil, err
	}

	var issues []string
	for _, req := range requiredLegalFiles {
		if !tracked[req] {
			issues = append(issues, fmt.Sprintf("%s:1: missing required legal/notice file", req))
		}
	}
	for _, rel := range files {
		if hasSymlink[rel] {
			issues = append(issues, fmt.Sprintf("%s:1: tracked symlink must not be committed (breaks Windows without admin)", rel))
			continue
		}
		if hasGitlink[rel] {
			issues = append(issues, fmt.Sprintf("%s:1: tracked gitlink/submodule must not be committed", rel))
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
		if binaryExtensions[strings.ToLower(filepath.Ext(rel))] {
			continue
		}
		for _, sha := range blobSHAs[rel] {
			data, ok := blobs[sha]
			if !ok {
				continue
			}
			text := decodeTextForScan(data)
			for i, line := range strings.Split(text, "\n") {
				lineNo := i + 1
				for _, pat := range privateUnixHomePats {
					for _, m := range pat.FindAllStringSubmatch(line, -1) {
						if len(m) > 1 && !neutralUserNames[strings.ToLower(m[1])] {
							issues = append(issues, fmt.Sprintf("%s:%d: private Unix home path %q", rel, lineNo, m[0]))
						}
					}
				}
				for _, pat := range privateWinHomePats {
					for _, m := range pat.FindAllStringSubmatch(line, -1) {
						if len(m) > 1 && !neutralUserNames[strings.ToLower(m[1])] {
							issues = append(issues, fmt.Sprintf("%s:%d: private Windows home path %q", rel, lineNo, m[0]))
						}
					}
				}
				for _, pat := range secretPatterns {
					if pat.MatchString(line) {
						issues = append(issues, fmt.Sprintf("%s:%d: possible secret/token matched %s", rel, lineNo, pat.String()))
					}
				}
			}
		}
	}
	return issues, nil
}

func decodeTextForScan(data []byte) string {
	if len(data) >= 2 && data[0] == 0xff && data[1] == 0xfe {
		return decodeUTF16(data[2:], binary.LittleEndian)
	}
	if len(data) >= 2 && data[0] == 0xfe && data[1] == 0xff {
		return decodeUTF16(data[2:], binary.BigEndian)
	}
	if len(data) >= 4 && len(data)%2 == 0 {
		evenZero, oddZero := 0, 0
		pairs := len(data) / 2
		for i := 0; i < len(data); i += 2 {
			if data[i] == 0 {
				evenZero++
			}
			if data[i+1] == 0 {
				oddZero++
			}
		}
		if oddZero*5 >= pairs*2 && evenZero*5 <= pairs {
			return decodeUTF16(data, binary.LittleEndian)
		}
		if evenZero*5 >= pairs*2 && oddZero*5 <= pairs {
			return decodeUTF16(data, binary.BigEndian)
		}
	}
	if !bytes.ContainsRune(data, 0) {
		return string(data)
	}
	// Strip stray NUL bytes so a single NUL cannot hide a private path or secret.
	return string(bytes.ReplaceAll(data, []byte{0}, nil))
}

func decodeUTF16(data []byte, order binary.ByteOrder) string {
	n := len(data) / 2
	u16 := make([]uint16, n)
	for i := 0; i < n; i++ {
		u16[i] = order.Uint16(data[i*2:])
	}
	return string(utf16.Decode(u16))
}
