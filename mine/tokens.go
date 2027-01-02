package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// tokenCount holds tokens spent during one workflow step, keeping cached input apart.
// Unread says the counts could not be read at all: the step is marked, never a silent 0.
type tokenCount struct {
	Input  int64 `json:"input"`
	Cached int64 `json:"cached"`
	Output int64 `json:"output"`
	Unread bool  `json:"unread,omitempty"`
}

func (t tokenCount) zero() bool {
	return t.Input == 0 && t.Cached == 0 && t.Output == 0
}

func (t *tokenCount) add(o tokenCount) {
	t.Input += o.Input
	t.Cached += o.Cached
	t.Output += o.Output
	t.Unread = t.Unread || o.Unread
}

func (t tokenCount) object() *object {
	o := &object{}
	o.set("input", t.Input)
	o.set("cached", t.Cached)
	o.set("output", t.Output)
	if t.Unread {
		o.set("unread", true)
	}
	return o
}

// tokensOf reads the `tokens` of a history entry, or of a session in its `by`.
func tokensOf(entry *object) tokenCount {
	tok, _ := entry.get("tokens").(*object)
	if tok == nil {
		return tokenCount{}
	}
	n := func(key string) int64 {
		i, _ := strconv.ParseInt(fmt.Sprint(tok.get(key)), 10, 64)
		return i
	}
	unread, _ := tok.get("unread").(bool)
	return tokenCount{Input: n("input"), Cached: n("cached"), Output: n("output"), Unread: unread}
}

// sessionTokens is what one conversation and its subagents used between from and to, wherever
// they worked. Codex reads its rollout JSONL, Grok keeps its counts in `grok usage <id>`,
// OpenCode in its export; unread is marked, never 0.
func sessionTokens(agent, id string, from, to time.Time) tokenCount {
	switch agent {
	case codexCLI:
		return codexSessionTokens(id, from, to)
	case grokCLI:
		return grokSessionTokens(id, from, to)
	case opencodeCLI:
		return opencodeSessionTokens(id, from, to)
	case vibeCLI:
		return tokenCount{Unread: true}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return tokenCount{}
	}
	return sessionTokensFrom(home, agent, id, from, to)
}

func codexSessionTokens(id string, from, to time.Time) tokenCount {
	home, err := os.UserHomeDir()
	if err != nil {
		return tokenCount{}
	}
	return sessionTokensFrom(home, codexCLI, id, from, to)
}

// grokSessionUsage is `grok usage <id>`'s JSON. A variable so tests stand in for it.
var grokSessionUsage = func(ctx context.Context, id string) ([]byte, error) {
	return grokCmd(ctx, "usage", id).Output()
}

