package main

import (
	"bytes"
	"fmt"
	"html"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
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
	kebabNamePat     = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*(?:\.[a-z0-9]+)?$`)
	nativeGHBadgePat = regexp.MustCompile(`^https://github\.com/josebeu/arcadery/actions/workflows/[a-z0-9][a-z0-9._-]*\.yml/badge\.svg(\?[^#]*)?$`)
	shieldsBadgePat  = regexp.MustCompile(`^https://img\.shields\.io/github/(?:actions/workflow/status|check-runs|go-mod/go-version|v/release)/josebeu/arcadery(?:/[A-Za-z0-9_-][A-Za-z0-9_.-]*)*(?:\?[^#]*)?$`)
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
	check := &docsChecker{root: root, dirs: map[string]map[string]bool{}, pages: map[string]*mdPage{}}
	for _, rel := range mdFiles {
		refs, err := check.refs(rel)
		if err != nil {
			return nil, err
		}
		issues = append(issues, refs...)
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

// What follows reads Markdown and HTML the way GitHub renders them: the block
// structure first (so that code is known to be code), then each block's text as
// a whole. Where it is unsure whether something is rendered, it checks it.

type mdRef struct {
	target string
	line   int
	load   bool // fetched when the page is shown, not only when clicked
}

type mdPage struct {
	refs    []mdRef
	anchors map[string]bool
}

type docsChecker struct {
	root  string
	dirs  map[string]map[string]bool // directory -> name -> is a directory
	pages map[string]*mdPage
}

func (c *docsChecker) page(rel string) (*mdPage, error) {
	if p, ok := c.pages[rel]; ok {
		return p, nil
	}
	data, err := os.ReadFile(filepath.Join(c.root, filepath.FromSlash(rel)))
	if err != nil {
		return nil, err
	}
	p := readMarkdown(string(data))
	c.pages[rel] = p
	return p, nil
}

// lookup finds a slash path below the root, matching the case of every name as
// GitHub does, whatever the local file system accepts.
func (c *docsChecker) lookup(rel string) (isDir, ok bool) {
	if rel == "." {
		return true, true
	}
	dir := "."
	isDir = true
	for _, name := range strings.Split(rel, "/") {
		if !isDir {
			return false, false
		}
		names, seen := c.dirs[dir]
		if !seen {
			names = map[string]bool{}
			entries, _ := os.ReadDir(filepath.Join(c.root, filepath.FromSlash(dir)))
			for _, e := range entries {
				d := e.IsDir()
				if e.Type()&os.ModeSymlink != 0 {
					info, err := os.Stat(filepath.Join(c.root, filepath.FromSlash(dir), e.Name()))
					d = err == nil && info.IsDir()
				}
				names[e.Name()] = d
			}
			c.dirs[dir] = names
		}
		if isDir, ok = names[name]; !ok {
			return false, false
		}
		dir = path.Join(dir, name)
	}
	return isDir, true
}

func (c *docsChecker) refs(rel string) ([]string, error) {
	p, err := c.page(rel)
	if err != nil {
		return nil, err
	}
	var issues []string
	for _, ref := range p.refs {
		problem, err := c.problem(rel, ref)
		if err != nil {
			return nil, err
		}
		if problem != "" {
			issues = append(issues, fmt.Sprintf("%s:%d: %s", rel, ref.line, problem))
		}
	}
	return issues, nil
}

func (c *docsChecker) problem(from string, ref mdRef) (string, error) {
	// A browser drops tabs and line breaks anywhere in an address, and spaces
	// and control characters around it.
	target := strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, ref.target)
	target = strings.TrimFunc(target, func(r rune) bool { return r <= ' ' })
	if target == "" {
		return "", nil
	}
	scheme := strings.ToLower(strings.TrimSuffix(urlSchemePat.FindString(target), ":"))
	slashes := len(target) > 1 && strings.IndexByte("/\\", target[0]) >= 0 && strings.IndexByte("/\\", target[1]) >= 0
	if scheme != "" || slashes {
		if ref.load {
			if nativeGHBadgePat.MatchString(target) || shieldsBadgePat.MatchString(target) {
				return "", nil
			}
			if scheme == "data" {
				return "data: image URL not allowed", nil
			}
			return "external image URL not allowed: " + target, nil
		}
		switch scheme {
		case "", "http", "https", "mailto", "tel":
			return "", nil
		}
		return fmt.Sprintf("link scheme %q not allowed", scheme+":"), nil
	}

	pathPart, fragment, _ := strings.Cut(target, "#")
	pathPart, query, _ := strings.Cut(pathPart, "?")
	if decoded, err := url.PathUnescape(pathPart); err == nil {
		pathPart = decoded
	}
	if decoded, err := url.PathUnescape(fragment); err == nil {
		fragment = decoded
	}

	to, isDir := from, false
	if pathPart != "" {
		if strings.HasPrefix(pathPart, "/") {
			to = path.Clean(strings.TrimLeft(pathPart, "/"))
		} else {
			to = path.Join(path.Dir(from), pathPart)
		}
		var ok bool
		if to != ".." && !strings.HasPrefix(to, "../") {
			isDir, ok = c.lookup(to)
		}
		if !ok || (ref.load && isDir) || (!isDir && strings.HasSuffix(pathPart, "/")) {
			return fmt.Sprintf("broken relative reference %q", ref.target), nil
		}
	}

	if fragment == "" || isDir || !strings.EqualFold(path.Ext(to), ".md") || strings.Contains(query, "plain=1") {
		return "", nil
	}
	p, err := c.page(to)
	if err != nil {
		return "", err
	}
	if !p.anchors[fragment] {
		return fmt.Sprintf("broken anchor %q in %s", "#"+fragment, to), nil
	}
	return "", nil
}

var (
	urlSchemePat  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
	fenceOpenPat  = regexp.MustCompile("^(?:(`{3,})[^`]*|(~{3,}).*)$")
	atxPat        = regexp.MustCompile(`^#{1,6}(?:\s|$)`)
	atxClosePat   = regexp.MustCompile(`(?:^|\s)#+\s*$`)
	setextPat     = regexp.MustCompile(`^(?:=+|-+)\s*$`)
	listMarkerPat = regexp.MustCompile(`^(?:[-+*]|([0-9]{1,9})[.)])(?: |$)`)
	footnotePat   = regexp.MustCompile(`^\[\^[^\]\s]+\]:`)
	tableRulePat  = regexp.MustCompile(`^\|?\s*:?-+:?\s*(?:\|\s*:?-+:?\s*)*\|?\s*$`)
	htmlStartPats = []*regexp.Regexp{
		regexp.MustCompile(`(?i)^<(?:script|pre|style)(?:\s|>|$)`),
		regexp.MustCompile(`^<!--`),
		regexp.MustCompile(`^<\?`),
		regexp.MustCompile(`^<![A-Z]`),
		regexp.MustCompile(`^<!\[CDATA\[`),
		regexp.MustCompile(`(?i)^</?(?:address|article|aside|base|basefont|blockquote|body|caption|center|col|colgroup|dd|details|dialog|dir|div|dl|dt|fieldset|figcaption|figure|footer|form|frame|frameset|h[1-6]|head|header|hr|html|iframe|legend|li|link|main|menu|menuitem|nav|noframes|ol|optgroup|option|p|param|section|source|summary|table|tbody|td|tfoot|th|thead|title|tr|track|ul)(?:\s|/?>|$)`),
	}
	htmlEndPats = []*regexp.Regexp{
		regexp.MustCompile(`(?i)</(?:script|pre|style)>`),
		regexp.MustCompile(`-->`),
		regexp.MustCompile(`\?>`),
		regexp.MustCompile(`>`),
		regexp.MustCompile(`\]\]>`),
	}
	inlineTagPat  = regexp.MustCompile("^(?:<[A-Za-z][A-Za-z0-9-]*(?:\\s+[A-Za-z_:][A-Za-z0-9_.:-]*(?:\\s*=\\s*(?:[^\\s\"'=<>`]+|'[^']*'|\"[^\"]*\"))?)*\\s*/?>|</[A-Za-z][A-Za-z0-9-]*\\s*>)")
	autolinkPat   = regexp.MustCompile(`^<(?:[A-Za-z][A-Za-z0-9+.-]{1,31}:[^\x00-\x20<>]*|[A-Za-z0-9.!#$%&'*+/=?^_{|}~-]+@[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*)>`)
	mdEntityPat   = regexp.MustCompile(`^&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[A-Za-z][A-Za-z0-9]{1,31});`)
	cssCommentPat = regexp.MustCompile(`(?s)/\*.*?(?:\*/|$)`)
	cssEscapePat  = regexp.MustCompile(`\\(?:([0-9a-fA-F]{1,6})[ \t\n]?|([^\n]))`)
	cssURLPat     = regexp.MustCompile(`(?i)(?:url\(|@import)\s*(?:"([^"]*)"|'([^']*)'|([^\s"')]*))`)
	cssSetPat     = regexp.MustCompile(`(?i)image-set\(((?:[^()]|\([^()]*\))*)`)
	cssStringPat  = regexp.MustCompile(`"([^"]*)"|'([^']*)'`)
)

// mdText is the text of one block, with the file line of each of its lines.
type mdText struct {
	lines   []string
	numbers []int
	html    bool
	heading bool
}

type mdContainer struct {
	quote  bool
	indent int
	empty  bool
}

const (
	leafNone = iota
	leafPara
	leafFence
	leafCode
	leafHTML
	leafTable
)

// maxNesting bounds the work per line; deeper markers are read as text.
const maxNesting = 100

type mdBlocks struct {
	containers []mdContainer
	leaf       int
	text       mdText
	fence      string
	htmlKind   int
	out        []mdText
	defs       map[string]*mdDef
	defOrder   []*mdDef
}

type mdDef struct {
	target string
	line   int
	used   bool
}

func (b *mdBlocks) add(s string, n int) {
	b.text.lines = append(b.text.lines, s)
	b.text.numbers = append(b.text.numbers, n)
}

func (b *mdBlocks) emit(t mdText) {
	if len(t.lines) > 0 {
		b.out = append(b.out, t)
	}
}

func (b *mdBlocks) closeLeaf() {
	switch b.leaf {
	case leafPara:
		b.emit(b.definitions(b.text))
	case leafHTML:
		b.emit(b.text)
	}
	b.leaf, b.text = leafNone, mdText{}
}

// enter ends whatever the current line does not continue.
func (b *mdBlocks) enter(matched int) {
	b.closeLeaf()
	b.containers = b.containers[:matched]
}

func leadingSpaces(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }

func thematicBreak(s string) bool {
	s = strings.ReplaceAll(s, " ", "")
	return len(s) >= 3 && strings.IndexByte("-_*", s[0]) >= 0 && strings.Count(s, s[:1]) == len(s)
}

func tableCells(row string) []string {
	row = strings.TrimPrefix(strings.TrimSpace(row), "|")
	var cells []string
	start := 0
	for i := 0; i < len(row); i++ {
		switch row[i] {
		case '\\':
			i++
		case '|':
			cells = append(cells, row[start:i])
			start = i + 1
		}
	}
	if start < len(row) {
		cells = append(cells, row[start:])
	}
	return cells
}

// row reads each cell by itself: no code span or link crosses a cell.
func (b *mdBlocks) row(line string, n int) {
	for _, cell := range tableCells(line) {
		b.emit(mdText{lines: []string{strings.TrimSpace(cell)}, numbers: []int{n}})
	}
}

// continued says how much of line the open containers take, and how many.
func (b *mdBlocks) continued(line string) (rest string, matched int) {
	pos := 0
	for _, c := range b.containers {
		ind := leadingSpaces(line[pos:])
		if c.quote {
			if ind > 3 || pos+ind >= len(line) || line[pos+ind] != '>' {
				break
			}
			pos += ind + 1
			if pos < len(line) && line[pos] == ' ' {
				pos++
			}
		} else if pos+ind == len(line) {
			if c.empty {
				break
			}
			pos = len(line)
		} else if ind >= c.indent {
			pos += c.indent
		} else {
			break
		}
		matched++
	}
	return line[pos:], matched
}

// open starts the quotes, list items and footnotes the line begins with.
func (b *mdBlocks) open(rest string, matched int) (string, int) {
	for len(b.containers) < maxNesting {
		ind := leadingSpaces(rest)
		if ind > 3 {
			break
		}
		t := rest[ind:]
		if strings.HasPrefix(t, ">") {
			b.enter(matched)
			b.containers = append(b.containers, mdContainer{quote: true})
			rest = strings.TrimPrefix(t[1:], " ")
		} else if m := footnotePat.FindString(t); m != "" {
			b.enter(matched)
			b.containers = append(b.containers, mdContainer{indent: 4})
			rest = strings.TrimLeft(t[len(m):], " ")
		} else if m := listMarkerPat.FindStringSubmatch(t); m != nil && !thematicBreak(t) {
			marker := len(strings.TrimRight(m[0], " "))
			content := strings.TrimLeft(t[marker:], " ")
			// Only some items may interrupt a paragraph; "-" alone underlines it.
			interrupts := b.leaf == leafPara && matched == len(b.containers)
			if interrupts && (content == "" || (m[1] != "" && strings.TrimLeft(m[1], "0") != "1")) {
				break
			}
			space := len(t) - marker - len(content)
			if content == "" || space > 4 {
				space = 1
			}
			b.enter(matched)
			b.containers = append(b.containers, mdContainer{indent: ind + marker + space, empty: content == ""})
			rest = ""
			if marker+space < len(t) {
				rest = t[marker+space:]
			}
		} else {
			break
		}
		matched = len(b.containers)
	}
	return rest, matched
}

func (b *mdBlocks) line(line string, n int) {
	rest, matched := b.continued(line)
	all := matched == len(b.containers)

	if all && b.leaf == leafFence {
		t := strings.TrimRight(rest, " ")
		ind := leadingSpaces(t)
		if ind <= 3 && strings.HasPrefix(t[ind:], b.fence) && strings.Trim(t[ind:], b.fence[:1]) == "" {
			b.leaf = leafNone
		}
		return
	}
	if all && b.leaf == leafHTML {
		ends := b.htmlKind < len(htmlEndPats)
		if !ends && strings.TrimSpace(rest) == "" {
			b.closeLeaf()
			return
		}
		b.add(rest, n)
		if ends && htmlEndPats[b.htmlKind].MatchString(rest) {
			b.closeLeaf()
		}
		return
	}
	if !all && (b.leaf == leafFence || b.leaf == leafHTML || b.leaf == leafCode) {
		b.enter(matched)
	}

	rest, matched = b.open(rest, matched)
	all = matched == len(b.containers)
	ind := leadingSpaces(rest)
	t := rest[ind:]
	if t == "" {
		// Blank: ends paragraphs, tables and any quote it does not repeat.
		if b.leaf != leafCode {
			b.closeLeaf()
		}
		b.containers = b.containers[:matched]
		return
	}
	for i := 0; i < matched; i++ {
		b.containers[i].empty = false
	}
	if ind > 3 {
		if b.leaf == leafPara {
			b.add(t, n)
		} else if b.leaf != leafCode {
			b.enter(matched)
			b.leaf = leafCode
		}
		return
	}
	if m := fenceOpenPat.FindStringSubmatch(t); m != nil {
		b.enter(matched)
		b.leaf, b.fence = leafFence, m[1]+m[2]
		return
	}
	if atxPat.MatchString(t) {
		b.enter(matched)
		title := strings.TrimSpace(atxClosePat.ReplaceAllString(strings.TrimLeft(t, "#"), ""))
		b.emit(mdText{lines: []string{title}, numbers: []int{n}, heading: true})
		return
	}
	kind := -1
	for k, p := range htmlStartPats {
		if p.MatchString(t) {
			kind = k
			break
		}
	}
	// A line that is one whole tag starts a block too, but not within a paragraph.
	if kind < 0 && b.leaf != leafPara {
		if m := inlineTagPat.FindString(t); m != "" && strings.TrimSpace(t[len(m):]) == "" {
			kind = len(htmlStartPats)
		}
	}
	if kind >= 0 {
		b.enter(matched)
		b.leaf, b.htmlKind, b.text.html = leafHTML, kind, true
		b.add(rest, n)
		if kind < len(htmlEndPats) && htmlEndPats[kind].MatchString(rest) {
			b.closeLeaf()
		}
		return
	}
	if all && b.leaf == leafPara && setextPat.MatchString(t) {
		title := b.definitions(b.text)
		if len(title.lines) > 0 {
			b.leaf, b.text = leafNone, mdText{}
			title.heading = true
			b.emit(title)
			return
		}
		b.leaf, b.text = leafNone, mdText{}
	}
	if thematicBreak(t) {
		b.enter(matched)
		return
	}
	if all && b.leaf == leafTable {
		b.row(t, n)
		return
	}
	if b.leaf == leafPara {
		if all && tableRulePat.MatchString(t) {
			last := len(b.text.lines) - 1
			head, number := b.text.lines[last], b.text.numbers[last]
			if len(tableCells(head)) == len(tableCells(t)) {
				b.text.lines, b.text.numbers = b.text.lines[:last], b.text.numbers[:last]
				b.closeLeaf()
				b.row(head, number)
				b.leaf = leafTable
				return
			}
		}
		b.add(t, n)
		return
	}
	b.enter(matched)
	b.leaf = leafPara
	b.add(t, n)
}

// definitions takes the link reference definitions off the start of a paragraph.
func (b *mdBlocks) definitions(t mdText) mdText {
	if len(t.lines) == 0 || !strings.HasPrefix(t.lines[0], "[") {
		return t
	}
	in := newInline(t)
	// lineEnd is where the next line starts, if only spaces are left on this one.
	lineEnd := func(k int) (int, bool) {
		for k < len(in.s) && in.s[k] == ' ' {
			k++
		}
		if k == len(in.s) {
			return k, true
		}
		return k + 1, in.s[k] == '\n'
	}
	i := 0
	for i < len(in.s) && in.s[i] == '[' {
		end := in.labelEnd(i)
		if end < 0 || end+1 >= len(in.s) || in.s[end+1] != ':' {
			break
		}
		label := normalLabel(in.s[i+1 : end])
		j := in.space(end + 2)
		target, after, ok := in.destination(j)
		if label == "" || !ok || after == j {
			break
		}
		next, found := 0, false
		if k := in.space(after); k > after {
			if titleEnd, ok := in.title(k); ok {
				next, found = lineEnd(titleEnd)
			}
		}
		if !found {
			if next, found = lineEnd(after); !found {
				break
			}
		}
		if b.defs[label] == nil {
			def := &mdDef{target: target, line: in.lineOf(j)}
			b.defs[label] = def
			b.defOrder = append(b.defOrder, def)
		}
		i = next
	}
	if i == 0 {
		return t
	}
	used := len(t.lines)
	if i < len(in.s) {
		used = sort.SearchInts(in.starts, i)
	}
	t.lines, t.numbers = t.lines[used:], t.numbers[used:]
	return t
}

func readMarkdown(source string) *mdPage {
	source = strings.TrimPrefix(source, "\xef\xbb\xbf")
	source = strings.ReplaceAll(source, "\r\n", "\n")
	source = strings.ReplaceAll(source, "\r", "\n")
	lines := strings.Split(source, "\n")
	for i, l := range lines {
		lines[i] = expandTabs(l)
	}
	b := &mdBlocks{defs: map[string]*mdDef{}}
	frontEnd := -1
	if strings.TrimRight(lines[0], " ") == "---" {
		for i := 1; i < len(lines); i++ {
			if strings.TrimRight(lines[i], " ") == "---" {
				frontEnd = i
				break
			}
		}
	}
	for i, l := range lines {
		// Front matter is a block apart: nothing in it opens into the page.
		if frontEnd > 0 && (i == 0 || i == frontEnd) {
			b.enter(0)
			continue
		}
		b.line(l, i+1)
	}
	b.enter(0)

	p := &mdPage{anchors: map[string]bool{}}
	slugs := map[string]int{}
	for _, t := range b.out {
		if t.html {
			p.html(newInline(t), 0)
			continue
		}
		title := p.inline(newInline(t), b.defs)
		if !t.heading {
			continue
		}
		if base := headingSlug(title); base != "" {
			slug := base
			for _, taken := slugs[slug]; taken; _, taken = slugs[slug] {
				slugs[base]++
				slug = fmt.Sprintf("%s-%d", base, slugs[base])
			}
			slugs[slug] = 0
			p.anchors[slug] = true
		}
	}
	for _, def := range b.defOrder {
		// An unused one is not shown, but a relative path in it should still hold.
		if !def.used {
			p.refs = append(p.refs, mdRef{target: def.target, line: def.line})
		}
	}
	return p
}

func expandTabs(line string) string {
	if !strings.Contains(line, "\t") {
		return line
	}
	var out strings.Builder
	col := 0
	for _, r := range line {
		if r == '\t' {
			n := 4 - col%4
			out.WriteString("    "[:n])
			col += n
			continue
		}
		out.WriteRune(r)
		col++
	}
	return out.String()
}

// headingSlug is the anchor GitHub gives a heading's text.
func headingSlug(title string) string {
	words := strings.Split(strings.TrimSpace(title), " ")
	for i, w := range words {
		// Underscores around a word are emphasis; inside it they are letters.
		a, z := 0, len(w)
		for a < z-1 && w[a] == '_' && w[z-1] == '_' {
			a, z = a+1, z-1
		}
		words[i] = w[a:z]
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r == ' ':
			return '-'
		case r == '-' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || unicode.Is(unicode.Pc, r):
			return unicode.ToLower(r)
		}
		return -1
	}, strings.Join(words, " "))
}

