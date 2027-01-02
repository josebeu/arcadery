package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// workingStand is a home with a project, sessions and transcripts made for these tests. Every time is an
// offset from now, so no date in a test goes stale.
type workingStand struct {
	t    *testing.T
	home string
	proj string
	now  time.Time
}

func newWorkingStand(t *testing.T) *workingStand {
	t.Helper()
	home := t.TempDir()
	setHome(t, home)
	t.Setenv("HERDR_APP_HOME", "")
	return &workingStand{t: t, home: home, proj: projectWith(t, "{}"), now: time.Now().UTC().Truncate(time.Second)}
}

// ts is the time of a record, offset from now.
func (s *workingStand) ts(off time.Duration) string { return s.now.Add(off).Format(time.RFC3339) }

func (s *workingStand) touch(path string, off time.Duration) {
	s.t.Helper()
	when := s.now.Add(off)
	if err := os.Chtimes(path, when, when); err != nil {
		s.t.Fatal(err)
	}
}

// session is a Claude Code session's own folder, under a project folder called "-proj".
func (s *workingStand) session(id string) string {
	return filepath.Join(s.home, ".claude", "projects", "-proj", id)
}

func (s *workingStand) agentPath(id, agent string) string {
	return filepath.Join(s.session(id), "subagents", "agent-"+agent+".jsonl")
}

func (s *workingStand) wfAgentPath(id, wf, agent string) string {
	return filepath.Join(s.session(id), "subagents", "workflows", wf, "agent-"+agent+".jsonl")
}

func (s *workingStand) metaPath(id, agent string) string {
	return filepath.Join(s.session(id), "subagents", "agent-"+agent+".meta.json")
}

func jsonLine(t *testing.T, m any) string {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}

// writeTranscript writes records, one line each, and sets the file's time to now plus off.
func (s *workingStand) writeTranscript(path string, recs []map[string]any, off time.Duration) {
	s.t.Helper()
	var b strings.Builder
	for _, r := range recs {
		b.WriteString(jsonLine(s.t, r))
	}
	writeFile(s.t, path, b.String())
	s.touch(path, off)
}

// writeMeta writes an agent's meta file, finished when finished is set, and sets its time to now plus off.
func (s *workingStand) writeMeta(path, desc string, finished bool, off time.Duration) {
	s.t.Helper()
	m := map[string]any{"description": desc, "agentType": "general"}
	if finished {
		m["finished"] = true
	}
	writeFile(s.t, path, jsonLine(s.t, m))
	s.touch(path, off)
}

func (s *workingStand) asst(off time.Duration, stop string, content ...map[string]any) map[string]any {
	if content == nil {
		content = []map[string]any{}
	}
	return map[string]any{"type": "assistant", "timestamp": s.ts(off), "message": map[string]any{"stop_reason": stop, "content": content}}
}

func useTool(id, name string) map[string]any {
	return map[string]any{"type": "tool_use", "id": id, "name": name, "input": map[string]any{}}
}

func replyText(text string) map[string]any { return map[string]any{"type": "text", "text": text} }

// result is a tool's result that answers the call id.
func (s *workingStand) result(off time.Duration, id string) map[string]any {
	return map[string]any{"type": "user", "timestamp": s.ts(off), "message": map[string]any{"content": []map[string]any{{"type": "tool_result", "tool_use_id": id, "content": "ok"}}}}
}

// said is an instruction given to the agent: a user record that isn't a tool's result.
func (s *workingStand) said(off time.Duration, text string) map[string]any {
	return map[string]any{"type": "user", "timestamp": s.ts(off), "message": map[string]any{"content": text}}
}

func (s *workingStand) interrupt(off time.Duration) map[string]any {
	return map[string]any{"type": "user", "timestamp": s.ts(off), "interruptedBySystem": true, "message": map[string]any{"content": []map[string]any{{"type": "text", "text": "[Request interrupted by user]"}}}}
}

func (s *workingStand) queued(off time.Duration) map[string]any {
	return map[string]any{"type": "attachment", "timestamp": s.ts(off), "attachment": map[string]any{"type": "queued_command", "prompt": "more"}}
}

// bulk is about kb kilobytes of tool output without a time: what lies between an instruction and the reads' ends.
func bulk(kb int) []map[string]any {
	var out []map[string]any
	for i := 0; i < kb/4; i++ {
		out = append(out, map[string]any{"type": "user", "message": map[string]any{"content": []map[string]any{{"type": "tool_result", "tool_use_id": "bulk", "content": strings.Repeat("x", 4000)}}}})
	}
	return out
}

// soloVersion is a version in a Solo step that began at since, with the stage's and the version's extra fields.
func (s *workingStand) soloVersion(name, at string, since time.Duration, stage, version map[string]any) map[string]any {
	st := map[string]any{"at": at, "round": 1, "since": s.ts(since)}
	for k, v := range stage {
		st[k] = v
	}
	v := map[string]any{"version": name, "status": "planned", "way": soloWay, "stage": st}
	for k, x := range version {
		v[k] = x
	}
	return v
}

// roadmap writes the folder's roadmap.json with these versions.
func (s *workingStand) roadmap(folder string, versions ...map[string]any) {
	s.t.Helper()
	b, err := json.Marshal(map[string]any{"current": "1.0.0", "versions": versions})
	if err != nil {
		s.t.Fatal(err)
	}
	writeFile(s.t, filepath.Join(folder, "roadmap.json"), string(b))
}

// oneVersion is a single Solo version in build since an hour ago, led by session id.
func (s *workingStand) oneVersion(id string) {
	s.roadmap(s.proj, s.soloVersion("1.3.1", "build", -time.Hour, nil, map[string]any{"session": id}))
}

type testAgent struct {
	Name     string `json:"name"`
	Workflow bool   `json:"workflow"`
}