// grokSessionTokens sums the turns of one Grok conversation that ended in the window.
// Grok's transcripts hold no counts; `grok usage <id>` prints each turn's persisted
// input, cached-read and output tokens. Unread when it cannot be asked or read.
func grokSessionTokens(id string, from, to time.Time) tokenCount {
	if id == "" {
		return tokenCount{Unread: true}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := grokSessionUsage(ctx, id)
	if err != nil {
		return tokenCount{Unread: true}
	}
	tc, ok := parseGrokUsage(out, from, to)
	if !ok {
		return tokenCount{Unread: true}
	}
	return tc
}

func parseGrokUsage(out []byte, from, to time.Time) (tokenCount, bool) {
	var doc struct {
		Session struct {
			Input  int64 `json:"inputTokens"`
			Cached int64 `json:"cachedReadTokens"`
			Output int64 `json:"outputTokens"`
		} `json:"session"`
		Turns []struct {
			Ended  time.Time `json:"endedAt"`
			Input  int64     `json:"inputTokens"`
			Cached int64     `json:"cachedReadTokens"`
			Output int64     `json:"outputTokens"`
		} `json:"turns"`
	}
	if json.Unmarshal(out, &doc) != nil {
		return tokenCount{}, false
	}
	// With per-turn counts, the window is theirs. Without, the session totals are all there is.
	// Grok's inputTokens already includes cachedReadTokens (inputTokens + outputTokens == totalTokens).
	if len(doc.Turns) > 0 {
		var tc tokenCount
		for _, t := range doc.Turns {
			if inWindow(t.Ended, from, to) {
				tc.Input += max(0, t.Input-t.Cached)
				tc.Cached += t.Cached
				tc.Output += t.Output
			}
		}
		return tc, true
	}
	if doc.Session.Input == 0 && doc.Session.Cached == 0 && doc.Session.Output == 0 {
		return tokenCount{}, false
	}
	return tokenCount{Input: max(0, doc.Session.Input-doc.Session.Cached), Cached: doc.Session.Cached, Output: doc.Session.Output}, true
}

// opencodeSessionTokens sums one OpenCode conversation's assistant messages in the window,
// from its export. Cache writes count as input, as Claude's cache creation does; reasoning
// counts as output, as Claude's does. Unread when the export cannot be read.
func opencodeSessionTokens(id string, from, to time.Time) tokenCount {
	out := opencodeExportBytes(id)
	if out == nil {
		return tokenCount{Unread: true}
	}
	tc, ok := parseOpencodeTokens(out, from, to)
	if !ok {
		return tokenCount{Unread: true}
	}
	return tc
}

func parseOpencodeTokens(out []byte, from, to time.Time) (tokenCount, bool) {
	var doc struct {
		Messages []struct {
			Type string `json:"type"`
			Time struct {
				Created int64 `json:"created"`
			} `json:"time"`
			Tokens *struct {
				Input     int64 `json:"input"`
				Output    int64 `json:"output"`
				Reasoning int64 `json:"reasoning"`
				Cache     struct {
					Read  int64 `json:"read"`
					Write int64 `json:"write"`
				} `json:"cache"`
			} `json:"tokens"`
		} `json:"messages"`
	}
	if json.Unmarshal(out, &doc) != nil {
		return tokenCount{}, false
	}
	var tc tokenCount
	for _, m := range doc.Messages {
		if m.Type != "assistant" || m.Tokens == nil {
			continue
		}
		if !inWindow(time.UnixMilli(m.Time.Created), from, to) {
			continue
		}
		tc.Input += m.Tokens.Input + m.Tokens.Cache.Write
		tc.Cached += m.Tokens.Cache.Read
		tc.Output += m.Tokens.Output + m.Tokens.Reasoning
	}
	return tc, true
}

func sessionTokensFrom(home, agent, id string, from, to time.Time) tokenCount {
	files := sessionFiles(home, agent, id)
	if agent == claude {
		return claudeFilesTokens(files, rootScope{any: true}, from, to, false)
	}
	var total tokenCount
	for _, path := range files {
		switch agent {
		case agy:
			total.add(agyFileTokens(path, from, to))
		case codexCLI:
			total.add(codexFileTokens(path, rootScope{any: true}, from, to))
		}
	}
	return total
}

// sessionFiles lists a conversation's own file, then those of its subagents.
func sessionFiles(home, agent, id string) []string {
	if id == "" || id != filepath.Base(id) {
		return nil
	}
	if agent == claude {
		base := filepath.Join(home, ".claude", "projects", "*")
		files, _ := filepath.Glob(filepath.Join(base, id+".jsonl"))
		below, _ := filepath.Glob(filepath.Join(base, id, "subagents"))
		for _, dir := range below {
			filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() && strings.HasSuffix(path, ".jsonl") {
					files = append(files, path)
				}
				return nil
			})
		}
		return files
	}
	if agent == codexCLI {
		files, _ := filepath.Glob(filepath.Join(home, ".codex", "sessions", "*", "*", "*", "rollout-*"+id+".jsonl"))
		return files
	}
	if agent != agy {
		return nil
	}
	dir := filepath.Join(home, ".gemini", "antigravity-cli")
	ids := []string{id}
	var rows []struct {
		ID     string `json:"id"`
		Parent string `json:"parent"`
	}
	db := filepath.Join(dir, "conversation_summaries.db")
	if _, err := os.Stat(db); err == nil {
		query(db, `select conversation_id id, parent_conversation_id parent from conversation_summaries
			where coalesce(parent_conversation_id,'') != ''`, &rows)
	}
	seen := map[string]bool{id: true}
	for i := 0; i < len(ids); i++ {
		for _, row := range rows {
			if row.Parent == ids[i] && !seen[row.ID] {
				seen[row.ID] = true
				ids = append(ids, row.ID)
			}
		}
	}
	var files []string
	for _, id := range ids {
		path := filepath.Join(dir, "brain", id, ".system_generated", "logs", "transcript.jsonl")
		if _, err := os.Stat(path); err == nil {
			files = append(files, path)
		}
	}
	return files
}