type mdInline struct {
	s       string
	starts  []int // offset of each line in s
	numbers []int
	found   map[string]int // the next place of a string, remembered
	marks   map[byte][]int // places of unescaped title delimiters
}

func newInline(t mdText) *mdInline {
	in := &mdInline{s: strings.Join(t.lines, "\n"), numbers: t.numbers, found: map[string]int{}}
	at := 0
	for _, l := range t.lines {
		in.starts = append(in.starts, at)
		at += len(l) + 1
	}
	return in
}

func (in *mdInline) lineOf(i int) int {
	return in.numbers[sort.SearchInts(in.starts, i+1)-1]
}

// next is strings.Index from i, without rescanning what an earlier call saw.
// Calls for one string must not move backwards.
func (in *mdInline) next(sub string, i int) int {
	at, seen := in.found[sub]
	if seen && (at < 0 || at >= i) {
		return at
	}
	at = -1
	if i <= len(in.s) {
		if k := strings.Index(in.s[i:], sub); k >= 0 {
			at = i + k
		}
	}
	in.found[sub] = at
	return at
}

func (in *mdInline) space(i int) int {
	for i < len(in.s) && (in.s[i] == ' ' || in.s[i] == '\n') {
		i++
	}
	return i
}

func asciiPunct(c byte) bool {
	return c > ' ' && c < 0x7f && !(c >= '0' && c <= '9') && !asciiLetter(c)
}