type testVersion struct {
	Folder     string      `json:"folder"`
	Version    string      `json:"version"`
	Known      bool        `json:"known"`
	SharedWith []string    `json:"shared_with"`
	Working    []testAgent `json:"working"`
	Done       int         `json:"done"`
}

type testRun struct {
	Schema   int           `json:"schema"`
	Versions []testVersion `json:"versions"`
}

// run is what the command prints for the folders given, or for the project.
func (s *workingStand) run(folders ...string) (testRun, string) {
	s.t.Helper()
	if len(folders) == 0 {
		folders = []string{s.proj}
	}
	raw := string(workingNow(folders, s.now))
	if strings.Count(raw, "\n") != 1 || !strings.HasSuffix(raw, "\n") {
		s.t.Errorf("want one JSON object with a newline at its end, got %q", raw)
	}
	if strings.Contains(raw, "null") {
		s.t.Errorf("a list came out as null: %s", raw)
	}
	var got testRun
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		s.t.Fatalf("not JSON: %v: %s", err, raw)
	}
	return got, raw
}

// only is the one version a run printed; the test fails when there is not exactly one.
func (s *workingStand) only(got testRun) testVersion {
	s.t.Helper()
	if len(got.Versions) != 1 {
		s.t.Fatalf("want one version, got %+v", got.Versions)
	}
	return got.Versions[0]
}

// Proof 2, plain subagents: which are done, which are working, and which are left out.
func TestWorkingPlainAgents(t *testing.T) {
	type plain struct {
		name        string
		recs        func(s *workingStand) []map[string]any
		mod         time.Duration // the transcript's time
		meta        bool          // a meta file, written at metaOff
		finished    bool
		metaOff     time.Duration
		desc        string
		wantWorking int
		wantDone    int
	}
	bash := func(s *workingStand, off time.Duration) map[string]any {
		return s.asst(off, "tool_use", useTool("b1", "Bash"))
	}
	cases := []plain{
		{name: "finished by its meta file only", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{bash(s, -20*time.Minute), s.result(-19*time.Minute, "b1")}
		}, mod: -2 * time.Minute, meta: true, finished: true, metaOff: -19 * time.Minute, desc: "Plain one", wantDone: 1},
		{name: "a meta file written before the last record is not finished", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{bash(s, -20*time.Minute), s.result(-19*time.Minute, "b1")}
		}, mod: -2 * time.Minute, meta: true, finished: true, metaOff: -25 * time.Minute, desc: "Plain one", wantWorking: 1},
		{name: "finished by its last message only", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{bash(s, -20*time.Minute), s.result(-19*time.Minute, "b1"), s.asst(-18*time.Minute, "end_turn", replyText("done"))}
		}, mod: -2 * time.Minute, wantDone: 1},
		{name: "an instruction after its last message", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{bash(s, -20*time.Minute), s.result(-19*time.Minute, "b1"), s.asst(-18*time.Minute, "end_turn", replyText("done")), s.said(-17*time.Minute, "more")}
		}, mod: -2 * time.Minute, meta: true, metaOff: -2 * time.Minute, desc: "Plain one", wantWorking: 1},
		{name: "a queued command after its last message", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{s.asst(-20*time.Minute, "end_turn", replyText("done")), s.queued(-19 * time.Minute)}
		}, mod: -time.Minute, wantWorking: 1},
		{name: "working and writing", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{bash(s, -3*time.Minute)}
		}, mod: -time.Minute, meta: true, metaOff: -time.Minute, desc: "Plain one", wantWorking: 1},
		{name: "cut off 16 minutes ago", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{bash(s, -20*time.Minute)}
		}, mod: -16 * time.Minute},
		{name: "silent for 14 minutes", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{bash(s, -14*time.Minute)}
		}, mod: -14 * time.Minute, meta: true, metaOff: -14 * time.Minute, desc: "Plain one", wantWorking: 1},
		{name: "written 14 minutes 59 seconds ago", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{bash(s, -14*time.Minute)}
		}, mod: -(15*time.Minute - time.Second), wantWorking: 1},
		{name: "written exactly 15 minutes ago is cut off", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{bash(s, -15*time.Minute)}
		}, mod: -15 * time.Minute},
		{name: "begun before the step and still writing", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{s.asst(-3*time.Hour, "tool_use", useTool("b0", "Bash")), s.result(-150*time.Minute, "b0"), bash(s, -10*time.Minute), s.result(-9*time.Minute, "b1")}
		}, mod: -time.Minute, meta: true, metaOff: -time.Minute, desc: "Plain one", wantWorking: 1},
		{name: "ended in an earlier step", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{s.asst(-90*time.Minute, "tool_use", useTool("b1", "Bash")), s.result(-89*time.Minute, "b1")}
		}, mod: -time.Minute},
		{name: "last record exactly at the step's start", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{s.asst(-time.Hour, "tool_use", useTool("b1", "Bash"))}
		}, mod: -time.Minute},
		{name: "finished with a tool's result as its last record", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{bash(s, -3*time.Minute), s.result(-2*time.Minute, "b1")}
		}, mod: -time.Minute, meta: true, metaOff: -time.Minute, desc: "Plain one", wantWorking: 1},
		{name: "the same, cut off", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{bash(s, -20*time.Minute), s.result(-19*time.Minute, "b1")}
		}, mod: -16 * time.Minute},
		{name: "interrupted a minute ago", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{bash(s, -5*time.Minute), s.interrupt(-time.Minute)}
		}, mod: -time.Minute},
		{name: "answered after an interrupt", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{bash(s, -5*time.Minute), s.interrupt(-4 * time.Minute), s.asst(-3*time.Minute, "end_turn", replyText("ok"))}
		}, mod: -time.Minute, wantDone: 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newWorkingStand(t)
			s.oneVersion("sess-a")
			s.writeTranscript(s.agentPath("sess-a", "a1"), c.recs(s), c.mod)
			if c.meta {
				s.writeMeta(s.metaPath("sess-a", "a1"), c.desc, c.finished, c.metaOff)
			}
			got, raw := s.run()
			v := s.only(got)
			if !v.Known {
				t.Fatalf("the session is there, so known: %s", raw)
			}
			if len(v.Working) != c.wantWorking || v.Done != c.wantDone {
				t.Fatalf("working %d, done %d; want working %d, done %d: %s", len(v.Working), v.Done, c.wantWorking, c.wantDone, raw)
			}
			if c.wantWorking == 1 && v.Working[0].Name != c.desc {
				t.Errorf("name %q, want %q", v.Working[0].Name, c.desc)
			}
		})
	}
}

