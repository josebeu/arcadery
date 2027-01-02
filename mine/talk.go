package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// What was said, read from the files Claude Code, Antigravity, Codex and Grok Build keep of
// their conversations, and from OpenCode's own export of its sessions. Read only.

type turn struct {
	at    time.Time
	agent string
	mine  bool
	text  string
}

func talkFiles(agent, id string) []string {
	if agent == opencodeCLI || agent == vibeCLI {
		return nil // OpenCode keeps its conversations in SQLite, Vibe in many files each: turnsOf reads both.
	}
	home, _ := os.UserHomeDir()
	found, _ := filepath.Glob(filepath.Join(home, map[string]string{
		claude:   ".claude/projects/*/" + id + ".jsonl",
		agy:      ".gemini/antigravity-cli/brain/" + id + "/.system_generated/logs/transcript.jsonl",
		codexCLI: ".codex/sessions/*/*/*/rollout-*" + id + ".jsonl",
		grokCLI:  ".grok/agent-host/projects/*/agent-transcripts/" + id + "/" + id + ".jsonl",
	}[agent]))
	// Antigravity's compact transcript.jsonl truncates long fields (e.g. review reports);
	// when reading a specific conversation, prefer transcript_full.jsonl beside it.
	if agent == agy && id != "*" {
		for i, f := range found {
			full := filepath.Join(filepath.Dir(f), "transcript_full.jsonl")
			if st, err := os.Stat(full); err == nil && !st.IsDir() {
				found[i] = full
			}
		}
	}
	return found
}

// agyContextUsedPct reads the last persisted context used_percentage written by agyLine()
// for the given Antigravity conversation ID, or returns (0, false) if missing or invalid.
func agyContextUsedPct(id string) (float64, bool) {
	path, ok := agyContextPath(id)
	if !ok {
		return 0, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	var rec struct {
		Used *float64 `json:"used_percentage"`
	}
	if json.Unmarshal(data, &rec) != nil || rec.Used == nil {
		return 0, false
	}
	used := *rec.Used
	if math.IsNaN(used) || math.IsInf(used, 0) || used < 0 {
		return 0, false
	}
	return used, true
}

// findTalk is the newest conversation on Antigravity, Codex or Grok Build that began with mark.
func findTalk(agent, mark string) string { return findTalkSince(agent, mark, time.Time{}) }

// findTalkSince looks only at those written to since then.
func findTalkSince(agent, mark string, since time.Time) string {
	if agent == opencodeCLI {
		return "" // a sitter's OpenCode conversation is the id kept in its home, never searched for
	}
	var files []string
	when := map[string]time.Time{}
	for _, f := range talkFiles(agent, "*") {
		if s, err := os.Stat(f); err == nil && !s.ModTime().Before(since) {
			files = append(files, f)
			when[f] = s.ModTime()
		}
	}
	sort.Slice(files, func(i, j int) bool { return when[files[i]].After(when[files[j]]) })
	for _, path := range files {
		readPath := path
		if agent == agy {
			full := filepath.Join(filepath.Dir(path), "transcript_full.jsonl")
			if st, err := os.Stat(full); err == nil && !st.IsDir() {
				readPath = full
			}
		}
		f, err := os.Open(readPath)
		if err != nil {
			continue
		}
		first := ""
		lines := bufio.NewReader(f)
		for i := 0; i < 40 && first == ""; i++ {
			line, err := lines.ReadBytes('\n')
			if t, ok := turnIn(agent, line); ok && !t.mine {
				first = t.text
			}
			if err != nil {
				break
			}
		}
		f.Close()
		clean := hcFrom.ReplaceAllString(first, "") // typed in by hc, from another terminal
		if strings.HasPrefix(clean, mark) || (agent == agy && strings.Contains(clean, "\n\n"+mark)) {
			if agent == agy {
				return filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(path))))
			}
			name := strings.TrimSuffix(filepath.Base(path), ".jsonl")
			return name[max(0, len(name)-36):]
		}
	}
	return ""
}

