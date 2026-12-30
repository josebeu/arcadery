package main

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	maxPNGBytes  = 1024 * 1024
	maxWebPBytes = 2 * 1024 * 1024
)

var canonicalManualPages = []string{
	"asks-and-themes.md",
	"cli-reference.md",
	"delivery-and-steps.md",
	"delivery-modes.md",
	"getting-started.md",
	"installation.md",
	"overview-and-sidebar.md",
	"roadmap.md",
	"standards-and-sources.md",
	"troubleshooting.md",
}

var canonicalGuidePages = []string{
	"answering-asks.md",
	"automap-skills.md",
	"first-run-setup.md",
	"plan-and-start-version.md",
	"shipping-a-version.md",
	"step-config-and-risks.md",
}

var canonicalReadmeSVGs = []string{
	"architecture-dark.svg",
	"architecture-light.svg",
	"hero-dark.svg",
	"hero-light.svg",
}

var (
	kebabNamePat       = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*(?:\.[a-z0-9]+)?$`)
	mdLinkPat          = regexp.MustCompile(`(!?)\[[^\]]*\]\(([^)\r\n]+)\)`)
	htmlAttrPat        = regexp.MustCompile(`(?i)<([a-z0-9]+)\b[^>]*?\b(href|src|srcset)\s*=\s*"([^"]+)"`)
	htmlIDPat          = regexp.MustCompile(`(?i)\bid\s*=\s*"([^"]+)"`)
	headingPat         = regexp.MustCompile(`^\s{0,3}#{1,6}\s+(.+?)\s*#*\s*$`)
	inlineCodePat      = regexp.MustCompile("`[^`]*`")
	nativeGHBadgePat   = regexp.MustCompile(`^https://github\.com/josebeu/arcadery/actions/workflows/[a-z0-9][a-z0-9._-]*\.yml/badge\.svg(\?.*)?$`)
	shieldsBadgePat    = regexp.MustCompile(`^https://img\.shields\.io/github/(?:actions/workflow/status|check-runs|go-mod/go-version|v/release)/josebeu/arcadery(?:/[A-Za-z0-9_-][A-Za-z0-9_.-]*)*(?:\?[^#]*)?$`)
	slugStripPat       = regexp.MustCompile(`[^a-z0-9 -]`)
	htmlTagStripPat    = regexp.MustCompile(`<[^>]+>`)
	mdLinkTextStripPat = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
)