// Proof 2, workflows: the journal counts only with the agent's own structured answer last.
func TestWorkingWorkflowAgents(t *testing.T) {
	type flow struct {
		name        string
		journal     []map[string]any
		raw         string // a line written as it is, after the journal's records
		runStatus   string // "" writes no run file
		recs        func(s *workingStand) []map[string]any
		wantWorking int
		wantDone    int
	}
	structured := func(s *workingStand) []map[string]any {
		return []map[string]any{s.asst(-20*time.Minute, "tool_use", useTool("s1", "StructuredOutput")), s.result(-19*time.Minute, "s1")}
	}
	bash := func(s *workingStand) []map[string]any {
		return []map[string]any{s.asst(-3*time.Minute, "tool_use", useTool("b1", "Bash"))}
	}
	self := map[string]any{"type": "result", "agentId": "a1"}
	started := map[string]any{"type": "started", "agentId": "a1"}
	cases := []flow{
		{name: "done by the journal and its structured answer", journal: []map[string]any{started, self}, recs: structured, wantDone: 1},
		{name: "a journal result with another tool call last", journal: []map[string]any{self}, recs: func(s *workingStand) []map[string]any {
			return []map[string]any{s.asst(-20*time.Minute, "tool_use", useTool("b1", "Bash")), s.result(-19*time.Minute, "b1")}
		}, wantWorking: 1},
		{name: "a structured answer without a journal result", journal: []map[string]any{started}, recs: structured, wantWorking: 1},
		{name: "an instruction after its structured answer, with the journal's result", journal: []map[string]any{self, {"type": "result", "agentId": "a2"}}, recs: func(s *workingStand) []map[string]any {
			return append(structured(s), s.said(-5*time.Minute, "more"))
		}, wantWorking: 1},
		{name: "the journal marks it failed", journal: []map[string]any{{"type": "failed", "agentId": "a1", "marksFollowers": true}}, recs: bash},
		{name: "run file says stopped", journal: []map[string]any{started}, runStatus: "stopped", recs: bash},
		{name: "run file says running", journal: []map[string]any{started}, runStatus: "running", recs: bash, wantWorking: 1},
		{name: "no run file yet", journal: []map[string]any{started}, recs: bash, wantWorking: 1},
		{name: "run file says completed and the agent is not done", journal: []map[string]any{started}, runStatus: "completed", recs: bash},
		{name: "an empty journal", recs: bash, wantWorking: 1},
		{name: "a journal whose last line is cut", journal: []map[string]any{self}, raw: "{\"type\":\"resu", recs: structured, wantDone: 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newWorkingStand(t)
			s.oneVersion("sess-a")
			var journal strings.Builder
			for _, r := range c.journal {
				journal.WriteString(jsonLine(t, r))
			}
			journal.WriteString(c.raw)
			wf := filepath.Join(s.session("sess-a"), "subagents", "workflows", "wf-1")
			writeFile(t, filepath.Join(wf, "journal.jsonl"), journal.String())
			if c.runStatus != "" {
				writeFile(t, filepath.Join(s.session("sess-a"), "workflows", "wf-1.json"), jsonLine(t, map[string]any{"status": c.runStatus}))
			}
			s.writeTranscript(s.wfAgentPath("sess-a", "wf-1", "a1"), c.recs(s), -time.Minute)
			got, raw := s.run()
			v := s.only(got)
			if len(v.Working) != c.wantWorking || v.Done != c.wantDone {
				t.Fatalf("working %d, done %d; want working %d, done %d: %s", len(v.Working), v.Done, c.wantWorking, c.wantDone, raw)
			}
			if c.wantWorking == 1 && !v.Working[0].Workflow {
				t.Errorf("a workflow's agent says workflow: true: %s", raw)
			}
		})
	}
}

