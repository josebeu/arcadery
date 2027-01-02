package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// This is what `arcadery roadmap working --json` prints: the subagents that a running Solo
// version's Claude Code session has at work in the current step, and how many it has finished. Claude Code's
// transcripts and workflow files aren't documented, so each is read with care: at most 128 KiB of any file,
// nothing from behind a link out of the session's own folder, and anything of another shape is skipped.

const (
	workingSchema   = 1
	workingWindow   = 15 * time.Minute // a command may run silently for ten minutes
	transcriptTail  = 64 << 10         // the last bytes read of an agent's transcript
	fileMost        = 128 << 10        // the most read of any other file: meta, run file, journal
	workingNameMost = 80               // characters in a name, the ellipsis among them
	interruptedText = "[Request interrupted by user"
)

// workingStages are the steps in which a version's agents can be at work.
var workingStages = []string{"build", "review", "test", "ship", "live"}

// workflowRuns says a run file's status is one of a run still going. Claude Code writes the file when a run
// ends: "completed", or "killed" when it was stopped. Any status not listed here counts as no longer running.
func workflowRuns(status string) bool {
	switch status {
	case "running", "in_progress":
		return true
	}
	return false
}

// sessionIDPat is the shape of a Claude Code session id. Anything else is refused before a path is built from it.
var sessionIDPat = regexp.MustCompile("^[A-Za-z0-9-]+$")

var errNotInside = errors.New("not a regular file in the session's folder")

// workingReader is an open file. It is a variable so a test can count what is read.
type workingReader interface {
	io.ReadSeeker
	io.Closer
	Stat() (fs.FileInfo, error)
}

var openWorkingFile = func(path string) (workingReader, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	return f, nil
}

type workingOut struct {
	Schema   int              `json:"schema"`
	Versions []workingVersion `json:"versions"`
}

type workingVersion struct {
	Folder     string         `json:"folder"`
	Version    string         `json:"version"`
	Known      bool           `json:"known"`
	SharedWith []string       `json:"shared_with"`
	Working    []workingAgent `json:"working"`
	Done       int            `json:"done"`
}

type workingAgent struct {
	Name     string `json:"name"`
	Workflow bool   `json:"workflow"`
}

// runningVersion is a version in a step where its agents can work, and the session that leads it.
type runningVersion struct {
	folder, version string
	known           bool
	session         string
	dirs            []string // the session's own folders on Claude Code
	since           time.Time
	working         []workingAgent
	done            int
}