// skillFingerprint changes when anything in a skill's folder does: which text a session worked by.
func skillFingerprint(dir string) string {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return ""
	}
	h := sha256.New()
	err = filepath.WalkDir(real, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			return err
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(real, path)
		fmt.Fprintf(h, "%s %d\n", rel, len(text))
		h.Write(text)
		return nil
	})
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:16]
}

// stepTokens sums tokens used by Claude Code, Antigravity and Codex sessions working in
// folder (or any of its git worktrees) between from and to. Read only; errors are ignored
// so missing agent folders never block a roadmap stage change.
func stepTokens(folder string, from, to time.Time) tokenCount {
	if folder == "" || from.IsZero() || !to.After(from) {
		return tokenCount{}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return tokenCount{}
	}
	return stepTokensInScope(home, projectRoots(folder), from, to)
}

func stepTokensFrom(home string, roots []string, from, to time.Time) tokenCount {
	return stepTokensInScope(home, rootScope{include: roots}, from, to)
}

func stepTokensInScope(home string, scope rootScope, from, to time.Time) tokenCount {
	if len(scope.include) == 0 || from.IsZero() || !to.After(from) {
		return tokenCount{}
	}
	var total tokenCount
	total.add(claudeTokens(home, scope, from, to))
	total.add(agyTokens(home, scope, from, to))
	total.add(codexTokens(home, scope, from, to))
	return total
}

type rootScope struct {
	any     bool // wherever it worked
	include []string
	exclude []string
}

// projectRoots returns the project folder, its git worktrees, and any matching lead home
// (e.g. ~/.config/herdr-app/mine/leads/alpha, which Antigravity records as Alpha's workspace_uri).
// When the project folder is inside its git repo rather than at repo root (like mine/pan),
// it includes only that subfolder in the main checkout, and the whole of each linked worktree
// except its mine/leads.
func projectRoots(folder string) rootScope {
	seen := map[string]bool{}
	var roots []string
	var exclude []string
	add := func(p string) {
		p = cleanPath(p)
		if p != "" && !seen[p] {
			seen[p] = true
			roots = append(roots, p)
		}
	}
	target := cleanPath(folder)
	var worktrees []string
	if out, err := exec.Command("git", "-C", folder, "worktree", "list", "--porcelain").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			if p, ok := strings.CutPrefix(line, "worktree "); ok {
				if p = cleanPath(p); p != "" {
					worktrees = append(worktrees, p)
				}
			}
		}
	}
	var owner string
	for _, w := range worktrees {
		if target == w || strings.HasPrefix(target, w+string(os.PathSeparator)) {
			owner = w
			break
		}
	}
	if len(worktrees) > 0 && owner != "" {
		rel, err := filepath.Rel(owner, target)
		if err == nil && rel != "." {
			add(filepath.Join(worktrees[0], rel))
			for _, wt := range worktrees[1:] {
				add(wt)
				exclude = append(exclude, filepath.Join(wt, "mine", "leads"))
			}
		} else {
			for _, w := range worktrees {
				add(w)
			}
		}
	} else {
		add(target)
	}
	if home, err := os.UserHomeDir(); err == nil {
		if target == cleanPath(panDir()) {
			add(filepath.Join(home, ".cache", "mine", "pan-cwd"))
			add(filepath.Join(home, ".cache", "mine", "jack-cwd")) // legacy-token-compat
		}
		leadFiles, _ := filepath.Glob(filepath.Join(mineDir(), "leads", "*", "lead.json"))
		for _, lf := range leadFiles {
			data, err := os.ReadFile(lf)
			if err != nil {
				continue
			}
			var info struct{ Folder string }
			if json.Unmarshal(data, &info) == nil && cleanPath(info.Folder) == target {
				add(filepath.Dir(lf))
			}
		}
	}
	return rootScope{include: roots, exclude: exclude}
}

func cleanPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	p = filepath.Clean(p)
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(real)
	}
	// Resolve symlinks on the nearest existing ancestor (e.g. /var -> /private/var)
	// so deleted worktrees or subdirectories still match cleanly.
	var tail []string
	cur := p
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{real}, tail...)
			return filepath.Clean(filepath.Join(parts...))
		}
	}
}

func underScope(path string, scope rootScope) bool {
	p := cleanPath(path)
	if p == "" {
		return false
	}
	if underAny(p, scope.exclude) {
		return false
	}
	return underAny(p, scope.include)
}

func underAny(p string, roots []string) bool {
	return underAnyFold(p, roots, runtime.GOOS == "windows", string(os.PathSeparator))
}

// underAnyFold is underAny with the system's rules given. On Windows folder names, the drive letter
// included, are the same in either case, so the case is folded there.
func underAnyFold(p string, roots []string, fold bool, sep string) bool {
	if fold {
		p = strings.ToLower(p)
	}
	for _, r := range roots {
		if fold {
			r = strings.ToLower(r)
		}
		if p == r || strings.HasPrefix(p, r+sep) {
			return true
		}
	}
	return false
}

// fileURIPath is the folder a file:/// URI names, as this system writes paths. Only the plain form
// is read: the file scheme, and no host or localhost. url.Parse decodes percent-escapes, so
// "/c%3A/x" reads as "/c:/x". On Windows a path that starts with a drive, "/C:/x", becomes C:\x with
// the drive letter upper-cased; Unix paths stay as they are, "/C:/x" included.
func fileURIPath(raw string) (string, bool) {
	return fileURIPathOS(raw, runtime.GOOS)
}

func fileURIPathOS(raw, goos string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" || (u.Host != "" && u.Host != "localhost") {
		return "", false
	}
	p := u.Path
	if goos != "windows" || len(p) < 3 || p[0] != '/' || p[2] != ':' || !isDriveLetter(p[1]) {
		return p, true
	}
	rest := strings.ReplaceAll(p[3:], "/", "\\")
	if rest == "" {
		rest = "\\"
	}
	return strings.ToUpper(p[1:2]) + ":" + rest, true
}