// Proof 2: done once, then given more to do. With the instruction last it is not done. With the instruction
// 200 KB back and the agent answered after it, it is done, and the reads never reach the instruction.
func TestWorkingDoneThenGivenMore(t *testing.T) {
	type given struct {
		name        string
		workflow    bool
		meta        bool // done by its meta file, written at metaOff
		metaOff     time.Duration
		recs        func(s *workingStand) []map[string]any
		wantWorking int
		wantDone    int
	}
	cases := []given{
		{name: "by meta, the instruction last", meta: true, metaOff: -29 * time.Minute, recs: func(s *workingStand) []map[string]any {
			return []map[string]any{s.asst(-30*time.Minute, "tool_use", useTool("b1", "Bash")), s.result(-29*time.Minute, "b1"), s.said(-5*time.Minute, "more")}
		}, wantWorking: 1},
		{name: "by meta, answered with a tool call after an instruction 200 KB back", meta: true, metaOff: -19 * time.Minute, recs: func(s *workingStand) []map[string]any {
			recs := append([]map[string]any{s.said(-40*time.Minute, "more")}, bulk(200)...)
			return append(recs, s.asst(-20*time.Minute, "tool_use", useTool("b2", "Bash")), s.result(-19*time.Minute, "b2"))
		}, wantDone: 1},
		{name: "by the journal, the instruction last", workflow: true, recs: func(s *workingStand) []map[string]any {
			return []map[string]any{s.asst(-30*time.Minute, "tool_use", useTool("s1", "StructuredOutput")), s.result(-29*time.Minute, "s1"), s.said(-5*time.Minute, "more")}
		}, wantWorking: 1},
		{name: "by the journal, answered with a tool call after an instruction 200 KB back", workflow: true, recs: func(s *workingStand) []map[string]any {
			recs := append([]map[string]any{s.said(-40*time.Minute, "more")}, bulk(200)...)
			return append(recs, s.asst(-20*time.Minute, "tool_use", useTool("s2", "StructuredOutput")), s.result(-19*time.Minute, "s2"))
		}, wantDone: 1},
		{name: "by its last message, the instruction last", recs: func(s *workingStand) []map[string]any {
			return []map[string]any{s.asst(-30*time.Minute, "end_turn", replyText("done")), s.said(-5*time.Minute, "more")}
		}, wantWorking: 1},
		{name: "by its last message, answered after an instruction 200 KB back", recs: func(s *workingStand) []map[string]any {
			recs := append([]map[string]any{s.said(-40*time.Minute, "more")}, bulk(200)...)
			return append(recs, s.asst(-20*time.Minute, "end_turn", replyText("done")))
		}, wantDone: 1},
		{name: "by its last message, then a tool call after an instruction 200 KB back", recs: func(s *workingStand) []map[string]any {
			recs := append([]map[string]any{s.said(-40*time.Minute, "more")}, bulk(200)...)
			return append(recs, s.asst(-20*time.Minute, "tool_use", useTool("b2", "Bash")), s.result(-19*time.Minute, "b2"))
		}, wantWorking: 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newWorkingStand(t)
			s.oneVersion("sess-a")
			if c.workflow {
				var journal strings.Builder
				journal.WriteString(jsonLine(t, map[string]any{"type": "launched"}))
				journal.WriteString(jsonLine(t, map[string]any{"type": "result", "agentId": "a1"}))
				wf := filepath.Join(s.session("sess-a"), "subagents", "workflows", "wf-1")
				writeFile(t, filepath.Join(wf, "journal.jsonl"), journal.String())
				s.writeTranscript(s.wfAgentPath("sess-a", "wf-1", "a1"), c.recs(s), -time.Minute)
			} else {
				s.writeTranscript(s.agentPath("sess-a", "a1"), c.recs(s), -time.Minute)
			}
			if c.meta {
				s.writeMeta(s.metaPath("sess-a", "a1"), "Given more", true, c.metaOff)
			}
			got, raw := s.run()
			v := s.only(got)
			if len(v.Working) != c.wantWorking || v.Done != c.wantDone {
				t.Fatalf("working %d, done %d; want working %d, done %d: %s", len(v.Working), v.Done, c.wantWorking, c.wantDone, raw)
			}
		})
	}
}

// Proof 3: a cut line, an odd shape, an empty transcript, a missing meta file and a folder that can't be read
// never fail the command.
func TestWorkingBrokenInputs(t *testing.T) {
	s := newWorkingStand(t)
	s.oneVersion("sess-a")
	good := jsonLine(t, s.asst(-3*time.Minute, "tool_use", useTool("b1", "Bash")))
	path := s.agentPath("sess-a", "a1")
	writeFile(t, path, good+"[]\n42\nnull\n{\"type\":5}\n{\"type\":\"assi")
	s.touch(path, -time.Minute)
	empty := s.agentPath("sess-a", "empty")
	writeFile(t, empty, "")
	s.touch(empty, -time.Minute)
	writeFile(t, s.metaPath("sess-a", "a1"), "[1,2]")
	unreadable := filepath.Join(s.home, "unreadable")
	writeFile(t, filepath.Join(unreadable, "roadmap.json", "x"), "not a roadmap")
	got, raw := s.run(filepath.Join(s.home, "missing"), unreadable, s.proj)
	if len(got.Versions) != 1 || got.Versions[0].Folder != s.proj {
		t.Fatalf("a folder that can't be read is skipped: %s", raw)
	}
	v := got.Versions[0]
	if !v.Known || len(v.Working) != 1 || v.Working[0].Name != "" || v.Done != 0 {
		t.Fatalf("want one working agent with no name, the odd lines and the empty transcript ignored: %s", raw)
	}
}

// Proof 3: nothing is read from behind a link out of the session's own folder.
func TestWorkingLinksOutsideAreNotRead(t *testing.T) {
	s := newWorkingStand(t)
	s.oneVersion("sess-a")
	outside := filepath.Join(s.home, "outside")
	outTranscript := filepath.Join(outside, "leak.jsonl")
	s.writeTranscript(outTranscript, []map[string]any{s.asst(-time.Minute, "tool_use", useTool("b1", "Bash"))}, -time.Minute)
	outMeta := filepath.Join(outside, "leak.meta.json")
	s.writeMeta(outMeta, "LEAKED-description", true, -time.Minute)
	sub := filepath.Join(s.session("sess-a"), "subagents")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outTranscript, filepath.Join(sub, "agent-link.jsonl")); err != nil {
		t.Skip("no symlinks here: " + err.Error())
	}
	s.writeTranscript(s.agentPath("sess-a", "real"), []map[string]any{s.asst(-time.Minute, "tool_use", useTool("b2", "Bash"))}, -time.Minute)
	if err := os.Symlink(outMeta, filepath.Join(sub, "agent-real.meta.json")); err != nil {
		t.Fatal(err)
	}
	got, raw := s.run()
	if strings.Contains(raw, "LEAKED") {
		t.Fatalf("read from behind a link: %s", raw)
	}
	v := s.only(got)
	if len(v.Working) != 1 || v.Working[0].Name != "" || v.Done != 0 {
		t.Fatalf("only the real agent counts, with no name and not done from the linked meta: %s", raw)
	}
}