// workingNow is the one JSON object of `arcadery roadmap working --json`, with a newline at its end.
// It never fails: a folder whose roadmap can't be read is skipped, and what can't be read shows as not known.
func workingNow(folders []string, now time.Time) []byte {
	home, _ := os.UserHomeDir()
	claudeOn := runsOn() == claude && home != ""
	var vs []*runningVersion
	for _, folder := range folders {
		if folder == "" {
			continue
		}
		_, r, err := readRoadmapAt(filepath.Join(folder, "roadmap.json"))
		if err != nil {
			continue
		}
		for _, v := range r.objects("versions") {
			st, _ := v.get("stage").(*object)
			if st == nil || v.text("way") != soloWay || !contains(workingStages, st.text("at")) {
				continue
			}
			vs = append(vs, newRunningVersion(folder, v, st, home, claudeOn))
		}
	}
	countSessions(vs, now)
	out := workingOut{Schema: workingSchema, Versions: []workingVersion{}}
	for _, rv := range vs {
		out.Versions = append(out.Versions, rv.reportOf(vs))
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(out) != nil { // cannot happen for these types; the command still answers
		return []byte("{\"schema\":1,\"versions\":[]}\n")
	}
	return buf.Bytes()
}

func newRunningVersion(folder string, v, st *object, home string, claudeOn bool) *runningVersion {
	rv := &runningVersion{folder: folder, version: v.text("version"), working: []workingAgent{}}
	since, err := time.Parse(time.RFC3339, st.text("since"))
	if !claudeOn || err != nil {
		return rv
	}
	id := sessionOf(folder, v, st)
	if !sessionIDPat.MatchString(id) {
		return rv
	}
	rv.dirs = sessionDirsOf(home, id)
	if len(rv.dirs) == 0 {
		return rv
	}
	rv.known, rv.session, rv.since = true, id, since
	return rv
}

// sessionOf is the session a version's agents run in: the newest session in its step's `by`, else the
// project's shepherd's own conversation, else the session stored on the version. "" when none is known.
func sessionOf(folder string, v, st *object) string {
	id := ""
	for _, b := range st.objects("by") {
		if s := b.text("session"); s != "" {
			id = s
		}
	}
	if id != "" {
		return id
	}
	if s, ok := shepherdOf(folder); ok {
		return s.talkID(claude)
	}
	return v.text("session")
}

// sessionDirsOf are a session's own folders on Claude Code, one for each project that holds it: the folder
// named for the id, or the transcript beside it. Nothing when the session isn't there.
func sessionDirsOf(home, id string) []string {
	var dirs []string
	projects := filepath.Join(home, ".claude", "projects")
	slugs, _ := os.ReadDir(projects)
	for _, slug := range slugs {
		base := filepath.Join(projects, slug.Name())
		dir := filepath.Join(base, id)
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			dirs = append(dirs, dir)
		} else if fi, err := os.Stat(filepath.Join(base, id+".jsonl")); err == nil && fi.Mode().IsRegular() {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// countSessions counts what each known session has at work. Versions that one session leads get the same
// numbers, from the latest of their steps: the files don't say which agent belongs to which version.
func countSessions(vs []*runningVersion, now time.Time) {
	groups := map[string][]*runningVersion{}
	var order []string
	for _, rv := range vs {
		if !rv.known {
			continue
		}
		if _, ok := groups[rv.session]; !ok {
			order = append(order, rv.session)
		}
		groups[rv.session] = append(groups[rv.session], rv)
	}
	cache := newWorkingCache()
	for _, id := range order {
		members := groups[id]
		since := members[0].since
		for _, m := range members[1:] {
			if m.since.After(since) {
				since = m.since
			}
		}
		working, done, ok := countGuarded(members[0].dirs, since, now, cache)
		for _, m := range members {
			m.known = ok
			if ok {
				m.working, m.done = working, done
			}
		}
	}
}

func (rv *runningVersion) reportOf(vs []*runningVersion) workingVersion {
	w := workingVersion{Folder: rv.folder, Version: rv.version, Known: rv.known, SharedWith: []string{}, Working: rv.working, Done: rv.done}
	if w.Working == nil {
		w.Working = []workingAgent{}
	}
	if rv.known {
		for _, o := range vs {
			if o != rv && o.known && o.session == rv.session {
				w.SharedWith = append(w.SharedWith, o.version)
			}
		}
	}
	return w
}

type workingCache struct {
	journals map[string]workingJournal // by workflow folder
	runs     map[string]time.Time      // when a workflow's run file said it had stopped, zero when it didn't
}

func newWorkingCache() *workingCache {
	return &workingCache{journals: map[string]workingJournal{}, runs: map[string]time.Time{}}
}

// countGuarded counts one session's agents. A panic on a shape nobody expected leaves the session not known:
// it must not fail the command.
func countGuarded(dirs []string, since, now time.Time, c *workingCache) (working []workingAgent, done int, ok bool) {
	defer func() {
		if recover() != nil {
			working, done, ok = nil, 0, false
		}
	}()
	working = []workingAgent{}
	for _, dir := range dirs {
		files, readable := agentFilesIn(dir)
		if !readable {
			return nil, 0, false
		}
		for _, a := range files {
			switch state, name := c.judgeAgent(a, since, now); state {
			case agentUnread:
				return nil, 0, false
			case agentDone:
				done++
			case agentWorking:
				working = append(working, workingAgent{Name: name, Workflow: a.workflow})
			}
		}
	}
	return working, done, true
}

// agentFile is one subagent's transcript: a plain one, or one of a workflow's.
type agentFile struct {
	dir      string // the session's own folder
	path     string
	workflow bool
	wfDir    string // the workflow's folder, for a workflow's agent
}

// agentFilesIn lists a session's subagent transcripts, plain and in workflows. readable is false when a folder
// that is there can't be read, and then the session can't be counted.
func agentFilesIn(dir string) (out []agentFile, readable bool) {
	sub := filepath.Join(dir, "subagents")
	entries, err := os.ReadDir(sub)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, false
	}
	for _, e := range entries {
		if isTranscriptName(e.Name()) {
			out = append(out, agentFile{dir: dir, path: filepath.Join(sub, e.Name())})
		}
	}
	wfs := filepath.Join(sub, "workflows")
	wfEntries, err := os.ReadDir(wfs)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, false
	}
	for _, w := range wfEntries {
		if !w.IsDir() {
			continue
		}
		wfDir := filepath.Join(wfs, w.Name())
		files, err := os.ReadDir(wfDir)
		if err != nil {
			return nil, false
		}
		for _, e := range files {
			if isTranscriptName(e.Name()) {
				out = append(out, agentFile{dir: dir, path: filepath.Join(wfDir, e.Name()), workflow: true, wfDir: wfDir})
			}
		}
	}
	return out, true
}

func isTranscriptName(name string) bool {
	return strings.HasPrefix(name, "agent-") && strings.HasSuffix(name, ".jsonl")
}

type agentState int

const (
	agentLeft agentState = iota // not counted: ended in an earlier step, cut off, interrupted or stopped
	agentDone
	agentWorking
	agentUnread // its transcript is there and can't be read
)

// judgeAgent says whether one agent is counted in the step, and if so whether it is done or working.
func (c *workingCache) judgeAgent(a agentFile, since, now time.Time) (agentState, string) {
	f, info, err := insideOpen(a.dir, a.path)
	if errors.Is(err, fs.ErrPermission) {
		return agentUnread, ""
	}
	if err != nil {
		return agentLeft, ""
	}
	if !info.ModTime().After(since) { // a record can't be later than the file it is written in
		f.Close()
		return agentLeft, ""
	}
	data, partial, err := readTail(f, info.Size(), transcriptTail)
	f.Close()
	if err != nil {
		return agentLeft, ""
	}
	recs, lastCut := parseTranscript(data, partial)
	last := lastStamp(recs)
	if last.IsZero() && partial { // a window cut from a longer file has no record with a time: the last one is longer than it
		last = info.ModTime()
	}
	if !last.After(since) {
		return agentLeft, ""
	}
	meta := readMeta(a.dir, strings.TrimSuffix(a.path, ".jsonl")+".meta.json")
	id := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(a.path), "agent-"), ".jsonl")
	var jr workingJournal
	if a.workflow {
		jr = c.journalOf(a.dir, a.wfDir)
	}
	// The meta file is written once the agent has finished, and no earlier than its last record. A last line
	// still being written, or cut, is no answer: the agent is still at work.
	finished := meta.finished && !meta.at.Before(last)
	answered := !lastCut && (endedAnswer(recs) || (a.workflow && (jr.results[id] || jr.partial) && structuredLast(recs)))
	interrupted := interruptedLast(recs)
	if (finished || answered) && !interrupted {
		return agentDone, ""
	}
	if interrupted || (a.workflow && jr.failed[id]) {
		return agentLeft, ""
	}
	if a.workflow {
		began := meta.at // written when the agent starts
		if began.IsZero() {
			began = last
		}
		// A resumed run keeps the old run file until it ends again, and gives its work to new agents.
		if stopped := c.runStopped(a.dir, a.wfDir); !stopped.IsZero() && !began.After(stopped) {
			return agentLeft, ""
		}
	}
	if now.Sub(info.ModTime()) >= workingWindow {
		return agentLeft, ""
	}
	return agentWorking, workingName(meta.desc)
}

