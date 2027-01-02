package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// JCK-043 with stand-in agents: they work in real git worktrees and write real conversation files,
// under a home of their own, and the clock is made up. As seen on real sessions: an agent that is
// starting says it is idle before its task is in its conversation; one that ended leaves its shell.

type stand struct {
	t            *testing.T
	home, folder string
	ver          string
	began, clock time.Time
	events       []event
	terms        map[string]*standTerm
	chief        bool
	chiefSays    func(text string) []string // the words of its `arcadery roadmap` command, nil for none
	told         []string                   // what the shepherd was sent
	agent        func(a *part)
	opened       []opening
	kills        int // how many calls until the runner is killed; 0: never
	calls        int
	counting     bool
	world        string
	stopAt       func() bool
	slow         bool                              // opening a session takes so long that its task arrives meanwhile
	opening      func(t *standTerm) error          // what goes wrong while a session opens
	sending      func(terminal, text string) error // what hc says of a message it did deliver
	typed        []string                          // what was typed into sessions
	swallow      bool                              // what is typed is lost
	front        map[string]bool                   // terminals whose tab is in front of the person
	beside       map[string]string                 // a terminal the person split into a session's tab
	closed       []string                          // tabs that were closed
	screens      map[string]string                 // by terminal; else the idle one of its harness
	screenError  error                             // reading any screen fails
	out          bytes.Buffer
	chiefGlance  glance                            // the shepherd's own terminal
	commanded    func(terminal, text string) error // what is sent as the person's own
	nowhere      bool                              // the project has no space
	stays        string                            // a terminal that can't be ended
	ending       func(terminal string)             // called before one is ended
}

type event struct {
	at time.Time
	do func()
}

type standTerm struct {
	name, harness, id, folder, argv string
	glance
}

// part is one message an agent got, and what it can do about it.
type part struct {
	s       *stand
	term    *standTerm
	step    string // build, review, test, from the skill in its first message
	text    string
	turn    int // how many messages this conversation had, this one included
	started bool
}

type killed struct{}

func newStand(t *testing.T) *stand {
	t.Helper()
	home := cleanPath(t.TempDir())
	setHome(t, home)
	t.Setenv("HC_TERMINAL_ID", "t1")
	for _, skill := range []string{"build-spec", "adversarial-review", "test-as-user"} {
		writeFile(t, filepath.Join(home, ".config/herdr-app/mine/skills", skill, "SKILL.md"), "# "+skill+"\n")
	}
	writeFile(t, filepath.Join(home, ".config/herdr-app/mine/worker-rules.md"), "The rules of a worker.\n")
	writeFile(t, filepath.Join(home, ".grok/config.toml"), "[models]\ndefault = \"grok-4.7\"\nallowed_models = [\"grok-4.7\"]\n")
	// A fake opencode answers `session export` from the stand's own files, as the real one
	// reads SQLite: OpenCode conversations are taken from it, never from stand files.
	if runtime.GOOS == "windows" {
		// Windows can't start a script with a #! line: a .cmd re-runs this test binary as the export helper.
		writeFile(t, filepath.Join(home, "bin", "opencode.cmd"), "@echo off\r\nset \"ARCADERY_FAKE_OPENCODE=1\"\r\n\""+os.Args[0]+"\" -test.run=^TestFakeOpencodeExport$ -- %*\r\n")
	} else {
		writeFile(t, filepath.Join(home, "bin", "opencode"), "#!/usr/bin/env python3\nimport os,sys,pathlib\nif len(sys.argv) > 3 and sys.argv[1:3] == ['session', 'export']:\n    p = pathlib.Path(os.environ.get('HOME', '')) / '.opencode-fake' / (sys.argv[3] + '.json')\n    if p.exists():\n        sys.stdout.write(p.read_text())\n        sys.exit(0)\nsys.exit(1)\n")
		os.Chmod(filepath.Join(home, "bin", "opencode"), 0o755)
	}
	t.Setenv("PATH", filepath.Join(home, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	s := &stand{t: t, home: home, folder: filepath.Join(home, "toy"), clock: time.Now().Truncate(time.Second), terms: map[string]*standTerm{}, screens: map[string]string{}, front: map[string]bool{}, beside: map[string]string{}, chief: true, chiefGlance: glance{live: true, status: "idle"}}
	// Grok's per-session usage comes from the stand's own turn counts, as `grok usage` keeps them.
	origGrok := grokSessionUsage
	t.Cleanup(func() { grokSessionUsage = origGrok })
	grokSessionUsage = func(_ context.Context, id string) ([]byte, error) {
		return os.ReadFile(filepath.Join(home, ".grok-fake", id+".json"))
	}
	// So are the terminals `workflow status` looks up.
	origLook := lookNow
	t.Cleanup(func() { lookNow = origLook })
	lookNow = s.look
	// OpenCode Splash server check is stubbed so tests do not depend on a live local server.
	origOC := checkOpenCodeServer
	t.Cleanup(func() { checkOpenCodeServer = origOC })
	checkOpenCodeServer = func(string, string) error { return nil }
	writeFile(t, filepath.Join(s.folder, "README.md"), "toy\n")
	writeFile(t, filepath.Join(s.folder, "roadmap.json"), strings.ReplaceAll(going, `"touches": ["x"]`, `"touches": ["work.txt"]`))
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"config", "user.name", "t"}, {"config", "user.email", "t@t"}, {"add", "README.md"}, {"commit", "-qm", "first"}} {
		s.git(s.folder, args...)
	}
	s.began = s.clock
	s.chiefSays = func(string) []string { return []string{"go", "Mind the gap"} }
	s.agent = func(a *part) { a.usual() }
	return s
}

func (s *stand) git(folder string, args ...string) string {
	s.t.Helper()
	out, err := git(folder, args...)
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

// call is a moment the runner can be killed at. Moments with nothing new since the last are one.
func (s *stand) call() {
	if !s.counting {
		return
	}
	var world strings.Builder
	files, _ := filepath.Glob(filepath.Join(runsDir(), "*.json"))
	for _, f := range append(files, filepath.Join(s.folder, "roadmap.json")) {
		text, _ := os.ReadFile(f)
		for _, line := range strings.Split(string(text), "\n") {
			if !strings.Contains(line, `"updated"`) {
				world.WriteString(line)
			}
		}
	}
	fmt.Fprint(&world, len(s.told), len(s.opened))
	for i := range s.opened {
		if t := s.terms[fmt.Sprintf("t%d", 11+i)]; t != nil {
			fmt.Fprint(&world, t.glance, len(turnsOf(t.harness, t.id)))
		}
	}
	if world.String() == s.world {
		return
	}
	s.world = world.String()
	s.calls++
	if s.kills > 0 && s.calls == s.kills {
		panic(killed{})
	}
}

func (s *stand) later(d time.Duration, do func()) {
	s.events = append(s.events, event{s.clock.Add(d), do})
}

func (s *stand) pass(d time.Duration, until func() bool) {
	end := s.clock.Add(d)
	for until == nil || !until() {
		sort.SliceStable(s.events, func(i, j int) bool { return s.events[i].at.Before(s.events[j].at) })
		if len(s.events) == 0 || s.events[0].at.After(end) {
			s.clock = end
			return
		}
		e := s.events[0]
		s.events = s.events[1:]
		if e.at.After(s.clock) {
			s.clock = e.at
		}
		e.do()
	}
}

func (s *stand) now() time.Time { s.call(); return s.clock }
func (s *stand) sleep(d time.Duration) {
	s.call()
	s.pass(d, nil)
	if s.clock.Sub(s.began) > 12*time.Hour {
		s.t.Fatalf("nothing happens any more: in %s, waiting %q\n%s", s.at(), s.waiting(), s.out.String())
	}
	s.call()
}
func (s *stand) wait(terminal string) {
	s.call()
	t := s.terms[terminal]
	s.pass(3*time.Minute, func() bool { return t == nil || t.status != "working" })
	if s.clock.Sub(s.began) > 12*time.Hour {
		s.t.Fatalf("a session works for ever: in %s, waiting %q\n%s", s.at(), s.waiting(), s.out.String())
	}
	s.call()
}

func (s *stand) orchestrator(string) (string, string) {
	if !s.chief {
		return "", ""
	}
	if s.nowhere {
		return "chief", ""
	}
	return "chief", "space"
}

func (s *stand) find(ref string) (string, error) {
	for name, t := range s.terms {
		if t.live && !t.left && strings.Contains(t.argv, ref) {
			return name, nil
		}
	}
	return "", nil
}

// Ending a program leaves its tab (tab.new runs it in a shell), so a tab is there until it is closed.
func (s *stand) tabs() ([]appTab, error) {
	var all []appTab
	for name := range s.terms {
		if !slices.Contains(s.closed, "tab-"+name) {
			tab := appTab{ID: "tab-" + name, Front: s.front[name], Terminals: []string{name}}
			if other := s.beside[name]; other != "" {
				tab.Terminals = append(tab.Terminals, other)
			}
			all = append(all, tab)
		}
	}
	return all, nil
}

func (s *stand) closeTab(id string) error {
	s.call()
	defer s.call()
	name := strings.TrimPrefix(id, "tab-")
	if t := s.terms[name]; t != nil && t.live {
		s.t.Errorf("closed the tab of %s with its program still there", name)
	}
	s.closed = append(s.closed, id)
	return nil
}

func (s *stand) plugins(string) ([]string, error) {
	return []string{"cc-plugin-agents-md@builtin", "cc-plugin-easel@builtin", "mail@market"}, nil
}

// screen is what `hc read` shows. These are screens of real sessions, see testdata.
func (s *stand) screen(terminal string) (string, error) {
	if s.screenError != nil {
		return "", s.screenError
	}
	if text, ok := s.screens[terminal]; ok {
		return text, nil
	}
	if t := s.terms[terminal]; t != nil {
		return screenOf(s.t, map[string]string{claude: "claude-idle", agy: "agy-idle", grokCLI: "grok-idle", opencodeCLI: "opencode-idle"}[t.harness]), nil
	}
	return "", nil
}

func screenOf(t *testing.T, name string) string {
	t.Helper()
	return readFile(t, filepath.Join("testdata", "screen-"+name+".txt"))
}

func (s *stand) look(terminal string) (glance, error) {
	if terminal == "chief" {
		return s.chiefGlance, nil
	}
	if t := s.terms[terminal]; t != nil {
		return t.glance, nil
	}
	return glance{}, nil
}

func (s *stand) command(terminal, text string) error {
	s.call()
	defer s.call()
	return s.commanded(terminal, text)
}

func (s *stand) end(terminal string) {
	s.call()
	if s.ending != nil {
		s.ending(terminal)
	}
	if terminal == s.stays {
		return
	}
	s.terms[terminal].glance = glance{}
	s.call()
}

func (s *stand) send(terminal, text string) error {
	s.call()
	defer s.call()
	var says error
	if s.sending != nil {
		says = s.sending(terminal, text)
	}
	if terminal == "chief" {
		s.told = append(s.told, text)
		if words := s.chiefSays(text); words != nil && strings.Contains(text, "roadmap answer") { // the last one asks nothing
			s.later(20*time.Second, func() {
				if err := roadmap(append([]string{"answer", s.targetVersion()}, append(words, "--folder", s.folder)...)); err != nil {
					s.t.Errorf("the orchestrator's answer was refused: %v", err)
				}
			})
		}
		return says
	}
	t := s.terms[terminal]
	if t == nil || !t.live {
		return errors.New("gone")
	}
	if t.status == "blocked" {
		return errors.New("it is blocked")
	}
	s.typed = append(s.typed, text)
	if !s.swallow {
		s.later(time.Second, func() { s.deliver(t, `<hc from="t1">`+text+"</hc>") })
	}
	return says
}

func (s *stand) open(o opening) (string, error) {
	s.call()
	defer s.call()
	s.opened = append(s.opened, o)
	argv := o.Argv
	harness := harnessOf(argv[0])
	if harness == "env" { // an OpenCode session starts through env, for its config environment
		for _, a := range argv[1:] {
			if !strings.Contains(a, "=") {
				harness = harnessOf(a)
				break
			}
		}
	}
	if !slices.Contains([]string{claude, agy, codexCLI, grokCLI, opencodeCLI}, harness) {
		s.t.Fatalf("argv[0] %q is not a harness the stand knows (harness %q)", argv[0], harness)
	}
	t := &standTerm{name: fmt.Sprintf("t%d", 10+len(s.opened)), harness: harness, folder: o.Folder, argv: strings.Join(append(argv, o.Task), "\n"),
		glance: glance{live: true, born: int64(len(s.opened))}}
	for i, a := range argv {
		switch a {
		case "--session-id", "-s":
			t.id = argv[i+1]
			if found := talkFiles(t.harness, t.id); len(found) > 0 {
				s.t.Errorf("%s %s, with %d conversations", a, t.id, len(found))
			}
		case "--resume", "-r", "--conversation":
			t.id = argv[i+1]
			if found := talkFiles(t.harness, t.id); len(found) == 0 {
				s.t.Errorf("%s %s, with %d conversations", a, t.id, len(found))
			}
		}
	}
	if t.id == "" {
		t.id = newID()
	}
	if o.Space != "space" || t.folder == "" {
		s.t.Errorf("opened in space %q, folder %q", o.Space, o.Folder)
	}
	s.terms[t.name] = t
	s.later(time.Second, func() { t.status = "idle" })
	if o.Task != "" {
		s.later(3*time.Second, func() { s.deliver(t, o.Task) })
	}
	if s.slow {
		s.call()
		s.pass(5*time.Second, nil)
	}
	if s.opening != nil {
		if err := s.opening(t); err != nil {
			return "", err
		}
	}
	return t.name, nil
}

func (s *stand) talkPath(t *standTerm) string {
	if t.harness == agy {
		return filepath.Join(s.home, ".gemini/antigravity-cli/brain", t.id, ".system_generated/logs/transcript.jsonl")
	}
	if t.harness == grokCLI {
		return filepath.Join(s.home, ".grok/agent-host/projects/x/agent-transcripts", t.id, t.id+".jsonl")
	}
	if t.harness == opencodeCLI {
		return filepath.Join(s.home, ".opencode-fake", t.id+".json")
	}
	return filepath.Join(s.home, ".claude/projects/x", t.id+".jsonl")
}

func (s *stand) write(t *standTerm, mine bool, text string) {
	var line any
	at := s.clock.Format(time.RFC3339Nano)
	usage := map[string]int{"input_tokens": 10, "cache_read_input_tokens": 100, "output_tokens": 1}
	switch {
	case t.harness == opencodeCLI:
		s.writeOpencode(t, mine, text)
		return
	case t.harness == grokCLI && mine:
		line = map[string]any{"role": "assistant", "message": map[string]any{"content": []any{map[string]string{"type": "text", "text": text}}}}
		s.writeGrokTokens(t, at)
	case t.harness == grokCLI:
		stamp := s.clock.Format("Monday, Jan 2, 2006, 3:04 PM (MST)")
		line = map[string]any{"role": "user", "message": map[string]any{"content": []any{map[string]string{"type": "text", "text": "<timestamp>" + stamp + "</timestamp>\n<user_query>\n" + text + "\n</user_query>"}}}}
	case t.harness == agy && mine:
		line = map[string]any{"type": "PLANNER_RESPONSE", "created_at": at, "content": text, "input_tokens": 10, "cache_read_tokens": 100, "output_tokens": 1}
	case t.harness == agy:
		line = map[string]any{"type": "USER_INPUT", "created_at": at, "content": "<USER_REQUEST>\n" + text + "\n</USER_REQUEST>\n<ADDITIONAL_METADATA>x</ADDITIONAL_METADATA>"}
	case mine:
		line = map[string]any{"type": "assistant", "cwd": t.folder, "timestamp": at, "message": map[string]any{"id": newID(), "model": "m", "usage": usage, "content": []any{map[string]string{"type": "text", "text": text}}}}
	default:
		line = map[string]any{"type": "user", "cwd": t.folder, "timestamp": at, "message": map[string]any{"content": text}}
	}
	s.append(t, line)
}

// writeGrokTokens keeps one turn's counts where the stand's `grok usage` reads them.
func (s *stand) writeGrokTokens(t *standTerm, at string) {
	path := filepath.Join(s.home, ".grok-fake", t.id+".json")
	doc := map[string]any{"turns": []any{}}
	if text, err := os.ReadFile(path); err == nil {
		json.Unmarshal(text, &doc)
	}
	turns, _ := doc["turns"].([]any)
	doc["turns"] = append(turns, map[string]any{"endedAt": at, "inputTokens": 110, "cachedReadTokens": 100, "outputTokens": 1})
	os.MkdirAll(filepath.Dir(path), 0o755)
	text, _ := json.Marshal(doc)
	os.WriteFile(path, text, 0o644)
}

// writeOpencode keeps one conversation as the fake opencode's export reads it.
func (s *stand) writeOpencode(t *standTerm, mine bool, text string) {
	path := filepath.Join(s.home, ".opencode-fake", t.id+".json")
	doc := map[string]any{"info": map[string]any{"id": t.id}, "messages": []any{}}
	if raw, err := os.ReadFile(path); err == nil {
		json.Unmarshal(raw, &doc)
	}
	msg := map[string]any{"id": newID(), "time": map[string]any{"created": s.clock.UnixMilli()}}
	if mine {
		msg["type"] = "assistant"
		msg["agent"] = opencodeCLI
		msg["content"] = []any{map[string]any{"type": "text", "text": text}}
		msg["tokens"] = map[string]any{"input": 10, "output": 1, "reasoning": 0, "cache": map[string]any{"read": 100, "write": 0}}
	} else {
		msg["type"] = "user"
		msg["text"] = text
	}
	messages, _ := doc["messages"].([]any)
	doc["messages"] = append(messages, msg)
	os.MkdirAll(filepath.Dir(path), 0o755)
	raw, _ := json.Marshal(doc)
	os.WriteFile(path, raw, 0o644)
}

func (s *stand) append(t *standTerm, line any) {
	path := s.talkPath(t)
	os.MkdirAll(filepath.Dir(path), 0o755)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		s.t.Fatal(err)
	}
	json.NewEncoder(f).Encode(line)
	f.Close()
	os.Chtimes(path, s.clock, s.clock)
}

func (s *stand) deliver(t *standTerm, text string) {
	if !t.live {
		return
	}
	s.write(t, false, text)
	t.status = "working"
	a := &part{s: s, term: t, text: text}
	for _, x := range turnsOf(t.harness, t.id) {
		if !x.mine {
			if a.turn++; a.turn == 1 {
				for step, skill := range map[string]string{"build": "build-spec", "review": "adversarial-review", "test": "test-as-user"} {
					if strings.Contains(filepath.ToSlash(x.text), "skills/"+skill+"/SKILL.md") {
						a.step = step
					}
				}
			}
		}
	}
	s.later(40*time.Second, func() {
		if t.live {
			s.agent(a)
		}
	})
}

// say ends the agent's turn with a message.
func (a *part) say(text string) {
	a.s.write(a.term, true, "Working on it.")
	a.s.write(a.term, true, text)
	a.term.status = "done"
}

func (a *part) exit() { a.term.glance = glance{live: true, left: true, born: a.term.born} }

func (a *part) commit() string {
	a.s.t.Helper()
	path := filepath.Join(a.term.folder, "work.txt")
	had, _ := os.ReadFile(path)
	writeFile(a.s.t, path, string(had)+"more\n")
	a.s.git(a.term.folder, "add", "work.txt")
	a.s.git(a.term.folder, "commit", "-qm", "work")
	return a.head()
}

func (a *part) head() string { return a.s.git(a.term.folder, "rev-parse", "HEAD") }

// usual does what each is there for, without trouble.
func (a *part) usual() {
	if a.step == "build" {
		a.say("**BUILT " + a.commit() + "**\n\nIt greets.")
		return
	}
	a.say("PASS `" + a.head() + "`\n\nMinor: a typo.")
}

// start runs a runner, as `arcadery workflow 1.1.0` does.
func (s *stand) targetVersion() string {
	if s.ver != "" {
		return s.ver
	}
	return "1.1.0"
}

func (s *stand) start() error {
	stop := s.stopAt
	if stop == nil {
		stop = func() bool { return false }
	}
	w := &workflow{desk: s, folder: s.folder, version: s.targetVersion(), out: &s.out, stopped: stop}
	return w.run()
}

func (s *stand) version() *object {
	s.t.Helper()
	v, err := version(readRoadmap(s.t, s.folder), s.targetVersion())
	if err != nil {
		s.t.Fatal(err)
	}
	return v
}

func (s *stand) at() string {
	st, _ := s.version().get("stage").(*object)
	if st == nil {
		return ""
	}
	return st.text("at")
}

func (s *stand) waiting() string {
	if st, _ := s.version().get("stage").(*object); st != nil {
		return st.text("waiting")
	}
	return ""
}

func (s *stand) steps() string {
	var out []string
	for _, h := range s.version().objects("history") {
		out = append(out, fmt.Sprintf("%s%v", h.text("step"), h.get("round")))
	}
	return strings.Join(out, " ")
}

// tasks are the conversations there are for a step.
func (s *stand) tasks(skill string) int {
	ids := map[string]bool{}
	for _, t := range s.terms {
		for _, x := range turnsOf(t.harness, t.id) {
			if !x.mine && strings.Contains(filepath.ToSlash(x.text), "skills/"+skill+"/SKILL.md") {
				ids[t.id] = true
			}
		}
	}
	return len(ids)
}

// readyToShip checks how a run must end.
func (s *stand) readyToShip(steps string) {
	s.t.Helper()
	if s.at() != "test" || s.steps() != steps || s.waiting() != "" {
		s.t.Errorf("in %q after %q, waiting %q; want test after %q\n%s", s.at(), s.steps(), s.waiting(), steps, s.out.String())
	}
	head := s.git(s.folder, "rev-parse", "release/v1.1.0")
	if len(s.told) == 0 || !strings.Contains(s.told[len(s.told)-1], "ready to ship: commit "+head) {
		s.t.Errorf("the orchestrator wasn't told that %s is ready: %q", head, s.told)
	}
	if s.version().get("answer") != nil {
		s.t.Error("an answer was left on the version")
	}
	if p := problems(readRoadmap(s.t, s.folder)); p != nil {
		s.t.Error(p)
	}
}

func TestWorkflowPassesFirstTime(t *testing.T) {
	for _, harness := range []string{claude, agy} {
		t.Run(harness, func(t *testing.T) {
			s := newStand(t)
			writeFile(t, filepath.Join(s.home, ".config/herdr-app/mine/on"), harness+"\n")
			main := s.git(s.folder, "rev-parse", "main")
			if err := s.start(); err != nil {
				t.Fatalf("%v\n%s", err, s.out.String())
			}
			s.readyToShip("build1 review1")
			if len(s.opened) != 3 {
				t.Errorf("opened %d sessions", len(s.opened))
			}
			places := map[string]bool{}
			for _, o := range s.opened {
				places[o.Folder] = true
				if o.Folder == s.folder || strings.HasPrefix(o.Folder, s.folder+"/") {
					t.Errorf("%s works in the project's own folder: %s", o.Name, o.Folder)
				}
			}
			if len(places) != 3 {
				t.Errorf("sessions share a folder: %v", places)
			}
			if !strings.Contains(s.opened[0].Task, "Mind the gap") {
				t.Error("the builder didn't get the orchestrator's brief")
			}
			if strings.Contains(s.opened[1].Task, "It greets.") {
				t.Error("the reviewer was shown the builder's report")
			}
			if s.git(s.folder, "rev-parse", "main") != main || s.git(s.folder, "status", "--porcelain", "-uno") != "" {
				t.Error("main or the project's own checkout was touched")
			}
		})
	}
}

// A Barrage start is a build stage, and a build stage takes the planning mark away.
func TestBarrageStartRemovesThePlanningMark(t *testing.T) {
	s := newStand(t)
	writeFile(t, filepath.Join(s.home, ".config/herdr-app/mine/on"), claude+"\n")
	if err := roadmap([]string{"planning", "1.1.0", "--folder", s.folder}); err != nil {
		t.Fatal(err)
	}
	if s.version().text("planning") == "" {
		t.Fatal("no planning mark to start with")
	}
	// The first builder message comes after the build stage has begun.
	checked, agent := false, s.agent
	s.agent = func(a *part) {
		if !checked {
			checked = true
			if s.at() != "build" || s.version().get("planning") != nil {
				t.Errorf("the builder started in %q with planning %v", s.at(), s.version().get("planning"))
			}
		}
		agent(a)
	}
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	s.readyToShip("build1 review1")
	if !checked {
		t.Error("no builder was checked")
	}
	if s.version().get("planning") != nil {
		t.Error("the planning mark is still there")
	}
}

func TestWorkflowFindingsGoBackToTheSameBuilder(t *testing.T) {
	for _, harness := range []string{claude, agy} {
		t.Run(harness, func(t *testing.T) {
			s := newStand(t)
			writeFile(t, filepath.Join(s.home, ".config/herdr-app/mine/on"), harness+"\n")
			reviews, tests := 0, 0
			s.agent = func(a *part) {
				switch {
				case a.step == "review":
					if reviews++; reviews == 1 {
						a.say("BLOCKED " + a.head() + "\n\n## Blocking\n- It greets nobody at night.")
						return
					}
				case a.step == "test":
					if tests++; tests == 1 {
						a.say("BROKEN " + a.head() + "\n\nThe greeting was empty on a phone.\nOn a tablet it was cut in half.")
						return
					}
				}
				a.usual()
			}
			if err := s.start(); err != nil {
				t.Fatalf("%v\n%s", err, s.out.String())
			}
			s.readyToShip("build1 review1 build2 review2 test2 build3 review3")
			if n := s.tasks("build-spec"); n != 1 {
				t.Errorf("%d builders", n)
			}
			if n := s.tasks("adversarial-review"); n != 3 {
				t.Errorf("%d reviews in sessions of their own, want 3", n)
			}
			var strong, findings bool
			for _, o := range s.opened {
				if strings.Contains(o.Task, "greets nobody at night") && strings.HasPrefix(o.Name, "Build") {
					findings = true
					argv := strings.Join(o.Argv, " ")
					strong = strings.Contains(argv, "claude-opus-5-5") || strings.Contains(argv, gemini)
				}
			}
			// By then the builder is on the strong model, so what the test found is typed into its session.
			broken := false
			for _, x := range s.terms {
				for _, said := range turnsOf(x.harness, x.id) {
					if !said.mine && strings.Contains(said.text, "Fixing findings") && strings.Contains(said.text, "empty on a phone") && strings.Contains(said.text, "cut in half") {
						broken = true
					}
				}
			}
			if !broken {
				t.Error("what the test found didn't reach the builder")
			}
			if !findings || !strong {
				t.Errorf("findings sent %v, on the strong model %v", findings, strong)
			}
			h := s.version().objects("history")
			if h[1].text("next") != "build" || !strings.Contains(h[1].text("why"), "greets nobody") {
				t.Errorf("the history doesn't say what sent it back: %s", h[1].bytes())
			}
		})
	}
}