// labelEnd is the "]" closing the label opened at i, or -1.
func (in *mdInline) labelEnd(i int) int {
	for j := i + 1; j < len(in.s) && j <= i+1000; j++ {
		switch in.s[j] {
		case '\\':
			j++
		case '[':
			return -1
		case ']':
			return j
		}
	}
	return -1
}

func normalLabel(s string) string {
	return strings.ToUpper(strings.ToLower(strings.Join(strings.Fields(s), " ")))
}

// entity decodes the character reference s starts with, if it starts with one.
func entity(s string) (string, int) {
	m := mdEntityPat.FindString(s[:min(len(s), 40)])
	return html.UnescapeString(m), len(m)
}

func mdUnescape(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && asciiPunct(s[i+1]) {
			i++
		} else if s[i] == '&' {
			if decoded, n := entity(s[i:]); n > 0 {
				out.WriteString(decoded)
				i += n - 1
				continue
			}
		}
		out.WriteByte(s[i])
	}
	return out.String()
}

// destination reads a link target at i and says where it ends.
func (in *mdInline) destination(i int) (string, int, bool) {
	s := in.s
	if i < len(s) && s[i] == '<' {
		for j := i + 1; j < len(s); j++ {
			switch s[j] {
			case '\\':
				j++
			case '\n', '<':
				return "", i, false
			case '>':
				return mdUnescape(s[i+1 : j]), j + 1, true
			}
		}
		return "", i, false
	}
	depth, j := 0, i
scan:
	for ; j < len(s); j++ {
		switch c := s[j]; {
		case c == '\\' && j+1 < len(s) && asciiPunct(s[j+1]):
			j++
		case c <= ' ' || c == 0x7f:
			break scan
		case c == '(':
			if depth++; depth > 32 {
				return "", i, false
			}
		case c == ')':
			if depth == 0 {
				break scan
			}
			depth--
		}
	}
	if depth != 0 {
		return "", i, false
	}
	return mdUnescape(s[i:j]), j, true
}

