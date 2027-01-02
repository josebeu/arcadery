package main

// The checks behind the README's standards badges. .github/workflows/standards.yml runs each in a job
// of its own, named after the standard, and a badge may claim no more than its test proves.

import (
	"encoding/json"
	"fmt"
	"image"
	_ "image/png"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// repoText reads a file of the repository, with the line endings of any system.
func repoText(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

// --- Semantic Versioning 2.0.0

// The expression semver.org publishes.
var semverPat = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$`)

// precedes says whether a has lower precedence than b (§11). Both must match semverPat.
func precedes(a, b string) bool {
	x, y := semverPat.FindStringSubmatch(a), semverPat.FindStringSubmatch(b)
	number := func(p, q string) int { // no leading zeros, so the longer is the larger
		if len(p) != len(q) {
			return len(p) - len(q)
		}
		return strings.Compare(p, q)
	}
	for i := 1; i <= 3; i++ {
		if c := number(x[i], y[i]); c != 0 {
			return c < 0
		}
	}
	if x[4] == "" || y[4] == "" {
		return x[4] != "" && y[4] == ""
	}
	return slices.CompareFunc(strings.Split(x[4], "."), strings.Split(y[4], "."), func(p, q string) int {
		_, pe := strconv.ParseUint(p, 10, 64)
		_, qe := strconv.ParseUint(q, 10, 64)
		switch {
		case pe == nil && qe == nil:
			return number(p, q)
		case pe == nil:
			return -1
		case qe == nil:
			return 1
		}
		return strings.Compare(p, q)
	}) < 0
}

// extraPat is an extra release after X.Y.Z, such as 1.3.1-2. SemVer puts it before X.Y.Z; here it
// comes after, the one place where the order isn't SemVer's. Nothing else gets that exception.
var extraPat = regexp.MustCompile(`^(\d+\.\d+\.\d+)-[1-9]\d*$`)

func extraOf(extra, version string) bool {
	m := extraPat.FindStringSubmatch(extra)
	return m != nil && m[1] == version
}

var releasedPat = regexp.MustCompile(`^## \[([^\]]+)\] - (\d{4}-\d{2}-\d{2})(?: \[YANKED\])?$`)

// Every released CHANGELOG heading and every v* tag is a SemVer 2.0.0 version, and the headings go
// from the highest down. ARCADERY_TAGS_REQUIRED is set where the whole history was fetched: without
// it a shallow checkout, which has no tags, checks the headings only.
func TestSemanticVersioning(t *testing.T) {
	for _, c := range [][2]string{{"1.0.0-alpha", "1.0.0-alpha.1"}, {"1.0.0-alpha.1", "1.0.0-alpha.beta"}, {"1.0.0-beta.2", "1.0.0-beta.11"}, {"1.0.0-rc.1", "1.0.0"}, {"1.9.0", "1.10.0"}} {
		if !precedes(c[0], c[1]) || precedes(c[1], c[0]) {
			t.Errorf("%s must precede %s", c[0], c[1])
		}
	}
	for _, bad := range []string{"1.0", "01.0.0", "1.0.0-", "1.0.0-01", "v1.0.0", "1.0.0 "} {
		if semverPat.MatchString(bad) {
			t.Errorf("%q passed as a version", bad)
		}
	}

	if !extraOf("1.3.1-2", "1.3.1") || extraOf("1.3.1-2", "1.3.2") || extraOf("1.3.1-rc.1", "1.3.1") || extraOf("1.3.1", "1.3.1-2") {
		t.Error("an extra release comes after its own X.Y.Z only")
	}

	last, n := "", 0
	for _, line := range strings.Split(repoText(t, "CHANGELOG.md"), "\n") {
		if !strings.HasPrefix(line, "## ") || line == "## [Unreleased]" {
			continue
		}
		m := releasedPat.FindStringSubmatch(line)
		if m == nil || !semverPat.MatchString(m[1]) {
			t.Errorf("CHANGELOG.md: %q is no released SemVer heading", line)
			continue
		}
		if last != "" && !precedes(m[1], last) && !extraOf(last, m[1]) {
			t.Errorf("CHANGELOG.md: %s is below %s and isn't lower", m[1], last)
		}
		last, n = m[1], n+1
	}
	if n == 0 {
		t.Error("CHANGELOG.md has no released version")
	}

	required := os.Getenv("ARCADERY_TAGS_REQUIRED") != ""
	out, err := git("..", "tag", "--list", "v*")
	if err != nil && required {
		t.Fatal(err)
	}
	tags := []string{}
	if err == nil {
		tags = strings.Fields(out)
	}
	if len(tags) == 0 && required {
		t.Fatal("no v* tags: fetch the whole history")
	}
	for _, tag := range tags {
		if !semverPat.MatchString(strings.TrimPrefix(tag, "v")) {
			t.Errorf("tag %s is no SemVer version", tag)
		}
	}
}

// --- Keep a Changelog 1.1.0

const repoURL = "https://github.com/josebeu/arcadery"

// Versions from this one on have a public tag to link to; the earlier ones were never published.
const firstPublic = "1.0.0"

var changeGroups = []string{"Added", "Changed", "Deprecated", "Removed", "Fixed", "Security"}

var linkDefPat = regexp.MustCompile(`^\[([^\]]+)\]: (\S+)$`)

func keepAChangelog(text string) (problems []string) {
	bad := func(line int, format string, a ...any) {
		problems = append(problems, fmt.Sprintf("line %d: ", line)+fmt.Sprintf(format, a...))
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if !strings.HasPrefix(lines[0], "# ") {
		bad(1, "no title")
	}
	var versions []string
	links := map[string]string{}
	seen := map[string]bool{}
	section, group, date, intro, entries := "", "", "", false, 0
	closeGroup := func(line int) {
		if group != "" && entries == 0 {
			bad(line, "%q has an empty %q group", section, group)
		}
		group = ""
	}
	groups := 0
	closeSection := func(line int) {
		closeGroup(line)
		if section != "" && section != "Unreleased" && groups == 0 {
			bad(line, "%s has no changes", section)
		}
	}
	for i := 1; i < len(lines); i++ {
		n, line := i+1, lines[i]
		if m := linkDefPat.FindStringSubmatch(line); m != nil {
			if _, twice := links[m[1]]; twice {
				bad(n, "[%s] is linked twice", m[1])
			}
			links[m[1]] = m[2]
			continue
		}
		switch {
		case line == "":
		case len(links) > 0:
			bad(n, "text after the links: %q", line)
		case strings.HasPrefix(line, "## "):
			closeSection(n)
			seen, groups = map[string]bool{}, 0
			if line == "## [Unreleased]" {
				if section != "" {
					bad(n, "[Unreleased] must be the first section, once")
				}
				section = "Unreleased"
				continue
			}
			m := releasedPat.FindStringSubmatch(line)
			if m == nil {
				bad(n, "want \"## [x.y.z] - YYYY-MM-DD\", got %q", line)
				continue
			}
			if section == "" {
				bad(n, "no [Unreleased] section first")
			}
			if _, err := time.Parse("2006-01-02", m[2]); err != nil {
				bad(n, "%s is no date", m[2])
			}
			if date != "" && m[2] > date {
				bad(n, "%s is newer than the version above it", m[1])
			}
			section, date = m[1], m[2]
			versions = append(versions, m[1])
		case strings.HasPrefix(line, "### "):
			closeGroup(n)
			group, entries = strings.TrimPrefix(line, "### "), 0
			groups++
			if section == "" || !slices.Contains(changeGroups, group) || seen[group] {
				bad(n, "%q is not one of %v, once per version", line, changeGroups)
			}
			seen[group] = true
		case section == "":
			intro = true
		case group != "" && strings.HasPrefix(line, "- "):
			entries++
		case group != "" && entries > 0 && strings.HasPrefix(line, "  "):
		default:
			bad(n, "not a change in a group: %q", line)
		}
	}
	closeSection(len(lines))
	if !intro {
		bad(2, "no introduction")
	}
	if len(versions) == 0 {
		bad(len(lines), "no released version")
		return problems
	}

	want := map[string]string{"Unreleased": repoURL + "/compare/v" + versions[0] + "...HEAD"}
	for i, v := range versions {
		if !semverPat.MatchString(v) || precedes(v, firstPublic) {
			continue
		}
		if v == firstPublic || i+1 == len(versions) {
			want[v] = repoURL + "/releases/tag/v" + v
		} else {
			want[v] = repoURL + "/compare/v" + versions[i+1] + "...v" + v
		}
	}
	for name, url := range want {
		if links[name] != url {
			bad(len(lines), "[%s] must link to %s, got %q", name, url, links[name])
		}
	}
	for name := range links {
		if _, ok := want[name]; !ok {
			bad(len(lines), "[%s] links to nothing in this file", name)
		}
	}
	return problems
}

func TestKeepAChangelog(t *testing.T) {
	for _, p := range keepAChangelog(repoText(t, "CHANGELOG.md")) {
		t.Error("CHANGELOG.md " + p)
	}
	good := "# C\n\nIntro.\n\n## [Unreleased]\n\n## [1.0.0] - 2026-01-02\n\n### Added\n\n- x\n\n" +
		"[Unreleased]: " + repoURL + "/compare/v1.0.0...HEAD\n[1.0.0]: " + repoURL + "/releases/tag/v1.0.0\n"
	if p := keepAChangelog(good); len(p) > 0 {
		t.Errorf("a good changelog was refused: %v", p)
	}
	for what, change := range map[string][2]string{
		"no Unreleased":  {"## [Unreleased]\n\n", ""},
		"old heading":    {"[1.0.0] - 2026-01-02", "1.0.0 (2026-01-02)"},
		"bad date":       {"2026-01-02", "2026-13-02"},
		"other group":    {"### Added", "### New"},
		"empty group":    {"- x\n", ""},
		"loose entry":    {"### Added\n\n", ""},
		"missing link":   {"[1.0.0]: ", "[0.0.1]: "},
		"wrong compare":  {"v1.0.0...HEAD", "v0.9.0...HEAD"},
		"no intro":       {"Intro.\n", ""},
		"text after end": {"/releases/tag/v1.0.0\n", "/releases/tag/v1.0.0\n\nmore\n"},
	} {
		if len(keepAChangelog(strings.Replace(good, change[0], change[1], 1))) == 0 {
			t.Errorf("%s passed", what)
		}
	}
}

// --- WCAG contrast
//
// What is proven, with the ratios of WCAG 2.x: in the themes that ship (Umbra, which is dark, Dawn and
// Cloud 9), text, muted, dim, accent and the working, blocked and done colours reach 4.5:1 (1.4.3) and
// the idle mark 3:1 (1.4.11) on the rails, sessions and panels, over the worst pixel of each theme's
// picture. Terminal colours reach 4.5:1 on sessions, except Umbra's ANSI black, which is a background
// shade on a dark screen. Borders, controls, Claude Code's own themes and every other WCAG criterion
// are not checked. TestLightThemesRead holds the light themes to stricter numbers.
func TestWCAGContrastThemes(t *testing.T) {
	lum := func(c [3]float64) float64 {
		for i, v := range c {
			if c[i] = v / 12.92; v > .04045 {
				c[i] = math.Pow((v+.055)/1.055, 2.4)
			}
		}
		return .2126*c[0] + .7152*c[1] + .0722*c[2]
	}
	hex := func(s string) (c [3]float64, alpha float64) {
		n, err := strconv.ParseUint((s + "ff")[1:9], 16, 64)
		if err != nil {
			t.Fatal(s, err)
		}
		return [3]float64{float64(n>>24) / 255, float64(n>>16&255) / 255, float64(n>>8&255) / 255}, float64(n&255) / 255
	}
	for name, light := range map[string]bool{"umbra": false, "dawn": true, "cloud9": true} {
		var theme struct {
			Foreground string
			Ansi       []string
			Colors     map[string]string
		}
		if err := json.Unmarshal([]byte(repoText(t, "themes/"+name+".json")), &theme); err != nil || len(theme.Ansi) != 16 {
			t.Fatal(name, err)
		}
		s := skinFor(name, light)
		f, err := os.Open(filepath.Join("..", filepath.FromSlash(s.picture)))
		if err != nil {
			t.Fatal(err)
		}
		im, _, err := image.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		// Behind light glass the darkest pixel is the worst, behind dark glass the lightest.
		var under [3]float64
		worst := math.Inf(-1)
		for y := im.Bounds().Min.Y; y < im.Bounds().Max.Y; y++ {
			for x := im.Bounds().Min.X; x < im.Bounds().Max.X; x++ {
				r, g, b, _ := im.At(x, y).RGBA()
				c := [3]float64{float64(r) / 65535, float64(g) / 65535, float64(b) / 65535}
				l := lum(c)
				if light {
					l = -l
				}
				if l > worst {
					worst, under = l, c
				}
			}
		}
		reads := func(what, ink, glass string, want float64) {
			t.Helper()
			top, a := hex(glass)
			for i := range top {
				top[i] = top[i]*a + under[i]*(1-a)
			}
			c, _ := hex(ink)
			x, y := lum(c), lum(top)
			if got := (math.Max(x, y) + .05) / (math.Min(x, y) + .05); got < want {
				t.Errorf("%s: %s on %s is %.2f, want %.1f", name, what, glass, got, want)
			}
		}
		for _, glass := range []string{s.rail, s.session, theme.Colors["surface"] + "ee", theme.Colors["surface"]} {
			reads("text", theme.Foreground, glass, 4.5)
			for _, k := range []string{"muted", "dim", "accent", "working", "blocked", "done"} {
				reads(k, theme.Colors[k], glass, 4.5)
			}
			reads("idle", theme.Colors["idle"], glass, 3)
		}
		for i, c := range theme.Ansi {
			if i == 0 && !light {
				continue
			}
			reads("terminal "+c, c, s.session, 4.5)
		}
	}
}

// --- Agent Skills, https://agentskills.io/specification

var skillNamePat = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// yamlScalar reads a one-line YAML string, and refuses what YAML would read otherwise.
func yamlScalar(v string) (string, bool) {
	switch {
	case v == "":
		return "", false
	case v[0] == '"':
		s, err := strconv.Unquote(v)
		return s, err == nil
	case v[0] == '\'':
		if len(v) < 2 || v[len(v)-1] != '\'' || strings.Contains(strings.ReplaceAll(v[1:len(v)-1], "''", ""), "'") {
			return "", false
		}
		return strings.ReplaceAll(v[1:len(v)-1], "''", "'"), true
	case strings.ContainsRune("[]{}&*!|>%@`#,", rune(v[0])), strings.Contains(v, ": "), strings.Contains(v, " #"), strings.HasSuffix(v, ":"):
		return "", false
	}
	return v, true
}

// skillProblems checks a SKILL.md against the specification's field table. The specification lists
// name, description, license, compatibility, metadata and allowed-tools, and does not say that other
// fields are forbidden; its reference validator (skills-ref) does refuse them. Two fields that Claude
// Code reads are let through here, so a pass is not a pass of skills-ref. Any other field fails.
func skillProblems(folder, text string) (problems []string) {
	bad := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }
	rest, ok := strings.CutPrefix(text, "---\n")
	front, _, closed := strings.Cut(rest, "\n---\n")
	if !ok || !closed {
		return []string{"no frontmatter"}
	}
	fields := map[string]string{}
	parent := ""
	for _, line := range strings.Split(front, "\n") {
		key, value, ok := strings.Cut(line, ":")
		value = strings.TrimSpace(value)
		if strings.HasPrefix(line, "  ") && parent == "metadata" {
			if _, read := yamlScalar(value); !ok || !read {
				bad("metadata must map strings to strings: %q", line)
			}
			continue
		}
		if !ok || key != strings.TrimSpace(key) || key == "" {
			bad("cannot read %q", line)
			continue
		}
		if _, twice := fields[key]; twice {
			bad("%s is there twice", key)
		}
		parent = key
		if key == "metadata" && value == "" {
			fields[key] = ""
			continue
		}
		s, read := yamlScalar(value)
		if !read {
			bad("%s is no one-line YAML string: %s", key, value)
		}
		fields[key] = s
		switch key {
		case "name", "description", "license", "compatibility", "allowed-tools", "argument-hint":
		case "disable-model-invocation":
			if value != "true" && value != "false" {
				bad("%s must be true or false", key)
			}
		default:
			bad("%s is not a field of the specification", key)
		}
	}
	if name := fields["name"]; len(name) > 64 || !skillNamePat.MatchString(name) || name != folder {
		bad("name %q must be 1-64 of a-z, 0-9 and single inner hyphens, and be the folder's name %q", name, folder)
	}
	if n := utf8.RuneCountInString(fields["description"]); n < 1 || n > 1024 {
		bad("description has %d characters, want 1-1024", n)
	}
	if v, ok := fields["compatibility"]; ok && (v == "" || utf8.RuneCountInString(v) > 500) {
		bad("compatibility wants 1-500 characters")
	}
	return problems
}

func TestAgentSkills(t *testing.T) {
	n := 0
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel("..", p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if d.IsDir() || d.Name() != "SKILL.md" || !shouldIncludeInCleanExport(rel) {
			return nil
		}
		n++
		for _, problem := range skillProblems(path.Base(path.Dir(rel)), repoText(t, rel)) {
			t.Errorf("%s: %s", rel, problem)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("no SKILL.md found")
	}
	if p := skillProblems("a-b", "---\nname: a-b\ndescription: Does a thing.\nmetadata:\n  by: x\n---\n"); len(p) > 0 {
		t.Errorf("a good skill was refused: %v", p)
	}
	for _, front := range []string{"name: a--b\ndescription: x", "name: other\ndescription: x", "name: a-b", "name: a-b\ndescription: " + strings.Repeat("x", 1025),
		"name: a-b\ndescription: x: y", "name: a-b\ndescription: x\nversion: 1", "name: a-b\ndescription: x\ncompatibility: " + strings.Repeat("x", 501)} {
		if len(skillProblems("a-b", "---\n"+front+"\n---\n")) == 0 {
			t.Errorf("%.60q passed", front)
		}
	}
}

// --- Contributor Covenant

// The document says it is adapted from version 2.1, has the parts that matter and names a way to
// report. That the way is answered, and that the text matches the original, is not checked.
func TestContributorCovenant(t *testing.T) {
	text := repoText(t, "CODE_OF_CONDUCT.md")
	for _, want := range []string{"# Contributor Covenant Code of Conduct", "## Our Pledge", "## Our Standards",
		"## Enforcement Responsibilities", "## Scope", "## Enforcement\n", "## Attribution",
		"version 2.1", "https://www.contributor-covenant.org/version/2/1/code_of_conduct.html"} {
		if !strings.Contains(text, want) {
			t.Errorf("CODE_OF_CONDUCT.md lacks %q", want)
		}
	}
	_, after, _ := strings.Cut(text, "## Enforcement\n")
	report, _, _ := strings.Cut(after, "\n## ")
	if !regexp.MustCompile(`https://[^\s)\x60]+|[^\s@<>]+@[^\s@<>]+\.[a-z]{2,}`).MatchString(report) {
		t.Error("CODE_OF_CONDUCT.md: Enforcement names no address to report to")
	}
	if regexp.MustCompile(`(?i)\[insert|example\.(com|org)|TODO`).MatchString(text) {
		t.Error("CODE_OF_CONDUCT.md still has a placeholder")
	}
}

// --- Developer Certificate of Origin

var signedOffPat = regexp.MustCompile(`(?m)^Signed-off-by:\s+\S.+\s+<[^<>\s@]+@[^<>\s@]+>\s*$`)

// unsigned returns the commits of a range that have no Signed-off-by line, and how many it read.
// Merge commits count like any other.
func unsigned(folder, commits string) (missing []string, n int, err error) {
	if base, head, ok := strings.Cut(commits, ".."); ok && strings.Trim(base, "0") == "" {
		commits = head + "^!" // a new branch has nothing before it
	}
	out, err := git(folder, "log", "--format=%h%x00%B%x01", commits, "--")
	if err != nil {
		return nil, 0, err
	}
	for _, record := range strings.Split(out, "\x01") {
		sha, message, ok := strings.Cut(strings.TrimSpace(record), "\x00")
		if !ok {
			continue
		}
		n++
		if !signedOffPat.MatchString(strings.ReplaceAll(message, "\r\n", "\n")) {
			missing = append(missing, sha)
		}
	}
	return missing, n, nil
}

// ARCADERY_DCO_RANGE is base..head: a pull request's commits, or those a push brought to main.
func TestDeveloperCertificateOfOrigin(t *testing.T) {
	commits := os.Getenv("ARCADERY_DCO_RANGE")
	if commits == "" {
		t.Skip("ARCADERY_DCO_RANGE names no commits")
	}
	missing, n, err := unsigned("..", commits)
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatalf("%s holds no commit", commits)
	}
	for _, sha := range missing {
		t.Errorf("commit %s has no \"Signed-off-by: Name <email>\" line (git commit -s)", sha)
	}
	t.Logf("read %d commit(s)", n)
}

func TestSignOffIsRead(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		out, err := git(dir, append([]string{"-c", "user.name=A", "-c", "user.email=a@localhost", "-c", "commit.gpgsign=false"}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	commit := func(message string) string {
		run("commit", "-q", "--allow-empty", "-m", message)
		return run("rev-parse", "HEAD")
	}
	run("init", "-q")
	base := commit("start")
	squash := commit("Title (#1)\n\n* one\n\nSigned-off-by: A B <a@b.test>\n\n* two\n\nSigned-off-by: A B <a@b.test>")
	if missing, n, err := unsigned(dir, base+".."+squash); err != nil || n != 1 || len(missing) != 0 {
		t.Errorf("a squash merge keeping its trailers: %v %d %v", missing, n, err)
	}
	head := commit("Merge pull request #2")
	if missing, n, err := unsigned(dir, base+".."+head); err != nil || n != 2 || len(missing) != 1 {
		t.Errorf("an unsigned merge message: %v %d %v", missing, n, err)
	}
	if _, n, err := unsigned(dir, strings.Repeat("0", 40)+".."+head); err != nil || n != 1 {
		t.Errorf("a new branch: %d %v", n, err)
	}
}