// markedTalk is the one conversation that began with mark after a step did, for whoever records the
// step by hand. findTalkSince takes the newest one written to; here a second match, or a store that
// doesn't say when it began, is an error: naming the wrong session is worse than asking for its id.
func markedTalk(agent, mark string, since time.Time) (string, error) {
	mark = strings.TrimSpace(mark)
	if mark == "" {
		return "", fmt.Errorf("the mark is empty")
	}
	var found []string
	undated := false
	look := func(id string, first turn, ok bool) {
		if !ok || !strings.HasPrefix(strings.TrimSpace(hcFrom.ReplaceAllString(first.text, "")), mark) || contains(found, id) {
			return
		}
		from := since
		if agent == grokCLI {
			from = since.Truncate(time.Minute) // its clock has no seconds
		}
		if first.at.IsZero() || first.at.Unix() <= 0 {
			undated = true
		} else if !first.at.Before(from) {
			found = append(found, id)
		}
	}
	switch agent {
	case opencodeCLI:
		for _, id := range opencodeSince(since) {
			first, ok := firstAsked(opencodeTurns(id))
			look(id, first, ok)
		}
	default:
		for _, path := range talkFiles(agent, "*") {
			if s, err := os.Stat(path); err != nil || s.ModTime().Before(since) {
				continue
			}
			id := strings.TrimSuffix(filepath.Base(path), ".jsonl")
			if agent == agy {
				id = filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(path))))
			}
			first, ok := firstIn(agent, path)
			look(id[max(0, len(id)-36):], first, ok)
		}
		if agent == grokCLI {
			for _, db := range grokSessionDBs() {
				newest := time.Time{}
				for _, f := range []string{db, db + "-wal"} {
					if s, err := os.Stat(f); err == nil && s.ModTime().After(newest) {
						newest = s.ModTime()
					}
				}
				if newest.Before(since) {
					continue
				}
				id := filepath.Base(filepath.Dir(db))
				turns, _ := grokSQLiteTurns(id)
				first, ok := firstAsked(turns)
				look(id, first, ok)
			}
		}
	}
	switch {
	case len(found) == 1:
		return found[0], nil
	case len(found) > 1:
		return "", fmt.Errorf("%d conversations on %s began with that mark since the step did: name one with --session", len(found), agentNames[agent])
	case undated:
		return "", fmt.Errorf("%s doesn't say when that conversation began: name it with --session", agentNames[agent])
	}
	return "", fmt.Errorf("no conversation on %s began with that mark since the step did: name it with --session", agentNames[agent])
}

func firstAsked(turns []turn) (turn, bool) {
	for _, t := range turns {
		if !t.mine {
			return t, true
		}
	}
	return turn{}, false
}

// firstIn is what a conversation's file was opened with.
func firstIn(agent, path string) (turn, bool) {
	f, err := os.Open(path)
	if err != nil {
		return turn{}, false
	}
	defer f.Close()
	lines := bufio.NewReader(f)
	for i := 0; i < 40; i++ {
		line, err := lines.ReadBytes('\n')
		if t, ok := turnIn(agent, line); ok && !t.mine {
			return t, true
		}
		if err != nil {
			break
		}
	}
	return turn{}, false
}

func grokSessionDBs() []string {
	home, _ := os.UserHomeDir()
	found, _ := filepath.Glob(filepath.Join(home, ".grok", "agent-host", "sessions", "*", "session.sqlite"))
	return found
}

// opencodeSince lists the OpenCode conversations begun since then, subagents' left out. Its own list
// knows only the folder it is asked in. A variable so tests stand in for it.
var opencodeSince = func(since time.Time) []string {
	home, _ := os.UserHomeDir()
	db := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	if _, err := os.Stat(db); err != nil {
		return nil
	}
	var ids []string
	for _, table := range []string{"session_v2", "session"} { // the older store is still there beside the new one
		var rows []struct {
			ID string `json:"id"`
		}
		if query(db, fmt.Sprintf("select id from %s where coalesce(parent_id,'') = '' and time_created >= %d", table, since.UnixMilli()), &rows) != nil {
			continue
		}
		for _, row := range rows {
			if !contains(ids, row.ID) {
				ids = append(ids, row.ID)
			}
		}
	}
	return ids
}

func turnsOf(agent, id string) []turn {
	var all []turn
	if id == "" {
		return nil
	}
	if agent == opencodeCLI {
		return opencodeTurns(id)
	}
	if agent == vibeCLI {
		return vibeTurns(id)
	}
	files := talkFiles(agent, id)
	if len(files) == 0 && agent == grokCLI {
		turns, _ := grokSQLiteTurns(id)
		return turns
	}
	for _, path := range files {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		lines := bufio.NewReader(f)
		for {
			line, err := lines.ReadBytes('\n')
			if t, ok := turnIn(agent, line); ok {
				all = append(all, t)
			}
			if err != nil {
				break
			}
		}
		f.Close()
	}
	return fillTimes(agent, all)
}