// title says where the link title at i ends.
func (in *mdInline) title(i int) (int, bool) {
	if i >= len(in.s) {
		return i, false
	}
	end := in.s[i]
	switch end {
	case '"', '\'':
	case '(':
		end = ')'
	default:
		return i, false
	}
	if in.marks == nil {
		in.marks = map[byte][]int{}
		for j := 0; j < len(in.s); j++ {
			switch c := in.s[j]; c {
			case '\\':
				j++
			case '"', '\'', '(', ')':
				in.marks[c] = append(in.marks[c], j)
			}
		}
	}
	after := func(c byte) int {
		at := in.marks[c]
		if k := sort.SearchInts(at, i+1); k < len(at) {
			return at[k]
		}
		return len(in.s)
	}
	j := after(end)
	if j == len(in.s) || (end == ')' && after('(') < j) {
		return i, false
	}
	return j + 1, true
}

// inlineLink reads "(target "title")" at i.
func (in *mdInline) inlineLink(i int) (target string, at, end int, ok bool) {
	if i >= len(in.s) || in.s[i] != '(' {
		return
	}
	at = in.space(i + 1)
	target, j, ok := in.destination(at)
	if !ok {
		return "", 0, 0, false
	}
	k := in.space(j)
	if k > j {
		if t, ok := in.title(k); ok {
			k = in.space(t)
		}
	}
	if k >= len(in.s) || in.s[k] != ')' {
		return "", 0, 0, false
	}
	return target, at, k + 1, true
}