// workingName is a description on one line, at most 80 characters with the ellipsis. A secret in it is
// replaced as a whole by cutText.
func workingName(desc string) string { return cutText(desc, workingNameMost-1) }

type workingJournal struct {
	results map[string]bool // agents the journal has a result for
	failed  map[string]bool // agents the journal marks as failed
	partial bool            // only its end was read: a result may lie before it
}

// journalOf reads a workflow's journal. Its records carry no times and every agent of the workflow writes
// to it, so a result is only ever read together with the agent's own transcript.
func (c *workingCache) journalOf(dir, wfDir string) workingJournal {
	if j, ok := c.journals[wfDir]; ok {
		return j
	}
	j := workingJournal{results: map[string]bool{}, failed: map[string]bool{}}
	if f, info, err := insideOpen(dir, filepath.Join(wfDir, "journal.jsonl")); err == nil {
		data, partial, err := readTail(f, info.Size(), fileMost)
		f.Close()
		if err == nil {
			j.partial = partial
			for _, line := range splitLines(data, partial) {
				var m map[string]json.RawMessage
				id := ""
				if json.Unmarshal(line, &m) == nil {
					id = rawString(m["agentId"])
				}
				switch rawString(m["type"]) {
				case "result":
					if id != "" {
						j.results[id] = true
					}
				case "failed":
					if id != "" {
						j.failed[id] = true
					}
				}
			}
		}
	}
	c.journals[wfDir] = j
	return j
}