func TestWorkflowStopsAfterTwoFailedCorrections(t *testing.T) {
	s := newStand(t)
	s.agent = func(a *part) {
		if a.step == "review" {
			a.say("BLOCKED " + a.head() + "\nStill greets nobody.")
			return
		}
		a.usual()
	}
	err := s.start()
	if err == nil || s.at() != "review" || s.steps() != "build1 review1 build2 review2 build3" {
		t.Fatalf("%v, in %s after %s", err, s.at(), s.steps())
	}
	last := s.told[len(s.told)-1]
	own, _, marked := strings.Cut(last, "--- The report of the review begins here")
	if !marked || strings.Contains(own, "greets nobody") {
		t.Errorf("the reviewer's words are among the runner's own: %q", last)
	}
	if !strings.Contains(s.waiting(), "failed 2 corrections") || !strings.Contains(s.told[len(s.told)-1], "--again") {
		t.Errorf("waiting %q, told %q", s.waiting(), s.told[len(s.told)-1])
	}
	// The person allows another round: the runner is gone, so the shepherd may record it.
	if err := roadmap([]string{"stage", "1.1.0", "build", "--again", "--why", "one more", "--folder", s.folder}); err != nil {
		t.Fatal(err)
	}
	s.agent = func(a *part) { a.usual() }
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1 build2 review2 build3 review3 build4 review4")
	if n := s.tasks("build-spec"); n != 1 {
		t.Errorf("%d builders", n)
	}
}

// Each of these holds a step up. The session is asked once, then the person is needed; when the
// session puts it right, the runner goes on by itself.
func TestWorkflowTakesNoOtherVerdict(t *testing.T) {
	other := "0123456789abcdef0123456789abcdef01234567"
	for name, c := range map[string]struct {
		step string
		bad  func(a *part)
	}{
		"no verdict":                {"review", func(a *part) { a.say("Looks good to me.") }},
		"a verdict in passing":      {"review", func(a *part) { a.say("All fine.\nPASS " + a.head()) }},
		"a verdict on another":      {"review", func(a *part) { a.say("PASS " + other) }},
		"a verdict without commit":  {"test", func(a *part) { a.say("PASS") }},
		"a build without a verdict": {"build", func(a *part) { a.commit(); a.say("Done!") }},
		"another commit built":      {"build", func(a *part) { a.commit(); a.say("BUILT " + other) }},
		"uncommitted work": {"build", func(a *part) {
			writeFile(a.s.t, filepath.Join(a.term.folder, "left.txt"), "x")
			a.say("BUILT " + a.commit())
		}},
		"nothing built": {"build", func(a *part) { a.say("BUILT " + a.head()) }},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStand(t)
			messages := 0
			s.agent = func(a *part) {
				if a.step != c.step {
					a.usual()
					return
				}
				if messages++; messages > 2 {
					t.Errorf("asked more than once: %s", a.text)
				}
				c.bad(a)
			}
			seen := ""
			s.later(12*time.Minute, func() { // the person looks in
				seen = s.waiting()
				if s.at() != c.step {
					t.Errorf("went on to %s", s.at())
				}
				for _, x := range s.terms {
					if strings.Contains(x.argv, map[string]string{"build": "build-spec", "review": "adversarial-review", "test": "test-as-user"}[c.step]) {
						s.agent = func(a *part) {
							os.Remove(filepath.Join(a.term.folder, "left.txt"))
							a.usual()
						}
						s.deliver(x, "Say it as you were asked to, please.")
					}
				}
			})
			if err := s.start(); err != nil {
				t.Fatalf("%v\n%s", err, s.out.String())
			}
			if messages != 2 || !strings.Contains(seen, "verdict") {
				t.Errorf("%d messages, then waiting %q", messages, seen)
			}
			s.readyToShip("build1 review1")
		})
	}
}

