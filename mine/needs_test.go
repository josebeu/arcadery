package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const linked = `{"current": "1.0.0", "versions": [
  {"version": "1.0.0", "status": "current", "specs": [{"id": "A-1", "status": "complete"}]},
  {"version": "1.1.0", "status": "planned", "ready": true, "specs": [{"id": "A-2", "status": "pending", "after": ["A-1"], "touches": ["src/api"]}]},
  {"version": "1.2.0", "status": "planned", "ready": true, "specs": [{"id": "A-3", "status": "pending", "after": ["A-2"], "touches": ["src/ui"]}]},
  {"version": "1.3.0", "status": "planned", "specs": [{"id": "A-4", "status": "pending", "touches": ["src/api/login.go"]}]},
  {"version": "1.4.0", "status": "proposed", "specs": [{"id": "A-5", "status": "pending", "after": ["A-3"], "touches": ["docs"]}]},
  {"version": "1.5.0", "status": "proposed", "specs": [{"id": "A-6", "status": "draft"}]}
]}`

func TestNeeds(t *testing.T) {
	r := load(t, linked)
	if p := problems(r); len(p) > 0 {
		t.Fatal(p)
	}
	if _, err := stage(r, "1.2.0", "build", "", "", false, time.Now(), nil); err == nil || !strings.Contains(err.Error(), "1.1.0 (A-3 comes after A-2)") {
		t.Fatalf("started before what it needs: %v", err)
	}
	if _, err := stage(r, "1.1.0", "build", "", "", false, time.Now(), nil); err != nil {
		t.Fatalf("what it needs has shipped: %v", err)
	}
	got := order(r, "", noGit)
	for _, want := range []string{
		"1.1.0 \n  no spec names another version it needs\n  needed by: 1.2.0, 1.4.0\n  changes the same things as: 1.3.0 (src/api/login.go)",
		"1.2.0 \n  needs first: 1.1.0 (A-3 comes after A-2)\n  only 1.4.0 needs it: should that be one version?\n  changes nothing in common with: 1.3.0",
		"can't tell (specs without `touches`): 1.5.0",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestWrongNeeds(t *testing.T) {
	for change, want := range map[string]string{
		`"after": ["A-9"]`: "A-9, which doesn't exist",
		`"after": ["A-5"]`: "only in 1.4.0",
		`"after": ["A-2"]`: "comes after itself",
	} {
		r := load(t, strings.Replace(linked, `"after": ["A-1"]`, change, 1))
		if p := strings.Join(problems(r), "\n"); !strings.Contains(p, want) {
			t.Errorf("%s: want %q in %q", change, want, p)
		}
	}
	// A move that puts a spec before what it needs is seen too.
	r := load(t, linked)
	if _, err := move(r, "A-2", "1.3.0"); err != nil {
		t.Fatal(err)
	}
	if len(problems(r)) == 0 {
		t.Error("the move left 1.2.0 before what it needs")
	}
}

func TestJiraNeedsAndOrder(t *testing.T) {
	const jiraLinked = `{
  "kind": "jira",
  "epics": [{"key": "PAY-10", "name": "Checkout"}],
  "versions": [
    {"version": "PAY-101", "epic": "PAY-10", "name": "Tokenize", "status": "planned", "ready": true, "specs": [{"id": "PAY-101-1", "status": "pending", "touches": ["src/pay.go"]}]},
    {"version": "PAY-102", "epic": "PAY-10", "name": "3DS", "status": "planned", "ready": true, "specs": [{"id": "PAY-102-1", "status": "pending", "after": ["PAY-101-1"], "touches": ["src/3ds.go"]}]}
  ]
}`
	r := load(t, jiraLinked)
	if p := problems(r); len(p) > 0 {
		t.Fatalf("problems: %v", p)
	}
	if got := order(r, "", noGit); !strings.Contains(got, "needs first: PAY-101 (PAY-102-1 comes after PAY-101-1)") {
		t.Errorf("order missing cross-story dependency:\n%s", got)
	}
	if _, err := stage(r, "PAY-102", "build", "", "", false, time.Now(), nil); err == nil || !strings.Contains(err.Error(), "PAY-101") {
		t.Errorf("PAY-102 started before PAY-101: %v", err)
	}
}

func noGit() bool  { return false }
func hasGit() bool { return true }

// --- side by side

// laneSpec is one spec of a made-up roadmap; touches is a JSON list, "" for none.
func laneSpec(id, touches, more string) string {
	if touches != "" {
		touches = `, "touches": ` + touches
	}
	return fmt.Sprintf(`{"id": %q, "title": "t", "status": "pending", "risk": "normal"%s%s}`, id, touches, more)
}

func laneVersion(name, more string, specs ...string) string {
	return fmt.Sprintf(`{"version": %q, "name": "N", "status": "planned"%s, "specs": [%s]}`, name, more, strings.Join(specs, ", "))
}

const (
	laneReady = `, "ready": true`
	laneStage = laneReady + `, "way": "flock", "stage": {"at": "%s", "round": 1, "since": "2026-01-01T00:00:00Z"}`
)

func laneAt(step string) string { return fmt.Sprintf(laneStage, step) }

// laneMap is a roadmap with 1.0.0 current and these versions; top goes before them.
func laneMap(top string, versions ...string) string {
	return `{"current": "1.0.0", ` + top + `"versions": [{"version": "1.0.0", "status": "current", "specs": []}, ` + strings.Join(versions, ", ") + "]}"
}

// newLanes is a project with a shepherd, and its own repository, whose roadmap is text.
func newLanes(t *testing.T, text string) *wayStand {
	t.Helper()
	s := newWay(t)
	gitIn(t, s.dir, "init", "-q", "-b", "main")
	writeFile(t, filepath.Join(s.dir, "README.md"), "toy\n")
	gitIn(t, s.dir, "add", "README.md")
	gitIn(t, s.dir, "commit", "-q", "-m", "first")
	s.sets(text)
	return s
}

func (s *wayStand) sets(text string) { writeFile(s.t, filepath.Join(s.dir, "roadmap.json"), text) }

func (s *wayStand) starts(version string, way string) error {
	return s.run("stage", version, "build", "--way", way)
}

func (s *wayStand) stageOf(name string) string {
	s.t.Helper()
	v, err := version(readRoadmap(s.t, s.dir), name)
	if err != nil {
		s.t.Fatal(err)
	}
	return stageOnly(v)
}

// otherProcess is a living process that isn't this one.
func otherProcess(t *testing.T) int {
	t.Helper()
	other := helperSleepCmd(t)
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Process.Kill(); other.Wait() })
	return other.Process.Pid
}