// Proof 3: a 200 MB transcript and meta are read at most 64 KiB and 128 KiB, and the answer is still right.
func TestWorkingReadsAtMostTheLimits(t *testing.T) {
	s := newWorkingStand(t)
	s.oneVersion("sess-a")
	counts := countReads(t)
	big := s.agentPath("sess-a", "big")
	writeFile(t, big, "")
	writeSparse(t, big, "\n"+jsonLine(t, s.asst(-time.Minute, "tool_use", useTool("b1", "Bash"))), 200<<20)
	s.touch(big, -time.Minute)
	bigMeta := s.metaPath("sess-a", "big")
	writeFile(t, bigMeta, "")
	writeSparse(t, bigMeta, jsonLine(t, map[string]any{"description": "Big", "finished": true}), 200<<20)
	s.touch(bigMeta, -time.Minute)
	got, raw := s.run()
	v := s.only(got)
	if len(v.Working) != 1 || v.Done != 0 {
		t.Fatalf("want the big agent working: %s", raw)
	}
	if n := counts[cleanPath(big)]; n > 64<<10 {
		t.Errorf("read %d bytes of the transcript, at most %d", n, 64<<10)
	}
	for path, n := range counts {
		if n > 128<<10 {
			t.Errorf("read %d bytes of %s, at most %d", n, path, 128<<10)
		}
	}
}

// TestWorkingLongLastRecord: a last record longer than the window has no time in reach, so the file's time
// stands in for it: a record being written now counts, and one written before the step does not.
func TestWorkingLongLastRecord(t *testing.T) {
	for _, c := range []struct {
		name string
		mod  time.Duration
		want int
	}{
		{name: "being written now", mod: -time.Minute, want: 1},
		{name: "written before the step", mod: -2 * time.Hour, want: 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newWorkingStand(t)
			s.oneVersion("sess-a")
			path := s.agentPath("sess-a", "a1")
			long := jsonLine(t, s.asst(-time.Minute, "end_turn", replyText(strings.Repeat("y", 100<<10))))
			writeFile(t, path, jsonLine(t, s.asst(-2*time.Minute, "tool_use", useTool("b1", "Bash")))+long)
			s.touch(path, c.mod)
			got, raw := s.run()
			if v := s.only(got); len(v.Working) != c.want || v.Done != 0 {
				t.Fatalf("working %d, want %d: %s", len(v.Working), c.want, raw)
			}
		})
	}
}

// writeSparse makes path a file of size bytes, with text at its end and nothing before it.
func writeSparse(t *testing.T, path, text string, size int64) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte(text), size-int64(len(text))); err != nil {
		t.Fatal(err)
	}
}

// countReads makes every file the reader opens count the bytes it reads, by path, until the test ends.
func countReads(t *testing.T) map[string]int64 {
	t.Helper()
	counts := map[string]int64{}
	open := openWorkingFile
	openWorkingFile = func(path string) (workingReader, error) {
		f, err := open(path)
		if err != nil {
			return nil, err
		}
		return &countedFile{workingReader: f, path: path, counts: counts}, nil
	}
	t.Cleanup(func() { openWorkingFile = open })
	return counts
}

type countedFile struct {
	workingReader
	path   string
	counts map[string]int64
}

func (c *countedFile) Read(p []byte) (int, error) {
	n, err := c.workingReader.Read(p)
	c.counts[c.path] += int64(n)
	return n, err
}

// Proof 3: a session called "*", "../x" or anything else with a character outside letters, digits and dashes
// is not known, and nothing under it is read.
func TestWorkingSessionIDsAreChecked(t *testing.T) {
	for _, id := range []string{"*", "../x", "", "a/b", "a b"} {
		t.Run(id, func(t *testing.T) {
			s := newWorkingStand(t)
			x := filepath.Join(s.home, ".claude", "projects", "x", "subagents", "agent-a.jsonl")
			writeFile(t, x, jsonLine(t, s.asst(-time.Minute, "tool_use", useTool("b1", "Bash"))))
			s.touch(x, -time.Minute)
			s.oneVersion(id)
			got, raw := s.run()
			v := s.only(got)
			if v.Known || len(v.Working) != 0 || v.Done != 0 || len(v.SharedWith) != 0 {
				t.Fatalf("a session id of %q is not known: %s", id, raw)
			}
		})
	}
}

// Proof 4: a name is one line of at most 80 characters, and a secret in it is replaced as a whole.
func TestWorkingNames(t *testing.T) {
	cases := []struct {
		name, desc, want string
	}{
		{name: "a newline, a colour code and 500 characters", desc: "first line\n\x1b[31mcolour " + strings.Repeat("word ", 100)},
		{name: "a made-up key across character 80", desc: strings.Repeat("a", 70) + " sk-" + strings.Repeat("A1", 15) + " tail", want: "(hidden: it looks like a secret)"},
		{name: "a made-up key split by a colour code", desc: "sk-" + strings.Repeat("Ab", 6) + "\x1b[31m" + strings.Repeat("Cd", 6) + " more", want: "(hidden: it looks like a secret)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newWorkingStand(t)
			s.oneVersion("sess-a")
			s.writeTranscript(s.agentPath("sess-a", "a1"), []map[string]any{s.asst(-time.Minute, "tool_use", useTool("b1", "Bash"))}, -time.Minute)
			s.writeMeta(s.metaPath("sess-a", "a1"), c.desc, false, -time.Minute)
			got, raw := s.run()
			v := s.only(got)
			if len(v.Working) != 1 {
				t.Fatalf("want one working agent: %s", raw)
			}
			name := v.Working[0].Name
			if c.want != "" {
				if name != c.want {
					t.Fatalf("name %q, want %q", name, c.want)
				}
				return
			}
			if strings.ContainsAny(name, "\n\r\t\x1b") {
				t.Errorf("name is not one clean line: %q", name)
			}
			if n := utf8.RuneCountInString(name); n > 80 || n < 70 {
				t.Errorf("name has %d characters, want at most 80", n)
			}
			if !strings.HasPrefix(name, "first line colour word") {
				t.Errorf("name %q", name)
			}
		})
	}
}