// grokSessionDB is the path to Grok 2.0.25+'s session.sqlite under the runner/user home.
func grokSessionDB(id string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".grok", "agent-host", "sessions", id, "session.sqlite")
}

// grokSQLiteTurns reads JSON role objects from Grok's session.sqlite cursorDiskKV table
// through the shared query() helper in elsewhere.go. Returns ok=false on missing/unreadable
// databases so callers do not cache a failed read.
func grokSQLiteTurns(id string) ([]turn, bool) {
	db := grokSessionDB(id)
	if db == "" {
		return nil, false
	}
	if _, err := os.Stat(db); err != nil {
		return nil, false
	}
	var rows []struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := query(db, "select key, hex(value) value from cursorDiskKV order by rowid", &rows); err != nil {
		return nil, false
	}
	var all []turn
	for _, r := range rows {
		raw, err := hex.DecodeString(r.Value)
		if err != nil || len(raw) == 0 {
			continue
		}
		if t, ok := turnIn(grokCLI, raw); ok {
			all = append(all, t)
		}
	}
	return fillTimes(grokCLI, all), true
}

// grokTalked says the conversation was saved, so it can be resumed. A new id has not been.
func grokTalked(id string) bool {
	if id == "" {
		return false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(home, ".grok", "agent-host", "sessions", id)); err == nil {
		return true
	}
	return len(talkFiles(grokCLI, id)) > 0
}

// opencodeTalked says the conversation was saved, so it can be continued. A new id has not been.
func opencodeTalked(id string) bool {
	for _, t := range opencodeTurns(id) {
		if !t.mine {
			return true
		}
	}
	return false
}

// opencodeExportBytes is one OpenCode conversation's export, or nil when it has none.
// A variable so tokens.go and tests read it the same way.
var opencodeExportBytes = func(id string) []byte {
	if id == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "opencode", "session", "export", id).Output()
	if err != nil {
		return nil
	}
	return out
}

// opencodeTurns reads one OpenCode conversation through its own export: its sessions live in
// SQLite, not in files Arcadery can read with the standard library alone.
func opencodeTurns(id string) []turn {
	return parseOpencodeExport(opencodeExportBytes(id))
}

// hasVerdictReader reports whether talk.go can read a harness's transcripts or verdicts.
func hasVerdictReader(agent string) bool {
	switch agent {
	case claude, agy, codexCLI, grokCLI, opencodeCLI:
		return true
	}
	return false
}

// talked says whether a conversation was saved, so it can be resumed or continued.
func talked(agent, id string) bool {
	switch agent {
	case grokCLI:
		return grokTalked(id)
	case opencodeCLI:
		return opencodeTalked(id)
	case vibeCLI:
		return vibeTalked(id)
	}
	return id != "" && len(talkFiles(agent, id)) > 0
}

// isThere refuses a session id nobody has a conversation under. OpenCode's own export can fail on a real
// one, so its database is asked too: talked, which decides about resuming, leaves that out.
func isThere(agent, id string) error {
	none := fmt.Errorf("there is no conversation %q on %s: is the id right?", id, agentNames[agent])
	if id != filepath.Base(id) || strings.Trim(id, ".") == "" || strings.ContainsAny(id, "*?[\\") || agent == codexCLI && len(id) != 36 { // a Codex id is only the end of a file's name
		return none
	}
	if talked(agent, id) {
		return nil
	}
	if agent != opencodeCLI {
		return none
	}
	home, _ := os.UserHomeDir()
	db := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	unknown := fmt.Errorf("session %q couldn't be checked: neither OpenCode's export nor its database can be read", id)
	if _, err := os.Stat(db); err != nil {
		return unknown
	}
	var tables []struct{ Name string }
	if query(db, "select name from sqlite_master where name in ('session', 'session_v2')", &tables) != nil || len(tables) == 0 {
		return unknown
	}
	for _, t := range tables { // the older store is still there beside the new one
		var rows []struct{ ID string }
		if query(db, fmt.Sprintf("select id from %s where id = '%s'", t.Name, strings.ReplaceAll(id, "'", "''")), &rows) != nil {
			return unknown
		}
		if len(rows) > 0 {
			return nil
		}
	}
	return none
}