// rawHTML says where the HTML that opens at i ends, or 0 if it is only text.
func (in *mdInline) rawHTML(i int) int {
	rest := in.s[i:]
	until := func(end string, from int) int {
		if j := in.next(end, i+from); j >= 0 {
			return j + len(end)
		}
		return 0
	}
	switch {
	case strings.HasPrefix(rest, "<!--"):
		// Only a comment every Markdown version agrees on hides what it holds.
		body := rest[4:]
		j := in.next("-->", i+4)
		if j < 0 || in.next("--", i+4) != j || strings.HasPrefix(body, ">") || strings.HasPrefix(body, "->") {
			return 0
		}
		return j + 3
	case strings.HasPrefix(rest, "<![CDATA["):
		return until("]]>", 9)
	case strings.HasPrefix(rest, "<?"):
		return until("?>", 2)
	case len(rest) > 2 && rest[1] == '!' && rest[2] >= 'A' && rest[2] <= 'Z':
		return until(">", 2)
	}
	if m := inlineTagPat.FindString(rest); m != "" {
		return i + len(m)
	}
	return 0
}

// inline reads one block's Markdown and returns its text without markup.
func (p *mdPage) inline(in *mdInline, defs map[string]*mdDef) string {
	s := in.s
	run := func(i int) int {
		for i < len(s) && s[i] == '`' {
			i++
		}
		return i
	}
	ticks := map[int][]int{} // where each length of backtick run starts
	for i := 0; i < len(s); i++ {
		if s[i] == '`' {
			j := run(i)
			ticks[j-i] = append(ticks[j-i], i)
			i = j - 1
		}
	}
	type opener struct {
		at, text, seq int
		image         bool
	}
	var open []opener
	var text []byte
	seq, linked := 0, 0
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case c == '\\' && i+1 < len(s) && asciiPunct(s[i+1]):
			text = append(text, s[i+1])
			i += 2
		case c == '`':
			j := run(i)
			starts := ticks[j-i]
			if k := sort.SearchInts(starts, j); k < len(starts) {
				text = append(text, s[j:starts[k]]...)
				i = starts[k] + j - i
			} else {
				i = j
			}
		case c == '<':
			if m := autolinkPat.FindString(s[i:]); m != "" {
				text = append(text, m[1:len(m)-1]...)
				i += len(m)
				continue
			}
			end := in.rawHTML(i)
			if end == 0 {
				text = append(text, c)
				i++
				continue
			}
			// The browser reads what Markdown passes through by its own rules.
			lines := strings.Split(s[i:end], "\n")
			numbers := make([]int, len(lines))
			for k := range numbers {
				numbers[k] = in.lineOf(i) + k
			}
			p.html(newInline(mdText{lines: lines, numbers: numbers}), 0)
			i = end
		case c == '[' || (c == '!' && i+1 < len(s) && s[i+1] == '['):
			image := c == '!'
			if image {
				i++
			}
			seq++
			open = append(open, opener{at: i, text: len(text), seq: seq, image: image})
			i++
		case c == ']':
			i++
			if len(open) == 0 {
				continue
			}
			o := open[len(open)-1]
			open = open[:len(open)-1]
			if !o.image && o.seq <= linked {
				continue // a link holds no link
			}
			target, at, end, ok := in.inlineLink(i)
			if !ok {
				end = i
				label := ""
				if i < len(s) && s[i] == '[' {
					if j := in.labelEnd(i); j >= 0 {
						label, end = s[i+1:j], j+1
					}
				}
				// Collapsed and shortcut forms take the text, which holds no bracket.
				if label == "" && o.seq == seq && i-1-o.at <= 1000 {
					label = s[o.at+1 : i-1]
				}
				if def := defs[normalLabel(label)]; label != "" && def != nil {
					target, at, ok = def.target, i-1, true
					def.used = true
				}
			}
			if !ok {
				continue
			}
			p.refs = append(p.refs, mdRef{target: target, line: in.lineOf(at), load: o.image})
			if o.image {
				text = text[:o.text] // the alt text is not part of a heading
			} else {
				linked = seq
			}
			i = end
		case c == '&':
			if decoded, n := entity(s[i:]); n > 0 {
				text = append(text, decoded...)
				i += n
				continue
			}
			text = append(text, c)
			i++
		case c == '*' || c == '~':
			i++
		case c == '\n':
			text = append(text, ' ')
			i++
		default:
			text = append(text, c)
			i++
		}
	}
	return string(text)
}