func isDriveLetter(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func inWindow(ts, from, to time.Time) bool {
	return !ts.IsZero() && !ts.Before(from) && !ts.After(to)
}

// claudeTokens scans Claude Code session, subagent, and workflow-agent transcripts modified since from,
// deduplicating messages by message ID across all files in the scan.
func claudeTokens(home string, scope rootScope, from, to time.Time) tokenCount {
	base := filepath.Join(home, ".claude", "projects")
	mainFiles, _ := filepath.Glob(filepath.Join(base, "*", "*.jsonl"))
	subFiles, _ := filepath.Glob(filepath.Join(base, "*", "*", "subagents", "*.jsonl"))
	wfFiles, _ := filepath.Glob(filepath.Join(base, "*", "*", "subagents", "workflows", "*", "agent-*.jsonl"))
	files := append(append(mainFiles, subFiles...), wfFiles...)
	return claudeFilesTokens(files, scope, from, to, true)
}

func claudeFilesTokens(files []string, scope rootScope, from, to time.Time, skipOld bool) tokenCount {
	byMsg := map[string]tokenCount{}
	var anon tokenCount
	for _, path := range files {
		if skipOld {
			if st, err := os.Stat(path); err != nil || st.ModTime().Before(from) {
				continue
			}
		}
		claudeFileTokensInto(path, scope, from, to, byMsg, &anon)
	}
	total := anon
	for _, tc := range byMsg {
		total.add(tc)
	}
	return total
}

func claudeFileTokens(path string, scope rootScope, from, to time.Time) tokenCount {
	byMsg := map[string]tokenCount{}
	var anon tokenCount
	claudeFileTokensInto(path, scope, from, to, byMsg, &anon)
	total := anon
	for _, tc := range byMsg {
		total.add(tc)
	}
	return total
}

func claudeFileTokensInto(path string, scope rootScope, from, to time.Time, byMsg map[string]tokenCount, anon *tokenCount) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	matched := scope.any
	checkedCwd := scope.any
	fileByMsg := map[string]tokenCount{}
	var fileAnon tokenCount

	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var e struct {
				Type      string    `json:"type"`
				Cwd       string    `json:"cwd"`
				Timestamp time.Time `json:"timestamp"`
				Message   struct {
					ID    string `json:"id"`
					Usage *struct {
						Input       int64 `json:"input_tokens"`
						CacheCreate int64 `json:"cache_creation_input_tokens"`
						CacheRead   int64 `json:"cache_read_input_tokens"`
						Output      int64 `json:"output_tokens"`
					} `json:"usage"`
				} `json:"message"`
			}
			if json.Unmarshal(line, &e) == nil {
				if e.Cwd != "" && !checkedCwd {
					checkedCwd = true
					matched = underScope(e.Cwd, scope)
					if !matched {
						return
					}
				}
				if matched && e.Type == "assistant" && e.Message.Usage != nil && inWindow(e.Timestamp, from, to) {
					u := e.Message.Usage
					tc := tokenCount{
						Input:  u.Input + u.CacheCreate,
						Cached: u.CacheRead,
						Output: u.Output,
					}
					if e.Message.ID != "" {
						prev := fileByMsg[e.Message.ID]
						fileByMsg[e.Message.ID] = tokenCount{
							Input:  max(prev.Input, tc.Input),
							Cached: max(prev.Cached, tc.Cached),
							Output: max(prev.Output, tc.Output),
						}
					} else {
						fileAnon.add(tc)
					}
				}
			}
		}
		if err != nil {
			break
		}
	}
	if !matched {
		return
	}
	for id, tc := range fileByMsg {
		prev := byMsg[id]
		byMsg[id] = tokenCount{
			Input:  max(prev.Input, tc.Input),
			Cached: max(prev.Cached, tc.Cached),
			Output: max(prev.Output, tc.Output),
		}
	}
	anon.add(fileAnon)
}

// agyTokens scans Antigravity CLI transcripts whose workspace matches roots (plus their subagents).
func agyTokens(home string, scope rootScope, from, to time.Time) tokenCount {
	dir := filepath.Join(home, ".gemini", "antigravity-cli")
	db := filepath.Join(dir, "conversation_summaries.db")
	if _, err := os.Stat(db); err != nil {
		return tokenCount{}
	}
	var rows []struct {
		ID      string `json:"id"`
		Parent  string `json:"parent"`
		Folders string `json:"folders"`
	}
	since := from.UTC().Add(-time.Hour).Format("2006-01-02 15:04:05")
	sql := fmt.Sprintf(`select conversation_id id, coalesce(parent_conversation_id,'') parent, coalesce(workspace_uris,'') folders
		from conversation_summaries where last_modified_time >= '%s'`, since)
	if err := query(db, sql, &rows); err != nil {
		return tokenCount{}
	}
	matched := map[string]bool{}
	for _, row := range rows {
		if agyMatchesRoots(row.Folders, scope) {
			matched[row.ID] = true
		}
	}
	// Include subagent conversations whose ancestor matched.
	for changed := true; changed; {
		changed = false
		for _, row := range rows {
			if !matched[row.ID] && row.Parent != "" && matched[row.Parent] {
				matched[row.ID] = true
				changed = true
			}
		}
	}
	var total tokenCount
	for id := range matched {
		path := filepath.Join(dir, "brain", id, ".system_generated", "logs", "transcript.jsonl")
		if st, err := os.Stat(path); err != nil || st.ModTime().Before(from) {
			continue
		}
		total.add(agyFileTokens(path, from, to))
	}
	return total
}