// runStopped is when a workflow's run file was written with a status that isn't a running one. A run file
// with no readable status says nothing, and the workflow is taken as running.
func (c *workingCache) runStopped(dir, wfDir string) time.Time {
	if stopped, ok := c.runs[wfDir]; ok {
		return stopped
	}
	var stopped time.Time
	if f, info, err := insideOpen(dir, filepath.Join(dir, "workflows", filepath.Base(wfDir)+".json")); err == nil {
		data, err := io.ReadAll(io.LimitReader(f, fileMost))
		f.Close()
		var m map[string]json.RawMessage
		if err == nil && info.Size() > fileMost { // it holds the script and the answer too; it is written when a run ends
			stopped = info.ModTime()
		} else if err == nil && json.Unmarshal(data, &m) == nil {
			if status, ok := rawStringOK(m["status"]); ok && !workflowRuns(status) {
				stopped = info.ModTime()
			}
		}
	}
	c.runs[wfDir] = stopped
	return stopped
}

type agentMeta struct {
	finished bool
	desc     string
	at       time.Time // when the file was last written
}

func readMeta(dir, path string) agentMeta {
	f, info, err := insideOpen(dir, path)
	if err != nil {
		return agentMeta{}
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, fileMost))
	var m map[string]json.RawMessage
	if err != nil || json.Unmarshal(data, &m) != nil {
		return agentMeta{}
	}
	return agentMeta{finished: rawBool(m["finished"]), desc: rawString(m["description"]), at: info.ModTime()}
}

// insideOpen opens path when, with links resolved, it is a regular file in the session's own folder dir.
// Anything else is refused, so a link out of the folder is never read.
func insideOpen(dir, path string) (workingReader, fs.FileInfo, error) {
	real := cleanPath(path)
	if !underAny(real, []string{cleanPath(dir)}) {
		return nil, nil, errNotInside
	}
	if fi, err := os.Lstat(real); err != nil {
		return nil, nil, err
	} else if !fi.Mode().IsRegular() { // opening a pipe would wait for ever
		return nil, nil, errNotInside
	}
	f, err := openWorkingFile(real)
	if err != nil {
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		f.Close()
		return nil, nil, errNotInside
	}
	return f, fi, nil
}

// readTail reads the last limit bytes of a file, and says whether they begin mid-file.
func readTail(f io.ReadSeeker, size, limit int64) ([]byte, bool, error) {
	start := size - limit
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, false, err
	}
	data, err := io.ReadAll(io.LimitReader(f, limit))
	return data, start > 0, err
}

// splitLines is the lines of data. A window that begins mid-file drops its first, which may be cut.
func splitLines(data []byte, partial bool) [][]byte {
	lines := bytes.Split(data, []byte("\n"))
	if partial && len(lines) > 0 {
		lines = lines[1:]
	}
	return lines
}

// wrec is the part of one transcript record that the reader uses.
type wrec struct {
	kind    string                     // the record's "type"
	at      time.Time                  // its "timestamp"; zero when it has none
	msg     map[string]json.RawMessage // a user or assistant record's "message"
	attType string                     // an attachment's type
}

// parseTranscript reads the records of a transcript window. A line of another shape is skipped; lastCut says
// whether the last line with text is not a record, as a line being written is not.
func parseTranscript(data []byte, partial bool) (recs []wrec, lastCut bool) {
	for _, line := range splitLines(data, partial) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var m map[string]json.RawMessage
		if json.Unmarshal(line, &m) != nil || m == nil {
			lastCut = true
			continue
		}
		lastCut = false
		r := wrec{kind: rawString(m["type"]), msg: rawObject(m["message"])}
		if t, err := time.Parse(time.RFC3339Nano, rawString(m["timestamp"])); err == nil {
			r.at = t
		}
		if a := rawObject(m["attachment"]); a != nil {
			r.attType = rawString(a["type"])
		}
		recs = append(recs, r)
	}
	return recs, lastCut
}