func htmlSpace(c byte) bool { return c == ' ' || c == '\n' || c == '\t' || c == '\f' || c == '\r' }

func asciiLetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

type htmlAttr struct {
	name, value string
	at          int
}

// html reads HTML as a browser tokenizes it. depth bounds HTML inside HTML.
func (p *mdPage) html(in *mdInline, depth int) {
	s := in.s
	for i := 0; i < len(s); {
		k := strings.IndexByte(s[i:], '<')
		if k < 0 {
			return
		}
		i += k
		if strings.HasPrefix(s[i:], "<!--") {
			i = in.commentEnd(i)
			continue
		}
		j := i + 1
		closing := j < len(s) && s[j] == '/'
		if closing {
			j++
		}
		if j >= len(s) || !asciiLetter(s[j]) {
			// "<!x>", "<?x>" and "</ x>" are comments too, up to the first ">".
			if j < len(s) && (closing || s[j] == '!' || s[j] == '?') {
				if e := in.next(">", j); e >= 0 {
					i = e + 1
					continue
				}
			}
			i++
			continue
		}
		start := j
		for j < len(s) && !htmlSpace(s[j]) && s[j] != '/' && s[j] != '>' {
			j++
		}
		tag := strings.ToLower(s[start:j])
		var attrs []htmlAttr
		for {
			for j < len(s) && (htmlSpace(s[j]) || s[j] == '/') {
				j++
			}
			if j >= len(s) || s[j] == '>' {
				break
			}
			var a htmlAttr
			a, j = htmlAttribute(s, j)
			attrs = append(attrs, a)
		}
		if !closing {
			p.element(in, tag, attrs, depth)
		}
		i = j + 1
	}
}