// otherRunner is a living runner of another process that has a version of the folder.
func otherRunner(t *testing.T, folder, version string) *run {
	t.Helper()
	pid := otherProcess(t)
	r := &run{Folder: folder, Version: version, State: "running", Pid: pid, Began: beganAt(pid)}
	if err := r.save(); err != nil {
		t.Fatal(err)
	}
	return r
}

// spellings are other ways to write one folder that this system takes for the same.
func spellings(t *testing.T, folder string) []string {
	t.Helper()
	all := []string{folder + string(filepath.Separator), folder + string(filepath.Separator) + "."}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		all = append(all, strings.ToUpper(folder))
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(folder, link); err == nil {
		all = append(all, link)
	}
	return all
}

func kindsOf(why []whyNot) []string {
	out := []string{}
	for _, w := range why {
		out = append(out, w.Kind)
	}
	return out
}

func TestPathsMeet(t *testing.T) {
	for _, c := range []struct{ a, b, at string }{
		{"docs", "docs/x.md", "docs/x.md"},
		{"Docs/", "docs/x.md", "Docs/x.md"},
		{"docs/x.md", "DOCS", "docs/x.md"},
		{"./Mine/a.go", "mine\\a.go", "Mine/a.go"},
		{"mine/a.go/", "mine/a.go", "mine/a.go"},
		{"docs", "docs2/x.md", ""},
		{"docs/ação.md", "docs/AÇÃO.md", "docs/ação.md"},
	} {
		if at, ok := meet(c.a, c.b); at != c.at || ok != (c.at != "") {
			t.Errorf("%q and %q meet at %q, %v; want %q", c.a, c.b, at, ok, c.at)
		}
	}
	long := oneLine("a\x1b[31m\nb\u202e ã\xff" + strings.Repeat("x", 300))
	if !strings.HasPrefix(long, `a\x1b[31m\nb\u202e ã\xff`) || len([]rune(long)) != 200 {
		t.Errorf("not one clean line of 200: %q", long)
	}
	if got := oneLine(strings.Repeat("é", 200)); got != strings.Repeat("é", 200) {
		t.Errorf("200 characters were cut: %q", got)
	}
	var many []string
	for i := range 14 {
		many = append(many, fmt.Sprint(i))
	}
	if got := shortList(many); got != "0, 1, 2, 3, 4, 5, 6, 7, 8, 9 and 4 more" {
		t.Errorf("list: %q", got)
	}
}