func docsCheckCmd(args []string) error {
	dir := "."
	if len(args) > 1 {
		return fmt.Errorf("usage: arcadery docs-check [dir]")
	}
	if len(args) == 1 && strings.TrimSpace(args[0]) != "" {
		dir = args[0]
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	issues, err := checkDocs(abs)
	if err != nil {
		return err
	}
	if len(issues) > 0 {
		for _, issue := range issues {
			fmt.Fprintln(os.Stderr, issue)
		}
		return fmt.Errorf("docs-check failed with %d issue(s)", len(issues))
	}
	fmt.Printf("docs-check passed for %s\n", abs)
	return nil
}

func checkDocs(root string) ([]string, error) {
	var issues []string

	// 1. Verify canonical docs/ tree exists.
	canonical := []string{"docs/README.md"}
	for _, f := range canonicalManualPages {
		canonical = append(canonical, "docs/manual/"+f)
	}
	for _, f := range canonicalGuidePages {
		canonical = append(canonical, "docs/guides/"+f)
	}
	for _, f := range canonicalReadmeSVGs {
		canonical = append(canonical, "docs/media/readme/"+f)
	}
	for _, rel := range canonical {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if info, err := os.Stat(full); err != nil || info.IsDir() {
			issues = append(issues, fmt.Sprintf("%s:1: missing canonical documentation file", rel))
		}
	}

	// 2. Walk docs/ for kebab-case naming, media validation, and markdown file discovery.
	var mdFiles []string
	for _, top := range []string{"README.md", "CHANGELOG.md", "CONTRIBUTING.md"} {
		full := filepath.Join(root, top)
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			mdFiles = append(mdFiles, top)
		}
	}

	docsRoot := filepath.Join(root, "docs")
	if info, err := os.Stat(docsRoot); err == nil && info.IsDir() {
		err = filepath.WalkDir(docsRoot, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			relPath, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel := filepath.ToSlash(relPath)
			if rel == "docs" {
				return nil
			}
			name := d.Name()
			if rel != "docs/README.md" && !kebabNamePat.MatchString(name) {
				issues = append(issues, fmt.Sprintf("%s:1: filename %q must be lowercase kebab-case", rel, name))
			}
			if d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(name))
			switch ext {
			case ".md":
				mdFiles = append(mdFiles, rel)
			case ".png":
				if fi, err := d.Info(); err == nil && fi.Size() > maxPNGBytes {
					issues = append(issues, fmt.Sprintf("%s:1: PNG size %d bytes exceeds 1 MB (%d bytes)", rel, fi.Size(), maxPNGBytes))
				}
			case ".webp":
				issues = append(issues, checkWebPFile(path, rel)...)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	sort.Strings(mdFiles)
	anchorsCache := map[string]map[string]bool{}
	getAnchors := func(absPath string) map[string]bool {
		if a, ok := anchorsCache[absPath]; ok {
			return a
		}
		a := extractMarkdownAnchors(absPath)
		anchorsCache[absPath] = a
		return a
	}

	// 3. Validate links, fragments, and image targets across Markdown files.
	for _, rel := range mdFiles {
		full := filepath.Join(root, filepath.FromSlash(rel))
		data, err := os.ReadFile(full)
		if err != nil {
			return nil, err
		}
		issues = append(issues, checkMarkdownRefs(root, full, rel, data, getAnchors)...)
	}

	sort.Strings(issues)
	return issues, nil
}

func checkWebPFile(absPath, rel string) []string {
	var issues []string
	fi, err := os.Stat(absPath)
	if err != nil {
		return []string{fmt.Sprintf("%s:1: unable to stat WebP: %v", rel, err)}
	}
	if fi.Size() > maxWebPBytes {
		issues = append(issues, fmt.Sprintf("%s:1: WebP size %d bytes exceeds 2 MB (%d bytes)", rel, fi.Size(), maxWebPBytes))
	}
	f, err := os.Open(absPath)
	if err != nil {
		return append(issues, fmt.Sprintf("%s:1: unable to open WebP: %v", rel, err))
	}
	defer f.Close()
	hdr := make([]byte, 12)
	n, _ := f.Read(hdr)
	if n < 12 || !bytes.Equal(hdr[0:4], []byte("RIFF")) || !bytes.Equal(hdr[8:12], []byte("WEBP")) {
		issues = append(issues, fmt.Sprintf("%s:1: invalid WebP header (expected RIFF....WEBP)", rel))
	}
	return issues
}

func extractMarkdownAnchors(absPath string) map[string]bool {
	anchors := map[string]bool{}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return anchors
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	inFence := false
	fenceChar := byte(0)
	slugCounts := map[string]int{}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			ch := trimmed[0]
			if !inFence {
				inFence = true
				fenceChar = ch
			} else if ch == fenceChar {
				inFence = false
			}
			continue
		}
		if inFence {
			continue
		}
		for _, m := range htmlIDPat.FindAllStringSubmatch(line, -1) {
			id := strings.TrimSpace(m[1])
			if id != "" {
				anchors[id] = true
				anchors[strings.ToLower(id)] = true
			}
		}
		if m := headingPat.FindStringSubmatch(line); m != nil {
			base := githubHeadingSlug(m[1])
			if base == "" {
				continue
			}
			n := slugCounts[base]
			slugCounts[base] = n + 1
			if n == 0 {
				anchors[base] = true
			} else {
				anchors[fmt.Sprintf("%s-%d", base, n)] = true
			}
		}
	}
	return anchors
}