// commentEnd is where the comment at i ends. An unclosed one is read on, so
// that nothing hides behind it.
func (in *mdInline) commentEnd(i int) int {
	switch {
	case strings.HasPrefix(in.s[i+4:], ">"):
		return i + 5
	case strings.HasPrefix(in.s[i+4:], "->"):
		return i + 6
	}
	a, b := in.next("-->", i+4), in.next("--!>", i+4)
	if a >= 0 && (b < 0 || a < b) {
		return a + 3
	}
	if b >= 0 {
		return b + 4
	}
	return i + 4
}

// htmlAttribute reads the attribute starting at j and says where it ends.
func htmlAttribute(s string, j int) (htmlAttr, int) {
	start := j
	for j++; j < len(s) && !htmlSpace(s[j]) && s[j] != '/' && s[j] != '>' && s[j] != '='; j++ {
	}
	a := htmlAttr{name: strings.ToLower(s[start:j]), at: start}
	for j < len(s) && htmlSpace(s[j]) {
		j++
	}
	if j >= len(s) || s[j] != '=' {
		return a, j
	}
	for j++; j < len(s) && htmlSpace(s[j]); j++ {
	}
	a.at = j
	if j < len(s) && (s[j] == '"' || s[j] == '\'') {
		a.at++
		if e := strings.IndexByte(s[j+1:], s[j]); e >= 0 {
			a.value, j = s[j+1:j+1+e], j+e+2
		} else {
			a.value, j = s[j+1:], len(s)
		}
	} else {
		start = j
		for j < len(s) && !htmlSpace(s[j]) && s[j] != '>' {
			j++
		}
		a.value = s[start:j]
	}
	a.value = html.UnescapeString(a.value)
	return a, j
}