func TestWorkflowWaitsForAPermission(t *testing.T) {
	s := newStand(t)
	s.agent = func(a *part) {
		if a.step != "build" {
			a.usual()
			return
		}
		// Antigravity has been seen to go on behind its own prompt.
		a.usual()
		a.term.status, a.term.msg = "blocked", "run npm install?"
		s.later(30*time.Minute, func() {
			if s.at() != "build" || !strings.Contains(s.waiting(), "npm install") {
				t.Errorf("in %s, waiting %q", s.at(), s.waiting())
			}
			a.term.status, a.term.msg = "working", ""
			s.later(time.Minute, func() { a.term.status = "done" })
		})
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
}

func TestWorkflowWaitsForAPromptBeforeTheTask(t *testing.T) {
	s := newStand(t)
	s.agent = func(a *part) { a.usual() }
	first := true
	s.later(time.Minute, func() {})
	base := s.deliverHook(func(x *standTerm, text string) bool {
		if !first {
			return true
		}
		first = false
		x.status, x.msg = "blocked", "trust this folder"
		s.later(20*time.Minute, func() {
			if !strings.Contains(s.waiting(), "trust this folder") {
				t.Errorf("waiting %q", s.waiting())
			}
			x.status = ""
			s.later(2*time.Second, func() { s.deliver(x, text) })
		})
		return false
	})
	if err := base.run(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
}

func TestWorkflowLimitReached(t *testing.T) {
	s := newStand(t)
	hit := false
	s.agent = func(a *part) {
		if a.step != "review" || hit {
			a.usual()
			return
		}
		hit = true
		s.append(a.term, map[string]any{"type": "assistant", "timestamp": s.clock, "message": map[string]any{"model": "<synthetic>", "content": []any{map[string]string{"type": "text", "text": "You've hit your session limit · resets 3pm"}}}})
		a.term.status = "done"
		s.later(3*time.Hour, func() {
			if !strings.Contains(s.waiting(), "session limit · resets 3pm") {
				t.Errorf("waiting %q", s.waiting())
			}
			s.deliver(a.term, "carry on")
		})
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
	for _, x := range s.terms {
		for _, said := range turnsOf(x.harness, x.id) {
			if strings.Contains(said.text, "You stopped, but") {
				t.Error("a session at its limit was asked for its verdict")
			}
		}
	}
}

func TestWorkflowSessionExits(t *testing.T) {
	for _, step := range []string{"build", "review", "test"} {
		t.Run(step, func(t *testing.T) {
			s := newStand(t)
			left := 0
			s.agent = func(a *part) {
				if a.step == step && left < 2 { // once more by itself (JCK-125), then it is the person's
					left++
					a.s.write(a.term, true, "Halfway there.")
					a.exit()
					return
				}
				a.usual()
			}
			if err := s.start(); err == nil || s.at() != step || !strings.Contains(s.waiting(), "ended without a verdict") {
				t.Fatalf("%v, in %s, waiting %q", err, s.at(), s.waiting())
			}
			if err := s.start(); err != nil { // Continue
				t.Fatalf("%v\n%s", err, s.out.String())
			}
			s.readyToShip("build1 review1")
			if n := s.tasks("build-spec") + s.tasks("adversarial-review") + s.tasks("test-as-user"); n != 3 {
				t.Errorf("%d conversations, want the same three", n)
			}
		})
	}
}

// deliverHook lets a test keep a first message from arriving.
type hooked struct {
	*stand
	let func(x *standTerm, text string) bool
}

func (s *stand) deliverHook(let func(x *standTerm, text string) bool) *hooked { return &hooked{s, let} }

func (h *hooked) open(o opening) (string, error) {
	had := len(h.events)
	name, err := h.stand.open(o)
	h.events = h.events[:had+1] // it starts, and says idle
	h.later(3*time.Second, func() {
		if h.let(h.terms[name], o.Task) {
			h.deliver(h.terms[name], o.Task)
		}
	})
	return name, err
}

func (h *hooked) run() error {
	w := &workflow{desk: h, folder: h.folder, version: "1.1.0", out: &h.out, stopped: func() bool { return false }}
	return w.run()
}

func TestWorkflowFirstMessageNeverArrives(t *testing.T) {
	s := newStand(t)
	lost, tries := false, 0
	h := s.deliverHook(func(x *standTerm, text string) bool {
		if tries++; tries == 1 {
			return false // opened once more by itself (JCK-125)
		}
		if lost {
			return true
		}
		lost = true
		s.later(100*time.Second, func() {
			if s.waiting() != "" {
				t.Errorf("waiting too soon: %q", s.waiting())
			}
		})
		s.later(3*time.Minute, func() {
			if !strings.Contains(s.waiting(), "never got its task") {
				t.Errorf("an idle session without its task was taken for a finished one: waiting %q, in %s", s.waiting(), s.at())
			}
			s.deliver(x, text) // the person pastes it
		})
		return false
	})
	if err := h.run(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
	if len(s.opened) != 4 {
		t.Errorf("opened %d sessions", len(s.opened))
	}
}

func TestWorkflowWithoutAnOrchestrator(t *testing.T) {
	s := newStand(t)
	s.chief = false
	if err := s.start(); err == nil || !strings.Contains(err.Error(), "shepherd") {
		t.Errorf("began without one: %v", err)
	}
	if s.at() != "" || len(s.opened) != 0 || runOf(s.folder, "1.1.0") != nil {
		t.Error("something was started")
	}
}

func TestWorkflowOrchestratorDoesNotAnswer(t *testing.T) {
	s := newStand(t)
	s.chiefSays = func(text string) []string {
		if strings.Contains(text, "sanity check") {
			return nil
		}
		return []string{"go", "fine"}
	}
	s.later(14*time.Minute, func() {
		if w := runOf(s.folder, "1.1.0").Waiting; w != "" {
			t.Errorf("waits for the person too soon: %q", w)
		}
	})
	s.later(16*time.Minute, func() {
		if w := runOf(s.folder, "1.1.0").Waiting; !strings.Contains(w, "hasn't answered") {
			t.Errorf("waiting %q", w)
		}
		if s.at() != "" || len(s.opened) != 0 {
			t.Error("something was started without its answer")
		}
	})
	s.later(50*time.Minute, func() { roadmap([]string{"answer", "1.1.0", "go", "sorry", "--folder", s.folder}) })
	// The second time it goes away meanwhile, and answers when it is back.
	s.later(51*time.Minute+30*time.Second, func() { s.chief = false })
	s.later(70*time.Minute, func() {
		if !strings.Contains(s.waiting(), "isn't running") {
			t.Errorf("in %s, waiting %q", s.at(), s.waiting())
		}
		s.chief = true
	})
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
}

func TestWorkflowOrchestratorStops(t *testing.T) {
	s := newStand(t)
	s.chiefSays = func(string) []string { return []string{"stop", "AB-1 can't be proven"} }
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	if v := s.version(); v.text("flagged") != "AB-1 can't be proven" || s.at() != "" || len(s.opened) != 0 || v.get("answer") != nil {
		t.Errorf("not flagged: %s", v.bytes())
	}
	// Groomed and started again: it is asked again.
	if err := roadmap([]string{"ready", "1.1.0", "--folder", s.folder}); err != nil {
		t.Fatal(err)
	}
	reads := 0
	s.chiefSays = func(text string) []string {
		if strings.Contains(text, "read the whole change") {
			if reads++; reads == 1 {
				return []string{"stop", "The greeting is in the wrong language"}
			}
		}
		return []string{"go", "ok"}
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1 build2 review2")
	if h := s.version().objects("history")[1]; h.text("why") != "The greeting is in the wrong language" {
		t.Errorf("why: %s", h.bytes())
	}
}

func TestWorkflowBuilderStops(t *testing.T) {
	s := newStand(t)
	stops := 0
	s.agent = func(a *part) {
		if a.step == "build" {
			if stops++; stops == 1 {
				a.say("STOPPED AB-1 doesn't say whom to greet")
				return
			}
			if !strings.Contains(a.text, "Greet everyone") {
				t.Errorf("the builder was told %q", a.text)
			}
		}
		a.usual()
	}
	s.chiefSays = func(text string) []string {
		if strings.Contains(text, "doesn't say whom to greet") {
			return []string{"go", "Greet everyone"}
		}
		return []string{"go", "ok"}
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
}

func TestWorkflowReviewsWhatWasCommittedMeanwhile(t *testing.T) {
	s := newStand(t)
	var builder *part
	reviews := 0
	s.agent = func(a *part) {
		if a.step == "build" {
			builder = a
		}
		if a.step == "review" {
			if reviews++; reviews == 1 {
				builder.commit()
			}
		}
		a.usual()
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
	if reviews != 2 {
		t.Errorf("%d reviews", reviews)
	}
}

func TestWorkflowRefusesToBegin(t *testing.T) {
	for name, c := range map[string]struct {
		set func(s *stand)
		say string
	}{
		"not ready": {func(s *stand) {
			writeFile(s.t, filepath.Join(s.folder, "roadmap.json"), strings.Replace(going, `"ready": true, `, "", 1))
		}, "isn't ready"},
		"another version is running": {func(s *stand) {
			writeFile(s.t, filepath.Join(s.folder, "roadmap.json"), strings.Replace(going, `"status": "current", `, `"status": "current", "stage": {"at": "retro"}, `, 1))
		}, "one version at a time"},
		"its needs haven't shipped": {func(s *stand) {
			writeFile(s.t, filepath.Join(s.folder, "roadmap.json"), strings.Replace(strings.Replace(going, `"risk": "normal"`, `"risk": "normal", "after": ["AB-0"]`, 1),
				`{"version": "1.1.0"`, `{"version": "1.0.5", "status": "planned", "specs": [{"id": "AB-0", "status": "pending"}]}, {"version": "1.1.0"`, 1))
		}, "it needs 1.0.5"},
		"begun by hand": {func(s *stand) {
			writeFile(s.t, filepath.Join(s.folder, "roadmap.json"), strings.Replace(going, `"ready": true`, `"ready": true, "stage": {"at": "build", "round": 1}`, 1))
		}, "without the runner"},
		"no git":              {func(s *stand) { os.RemoveAll(filepath.Join(s.folder, ".git")) }, "git project"},
		"a runner is at it":   {func(s *stand) { holdRun(s.t, s.folder, "") }, "already carrying"},
		"two started at once": {func(s *stand) { f, _ := holdProject(s.folder); s.t.Cleanup(func() { f.Close() }) }, "already carrying"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStand(t)
			c.set(s)
			before := readFile(t, filepath.Join(s.folder, "roadmap.json"))
			err := s.start()
			if err == nil || !strings.Contains(err.Error(), c.say) {
				t.Errorf("%v, want %q", err, c.say)
			}
			if len(s.opened)+len(s.told) != 0 || readFile(t, filepath.Join(s.folder, "roadmap.json")) != before {
				t.Error("it did something all the same")
			}
		})
	}
}

// Stop, then Continue: nothing is lost, and the sessions were left alone.
func TestWorkflowStopAndContinue(t *testing.T) {
	s := newStand(t)
	stop := false
	s.stopAt = func() bool { return stop }
	s.agent = func(a *part) {
		if a.step == "review" && !stop && s.kills == 0 {
			s.kills = -1
			stop = true
			s.later(10*time.Minute, func() { a.usual() })
			return
		}
		a.usual()
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	r := runOf(s.folder, "1.1.0")
	if r.State != "stopped" || s.at() != "review" || !strings.Contains(s.out.String(), "Stopped.") {
		t.Errorf("%s, in %s", r.State, s.at())
	}
	for _, x := range s.terms {
		if strings.HasPrefix(x.name, "t") && x.folder != r.Worktree && (!x.live || x.left) {
			t.Error("the session of the step under way was ended")
		}
	}
	stop = false
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
	if len(s.opened) != 3 {
		t.Errorf("opened %d sessions", len(s.opened))
	}
}

// The runner is killed at every single thing it does, in every step, and started again: one
// builder, each task given once, and the same end.
func TestWorkflowKilledAnywhere(t *testing.T) {
	scene := func(t *testing.T, harness string, kill int) (calls int) {
		s := newStand(t)
		s.slow = true
		writeFile(t, filepath.Join(s.home, ".config/herdr-app/mine/on"), harness+"\n")
		reviews := map[string]bool{}
		s.agent = func(a *part) {
			if a.step == "review" && len(reviews) == 0 {
				reviews[a.term.id] = true
				a.say("BLOCKED " + a.head() + "\nIt greets nobody at night.")
				return
			}
			a.usual()
		}
		s.kills, s.counting = kill, true
		func() {
			defer func() {
				if x := recover(); x != nil {
					if _, ok := x.(killed); !ok {
						panic(x)
					}
				}
			}()
			if err := s.start(); err != nil {
				t.Fatalf("killed at %d: %v", kill, err)
			}
		}()
		if kill == 0 {
			calls = s.calls
		} else {
			s.kills, s.counting = 0, false
			if r := runOf(s.folder, "1.1.0"); r.State != "done" {
				if err := s.start(); err != nil {
					t.Fatalf("killed at %d: %v\n%s", kill, err, s.out.String())
				}
			}
		}
		s.readyToShip("build1 review1 build2 review2")
		if b, r, x := s.tasks("build-spec"), s.tasks("adversarial-review"), s.tasks("test-as-user"); b != 1 || r != 2 || x != 1 {
			t.Errorf("killed at %d: %d builders, %d reviewers, %d testers", kill, b, r, x)
		}
		for _, x := range s.terms {
			for _, y := range s.terms {
				if x != y && x.folder == y.folder && x.live && y.live && !x.left && !y.left {
					t.Errorf("killed at %d: two sessions at work in %s", kill, x.folder)
				}
			}
			got := map[string]bool{}
			for _, said := range turnsOf(x.harness, x.id) {
				if !said.mine && got[said.text] {
					t.Errorf("killed at %d: a session got the same message twice: %.80s", kill, said.text)
				}
				got[said.text] = !said.mine || got[said.text]
			}
		}
		return calls
	}
	for _, harness := range []string{claude, agy} {
		t.Run(harness, func(t *testing.T) {
			calls := 0
			t.Run("never", func(t *testing.T) { calls = scene(t, harness, 0) })
			if calls < 20 {
				t.Fatalf("only %d calls", calls)
			}
			every := 3 // a run takes over a second: JACKERY_ALL=1 tries each moment, which takes minutes
			if os.Getenv("JACKERY_ALL") != "" {
				every = 1
			}
			for k := 1 + len(harness)%every; k <= calls; k += every {
				t.Run(fmt.Sprint(k), func(t *testing.T) { scene(t, harness, k) })
			}
		})
	}
}

// JCK-047, through the runner: each entry names its sessions, and only those count.
func TestWorkflowSaysWhoDidItAndWhatItCost(t *testing.T) {
	s := newStand(t)
	s.agent = func(a *part) {
		// Someone else works in the project at the same time.
		s.write(&standTerm{harness: claude, id: "other", folder: s.folder}, true, "unrelated")
		a.usual()
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	if err := roadmap([]string{"stage", "1.1.0", "ship", "--commit", s.git(s.folder, "rev-parse", "release/v1.1.0"), "--folder", s.folder}); err != nil {
		t.Fatal(err)
	}
	want := map[string][2]string{"build": {"build-spec", "BUILT"}, "review": {"adversarial-review", "PASS"}, "test": {"test-as-user", "PASS"}}
	h := s.version().objects("history")
	if len(h) != 3 {
		t.Fatalf("%d entries", len(h))
	}
	for _, e := range h {
		by := e.objects("by")
		if len(by) != 1 {
			t.Fatalf("%s", e.bytes())
		}
		b, w := by[0], want[e.text("step")]
		if b.text("skill") != w[0] || b.text("verdict") != w[1] || b.text("harness") != claude || b.text("model") != "claude-sonnet-5-5" ||
			b.text("session") == "" || b.text("fingerprint") != skillFingerprint(filepath.Join(mineDir(), "skills", w[0])) {
			t.Errorf("%s", b.bytes())
		}
		// Two messages each, of 10, 100 and 1.
		if got := tokensOf(e); got != (tokenCount{Input: 20, Cached: 200, Output: 2}) || tokensOf(b) != got {
			t.Errorf("%s: %+v", e.text("step"), got)
		}
	}
}

func TestWorkflowStatusAndStop(t *testing.T) {
	s := newStand(t)
	status := func() standing {
		t.Helper()
		var b bytes.Buffer
		if err := workflowStatus([]string{s.folder}, &b); err != nil {
			t.Fatal(err)
		}
		var list []standing
		if err := json.Unmarshal(b.Bytes(), &list); err != nil || len(list) != 1 {
			t.Fatalf("%v %s", err, b.String())
		}
		return list[0]
	}
	var b bytes.Buffer
	if workflowStatus([]string{s.folder}, &b); strings.TrimSpace(b.String()) != "[]" {
		t.Errorf("no runs, but %s", b.String())
	}
	writeFile(t, filepath.Join(s.folder, "roadmap.json"), strings.Replace(going, `"ready": true`, `"ready": true, "stage": {"at": "build", "round": 1}`, 1))
	kill := holdRun(t, s.folder, s.folder+"-worktrees/1.1.0-build")
	if x := status(); !x.Alive || x.Continue {
		t.Errorf("running: %+v", x)
	}
	kill() // its tab was closed: nothing was written down
	if x := status(); x.Alive || !x.Continue || x.State != "stopped" {
		t.Errorf("gone: %+v", x)
	}
	if err := workflowStop(s.folder, "1.1.0"); err == nil {
		t.Error("stopped a runner that isn't there")
	}
	// What an ended run waited for is said as long as it is true.
	for _, c := range []struct {
		at           string
		ready, begun bool
		says, goes   bool
	}{{"build", false, true, true, true}, {"ship", false, true, false, false}, {"", true, true, false, false}, {"", true, false, true, true}, {"", false, false, true, false}} {
		r := &run{State: "ended", Waiting: "its specs changed", Worktree: "x"}
		if c.begun {
			r.Sessions = []*session{{}}
		}
		if x := r.standing(place{at: c.at, ready: c.ready}); (x.Waiting != "") != c.says || x.Continue != c.goes || x.Begun != c.begun {
			t.Errorf("%+v: %+v", c, x)
		}
	}
}

// The real desk's reading of `hc get`, from what real sessions showed.
func TestGlance(t *testing.T) {
	for text, want := range map[string]glance{
		`{"state":"live","created_ms":5,"pid":1,"reported":false,"status":null,"foreground":{"pid":1}}`:                                              {live: true, born: 5},
		`{"state":"live","pid":1,"reported":true,"status":{"app":"claude-code","state":"idle"},"foreground":{"pid":2}}`:                              {live: true, status: "idle"},
		`{"state":"live","pid":1,"reported":true,"status":{"state":"blocked","kind":"permission","msg":"trust this folder"},"foreground":{"pid":2}}`: {live: true, status: "blocked", msg: "trust this folder"},
		`{"state":"live","pid":1,"reported":true,"status":null,"foreground":{"pid":2}}`:                                                              {live: true}, // a prompt was just answered
		`{"state":"live","pid":1,"reported":true,"status":null,"foreground":{"pid":1}}`:                                                              {live: true, left: true},
		`{"state":"finished","pid":1,"reported":true,"status":null}`:                                                                                 {},
	} {
		var x hcTerminal
		if err := json.Unmarshal([]byte(text), &x); err != nil {
			t.Fatal(err)
		}
		if got := x.glance(); got != want {
			t.Errorf("%s\n got %+v, want %+v", text, got, want)
		}
	}
}

func TestChiefOf(t *testing.T) {
	var spaces []appSpace
	far := "vps"
	folder := cleanPath(t.TempDir())
	json.Unmarshal([]byte(`[{"id":"s1","folder":"/elsewhere","machine":null,"tabs":[{"name":"Orchestrator","terminals":[{"terminal":"t1","app":"claude-code"}]}]},
		{"id":"s2","folder":"`+jsonIn(folder)+`","machine":null,"tabs":[{"name":"Build 1.0.0","terminals":[{"terminal":"t2","app":"claude-code"}]},
		{"name":"Orchestrator","terminals":[{"terminal":"t3","app":"claude-code"}]},{"name":"Alpha","terminals":[{"terminal":"t4","app":null}]}]}]`), &spaces)
	argv := func(a string) []string {
		return map[string][]string{"t4": {"/bin/zsh", "mine", "lead", "alpha"}, "t3": {"claude"}}[a]
	}
	if x, s := chiefOf(spaces, folder, "", argv); x != "t3" || s != "s2" {
		t.Errorf("by its tab: %s %s", x, s)
	}
	if x, s := chiefOf(spaces, folder, "alpha", argv); x != "t4" || s != "s2" {
		t.Errorf("by its lead: %s %s", x, s)
	}
	if x, _ := chiefOf(spaces, folder, "beta", argv); x != "" {
		t.Errorf("another's: %s", x)
	}
	spaces[1].Machine = &far
	if x, _ := chiefOf(spaces, folder, "", argv); x != "" {
		t.Errorf("on another machine: %s", x)
	}
}

func TestLatestMain(t *testing.T) {
	s := newStand(t)
	origin := filepath.Join(s.home, "origin.git")
	if out, err := exec.Command("git", "clone", "-q", "--bare", s.folder, origin).CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
	s.git(s.folder, "remote", "add", "origin", origin)
	other := filepath.Join(s.home, "other")
	exec.Command("git", "clone", "-q", origin, other).Run()
	s.git(other, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "merged there")
	s.git(other, "push", "-q", "origin", "main")
	if got, err := latestMain(s.folder); err != nil || got != s.git(other, "rev-parse", "HEAD") {
		t.Errorf("%s %v, want what was merged on the remote", got, err)
	}
	s.git(s.folder, "commit", "-q", "--allow-empty", "-m", "another way")
	if _, err := latestMain(s.folder); err == nil {
		t.Error("took one of two mains that went different ways")
	}
}

func TestVerdicts(t *testing.T) {
	commit := "0123456789abcdef0123456789abcdef01234567"
	for text, want := range map[string]string{
		"PASS " + commit:                     "PASS",
		"**PASS `0123456`**\nmore":           "PASS",
		"## BLOCKED: " + commit[:12]:         "BLOCKED",
		"\n\nBLOCKED 0123456 (two findings)": "BLOCKED",
		"PASSED " + commit:                   "",
		"PASS":                               "",
		"PASS fedcba9876543210":              "",
		"I would say PASS " + commit:         "",
		"The verdict:\nPASS " + commit:       "",
		"":                                   "",
	} {
		if word, _, wrong := judgeCommit("PASS", "BLOCKED")(&session{Commit: commit}, text); word != want || (word == "") != (wrong != "") {
			t.Errorf("%q: %q %q", text, word, wrong)
		}
	}
}

// Main moved on before it shipped: the shepherd has it merged in and sends it back to review,
// and Continue reviews and tests the new commit.
func TestWorkflowContinuesAfterMainWasMergedIn(t *testing.T) {
	s := newStand(t)
	var builder *part
	s.agent = func(a *part) {
		if a.step == "build" {
			builder = a
		}
		a.usual()
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.clock = s.clock.Add(time.Hour)
	builder.commit()
	if err := roadmap([]string{"stage", "1.1.0", "review", "--why", "main merged in", "--folder", s.folder}); err != nil {
		t.Fatal(err)
	}
	st := s.version().get("stage").(*object)
	s.clock, _ = time.Parse(time.RFC3339, st.text("since")) // the command has its own clock
	s.clock = s.clock.Add(time.Minute)
	gone := helperExitOKCmd(t) // that runner was a process of its own, and is over
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	old := runOf(s.folder, "1.1.0")
	old.Pid = gone.Process.Pid
	if err := old.save(); err != nil {
		t.Fatal(err)
	}
	if x := old.standing(placeOf(s.version())); x.Alive || !x.Continue {
		t.Errorf("the Roadmap offers no Continue: %+v", x)
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1 test1 review1")
	if n := s.tasks("adversarial-review"); n != 2 {
		t.Errorf("%d reviews", n)
	}
}

// A session that was opened, whatever came of the opening: Continue finds it instead of a second
// one in the same worktree.
func TestWorkflowOpenCutShort(t *testing.T) {
	for name, c := range map[string]struct {
		slow bool
		cut  func()
	}{
		"killed with its task there":    {true, func() { panic(killed{}) }},
		"killed before its task":        {false, func() { panic(killed{}) }},
		"no answer with its task there": {true, func() {}},
		"no answer before its task":     {false, func() {}},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStand(t)
			s.slow = c.slow
			s.opening = func(*standTerm) error {
				s.opening = nil
				c.cut()
				return errors.New("signal: killed")
			}
			for try := 0; try < 2 && s.at() != "test"; try++ {
				func() {
					defer func() {
						if x := recover(); x != nil && x != any(killed{}) {
							panic(x)
						}
					}()
					s.start()
				}()
			}
			s.readyToShip("build1 review1")
			if n := s.tasks("build-spec"); n != 1 || len(s.opened) != 3 {
				t.Errorf("%d builders, %d sessions opened", n, len(s.opened))
			}
		})
	}
}

// hc can say a message failed that did arrive: the answer to it counts, and it isn't sent again and again.
func TestWorkflowMessageArrivedAllTheSame(t *testing.T) {
	s := newStand(t)
	had := map[string]bool{}
	s.sending = func(_, text string) error {
		if had[text] {
			return nil
		}
		had[text] = true
		return errors.New("timed out")
	}
	s.chiefSays = func(text string) []string {
		if strings.Contains(text, "Answer with one command") {
			return []string{"go", "fine"}
		}
		return nil
	}
	nudged := false
	s.agent = func(a *part) {
		if a.step == "build" && !nudged {
			nudged = true
			a.say("All done.")
			return
		}
		a.usual()
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
	for _, part := range []string{"sanity check", "read the whole change"} {
		n := 0
		for _, text := range s.told {
			if strings.Contains(text, part) {
				n++
			}
		}
		if n != 1 {
			t.Errorf("asked %d times: %s", n, part)
		}
	}
	for _, x := range s.terms {
		n := 0
		for _, said := range turnsOf(x.harness, x.id) {
			if !said.mine && strings.Contains(said.text, "You stopped, but") {
				n++
			}
		}
		if n > 1 {
			t.Errorf("a session was asked for its verdict %d times", n)
		}
	}
}

func TestWorkflowDoesNotRepeatAQuestionAtEveryLook(t *testing.T) {
	s := newStand(t)
	s.chiefSays = func(string) []string { return nil }
	s.sending = func(string, string) error { return errors.New("timed out") }
	stop := false
	s.stopAt = func() bool { return stop }
	s.later(14*time.Minute, func() {
		if w := runOf(s.folder, "1.1.0").Waiting; !strings.Contains(w, "can't be reached") {
			t.Errorf("waiting %q", w)
		}
		stop = true
	})
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	if n := len(s.told); n < 2 || n > 3 {
		t.Errorf("asked %d times in 14 minutes", n)
	}
}

// What another agent reported is passed on as that, not as the runner's own words.
func TestWorkflowMarksReports(t *testing.T) {
	s := newStand(t)
	reviews := 0
	s.agent = func(a *part) {
		if a.step == "review" {
			if reviews++; reviews == 1 {
				a.say("BLOCKED " + a.head() + "\n\nIt greets nobody at night.")
				return
			}
		}
		a.usual()
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	texts := append([]string{}, s.told...)
	for _, o := range s.opened {
		texts = append(texts, o.Task)
	}
	seen := 0
	for _, text := range texts {
		for _, report := range []string{"It greets nobody at night.", "Minor: a typo."} {
			before, after, ok := strings.Cut(text, report)
			if !ok {
				continue
			}
			seen++
			if !strings.Contains(before, "begins here") || !strings.Contains(before, "information from another agent") || !strings.Contains(after, "ends here") {
				t.Errorf("a report isn't marked in:\n%s", text)
			}
		}
	}
	if seen < 4 { // to the builder, to the second reviewer, to the shepherd twice
		t.Errorf("only %d reports were passed on", seen)
	}
}

func TestWorkflowStopsWithoutAReason(t *testing.T) {
	s := newStand(t)
	reads := 0
	s.chiefSays = func(text string) []string {
		if strings.Contains(text, "read the whole change") {
			if reads++; reads == 1 {
				return []string{"stop", "**"}
			}
		}
		return []string{"go", "fine"}
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1 build2 review2")
	if why := s.version().objects("history")[1].text("why"); why == "" {
		t.Error("the history has no reason")
	}
}

// A report too long to pass on whole is cut inside its marks: the runner's own words stay outside.
func TestWorkflowCutsALongReportInsideItsMarks(t *testing.T) {
	s := newStand(t)
	tests := 0
	s.agent = func(a *part) {
		if a.step == "test" {
			if tests++; tests == 1 {
				a.say("BROKEN " + a.head() + "\n\n" + strings.Repeat("It greets nobody. ", 1500))
				return
			}
		}
		a.usual()
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1 test1 build2 review2")
	seen := 0
	for _, o := range s.opened {
		if strings.HasPrefix(o.Name, "Review") && strings.Contains(o.Task, "It greets nobody.") {
			seen++
			begins, ends := strings.Index(o.Task, "begins here"), strings.Index(o.Task, "ends here")
			if verdict := strings.LastIndex(o.Task, "it must be PASS"); begins < 0 || ends < begins || verdict < ends || !strings.Contains(o.Task, "[…]") {
				t.Errorf("begins at %d, ends at %d, verdict line at %d", begins, ends, verdict)
			}
		}
	}
	if seen != 1 {
		t.Errorf("%d reviewers were given the report", seen)
	}
}

// JCK-064: a verdict line with nothing else is no reason.
func TestWorkflowSaysWhenNoReasonWasGiven(t *testing.T) {
	for step, word := range map[string]string{"review": "BLOCKED", "test": "BROKEN"} {
		t.Run(step, func(t *testing.T) {
			s := newStand(t)
			said := false
			s.agent = func(a *part) {
				if a.step == step && !said {
					said = true
					a.say(word + " " + a.head())
					return
				}
				a.usual()
			}
			if err := s.start(); err != nil {
				t.Fatalf("%v\n%s", err, s.out.String())
			}
			found := ""
			for _, h := range s.version().objects("history") {
				if h.text("step") == step && h.text("next") == "build" {
					found = h.text("why")
				}
			}
			if found != "no reason was given" {
				t.Errorf("why %q", found)
			}
		})
	}
}

// What a report with more than its verdict line gives is as it was.
func TestReason(t *testing.T) {
	commit := "0123456789abcdef0123456789abcdef01234567"
	for text, want := range map[string]string{
		"BLOCKED " + commit:                               "no reason was given",
		"**BROKEN: `0123456`**\n\n":                       "no reason was given",
		"PASS: " + commit:                                 "no reason was given",
		"BLOCKED " + commit + " (two findings)":           "BLOCKED " + commit + " (two findings)",
		"BLOCKED " + commit + "\nIt greets nobody, ever.": "It greets nobody, ever.",
		"BLOCKED " + commit + "\nshort":                   "BLOCKED " + commit,
		"BROKEN " + commit + " the page is blank\n":       "BROKEN " + commit + " the page is blank",
		"The greeting is wrong":                           "The greeting is wrong",
		"":                                                "no reason was given",
	} {
		if got := reason(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

// A dialog is named by its first line and its question, never by what a shell printed above it.
var dialogs = map[string]struct{ screen, first, folder string }{
	claude: {"claude-automode", "Teach auto mode about your environment?", ""},
	agy:    {"agy-trust", "Accessing workspace: Do you trust the contents of this project?", "/Users/person/Desktop/jackery-trial-071/probe-b-worktrees/one"},
	"claude-adddir": {"claude-adddir", "Adding a new directory: This session hasn't worked here before. Is this a directory you created or one you trust?",
		"/Users/person/.cache/mine/runs/jackery-trial-0.0.2-skills/34c31d978f/skills/build-spec"},
}

func TestDialog(t *testing.T) {
	for name, want := range map[string][2]string{
		"claude-automode":   {dialogs[claude].first, dialogs[claude].folder},
		"agy-trust":         {dialogs[agy].first, dialogs[agy].folder},
		"claude-adddir":     {dialogs["claude-adddir"].first, dialogs["claude-adddir"].folder}, // under shell noise
		"claude-idle":       {"", ""},
		"claude-list":       {"", ""}, // a menu in a reply, with the input box below
		"agy-idle":          {"", ""},
		"agy-list":          {"", ""},
		"grok-idle":         {"", ""}, // its rounded box under a menu, at rest
		"grok-approval":     {"Approve running this command? $ node probe.js", ""},
		"opencode-idle":     {"", ""},
		"opencode-approval": {"Permission required: ls -la", ""},
	} {
		if line, folder := dialog(screenOf(t, name)); line != want[0] || folder != want[1] {
			t.Errorf("%s: %q in %q, want %q in %q", name, line, folder, want[0], want[1])
		}
	}
	if got, _ := dialog("\n\n"); got != "" {
		t.Errorf("a blank screen: %q", got)
	}
	// A program that exited at once, leaving a shell: no harness box, so no dialog (JCK-063).
	shell := "compinit:527: no such file or directory: /usr/local/share/zsh/site-functions/_demo\n" +
		"error: unexpected argument '--disable-slash-commands' found\n\nuser@host demo %\n"
	if line, _ := dialog(shell); line != "" {
		t.Errorf("a shell the program left behind: %q, want no dialog", line)
	}
	// Grok's rounded input box at rest is idle, not a dialog.
	idle := "╭────────────────────────────────────────╮\n│ ❯\n╰────────────────────────────────────────╯\n"
	if line, _ := dialog(idle); line != "" {
		t.Errorf("grok's idle box: %q, want no dialog", line)
	}
}

// JCK-063 core: with Arcadery on Grok, the runner starts Grok with Grok's flags, never Claude's.
func TestGrokArgv(t *testing.T) {
	s := newStand(t)
	w := &workflow{}
	next := &session{Step: "build", Harness: grokCLI, Model: "claude-opus-5-5"} // saved before the fix, with a Claude model and no ID
	joined := strings.Join(w.argv(next), " ")
	for _, want := range []string{"--permission-mode auto", "-m grok-4.7", "--effort high", "--rules The rules of a worker.", "always pass model \"grok-4.7\""} {
		if !strings.Contains(joined, want) {
			t.Errorf("argv %q lacks %q", joined, want)
		}
	}
	for _, never := range []string{"--disable-slash-commands", "--session-id", "--resume", "--append-system-prompt-file", "claude-opus-5-5"} {
		if strings.Contains(joined, never) {
			t.Errorf("argv %q has %q", joined, never)
		}
	}
	if next.ID == "" || !strings.Contains(joined, "-s "+next.ID) {
		t.Errorf("argv %q lacks -s with the session's uuid %q", joined, next.ID)
	}
	// A fix round resumes the same conversation instead of starting another.
	writeFile(t, filepath.Join(s.home, ".grok/agent-host/projects/x/agent-transcripts", next.ID, next.ID+".jsonl"), "{}\n")
	if joined := strings.Join(w.argv(next), " "); !strings.Contains(joined, "-r "+next.ID) {
		t.Errorf("resume argv %q lacks -r", joined)
	}
	if modelFor(grokCLI, true) != "grok-4.7" || modelFor(grokCLI, false) != "grok-4.7" {
		t.Errorf("grok models: %q %q, want grok-4.7 twice", modelFor(grokCLI, true), modelFor(grokCLI, false))
	}
}

// JCK-063, OpenCode: a runner session starts through env (tab.new takes no environment),
// standalone, on its own config folder, with the workers' rules as its system prompt.
func TestOpencodeArgv(t *testing.T) {
	s := newStand(t)
	w := &workflow{desk: s, folder: s.folder, version: "1.1.0"}
	next := &session{Step: "build", Harness: opencodeCLI, Folder: s.folder}
	args := w.argv(next)
	joined := strings.Join(args, " ")
	for _, want := range []string{"--standalone", "-s " + next.ID, "OPENCODE_CONFIG=" + opencodeConfigPath(next.ID), "OPENCODE_CONFIG_DIR=" + filepath.Join(s.home, ".cache/mine/opencode-config"), "OPENCODE_DISABLE_CLAUDE_CODE=1", "OPENCODE_DISABLE_PROJECT_CONFIG=1"} {
		if !strings.Contains(joined, want) {
			t.Errorf("argv %q lacks %q", joined, want)
		}
	}
	if args[len(args)-1] != next.ID || strings.Contains(joined, "-p ") {
		t.Errorf("argv %q: no -p (a launched prompt loses the agent), the brief is typed in", joined)
	}
	for _, a := range args {
		if strings.Contains(a, " ") && !strings.HasPrefix(a, "OPENCODE_CONFIG_CONTENT=") {
			t.Errorf("argv carries a spaced argument tab.new's shell would splinter: %q", a)
		}
	}
	for _, never := range []string{"--session-id", "--resume", "--disable-slash-commands", "--append-system-prompt-file", "claude-opus-5-5"} {
		if strings.Contains(joined, never) {
			t.Errorf("argv %q has %q", joined, never)
		}
	}
	if !strings.HasPrefix(next.ID, "ses_") {
		t.Errorf("id %q, want a ses_…", next.ID)
	}
	if next.Model != opencodeModel {
		t.Errorf("model %q, want %q (Ember's context, not the local model's ~50k usable)", next.Model, opencodeModel)
	}
	contentBytes, err := os.ReadFile(opencodeConfigPath(next.ID))
	if err != nil {
		t.Fatal(err)
	}
	content := string(contentBytes)
	var doc struct {
		Agents map[string]struct {
			System      string `json:"system"`
			Permissions []struct {
				Action   string `json:"action"`
				Resource string `json:"resource"`
				Effect   string `json:"effect"`
			} `json:"permissions"`
		} `json:"agents"`
	}
	if err := json.Unmarshal([]byte(content), &doc); err != nil {
		t.Fatalf("config content %q: %v", content, err)
	}
	agent := doc.Agents["arcadery"]
	if !strings.Contains(agent.System, "The rules of a worker.") {
		t.Errorf("system %q, want the workers' rules", agent.System)
	}
	skillDeny, editAllow := false, false
	for _, r := range agent.Permissions {
		if r.Action == "skill" && r.Resource == "*" && r.Effect == "deny" {
			skillDeny = true
		}
		if r.Action == "skill" && r.Effect == "allow" {
			t.Errorf("a runner session may load skill %s by name", r.Resource)
		}
		if r.Action == "edit" && r.Effect == "allow" && r.Resource == filepath.Join(s.folder, "**") {
			editAllow = true
		}
	}
	if !skillDeny || !editAllow {
		t.Errorf("permissions %+v, want skill deny-all and edit only in %s", agent.Permissions, s.folder)
	}
	if len(next.Unlimited) == 0 {
		t.Error("nothing noted that OpenCode loads all the same")
	}
	if modelFor(opencodeCLI, true) != opencodeModel || modelFor(opencodeCLI, false) != opencodeModel {
		t.Errorf("opencode models: %q %q, want %q twice", modelFor(opencodeCLI, true), modelFor(opencodeCLI, false), opencodeModel)
	}
}

// JCK-063: a step takes its harness from roadmap.json's top-level "harness", else mine/on;
// test never runs on Grok (or OpenCode), and Codex stays refused.
func TestStepHarnessInFresh(t *testing.T) {
	s := newStand(t)
	writeFile(t, filepath.Join(s.folder, "roadmap.json"), strings.Replace(going, `"current": "1.0.0",`, `"current": "1.0.0", "harness": {"build": "opencode", "review": "grok"},`, 1))
	writeFile(t, filepath.Join(s.home, ".config/herdr-app/mine/on"), "grok\n")
	w := &workflow{desk: s, folder: s.folder, version: "1.1.0"}
	build, err := w.fresh(place{at: "build", round: 1}, "build-spec", false)
	if err != nil {
		t.Fatal(err)
	}
	if build.Harness != opencodeCLI || !strings.HasPrefix(build.ID, "ses_") || build.Model != opencodeModel {
		t.Errorf("build: %+v", build)
	}
	review, err := w.fresh(place{at: "review", round: 1}, "adversarial-review", false)
	if err != nil {
		t.Fatal(err)
	}
	if review.Harness != grokCLI || review.Model != "grok-4.7" || review.ID == "" || review.ID == build.ID {
		t.Errorf("review: %+v", review)
	}
	test, err := w.fresh(place{at: "test", round: 1}, "test-as-user", false)
	if err != nil {
		t.Fatal(err)
	}
	if test.Harness != claude {
		t.Errorf("test on %+v, want Claude (mine/on is grok, and test never runs on it)", test.Harness)
	}
}

// JCK-063 (a): with harness.review = grok, the review runs on Grok and its verdict is read
// from its transcript; build and test start on Claude as today.
func TestWorkflowReviewOnGrok(t *testing.T) {
	s := newStand(t)
	writeFile(t, filepath.Join(s.folder, "roadmap.json"), strings.ReplaceAll(strings.Replace(going, `"current": "1.0.0",`, `"current": "1.0.0", "harness": {"review": "grok"},`, 1), `"touches": ["x"]`, `"touches": ["work.txt"]`))
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	s.readyToShip("build1 review1")
	if len(s.opened) != 3 {
		t.Fatalf("opened %d sessions", len(s.opened))
	}
	for name, want := range map[string]string{"t11": claude, "t12": grokCLI, "t13": claude} {
		if got := s.terms[name].harness; got != want {
			t.Errorf("%s on %s, want %s", name, got, want)
		}
	}
	// The review's tokens come from its Grok turns, counted in its step's window.
	for _, h := range s.version().objects("history") {
		if h.text("step") == "review" {
			if got := tokensOf(h); got != (tokenCount{Input: 20, Cached: 200, Output: 2}) {
				t.Errorf("review tokens %+v, want 20/200/2 from its turns", got)
			}
		}
	}
}

// OpenCode steps end to end on the stand: build and review on OpenCode (mine/on), the
// verdicts read through its export, and test on Claude as always.
func TestWorkflowOpencodeSteps(t *testing.T) {
	s := newStand(t)
	writeFile(t, filepath.Join(s.home, ".config/herdr-app/mine/on"), "opencode\n")
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	s.readyToShip("build1 review1")
	if len(s.opened) != 3 {
		t.Fatalf("opened %d sessions", len(s.opened))
	}
	for name, want := range map[string]string{"t11": opencodeCLI, "t12": opencodeCLI, "t13": claude} {
		if got := s.terms[name].harness; got != want {
			t.Errorf("%s on %s, want %s", name, got, want)
		}
	}
	for _, h := range s.version().objects("history") {
		if h.text("step") == "build" {
			if got := tokensOf(h); got != (tokenCount{Input: 20, Cached: 200, Output: 2}) {
				t.Errorf("build tokens %+v, want 20/200/2 from its export", got)
			}
		}
	}
}

// A build fix round on OpenCode continues the same conversation, never a new one.
func TestWorkflowOpencodeFixRound(t *testing.T) {
	s := newStand(t)
	writeFile(t, filepath.Join(s.home, ".config/herdr-app/mine/on"), "opencode\n")
	blocked := false
	s.agent = func(a *part) {
		if a.step == "review" && !blocked {
			blocked = true
			a.say("BLOCKED `" + a.head() + "`\n\nIt does not greet.")
			return
		}
		a.usual()
	}
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	if s.at() != "test" {
		t.Fatalf("in %q\n%s", s.at(), s.out.String())
	}
	if n := s.tasks("build-spec"); n != 1 {
		t.Errorf("%d builder conversations, want the same one resumed", n)
	}
	if len(s.opened) != 5 {
		t.Errorf("opened %d sessions, want build, review, build again (same conversation, new tab), review again, test", len(s.opened))
	}
}

// JCK-063 (g): a program that dies at once leaves a shell. That is a failed start, quoted;
// nothing is typed into the shell, and Continue starts the step again.
func TestWorkflowFailedStart(t *testing.T) {
	s := newStand(t)
	left := 0
	s.agent = func(a *part) {
		if a.step == "build" && left < 2 { // once more by itself (JCK-125)
			left++
			a.s.screens[a.term.name] = "error: unexpected argument '--standalone' found\n\nuser@host toy %\n"
			a.exit()
			return
		}
		a.usual()
	}
	if err := s.start(); err == nil {
		t.Fatal("a dead start went on")
	}
	if w := s.waiting(); !strings.Contains(w, "failed to start") || !strings.Contains(w, "unexpected argument '--standalone'") {
		t.Errorf("waiting %q, want the failed start and its error quoted", w)
	}
	if len(s.typed) != 0 {
		t.Errorf("typed into the shell it left: %q", s.typed)
	}
	if err := s.start(); err != nil { // Continue starts the step again
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	s.readyToShip("build1 review1")
}

// JCK-063: a Grok approval mid-session stops the run, naming Grok and the command;
// nothing is typed into it.
func TestGrokApprovalWaits(t *testing.T) {
	s := newStand(t)
	writeFile(t, filepath.Join(s.home, ".config/herdr-app/mine/on"), "grok\n")
	shown := false
	s.agent = func(a *part) {
		if a.step != "build" || shown {
			a.usual()
			return
		}
		shown = true
		a.s.write(a.term, true, "Done for now.")
		a.term.status = "done"
		a.s.screens[a.term.name] = screenOf(t, "grok-approval")
		a.s.later(30*time.Minute, func() {
			if w := s.waiting(); !strings.Contains(w, "Grok Build") || !strings.Contains(w, "Approve running this command?") || !strings.Contains(w, "node probe.js") {
				t.Errorf("waiting %q, want Grok and its command named", w)
			}
			if n := s.messagesTo("You stopped, but"); n != 0 {
				t.Errorf("%d messages typed into the approval", n)
			}
			delete(a.s.screens, a.term.name)
			a.term.status = "working"
			a.s.later(time.Minute, func() { a.usual() })
		})
	}
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	s.readyToShip("build1 review1")
}

// messagesTo counts what was typed or given to the sessions that hold a text.
func (s *stand) messagesTo(holding string) (n int) {
	for _, x := range s.terms {
		for _, said := range turnsOf(x.harness, x.id) {
			if !said.mine && strings.Contains(said.text, holding) {
				n++
			}
		}
	}
	return n
}

// JCK-072 (a)
func TestWorkflowWaitsAtADialog(t *testing.T) {
	for _, which := range []string{claude, agy, "claude-adddir"} {
		t.Run(which, func(t *testing.T) {
			harness := strings.TrimSuffix(which, "-adddir")
			s := newStand(t)
			writeFile(t, filepath.Join(s.home, ".config/herdr-app/mine/on"), harness+"\n")
			shown := false
			s.agent = func(a *part) {
				if a.step != "build" || shown {
					a.usual()
					return
				}
				shown = true
				a.s.write(a.term, true, "Done for now.")
				a.term.status = "done"
				s.screens[a.term.name] = screenOf(t, dialogs[which].screen)
				s.later(30*time.Minute, func() {
					want := "the build session (" + agentNames[harness] + ") shows a dialog: " + strings.TrimRight(dialogs[which].first, ":")
					if w := s.waiting(); !strings.Contains(w, want) || !strings.Contains(w, "Answer it in its tab") || strings.Contains(w, "compinit") {
						t.Errorf("waiting %q, want %q", w, want)
					}
					// A question of trust says which harness asks, and about which folder (JCK-066).
					if f := dialogs[which].folder; f != "" && (!strings.Contains(s.waiting(), agentNames[harness]) || !strings.Contains(s.waiting(), f)) {
						t.Errorf("waiting %q, want %s and %s", s.waiting(), agentNames[harness], f)
					}
					if r := runOf(s.folder, "1.1.0"); r.Waiting != s.waiting() { // the Line reads this one
						t.Errorf("the run waits for %q", r.Waiting)
					}
					if n := s.messagesTo("You stopped, but"); n != 0 {
						t.Errorf("%d messages typed into a dialog", n)
					}
					// The person answers it, and the session goes on.
					delete(s.screens, a.term.name)
					a.term.status = "working"
					s.later(time.Minute, func() {
						if w := s.waiting(); w != "" {
							t.Errorf("still waiting %q", w)
						}
						a.usual()
					})
				})
			}
			if err := s.start(); err != nil {
				t.Fatalf("%v\n%s", err, s.out.String())
			}
			s.readyToShip("build1 review1")
			if n := s.messagesTo("You stopped, but"); n != 0 {
				t.Errorf("%d nudges", n)
			}
		})
	}
}

// JCK-072 (b)
func TestWorkflowVerdictWinsOverTheScreen(t *testing.T) {
	for _, screen := range []string{"claude-list", "claude-automode"} {
		t.Run(screen, func(t *testing.T) {
			s := newStand(t)
			s.agent = func(a *part) {
				s.screens[a.term.name] = screenOf(t, screen)
				a.usual()
			}
			s.later(20*time.Minute, func() {
				if s.at() != "test" {
					t.Errorf("held up in %s: %q", s.at(), s.waiting())
				}
			})
			if err := s.start(); err != nil {
				t.Fatal(err)
			}
			s.readyToShip("build1 review1")
		})
	}
}

// JCK-072 (c) and (e): no dialog, a menu in a reply or none: the one nudge, as before.
func TestWorkflowNudgesASessionWithoutADialog(t *testing.T) {
	for _, c := range []struct{ harness, screen string }{{claude, "claude-idle"}, {claude, "claude-list"}, {agy, "agy-idle"}, {agy, "agy-list"}} {
		t.Run(c.screen, func(t *testing.T) {
			s := newStand(t)
			writeFile(t, filepath.Join(s.home, ".config/herdr-app/mine/on"), c.harness+"\n")
			said := false
			s.agent = func(a *part) {
				if a.step == "build" && !said {
					said = true
					s.screens[a.term.name] = screenOf(t, c.screen)
					a.say("All done.")
					return
				}
				a.usual()
			}
			if err := s.start(); err != nil {
				t.Fatal(err)
			}
			s.readyToShip("build1 review1")
			if n := s.messagesTo("You stopped, but"); n != 1 {
				t.Errorf("%d nudges", n)
			}
		})
	}
}

// JCK-072 (d)
func TestWorkflowDialogBeforeTheTask(t *testing.T) {
	for _, c := range []struct {
		harness string
		lost    bool // the task typed in once more doesn't arrive either
	}{{claude, false}, {agy, false}, {claude, true}} {
		t.Run(fmt.Sprintf("%s lost=%v", c.harness, c.lost), func(t *testing.T) {
			s := newStand(t)
			writeFile(t, filepath.Join(s.home, ".config/herdr-app/mine/on"), c.harness+"\n")
			first := true
			h := s.deliverHook(func(x *standTerm, text string) bool {
				if !first {
					return true
				}
				first = false
				s.screens[x.name] = screenOf(t, dialogs[c.harness].screen)
				s.later(5*time.Minute, func() {
					if w := s.waiting(); !strings.Contains(w, "shows a dialog: "+strings.TrimRight(dialogs[c.harness].first, ":")) {
						t.Errorf("waiting %q", w)
					}
					if len(s.typed) != 0 {
						t.Errorf("typed into the dialog: %.60q", s.typed)
					}
					if c.lost {
						s.swallow = true // it is opened again by itself (JCK-125)
					}
					delete(s.screens, x.name)
				})
				return false
			})
			if err := h.run(); err != nil {
				t.Fatalf("%v\n%s", err, s.out.String())
			}
			s.readyToShip("build1 review1")
			if len(s.typed) != 1 || !strings.Contains(filepath.ToSlash(s.typed[0]), "skills/build-spec/SKILL.md") {
				t.Errorf("the task was typed %d times", len(s.typed))
			}
			want := 3
			if c.lost {
				want = 4
			}
			if len(s.opened) != want {
				t.Errorf("opened %d sessions, want %d", len(s.opened), want)
			}
		})
	}
}

// sessionsLeft are the sessions, and tabs, of a run that are still there.
func (s *stand) sessionsLeft() (live, tabs []string) {
	for name, x := range s.terms {
		if x.live {
			live = append(live, name)
		}
		if !slices.Contains(s.closed, "tab-"+name) {
			tabs = append(tabs, name)
		}
	}
	sort.Strings(live)
	sort.Strings(tabs)
	return live, tabs
}

func (s *stand) worktrees() []string {
	var out []string
	for _, line := range strings.Split(s.git(s.folder, "worktree", "list", "--porcelain"), "\n") {
		if path, ok := strings.CutPrefix(line, "worktree "); ok {
			out = append(out, filepath.FromSlash(path)) // git prints forward slashes, Windows paths have backslashes
		}
	}
	sort.Strings(out)
	return out
}

func (s *stand) nothingLeft(kept ...string) {
	s.t.Helper()
	if live, tabs := s.sessionsLeft(); len(live)+len(tabs) != 0 {
		s.t.Errorf("sessions %v and tabs %v are still there\n%s", live, tabs, s.out.String())
	}
	want := append([]string{s.folder, runOf(s.folder, "1.1.0").Worktree}, kept...)
	sort.Strings(want)
	if got := s.worktrees(); fmt.Sprint(got) != fmt.Sprint(want) {
		s.t.Errorf("worktrees %v, want %v", got, want)
	}
}

// JCK-067
func TestWorkflowClosesWhatIsFinished(t *testing.T) {
	for _, harness := range []string{claude, agy} {
		t.Run(harness, func(t *testing.T) {
			s := newStand(t)
			writeFile(t, filepath.Join(s.home, ".config/herdr-app/mine/on"), harness+"\n")
			broke := false
			s.agent = func(a *part) {
				if a.step == "test" && !broke {
					broke = true
					a.say("BROKEN " + a.head() + "\nThe greeting is empty on a phone.")
					return
				}
				a.usual()
			}
			if err := s.start(); err != nil {
				t.Fatalf("%v\n%s", err, s.out.String())
			}
			s.readyToShip("build1 review1 test1 build2 review2")
			s.nothingLeft()
			r := runOf(s.folder, "1.1.0")
			if len(r.Sessions) != 6 {
				t.Fatalf("%d sessions in the run file", len(r.Sessions))
			}
			for _, x := range r.Sessions {
				if x.ID == "" || x.Verdict == "" || x.Tokens == nil || x.Tokens.Output == 0 {
					t.Errorf("the run file lost the session of %s %d: %q %q %v", x.Step, x.Round, x.ID, x.Verdict, x.Tokens)
				}
			}
		})
	}
}

func TestWorkflowLeavesTheSessionInFront(t *testing.T) {
	for step, skill := range map[string]string{"build": "build-spec", "test": "test-as-user"} {
		t.Run(step, func(t *testing.T) {
			s := newStand(t)
			var watched *part
			s.agent = func(a *part) {
				if a.step == step && watched == nil {
					watched = a
					s.front[a.term.name] = true
					s.later(40*time.Minute, func() {
						if !a.term.live || slices.Contains(s.closed, "tab-"+a.term.name) {
							t.Error("closed while the person was looking")
						}
						// The run went on without it, and has handed the version over.
						if s.at() != "test" || len(s.told) == 0 || !strings.Contains(s.told[len(s.told)-1], "ready to ship") {
							t.Errorf("in %s after %d messages", s.at(), len(s.told))
						}
						// The shepherd records its stages meanwhile.
						if x := carriedBy(s.folder, "1.1.0"); x != nil {
							t.Error("the runner still holds the version")
						}
						// And the project is free for the next Start, whatever is left to close.
						if f, err := holdProject(s.folder); err != nil {
							t.Errorf("the project is still held: %v", err)
						} else {
							f.Close()
						}
						delete(s.front, a.term.name)
						s.later(time.Minute, func() {
							if a.term.live || !slices.Contains(s.closed, "tab-"+a.term.name) {
								t.Error("not closed a minute after the person looked away")
							}
						})
					})
				}
				a.usual()
			}
			if err := s.start(); err != nil {
				t.Fatalf("%v\n%s", err, s.out.String())
			}
			if watched == nil || !strings.Contains(watched.term.argv, skill) {
				t.Fatal("the session wasn't watched")
			}
			s.readyToShip("build1 review1")
			s.nothingLeft()
			said := ""
			for _, x := range runOf(s.folder, "1.1.0").Sessions {
				if x.Step == step {
					said = x.Cleanup
				}
			}
			if !strings.Contains(said, "waited") {
				t.Errorf("the run file says %q of the session that was in front", said)
			}
		})
	}
}

func TestWorkflowWaitsForAFinishedSessionToStopWorking(t *testing.T) {
	s := newStand(t)
	stopped := false
	s.agent = func(a *part) {
		if a.step == "review" {
			s.front[a.term.name] = true // held open, while it takes up work again
			s.later(2*time.Minute, func() {
				a.term.status = "working"
				delete(s.front, a.term.name)
				s.later(30*time.Minute, func() {
					if !a.term.live {
						t.Error("ended while it was working")
					}
					a.term.status, stopped = "done", true
				})
			})
		}
		a.usual()
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	if !stopped {
		t.Error("the run didn't wait for it")
	}
	s.nothingLeft()
}

func TestWorkflowKeepsAWorktreeWithFilesGitDoesNotTrack(t *testing.T) {
	for name, c := range map[string]struct{ step, file string }{
		"untracked, review": {"review", "notes.txt"},
		"ignored, test":     {"test", "cache.log"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStand(t)
			writeFile(t, filepath.Join(s.folder, ".git", "info", "exclude"), "*.log\n")
			kept := ""
			s.agent = func(a *part) {
				if a.step == c.step {
					kept = a.term.folder
					writeFile(t, filepath.Join(a.term.folder, c.file), "x\n")
				}
				a.usual()
			}
			if err := s.start(); err != nil {
				t.Fatalf("%v\n%s", err, s.out.String())
			}
			s.nothingLeft(kept)
			said := ""
			for _, x := range runOf(s.folder, "1.1.0").Sessions {
				if x.Folder == kept {
					said = x.Cleanup
				}
			}
			if !strings.Contains(said, "kept") || !strings.Contains(said, c.file) {
				t.Errorf("the run file says %q", said)
			}
			if _, err := os.Stat(filepath.Join(kept, ".arcadery")); err == nil || strings.Contains(said, ".arcadery") {
				t.Errorf("the runner's copy of the skill is left in the kept worktree: %q", said)
			}
		})
	}
}

// A tab the person put something of their own in is theirs: only the session ends.
func TestWorkflowKeepsATabWithAnotherTerminal(t *testing.T) {
	s := newStand(t)
	var split *part
	s.agent = func(a *part) {
		if a.step == "review" {
			split = a
			s.beside[a.term.name] = "t99"
		}
		a.usual()
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	if split.term.live || slices.Contains(s.closed, "tab-"+split.term.name) {
		t.Errorf("live %v, closed %v", split.term.live, s.closed)
	}
}

func TestTabsOf(t *testing.T) {
	got := tabsOf([]byte(`{"spaces":[{"id":"s1","active":false,"tabs":[{"id":"a","active":true,"terminals":[{"terminal":"t1"}]}]},
		{"id":"s2","active":true,"tabs":[{"id":"b","active":false,"terminals":[{"terminal":"t2"}]},{"id":"c","active":true,"terminals":[{"terminal":"t3"},{"terminal":"t4"}]}]}]}`))
	want := []appTab{{ID: "a", Terminals: []string{"t1"}}, {ID: "b", Terminals: []string{"t2"}}, {ID: "c", Front: true, Terminals: []string{"t3", "t4"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}

// valuesOf are what follows each use of an option.
func valuesOf(argv []string, option string) (values []string) {
	for i, a := range argv {
		if a == option && i+1 < len(argv) {
			values = append(values, argv[i+1])
		}
	}
	return values
}

// trusted is what the one --settings of an Antigravity session trusts.
func trusted(t *testing.T, o opening) []string {
	t.Helper()
	all := valuesOf(o.Argv, "--settings")
	if len(all) != 1 {
		t.Errorf("%s has %d --settings", o.Name, len(all))
		return nil
	}
	var set struct{ TrustedWorkspaces []string }
	if err := json.Unmarshal([]byte(all[0]), &set); err != nil {
		t.Error(err)
	}
	return set.TrustedWorkspaces
}

// JCK-066: every Antigravity session trusts the one folder the runner made for it, also when
// that folder is there already.
func TestWorkflowTrustsItsWorktrees(t *testing.T) {
	s := newStand(t)
	writeFile(t, filepath.Join(s.home, ".config/herdr-app/mine/on"), agy+"\n")
	left := false
	s.agent = func(a *part) {
		if a.step == "review" && !left {
			left = true
			a.term.glance = glance{} // its tab was closed: only Continue opens it again
			return
		}
		a.usual()
	}
	if err := s.start(); err == nil {
		t.Fatal("went on without the reviewer")
	}
	if err := s.start(); err != nil { // Continue: the worktrees are there
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	s.readyToShip("build1 review1")
	if len(s.opened) != 4 {
		t.Fatalf("opened %d sessions", len(s.opened))
	}
	for _, o := range s.opened {
		if got := trusted(t, o); len(got) != 1 || got[0] != o.Folder {
			t.Errorf("%s in %s trusts %v", o.Name, o.Folder, got)
		}
	}
}

// JCK-066: if a harness asks all the same, the run waits, and says which and where.
func TestWorkflowSaysWhichHarnessAsksToTrust(t *testing.T) {
	for _, harness := range []string{claude, agy} {
		t.Run(harness, func(t *testing.T) {
			s := newStand(t)
			writeFile(t, filepath.Join(s.home, ".config/herdr-app/mine/on"), harness+"\n")
			first := true
			h := s.deliverHook(func(x *standTerm, text string) bool {
				if !first {
					return true
				}
				first = false
				x.status, x.msg = "blocked", "Trust this folder?"
				s.later(20*time.Minute, func() {
					w := runOf(s.folder, "1.1.0").Waiting
					if !strings.Contains(w, agentNames[harness]) || !strings.Contains(w, x.folder) {
						t.Errorf("waiting %q, want %s and %s", w, agentNames[harness], x.folder)
					}
					x.status = ""
					s.later(2*time.Second, func() { s.deliver(x, text) })
				})
				return false
			})
			if err := h.run(); err != nil {
				t.Fatal(err)
			}
			s.readyToShip("build1 review1")
		})
	}
}

// JCK-068
func TestWorkflowStartsEachSessionWithOnlyItsStep(t *testing.T) {
	skills := map[string]string{"Build": "build-spec", "Review": "adversarial-review", "Test": "test-as-user"}
	for _, harness := range []string{claude, agy} {
		t.Run(harness, func(t *testing.T) {
			s := newStand(t)
			writeFile(t, filepath.Join(s.home, ".config/herdr-app/mine/on"), harness+"\n")
			// Its copy of the skill, in its own folder: what is wrong with it while the session is there.
			looked := map[string]string{}
			s.agent = func(a *part) {
				d := filepath.Join(a.term.folder, ".arcadery", "skills", map[string]string{"build": "build-spec", "review": "adversarial-review", "test": "test-as-user"}[a.step])
				info, err := os.Stat(filepath.Join(d, "SKILL.md"))
				bad := ""
				switch {
				case err != nil:
					bad = err.Error()
				case info.Mode().Perm()&0o222 != 0:
					bad = "can be written"
				case readFile(t, filepath.Join(d, "SKILL.md")) != readFile(t, filepath.Join(s.home, ".config/herdr-app/mine/skills", filepath.Base(d), "SKILL.md")):
					bad = "isn't the live one's text"
				case s.git(a.term.folder, "status", "--porcelain", "--untracked-files=all") != "":
					bad = "shows in git status"
				case strings.Contains(s.git(s.folder, "status", "--porcelain", "--untracked-files=all"), ".arcadery") || strings.Contains(s.git(s.folder, "status", "--porcelain"), ".gitignore"):
					bad = "shows in the project"
				}
				if _, err := os.Stat(filepath.Join(a.term.folder, ".gitignore")); err == nil {
					bad = "came with a .gitignore"
				}
				looked[d] = bad
				a.usual()
			}
			if err := s.start(); err != nil {
				t.Fatalf("%v\n%s", err, s.out.String())
			}
			rules := filepath.Join(s.home, ".config/herdr-app/mine/worker-rules.md")
			for _, o := range s.opened {
				step, _, _ := strings.Cut(o.Name, " ")
				live := filepath.Join(s.home, ".config/herdr-app/mine/skills", skills[step])
				// What it reads is a read-only copy of its skill in its own folder: whatever it does to it, no
				// later session loads that, and reading it asks nothing (JCK-066).
				copied := filepath.Join(o.Folder, ".arcadery", "skills", skills[step])
				if !strings.Contains(o.Task, "Read "+filepath.Join(copied, "SKILL.md")) || strings.Contains(o.Task, live) || strings.Contains(o.Task, "Use the ") {
					t.Errorf("%s: the brief doesn't name its copy of its skill's file: %s", o.Name, o.Task)
				}
				if bad, ok := looked[copied]; !ok || bad != "" {
					t.Errorf("%s: its copy of the skill: there %v, %s", o.Name, ok, bad)
				}
				if _, err := os.Stat(copied); err == nil {
					t.Errorf("%s: its copy of the skill is left after it", o.Name)
				}
				for _, a := range o.Argv {
					if strings.Contains(a, filepath.Dir(live)) {
						t.Errorf("%s was given the live skills folder: %q", o.Name, o.Argv)
					}
				}
				if d := valuesOf(o.Argv, "--add-dir"); harness == claude && len(d) != 0 || harness == agy && !slices.Equal(d, []string{s.folder}) {
					t.Errorf("%s: --add-dir %q", o.Name, d)
				}
				if harness == agy {
					_, after, _ := strings.Cut(o.Task, "\n\n")
					if !strings.HasPrefix(after, "The rules of a worker.") {
						t.Errorf("%s: the rules aren't at the top of the brief: %.200s", o.Name, o.Task)
					}
					trusted(t, o) // one --settings
					continue
				}
				if strings.Contains(o.Task, "The rules of a worker.") {
					t.Errorf("%s: the rules are in the brief too", o.Name)
				}
				for _, flag := range []string{"--disable-slash-commands", "--strict-mcp-config"} {
					if !slices.Contains(o.Argv, flag) {
						t.Errorf("%s without %s", o.Name, flag)
					}
				}
				for option, want := range map[string]string{
					"--mcp-config": `{"mcpServers":{}}`, "--append-system-prompt-file": rules,
					"--settings": `{"enabledPlugins":{"cc-plugin-easel@builtin":false,"mail@market":false},"env":{"CLAUDE_CODE_PLUGIN_DIRS":""}}`,
				} {
					if got := valuesOf(o.Argv, option); len(got) != 1 || got[0] != want {
						t.Errorf("%s: %s %q, want %q", o.Name, option, got, want)
					}
				}
				test := step == "Test"
				if slices.Contains(o.Argv, "--chrome") != test || slices.Contains(o.Argv, "--no-chrome") == test {
					t.Errorf("%s: %q", o.Name, o.Argv)
				}
				for _, never := range []string{"--bare", "--system-prompt", "--system-prompt-file"} {
					if slices.Contains(o.Argv, never) {
						t.Errorf("%s: %s", o.Name, never)
					}
				}
			}
			for _, x := range runOf(s.folder, "1.1.0").Sessions {
				if len(x.Unlimited) == 0 {
					t.Errorf("the run file doesn't say what %s couldn't limit on %s", x.Step, harness)
				}
			}
		})
	}
}

func TestPluginsOfClaude(t *testing.T) {
	dir := t.TempDir()
	program(t, dir, "claude", `echo "[{\"id\":\"a@builtin\"},{\"id\":\"$(basename "$PWD")@market\"}]"`)
	got, err := theDesk{context.Background()}.plugins(dir)
	if err != nil || !slices.Equal(got, []string{"a@builtin", filepath.Base(dir) + "@market"}) {
		t.Errorf("%v %v", got, err)
	}
}

// A builder that stops again and again, however the shepherd answers it, doesn't go round for ever.
func TestWorkflowDoesNotLoopOnABuilderThatStops(t *testing.T) {
	s := newStand(t)
	n := 0
	reasons := []string{"first note mismatch", "second missing fixture", "another file"}
	s.agent = func(a *part) {
		if a.step != "build" {
			a.usual()
			return
		}
		why := reasons[min(n, len(reasons)-1)]
		n++
		a.say("STOPPED " + why)
	}
	stops := func() int { return s.messagesTo("From the shepherd:") + s.tasks("build-spec") }
	err := s.start()
	if err == nil || s.at() != "build" || !strings.Contains(s.waiting(), "stopped 3 times") || !strings.Contains(s.waiting(), "another file") {
		t.Fatalf("%v, in %s, waiting %q", err, s.at(), s.waiting())
	}
	if got := stops(); got != 3 {
		t.Errorf("the builder was set to work %d times", got)
	}
	if !strings.Contains(s.told[len(s.told)-1], "stopped 3 times") {
		t.Errorf("the orchestrator wasn't told: %q", s.told[len(s.told)-1])
	}
	// The person puts it right and presses Continue: the shepherd is asked again.
	s.agent = func(a *part) { a.usual() }
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	s.readyToShip("build1 review1")
}

// JCK-067: a runner that has handed its version over is not a runner that carries it.
func TestOnlyARunnerAtWorkIsBusy(t *testing.T) {
	newStand(t)
	other := helperSleepCmd(t)
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Process.Kill(); other.Wait() })
	folder := filepath.Join(t.TempDir(), "toy")
	for state, busy := range map[string]bool{"running": true, "ended": true, "done": false, "flagged": false} {
		r := &run{Folder: folder, Version: "1.1.0", Pid: other.Process.Pid, Began: beganAt(other.Process.Pid), State: state}
		if err := r.save(); err != nil {
			t.Fatal(err)
		}
		if got := busyWith(folder) != nil; got != busy {
			t.Errorf("a runner that is %s: busy %v, want %v", state, got, busy)
		}
	}
}

// What is left to close when the version is handed over waits for the person, and gives way to
// another runner at once.
func TestWorkflowStopsClosingWhenAnotherRunnerBegins(t *testing.T) {
	s := newStand(t)
	other := helperSleepCmd(t)
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Process.Kill(); other.Wait() })
	var held *standTerm
	s.agent = func(a *part) {
		if a.step == "test" {
			held = a.term
			s.front[a.term.name] = true      // the person is looking: it can't be closed
			s.later(30*time.Minute, func() { // a runner begins another round of this version
				r := runOf(s.folder, "1.1.0")
				r.Pid, r.Began, r.State = other.Process.Pid, beganAt(other.Process.Pid), "running"
				if err := r.save(); err != nil {
					t.Error(err)
				}
			})
		}
		a.usual()
	}
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	if held == nil || !held.live {
		t.Error("the session in front of the person was closed")
	}
	if r := runOf(s.folder, "1.1.0"); r.Pid != other.Process.Pid || r.State != "running" {
		t.Errorf("the closing runner wrote over the new one: %d %s", r.Pid, r.State)
	}
}

// JCK-067: what git doesn't show is work too.
func TestWorkflowKeepsAWorktreeWithWorkGitStatusHides(t *testing.T) {
	for name, c := range map[string]struct {
		hide func(s *stand, tree string)
		kept bool
	}{
		"nothing": {func(s *stand, tree string) {}, false},
		"untracked file, status hides them": {func(s *stand, tree string) {
			s.git(s.folder, "config", "status.showUntrackedFiles", "no")
			writeFile(s.t, filepath.Join(tree, "notes.txt"), "mine\n")
		}, true},
		"edited file, assume-unchanged": {func(s *stand, tree string) {
			s.git(tree, "update-index", "--assume-unchanged", "README.md")
			writeFile(s.t, filepath.Join(tree, "README.md"), "changed\n")
		}, true},
		"edited file, skip-worktree": {func(s *stand, tree string) {
			s.git(tree, "update-index", "--skip-worktree", "README.md")
			writeFile(s.t, filepath.Join(tree, "README.md"), "changed\n")
		}, true},
		"commit on the detached head": {func(s *stand, tree string) {
			writeFile(s.t, filepath.Join(tree, "more.txt"), "new\n")
			s.git(tree, "add", "more.txt")
			s.git(tree, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "more")
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStand(t)
			head := s.git(s.folder, "rev-parse", "HEAD")
			tree := filepath.Join(filepath.Dir(s.folder), "toy-worktrees", "review")
			s.git(s.folder, "worktree", "add", "-q", "--detach", tree, head)
			c.hide(s, tree)
			w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, r: &run{Worktree: filepath.Join(filepath.Dir(s.folder), "toy-worktrees", "build")}}
			x := &session{Step: "review", Folder: tree, Commit: head}
			w.r.Sessions = []*session{x}
			said := w.removeTree(x)
			_, err := os.Stat(tree)
			if kept := err == nil; kept != c.kept || kept != (said != "") {
				t.Errorf("worktree kept %v, says %q; want kept %v", kept, said, c.kept)
			}
		})
	}
}

// JCK-072: the runner types nothing at a dialog, and doesn't take a screen it can't read for a closed one.
func TestWorkflowTypesNothingWhileItCannotSeeThatThereIsNoDialog(t *testing.T) {
	for name, c := range map[string]struct {
		cover func(s *stand, term string)
		clear func(s *stand, term string)
		said  string
	}{
		"dialog": {
			func(s *stand, term string) { s.screens[term] = screenOf(t, dialogs[claude].screen) },
			func(s *stand, term string) { delete(s.screens, term) },
			"shows a dialog",
		},
		"screen can't be read": {
			func(s *stand, term string) { s.screenError = errors.New("hc read failed") },
			func(s *stand, term string) { s.screenError = nil },
			"screen",
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStand(t)
			stopped, whileCovered, said := false, -1, ""
			s.agent = func(a *part) {
				if a.step == "build" && !stopped {
					stopped = true
					a.say("STOPPED need a hint")
					c.cover(s, a.term.name)
					s.later(30*time.Minute, func() {
						whileCovered, said = len(s.typed), s.waiting()
						c.clear(s, a.term.name)
					})
					return
				}
				a.usual()
			}
			if err := s.start(); err != nil {
				t.Fatalf("%v\n%s", err, s.out.String())
			}
			if whileCovered != 0 {
				t.Errorf("%d messages typed by then: %.80q", whileCovered, s.typed)
			}
			if !strings.Contains(said, c.said) {
				t.Errorf("waiting %q", said)
			}
			if len(s.typed) != 1 || !strings.Contains(s.typed[0], "From the shepherd") {
				t.Errorf("the orchestrator's answer wasn't typed once it could be: %.80q", s.typed)
			}
			s.readyToShip("build1 review1")
		})
	}
}

// git quotes unusual names in its lists: an edit to one is still found, whatever its name.
func TestWorkflowKeepsAnEditedSkipWorktreeFileWithAnUnusualName(t *testing.T) {
	for _, name := range []string{"café.txt", `say "hi".txt`, "a\tb.txt", `back\slash.txt`} {
		t.Run(fmt.Sprintf("%q", name), func(t *testing.T) {
			if runtime.GOOS == "windows" && strings.ContainsAny(name, "\"\t") {
				t.Skip("Windows file names can't contain a double quote or a tab")
			}
			s := newStand(t)
			writeFile(t, filepath.Join(s.folder, name), "first\n")
			s.git(s.folder, "add", "--", name)
			s.git(s.folder, "commit", "-qm", "an unusual name")
			head := s.git(s.folder, "rev-parse", "HEAD")
			tree := filepath.Join(filepath.Dir(s.folder), "toy-worktrees", "review")
			s.git(s.folder, "worktree", "add", "-q", "--detach", tree, head)
			s.git(tree, "update-index", "--skip-worktree", "--", name)
			writeFile(t, filepath.Join(tree, name), "changed\n")
			w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, r: &run{Worktree: filepath.Join(filepath.Dir(s.folder), "toy-worktrees", "build")}}
			x := &session{Step: "review", Folder: tree, Commit: head}
			w.r.Sessions = []*session{x}
			said := w.removeTree(x)
			if _, err := os.Stat(filepath.Join(tree, name)); err != nil || said == "" {
				t.Errorf("the edit to %q went with its worktree (said %q)", name, said)
			}
		})
	}
}

// JCK-076: a builder that stops twice for the same reason ends the run on the second stop.
func TestWorkflowSameReasonStopEndsRun(t *testing.T) {
	for name, msg := range map[string]string{
		"same reason":  "STOPPED the spec contradicts itself",
		"bare STOPPED": "STOPPED",
	} {
		t.Run(name, func(t *testing.T) {
			s := newStand(t)
			s.agent = func(a *part) {
				if a.step != "build" {
					a.usual()
					return
				}
				a.say(msg)
			}
			err := s.start()
			if err == nil || !strings.Contains(s.waiting(), "stopped twice for the same reason") {
				t.Fatalf("err=%v waiting=%q", err, s.waiting())
			}
			if got := s.messagesTo("From the shepherd:") + s.tasks("build-spec"); got != 2 {
				t.Errorf("builder worked %d times, want 2", got)
			}
			if !strings.Contains(s.told[len(s.told)-1], "stopped twice for the same reason") {
				t.Errorf("orchestrator told %q", s.told[len(s.told)-1])
			}
			b := runOf(s.folder, "1.1.0").Sessions[0]
			if b.Stops != 0 || b.LastStopSet || b.LastStop != "" {
				t.Errorf("left stop state: stops=%d set=%v reason=%q", b.Stops, b.LastStopSet, b.LastStop)
			}
		})
	}

	t.Run("BUILT clears remembered stop", func(t *testing.T) {
		s := newStand(t)
		stops := 0
		s.agent = func(a *part) {
			if a.step == "build" && stops == 0 {
				stops++
				a.say("STOPPED first snag")
				return
			}
			a.usual()
		}
		if err := s.start(); err != nil {
			t.Fatalf("%v\n%s", err, s.out.String())
		}
		b := runOf(s.folder, "1.1.0").Sessions[0]
		if b.LastStopSet || b.LastStop != "" {
			t.Errorf("BUILT did not clear stop state: set=%v reason=%q", b.LastStopSet, b.LastStop)
		}
	})
}

// JCK-079: closeLeft records the wait on the run file only, then clears it once the tab closes.
func TestWorkflowCloseLeftSetsAndClearsRunWaiting(t *testing.T) {
	s := newStand(t)
	var held *standTerm
	var seenWaiting, seenStageWaiting string
	s.agent = func(a *part) {
		if a.step == "test" {
			held = a.term
			s.front[a.term.name] = true
			s.later(5*time.Minute, func() {
				seenWaiting = runOf(s.folder, "1.1.0").Waiting
				seenStageWaiting = s.waiting()
				s.front[a.term.name] = false
			})
		}
		a.usual()
	}
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	const want = "to close the test session, its tab was in front of you"
	if seenWaiting != want {
		t.Errorf("run waiting = %q, want %q", seenWaiting, want)
	}
	if seenStageWaiting != "" {
		t.Errorf("stage waiting = %q, want empty", seenStageWaiting)
	}
	if held == nil || held.live {
		t.Error("session was not closed after leaving front")
	}
	if got := runOf(s.folder, "1.1.0").Waiting; got != "" {
		t.Errorf("run waiting after close = %q, want empty", got)
	}
}

// JCK-112: hear() accepts a Grok BUILT verdict saved only in session.sqlite-wal.
func TestWorkflowHearGrokSQLiteVerdict(t *testing.T) {
	s := newStand(t)
	base := s.git(s.folder, "rev-parse", "HEAD")
	w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, stopped: func() bool { return false },
		r: &run{Folder: s.folder, Version: "1.1.0", State: "running", Branch: "release/v1.1.0", Base: base}}
	if err := w.r.save(); err != nil {
		t.Fatal(err)
	}
	tree := filepath.Join(s.home, "grok-tree")
	if err := w.tree(tree, base, "release/v1.1.0"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(tree, "work.txt"), "done\n")
	s.git(tree, "add", "work.txt")
	s.git(tree, "commit", "-qm", "work")
	head := s.git(tree, "rev-parse", "HEAD")
	sess := &session{Step: "build", Round: 1, Harness: grokCLI, Model: "grok-4.7", ID: "grok-hear-1", Ref: "r112", Folder: tree, Terminal: "t1"}
	w.r.Sessions = []*session{sess}
	s.terms["t1"] = &standTerm{name: "t1", glance: glance{live: true, status: "done"}}
	db := makeGrokSQLite(t, s.home, sess.ID,
		struct {
			key string
			raw []byte
		}{"kv:1", []byte{0x0a, 0x03, 0xff, 0xfe, 0x00}},
		struct {
			key string
			raw []byte
		}{"kv:2", []byte(`{"role":"user","content":"(Barrage, ref r112)\nBuild"}`)},
	)
	sqlite := sqlite3Bin(t)
	if out, err := exec.Command(sqlite, db, "PRAGMA journal_mode=WAL;").CombinedOutput(); err != nil {
		t.Fatalf("wal pragma: %v %s", err, out)
	}
	reader := exec.Command(sqlite, db)
	readerIn, err := reader.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	readerOut, err := reader.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		readerIn.Close()
		reader.Wait()
	}()
	if _, err := readerIn.Write([]byte("BEGIN;\nSELECT count(*) FROM cursorDiskKV;\n")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 16)
	if _, err := readerOut.Read(buf); err != nil {
		t.Fatal(err)
	}
	verdictHex := strings.ToUpper(hex.EncodeToString([]byte(`{"role":"assistant","content":"BUILT ` + head + `"}`)))
	if out, err := exec.Command(sqlite, db, "INSERT INTO cursorDiskKV (key, value) VALUES ('kv:3', X'"+verdictHex+"');").CombinedOutput(); err != nil {
		t.Fatalf("wal insert: %v %s", err, out)
	}
	if st, err := os.Stat(db + "-wal"); err != nil || st.Size() == 0 {
		t.Fatalf("expected non-empty WAL file, got stat=%v err=%v", st, err)
	}
	if err := w.hear(sess, w.judgeBuild); err != nil {
		t.Fatalf("hear failed: %v", err)
	}
	if sess.Verdict != "BUILT" || sess.Commit != head {
		t.Fatalf("got verdict=%q commit=%q, want BUILT %q", sess.Verdict, sess.Commit, head)
	}
}

// JCK-113: preflight verifies harness verdict readability before creating a worktree or opening a tab.
func TestPreflight(t *testing.T) {
	home := t.TempDir()
	origOC := checkOpenCodeServer
	t.Cleanup(func() { checkOpenCodeServer = origOC })
	checkOpenCodeServer = func(string, string) error { return nil }
	for _, h := range []string{claude, agy, opencodeCLI} {
		if err := preflight(h, home); err != nil {
			t.Errorf("preflight(%q, home) unexpected error: %v", h, err)
		}
	}
	// Grok Build fails closed without ~/.grok/config.toml locked strictly to grok-4.7.
	if err := preflight(grokCLI, home); err == nil {
		t.Error("preflight(grok) without config.toml should fail")
	}
	grokDir := filepath.Join(home, ".grok")
	if err := os.MkdirAll(grokDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(grokDir, "config.toml")
	for _, bad := range []string{
		"[models]\ndefault = \"grok-4.7\"\n",
		"[models]\ndefault = \"grok-4.7\"\nallowed_models = [\"grok-*\"]\n",
		"[models]\ndefault = \"grok-4.7\"\nallowed_models = [\"grok-4.7\", \"claude-sonnet-5-5\"]\n",
		"[models]\ndefault = \"claude-sonnet-5-5\"\nallowed_models = [\"grok-4.7\"]\n",
	} {
		if err := os.WriteFile(cfg, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := preflight(grokCLI, home); err == nil {
			t.Errorf("preflight(grok) accepted unlocked config:\n%s", bad)
		}
	}
	if err := os.WriteFile(cfg, []byte("[models]\ndefault = \"grok-4.7\"\nallowed_models = [\"grok-4.7\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := preflight(grokCLI, home); err != nil {
		t.Errorf("preflight(grok, locked config) unexpected error: %v", err)
	}
	if err := preflight(codexCLI, home); err != nil {
		t.Errorf("preflight(codex, home) unexpected error: %v", err)
	}
	// OpenCode Splash preflight fails fast when checkOpenCodeServer reports an error.
	checkOpenCodeServer = func(baseURL, modelID string) error {
		return ended(fmt.Sprintf("Splash at %s is unreachable", baseURL))
	}
	if err := preflight(opencodeCLI, home); err == nil || !strings.Contains(err.Error(), "Splash") {
		t.Errorf("preflight(opencode) with down Splash = %v, want error mentioning Splash", err)
	}
	checkOpenCodeServer = origOC
	if runtime.GOOS != "windows" && os.Geteuid() != 0 { // Windows: chmod 0 doesn't stop reads, so there is no unreadable folder to make
		unreadableCodex := filepath.Join(t.TempDir(), ".codex")
		if err := os.MkdirAll(unreadableCodex, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(unreadableCodex, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(unreadableCodex, 0o755) })
		if err := preflight(codexCLI, filepath.Dir(unreadableCodex)); err == nil {
			t.Error("preflight with unreadable .codex should fail")
		}
	}
	if err := preflight("unknown-harness", home); err == nil {
		t.Error("preflight(unknown-harness) should fail")
	}
	missing := filepath.Join(home, "does-not-exist")
	if err := preflight(grokCLI, missing); err == nil {
		t.Error("preflight with missing home should fail")
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 { // Windows: chmod 0 doesn't stop reads, so there is no unreadable folder to make
		unreadable := filepath.Join(t.TempDir(), ".grok")
		if err := os.MkdirAll(unreadable, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(unreadable, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(unreadable, 0o755) })
		if err := preflight(grokCLI, filepath.Dir(unreadable)); err == nil {
			t.Error("preflight with unreadable .grok should fail")
		}
	}
}

// JCK-113: start() fails fast on an unsupported harness before creating a worktree or opening a tab.
func TestStartPreflightFailsBeforeTreeOrOpen(t *testing.T) {
	s := newStand(t)
	base := s.git(s.folder, "rev-parse", "HEAD")
	tree := filepath.Join(s.home, "should-not-exist")
	sess := &session{Step: "review", Round: 1, Harness: "unknown-harness", Model: "m", Ref: "r113", Folder: tree, Commit: base}
	w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, stopped: func() bool { return false },
		r: &run{Folder: s.folder, Version: "1.1.0", State: "running", Space: "sp1", Sessions: []*session{sess}}}
	if err := w.start(sess); err == nil {
		t.Fatal("start() should fail for harness with no verdict reader")
	}
	if _, err := os.Stat(tree); !os.IsNotExist(err) {
		t.Errorf("start() created worktree %s despite preflight failure", tree)
	}
	if len(s.terms) != 0 {
		t.Errorf("start() opened %d terminals despite preflight failure", len(s.terms))
	}
}

// JCK-114: arrive() never resends a brief while hc reports the terminal is working;
// once idle without the ref, the single resend fires normally.
func TestArriveNeverResendsWhileWorking(t *testing.T) {
	s := newStand(t)
	term := &standTerm{name: "t1", harness: grokCLI, glance: glance{live: true, status: "working"}}
	s.terms["t1"] = term
	sess := &session{Step: "build", Round: 1, Harness: grokCLI, Model: "grok-4.7", ID: "g114", Ref: "r114", Message: "brief", Sent: true, Dialog: true, Terminal: "t1", Folder: s.folder}
	w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, stopped: func() bool { return false },
		r: &run{Folder: s.folder, Version: "1.1.0", State: "running", Sessions: []*session{sess}}}
	if err := w.r.save(); err != nil {
		t.Fatal(err)
	}
	sentCount := 0
	s.sending = func(name, text string) error {
		sentCount++
		if term.status == "working" {
			t.Errorf("resent brief while terminal status is working")
		}
		// Simulate the brief arriving after the single idle resend.
		makeGrokSQLite(t, s.home, sess.ID,
			struct {
				key string
				raw []byte
			}{"kv:1", []byte(`{"role":"user","content":"(Barrage, ref r114)\nbrief"}`)},
		)
		return nil
	}
	// Stay working well past arriveIn + takenIn, then transition to idle.
	s.later(arriveIn+takenIn+time.Minute, func() {
		if sentCount != 0 {
			t.Errorf("got %d resends while working, want 0", sentCount)
		}
		term.status = "idle"
	})
	if err := w.arrive(sess); err != nil {
		t.Fatalf("arrive failed: %v", err)
	}
	if sentCount != 1 {
		t.Errorf("got %d resends after becoming idle, want 1", sentCount)
	}
}

// JCK-113: begin() fails preflight before creating a build worktree or branch.
func TestBeginPreflightFailsBeforeWorktreeOrBranch(t *testing.T) {
	s := newStand(t)
	rmPath := filepath.Join(s.folder, "roadmap.json")
	raw := readFile(t, rmPath)
	writeFile(t, rmPath, strings.Replace(raw, `"versions":`, `"harness": {"build": "grok"}, "versions":`, 1))
	os.Remove(filepath.Join(s.home, ".grok/config.toml"))
	w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, stopped: func() bool { return false },
		r: &run{Folder: s.folder, Version: "1.1.0", State: "running", Space: "sp1"}}
	if err := w.r.save(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.begin(&object{}); err == nil {
		t.Fatal("begin() should fail preflight for unknown build harness")
	}
	if w.r.Worktree != "" {
		t.Errorf("begin() set worktree %q despite preflight failure", w.r.Worktree)
	}
	if w.r.Branch != "" {
		t.Errorf("begin() set branch %q despite preflight failure", w.r.Branch)
	}
	if out, _ := git(s.folder, "branch", "--list", "release/*"); out != "" {
		t.Errorf("begin() created branch %q despite preflight failure", out)
	}
}

// JCK-115: build(), review(), and test() normalize a stale Claude model on a Grok session
// before logging it, matching argv().
func TestBuildLogsActualGrokModel(t *testing.T) {
	s := newStand(t)
	base := s.git(s.folder, "rev-parse", "HEAD")
	for _, tc := range []struct {
		step string
		run  func(w *workflow, p place)
	}{
		{"build", func(w *workflow, p place) { w.build(&object{}, p) }},
		{"review", func(w *workflow, p place) { w.review(&object{}, p) }},
		{"test", func(w *workflow, p place) { w.test(&object{}, p) }},
	} {
		t.Run(tc.step, func(t *testing.T) {
			s.out.Reset()
			sess := &session{Step: tc.step, Round: 1, Harness: grokCLI, Model: "claude-opus-5-5", ID: "g115-" + tc.step, Ref: "r115", Commit: base, Folder: s.folder, Started: s.now()}
			w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, stopped: func() bool { return true },
				r: &run{Folder: s.folder, Version: "1.1.0", State: "running", Branch: "main", Base: base, Space: "sp1", Sessions: []*session{sess}}}
			w.r.save()
			tc.run(w, place{at: tc.step, round: 1, reviewed: base})
			if got := s.out.String(); strings.Contains(got, "claude-opus-5-5") || !strings.Contains(got, "grok-4.7") {
				t.Errorf("%s log = %q, want grok-4.7 and not claude-opus-5-5", tc.step, got)
			}
			if sess.Model != "grok-4.7" {
				t.Errorf("%s sess.Model = %q, want grok-4.7", tc.step, sess.Model)
			}
			if joined := strings.Join(w.argv(sess), " "); !strings.Contains(joined, "-m grok-4.7") || strings.Contains(joined, "claude-opus-5-5") {
				t.Errorf("%s argv = %q, want -m grok-4.7", tc.step, joined)
			}
		})
	}
}

// JCK-115: judgeBuild rejects untracked non-ignored files even if status.showUntrackedFiles=no.
func TestJudgeBuildRejectsUntrackedFiles(t *testing.T) {
	s := newStand(t)
	base := s.git(s.folder, "rev-parse", "HEAD")
	tree := filepath.Join(s.home, "dirty-tree")
	w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, stopped: func() bool { return false },
		r: &run{Folder: s.folder, Version: "1.1.0", State: "running", Branch: "release/v1.1.0", Base: base}}
	if err := w.tree(tree, base, "release/v1.1.0"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(tree, "work.txt"), "done\n")
	s.git(tree, "add", "work.txt")
	s.git(tree, "commit", "-qm", "work")
	head := s.git(tree, "rev-parse", "HEAD")
	s.git(tree, "config", "status.showUntrackedFiles", "no")
	writeFile(t, filepath.Join(tree, "leftover_test.go"), "package main\n")
	sess := &session{Step: "build", Folder: tree}
	word, _, wrong := w.judgeBuild(sess, "BUILT "+head)
	if word != "" || !strings.Contains(wrong, "leftover_test.go") {
		t.Fatalf("got word=%q wrong=%q, want rejection naming leftover_test.go", word, wrong)
	}
}

// JCK-115: start() refuses to launch when the running binary is older than mine/*.go.
func TestStartRefusesStaleBinary(t *testing.T) {
	orig := binaryStale
	binaryStale = func() (bool, string) { return true, "running binary is older than workflow.go" }
	t.Cleanup(func() { binaryStale = orig })

	s := newStand(t)
	base := s.git(s.folder, "rev-parse", "HEAD")
	tree := filepath.Join(s.home, "stale-tree")
	sess := &session{Step: "review", Round: 1, Harness: claude, Model: "claude-sonnet-5-5", Ref: "r115b", Folder: tree, Commit: base}
	w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, stopped: func() bool { return false },
		r: &run{Folder: s.folder, Version: "1.1.0", State: "running", Space: "sp1", Sessions: []*session{sess}}}
	err := w.start(sess)
	if err == nil || !strings.Contains(err.Error(), "older than workflow.go") {
		t.Fatalf("got err=%v, want stale binary error", err)
	}
	if len(s.terms) != 0 {
		t.Errorf("opened %d terminals despite stale binary", len(s.terms))
	}

	// Also verify checkBinaryStale compares mtimes directly.
	repo := filepath.Join(s.home, "mine")
	exe := filepath.Join(repo, "bin", "arcadery")
	src := filepath.Join(repo, "workflow.go")
	writeFile(t, exe, "bin")
	writeFile(t, src, "package main\n")
	oldTime := time.Now().Add(-time.Hour)
	newTime := time.Now()
	os.Chtimes(exe, oldTime, oldTime)
	os.Chtimes(src, newTime, newTime)
	if stale, why := checkBinaryStale(exe, repo); !stale || !strings.Contains(why, "workflow.go") {
		t.Errorf("checkBinaryStale = (%v, %q), want stale", stale, why)
	}
	os.Chtimes(exe, newTime.Add(time.Minute), newTime.Add(time.Minute))
	if stale, _ := checkBinaryStale(exe, repo); stale {
		t.Errorf("checkBinaryStale reported fresh binary as stale")
	}
}

// JCK-081: a reused builder session that hits two dialogs swallowing message #1 and message #2
// retypes each swallowed message exactly once without looping.
func TestSessionWriteClearsDialogAndResent(t *testing.T) {
	s := newStand(t)
	s.agent = func(*part) {}
	term := &standTerm{name: "t1", harness: grokCLI, folder: s.folder, glance: glance{live: true, status: "idle"}}
	s.terms["t1"] = term
	sess := &session{Step: "build", Round: 1, Harness: grokCLI, Model: "grok-4.7", ID: "g081", Terminal: "t1", Folder: s.folder}
	w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, stopped: func() bool { return false },
		r: &run{Folder: s.folder, Version: "1.1.0", State: "running", Sessions: []*session{sess}}}
	if err := w.r.save(); err != nil {
		t.Fatal(err)
	}

	var sent []string
	var transcript []struct {
		key string
		raw []byte
	}
	s.sending = func(name, text string) error {
		sent = append(sent, text)
		raw, err := json.Marshal(map[string]any{"role": "user", "content": text})
		if err != nil {
			return err
		}
		transcript = append(transcript, struct {
			key string
			raw []byte
		}{fmt.Sprintf("kv:%d", len(transcript)+1), raw})
		makeGrokSQLite(t, s.home, sess.ID, transcript...)
		return nil
	}

	// Round 1: message #1 swallowed by dialog, then dialog closes and message #1 is retyped once.
	sess.write("build round 1")
	s.screens["t1"] = screenOf(t, "grok-approval")
	s.later(arriveIn+10*time.Second, func() { s.screens["t1"] = screenOf(t, "grok-idle") })
	if err := w.arrive(sess); err != nil {
		t.Fatalf("round 1 arrive failed: %v", err)
	}
	if !sess.Dialog || !sess.Resent {
		t.Fatalf("after round 1 expected Dialog=true Resent=true, got Dialog=%v Resent=%v", sess.Dialog, sess.Resent)
	}
	if len(sent) != 1 || !strings.Contains(sent[0], "build round 1") {
		t.Fatalf("round 1 sent = %q, want 1 resend of round 1", sent)
	}

	// Round 2: session is idle again; write() must clear Dialog and Resent so a second swallowed message is also retyped once.
	term.status = "idle"
	sess.write("fix round 2")
	if sess.Dialog || sess.Resent || sess.Sent {
		t.Fatalf("write() left flags set: Dialog=%v Resent=%v Sent=%v", sess.Dialog, sess.Resent, sess.Sent)
	}
	s.screens["t1"] = screenOf(t, "grok-approval")
	s.later(arriveIn+10*time.Second, func() { s.screens["t1"] = screenOf(t, "grok-idle") })
	if err := w.arrive(sess); err != nil {
		t.Fatalf("round 2 arrive failed: %v", err)
	}
	if !sess.Dialog || !sess.Resent {
		t.Fatalf("after round 2 expected Dialog=true Resent=true, got Dialog=%v Resent=%v", sess.Dialog, sess.Resent)
	}
	if len(sent) != 2 || !strings.Contains(sent[1], "fix round 2") {
		t.Fatalf("round 2 sent = %q, want 1 resend of round 2", sent)
	}
}

func TestStandingIncludesActiveSessionHarnessModelRound(t *testing.T) {
	r := &run{
		Folder:   "/tmp/proj",
		Version:  "1.12.15",
		State:    "running",
		Worktree: "/tmp/proj-wt",
		Sessions: []*session{
			{Step: "build", Round: 1, Harness: agy, Model: "gemini-helium-high"},
			{Step: "review", Round: 1, Harness: agy, Model: "gemini-helium-medium"},
			{Step: "review", Round: 2, Harness: grokCLI, Model: "grok-4.7"},
		},
	}
	st := r.standing(place{at: "review", round: 2})
	if st.Harness != grokCLI || st.Model != "grok-4.7" || st.Round != 2 {
		t.Fatalf("standing = %+v, want harness=grok model=grok-4.7 round=2", st)
	}
	stBuild := r.standing(place{at: "build", round: 1})
	if stBuild.Harness != agy || stBuild.Model != "gemini-helium-high" || stBuild.Round != 1 {
		t.Fatalf("standing build = %+v, want harness=agy model=gemini-helium-high round=1", stBuild)
	}
	// Stale runner waiting text is cleared once stopped or once the roadmap round moves past it.
	r.Waiting = "the review session never got its task"
	r.State = "stopped"
	if got := r.standing(place{at: "review", round: 2}); got.Waiting != "" {
		t.Fatalf("stopped standing kept stale waiting %q", got.Waiting)
	}
	r.State = "running" // killed/crashed while running -> standing maps State to "stopped"
	if got := r.standing(place{at: "review", round: 2}); got.Waiting != "" {
		t.Fatalf("crashed standing kept stale waiting %q", got.Waiting)
	}
	r.State = "waiting"
	if got := r.standing(place{at: "review", round: 3}); got.Waiting != "" {
		t.Fatalf("advanced-round standing kept stale waiting %q", got.Waiting)
	}
	if got := r.standing(place{at: "review", round: 2}); got.Waiting != r.Waiting {
		t.Fatalf("same-round waiting standing cleared waiting: got %q, want %q", got.Waiting, r.Waiting)
	}
}

func TestWorkflowDismissRefusesAliveAndRemovesStopped(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	folder := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	folder = cleanPath(folder)
	r := &run{Folder: folder, Version: "1.2.3", State: "stopped", Worktree: "/tmp/wt", Waiting: "old"}
	if err := r.save(); err != nil {
		t.Fatal(err)
	}
	// Alive runner (this test process) must be refused.
	r.Pid = os.Getpid()
	r.Began = beganAt(os.Getpid())
	r.State = "running"
	if err := r.save(); err != nil {
		t.Fatal(err)
	}
	if err := workflowDismiss(folder, "1.2.3"); err == nil {
		t.Fatal("workflowDismiss should refuse an alive runner")
	}
	if _, err := os.Stat(r.path); err != nil {
		t.Fatalf("alive run file was removed: %v", err)
	}
	// Stopped runner must be removed cleanly.
	r.Pid = 0
	r.Began = ""
	r.State = "stopped"
	if err := r.save(); err != nil {
		t.Fatal(err)
	}
	if err := workflowDismiss(folder, "1.2.3"); err != nil {
		t.Fatalf("workflowDismiss stopped failed: %v", err)
	}
	if _, err := os.Stat(r.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected run file removed, got err=%v", err)
	}
}

// --- JCK-075: time budgets ---

const jck075WrapUp = "Stop and report now, in the form you were asked for. Your time budget for this step is up."

func jck075WaitMsg(step string, minutes int) string {
	return fmt.Sprintf("the %s session passed its %d minute budget. It was told to wrap up and has not reported. Talk to it in its tab, or press Stop", step, minutes)
}

func setVersionSpecs(s *stand, specs string) {
	s.t.Helper()
	writeFile(s.t, filepath.Join(s.folder, "roadmap.json"), fmt.Sprintf(`{
  "current": "1.0.0",
  "versions": [
    {"version": "1.0.0", "status": "current", "specs": []},
    {"version": "1.1.0", "status": "planned", "ready": true, "specs": %s}
  ]
}
`, specs))
}

func TestJCK075BudgetMinutes(t *testing.T) {
	t.Run("risk and step table", func(t *testing.T) {
		cases := []struct {
			name  string
			specs string
			step  string
			want  int
		}{
			{"small build", `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`, "build", 45},
			{"small review", `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`, "review", 20},
			{"small test", `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`, "test", 20},
			{"complete high ignored", `[{"id":"A-1","status":"complete","title":"t","proof":"p","solution":"s","risk":"high","touches":["work.txt"]},{"id":"A-2","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`, "review", 20},
			{"missing risk is normal build", `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","touches":["work.txt"]}]`, "build", 90},
			{"missing risk is normal review", `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","touches":["work.txt"]}]`, "review", 45},
			{"normal build", `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"normal","touches":["work.txt"]}]`, "build", 90},
			{"normal review", `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"normal","touches":["work.txt"]}]`, "review", 45},
			{"normal test", `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"normal","touches":["work.txt"]}]`, "test", 45},
			{"high build is 90", `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"high","touches":["work.txt"]}]`, "build", 90},
			{"high review is 70", `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"high","touches":["work.txt"]}]`, "review", 70},
			{"high test is 70", `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"high","touches":["work.txt"]}]`, "test", 70},
			{"mixed small and high is high", `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small"},{"id":"A-2","status":"pending","title":"t","proof":"p","solution":"s","risk":"high"}]`, "review", 70},
			{"mixed small and missing is normal", `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small"},{"id":"A-2","status":"pending","title":"t","proof":"p","solution":"s"}]`, "test", 45},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				s := newStand(t)
				setVersionSpecs(s, tc.specs)
				base := s.git(s.folder, "rev-parse", "HEAD")
				writeFile(s.t, filepath.Join(s.folder, "work.txt"), "one\n")
				s.git(s.folder, "add", "work.txt")
				s.git(s.folder, "commit", "-qm", "small")
				commit := s.git(s.folder, "rev-parse", "HEAD")
				w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, stopped: func() bool { return false }, r: &run{Folder: s.folder, Version: "1.1.0", Base: base, Commit: commit}}
				sess := &session{Step: tc.step, Folder: s.folder, Commit: commit}
				if got := w.budgetMinutes(sess); got != tc.want {
					t.Fatalf("budgetMinutes(%s) = %d, want %d", tc.name, got, tc.want)
				}
			})
		}
	})

	t.Run("diff numstat escalation for small review and test", func(t *testing.T) {
		smallSpecs := `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`
		highSpecs := `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"high","touches":["work.txt"]}]`

		makeCommit := func(s *stand, lines int, binary bool) (base, commit string) {
			base = s.git(s.folder, "rev-parse", "HEAD")
			if binary {
				var b []byte
				for i := 0; i < 64; i++ {
					b = append(b, byte(i), 0, 255)
				}
				os.WriteFile(filepath.Join(s.folder, "img.bin"), b, 0o644)
				s.git(s.folder, "add", "img.bin")
			} else {
				writeFile(s.t, filepath.Join(s.folder, "work.txt"), strings.Repeat("line\n", lines))
				s.git(s.folder, "add", "work.txt")
			}
			s.git(s.folder, "commit", "-qm", "change")
			return base, s.git(s.folder, "rev-parse", "HEAD")
		}

		// 99 lines + huge untracked file => still 20
		s := newStand(t)
		setVersionSpecs(s, smallSpecs)
		base, commit := makeCommit(s, 99, false)
		writeFile(t, filepath.Join(s.folder, "untracked.txt"), strings.Repeat("u\n", 200))
		w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, stopped: func() bool { return false }, r: &run{Folder: s.folder, Version: "1.1.0", Base: base, Commit: commit}}
		if got := w.budgetMinutes(&session{Step: "review", Folder: s.folder, Commit: commit}); got != 20 {
			t.Fatalf("99 lines + untracked review = %d, want 20", got)
		}
		if got := w.budgetMinutes(&session{Step: "test", Folder: s.folder, Commit: commit}); got != 20 {
			t.Fatalf("99 lines + untracked test = %d, want 20", got)
		}

		// 100 lines => review/test 45, build still 45
		s2 := newStand(t)
		setVersionSpecs(s2, smallSpecs)
		base2, commit2 := makeCommit(s2, 100, false)
		w2 := &workflow{desk: s2, folder: s2.folder, version: "1.1.0", out: &s2.out, stopped: func() bool { return false }, r: &run{Folder: s2.folder, Version: "1.1.0", Base: base2, Commit: commit2}}
		if got := w2.budgetMinutes(&session{Step: "review", Folder: s2.folder, Commit: commit2}); got != 45 {
			t.Fatalf("100 lines review = %d, want 45", got)
		}
		if got := w2.budgetMinutes(&session{Step: "test", Folder: s2.folder, Commit: commit2}); got != 45 {
			t.Fatalf("100 lines test = %d, want 45", got)
		}
		if got := w2.budgetMinutes(&session{Step: "build", Folder: s2.folder, Commit: commit2}); got != 45 {
			t.Fatalf("100 lines build = %d, want 45", got)
		}

		// Binary file (dash in numstat) => 45
		s3 := newStand(t)
		setVersionSpecs(s3, smallSpecs)
		base3, commit3 := makeCommit(s3, 0, true)
		w3 := &workflow{desk: s3, folder: s3.folder, version: "1.1.0", out: &s3.out, stopped: func() bool { return false }, r: &run{Folder: s3.folder, Version: "1.1.0", Base: base3, Commit: commit3}}
		if got := w3.budgetMinutes(&session{Step: "review", Folder: s3.folder, Commit: commit3}); got != 45 {
			t.Fatalf("binary review = %d, want 45", got)
		}

		// Unreadable diff => 45
		s4 := newStand(t)
		setVersionSpecs(s4, smallSpecs)
		w4 := &workflow{desk: s4, folder: s4.folder, version: "1.1.0", out: &s4.out, stopped: func() bool { return false }, r: &run{Folder: s4.folder, Version: "1.1.0", Base: "deadbeef", Commit: "cafebabe"}}
		if got := w4.budgetMinutes(&session{Step: "review", Folder: s4.folder, Commit: "cafebabe"}); got != 45 {
			t.Fatalf("unreadable diff review = %d, want 45", got)
		}

		// High stays 70 even with 150 lines
		s5 := newStand(t)
		setVersionSpecs(s5, highSpecs)
		base5, commit5 := makeCommit(s5, 150, false)
		w5 := &workflow{desk: s5, folder: s5.folder, version: "1.1.0", out: &s5.out, stopped: func() bool { return false }, r: &run{Folder: s5.folder, Version: "1.1.0", Base: base5, Commit: commit5}}
		if got := w5.budgetMinutes(&session{Step: "review", Folder: s5.folder, Commit: commit5}); got != 70 {
			t.Fatalf("high 150 lines review = %d, want 70", got)
		}
	})
}

func TestJCK075WrapUpGraceAndBudgetWait(t *testing.T) {
	s := newStand(t)
	setVersionSpecs(s, `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`)
	var buildTerm *standTerm
	var wrapAt time.Time
	var waitSawUnchanged bool
	var sawGraceSay, sawUnderBudgetClean bool
	var sawBudgetWaitAt time.Time

	s.agent = func(a *part) {
		if a.step != "build" {
			a.usual()
			return
		}
		if a.turn == 1 {
			buildTerm = a.term
			// Stay working past 45m budget + 5m grace + another look.
			// At 44m, nothing typed and Waiting empty.
			s.later(44*time.Minute, func() {
				r := runOf(s.folder, "1.1.0")
				if r != nil && r.Waiting == "" && !slices.Contains(s.typed, jck075WrapUp) {
					sawUnderBudgetClean = true
				}
			})
			// At 47m (inside 5m grace after wrap-up at ~45m), Say stays wrap-up.
			s.later(49*time.Minute, func() {
				r := runOf(s.folder, "1.1.0")
				if r != nil && r.Waiting == "" && r.Say == jck075WrapUp {
					sawGraceSay = true
				}
			})
			// At 57m (well past 5m grace), budget wait must be set and stay unchanged on next look.
			s.later(57*time.Minute, func() {
				r := runOf(s.folder, "1.1.0")
				wantWait := jck075WaitMsg("build", 45)
				if r != nil && r.Waiting == wantWait && r.Say == "Waiting: "+wantWait {
					sawBudgetWaitAt = s.clock
				}
			})
			s.later(63*time.Minute, func() {
				r := runOf(s.folder, "1.1.0")
				wantWait := jck075WaitMsg("build", 45)
				if r != nil && r.Waiting == wantWait && r.Say == "Waiting: "+wantWait {
					waitSawUnchanged = true
				}
				// Now report immediately: verdict must be taken and wait cleared.
				a.say("**BUILT " + a.commit() + "**\n\nDone late.")
			})
			wrapAt = s.clock
			return
		}
		// Ignore the wrap-up message delivery so it stays working.
		_ = wrapAt
		_ = buildTerm
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
	if !sawUnderBudgetClean {
		t.Error("under budget (44m): expected no wrap-up typed and empty Waiting")
	}
	if count := countExact(s.typed, jck075WrapUp); count != 1 {
		t.Errorf("wrap-up sent %d times, want 1", count)
	}
	if !sawGraceSay {
		t.Error("during 5m grace: expected empty Waiting and Say == wrap-up")
	}
	if sawBudgetWaitAt.IsZero() {
		t.Error("expected budget wait set after 5m grace")
	}
	if !waitSawUnchanged {
		t.Error("expected budget wait and Say to stay unchanged while still working")
	}
}

func countExact(list []string, want string) int {
	n := 0
	for _, x := range list {
		if x == want {
			n++
		}
	}
	return n
}

func TestJCK075VerdictDuringGraceIsTakenImmediately(t *testing.T) {
	s := newStand(t)
	setVersionSpecs(s, `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`)
	var reportedAt time.Time
	s.agent = func(a *part) {
		if a.step != "build" {
			a.usual()
			return
		}
		if a.turn == 1 {
			// Stay working until wrap-up arrives; when wrap-up arrives, report right away.
			return
		}
		if strings.Contains(a.text, jck075WrapUp) {
			reportedAt = s.clock
			a.say("**BUILT " + a.commit() + "**\n\nWrapped up.")
		}
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
	if reportedAt.IsZero() {
		t.Fatal("wrap-up was never received by builder")
	}
	if count := countExact(s.typed, jck075WrapUp); count != 1 {
		t.Errorf("wrap-up sent %d times, want 1", count)
	}
}

func TestJCK075PersonWaitStretchAndGraceResume(t *testing.T) {
	s := newStand(t)
	setVersionSpecs(s, `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`)
	var sawWrapDuringGraceAfterWait bool
	var wrapSentBeforeWaitEnd bool
	s.agent = func(a *part) {
		if a.step != "build" {
			a.usual()
			return
		}
		if a.turn == 1 {
			// Block -> dialog -> can't-go-on stretch from 10m to 40m (30m paused).
			s.later(10*time.Minute, func() {
				a.term.status = "blocked"
				a.term.msg = "trust?"
			})
			s.later(20*time.Minute, func() {
				a.term.status = "idle"
				s.screens[a.term.name] = screenOf(t, "claude-list")
			})
			s.later(30*time.Minute, func() {
				delete(s.screens, a.term.name)
				synthetic(a, "You've hit your session limit · resets 3pm") // an error is tried again (JCK-125), a limit is waited on
			})
			s.later(40*time.Minute, func() {
				s.write(a.term, false, "carry on")
				// 30m of wait should NOT count, so counted time is ~10m (well under 45m).
				wrapSentBeforeWaitEnd = slices.Contains(s.typed, jck075WrapUp)
				a.term.status = "working"
				a.term.msg = ""
			})
			// Counted time hits 45m at wall time ~75m (30m paused + 45m working).
			// At wall time ~79m (inside grace), cause a 10m person-wait and clear it.
			s.later(79*time.Minute, func() {
				a.term.status = "blocked"
				a.term.msg = "approve?"
			})
			s.later(89*time.Minute, func() {
				a.term.status = "working"
				a.term.msg = ""
			})
			s.later(90*time.Minute, func() {
				r := runOf(s.folder, "1.1.0")
				if r != nil && r.Waiting == "" && r.Say == jck075WrapUp {
					sawWrapDuringGraceAfterWait = true
				}
				a.say("**BUILT " + a.commit() + "**\n\nDone.")
			})
			return
		}
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
	if wrapSentBeforeWaitEnd {
		t.Error("wrap-up was sent during or right after a paused stretch (wait time was counted)")
	}
	if !sawWrapDuringGraceAfterWait {
		t.Error("after person-wait ended inside 5m grace, expected Say == wrap-up (not at work again)")
	}
}

func TestJCK075WaitEndsPastBudgetSendsWrapUpOnSameLook(t *testing.T) {
	s := newStand(t)
	setVersionSpecs(s, `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`)
	var sayAfterWait string
	var typedDuringWait bool
	s.agent = func(a *part) {
		if a.step != "build" {
			a.usual()
			return
		}
		if a.turn == 1 {
			// Work 44m, then wait 20m -> counted 44m during wait.
			s.later(44*time.Minute, func() {
				synthetic(a, "You've hit your session limit · resets 3pm") // an error is tried again (JCK-125), a limit is waited on
			})
			s.later(55*time.Minute, func() {
				typedDuringWait = slices.Contains(s.typed, jck075WrapUp)
			})
			s.later(64*time.Minute, func() {
				a.term.status = "working"
				a.term.msg = ""
			})
			// Let it run 2 more working minutes so counted crosses 45m -> wrap-up fires.
			s.later(68*time.Minute, func() {
				if r := runOf(s.folder, "1.1.0"); r != nil {
					sayAfterWait = r.Say
				}
				a.say("**BUILT " + a.commit() + "**\n\nDone.")
			})
			return
		}
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
	if typedDuringWait {
		t.Error("wrap-up must not be sent while waiting")
	}
	if sayAfterWait != jck075WrapUp {
		t.Errorf("Say after wait ended past budget = %q, want wrap-up %q", sayAfterWait, jck075WrapUp)
	}
}

func TestJCK075WaitEndsAlreadyPastBudgetSendsWrapUpNotAtWork(t *testing.T) {
	s := newStand(t)
	setVersionSpecs(s, `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`)
	var sayImmediately string
	// Start a session already past 45m via Started backdated, currently waiting on limit.
	base := s.git(s.folder, "rev-parse", "HEAD")
	wt := filepath.Join(s.home, "wt-build")
	s.git(s.folder, "worktree", "add", "-q", "-b", "release/v1.1.0", wt, base)
	term := &standTerm{name: "t11", harness: claude, id: newID(), folder: wt, glance: glance{live: true, born: 1}}
	s.terms[term.name] = term
	s.write(term, false, "(Barrage, ref abc)\n\nBuild 1.1.0")
	synthetic(&part{s: s, term: term}, "You've hit your session limit · resets 3pm")
	// Set WaitBegan to 10m ago, Started to 60m ago -> counted is 50m (> 45m)!
	sess := &session{
		Step: "build", Round: 1, Skill: "build-spec", Harness: claude, ID: term.id,
		Ref: "abc", Message: "(Barrage, ref abc)\n\nBuild 1.1.0", Sent: true,
		Terminal: term.name, Born: 1, Folder: wt,
		Started: s.clock.Add(-60 * time.Minute), LegStarted: s.clock.Add(-60 * time.Minute),
	}
	r := &run{Folder: s.folder, Version: "1.1.0", State: "running", Branch: "release/v1.1.0", Worktree: wt, Base: base, Sessions: []*session{sess}}
	if err := r.save(); err != nil {
		t.Fatal(err)
	}
	w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, stopped: func() bool { return false }, r: r}
	// First look hits the limit's wait, recording WaitBegan.
	s.later(1*time.Second, func() {
		if r.Waiting == "" {
			t.Error("expected wait to be set at the limit")
		}
		term.status = "working"
		term.msg = ""
	})
	s.later(12*time.Second, func() {
		sayImmediately = r.Say
		term.status = "done"
		s.write(term, true, "BUILT "+base+"\n\nok")
	})
	if err := w.hear(sess, func(*session, string) (string, string, string) {
		if len(turnsOf(term.harness, term.id)) > 1 {
			return "BUILT", base, ""
		}
		return "", "", "missing"
	}); err != nil {
		t.Fatal(err)
	}
	if sayImmediately != jck075WrapUp {
		t.Errorf("Say when wait ended already past budget = %q, want %q", sayImmediately, jck075WrapUp)
	}
	if count := countExact(s.typed, jck075WrapUp); count != 1 {
		t.Errorf("wrap-up sent %d times, want 1", count)
	}
}

func TestJCK075StoppedAndGoResetsLegBudget(t *testing.T) {
	s := newStand(t)
	setVersionSpecs(s, `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`)
	stoppedOnce := false
	wrapCount := 0
	s.agent = func(a *part) {
		if a.step != "build" {
			a.usual()
			return
		}
		if strings.Contains(a.text, jck075WrapUp) {
			wrapCount++
			if !stoppedOnce {
				stoppedOnce = true
				a.say("STOPPED ran out of time")
				return
			}
			a.say("**BUILT " + a.commit() + "**\n\nSecond leg finished.")
			return
		}
		// Both first leg and post-go leg stay working until wrap-up arrives.
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
	if wrapCount != 2 {
		t.Errorf("expected 2 wrap-ups across two legs (STOPPED then go), got %d", wrapCount)
	}
}

func TestJCK075FailedWrapUpSendRetriedWithoutEnding(t *testing.T) {
	s := newStand(t)
	setVersionSpecs(s, `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`)
	failOnce := true
	s.sending = func(_ string, text string) error {
		if text == jck075WrapUp && failOnce {
			failOnce = false
			s.swallow = true
			return errors.New("transient send failure")
		}
		s.swallow = false
		return nil
	}
	s.agent = func(a *part) {
		if a.step != "build" {
			a.usual()
			return
		}
		if strings.Contains(a.text, jck075WrapUp) {
			a.say("**BUILT " + a.commit() + "**\n\nGot retry.")
		}
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
	if failOnce {
		t.Fatal("failed send was never attempted")
	}
	// s.typed records both the failed and succeeded attempt; verify exactly 2 calls (1 failed + 1 succeeded, no 3rd).
	if count := countExact(s.typed, jck075WrapUp); count != 2 {
		t.Errorf("wrap-up send attempts = %d, want 2 (1 fail + 1 success)", count)
	}
}

func TestJCK075StopAndContinueDoesNotCountDowntimeOrDoubleCountWait(t *testing.T) {
	s := newStand(t)
	setVersionSpecs(s, `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`)
	stopped := false
	s.stopAt = func() bool { return stopped }
	var wrapSentEarly bool

	s.agent = func(a *part) {
		if a.step != "build" {
			a.usual()
			return
		}
		if a.turn == 1 {
			// Work 10m, wait 10m (10..20m), stop at 20m.
			s.later(10*time.Minute, func() {
				synthetic(a, "You've hit your session limit · resets 3pm") // an error is tried again (JCK-125), a limit is waited on
			})
			s.later(20*time.Minute, func() {
				stopped = true
			})
			return
		}
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	if r := runOf(s.folder, "1.1.0"); r == nil || r.State != "stopped" {
		t.Fatalf("expected stopped run state, got %+v", r)
	}
	// 60m pass while stopped (total wall 80m, counted only 10m).
	s.clock = s.clock.Add(60 * time.Minute)
	stopped = false
	s.agent = func(a *part) {
		if a.step != "build" {
			a.usual()
			return
		}
		if strings.Contains(a.text, jck075WrapUp) {
			a.say("**BUILT " + a.commit() + "**\n\nAfter continue.")
		}
	}
	// Resume working; counted time should be 10m, so after 20 more working minutes (30m counted) no wrap-up yet.
	for _, tm := range s.terms {
		if tm.live {
			tm.status = "working"
			tm.msg = ""
		}
	}
	s.later(20*time.Minute, func() {
		wrapSentEarly = slices.Contains(s.typed, jck075WrapUp)
	})
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	if wrapSentEarly {
		t.Error("wrap-up sent too early after Stop/Continue (downtime or wait was miscounted)")
	}
	s.readyToShip("build1 review1")
}

func TestJCK075CrashWithOpenWaitClosesAtLastLookWithoutDoubleCount(t *testing.T) {
	s := newStand(t)
	setVersionSpecs(s, `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`)
	base := s.git(s.folder, "rev-parse", "HEAD")
	wt := filepath.Join(s.home, "wt-crash")
	s.git(s.folder, "worktree", "add", "-q", "-b", "release/v1.1.0", wt, base)
	term := &standTerm{name: "t11", harness: claude, id: newID(), folder: wt, glance: glance{live: true, born: 1, status: "working"}}
	s.terms[term.name] = term
	s.write(term, false, "(Barrage, ref cr1)\n\nskills/build-spec/SKILL.md\nBuild 1.1.0")
	writeFile(t, filepath.Join(s.folder, "roadmap.json"), fmt.Sprintf(`{
  "current": "1.0.0",
  "versions": [
    {"version": "1.0.0", "status": "current", "specs": []},
    {"version": "1.1.0", "status": "planned", "ready": true,
     "stage": {"at": "build", "round": 1, "since": %q},
     "specs": [{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]}
  ]
}
`, s.clock.Add(-80*time.Minute).Format(time.RFC3339)))
	// Worked 10m (0..10m), wait opened at 10m, last look saved at 20m, crashed, now 80m.
	// Paused should be (20-10) + (80-20) = 70m, counted = 80 - 70 = 10m (NOT 0m and NOT 80m).
	r := &run{
		Folder: s.folder, Version: "1.1.0", State: "running", Waiting: "the build session can't go on: limit",
		Branch: "release/v1.1.0", Worktree: wt, Base: base,
		Sessions: []*session{{
			Step: "build", Round: 1, Skill: "build-spec", Harness: claude, ID: term.id,
			Ref: "cr1", Message: "(Barrage, ref cr1)\n\nBuild 1.1.0", Sent: true,
			Terminal: term.name, Born: 1, Folder: wt,
			Started:    s.clock.Add(-80 * time.Minute),
			LegStarted: s.clock.Add(-80 * time.Minute),
			WaitBegan:  s.clock.Add(-70 * time.Minute),
			LastLook:   s.clock.Add(-60 * time.Minute),
		}},
	}
	if err := r.save(); err != nil {
		t.Fatal(err)
	}
	var wrapAt30, wrapAt38 bool
	s.agent = func(a *part) {
		if a.step != "build" {
			a.usual()
			return
		}
		if strings.Contains(a.text, jck075WrapUp) {
			a.say("**BUILT " + a.commit() + "**\n\nAfter crash.")
		}
	}
	s.later(30*time.Minute, func() {
		// Counted = 10m + 30m = 40m (< 45m) -> no wrap-up yet.
		wrapAt30 = slices.Contains(s.typed, jck075WrapUp)
	})
	s.later(38*time.Minute, func() {
		// Counted = 10m + 38m = 48m (>= 45m) -> wrap-up must have fired!
		wrapAt38 = slices.Contains(s.typed, jck075WrapUp)
	})
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	if wrapAt30 {
		t.Error("after crash with open wait, wrap-up fired too early (counted was > 10m)")
	}
	if !wrapAt38 {
		t.Error("after crash with open wait, wrap-up did not fire on time (wait was double-counted)")
	}
	s.readyToShip("build1 review1")
}

func TestJCK075Pre072RunFileCountsFromFirstLookAfterContinue(t *testing.T) {
	s := newStand(t)
	setVersionSpecs(s, `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`)
	base := s.git(s.folder, "rev-parse", "HEAD")
	wt := filepath.Join(s.home, "wt-pre072")
	s.git(s.folder, "worktree", "add", "-q", "-b", "release/v1.1.0", wt, base)
	term := &standTerm{name: "t11", harness: claude, id: newID(), folder: wt, glance: glance{live: true, born: 1, status: "working"}}
	s.terms[term.name] = term
	s.write(term, false, "(Barrage, ref pre1)\n\nBuild 1.1.0")
	// Move roadmap to build stage so prepare() accepts the pre-0.7.2 run file.
	writeFile(t, filepath.Join(s.folder, "roadmap.json"), fmt.Sprintf(`{
  "current": "1.0.0",
  "versions": [
    {"version": "1.0.0", "status": "current", "specs": []},
    {"version": "1.1.0", "status": "planned", "ready": true,
     "stage": {"at": "build", "round": 1, "since": %q},
     "specs": [{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]}
  ]
}
`, s.clock.Add(-2*time.Hour).Format(time.RFC3339)))
	// Write a pre-0.7.2 run JSON: started 2 hours ago, NO budget fields at all!
	rPath := filepath.Join(runsDir(), filepath.Base(s.folder)+"-1.1.0.json")
	os.MkdirAll(filepath.Dir(rPath), 0o700)
	preJSON := fmt.Sprintf(`{
  "folder": %q,
  "version": "1.1.0",
  "state": "stopped",
  "branch": "release/v1.1.0",
  "worktree": %q,
  "base": %q,
  "sessions": [{
    "step": "build",
    "round": 1,
    "skill": "build-spec",
    "harness": "claude",
    "id": %q,
    "ref": "pre1",
    "message": "(Barrage, ref pre1)\n\nBuild 1.1.0",
    "sent": true,
    "terminal": %q,
    "born": 1,
    "folder": %q,
    "started": %q
  }]
}`, s.folder, wt, base, term.id, term.name, wt, s.clock.Add(-2*time.Hour).Format(time.RFC3339))
	writeFile(t, rPath, preJSON)

	var wrapSentEarly bool
	s.later(10*time.Minute, func() {
		wrapSentEarly = slices.Contains(s.typed, jck075WrapUp)
		term.status = "done"
		commit := func() string {
			writeFile(t, filepath.Join(wt, "work.txt"), "ok\n")
			s.git(wt, "add", "work.txt")
			s.git(wt, "commit", "-qm", "ok")
			return s.git(wt, "rev-parse", "HEAD")
		}()
		s.write(term, true, "BUILT "+commit+"\n\ndone")
	})
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	if wrapSentEarly {
		t.Error("pre-0.7.2 run file counted old Started instead of first look after Continue")
	}
	s.readyToShip("build1 review1")
}

// --- JCK-080: at work again ---

func TestJCK080SessionAtWorkAgainAfterLimitWait(t *testing.T) {
	for _, step := range []string{"build", "review"} {
		t.Run(step, func(t *testing.T) {
			s := newStand(t)
			setVersionSpecs(s, `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`)
			hit := false
			var sawWorkingSay, sawAtWorkWaiting, sawAtWorkSay string
			s.agent = func(a *part) {
				if a.step != step || hit {
					a.usual()
					return
				}
				hit = true
				s.later(10*time.Second, func() {
					if r := runOf(s.folder, "1.1.0"); r != nil {
						sawWorkingSay = r.Say
					}
				})
				// Hit limit (error wait).
				s.append(a.term, map[string]any{"type": "assistant", "timestamp": s.clock, "message": map[string]any{"model": "<synthetic>", "content": []any{map[string]string{"type": "text", "text": "You've hit your session limit · resets 3pm"}}}})
				a.term.status = "done"
				s.later(5*time.Minute, func() {
					a.term.status = "working"
				})
				s.later(6*time.Minute, func() {
					if r := runOf(s.folder, "1.1.0"); r != nil {
						sawAtWorkWaiting = r.Waiting
						sawAtWorkSay = r.Say
					}
					a.usual()
				})
			}
			if err := s.start(); err != nil {
				t.Fatal(err)
			}
			s.readyToShip("build1 review1")
			if sawAtWorkWaiting != "" {
				t.Errorf("waiting after %s resumed = %q, want empty", step, sawAtWorkWaiting)
			}
			want := fmt.Sprintf("The %s session is at work again.", step)
			if sawAtWorkSay != want {
				t.Errorf("Say after %s resumed = %q, want %q", step, sawAtWorkSay, want)
			}
			_ = sawWorkingSay
		})
	}
}

func TestJCK080KeepsInitialSayWhenNotJustWaited(t *testing.T) {
	s := newStand(t)
	setVersionSpecs(s, `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`)
	var sawSay string
	s.agent = func(a *part) {
		if a.step != "build" {
			a.usual()
			return
		}
		s.later(5*time.Minute, func() {
			if r := runOf(s.folder, "1.1.0"); r != nil {
				sawSay = r.Say
			}
			a.usual()
		})
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
	if !strings.HasPrefix(sawSay, "Building, round 1") {
		t.Errorf("Say while working without prior wait = %q, want prefix %q", sawSay, "Building, round 1")
	}
}

func TestJCK080GraceAndBudgetWaitDoNotShowAtWorkAgain(t *testing.T) {
	s := newStand(t)
	setVersionSpecs(s, `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`)
	var sawGraceWaitSay, sawGraceResumedSay, sawBudgetWaitSay, sawBudgetStillWorkingSay string
	s.agent = func(a *part) {
		if a.step != "build" {
			a.usual()
			return
		}
		if a.turn == 1 {
			// Stay working until 45m budget triggers wrap-up (~45..47m).
			// At 48m (inside grace), enter a person-wait and verify Say shows "Waiting: ...".
			s.later(48*time.Minute, func() {
				a.term.status = "blocked"
				a.term.msg = "confirm?"
			})
			s.later(49*time.Minute, func() {
				if r := runOf(s.folder, "1.1.0"); r != nil {
					sawGraceWaitSay = r.Say
				}
				a.term.status = "working"
				a.term.msg = ""
			})
			s.later(50*time.Minute, func() {
				if r := runOf(s.folder, "1.1.0"); r != nil {
					sawGraceResumedSay = r.Say
				}
			})
			// Past 5m counted grace (~52..55m) -> budget wait.
			s.later(58*time.Minute, func() {
				if r := runOf(s.folder, "1.1.0"); r != nil {
					sawBudgetWaitSay = r.Say
				}
			})
			s.later(64*time.Minute, func() {
				if r := runOf(s.folder, "1.1.0"); r != nil {
					sawBudgetStillWorkingSay = r.Say
				}
				a.say("**BUILT " + a.commit() + "**\n\nDone.")
			})
			return
		}
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
	if !strings.HasPrefix(sawGraceWaitSay, "Waiting: ") {
		t.Errorf("person-wait during grace Say = %q, want Waiting: ...", sawGraceWaitSay)
	}
	if sawGraceResumedSay != jck075WrapUp {
		t.Errorf("after person-wait ended inside grace Say = %q, want wrap-up %q", sawGraceResumedSay, jck075WrapUp)
	}
	wantWait := "Waiting: " + jck075WaitMsg("build", 45)
	if sawBudgetWaitSay != wantWait {
		t.Errorf("budget wait Say = %q, want %q", sawBudgetWaitSay, wantWait)
	}
	if sawBudgetStillWorkingSay != wantWait {
		t.Errorf("budget wait while still working Say = %q, want %q", sawBudgetStillWorkingSay, wantWait)
	}
}

// --- JCK-116: spec touches scope check and hard correction/token caps ---

func TestJCK116OutOfScopeEditStopsBeforeReview(t *testing.T) {
	s := newStand(t)
	setVersionSpecs(s, `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["mine/workflow.go","src"]}]`)
	s.agent = func(a *part) {
		if a.step != "build" {
			a.usual()
			return
		}
		writeFile(t, filepath.Join(a.term.folder, "mine/workflow.go"), "ok\n")
		writeFile(t, filepath.Join(a.term.folder, "src/util.go"), "ok\n")
		writeFile(t, filepath.Join(a.term.folder, "src-extra/bad.go"), "bad\n")
		writeFile(t, filepath.Join(a.term.folder, "unrelated.txt"), "bad\n")
		s.git(a.term.folder, "add", ".")
		s.git(a.term.folder, "commit", "-qm", "mixed edits")
		a.say("**BUILT " + a.head() + "**\n\nDone.")
	}
	err := s.start()
	if err == nil {
		t.Fatal("expected run to end on out-of-scope edits before review")
	}
	if s.at() != "build" {
		t.Errorf("stage = %q, want build (must stop before review)", s.at())
	}
	if n := s.tasks("adversarial-review"); n != 0 {
		t.Errorf("review started %d times, want 0", n)
	}
	for _, want := range []string{"src-extra/bad.go", "unrelated.txt"} {
		if !strings.Contains(s.waiting(), want) {
			t.Errorf("waiting %q missing out-of-scope file %q", s.waiting(), want)
		}
		if len(s.told) == 0 || !strings.Contains(s.told[len(s.told)-1], want) {
			t.Errorf("orchestrator notice %q missing out-of-scope file %q", s.told, want)
		}
	}
	for _, okFile := range []string{"mine/workflow.go", "src/util.go"} {
		if strings.Contains(s.waiting(), okFile) {
			t.Errorf("in-scope file %q wrongly flagged in waiting %q", okFile, s.waiting())
		}
	}
}

func TestJCK116NoTouchesSkipsScopeCheck(t *testing.T) {
	s := newStand(t)
	setVersionSpecs(s, `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small"}]`)
	s.agent = func(a *part) {
		if a.step != "build" {
			a.usual()
			return
		}
		writeFile(t, filepath.Join(a.term.folder, "anywhere.txt"), "ok\n")
		s.git(a.term.folder, "add", "anywhere.txt")
		s.git(a.term.folder, "commit", "-qm", "no touches declared")
		a.say("**BUILT " + a.head() + "**\n\nDone.")
	}
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
}

func TestJCK116HardCorrectionCapEndsRunAndNotifies(t *testing.T) {
	s := newStand(t)
	s.agent = func(a *part) {
		if a.step == "review" {
			a.say("BLOCKED " + a.head() + "\n\nStill broken.")
			return
		}
		a.usual()
	}
	origCap := hardRoundsMost
	hardRoundsMost = 2
	t.Cleanup(func() { hardRoundsMost = origCap })

	err := s.start()
	if err == nil {
		t.Fatal("expected run to end at hard correction cap")
	}
	if !strings.Contains(strings.ToLower(s.waiting()), "cap") && !strings.Contains(strings.ToLower(s.waiting()), "correction") {
		t.Errorf("waiting %q does not mention hard correction cap", s.waiting())
	}
	if len(s.told) == 0 {
		t.Fatal("expected orchestrator to be notified on hard correction cap")
	}
	if strings.Contains(s.told[len(s.told)-1], "--again") {
		t.Errorf("hard correction cap notice should not suggest --again: %q", s.told[len(s.told)-1])
	}
}

func TestJCK116HardTokenCapEndsRunAndNotifies(t *testing.T) {
	s := newStand(t)
	origCap := hardTokensMost
	hardTokensMost = 50 // stand writes 10 input + 100 cached + 1 output = 111 tokens per assistant turn
	t.Cleanup(func() { hardTokensMost = origCap })

	err := s.start()
	if err == nil {
		t.Fatal("expected run to end at hard token cap")
	}
	if !strings.Contains(strings.ToLower(s.waiting()), "token") {
		t.Errorf("waiting %q does not mention token cap", s.waiting())
	}
	if len(s.told) == 0 || !strings.Contains(strings.ToLower(s.told[len(s.told)-1]), "token") {
		t.Errorf("expected orchestrator notice mentioning token cap, got %q", s.told)
	}
}

func TestJCK089RepoRootAndFreeTree(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	jack := cleanPath(panDir())
	wantRoot := cleanPath(filepath.Join(home, ".config", "herdr-app"))

	wJack := &workflow{folder: jack, version: "0.7.6"}
	if got := wJack.repoRoot(); got != wantRoot {
		t.Fatalf("jack repoRoot() = %q, want %q", got, wantRoot)
	}
	tree := wJack.freeTree("0.7.6-build")
	wantPrefix := wantRoot + "-worktrees" + string(filepath.Separator)
	if !strings.HasPrefix(tree, wantPrefix) {
		t.Fatalf("jack freeTree() = %q, want prefix %q", tree, wantPrefix)
	}

	other := filepath.Join(wantRoot, "mine", "other")
	wOther := &workflow{folder: other, version: "0.7.6"}
	if got := wOther.repoRoot(); got != other {
		t.Fatalf("other nested repoRoot() = %q, want %q", got, other)
	}
}

func TestJCK089PrepareAcceptsJackRejectsOtherNested(t *testing.T) {
	s := newStand(t)
	home := t.TempDir()
	setHome(t, home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))

	root := filepath.Join(home, ".config", "herdr-app")
	jack := filepath.Join(root, "mine", "pan")
	other := filepath.Join(root, "mine", "other")
	for _, d := range []string{jack, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	runGit := func(args ...string) {
		t.Helper()
		if _, err := git(root, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.email", "t@example.com")
	runGit("config", "user.name", "Test")
	roadmap := `{"versions":[{"version":"0.7.6","name":"Test","status":"planned","ready":true,"specs":[{"id":"S-1","status":"pending","title":"A","proof":"p","touches":["README.md"]}]}]}`
	if err := os.WriteFile(filepath.Join(jack, "roadmap.json"), []byte(roadmap), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "roadmap.json"), []byte(roadmap), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", ".")
	runGit("commit", "-m", "init")

	wJack := &workflow{folder: cleanPath(jack), version: "0.7.6", desk: s}
	if err := wJack.prepare(); err != nil {
		t.Fatalf("prepare() on mine/pan failed: %v", err)
	}

	wOther := &workflow{folder: cleanPath(other), version: "0.7.6", desk: s}
	err := wOther.prepare()
	if err == nil || !strings.Contains(err.Error(), "inside another git project") {
		t.Fatalf("prepare() on mine/other = %v, want 'inside another git project' error", err)
	}
}

func TestJCK089BriefsPassFolderFlag(t *testing.T) {
	s := newStand(t)
	var briefs []string
	s.agent = func(a *part) {
		if a.turn == 1 {
			briefs = append(briefs, a.text)
		}
		if a.step == "build" {
			a.say("BUILT " + a.commit())
		} else {
			a.say("PASS " + a.head())
		}
	}
	if err := s.start(); err != nil {
		t.Fatalf("run: %v", err)
	}
	wantFlag := "--folder " + s.folder
	for _, step := range []string{"build", "review", "test"} {
		found := false
		for _, text := range briefs {
			if strings.Contains(text, "roadmap show") && strings.Contains(text, wantFlag) {
				if step == "build" && strings.Contains(text, "Build ") {
					found = true
				}
				if step == "review" && strings.Contains(text, "Review ") {
					found = true
				}
				if step == "test" && strings.Contains(text, "Test ") {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("%s brief did not include roadmap show with %q", step, wantFlag)
		}
	}
}

func TestJCK089JackOrchestratorReturnsPanAndSpace(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	jack := cleanPath(panDir())
	spaces := []appSpace{
		{ID: "sp-arcadery", Folder: jack},
		{ID: "sp-other", Folder: filepath.Join(home, "other")},
	}
	term, space := panOrchestrator(spaces, jack, func() string { return "jack-live-addr" })
	if term != "jack-live-addr" || space != "sp-arcadery" {
		t.Fatalf("panOrchestrator() = (%q, %q), want (\"jack-live-addr\", \"sp-arcadery\")", term, space)
	}
	term2, space2 := panOrchestrator(nil, jack, func() string { return "jack-live-addr" })
	if term2 != "jack-live-addr" || space2 != "" {
		t.Fatalf("panOrchestrator(no space) = (%q, %q), want (\"jack-live-addr\", \"\")", term2, space2)
	}
}

func TestJCK077ReviewSizeSmallVsFull(t *testing.T) {
	t.Run("small risk and small diff", func(t *testing.T) {
		s := newStand(t)
		writeFile(t, filepath.Join(s.folder, "roadmap.json"), `{"versions":[{"version":"1.1.0","name":"Small","status":"planned","ready":true,"specs":[{"id":"S-1","status":"pending","risk":"small","title":"A","proof":"p","touches":["work.txt"]}]}]}`)
		var reviewBrief, buildBrief, testBrief string
		s.agent = func(a *part) {
			if a.turn == 1 {
				switch a.step {
				case "build":
					buildBrief = a.text
				case "review":
					reviewBrief = a.text
				case "test":
					testBrief = a.text
				}
			}
			if a.step == "build" {
				a.say("BUILT " + a.commit())
			} else {
				a.say("PASS " + a.head())
			}
		}
		if err := s.start(); err != nil {
			t.Fatalf("run: %v", err)
		}
		if !strings.Contains(strings.ToLower(reviewBrief), "single-reviewer") || !strings.Contains(strings.ToLower(reviewBrief), "no subagents") {
			t.Errorf("small review brief missing single-reviewer/no subagents: %q", reviewBrief)
		}
		if strings.Contains(strings.ToLower(buildBrief), "single-reviewer") || strings.Contains(strings.ToLower(testBrief), "single-reviewer") {
			t.Errorf("build/test brief should not contain review sizing text")
		}
		r := runOf(s.folder, "1.1.0")
		var rev *session
		for _, x := range r.Sessions {
			if x.Step == "review" {
				rev = x
			}
		}
		if rev == nil || rev.ReviewSize != "small" {
			t.Fatalf("review session ReviewSize = %v, want \"small\"", rev)
		}
	})

	t.Run("normal risk gets full review", func(t *testing.T) {
		s := newStand(t)
		var reviewBrief string
		s.agent = func(a *part) {
			if a.turn == 1 && a.step == "review" {
				reviewBrief = a.text
			}
			if a.step == "build" {
				a.say("BUILT " + a.commit())
			} else {
				a.say("PASS " + a.head())
			}
		}
		if err := s.start(); err != nil {
			t.Fatalf("run: %v", err)
		}
		if !strings.Contains(strings.ToLower(reviewBrief), "multi-angle") || !strings.Contains(strings.ToLower(reviewBrief), "disprover") {
			t.Errorf("full review brief missing multi-angle/disprovers: %q", reviewBrief)
		}
		r := runOf(s.folder, "1.1.0")
		var rev *session
		for _, x := range r.Sessions {
			if x.Step == "review" {
				rev = x
			}
		}
		if rev == nil || rev.ReviewSize != "full" {
			t.Fatalf("review session ReviewSize = %v, want \"full\"", rev)
		}
	})

	t.Run("fix round keeps Reviewing a fix and review size", func(t *testing.T) {
		s := newStand(t)
		writeFile(t, filepath.Join(s.folder, "roadmap.json"), `{"versions":[{"version":"1.1.0","name":"Small","status":"planned","ready":true,"specs":[{"id":"S-1","status":"pending","risk":"small","title":"A","proof":"p","touches":["work.txt"]}]}]}`)
		var reviewBriefs []string
		s.agent = func(a *part) {
			if a.step == "review" && a.turn == 1 {
				reviewBriefs = append(reviewBriefs, a.text)
				if len(reviewBriefs) == 1 {
					a.say("BLOCKED " + a.head() + "\nfix one bug")
					return
				}
				a.say("PASS " + a.head())
				return
			}
			if a.step == "build" {
				a.say("BUILT " + a.commit())
				return
			}
			a.say("PASS " + a.head())
		}
		if err := s.start(); err != nil {
			t.Fatalf("run: %v", err)
		}
		if len(reviewBriefs) < 2 {
			t.Fatalf("expected 2 review rounds, got %d", len(reviewBriefs))
		}
		if !strings.Contains(reviewBriefs[1], "Reviewing a fix") || !strings.Contains(strings.ToLower(reviewBriefs[1]), "single-reviewer") {
			t.Errorf("fix review brief missing 'Reviewing a fix' or review size: %q", reviewBriefs[1])
		}
	})

	t.Run("reviewSizeFor edge cases", func(t *testing.T) {
		if got := reviewSizeFor("small", true, 99); got != "small" {
			t.Errorf("small < 100 = %q, want small", got)
		}
		if got := reviewSizeFor("small", true, 100); got != "full" {
			t.Errorf("small >= 100 = %q, want full", got)
		}
		if got := reviewSizeFor("small", false, 0); got != "full" {
			t.Errorf("unreadable/binary diff = %q, want full", got)
		}
		if got := reviewSizeFor("normal", true, 1); got != "full" {
			t.Errorf("normal = %q, want full", got)
		}
		if got := reviewSizeFor("high", true, 1); got != "full" {
			t.Errorf("high = %q, want full", got)
		}
	})

	t.Run("pre-0.7.6 empty ReviewSize formats say cleanly", func(t *testing.T) {
		if got := reviewSizeLabel(""); got != "" {
			t.Errorf("reviewSizeLabel(\"\") = %q, want \"\"", got)
		}
		if got := reviewSizeLabel("small"); !strings.Contains(got, "small") {
			t.Errorf("reviewSizeLabel(\"small\") = %q, want containing small", got)
		}
		if got := reviewSizeLabel("full"); !strings.Contains(got, "full") {
			t.Errorf("reviewSizeLabel(\"full\") = %q, want containing full", got)
		}
	})
}

func TestJCK094EffortFollowsRisk(t *testing.T) {
	if got := effortFor("small", 1); got != "medium" {
		t.Errorf("effortFor(small, 1) = %q, want medium", got)
	}
	if got := effortFor("normal", 1); got != "high" {
		t.Errorf("effortFor(normal, 1) = %q, want high", got)
	}
	if got := effortFor("high", 1); got != "high" {
		t.Errorf("effortFor(high, 1) = %q, want high", got)
	}
	if got := effortFor("", 1); got != "high" {
		t.Errorf("effortFor(\"\", 1) = %q, want high", got)
	}
	if got := effortFor("small", 2); got != "high" {
		t.Errorf("effortFor(small, 2) = %q, want high", got)
	}

	s := newStand(t)
	// (4) Pre-0.7.6 session with empty Effort defaults to "high" on Claude and Grok.
	argHas := func(args []string, flag, want string) bool {
		for i := 0; i+1 < len(args); i++ {
			if args[i] == flag && args[i+1] == want {
				return true
			}
		}
		return false
	}
	w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out}
	cArgs := w.argv(&session{Harness: claude, Model: "claude-sonnet-5-5", ID: "c1", Folder: s.folder})
	if !argHas(cArgs, "--effort", "high") {
		t.Errorf("Claude empty Effort argv missing --effort high: %v", cArgs)
	}
	gArgs := w.argv(&session{Harness: grokCLI, Model: "grok-4.7", ID: "g1", Folder: s.folder})
	if !argHas(gArgs, "--effort", "high") {
		t.Errorf("Grok empty Effort argv missing --effort high: %v", gArgs)
	}
	// Medium effort passes through to both Claude and Grok.
	cMed := w.argv(&session{Harness: claude, Model: "claude-sonnet-5-5", Effort: "medium", ID: "c2", Folder: s.folder})
	if !argHas(cMed, "--effort", "medium") {
		t.Errorf("Claude medium Effort argv missing --effort medium: %v", cMed)
	}
	gMed := w.argv(&session{Harness: grokCLI, Model: "grok-4.7", Effort: "medium", ID: "g2", Folder: s.folder})
	if !argHas(gMed, "--effort", "medium") {
		t.Errorf("Grok medium Effort argv missing --effort medium: %v", gMed)
	}
	// (5) Antigravity keeps modelFor(agy, strong) tiers.
	if got := modelFor(agy, false); got == modelFor(agy, true) {
		t.Errorf("Antigravity strong and standard models should differ: both %q", got)
	}
	// (6) OpenCode argv has no --effort flag.
	oArgs := w.argv(&session{Harness: opencodeCLI, Model: opencodeModel, Effort: "medium", ID: "ses_1", Folder: s.folder})
	for _, a := range oArgs {
		if a == "--effort" {
			t.Errorf("OpenCode argv should not include --effort: %v", oArgs)
		}
	}
	// (3) Builder reopen triggers when Effort changes (even when Model stays grok-4.7).
	lastMed := &session{Step: "build", Round: 1, Harness: grokCLI, Model: "grok-4.7", Effort: "medium", ID: "g-reopen", Folder: s.folder}
	lastEmpty := &session{Step: "build", Round: 1, Harness: grokCLI, Model: "grok-4.7", Effort: "", ID: "g-empty", Folder: s.folder}
	effOrHigh := func(e string) string {
		if e == "" {
			return "high"
		}
		return e
	}
	if lastMed.Model != modelFor(grokCLI, true) || !(modelFor(grokCLI, true) != lastMed.Model || effortFor("small", 2) != effOrHigh(lastMed.Effort)) {
		t.Errorf("expected medium->high on same grok model to require reopen")
	}
	if modelFor(grokCLI, true) != lastEmpty.Model || effortFor("small", 2) != effOrHigh(lastEmpty.Effort) {
		t.Errorf("expected empty->high on same grok model not to require reopen")
	}
}

func TestCodexArgvAndModel(t *testing.T) {
	s := newStand(t)
	w := &workflow{desk: s, folder: s.folder, version: "1.1.0"}
	if got := modelFor(codexCLI, false); got != "gpt-6-luna" {
		t.Errorf("modelFor(codex, false) = %q, want gpt-6-luna", got)
	}
	if got := modelFor(codexCLI, true); got != "gpt-6-luna" {
		t.Errorf("modelFor(codex, true) = %q, want gpt-6-luna", got)
	}
	// normalizeModel replaces empty or claude-* models.
	sEmpty := &session{Harness: codexCLI, Model: ""}
	normalizeModel(sEmpty, false)
	if sEmpty.Model != "gpt-6-luna" {
		t.Errorf("normalizeModel empty = %q, want gpt-6-luna", sEmpty.Model)
	}
	sClaude := &session{Harness: codexCLI, Model: "claude-opus-5-5"}
	normalizeModel(sClaude, false)
	if sClaude.Model != "gpt-6-luna" {
		t.Errorf("normalizeModel claude-* = %q, want gpt-6-luna", sClaude.Model)
	}

	argHas := func(args []string, flag, want string) bool {
		for i := 0; i+1 < len(args); i++ {
			if args[i] == flag && args[i+1] == want {
				return true
			}
		}
		return false
	}
	idxOf := func(args []string, needle string) int {
		for i, a := range args {
			if a == needle {
				return i
			}
		}
		return -1
	}

	// Codex's --add-dir grants write access: no step may get it, or the main checkout stops being protected.
	noAddDir := func(name string, args []string) {
		t.Helper()
		for _, a := range args {
			if a == "--add-dir" || strings.HasPrefix(a, "--add-dir=") {
				t.Errorf("codex %s argv has %s: %v", name, a, args)
			}
		}
	}

	// Codex only reviews. It has to run tests, so it writes in its own copy and the temp folder,
	// reaches the network, and keeps Go's cache where it can write. Never in the main checkout.
	id := "019a0000-0000-7000-8000-000000000999"
	dir := filepath.Join(s.home, ".codex", "sessions", "2026", "12", "21")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "rollout-2026-12-21T12-00-00-"+id+".jsonl"), `{"type":"response_item","payload":{"type":"message","role":"user","content":"hi"}}`+"\n")
	for name, rev := range map[string]*session{
		"fresh":   {Step: "review", Round: 1, Harness: codexCLI, Model: "gpt-6-luna", Effort: "medium", Folder: s.folder},
		"resumed": {Step: "review", Round: 2, Harness: codexCLI, Model: "gpt-6-luna", Effort: "high", ID: id, Folder: s.folder},
	} {
		args := w.argv(rev)
		for _, pair := range [][2]string{
			{"-c", "project_doc_max_bytes=0"},
			{"-c", "developer_instructions=The rules of a worker."},
			{"-c", "model_reasoning_effort=" + rev.Effort},
			{"-c", "sandbox_workspace_write.network_access=true"},
			{"-c", "shell_environment_policy.set.GOCACHE=" + filepath.Join(os.TempDir(), "arcadery-go-build")},
			{"-m", "gpt-6-luna"}, {"-a", "never"}, {"-s", "workspace-write"},
		} {
			if !argHas(args, pair[0], pair[1]) {
				t.Errorf("codex %s argv lacks %s %s: %v", name, pair[0], pair[1], args)
			}
		}
		noAddDir(name, args)
		at := idxOf(args, "resume")
		if rev.ID == "" {
			if at != -1 {
				t.Errorf("fresh codex argv has resume: %v", args)
			}
			continue
		}
		if at == -1 || at+1 >= len(args) || args[at+1] != id {
			t.Fatalf("codex argv lacks resume %s: %v", id, args)
		}
		// Codex takes -c only before resume, and the rest after it.
		for i, a := range args {
			if a == "-c" && i > at || (a == "-m" || a == "-a" || a == "-s") && i < at {
				t.Errorf("codex %s is on the wrong side of resume: %v", a, args)
			}
		}
	}
}

func TestCheckOpenCodeServer(t *testing.T) {
	wantModel := "unsloth/Qwen4-35B-A3B-GGUF:UD-IQ4_XS"
	// 200 with matching model ID passes.
	srvOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"data":[{"id":%q}]}`, wantModel)
	}))
	defer srvOK.Close()
	if err := checkOpenCodeServer(srvOK.URL+"/v1", wantModel); err != nil {
		t.Fatalf("expected ok for matching model, got: %v", err)
	}

	// 200 missing expected model ID fails clearly.
	srvMiss := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"some/other-model"}]}`)
	}))
	defer srvMiss.Close()
	if err := checkOpenCodeServer(srvMiss.URL+"/v1", wantModel); err == nil || !strings.Contains(err.Error(), "Splash") || !strings.Contains(err.Error(), srvMiss.URL) {
		t.Errorf("missing model err = %v, want Splash and URL", err)
	}

	// Non-200 fails clearly.
	srv500 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusServiceUnavailable)
	}))
	defer srv500.Close()
	if err := checkOpenCodeServer(srv500.URL+"/v1", wantModel); err == nil || !strings.Contains(err.Error(), "Splash") || !strings.Contains(err.Error(), srv500.URL) {
		t.Errorf("non-200 err = %v, want Splash and URL", err)
	}

	// Unreachable URL fails clearly.
	srvClosed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := srvClosed.URL + "/v1"
	srvClosed.Close()
	if err := checkOpenCodeServer(closedURL, wantModel); err == nil || !strings.Contains(err.Error(), "Splash") || !strings.Contains(err.Error(), closedURL) {
		t.Errorf("unreachable err = %v, want Splash and URL", err)
	}
}

func TestPreflightOpenCodeRespectsGlobalConfig(t *testing.T) {
	origOC := checkOpenCodeServer
	t.Cleanup(func() { checkOpenCodeServer = origOC })

	cases := []struct {
		name      string
		global    string
		wantCheck bool
		wantURL   string
		wantModel string
	}{
		{
			name:      "omlx only skips splash probe",
			global:    `{"model":"omlx/test-model","provider":{"omlx":{"options":{"baseURL":"http://127.0.0.1:8008/v1"}}}}`,
			wantCheck: false,
		},
		{
			name:      "splash null skips splash probe",
			global:    `{"model":"omlx/test-model","provider":{"omlx":{"options":{"baseURL":"http://127.0.0.1:8008/v1"}},"splash":null}}`,
			wantCheck: false,
		},
		{
			name:      "splash empty skips splash probe",
			global:    `{"model":"omlx/test-model","provider":{"omlx":{"options":{"baseURL":"http://127.0.0.1:8008/v1"}},"splash":{}}}`,
			wantCheck: false,
		},
		{
			name:      "custom splash probes custom url and model",
			global:    `{"model":"omlx/old","provider":{"splash":{"options":{"baseURL":"http://127.0.0.1:9000/v1"},"models":{"org/custom-qwen":{}}}}}`,
			wantCheck: true,
			wantURL:   "http://127.0.0.1:9000/v1",
			wantModel: "org/custom-qwen",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			writeFile(t, filepath.Join(home, ".config/opencode/opencode.json"), tc.global)
			called := false
			var gotURL, gotModel string
			checkOpenCodeServer = func(baseURL, modelID string) error {
				called = true
				gotURL, gotModel = baseURL, modelID
				if !tc.wantCheck {
					return ended("should not probe Splash")
				}
				return nil
			}
			if err := preflight(opencodeCLI, home); err != nil {
				t.Fatalf("preflight(opencode) unexpected error: %v", err)
			}
			if called != tc.wantCheck {
				t.Fatalf("checkOpenCodeServer called=%v, want %v", called, tc.wantCheck)
			}
			if tc.wantCheck && (gotURL != tc.wantURL || gotModel != tc.wantModel) {
				t.Fatalf("checkOpenCodeServer(%q, %q), want (%q, %q)", gotURL, gotModel, tc.wantURL, tc.wantModel)
			}
		})
	}
}

// --- JCK-125: which kind of failure it is

// failsAt runs a stand whose agent of one step does `fail` for the first n sessions it is opened in.
func failsAt(t *testing.T, step string, n int, fail func(a *part)) (*stand, *int) {
	t.Helper()
	s, did := newStand(t), new(int)
	s.agent = func(a *part) {
		if a.step == step && *did < n {
			*did++
			fail(a)
			return
		}
		a.usual()
	}
	return s, did
}

// stopsAt ends a runner that waits, as Stop does, so that what it waits for can be read.
func stopsAt(s *stand, d time.Duration) { s.stopAt = func() bool { return s.clock.Sub(s.began) > d } }

func (s *stand) code() string {
	r := runOf(s.folder, "1.1.0")
	return r.standing(placeOf(s.version())).Code
}

func synthetic(a *part, text string) {
	a.s.append(a.term, map[string]any{"type": "assistant", "timestamp": a.s.clock, "message": map[string]any{"model": "<synthetic>", "content": []any{map[string]string{"type": "text", "text": text}}}})
	a.term.status = "done"
}

func TestBarrageTriesAFailedSessionOnce(t *testing.T) {
	quits := func(a *part) { a.exit() }
	quiet := func(a *part) { a.term.status = "done" }
	for name, c := range map[string]struct {
		fail func(a *part)
		code string
		says string
	}{
		"died":       {quits, "died", "ended without a verdict"},
		"silent":     {quiet, "silent", "gave no verdict"},
		"error":      {func(a *part) { synthetic(a, "API Error: Can't reach the API server") }, "error", "can't go on: API Error"},
		"signed out": {func(a *part) { synthetic(a, "Not logged in · Please run /login") }, "error", "Not logged in"},
		"status":     {func(a *part) { a.term.status, a.term.msg = "error", "connection refused" }, "error", "connection refused"},
	} {
		for _, step := range []string{"build", "review", "test"} {
			t.Run(name+" once in "+step, func(t *testing.T) {
				times := 1
				if name == "silent" {
					times = 2 // the task, and being asked for its verdict
				}
				s, _ := failsAt(t, step, times, c.fail)
				if err := s.start(); err != nil {
					t.Fatalf("%v\n%s", err, s.out.String())
				}
				s.readyToShip("build1 review1")
				if n := s.tasks("build-spec") + s.tasks("adversarial-review") + s.tasks("test-as-user"); n != 3 || len(s.opened) != 4 {
					t.Errorf("%d conversations in %d sessions, want the same three, one opened twice", n, len(s.opened))
				}
			})
		}
		t.Run(name+" twice", func(t *testing.T) {
			s, did := failsAt(t, "review", 9, c.fail)
			stopsAt(s, 2*time.Hour)
			var code, waiting string
			s.later(119*time.Minute, func() { code, waiting = s.code(), s.waiting() })
			if err := s.start(); err != nil && code == "" { // it ended by itself
				code, waiting = s.code(), s.waiting()
			}
			if *did < 2 || len(s.opened) != 3 || code != c.code || !strings.Contains(waiting, c.says) || !strings.Contains(waiting, "twice") {
				t.Errorf("opened %d, failed %d times, code %q, waiting %q\n%s", len(s.opened), *did, code, waiting, s.out.String())
			}
		})
	}
}

func TestBarrageTriesASessionThatNeverGotItsTaskOnce(t *testing.T) {
	s, lost := newStand(t), 0
	h := s.deliverHook(func(x *standTerm, text string) bool { lost++; return lost > 1 })
	if err := h.run(); err != nil {
		t.Fatal(err)
	}
	s.readyToShip("build1 review1")
	if len(s.opened) != 4 {
		t.Errorf("opened %d sessions", len(s.opened))
	}
}

func TestBarrageTriesASessionThatWouldNotOpenOnce(t *testing.T) {
	for _, n := range []int{1, 2} {
		s, bad := newStand(t), 0
		s.opening = func(x *standTerm) error {
			if bad < n {
				bad++
				x.glance = glance{}
				return errors.New("no such program")
			}
			return nil
		}
		err := s.start()
		if n == 1 {
			if err != nil {
				t.Fatal(err)
			}
			s.readyToShip("build1 review1")
			continue
		}
		if err == nil || s.code() != "start" || !strings.Contains(s.waiting(), "couldn't be opened") {
			t.Errorf("%v, code %q, waiting %q", err, s.code(), s.waiting())
		}
	}
}

func TestBarrageDoesNotTryALimitOrAHarnessAgain(t *testing.T) {
	s, did := failsAt(t, "review", 9, func(a *part) { synthetic(a, "You've hit your 5-hour limit · resets 3pm (Europe/Lisbon)") })
	stopsAt(s, time.Hour)
	code := ""
	s.later(50*time.Minute, func() { code = s.code() })
	s.start()
	if *did != 1 || len(s.opened) != 2 || code != "limit" {
		t.Errorf("failed %d times in %d sessions, code %q", *did, len(s.opened), code)
	}

	s = newStand(t)
	s.agent = func(a *part) {
		if a.step == "build" {
			roadmap([]string{"harness", "review", "grok", "--folder", s.folder})
			os.Remove(filepath.Join(s.home, ".grok/config.toml"))
		}
		a.usual()
	}
	if err := s.start(); err == nil || s.code() != "harness" || len(s.opened) != 1 {
		t.Errorf("%v, code %q, opened %d", err, s.code(), len(s.opened))
	}
}

// What needs judgement is the person's: never tried again, whatever it looks like.
func TestBarrageLeavesTheRestToThePerson(t *testing.T) {
	for name, set := range map[string]func(s *stand, a *part){
		"a permission": func(s *stand, a *part) { a.term.status, a.term.msg = "blocked", "run npm install?" },
		"a dialog": func(s *stand, a *part) {
			a.term.status = "idle"
			s.screens[a.term.name] = screenOf(s.t, "claude-automode")
		},
		"an unreadable screen": func(s *stand, a *part) { a.term.status = "idle"; s.screenError = errors.New("no") },
		"an unreadable screen after it was asked": func(s *stand, a *part) {
			if a.term.status = "done"; a.turn == 2 {
				s.screenError = errors.New("no")
			}
		},
		"a conversation with a broken line": func(s *stand, a *part) { a.raw("{\"type\":\"assis\n"); a.term.status = "done" },
		"a conversation that doesn't open": func(s *stand, a *part) {
			path := s.talkPath(a.term) // a folder in its place: not to be opened as a file, also by root
			os.Remove(path)
			os.Mkdir(path, 0o755)
			a.term.status = "done"
		},
		"a conversation that is gone": func(s *stand, a *part) { os.Remove(s.talkPath(a.term)); a.term.status = "done" },
		"an answer, no verdict":       func(s *stand, a *part) { a.say("I think it is fine.") },
		"another note":                func(s *stand, a *part) { synthetic(a, "Something else happened") },
		"its tab was closed":          func(s *stand, a *part) { a.term.glance = glance{} },
		"a note that is nothing":      func(s *stand, a *part) { a.say("It is fine."); synthetic(a, "No response requested.") },
	} {
		t.Run(name, func(t *testing.T) {
			var s *stand
			opened, code := 0, ""
			s, _ = failsAt(t, "review", 9, func(a *part) { set(s, a) })
			stopsAt(s, time.Hour)
			s.later(55*time.Minute, func() { opened, code = len(s.opened), s.code() })
			if err := s.start(); err != nil && code == "" {
				opened, code = len(s.opened), s.code()
			}
			if opened != 2 || code != "person" {
				t.Errorf("opened %d, code %q, waiting %q\n%s", opened, code, s.waiting(), s.out.String())
			}
		})
	}
}

func (a *part) raw(text string) {
	path := a.s.talkPath(a.term)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		a.s.t.Fatal(err)
	}
	f.WriteString(text)
	f.Close()
	os.Chtimes(path, a.s.clock, a.s.clock)
}

func TestUnreadConversations(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	paths := map[string]string{
		claude:   ".claude/projects/x/ID.jsonl",
		agy:      ".gemini/antigravity-cli/brain/ID/.system_generated/logs/transcript.jsonl",
		codexCLI: ".codex/sessions/2026/12/22/rollout-1-ID.jsonl",
		grokCLI:  ".grok/agent-host/projects/x/agent-transcripts/ID/ID.jsonl",
	}
	message := map[string]string{
		claude:   `{"type":"user","message":{"content":"do it, r77"}}`,
		agy:      `{"type":"USER_INPUT","content":"do it, r77"}`,
		codexCLI: `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"do it, r77"}]}}`,
		grokCLI:  `{"role":"user","message":{"content":"<user_query>do it, r77</user_query>"}}`,
	}
	for harness, path := range paths {
		for name, c := range map[string]struct {
			text string
			want bool
		}{
			"read":             {message[harness] + "\n", false},
			"bookkeeping only": {`{"type":"mode"}` + "\n", false}, // as Claude Code writes before any message
			"a broken line":    {message[harness] + "\n{\"ro", true},
			"another format":   {`{"kind":"said","words":"do it, r77"}` + "\n", true},
		} {
			writeFile(t, filepath.Join(home, path), c.text)
			if got := (&workflow{}).unread(&session{Harness: harness, ID: "ID", Ref: "r77"}); got != c.want {
				t.Errorf("%s, %s: unread %v", harness, name, got)
			}
		}
		os.Remove(filepath.Join(home, path))
		if (&workflow{}).unread(&session{Harness: harness, ID: "ID", Ref: "r77"}) {
			t.Errorf("%s: a conversation that never began counts as one that can't be read", harness)
		}
	}
	export := opencodeExportBytes
	t.Cleanup(func() { opencodeExportBytes = export })
	for text, want := range map[string]bool{
		`{"messages":[{"type":"user","text":"do it, r77"}]}`: false,
		"":        true,
		"no JSON": true,
		`{"said":[{"by":"user","words":"do it, r77"}]}`: true,
	} {
		opencodeExportBytes = func(string) []byte { return []byte(text) }
		if got := (&workflow{}).unread(&session{Harness: opencodeCLI, ID: "ID", Ref: "r77"}); got != want {
			t.Errorf("OpenCode, %q: unread %v", text, got)
		}
	}
}

// The rest of what stays with the person. Solo could take each of these over, and doesn't.
func TestBarrageLeavesTheWorkToThePerson(t *testing.T) {
	small := `[{"id":"A-1","status":"pending","title":"t","proof":"p","solution":"s","risk":"small","touches":["work.txt"]}]`
	for name, c := range map[string]struct {
		set    func(t *testing.T, s *soloStand)
		opened int
		says   string
	}{
		"the time budget": {func(t *testing.T, s *soloStand) {
			setVersionSpecs(s.stand, small)
			s.breaks("build", func(a *part) {}) // it never stops working
		}, 1, "budget"},
		"the round cap": {func(t *testing.T, s *soloStand) {
			had := hardRoundsMost
			hardRoundsMost = 2
			t.Cleanup(func() { hardRoundsMost = had })
			s.breaks("review", func(a *part) { a.say("BLOCKED " + a.head() + "\n\nStill broken.") })
		}, 0, "correction"},
		"two failed corrections": {func(t *testing.T, s *soloStand) {
			s.breaks("review", func(a *part) { a.say("BLOCKED " + a.head() + "\n\nStill broken.") })
		}, 0, "failed 2 corrections"},
		"the token cap": {func(t *testing.T, s *soloStand) {
			had := hardTokensMost
			hardTokensMost = 50
			t.Cleanup(func() { hardTokensMost = had })
		}, 0, "token"},
		"files outside touches": {func(t *testing.T, s *soloStand) {
			s.breaks("build", func(a *part) {
				writeFile(t, filepath.Join(a.term.folder, "other.txt"), "x")
				s.git(a.term.folder, "add", "other.txt")
				a.usual()
			})
		}, 1, "outside declared touches"},
		"a builder that stopped three times": {func(t *testing.T, s *soloStand) {
			n := 0
			s.breaks("build", func(a *part) { n++; a.say(fmt.Sprintf("STOPPED reason %d", n)) })
		}, 1, "stopped 3 times"},
		"no answer from the shepherd": {func(t *testing.T, s *soloStand) {
			s.chiefSays = func(string) []string { return nil }
		}, 0, "hasn't answered"},
		"a project that isn't open": {func(t *testing.T, s *soloStand) {
			s.chiefSays = func(string) []string { s.nowhere = true; return []string{"go", "fine"} }
		}, 0, "isn't open"},
		"a stale helper": {func(t *testing.T, s *soloStand) {
			had := binaryStale
			binaryStale = func() (bool, string) { return true, "running binary is older than workflow.go" }
			t.Cleanup(func() { binaryStale = had })
		}, 0, "older than"},
		"a git error": {func(t *testing.T, s *soloStand) {
			s.git(s.folder, "branch", "-m", "main", "trunk")
		}, 0, "no main branch"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSolo(t)
			c.set(t, s)
			stopsAt(s.stand, 3*time.Hour)
			var code, waiting string
			look := func() {
				r := runOf(s.folder, "1.1.0")
				code, waiting = r.Code, r.Waiting
			}
			s.later(170*time.Minute, look)
			if err := s.start(); err != nil && code == "" {
				look()
			}
			if code != "person" || !strings.Contains(waiting, c.says) {
				t.Errorf("code %q, waiting %q\n%s", code, waiting, s.out.String())
			}
			if c.opened > 0 && len(s.opened) != c.opened {
				t.Errorf("opened %d sessions", len(s.opened))
			}
			if strings.Contains(s.out.String(), "again, once") || s.solo != 0 || s.version().get("takeover") != nil {
				t.Errorf("tried again or handed over:\n%s", s.out.String())
			}
		})
	}
}

func TestBarrageStoppedIsLeftAlone(t *testing.T) {
	s := newSolo(t)
	s.breaks("build", func(a *part) {})
	stopsAt(s.stand, 10*time.Minute)
	s.start()
	r := runOf(s.folder, "1.1.0")
	if r.State != "stopped" || r.Code != "" || len(s.opened) != 1 || s.solo != 0 || s.version().get("takeover") != nil {
		t.Errorf("%s, code %q, opened %d, /solo %d", r.State, r.Code, len(s.opened), s.solo)
	}
}

func TestBarrageClosesTheTabItsAgentDiedIn(t *testing.T) {
	for _, front := range []bool{false, true} {
		s, _ := failsAt(t, "review", 1, func(a *part) { a.s.front[a.term.name] = front; a.exit() })
		if err := s.start(); err != nil {
			t.Fatal(err)
		}
		if got := slices.Contains(s.closed, "tab-t12"); got == front || strings.Contains(s.out.String(), "left open: its tab was in front of you") != front {
			t.Errorf("in front %v, closed %v\n%s", front, s.closed, s.out.String())
		}
	}
}

// It answered, then said nothing to the nudge: that is an answer.
func TestBarrageDoesNotCallAnAnswerSilence(t *testing.T) {
	s := newStand(t)
	s.agent = func(a *part) {
		if a.step != "review" {
			a.usual()
		} else if a.turn == 1 {
			a.say("I think it is fine.")
		} else {
			a.term.status = "done"
		}
	}
	stopsAt(s, time.Hour)
	code := ""
	s.later(55*time.Minute, func() { code = s.code() })
	s.start()
	if len(s.opened) != 2 || code != "person" {
		t.Errorf("opened %d, code %q", len(s.opened), code)
	}
}

func TestBarrageCodeGoesWithTheWaiting(t *testing.T) {
	s, _ := failsAt(t, "review", 1, func(a *part) {
		synthetic(a, "You've hit your 5-hour limit · resets 3pm")
		a.s.later(time.Hour, func() { a.s.deliver(a.term, "carry on") })
	})
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	if r := runOf(s.folder, "1.1.0"); r.Code != "" || r.Waiting != "" {
		t.Errorf("code %q, waiting %q", r.Code, r.Waiting)
	}
	if !contains(failureCodes, "person") || len(failureCodes) != 7 {
		t.Errorf("the closed list: %v", failureCodes)
	}
}

// --- JCK-133: what it leaves open

func TestBarrageNamesWhatItLeavesOpen(t *testing.T) {
	s := newStand(t)
	s.agent = func(a *part) {
		switch a.step {
		case "build":
			s.front[a.term.name] = true // the person looks at it, so it stays
			a.usual()
		case "review":
			a.say("I think it is fine.")
		}
	}
	stopsAt(s, time.Hour)
	s.start()
	r := runOf(s.folder, "1.1.0")
	want := "1 session is still open: Build, round 1 (Claude Code), its tab was in front of you. Continue goes back to Review, round 1 (Claude Code)."
	if r.Left != want || !strings.Contains(r.Say, want) || r.standing(placeOf(s.version())).Left != want {
		t.Errorf("left %q\nsay %q", r.Left, r.Say)
	}
	if !s.terms["t11"].live || !s.terms["t12"].live {
		t.Error("it closed what it only had to name")
	}
	s.front, s.stopAt = map[string]bool{}, nil // Continue: the review answers, and the line goes
	s.agent = func(a *part) { a.usual() }
	s.later(time.Minute, func() { s.deliver(s.terms["t12"], "carry on") })
	if err := s.start(); err != nil {
		t.Fatal(err)
	}
	if r := runOf(s.folder, "1.1.0"); r.Left != "" {
		t.Errorf("still left: %q", r.Left)
	}
}

// statusOf is what the Roadmap reads of the one run there is.
func statusOf(t *testing.T, s *stand) standing {
	t.Helper()
	var b bytes.Buffer
	if err := workflowStatus([]string{s.folder}, &b); err != nil {
		t.Fatal(err)
	}
	var list []standing
	if err := json.Unmarshal(b.Bytes(), &list); err != nil || len(list) != 1 {
		t.Fatalf("%v %s", err, b.String())
	}
	return list[0]
}

// Tabs are closed after a run ended: the Roadmap names what is open by now.
func TestStatusNamesOnlyWhatIsStillOpen(t *testing.T) {
	s := newStand(t)
	for _, x := range []string{"t11", "t12", "t13"} {
		s.terms[x] = &standTerm{name: x, harness: claude, folder: s.folder, glance: glance{live: true, status: "idle", born: 1}}
	}
	writeFile(t, filepath.Join(s.folder, "roadmap.json"), strings.Replace(going, `"ready": true`, `"ready": true, "stage": {"at": "review", "round": 1, "since": "2026-12-14T10:00:00Z"}`, 1))
	r := &run{Folder: s.folder, Version: "1.1.0", State: "stopped", Worktree: s.folder, Open: []open{
		{Name: "Build, round 1 (Claude Code)", Why: inFront, Terminal: "t11", Born: 1},
		{Name: "Test, round 1 (Claude Code)", Why: atWork, Terminal: "t12", Born: 1},
		{Name: "Review, round 1 (Claude Code)", Why: notOver, Terminal: "t13", Born: 1, Current: true},
	}}
	r.Left = leftText("", r.Open, true)
	r.Say = "Stopped. " + r.Left
	if err := r.save(); err != nil {
		t.Fatal(err)
	}
	check := func(what, left string, goesOn bool) {
		t.Helper()
		got := statusOf(t, s)
		if got.Left != left || got.Continue != goesOn || strings.Contains(got.Say, "still open") != (left != "") {
			t.Errorf("%s: continue %v\nleft %q\nwant %q\nsay %q", what, got.Continue, got.Left, left, got.Say)
		}
	}
	const back = " Continue goes back to Review, round 1 (Claude Code)."
	check("both open, the second not at work any more", "2 sessions are still open: Build, round 1 (Claude Code), its tab was in front of you; Test, round 1 (Claude Code), its step wasn't closed."+back, true)
	s.terms["t12"].status = "working"
	s.terms["t11"].live = false
	check("one closed", "1 session is still open: Test, round 1 (Claude Code), it was still at work."+back, true)
	s.terms["t12"].glance = glance{live: true, left: true, born: 1}
	check("the other's agent ended", "", true)
	s.terms["t12"].glance = glance{live: true, status: "idle", born: 1}
	r.Worktree = "" // Continue isn't offered: the one it would go back to is open like any other
	r.save()
	check("no Continue", "2 sessions are still open: Test, round 1 (Claude Code), its step wasn't closed; Review, round 1 (Claude Code), its step wasn't closed.", false)
	r.Worktree = s.folder
	r.save()
	lookNow = func(string) (glance, error) { return glance{}, errors.New("hc doesn't answer") }
	check("can't be asked", r.Left, true)
	r.Open = nil // from an earlier release: only the words
	r.save()
	lookNow = func(string) (glance, error) { t.Error("asked for nothing"); return glance{}, nil }
	check("only the words", r.Left, true)
}

// The reason a session stays open is the one that holds, also for one whose step wasn't over.
func TestLeaveNamesTheReasonThatHolds(t *testing.T) {
	for want, set := range map[string]func(s *stand){
		atWork:  func(s *stand) { s.terms["t11"].status = "working" },
		inFront: func(s *stand) { s.front["t11"] = true },
		notOver: func(s *stand) {},
	} {
		s := newStand(t)
		s.terms["t11"] = &standTerm{name: "t11", harness: claude, folder: s.folder, glance: glance{live: true, status: "idle", born: 1}}
		set(s)
		w := &workflow{desk: s, folder: s.folder, version: "1.1.0", out: &s.out, r: &run{Folder: s.folder, Version: "1.1.0", State: "ended", Sessions: []*session{
			{Step: "build", Round: 1, Harness: claude, Terminal: "t11", Born: 1, Sent: true, Verdict: "BUILT"},
		}}}
		if w.leave(); w.r.Left != "1 session is still open: Build, round 1 (Claude Code), "+want+"." {
			t.Errorf("want %q: %q", want, w.r.Left)
		}
	}
}

// Without Continue on offer no reason tells the person to press it.
func TestStatusAdvisesContinueOnlyWhenItIsOffered(t *testing.T) {
	s := newStand(t)
	const why = "the project isn't open in Arcadery, so its sessions have no place. Open it"
	if err := (&run{Folder: s.folder, Version: "1.1.0", State: "ended", Say: "Ended: " + why + ", then press Continue", Waiting: why + ", then press Continue"}).save(); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(t, s); !got.Continue || got.Waiting != why+", then press Continue" {
		t.Errorf("%+v", got)
	}
	writeFile(t, filepath.Join(mineDir(), "mode"), soloWay+"\n")
	if got := statusOf(t, s); got.Continue || got.Waiting != why+" first" || strings.Contains(got.Say, "Continue") {
		t.Errorf("in Solo: %+v", got)
	}
}

// An error of a session whose files still change is said at once; the person is asked only when they are still.
func TestBarrageSaysAnErrorWhileFilesChange(t *testing.T) {
	s, _ := failsAt(t, "review", 1, func(a *part) {
		a.term.status, a.term.msg = "error", "connection refused"
		for i := range 20 {
			a.s.later(time.Duration(i)*time.Minute, func() { a.s.write(a.term, false, "a helper goes on") })
		}
	})
	stopsAt(s, 3*time.Hour)
	var said, waiting string
	s.later(10*time.Minute, func() { said, waiting = runOf(s.folder, "1.1.0").Say, s.waiting() })
	s.start()
	if !strings.Contains(said, "review session says: connection refused") || !strings.Contains(said, "keeps watching") || waiting != "" {
		t.Errorf("say %q, waiting %q\n%s", said, waiting, s.out.String())
	}
	if n := strings.Count(s.out.String(), "keeps watching"); n != 1 {
		t.Errorf("said %d times", n)
	}
}

func TestBarrageNamesNothingWhenNothingIsLeft(t *testing.T) {
	s, _ := failsAt(t, "review", 9, func(a *part) { a.exit() })
	if err := s.start(); err == nil {
		t.Fatal("it went on")
	}
	if r := runOf(s.folder, "1.1.0"); r.Left != "" || strings.Contains(r.Say, "still open") {
		t.Errorf("left %q, say %q", r.Left, r.Say)
	}
}

func TestBarrageNamesABuilderWhoseRunEndedOnItsScope(t *testing.T) {
	s := newStand(t)
	s.agent = func(a *part) {
		writeFile(t, filepath.Join(a.term.folder, "other.txt"), "x")
		s.git(a.term.folder, "add", "other.txt")
		a.usual()
	}
	if err := s.start(); err == nil {
		t.Fatal("it went on")
	}
	if r := runOf(s.folder, "1.1.0"); !strings.Contains(r.Left, "Build, round 1 (Claude Code), its step wasn't closed") {
		t.Errorf("left %q", r.Left)
	}
}

// A dialog over a second try is answered as over a first: the task goes in once more, and silence counts only after that.
func TestWorkflowDialogOnTheSecondTry(t *testing.T) {
	s := newStand(t)
	writeFile(t, filepath.Join(s.home, ".config/herdr-app/mine/on"), claude+"\n")
	tries := 0
	h := s.deliverHook(func(x *standTerm, text string) bool {
		if tries++; tries > 2 {
			return true
		}
		n := tries
		s.screens[x.name] = screenOf(t, dialogs[claude].screen)
		s.swallow = n == 1 // what is typed on the first try is lost too
		s.later(5*time.Minute, func() {
			delete(s.screens, x.name)
			if n == 2 {
				before := len(s.typed)
				s.later(2*time.Minute, func() {
					if len(s.typed) != before+1 {
						t.Errorf("typed %d times once the dialog was gone, want once", len(s.typed)-before)
					}
				})
			}
		})
		return false
	})
	if err := h.run(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	s.readyToShip("build1 review1")
	if len(s.opened) != 4 {
		t.Errorf("opened %d sessions", len(s.opened))
	}
}

func TestWorkflowJiraStoryBranchName(t *testing.T) {
	s := newStand(t)
	s.ver = "PAY-101"
	writeFile(t, filepath.Join(s.folder, "roadmap.json"), `{
  "project": "Payments",
  "kind": "jira",
  "epics": [{"key": "PAY-10", "name": "Checkout"}],
  "versions": [{
    "version": "PAY-101",
    "epic": "PAY-10",
    "name": "Tokenize cards",
    "status": "planned",
    "ready": true,
    "specs": [{
      "id": "PAY-101-1",
      "status": "pending",
      "title": "Tokenize",
      "description": "Requirements (RFC 2119 / RFC 8174):\n- Checkout MUST tokenize.\n\nDefinition of Done:\n- Tests pass.",
      "proof": "GIVEN card, WHEN submitted, THEN tokenized.",
      "touches": ["work.txt"]
    }]
  }]
}`)
	s.agent = func(a *part) {
		if a.step == "build" {
			a.say("BUILT " + a.commit())
		} else {
			a.say("PASS " + a.head())
		}
	}
	if err := s.start(); err != nil {
		t.Fatalf("Jira workflow run failed: %v\n%s", err, s.out.String())
	}
	if r := runOf(s.folder, "PAY-101"); r == nil || r.Branch != "story/PAY-101" {
		t.Fatalf("expected branch story/PAY-101, got %+v", r)
	}
}

// TestFakeOpencodeExport is the stand's `opencode session export` on Windows, where the python script
// can't run: the .cmd shim re-runs this test binary with ARCADERY_FAKE_OPENCODE=1 and these arguments.
func TestFakeOpencodeExport(t *testing.T) {
	if os.Getenv("ARCADERY_FAKE_OPENCODE") != "1" {
		t.Skip("only as the stand's opencode shim, re-run from its .cmd")
	}
	args := os.Args
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
			break
		}
	}
	if len(args) == 3 && args[0] == "session" && args[1] == "export" {
		home, _ := os.UserHomeDir()
		if raw, err := os.ReadFile(filepath.Join(home, ".opencode-fake", args[2]+".json")); err == nil {
			os.Stdout.Write(raw)
			os.Exit(0)
		}
	}
	os.Exit(1)
}

// harnessOf is the harness a program path is for: the base name without its extension, so a Windows
// shim such as opencode.cmd, which exec.LookPath returns, is opencode.
func harnessOf(program string) string {
	name := filepath.Base(program)
	return strings.TrimSuffix(name, filepath.Ext(name))
}

// What the project shares doesn't stop a run, whatever letters are in its name; any other file does.
func TestBarrageTakesSharedFiles(t *testing.T) {
	for _, extra := range []string{"", "x.txt", "docs/é.md"} {
		s := newStand(t)
		path := filepath.Join(s.folder, "roadmap.json")
		writeFile(t, path, strings.Replace(strings.Replace(readFile(t, path), `"current": "1.0.0",`, `"current": "1.0.0", "shared_files": ["ação.md"],`, 1), `["work.txt"]`, `["work.txt", "docs/ação.md"]`, 1))
		s.agent = func(a *part) {
			if a.step == "build" {
				for _, name := range []string{"ação.md", "docs/ação.md", extra} {
					if name != "" {
						writeFile(t, filepath.Join(a.term.folder, filepath.FromSlash(name)), "x\n")
						s.git(a.term.folder, "add", "--", name)
					}
				}
			}
			a.usual()
		}
		err := s.start()
		if extra == "" && err != nil {
			t.Errorf("shared and declared files stopped it: %v", err)
		}
		if extra != "" && (err == nil || !strings.Contains(err.Error(), "outside declared touches: "+extra+".")) {
			t.Errorf("%s: %v", extra, err)
		}
	}
}

// Solo is given a version before its first step although another one runs by then.
func TestATakeoverBesideAnotherIsNotRefused(t *testing.T) {
	s := newSolo(t)
	roadmap([]string{"harness", "build", "grok", "--folder", s.folder})
	os.Remove(filepath.Join(s.home, ".grok/config.toml"))
	says := s.chiefSays
	s.chiefSays = func(text string) []string {
		path := filepath.Join(s.folder, "roadmap.json")
		r := readRoadmap(t, s.folder)
		x, err := parseOrdered([]byte(laneVersion("1.2.0", laneAt("build"), laneSpec("B-1", `["work.txt"]`, ""))))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := version(r, "1.2.0"); err != nil {
			r.set("versions", append(r.get("versions").([]any), x))
			writeFile(t, path, string(r.bytes()))
		}
		return says(text)
	}
	if err := s.start(); err != nil {
		t.Fatalf("%v\n%s", err, s.out.String())
	}
	if s.at() != "build" || s.version().text("way") != soloWay || s.takeover().text("confirmed") == "" {
		t.Errorf("in %s: %s", s.at(), s.version().bytes())
	}
}