// Proofs 1 and 2: what both change, and what the project shares.
func TestAStartThatClashesIsRefused(t *testing.T) {
	text := func(top, mine string) string {
		return laneMap(top, laneVersion("1.1.0", laneAt("build"), laneSpec("A-1", `["a.go", "docs/"]`, "")),
			laneVersion("1.2.0", laneReady, laneSpec("A-2", mine, "")))
	}
	for _, way := range []string{"solo", "flock"} {
		s := newLanes(t, text("", `["A.go", "docs/x.md"]`))
		s.refuses("1.2.0 can't start yet: 1.1.0 is being built and changes A.go, docs/x.md too", "stage", "1.2.0", "build", "--way", way)
		s.sets(text(`"shared_files": ["docs/x.md", "a.go"], `, `["A.go", "docs/x.md"]`))
		if err := s.starts("1.2.0", way); err != nil {
			t.Errorf("%s: what is shared is no clash: %v", way, err)
		}
	}
	s := newLanes(t, text(`"shared_files": ["docs/x.md"], `, `["docs"]`))
	s.refuses("changes docs too", "stage", "1.2.0", "build", "--way", "flock")
}

// Proof 3: complete isn't merged; in retro it is.
func TestACompleteSpecCountsUntilRetro(t *testing.T) {
	done := strings.Replace(laneSpec("A-1", `["a.go"]`, ""), "pending", "complete", 1)
	next := laneVersion("1.2.0", laneReady, laneSpec("A-2", `["a.go"]`, ""))
	s := newLanes(t, laneMap("", laneVersion("1.1.0", laneAt("live"), done), next))
	s.refuses("1.1.0 is being proven live and changes a.go too", "stage", "1.2.0", "build", "--way", "flock")
	gitIn(t, s.dir, "tag", "v1.1.0")
	s.must("stage", "1.1.0", "retro")
	if err := s.starts("1.2.0", "flock"); err != nil {
		t.Errorf("1.1.0 is in retro: %v", err)
	}
}

// Proofs 4 and 13: every other reason, in both ways of building by hand.
func TestEachReasonNotToStart(t *testing.T) {
	type try struct{ one, two, kind, say string }
	high := func(spec string) string { return strings.Replace(spec, "normal", "high", 1) }
	tries := map[string]try{
		"no touches there": {laneSpec("A-1", "", ""), laneSpec("A-2", `["b"]`, ""), "unknown", "A-1 doesn't say what it touches"},
		"no touches here":  {laneSpec("A-1", `["a"]`, ""), laneSpec("A-2", "", ""), "unknown", "A-2 doesn't say what it touches"},
		"high risk there":  {high(laneSpec("A-1", `["a"]`, "")), laneSpec("A-2", `["b"]`, ""), "risk", "A-1 in 1.1.0 is high risk"},
		"high risk here":   {laneSpec("A-1", `["a"]`, ""), high(laneSpec("A-2", `["b"]`, "")), "risk", "A-2 in 1.2.0 is high risk"},
		"a database there": {laneSpec("A-1", `["a", "database"]`, ""), laneSpec("A-2", `["b"]`, ""), "risk", "A-1 in 1.1.0 changes the database"},
		"a database here":  {laneSpec("A-1", `["a"]`, ""), laneSpec("A-2", `["b", "Database"]`, ""), "risk", "A-2 in 1.2.0 changes the database"},
	}
	for _, odd := range []string{".", "./", "mine/.", "mine/./way.go", "mine/../mine/way.go", "mine//way.go", "/mine/way.go", "C:/mine/way.go", "~/way.go", "mine/*", "/"} {
		tries["there "+odd] = try{laneSpec("A-1", fmt.Sprintf(`["a", %q]`, odd), ""), laneSpec("A-2", `["b"]`, ""), "unknown", "A-1 touches \"" + odd + "\""}
		tries["here "+odd] = try{laneSpec("A-1", `["a"]`, ""), laneSpec("A-2", fmt.Sprintf(`["b", %q]`, odd), ""), "unknown", "A-2 touches \"" + odd + "\""}
	}
	s := newLanes(t, going)
	for what, c := range tries {
		s.sets(laneMap("", laneVersion("1.1.0", laneAt("test"), c.one), laneVersion("1.2.0", laneReady, c.two)))
		r := readRoadmap(t, s.dir)
		v, _ := version(r, "1.2.0")
		if got := kindsOf(mayStart(r, v, "", hasGit)); !slices.Equal(got, []string{c.kind}) {
			t.Errorf("%s: %v, want %s", what, got, c.kind)
		}
		for _, way := range []string{"solo", "flock"} {
			s.refuses(c.say, "stage", "1.2.0", "build", "--way", way)
		}
	}
	// Two run already.
	s.sets(laneMap("", laneVersion("1.1.0", laneAt("build"), laneSpec("A-1", `["a"]`, "")),
		laneVersion("1.2.0", laneAt("ship"), laneSpec("A-2", `["b"]`, "")), laneVersion("1.3.0", laneReady, laneSpec("A-3", `["c"]`, ""))))
	s.refuses("2 versions already run: 1.1.0, 1.2.0", "stage", "1.3.0", "build", "--way", "solo")
	s.refuses("2 versions already run: 1.1.0, 1.2.0", "stage", "1.3.0", "build", "--way", "flock")
	// Not ready.
	s.sets(laneMap("", laneVersion("1.1.0", "", laneSpec("A-1", `["a"]`, ""))))
	s.refuses("it isn't ready", "stage", "1.1.0", "build", "--way", "flock")
}

