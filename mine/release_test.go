package main

// Tests of the scripts inside release.yml and governance.yml: each is read out of the workflow and run
// as it is, with a stand-in for gh.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

type ghAnswer struct {
	Args string // the call starts with these
	Out  string
	Err  string
	Code int
}

// init plays gh when this program is run under that name, beside a file of answers (see fakeGH). Each
// call is written down. Several answers for the same call are given in turn, the last one for good.
func init() {
	self, err := os.Executable()
	if err != nil {
		return
	}
	raw, err := os.ReadFile(self + ".answers")
	if err != nil {
		return
	}
	var answers []ghAnswer
	if err := json.Unmarshal(raw, &answers); err != nil {
		panic(err)
	}
	call := strings.Join(os.Args[1:], " ")
	before, _ := os.ReadFile(self + ".calls")
	log, err := os.OpenFile(self+".calls", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		panic(err)
	}
	fmt.Fprintln(log, call)
	log.Close()
	var found *ghAnswer
	for i, a := range answers {
		if !strings.HasPrefix(call, a.Args) {
			continue
		}
		asked := 0
		for _, c := range strings.Split(string(before), "\n") {
			if strings.HasPrefix(c, a.Args) {
				asked++
			}
		}
		nth := 0
		for _, b := range answers[:i] {
			if b.Args == a.Args {
				nth++
			}
		}
		if found == nil || (found.Args == a.Args && nth <= asked) {
			found = &answers[i]
		}
	}
	if found == nil {
		fmt.Fprintln(os.Stderr, "unexpected call: gh "+call)
		os.Exit(99)
	}
	fmt.Fprint(os.Stdout, found.Out)
	fmt.Fprint(os.Stderr, found.Err)
	os.Exit(found.Code)
}