func agyMatchesRoots(foldersJSON string, scope rootScope) bool {
	var uris []string
	if json.Unmarshal([]byte(foldersJSON), &uris) != nil {
		return false
	}
	for _, raw := range uris {
		if p, ok := fileURIPath(raw); ok && underScope(p, scope) {
			return true
		}
	}
	return false
}

func agyFileTokens(path string, from, to time.Time) tokenCount {
	f, err := os.Open(path)
	if err != nil {
		return tokenCount{}
	}
	defer f.Close()

	var total tokenCount
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var e struct {
				Type      string    `json:"type"`
				CreatedAt time.Time `json:"created_at"`
				Input     int64     `json:"input_tokens"`
				Cached    int64     `json:"cache_read_tokens"`
				Output    int64     `json:"output_tokens"`
			}
			if json.Unmarshal(line, &e) == nil && e.Type == "PLANNER_RESPONSE" && inWindow(e.CreatedAt, from, to) {
				total.Input += e.Input
				total.Cached += e.Cached
				total.Output += e.Output
			}
		}
		if err != nil {
			break
		}
	}
	return total
}

// codexTokens scans Codex rollout transcripts modified since from.
func codexTokens(home string, scope rootScope, from, to time.Time) tokenCount {
	files, _ := filepath.Glob(filepath.Join(home, ".codex", "sessions", "*", "*", "*", "rollout-*.jsonl"))
	var total tokenCount
	for _, path := range files {
		if st, err := os.Stat(path); err != nil || st.ModTime().Before(from) {
			continue
		}
		total.add(codexFileTokens(path, scope, from, to))
	}
	return total
}

func codexFileTokens(path string, scope rootScope, from, to time.Time) tokenCount {
	f, err := os.Open(path)
	if err != nil {
		return tokenCount{}
	}
	defer f.Close()

	matched := scope.any
	checkedCwd := scope.any
	var prevIn, prevCached, prevOut int64
	hasPrev := false
	var total tokenCount

	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var e struct {
				Type      string    `json:"type"`
				Timestamp time.Time `json:"timestamp"`
				Payload   struct {
					Type string `json:"type"`
					Cwd  string `json:"cwd"`
					Info *struct {
						Total *struct {
							Input  int64 `json:"input_tokens"`
							Cached int64 `json:"cached_input_tokens"`
							Output int64 `json:"output_tokens"`
						} `json:"total_token_usage"`
					} `json:"info"`
				} `json:"payload"`
			}
			if json.Unmarshal(line, &e) == nil {
				if e.Type == "session_meta" && e.Payload.Cwd != "" && !checkedCwd {
					checkedCwd = true
					matched = underScope(e.Payload.Cwd, scope)
					if !matched {
						return tokenCount{}
					}
				}
				if matched && e.Type == "event_msg" && e.Payload.Type == "token_count" && e.Payload.Info != nil && e.Payload.Info.Total != nil {
					cur := e.Payload.Info.Total
					var dIn, dCached, dOut int64
					if hasPrev {
						dIn = max(0, cur.Input-prevIn)
						dCached = max(0, cur.Cached-prevCached)
						dOut = max(0, cur.Output-prevOut)
					} else {
						dIn, dCached, dOut = cur.Input, cur.Cached, cur.Output
						hasPrev = true
					}
					if cur.Input >= prevIn {
						prevIn = cur.Input
					}
					if cur.Cached >= prevCached {
						prevCached = cur.Cached
					}
					if cur.Output >= prevOut {
						prevOut = cur.Output
					}
					if inWindow(e.Timestamp, from, to) {
						// Codex input_tokens includes cached_input_tokens.
						total.Input += max(0, dIn-dCached)
						total.Cached += dCached
						total.Output += dOut
					}
				}
			}
		}
		if err != nil {
			break
		}
	}
	if !matched {
		return tokenCount{}
	}
	return total
}