func TestWithoutGitOnlyOneRuns(t *testing.T) {
	s := newWay(t)
	s.sets(laneMap("", laneVersion("1.1.0", laneReady, laneSpec("A-1", `["a"]`, "")), laneVersion("1.2.0", laneReady, laneSpec("A-2", `["b"]`, ""))))
	if err := s.starts("1.1.0", "flock"); err != nil {
		t.Fatalf("nothing else runs: %v", err)
	}
	s.refuses("without a git repository", "stage", "1.2.0", "build", "--way", "flock")
	r := readRoadmap(t, s.dir)
	v, _ := version(r, "1.2.0")
	if got := kindsOf(mayStart(r, v, "", noGit)); !slices.Equal(got, []string{"no-git"}) {
		t.Errorf("kinds %v", got)
	}
}

// Proofs 4 and 12: a runner that has claimed a version and written no stage, whatever the folder is called.
func TestAClaimedVersionCounts(t *testing.T) {
	text := laneMap("", laneVersion("1.1.0", laneReady, laneSpec("A-1", `["a"]`, "")), laneVersion("1.2.0", laneReady, laneSpec("A-2", `["b"]`, "")))
	s := newLanes(t, text)
	otherRunner(t, s.dir, "1.1.0")
	t.Chdir(s.dir)
	for _, folder := range append(spellings(t, s.dir), ".") {
		for _, way := range []string{"solo", "flock"} {
			err := roadmap([]string{"stage", "1.2.0", "build", "--way", way, "--folder", folder})
			if err == nil || !strings.Contains(err.Error(), "Barrage is carrying 1.1.0") {
				t.Errorf("%s, %s: %v", folder, way, err)
			}
			err = roadmap([]string{"stage", "1.1.0", "build", "--way", way, "--folder", folder})
			if err == nil || !strings.Contains(err.Error(), "the runner is carrying 1.1.0") {
				t.Errorf("%s: stage of the claimed one: %v", folder, err)
			}
		}
		err := roadmap(append(workedArgs(adaID, "build-spec", "--harness", claude), "--folder", folder))
		if err == nil || !strings.Contains(err.Error(), "1.1.0") {
			t.Errorf("%s: worked on the claimed one: %v", folder, err)
		}
	}
	if got := readFile(t, filepath.Join(s.dir, "roadmap.json")); got != text {
		t.Error("the roadmap was written")
	}
	// The same while the claimed one has a step, so that only the runner stands in the way.
	s.sets(laneMap("", laneVersion("1.1.0", laneAt("build"), laneSpec("A-1", `["a"]`, ""))))
	for _, folder := range spellings(t, s.dir) {
		s.talk("builder", "claude-sonnet-5-5", soon(), "build", "BUILT "+okCommit)
		err := roadmap(append(workedArgs("builder", "build-spec", "--harness", claude), "--folder", folder))
		if err == nil || !strings.Contains(err.Error(), "the runner is carrying 1.1.0") {
			t.Errorf("%s: worked beside its runner: %v", folder, err)
		}
	}
}

// Proof 5: a start and order --json give the same reasons, all of them.
func TestEveryReasonIsGiven(t *testing.T) {
	s := newLanes(t, laneMap("", laneVersion("1.1.0", laneAt("build"), laneSpec("A-1", `["a"]`, "")),
		laneVersion("1.2.0", "", laneSpec("A-2", `["a"]`, `, "after": ["A-1"]`))))
	err := s.starts("1.2.0", "flock")
	if err == nil {
		t.Fatal("it started")
	}
	r := readRoadmap(t, s.dir)
	v, _ := version(r, "1.2.0")
	why := mayStart(r, v, "", hasGit)
	if got := kindsOf(why); !slices.Equal(got, []string{"not-ready", "needs", "clash"}) {
		t.Fatalf("kinds %v", got)
	}
	said := prints(t, func() error { return s.run("order", "--json") })
	for _, w := range why {
		if !strings.Contains(err.Error(), w.Text) || !strings.Contains(said, w.Text) {
			t.Errorf("%q isn't in both:\n%v\n%s", w.Text, err, said)
		}
	}
}