// Proof 5: two Solo versions led by one session name each other in shared_with, and have the same numbers.
func TestWorkingVersionsSharingASession(t *testing.T) {
	s := newWorkingStand(t)
	s.roadmap(s.proj,
		s.soloVersion("1.3.0", "build", -2*time.Hour, nil, map[string]any{"session": "sess-a"}),
		s.soloVersion("1.3.1", "review", -time.Hour, nil, map[string]any{"session": "sess-a"}),
	)
	s.writeTranscript(s.agentPath("sess-a", "old"), []map[string]any{s.asst(-90*time.Minute, "tool_use", useTool("b0", "Bash")), s.result(-89*time.Minute, "b0")}, -time.Minute)
	s.writeTranscript(s.agentPath("sess-a", "now"), []map[string]any{s.asst(-3*time.Minute, "tool_use", useTool("b1", "Bash"))}, -time.Minute)
	got, raw := s.run()
	if len(got.Versions) != 2 {
		t.Fatalf("want two versions: %s", raw)
	}
	a, b := got.Versions[0], got.Versions[1]
	if len(a.SharedWith) != 1 || a.SharedWith[0] != "1.3.1" || len(b.SharedWith) != 1 || b.SharedWith[0] != "1.3.0" {
		t.Errorf("each names the other: %s", raw)
	}
	if len(a.Working) != 1 || len(b.Working) != 1 || a.Done != b.Done {
		t.Errorf("both get the same numbers: %s", raw)
	}
}

// Proof 6: Antigravity, or a session that doesn't exist, is not known; the lists are empty, not null.
func TestWorkingNotKnown(t *testing.T) {
	t.Run("another harness", func(t *testing.T) {
		s := newWorkingStand(t)
		s.oneVersion("sess-a")
		s.writeTranscript(s.agentPath("sess-a", "a1"), []map[string]any{s.asst(-time.Minute, "tool_use", useTool("b1", "Bash"))}, -time.Minute)
		writeFile(t, filepath.Join(mineDir(), "on"), "agy\n")
		got, raw := s.run()
		v := s.only(got)
		if v.Known || len(v.Working) != 0 || v.Done != 0 || !strings.Contains(raw, "\"shared_with\":[]") || !strings.Contains(raw, "\"working\":[]") {
			t.Fatalf("Antigravity is not known, with empty lists: %s", raw)
		}
	})
	t.Run("no such session", func(t *testing.T) {
		s := newWorkingStand(t)
		s.oneVersion("sess-missing")
		got, raw := s.run()
		if v := s.only(got); v.Known || len(v.Working) != 0 {
			t.Fatalf("a session that doesn't exist is not known: %s", raw)
		}
	})
	t.Run("no solo version", func(t *testing.T) {
		s := newWorkingStand(t)
		s.roadmap(s.proj, map[string]any{"version": "1.0.0", "way": flockWay, "stage": map[string]any{"at": "build", "since": s.ts(-time.Hour)}})
		if _, raw := s.run(); raw != "{\"schema\":1,\"versions\":[]}\n" {
			t.Fatalf("a Flock version is not listed, and the list is empty: %s", raw)
		}
	})
}

// Proof 9 and the rule for a version's session: the newest session in its step's by, else the shepherd's own
// conversation, else the session stored on the version. Sessions sess-now, sess-old and sess-a hold one, two
// and three agents at work, so the numbers show which one was read.
func TestWorkingSessionOfAVersion(t *testing.T) {
	cases := []struct {
		name        string
		stage       map[string]any
		version     map[string]any
		shepherd    string // the shepherd's conversation; set when hasShepherd
		hasShepherd bool
		wantKnown   bool
		wantWorking int
	}{
		{name: "started without --session by a known shepherd", shepherd: "sess-now", hasShepherd: true, wantKnown: true, wantWorking: 1},
		{name: "a stored id older than the shepherd's conversation", version: map[string]any{"session": "sess-old"}, shepherd: "sess-now", hasShepherd: true, wantKnown: true, wantWorking: 1},
		{name: "taken over from Barrage by a known shepherd", version: map[string]any{"takeover": map[string]any{"from": barrageWay, "by": []any{map[string]any{"session": "sess-old"}}}}, shepherd: "sess-now", hasShepherd: true, wantKnown: true, wantWorking: 1},
		{name: "the newest session in the step's by wins", stage: map[string]any{"by": []any{map[string]any{"session": "sess-a"}, map[string]any{"session": ""}}}, shepherd: "sess-now", hasShepherd: true, wantKnown: true, wantWorking: 3},
		{name: "a known shepherd with no conversation is not known", shepherd: "", hasShepherd: true},
		{name: "no shepherd, so the stored session", version: map[string]any{"session": "sess-now"}, wantKnown: true, wantWorking: 1},
		{name: "no shepherd and no stored session is not known"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newWorkingStand(t)
			if c.hasShepherd {
				lead := map[string]any{"name": "Acme", "folder": s.proj}
				writeFile(t, filepath.Join(mineDir(), "leads", "acme", "lead.json"), jsonLine(t, lead))
				writeFile(t, filepath.Join(mineDir(), "leads", "acme", ".session"), c.shepherd+"\n")
			}
			s.roadmap(s.proj, s.soloVersion("1.3.1", "build", -time.Hour, c.stage, c.version))
			s.writeTranscript(s.agentPath("sess-now", "a1"), []map[string]any{s.asst(-time.Minute, "tool_use", useTool("b1", "Bash"))}, -time.Minute)
			for _, a := range []string{"a1", "a2"} {
				s.writeTranscript(s.agentPath("sess-old", a), []map[string]any{s.asst(-time.Minute, "tool_use", useTool("b1", "Bash"))}, -time.Minute)
			}
			for _, a := range []string{"a1", "a2", "a3"} {
				s.writeTranscript(s.agentPath("sess-a", a), []map[string]any{s.asst(-time.Minute, "tool_use", useTool("b1", "Bash"))}, -time.Minute)
			}
			got, raw := s.run()
			v := s.only(got)
			if v.Known != c.wantKnown {
				t.Fatalf("known %v, want %v: %s", v.Known, c.wantKnown, raw)
			}
			if c.wantKnown && len(v.Working) != c.wantWorking {
				t.Fatalf("working %d, want %d: %s", len(v.Working), c.wantWorking, raw)
			}
		})
	}
}