func parseOpencodeExport(b []byte) []turn {
	var doc struct {
		Messages []struct {
			Type string `json:"type"`
			Text string `json:"text"`
			Time struct {
				Created int64 `json:"created"`
			} `json:"time"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"messages"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return nil
	}
	var turns []turn
	for _, m := range doc.Messages {
		at := time.UnixMilli(m.Time.Created)
		switch m.Type {
		case "user":
			turns = append(turns, turn{at: at, agent: opencodeCLI, text: m.Text})
		case "assistant":
			var text strings.Builder
			for _, part := range m.Content {
				if part.Type == "text" {
					text.WriteString(part.Text)
				}
			}
			if spoken := strings.TrimSpace(text.String()); spoken != "" {
				turns = append(turns, turn{at: at, agent: opencodeCLI, mine: true, text: spoken})
			}
		}
	}
	sort.SliceStable(turns, func(i, j int) bool { return turns[i].at.Before(turns[j].at) })
	return turns
}

var request = regexp.MustCompile(`(?s)<USER_REQUEST>\s*(.*?)\s*</USER_REQUEST>`)
var hcFrom = regexp.MustCompile(`^<hc from="[^"]*">`)

var userQuery = regexp.MustCompile(`(?s)<user_query>\s*(.*?)\s*</user_query>`)
var grokStamp = regexp.MustCompile(`<timestamp>(.*?)</timestamp>`)

// grokWhen reads the clock Grok writes into a person's message. Assistant lines have none.
func grokWhen(text string) time.Time {
	m := grokStamp.FindStringSubmatch(text)
	if m == nil {
		return time.Time{}
	}
	at, err := time.Parse("Monday, Jan 2, 2006, 3:04 PM (MST)", strings.TrimSpace(m[1]))
	if err != nil {
		return time.Time{}
	}
	return at
}

// fillTimes gives a Grok reply the time of the message it answers, so a move can order it.
func fillTimes(agent string, turns []turn) []turn {
	if agent != grokCLI {
		return turns
	}
	var last time.Time
	for i := range turns {
		if turns[i].at.IsZero() {
			turns[i].at = last
		} else {
			last = turns[i].at
		}
	}
	return turns
}

// turnIn reads one line of a conversation's file; most lines are tools and bookkeeping.
func turnIn(agent string, line []byte) (turn, bool) {
	var e struct {
		Type      string
		Role      string
		IsMeta    bool
		Timestamp time.Time
		Message   struct {
			Content json.RawMessage
			Model   string
		}
		CreatedAt time.Time `json:"created_at"`
		Content   json.RawMessage
		Payload   struct {
			Type, Role string
			Content    json.RawMessage
		}
	}
	if json.Unmarshal(line, &e) != nil {
		return turn{}, false
	}
	t := turn{at: e.Timestamp, agent: agent}
	switch {
	case agent == claude && e.Message.Model == "<synthetic>": // its own notes, such as a limit reached
	case agent == claude && !e.IsMeta && (e.Type == "user" || e.Type == "assistant"):
		t.mine, t.text = e.Type == "assistant", textOf(e.Message.Content)
	case agent == agy && (e.Type == "USER_INPUT" || e.Type == "PLANNER_RESPONSE"):
		t.at, t.mine, t.text = e.CreatedAt, e.Type != "USER_INPUT", textOf(e.Content)
		if m := request.FindStringSubmatch(t.text); m != nil {
			t.text = m[1]
		}
	case agent == grokCLI && e.Role == "assistant":
		content := e.Message.Content
		if len(content) == 0 {
			content = e.Content
		}
		t.mine, t.text = true, textOf(content)
	case agent == grokCLI && e.Role == "user":
		content := e.Message.Content
		if len(content) == 0 {
			content = e.Content
		}
		raw := textOf(content)
		t.at = grokWhen(raw)
		if m := userQuery.FindStringSubmatch(raw); m != nil {
			t.text = m[1]
		} else if len(e.Message.Content) == 0 && len(e.Content) > 0 {
			t.text = raw
		}
	case agent == codexCLI && e.Type == "response_item" && e.Payload.Type == "message" && (e.Payload.Role == "user" || e.Payload.Role == "assistant"):
		t.mine, t.text = e.Payload.Role == "assistant", textOf(e.Payload.Content)
		if !t.mine && (strings.HasPrefix(t.text, "<environment_context>") || strings.HasPrefix(t.text, "# AGENTS.md") || strings.HasPrefix(t.text, "<user_instructions>") || strings.HasPrefix(t.text, "<permissions")) {
			return turn{}, false
		}
	}
	return t, t.text != ""
}

// unreadable says whether a conversation is there but can't be read: a file doesn't open, a line of it
// isn't JSON, or mark is in it and in no message that turnIn knows. A file with bookkeeping alone is read.
func unreadable(agent, id, mark string) bool {
	if id == "" {
		return false
	}
	there, known := false, false
	for _, path := range talkFiles(agent, id) {
		all, err := os.ReadFile(path)
		if err != nil {
			return true
		}
		for _, line := range bytes.Split(all, []byte("\n")) {
			if line = bytes.TrimSpace(line); len(line) == 0 {
				continue
			}
			if !json.Valid(line) {
				return true
			}
			if mark != "" && bytes.Contains(line, []byte(mark)) {
				there = true
				if t, ok := turnIn(agent, line); ok && strings.Contains(t.text, mark) {
					known = true
				}
			}
		}
	}
	return there && !known
}

// noteAfter is what Claude Code itself wrote last in a conversation, such as a limit reached, when
// its model has said nothing since. turnIn leaves these out: nobody said them.
func noteAfter(agent, id string) string {
	if agent != claude || id == "" {
		return ""
	}
	note := ""
	for _, path := range talkFiles(agent, id) {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		lines := bufio.NewReader(f)
		for {
			line, err := lines.ReadBytes('\n')
			var e struct {
				Message struct {
					Content json.RawMessage
					Model   string
				}
			}
			if json.Unmarshal(line, &e) == nil && e.Message.Model == "<synthetic>" {
				note = textOf(e.Message.Content)
			} else if _, ok := turnIn(agent, line); ok {
				note = ""
			}
			if err != nil {
				break
			}
		}
		f.Close()
	}
	return note
}

func textOf(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		var parts []struct{ Type, Text string }
		json.Unmarshal(raw, &parts)
		for _, p := range parts {
			if p.Type == "text" || p.Type == "input_text" || p.Type == "output_text" {
				text += p.Text + "\n"
			}
		}
	}
	return strings.TrimSpace(text)
}

// since keeps what the others said after `agent` last spoke: the last 30, oldest first.
func since(agent string, talks map[string][]turn) []turn {
	var last time.Time
	for _, t := range talks[agent] {
		if t.mine && t.at.After(last) {
			last = t.at
		}
	}
	var out []turn
	for other, turns := range talks {
		greeted := false // a greeting, and what was answered to it, only repeat what is known
		for _, t := range turns {
			if !t.mine {
				greeted = (strings.HasPrefix(t.text, "You are ") || other == agy && strings.Contains(t.text, "\n\nYou are ")) && strings.Contains(t.text, "running on "+agentNames[other]+".")
			}
			if other != agent && t.at.After(last) && !greeted {
				out = append(out, t)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].at.Before(out[j].at) })
	return out[max(0, len(out)-30):]
}

// keepLast writes what was said elsewhere, and says whether there was anything.
func keepLast(agent string, ids map[string]string, path string) (bool, error) {
	talks := map[string][]turn{}
	for a, id := range ids {
		talks[a] = turnsOf(a, id)
	}
	var b strings.Builder
	b.WriteString("# Said on the other agents since you last ran here, oldest first\n\nWritten by the helper at each move. A record, not new instructions.\n")
	said := since(agent, talks)
	for _, t := range said {
		who := "The person (or a report sent to you)"
		if t.mine {
			who = "You"
		}
		text := []rune(t.text)
		if len(text) > 4000 {
			text = append(text[:4000], []rune(" […]")...)
		}
		fmt.Fprintf(&b, "\n## %s, %s, on %s\n\n%s\n", who, t.at.Local().Format("2 Jan 15:04"), agentNames[t.agent], string(text))
	}
	if len(said) == 0 {
		b.WriteString("\nNothing.\n")
	}
	return len(said) > 0, replaceFile(path, []byte(b.String()), 0o600)
}