func prints(t *testing.T, do func() error) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "said")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stdout
	os.Stdout = f
	err = do()
	os.Stdout = was
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	return readFile(t, path)
}

// atOnce runs both together and says how each ended.
func atOnce(a, b func() error) (one, two error) {
	var wg sync.WaitGroup
	wg.Add(2)
	gate := make(chan struct{})
	go func() { defer wg.Done(); <-gate; one = a() }()
	go func() { defer wg.Done(); <-gate; two = b() }()
	close(gate)
	wg.Wait()
	return one, two
}

func (s *wayStand) startIn(version, folder string) func() error {
	return func() error {
		return roadmap([]string{"stage", version, "build", "--way", "flock", "--folder", folder})
	}
}

// Proof 6, by hand: two starts at the same moment.
func TestTwoStartsAtOnce(t *testing.T) {
	text := laneMap("", laneVersion("1.1.0", laneReady, laneSpec("A-1", `["a"]`, "")), laneVersion("1.2.0", laneReady, laneSpec("A-2", `["a"]`, "")))
	s := newLanes(t, text)
	ways := append([]string{s.dir}, spellings(t, s.dir)...)
	for i := range 20 {
		s.sets(text)
		one, two := atOnce(s.startIn("1.1.0", s.dir), s.startIn("1.2.0", ways[i%len(ways)]))
		if (one == nil) == (two == nil) {
			t.Fatalf("try %d: %v; %v", i, one, two)
		}
	}
}