// Proof 12 and the output: Flock is left out, folders come in the order given, and an unreadable folder is skipped.
func TestWorkingOrderAndShape(t *testing.T) {
	s := newWorkingStand(t)
	other := projectWith(t, "{}")
	s.roadmap(s.proj,
		map[string]any{"version": "1.0.0", "way": flockWay, "stage": map[string]any{"at": "build", "since": s.ts(-time.Hour)}},
		s.soloVersion("1.3.1", "build", -time.Hour, nil, map[string]any{"session": "sess-a"}),
	)
	s.roadmap(other, s.soloVersion("2.0.0", "test", -time.Hour, nil, map[string]any{"session": "sess-b"}))
	for _, a := range []string{"a1", "a2"} {
		s.writeTranscript(s.agentPath("sess-a", a), []map[string]any{s.asst(-time.Minute, "tool_use", useTool("b1", "Bash"))}, -time.Minute)
	}
	s.writeTranscript(s.agentPath("sess-b", "a1"), []map[string]any{s.asst(-time.Minute, "tool_use", useTool("b1", "Bash"))}, -time.Minute)
	got, raw := s.run(other, filepath.Join(s.home, "gone"), s.proj)
	if len(got.Versions) != 2 || got.Versions[0].Version != "2.0.0" || got.Versions[1].Version != "1.3.1" {
		t.Fatalf("folders in the order given, Flock left out, the unreadable folder skipped: %s", raw)
	}
	if len(got.Versions[1].Working) != 2 || len(got.Versions[0].Working) != 1 {
		t.Errorf("the Solo versions show their own agents: %s", raw)
	}
	if got.Schema != 1 || !strings.HasPrefix(raw, "{\"schema\":1,\"versions\":[{\"folder\":") {
		t.Errorf("shape: %s", raw)
	}
}

// A last line still being written is no answer: the agent is still at work, even though its earlier answer ended.
func TestWorkingLastLineStillWritten(t *testing.T) {
	s := newWorkingStand(t)
	s.oneVersion("sess-a")
	path := s.agentPath("sess-a", "a1")
	cut := jsonLine(t, s.said(-17*time.Minute, "more"))
	cut = cut[:len(cut)/2]
	writeFile(t, path, jsonLine(t, s.asst(-18*time.Minute, "end_turn", replyText("done")))+cut)
	s.touch(path, -time.Minute)
	got, raw := s.run()
	if v := s.only(got); len(v.Working) != 1 || v.Done != 0 {
		t.Fatalf("a line still being written means working, not done: %s", raw)
	}
}

// Nothing written before the step is opened: its last record can't be later than its file.
func TestWorkingOldFilesAreNotOpened(t *testing.T) {
	s := newWorkingStand(t)
	s.oneVersion("sess-a")
	counts := countReads(t)
	old := s.agentPath("sess-a", "old")
	s.writeTranscript(old, []map[string]any{s.asst(-90*time.Minute, "tool_use", useTool("b1", "Bash"))}, -2*time.Hour)
	s.writeTranscript(s.agentPath("sess-a", "new"), []map[string]any{s.asst(-3*time.Minute, "tool_use", useTool("b1", "Bash"))}, -time.Minute)
	got, raw := s.run()
	if v := s.only(got); len(v.Working) != 1 || v.Done != 0 {
		t.Fatalf("only the new agent is working: %s", raw)
	}
	if n := counts[cleanPath(old)]; n != 0 {
		t.Errorf("read %d bytes of a file written before the step", n)
	}
}

// Sessions whose subagent folder can't be read are not known: their numbers can't be told apart from none.
func TestWorkingUnreadableSessionFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("folder permissions aren't the same on Windows")
	}
	s := newWorkingStand(t)
	s.oneVersion("sess-a")
	s.writeTranscript(s.agentPath("sess-a", "a1"), []map[string]any{s.asst(-time.Minute, "tool_use", useTool("b1", "Bash"))}, -time.Minute)
	sub := filepath.Join(s.session("sess-a"), "subagents")
	if err := os.Chmod(sub, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(sub, 0o755) })
	if os.Geteuid() == 0 {
		t.Skip("root reads any folder")
	}
	got, raw := s.run()
	if v := s.only(got); v.Known || len(v.Working) != 0 || v.Done != 0 {
		t.Fatalf("an unreadable subagent folder is not known: %s", raw)
	}
}