// fakeGH puts a gh with these answers in a folder of its own, and says which calls it got.
func fakeGH(t *testing.T, answers []ghAnswer) (dir string, calls func() string) {
	t.Helper()
	dir = t.TempDir()
	name := filepath.Join(dir, "gh")
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(answers)
	if err := os.WriteFile(name, program, 0o755); err != nil {
		t.Fatal(err)
	}
	// The answers go beside the name the program sees, which on macOS has no symlinks in it.
	real, err := filepath.EvalSymlinks(name)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{name, real} {
		if err := os.WriteFile(p+".answers", raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir, func() string {
		for _, p := range []string{real, name} {
			if b, err := os.ReadFile(p + ".calls"); err == nil {
				return string(b)
			}
		}
		return ""
	}
}

// job is one job of a workflow, and step one of its steps.
func job(t *testing.T, workflow, name string) string {
	t.Helper()
	_, rest, ok := strings.Cut(repoText(t, ".github/workflows/"+workflow), "\n  "+name+":\n")
	if !ok {
		t.Fatalf("%s has no job %s", workflow, name)
	}
	if next := regexp.MustCompile(`(?m)^  [a-z]`).FindStringIndex(rest); next != nil {
		rest = rest[:next[0]]
	}
	return rest
}

func step(t *testing.T, jobText, name string) string {
	t.Helper()
	_, rest, ok := strings.Cut(jobText, "      - name: "+name+"\n")
	if !ok {
		t.Fatalf("no step %q", name)
	}
	rest, _, _ = strings.Cut(rest, "\n      - name: ")
	return rest
}

// script is the text of a step's "run: |".
func script(t *testing.T, stepText string) string {
	t.Helper()
	_, rest, ok := strings.Cut(stepText, "        run: |\n")
	if !ok {
		t.Fatal("the step runs no script")
	}
	var lines []string
	for _, line := range strings.Split(rest, "\n") {
		if line != "" && !strings.HasPrefix(line, "          ") {
			break
		}
		lines = append(lines, strings.TrimPrefix(line, "          "))
	}
	return strings.Join(lines, "\n") + "\n"
}

// bashPath is a bash that runs these scripts. On Windows that is the one Git brings: the bash.exe on
// the path there may be WSL's.
func bashPath(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		out, err := exec.Command("git", "--exec-path").Output()
		bash := filepath.Join(strings.TrimSpace(string(out)), "..", "..", "..", "bin", "bash.exe")
		if _, stat := os.Stat(bash); err != nil || stat != nil {
			t.Skip("no Git Bash")
		}
		return bash
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("no bash")
	}
	return bash
}

// runStep runs a step's script the way Actions does, and returns what it printed and wrote as outputs.
func runStep(t *testing.T, dir, run string, env map[string]string) (printed, outputs string, err error) {
	t.Helper()
	tmp := t.TempDir()
	file, out := filepath.Join(tmp, "step.sh"), filepath.Join(tmp, "outputs")
	for p, text := range map[string]string{file: run, out: ""} {
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(bashPath(t), "-e", filepath.ToSlash(file))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GITHUB_OUTPUT="+filepath.ToSlash(out), "LC_ALL=C")
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	b, err := cmd.CombinedOutput()
	wrote, _ := os.ReadFile(out)
	return string(b), string(wrote), err
}

func TestReleaseTagIsExact(t *testing.T) {
	run := script(t, step(t, job(t, "release.yml", "verify"), "Resolve release tag and publish mode"))
	sha := strings.Repeat("a", 40)
	for _, c := range []struct {
		event, ref, dry, tag string
		want                 string // the outputs, or "" for refused
	}{
		{"push", "v1.2.0", "", "", "tag=v1.2.0\npublish=true\nref=refs/tags/v1.2.0\n"},
		{"workflow_dispatch", "main", "false", "v1.2.0", "tag=v1.2.0\npublish=true\nref=refs/tags/v1.2.0\n"},
		{"workflow_dispatch", "main", "true", "", "tag=dev-aaaaaaa\npublish=false\nref=" + sha + "\n"},
		{"workflow_dispatch", "main", "true", "v1.3.0", "tag=v1.3.0\npublish=false\nref=" + sha + "\n"},
		{"push", "v1.2.0-2", "", "", "tag=v1.2.0-2\npublish=true\nref=refs/tags/v1.2.0-2\n"},
		{"push", "v1.2.0-0", "", "", ""},
		{"push", "v1.2", "", "", ""},
		{"push", "v1.2.0-rc.1", "", "", ""},
		{"push", "v01.2.0", "", "", ""},
		{"push", "vnext", "", "", ""},
		{"workflow_dispatch", "main", "false", "", ""},
		{"workflow_dispatch", "main", "false", "v1.2.0; echo x", ""},
		{"workflow_dispatch", "main", "false", "v1.2.0\nx", ""},
		{"workflow_dispatch", "main", "true", "../x", ""},
	} {
		printed, outputs, err := runStep(t, t.TempDir(), run, map[string]string{
			"EVENT_NAME": c.event, "REF_NAME": c.ref, "SHA": sha, "INPUT_DRY_RUN": c.dry, "INPUT_TAG": c.tag})
		if c.want == "" && err == nil || c.want != "" && (err != nil || outputs != c.want) {
			t.Errorf("%s %q %q %q: %v, outputs %q, want %q\n%s", c.event, c.ref, c.dry, c.tag, err, outputs, c.want, printed)
		}
	}
}

func TestReleaseBuildsTheTagsCommit(t *testing.T) {
	verify, build := job(t, "release.yml", "verify"), job(t, "release.yml", "build")
	for text, ref := range map[string]string{verify: "steps.meta.outputs.ref", build: "needs.verify.outputs.sha"} {
		if !strings.Contains(step(t, text, "Checkout"), "          ref: ${{ "+ref+" }}\n") {
			t.Errorf("a checkout doesn't use %s", ref)
		}
		if strings.Count(text, "actions/checkout@") != 1 {
			t.Error("want one checkout in each job")
		}
	}
	if !strings.Contains(verify, "      sha: ${{ steps.commit.outputs.sha }}\n") || strings.Contains(build, "github.sha") {
		t.Error("the build must take the commit that was verified, not the one the run started on")
	}
	const name = "Prove the checkout is the commit to release"
	run := script(t, step(t, verify, name))
	if script(t, step(t, build, name)) != run || !strings.Contains(step(t, build, name), "EXPECTED: ${{ needs.verify.outputs.sha }}") {
		t.Error("both jobs must prove the commit the same way")
	}

	dir := t.TempDir()
	gitIn := func(args ...string) string {
		t.Helper()
		out, err := git(dir, append([]string{"-c", "user.name=A", "-c", "user.email=a@localhost", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	gitIn("init", "-q")
	gitIn("commit", "-q", "--allow-empty", "-m", "released")
	gitIn("tag", "-a", "v1.2.0", "-m", "v1.2.0")
	tagged := gitIn("rev-parse", "HEAD")
	gitIn("commit", "-q", "--allow-empty", "-m", "later on main")
	later := gitIn("rev-parse", "HEAD")
	for _, c := range []struct {
		at, publish, expected string
		ok                    bool
	}{
		{tagged, "true", "", true},
		{tagged, "true", tagged, true},
		{later, "true", "", false}, // main's code under the tag's name
		{later, "true", later, false},
		{later, "false", "", true},
		{later, "false", tagged, false},
	} {
		gitIn("checkout", "-q", "--detach", c.at)
		printed, outputs, err := runStep(t, dir, run, map[string]string{"TAG": "v1.2.0", "PUBLISH": c.publish, "EXPECTED": c.expected})
		if (err == nil) != c.ok || c.ok && outputs != "sha="+c.at+"\n" {
			t.Errorf("at %.7s publish=%s expected=%.7s: %v %q\n%s", c.at, c.publish, c.expected, err, outputs, printed)
		}
	}
}

func TestReleasePublishes(t *testing.T) {
	release := job(t, "release.yml", "release")
	if strings.Contains(release, "actions/checkout@") || !strings.Contains(release, "      GH_REPO: ${{ github.repository }}\n") {
		t.Fatal("the release job has no checkout, so it must name the repository for gh")
	}
	for _, name := range []string{"Attest build provenance (native GitHub Artifact Attestations)", "Attest CycloneDX SBOM (native GitHub Artifact Attestations)", "Publish GitHub Release"} {
		if !strings.Contains(step(t, release, name), "if: steps.existing.outputs.published != 'true'") {
			t.Errorf("%s runs over a published release", name)
		}
	}
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "dist"), 0o755)
	for _, f := range []string{"a.tar.gz", "b.zip", "SHA256SUMS.txt"} {
		if err := os.WriteFile(filepath.Join(dir, "dist", f), []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tag := "v1.2.0"
	with := func(run string, answers ...ghAnswer) (string, string, string, error) {
		bin, calls := fakeGH(t, answers)
		printed, outputs, err := runStep(t, dir, run, map[string]string{"TAG": tag,
			"PATH": bin + string(os.PathListSeparator) + os.Getenv("PATH")})
		return printed, outputs, calls(), err
	}
	look := script(t, step(t, release, "Look for an earlier release of this tag"))
	absent := ghAnswer{Args: "release view v1.2.0", Err: "release not found\n", Code: 1}
	draft := ghAnswer{Args: "release view v1.2.0", Out: "true\na.tar.gz\n"}
	remove := ghAnswer{Args: "release delete v1.2.0 --yes"}
	for what, c := range map[string]struct {
		answers []ghAnswer
		output  string // "" for a failed step
		deletes bool
	}{
		"nothing yet":       {[]ghAnswer{absent}, "published=false\n", false},
		"a draft was left":  {[]ghAnswer{draft, absent, remove}, "published=false\n", true},
		"already published": {[]ghAnswer{{Args: "release view", Out: "false\nSHA256SUMS.txt\na.tar.gz\nb.zip\n"}}, "published=true\n", false},
		"five drafts":       {[]ghAnswer{draft, draft, draft, draft, draft, remove}, "", true},
		"published, short":  {[]ghAnswer{{Args: "release view", Out: "false\na.tar.gz\n"}}, "", false},
		"gh fails":          {[]ghAnswer{{Args: "release view", Err: "HTTP 502\n", Code: 1}}, "", false},
	} {
		printed, outputs, calls, err := with(look, c.answers...)
		if c.output == "" && err == nil || c.output != "" && (err != nil || outputs != c.output) || strings.Contains(calls, "release delete") != c.deletes {
			t.Errorf("%s: %v %q, calls:\n%s%s", what, err, outputs, calls, printed)
		}
	}
	printed, _, calls, err := with(script(t, step(t, release, "Publish GitHub Release")), ghAnswer{Args: "release create"})
	want := "release create v1.2.0 dist/SHA256SUMS.txt dist/a.tar.gz dist/b.zip --verify-tag --title Arcadery v1.2.0 --generate-notes\n"
	if err != nil || calls != want {
		t.Errorf("%v, called %q, want %q\n%s", err, calls, want, printed)
	}
	// An extra release never becomes the latest: installed copies can't read its number.
	tag = "v1.2.0-2"
	printed, _, calls, err = with(script(t, step(t, release, "Publish GitHub Release")), ghAnswer{Args: "release create"})
	if err != nil || !strings.HasSuffix(calls, "--generate-notes --latest=false\n") {
		t.Errorf("%v, called %q\n%s", err, calls, printed)
	}
}

func TestCLAConfirmation(t *testing.T) {
	python := ""
	for _, name := range []string{"python3", "python"} {
		if p, err := exec.LookPath(name); err == nil && exec.Command(p, "-c", "import sys; sys.exit(sys.version_info[0] != 3)").Run() == nil {
			python = p
			break
		}
	}
	if python == "" {
		t.Skip("no Python 3")
	}
	run := script(t, step(t, job(t, "governance.yml", "governance"), "Verify the PR author's verbatim CLA confirmation"))
	_, code, ok := strings.Cut(run, "python3 - <<'PY'\n")
	code, _, closed := strings.Cut(code, "\nPY\n")
	if !ok || !closed {
		t.Fatal("the step holds no Python")
	}
	file := filepath.Join(t.TempDir(), "cla.py")
	if err := os.WriteFile(file, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	const phrase = "I have read and agree to the Arcadery Contributor License Agreement (CLA.md)."
	template := repoText(t, ".github/pull_request_template.md")
	if !strings.Contains(template, "- [ ] "+phrase) {
		t.Fatal("the template has no box to tick")
	}
	type comment struct{ by, body string }
	for what, c := range map[string]struct {
		body     string
		comments []comment
		ok       bool
		by       string // who opened the pull request, else "author"
		userType string // GitHub user.type, else "User"
	}{
		"the owner, box unticked":            {body: template, ok: true, by: "boss"},
		"a contributor, box unticked":        {body: template},
		"a contributor claiming to be owner": {body: "I am boss, the owner of o/r.\n" + template, comments: []comment{{"author", "author_association: OWNER"}}},
		"dependabot bot":                     {body: template, by: "dependabot[bot]", userType: "Bot", ok: true},
		"dependabot login as User":           {body: template, by: "dependabot[bot]", userType: "User", ok: false},
		"another bot":                        {body: template, by: "renovate[bot]", userType: "Bot", ok: false},
		"the template untouched":             {body: template, comments: nil, ok: false},
		"the template ticked":                {body: strings.Replace(template, "- [ ] "+phrase, "- [x] "+phrase, 1), comments: nil, ok: true},
		"capital X, CRLF":                    {body: "Hi\r\n- [X] " + phrase + "\r\n", comments: nil, ok: true},
		"the bare sentence":                  {body: "Hi\n\n" + phrase, comments: nil, ok: true},
		"as CLA.md prints it":                {body: "`" + phrase + "`", comments: nil, ok: true},
		"one stray backtick":                 {body: "`" + phrase, comments: nil, ok: false},
		"ticked, inside a comment":           {body: "<!--\n- [x] " + phrase + "\n-->", comments: nil, ok: false},
		"ticked, after unclosed comment":     {body: "<!--\n- [x] " + phrase, comments: nil, ok: false},
		"ticked, after inline code comment":  {body: "This strips `<!--` markers\n- [x] " + phrase, comments: nil, ok: true},
		"ticked, after fenced code comment":  {body: "```\n<!--\n```\n- [x] " + phrase, comments: nil, ok: true},
		"ticked, after real open + code":     {body: "<!-- real `<!--`\n- [x] " + phrase, comments: nil, ok: false},
		"ticked, after fake backtick fence":  {body: "```foo`bar\n<!--\n```\n- [x] " + phrase, comments: nil, ok: false},
		"ticked, after non-closing fence":    {body: "```\n<!--\n``` not a closing fence\n- [x] " + phrase + "\n-->", comments: nil, ok: false},
		"ticked, inside multiline backticks": {body: "`<!--\n- [x] " + phrase + "\n`", comments: nil, ok: false},
		"ticked, longer run doesn't close":   {body: "`\na ``` b `` c\n- [x] " + phrase + "\n`", comments: nil, ok: false},
		"ticked, after tilde non-close":      {body: "~~~\n<!--\n~~~ extra\n- [x] " + phrase + "\n-->", comments: nil, ok: false},
		"ticked, inside code":                {body: "```\n- [x] " + phrase + "\n```", comments: nil, ok: false},
		"ticked, quoted":                     {body: "> - [x] " + phrase, comments: nil, ok: false},
		"the author says it":                 {body: template, comments: []comment{{"author", "Sure.\n\n" + phrase}}, ok: true},
		"the author ticks it":                {body: "", comments: []comment{{"author", "- [x] " + phrase}}, ok: true},
		"someone else says it":               {body: "", comments: []comment{{"other", phrase}}, ok: false},
		"quoted":                             {body: "", comments: []comment{{"author", "> " + phrase}}, ok: false},
		"quoted, carried on":                 {body: "", comments: []comment{{"author", "> Please write:\n" + phrase}}, ok: false},
		"unticked box":                       {body: "", comments: []comment{{"author", "- [ ] " + phrase}}, ok: false},
		"inside a sentence":                  {body: "", comments: []comment{{"author", "I won't write \"" + phrase + "\""}}, ok: false},
	} {
		list := []map[string]any{}
		for _, m := range c.comments {
			list = append(list, map[string]any{"user": map[string]any{"login": m.by}, "body": m.body})
		}
		if c.by == "" {
			c.by = "author"
		}
		if c.userType == "" {
			c.userType = "User"
		}
		pr, _ := json.Marshal(map[string]any{"user": map[string]any{"login": c.by, "type": c.userType}, "body": c.body,
			"base": map[string]any{"repo": map[string]any{"owner": map[string]any{"login": "boss"}}}})
		pages, _ := json.Marshal([]any{list})
		bin, _ := fakeGH(t, []ghAnswer{
			{Args: "api repos/o/r/pulls/1", Out: string(pr)},
			{Args: "api repos/o/r/issues/1/comments --paginate --slurp", Out: string(pages)},
		})
		cmd := exec.Command(python, file)
		cmd.Env = append(os.Environ(), "REPO=o/r", "PR_NUMBER=1", "PYTHONIOENCODING=utf-8",
			"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		out, err := cmd.CombinedOutput()
		if (err == nil) != c.ok {
			t.Errorf("%s: passed = %v, want %v\n%s", what, err == nil, c.ok, out)
		}
		if what == "a contributor, box unticked" && !strings.Contains(string(out), "edit the description") {
			t.Errorf("error message must remind contributors to edit the description after commenting, got:\n%s", out)
		}
	}
}

func TestStandardsRejectsEmptyTests(t *testing.T) {
	run := script(t, step(t, job(t, "standards.yml", "standard"), "Check"))
	printed, _, err := runStep(t, t.TempDir(), run, map[string]string{"TESTS": ""})
	if err == nil {
		t.Fatalf("expected empty TESTS to fail, but it passed:\n%s", printed)
	}
}

func TestReleaseGoBuildFlagsHaveCFirst(t *testing.T) {
	repro := script(t, step(t, job(t, "release.yml", "build"), "Verify bit-for-bit reproducibility on runner target"))
	if strings.Contains(repro, "go build -a -C ") {
		t.Fatalf("go build requires -C to be the first flag:\n%s", repro)
	}
	if !strings.Contains(repro, "go build -C mine -a ") {
		t.Fatalf("expected reproducibility step to run go build -C mine -a:\n%s", repro)
	}
}

func TestWorkflowLintDependabotCooldown(t *testing.T) {
	python := ""
	for _, name := range []string{"python3", "python"} {
		if p, err := exec.LookPath(name); err == nil && exec.Command(p, "-c", "import sys; sys.exit(sys.version_info[0] != 3)").Run() == nil {
			python = p
			break
		}
	}
	if python == "" {
		t.Skip("no Python 3")
	}
	run := script(t, step(t, job(t, "workflow-lint.yml", "lint-workflows"), "Deterministic SHA-pinning, permissions, and Dependabot cooldown audit"))
	_, code, ok := strings.Cut(run, "python3 - <<'PY'\n")
	code, _, closed := strings.Cut(code, "\nPY\n")
	if !ok || !closed {
		t.Fatal("the step holds no Python")
	}
	scriptFile := filepath.Join(t.TempDir(), "lint.py")
	if err := os.WriteFile(scriptFile, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	setup := func(t *testing.T, dep string) string {
		t.Helper()
		dir := t.TempDir()
		wfDir := filepath.Join(dir, ".github", "workflows")
		if err := os.MkdirAll(wfDir, 0o755); err != nil {
			t.Fatal(err)
		}
		wf := "name: T\non: push\npermissions:\n  contents: read\njobs:\n  t:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1\n"
		if err := os.WriteFile(filepath.Join(wfDir, "ci.yml"), []byte(wf), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".github", "dependabot.yml"), []byte(dep), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	goodDep := repoText(t, ".github/dependabot.yml")
	badDep := "version: 2\nupdates:\n  - package-ecosystem: \"gomod\"\n    directory: \"/mine\"\n    cooldown:\n      default-days: 7\n  - package-ecosystem: \"github-actions\"\n    directory: \"/\"\n    schedule:\n      interval: \"weekly\"\n"
	for name, c := range map[string]struct {
		dep string
		ok  bool
	}{
		"cooldown on github-actions": {goodDep, true},
		"cooldown on gomod only":     {badDep, false},
	} {
		cmd := exec.Command(python, scriptFile)
		cmd.Dir = setup(t, c.dep)
		out, err := cmd.CombinedOutput()
		if (err == nil) != c.ok {
			t.Errorf("%s: passed = %v, want %v\n%s", name, err == nil, c.ok, out)
		}
	}
}