// instruction is a user record that isn't a tool's result, or an attachment that queues a command.
func (r wrec) instruction() bool {
	switch r.kind {
	case "user":
		return !contentOf(r.msg).onlyToolResults()
	case "attachment":
		return r.attType == "queued_command"
	}
	return false
}

// interrupt is a user record whose text says the person interrupted the run.
func (r wrec) interrupt() bool {
	if r.kind != "user" {
		return false
	}
	c := contentOf(r.msg)
	if strings.HasPrefix(c.text, interruptedText) {
		return true
	}
	for _, it := range c.items {
		if rawString(it["type"]) == "text" && strings.HasPrefix(rawString(it["text"]), interruptedText) {
			return true
		}
	}
	return false
}

// wcontent is a message's content: its text when it is a string, else its items.
type wcontent struct {
	text  string
	list  bool
	items []map[string]json.RawMessage // nil for an item that isn't an object
}

func contentOf(msg map[string]json.RawMessage) wcontent {
	var c wcontent
	raw := msg["content"]
	if s, ok := rawStringOK(raw); ok {
		c.text = s
		return c
	}
	var parts []json.RawMessage
	if json.Unmarshal(raw, &parts) != nil {
		return c
	}
	c.list = true
	for _, p := range parts {
		c.items = append(c.items, rawObject(p))
	}
	return c
}

func (c wcontent) onlyToolResults() bool {
	if !c.list || len(c.items) == 0 {
		return false
	}
	for _, it := range c.items {
		if rawString(it["type"]) != "tool_result" {
			return false
		}
	}
	return true
}

type toolUse struct{ id, name string }

func toolUsesOf(r wrec) []toolUse {
	var out []toolUse
	for _, it := range contentOf(r.msg).items {
		if rawString(it["type"]) == "tool_use" {
			out = append(out, toolUse{id: rawString(it["id"]), name: rawString(it["name"])})
		}
	}
	return out
}

func lastIndex(recs []wrec, kind string) int {
	for i := len(recs) - 1; i >= 0; i-- {
		if recs[i].kind == kind {
			return i
		}
	}
	return -1
}

// lastStamp is the time of the transcript's last record that has one.
func lastStamp(recs []wrec) time.Time {
	for i := len(recs) - 1; i >= 0; i-- {
		if !recs[i].at.IsZero() {
			return recs[i].at
		}
	}
	return time.Time{}
}

// endedAnswer says the last answer stopped with end_turn and no instruction came after it.
func endedAnswer(recs []wrec) bool {
	last := lastIndex(recs, "assistant")
	if last < 0 || rawString(recs[last].msg["stop_reason"]) != "end_turn" {
		return false
	}
	for _, r := range recs[last+1:] {
		if r.instruction() {
			return false
		}
	}
	return true
}

// structuredLast says the last tool call was StructuredOutput, and only that call's result came after it.
func structuredLast(recs []wrec) bool {
	last := -1
	var call toolUse
	for i, r := range recs {
		if r.kind != "assistant" {
			continue
		}
		if calls := toolUsesOf(r); len(calls) > 0 {
			last, call = i, calls[len(calls)-1]
		}
	}
	if last < 0 || call.name != "StructuredOutput" || call.id == "" {
		return false
	}
	results := 0
	for _, r := range recs[last+1:] {
		if r.kind == "user" && contentOf(r.msg).onlyToolResults() {
			for _, it := range contentOf(r.msg).items {
				if rawString(it["tool_use_id"]) != call.id {
					return false
				}
				results++
			}
			continue
		}
		if r.instruction() || r.kind == "assistant" {
			return false
		}
	}
	return results > 0
}

// interruptedLast says the last user or assistant record is an interrupt.
func interruptedLast(recs []wrec) bool {
	for i := len(recs) - 1; i >= 0; i-- {
		if recs[i].kind == "user" || recs[i].kind == "assistant" {
			return recs[i].interrupt()
		}
	}
	return false
}

func rawObject(raw json.RawMessage) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return m
}

func rawStringOK(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

func rawString(raw json.RawMessage) string {
	s, _ := rawStringOK(raw)
	return s
}

func rawBool(raw json.RawMessage) bool {
	var b bool
	return json.Unmarshal(raw, &b) == nil && b
}