func githubHeadingSlug(heading string) string {
	s := htmlTagStripPat.ReplaceAllString(heading, "")
	s = mdLinkTextStripPat.ReplaceAllString(s, "$1")
	s = strings.ReplaceAll(s, "`", "")
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugStripPat.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, " ", "-")
	return s
}

func checkMarkdownRefs(root, absFile, relFile string, data []byte, getAnchors func(string) map[string]bool) []string {
	var issues []string
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	inFence := false
	fenceChar := byte(0)

	validateTarget := func(lineNo int, rawTarget string, isImage bool) {
		target := strings.TrimSpace(rawTarget)
		if target == "" {
			return
		}
		// Strip optional Markdown link title: (url "title") or (<url>)
		if strings.HasPrefix(target, "<") {
			if end := strings.Index(target, ">"); end > 1 {
				target = target[1:end]
			}
		} else if idx := strings.IndexAny(target, " \t"); idx > 0 {
			target = target[:idx]
		}
		lower := strings.ToLower(target)
		if strings.HasPrefix(lower, "mailto:") || strings.HasPrefix(lower, "tel:") {
			return
		}
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			if isImage && !nativeGHBadgePat.MatchString(target) && !shieldsBadgePat.MatchString(target) {
				issues = append(issues, fmt.Sprintf("%s:%d: external image URL not allowed: %s", relFile, lineNo, target))
			}
			return
		}
		if strings.HasPrefix(lower, "data:") {
			if isImage {
				issues = append(issues, fmt.Sprintf("%s:%d: data: image URL not allowed", relFile, lineNo))
			}
			return
		}

		pathPart, fragment, hasFrag := strings.Cut(target, "#")
		if decoded, err := url.PathUnescape(pathPart); err == nil {
			pathPart = decoded
		}
		if decoded, err := url.PathUnescape(fragment); err == nil {
			fragment = decoded
		}

		targetAbs := absFile
		if pathPart != "" {
			if strings.HasPrefix(pathPart, "/") {
				targetAbs = filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(pathPart, "/")))
			} else {
				targetAbs = filepath.Join(filepath.Dir(absFile), filepath.FromSlash(pathPart))
			}
			if _, err := os.Stat(targetAbs); err != nil {
				issues = append(issues, fmt.Sprintf("%s:%d: broken relative reference %q", relFile, lineNo, rawTarget))
				return
			}
		}

		if hasFrag && fragment != "" && strings.EqualFold(filepath.Ext(targetAbs), ".md") {
			anchors := getAnchors(targetAbs)
			if !anchors[fragment] && !anchors[strings.ToLower(fragment)] {
				issues = append(issues, fmt.Sprintf("%s:%d: broken anchor %q in %s", relFile, lineNo, "#"+fragment, filepath.ToSlash(mustRel(root, targetAbs))))
			}
		}
	}

	for i, line := range lines {
		lineNo := i + 1
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			ch := trimmed[0]
			if !inFence {
				inFence = true
				fenceChar = ch
			} else if ch == fenceChar {
				inFence = false
			}
			continue
		}
		if inFence {
			continue
		}

		cleaned := inlineCodePat.ReplaceAllString(line, "")
		for _, m := range mdLinkPat.FindAllStringSubmatch(cleaned, -1) {
			isImg := m[1] == "!"
			validateTarget(lineNo, m[2], isImg)
		}
		for _, m := range htmlAttrPat.FindAllStringSubmatch(cleaned, -1) {
			tag := strings.ToLower(m[1])
			attr := strings.ToLower(m[2])
			val := strings.TrimSpace(m[3])
			isImg := attr == "src" || attr == "srcset" || tag == "img" || tag == "source"
			if attr == "srcset" {
				for _, entry := range strings.Split(val, ",") {
					fields := strings.Fields(entry)
					if len(fields) > 0 {
						validateTarget(lineNo, fields[0], true)
					}
				}
			} else {
				validateTarget(lineNo, val, isImg)
			}
		}
	}
	return issues
}

func mustRel(base, target string) string {
	if rel, err := filepath.Rel(base, target); err == nil {
		return rel
	}
	return target
}