// Proof 2 and 11: what Claude Code 2.1.358 writes when a workflow is stopped, and when it is resumed. The
// resumed one keeps the run file of the stop, and a new agent does the work.
func TestWorkingStoppedAndResumedWorkflow(t *testing.T) {
	s := newWorkingStand(t)
	s.oneVersion("sess-a")
	wf := filepath.Join(s.session("sess-a"), "subagents", "workflows", "wf-1")
	journal := jsonLine(t, map[string]any{"type": "launched", "inputSha256": "0"}) + jsonLine(t, map[string]any{"type": "started", "agentId": "a1", "label": "probe"})
	writeFile(t, filepath.Join(wf, "journal.jsonl"), journal)
	meta := func(agent string) string { return filepath.Join(wf, "agent-"+agent+".meta.json") }
	s.writeMeta(meta("a1"), "first", false, -3*time.Minute)
	recs := []map[string]any{s.asst(-2*time.Minute, "tool_use", useTool("b1", "Bash")),
		{"type": "data-flow-records", "records": []any{}}}
	s.writeTranscript(s.wfAgentPath("sess-a", "wf-1", "a1"), recs, -2*time.Minute)
	if v := s.only(first(s.run())); len(v.Working) != 1 {
		t.Fatalf("at work before the stop: %+v", v)
	}
	runFile := filepath.Join(s.session("sess-a"), "workflows", "wf-1.json")
	for name, text := range map[string]string{
		"small": jsonLine(t, map[string]any{"status": "killed", "error": "Error: Workflow aborted"}),
		"large": jsonLine(t, map[string]any{"script": strings.Repeat("x", 200<<10), "status": "killed"}),
	} {
		writeFile(t, runFile, text)
		s.touch(runFile, -time.Minute)
		if v := s.only(first(s.run())); len(v.Working) != 0 || v.Done != 0 {
			t.Errorf("%s: stopped a minute ago: %+v", name, v)
		}
	}
	// Each running tool is answered, and the interrupt comes a little after the run file.
	cut := s.interrupt(-time.Minute)
	cut["message"] = map[string]any{"content": []map[string]any{{"type": "text", "text": "[Request interrupted by user for tool use]"}}}
	s.writeTranscript(s.wfAgentPath("sess-a", "wf-1", "a1"), append(recs, s.result(-time.Minute, "b1"), cut), -59*time.Second)
	if v := s.only(first(s.run())); len(v.Working) != 0 || v.Done != 0 {
		t.Errorf("interrupted: %+v", v)
	}
	writeFile(t, filepath.Join(wf, "journal.jsonl"), journal+jsonLine(t, map[string]any{"type": "started", "agentId": "a2", "label": "probe"}))
	s.writeMeta(meta("a2"), "second", false, -30*time.Second)
	s.writeTranscript(s.wfAgentPath("sess-a", "wf-1", "a2"), []map[string]any{s.asst(-20*time.Second, "tool_use", useTool("b1", "Bash"))}, -20*time.Second)
	if v := s.only(first(s.run())); len(v.Working) != 1 || v.Working[0].Name != "second" {
		t.Errorf("resumed: %+v", v)
	}
}

func first(got testRun, _ string) testRun { return got }

// The command takes several folders, always answers, and takes nothing else.
func TestRoadmapWorkingCommand(t *testing.T) {
	s := newWorkingStand(t)
	s.oneVersion("sess-a")
	s.writeTranscript(s.agentPath("sess-a", "a1"), []map[string]any{s.asst(-time.Minute, "tool_use", useTool("b1", "Bash"))}, -time.Minute)
	got := prints(t, func() error {
		return roadmap([]string{"working", "--json", "--folder", s.proj, "--folder", filepath.Join(s.home, "gone")})
	})
	if !strings.Contains(got, `"known":true`) || strings.Count(got, `"version"`) != 1 {
		t.Errorf("said %q", got)
	}
	for _, args := range [][]string{{"working"}, {"working", "1.3.1", "--json"}, {"working", "--json", "--folder"}, {"working", "--json", "--why", "x"}, {"order", "--json", "--folder", s.proj, "--folder", s.home}} {
		if roadmap(args) == nil {
			t.Errorf("%v was taken", args)
		}
	}
}

// Only regular files are opened: a pipe would keep the reader waiting for ever.
func TestWorkingOpensOnlyRegularFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent-x.jsonl")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	open := openWorkingFile
	t.Cleanup(func() { openWorkingFile = open })
	opened := false
	openWorkingFile = func(path string) (workingReader, error) {
		opened = true
		return open(path)
	}
	if _, _, err := insideOpen(dir, path); err == nil || opened {
		t.Errorf("error %v, opened %v", err, opened)
	}
}

// A finished workflow agent counts as done even when journal.jsonl grows past the 128 KiB tail window,
// and an unreadable transcript reports known: false.
func TestWorkingLargeJournalAndUnreadableTranscript(t *testing.T) {
	s := newWorkingStand(t)
	s.oneVersion("sess-a")
	wf := filepath.Join(s.session("sess-a"), "subagents", "workflows", "wf-big")
	var j strings.Builder
	j.WriteString(jsonLine(t, map[string]any{"type": "result", "agentId": "a1"}))
	pad := strings.Repeat("x", 12000)
	for i := range 15 {
		j.WriteString(jsonLine(t, map[string]any{"type": "result", "agentId": fmt.Sprintf("other-%d", i), "blob": pad}))
	}
	writeFile(t, filepath.Join(wf, "journal.jsonl"), j.String())
	s.writeMeta(filepath.Join(wf, "agent-a1.meta.json"), "worker", false, -4*time.Minute)
	s.writeTranscript(s.wfAgentPath("sess-a", "wf-big", "a1"), []map[string]any{
		s.asst(-4*time.Minute, "tool_use", useTool("t1", "StructuredOutput")),
		s.result(-4*time.Minute, "t1"),
	}, -4*time.Minute)
	if v := s.only(first(s.run())); len(v.Working) != 0 || v.Done != 1 {
		t.Errorf("large journal: want 0 working, 1 done; got %+v", v)
	}

	// Unreadable transcript must report known: false.
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		s2 := newWorkingStand(t)
		s2.oneVersion("sess-b")
		p := s2.agentPath("sess-b", "a1")
		s2.writeTranscript(p, []map[string]any{s2.asst(-time.Minute, "tool_use", useTool("t1", "Bash"))}, -time.Minute)
		if err := os.Chmod(p, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(p, 0o600) })
		if v := s2.only(first(s2.run())); v.Known {
			t.Errorf("unreadable transcript: want known=false, got %+v", v)
		}
	}
}