func (p *mdPage) element(in *mdInline, tag string, attrs []htmlAttr, depth int) {
	for _, a := range attrs {
		line := in.lineOf(min(a.at, len(in.s)))
		add := func(target string, load bool) {
			p.refs = append(p.refs, mdRef{target: target, line: line, load: load})
		}
		switch a.name {
		case "id":
			p.anchors[a.value] = true
		case "name":
			if tag == "a" {
				p.anchors[a.value] = true
			}
		case "src", "poster", "background", "lowsrc", "dynsrc":
			add(a.value, true)
		case "data":
			if tag == "object" {
				add(a.value, true)
			}
		case "href", "xlink:href":
			add(a.value, tag == "image" || tag == "use" || tag == "feimage" || tag == "link")
		case "srcset", "imagesrcset":
			for _, u := range srcsetURLs(a.value) {
				add(u, true)
			}
		case "style":
			for _, u := range cssURLs(a.value) {
				add(u, true)
			}
		case "srcdoc":
			if depth < 3 {
				inner := &mdPage{anchors: map[string]bool{}}
				inner.html(newInline(mdText{lines: []string{a.value}, numbers: []int{line}}), depth+1)
				p.refs = append(p.refs, inner.refs...)
			}
		}
	}
}

// srcsetURLs splits a srcset as a browser does: an address may hold commas.
func srcsetURLs(v string) []string {
	var urls []string
	for i := 0; i < len(v); {
		for i < len(v) && (htmlSpace(v[i]) || v[i] == ',') {
			i++
		}
		start := i
		for i < len(v) && !htmlSpace(v[i]) {
			i++
		}
		if start == i {
			break
		}
		u := v[start:i]
		if strings.HasSuffix(u, ",") {
			urls = append(urls, strings.TrimRight(u, ","))
			continue
		}
		urls = append(urls, u)
		for depth := 0; i < len(v) && (depth > 0 || v[i] != ','); i++ {
			switch v[i] {
			case '(':
				depth++
			case ')':
				depth--
			}
		}
	}
	return urls
}

// cssURLs are the addresses a style loads.
func cssURLs(style string) []string {
	style = cssCommentPat.ReplaceAllString(style, " ")
	style = cssEscapePat.ReplaceAllStringFunc(style, func(e string) string {
		m := cssEscapePat.FindStringSubmatch(e)
		if m[1] == "" {
			return m[2]
		}
		n, _ := strconv.ParseInt(m[1], 16, 32)
		return string(rune(n))
	})
	var urls []string
	for _, m := range cssURLPat.FindAllStringSubmatch(style, -1) {
		urls = append(urls, m[1]+m[2]+m[3])
	}
	for _, set := range cssSetPat.FindAllStringSubmatch(style, -1) {
		for _, m := range cssStringPat.FindAllStringSubmatch(set[1], -1) {
			urls = append(urls, m[1]+m[2])
		}
	}
	return urls
}