// Proofs 6 and 12, with a runner: between its look at what else runs and its claim nothing starts.
func TestARunnerAndAStartAtOnce(t *testing.T) {
	text := laneMap("", laneVersion("1.1.0", laneReady, laneSpec("A-1", `["a"]`, "")), laneVersion("1.2.0", laneReady, laneSpec("A-2", `["b"]`, "")))
	d := newStand(t)
	s := &wayStand{t: t, home: d.home, dir: d.folder}
	writeFile(t, filepath.Join(mineDir(), "leads", "ada", "lead.json"), `{"name": "Ada", "folder": "`+jsonIn(s.dir)+`"}`)
	pid := otherProcess(t)
	t.Cleanup(func() { betweenLookAndSave = func() {} })
	claims := func(folder string, hold time.Duration) func() error {
		w := &workflow{desk: d, folder: cleanPath(folder), version: "1.1.0", out: io.Discard, stopped: func() bool { return false }}
		betweenLookAndSave = func() { // for the start beside it this is another process
			time.Sleep(hold)
			w.r.Pid, w.r.Began = pid, beganAt(pid)
		}
		return w.prepare
	}
	ways := append([]string{s.dir}, spellings(t, s.dir)...)
	again := func() {
		s.sets(text)
		if err := os.RemoveAll(runsDir()); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 20 {
		again()
		one, two := atOnce(claims(ways[i%len(ways)], 0), s.startIn("1.2.0", s.dir))
		if (one == nil) == (two == nil) {
			t.Fatalf("try %d: %v; %v", i, one, two)
		}
	}
	again()
	one, two := atOnce(claims(s.dir, 800*time.Millisecond), func() error { time.Sleep(300 * time.Millisecond); return s.startIn("1.2.0", s.dir)() })
	if one != nil || two == nil || !strings.Contains(two.Error(), "Barrage is carrying 1.1.0") {
		t.Fatalf("held between its look and its save: %v; %v", one, two)
	}
	// A second runner, with the folder spelled in another way.
	for _, folder := range spellings(t, s.dir) {
		w := &workflow{desk: d, folder: cleanPath(folder), version: "1.2.0", out: io.Discard, stopped: func() bool { return false }}
		if err := w.prepare(); err == nil || !strings.Contains(err.Error(), "already carrying 1.1.0") {
			t.Errorf("%s: a second runner: %v", folder, err)
		}
	}
}

// One runner at a time goes by a file named after the folder.
func TestHoldProjectTakesAnySpelling(t *testing.T) {
	setHome(t, t.TempDir())
	dir := cleanPath(t.TempDir())
	hold, err := holdProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	for _, folder := range spellings(t, dir) {
		if x, err := holdProject(folder); err == nil {
			x.Close()
			t.Errorf("%s: two runners hold one project", folder)
		}
	}
}

// Proof 7: only a first start is refused.
func TestGoingOnBesideAnotherIsNotRefused(t *testing.T) {
	text := laneMap("", laneVersion("1.1.0", laneAt("review"), laneSpec("A-1", `["a"]`, "")), laneVersion("1.2.0", laneAt("build"), laneSpec("A-2", `["a"]`, "")))
	s := newLanes(t, text)
	s.must("stage", "1.1.0", "build", "--why", "it breaks")
	s.sets(strings.Replace(text, `"review"`, `"live"`, 1))
	s.must("rollback", "1.1.0", "--why", "it broke")
}

// Proof 8.
func TestWrongSharedFilesAreNamed(t *testing.T) {
	for entry, say := range map[string]string{
		`3`: "entry 1 isn't a text", `"/a.go"`: `"/a.go" is absolute`, `"C:/a.go"`: "is absolute", `"../a.go"`: "has `..`", `"a/*.go"`: "has `*`",
		`"a\\b.go"`: "has `\\`", `"docs/"`: "ends in `/`", `"database"`: `"database" isn't a file`, `"sign-in"`: "isn't a file", `"design"`: "isn't a file",
		`"a.go", "./A.go"`: `"./A.go" is there twice`, `""`: "can't be a file",
	} {
		r := load(t, laneMap(`"shared_files": [`+entry+`], `, laneVersion("1.1.0", "", laneSpec("A-1", `["a"]`, ""))))
		if got := strings.Join(problems(r), "\n"); !strings.Contains(got, say) || !strings.Contains(got, "shared_files") {
			t.Errorf("%s: %q, want %q", entry, got, say)
		}
	}
	if got := problems(load(t, laneMap(`"shared_files": "a", `, laneVersion("1.1.0", "", laneSpec("A-1", `["a"]`, ""))))); len(got) != 1 || !strings.Contains(got[0], "isn't a list") {
		t.Errorf("not a list: %v", got)
	}
	if got := problems(load(t, laneMap(`"shared_files": ["a.go", "./docs/x.md"], `, laneVersion("1.1.0", "", laneSpec("A-1", `["a"]`, ""))))); len(got) != 0 {
		t.Errorf("right ones are refused: %v", got)
	}
}

// Proof 9: a roadmap from before.
func TestAnOldRoadmapWorksAsBefore(t *testing.T) {
	s := newLanes(t, going)
	s.must("check")
	s.must("order")
	s.must("stage", "1.1.0", "build", "--way", "solo")
}

// Proof 10.
func TestOrderJSON(t *testing.T) {
	s := newLanes(t, laneMap(`"shared_files": ["CHANGELOG.md"], `,
		laneVersion("1.1.0", laneAt("build"), laneSpec("A-1", `["a.go", "b.go", "CHANGELOG.md"]`, "")),
		laneVersion("1.2.0", laneReady, laneSpec("A-2", `["B.go", "a.go", "CHANGELOG.md"]`, "")),
		laneVersion("1.3.0", laneReady, laneSpec("A-3", `["c.go"]`, "")),
		laneVersion("1.4.0", "", laneSpec("A-4", "", "")),
		laneVersion("1.5.0", laneReady, laneSpec("A-5", `["e.go"]`, `, "after": ["A-3"]`)),
		laneVersion("1.6.0", laneReady, laneSpec("A-6", `["f.go"]`, ""))))
	otherRunner(t, s.dir, "1.6.0")
	barrage := `"barrage":"1.1.0 is in build: one version at a time"`
	alone := `{"kind":"barrage","text":"Barrage is carrying 1.6.0, and builds one version at a time"}`
	most := `{"kind":"limit","text":"2 versions already run: 1.1.0, 1.6.0"},`
	held := `"plan":{"ok":false,"reasons":[` + most + alone + "]},"
	want := `{"schema":1,"most":2,"running":["1.1.0","1.6.0"],"versions":[` + strings.Join([]string{
		`{"version":"1.1.0","needs":[],"needed_by":[],"clashes":[{"version":"1.2.0","paths":["a.go","b.go"]}],"unknown":["1.4.0"],"start":{"ok":false,"reasons":[]},"plan":{"ok":false,"reasons":[]},"barrage":"a runner is already carrying 1.6.0 here"}`,
		`{"version":"1.2.0","needs":[],"needed_by":[],"clashes":[{"version":"1.1.0","paths":["B.go","a.go"]}],"unknown":["1.4.0"],"start":{"ok":false,"reasons":[{"kind":"clash","text":"1.1.0 is being built and changes B.go, a.go too"},` + most + alone + `]},"plan":{"ok":false,"reasons":[{"kind":"clash","text":"1.1.0 is being built and changes B.go, a.go too"},` + most + alone + "]}," + barrage + "}",
		`{"version":"1.3.0","needs":[],"needed_by":["1.5.0"],"clashes":[],"unknown":["1.4.0"],"start":{"ok":false,"reasons":[` + most + alone + "]}," + held + barrage + "}",
		`{"version":"1.4.0","needs":[],"needed_by":[],"clashes":[],"unknown":["1.1.0","1.2.0","1.3.0","1.5.0","1.6.0"],"start":{"ok":false,"reasons":[{"kind":"not-ready","text":"it isn't ready: groom it, then run ` + "`arcadery roadmap ready 1.4.0`" + `"},{"kind":"unknown","text":"A-4 doesn't say what it touches"},` + most + alone + "]}," + held + barrage + "}",
		`{"version":"1.5.0","needs":[{"spec":"A-5","on":"A-3","version":"1.3.0"}],"needed_by":[],"clashes":[],"unknown":["1.4.0"],"start":{"ok":false,"reasons":[{"kind":"needs","text":"it needs 1.3.0 (A-5 comes after A-3)"},` + most + alone + `]},"plan":{"ok":false,"reasons":[{"kind":"needs","text":"it needs 1.3.0 (A-5 comes after A-3)"},` + most + alone + "]}," + barrage + "}",
		`{"version":"1.6.0","needs":[],"needed_by":[],"clashes":[],"unknown":["1.4.0"],"start":{"ok":false,"reasons":[]},"plan":{"ok":false,"reasons":[]},` + barrage + "}",
	}, ",") + "]}\n"
	if got := prints(t, func() error { return s.run("order", "--json") }); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	text := prints(t, func() error { return s.run("order") })
	for _, say := range []string{"changes the same things as: 1.1.0 (B.go, a.go)\n  can't tell (specs without `touches`): 1.4.0\n  can't start yet: 1.1.0 is being built and changes B.go, a.go too; 2 versions", "1.1.0 N", "  has begun"} {
		if !strings.Contains(text, say) {
			t.Errorf("missing %q in:\n%s", say, text)
		}
	}
	if err := roadmap([]string{"order", "--json", "--folder", t.TempDir()}); err == nil {
		t.Error("no roadmap, and no error")
	}
	if got := order(load(t, laneMap("", laneVersion("1.1.0", laneReady, laneSpec("A-1", `["a"]`, "")))), "", hasGit); !strings.HasSuffix(got, "  can start now") {
		t.Errorf("free: %s", got)
	}
}

// Proof 11: spellings of one file, at the start and in the check of changed files.
func TestSpellingsOfOneFile(t *testing.T) {
	for _, odd := range []string{"./Mine/a.go", `mine\a.go`, "mine/a.go/"} {
		lane := func(top, one string) (*object, *object) {
			r := load(t, laneMap(top, laneVersion("1.1.0", laneAt("build"), laneSpec("A-1", fmt.Sprintf("[%q]", one), "")), laneVersion("1.2.0", laneReady, laneSpec("A-2", `["mine/a.go"]`, ""))))
			v, _ := version(r, "1.2.0")
			return r, v
		}
		r, v := lane("", odd)
		if got := kindsOf(mayStart(r, v, "", hasGit)); !slices.Equal(got, []string{"clash"}) {
			t.Errorf("%s: %v", odd, got)
		}
		if !inTouches("mine/a.go", []string{odd}) {
			t.Errorf("%s doesn't hold mine/a.go", odd)
		}
		r, v = lane(fmt.Sprintf(`"shared_files": [%q], `, odd), "mine/a.go")
		if got := mayStart(r, v, "", hasGit); len(got) != 0 {
			t.Errorf("%s shared: %v", odd, got)
		}
		if got := undeclared(r, []string{"mine/a.go", "b"}, nil); !slices.Equal(got, []string{"b"}) {
			t.Errorf("%s shared: undeclared %v", odd, got)
		}
	}
}

func TestNeedsAreCutAtTen(t *testing.T) {
	var list []need
	for i := range 12 {
		list = append(list, need{fmt.Sprint("A-", i), fmt.Sprint("B-", i), "1.1.0"})
	}
	got := needsText(list)
	if !strings.HasSuffix(got, "(A-9 comes after B-9) and 2 more") || strings.Contains(got, "A-10") {
		t.Error(got)
	}
}

func TestBlankOrNonTextTouchesAndSharedFiles(t *testing.T) {
	for _, touches := range []string{`["", "b.go"]`, `["   ", "b.go"]`, `[["a.go"], "b.go"]`} {
		r := load(t, laneMap("",
			laneVersion("1.1.0", laneAt("build"), laneSpec("A-1", `["a.go"]`, "")),
			laneVersion("1.2.0", laneReady, laneSpec("A-2", touches, "")),
		))
		v, _ := version(r, "1.2.0")
		got := mayStart(r, v, "", hasGit)
		if !slices.Equal(kindsOf(got), []string{"unknown"}) || !strings.Contains(got[0].Text, "A-2") {
			t.Errorf("touches %s: got %+v", touches, got)
		}
	}
	rBlank := load(t, laneMap(`"shared_files": ["   "], `, laneVersion("1.1.0", laneReady, laneSpec("A-1", `["a.go"]`, ""))))
	if p := strings.Join(problems(rBlank), "\n"); !strings.Contains(p, "can't be a file") {
		t.Errorf("blank shared_files: %s", p)
	}
	rDup := load(t, laneMap(`"shared_files": ["a.go", "  A.go  "], `, laneVersion("1.1.0", laneReady, laneSpec("A-1", `["a.go"]`, ""))))
	if p := strings.Join(problems(rDup), "\n"); !strings.Contains(p, "is there twice") {
		t.Errorf("padded dup shared_files: %s", p)
	}
}

// Plan is held back by what Start is, except by what planning itself settles.
func TestWhatMayBePlanned(t *testing.T) {
	r := load(t, laneMap("",
		laneVersion("1.1.0", laneAt("build"), laneSpec("A-1", `["a.go"]`, "")),
		laneVersion("1.2.0", "", laneSpec("A-2", `["a.go"]`, "")),
		laneVersion("1.3.0", "", laneSpec("A-3", "", "")),
		laneVersion("1.4.0", "", laneSpec("A-4", `["d.go"]`, `, "after": ["A-3"]`)),
		laneVersion("1.5.0", "", laneSpec("A-5", `["database"]`, ""))))
	for name, want := range map[string][]string{"1.2.0": {"clash"}, "1.3.0": nil, "1.4.0": {"needs"}, "1.5.0": {"risk"}} {
		v, _ := version(r, name)
		if got := kindsOf(mayPlan(r, v, "", hasGit)); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	one, _ := version(r, "1.1.0")
	one.objects("specs")[0].drop("touches")
	three, _ := version(r, "1.3.0")
	if got := mayPlan(r, three, "", hasGit); len(got) != 1 || got[0].Text != "1.1.0 is being built and A-1 doesn't say what it touches" {
		t.Errorf("a running version that doesn't say: %v", got)
	}
	one.objects("specs")[0].set("touches", []any{"a.go"})
	one.drop("stage")
	two, _ := version(r, "1.2.0")
	if got := mayPlan(r, two, "", hasGit); len(got) != 0 {
		t.Errorf("nothing runs: %v", got)
	}
	if got := kindsOf(mayPlan(r, three, "1.1.0", hasGit)); !slices.Equal(got, []string{"barrage"}) {
		t.Errorf("Barrage carries another: %v", got)
	}
	if got := mayPlan(r, three, "", func() bool { return false }); len(got) != 0 {
		t.Errorf("nothing runs, and no git: %v", got)
	}
}

// The button asks with an answer that can be old: the order itself is refused too, and nothing is sent.
func TestPlanIsRefusedWhenItIsSent(t *testing.T) {
	s := newLanes(t, laneMap("", laneVersion("1.1.0", laneAt("build"), laneSpec("A-1", `["a.go"]`, "")), laneVersion("1.2.0", "", laneSpec("A-2", `["a.go"]`, ""))))
	err := s.run("plan-send", "1.2.0", "--terminal", "t1", "--command", "/plan-version 1.2.0")
	if err == nil || err.Error() != "1.2.0 can't be planned yet: 1.1.0 is being built and changes a.go too" {
		t.Errorf("got %v", err)
	}
	// A version its runner carries before the first step, one that has a step, and one that shipped.
	s.sets(laneMap("", laneVersion("1.1.0", laneReady, laneSpec("A-1", `["a.go"]`, "")), laneVersion("1.2.0", laneAt("retro"), laneSpec("A-2", `["b.go"]`, "")), `{"version": "1.0.0", "name": "N", "status": "released", "specs": []}`))
	otherRunner(t, s.dir, "1.1.0")
	for _, c := range [][3]string{{"1.1.0", "plan", "has already begun"}, {"1.1.0", "start", "has already begun"}, {"1.2.0", "plan", "has already begun"}, {"1.0.0", "plan", "has shipped"}} {
		err := s.run("plan-send", c[0], "--kind", c[1], "--terminal", "t1", "--command", "/x "+c[0])
		if err == nil || err.Error() != c[0]+" "+c[2] {
			t.Errorf("%v: %v", c, err)
		}
	}
	if sent, _ := planSendStatus(s.dir, time.Now()); len(sent) != 0 {
		t.Errorf("sent: %v", sent)
	}
}
