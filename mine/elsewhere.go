package main

// Agents that run in other apps: Orca's, and the recent chats of Codex and Antigravity.
// Everything is only read. One JSON list on stdout, newest first.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	elsewhereDays = 7  // older chats are history, not agents
	elsewhereMost = 12 // per app
)

// Outside is one agent of another app. Argv resumes it in a terminal here; without it,
// App is opened instead (and in Orca, Worktree).
type Outside struct {
	ID       string   `json:"id"`
	App      string   `json:"app"`
	Agent    string   `json:"agent"`
	Title    string   `json:"title"`
	State    string   `json:"state"`
	Updated  int64    `json:"updated"`
	Folder   string   `json:"folder,omitempty"`
	Argv     []string `json:"argv,omitempty"`
	Worktree string   `json:"worktree,omitempty"`
	// Orca's bots: the bot, the project it leads, and its chats.
	Bot     string    `json:"bot,omitempty"`
	Project string    `json:"project,omitempty"`
	Kids    []Outside `json:"kids,omitempty"`
}

// state settles what an app says: finished within a day is done, before that idle.
func state(said string, updated, now time.Time) string {
	switch said {
	case "working", "running":
		return "working"
	case "blocked", "waiting", "needs_input":
		return "blocked"
	}
	if now.Sub(updated) < 24*time.Hour {
		return "done"
	}
	return "idle"
}

func short(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 80 {
		return string(r[:79]) + "…"
	}
	return s
}

func folderIfThere(path string) string {
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		return path
	}
	return ""
}

func output(name string, args ...string) ([]byte, error) {
	ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	return exec.CommandContext(ctx, name, args...).Output()
}

func query(db, sql string, into any) error {
	sq := sqlite3Path()
	if sq == "" {
		return errors.New("sqlite3 not found")
	}
	out, err := output(sq, "-readonly", "-json", db, sql)
	if err != nil {
		// Do not fall back to immutable=1 when a non-empty WAL exists: immutable=1 ignores -wal.
		if st, walErr := os.Stat(db + "-wal"); walErr == nil && st.Size() > 0 {
			return err
		}
		// Once its app has closed, a database in WAL mode opens read-only just as a file that won't change.
		out, err = output(sq, "-readonly", "-json", (&url.URL{Scheme: "file", Path: db, RawQuery: "immutable=1"}).String(), sql)
	}
	if err != nil || len(out) == 0 {
		return err
	}
	return json.Unmarshal(out, into)
}

func parseOrca(text []byte, now time.Time) ([]Outside, error) {
	var in struct {
		Result struct {
			Agents []struct {
				ID        string `json:"orcaSessionId"`
				Agent     string `json:"agent"`
				State     string `json:"state"`
				Worktree  string `json:"worktreeId"`
				Workspace string `json:"workspace"`
				Title     string `json:"title"`
				Updated   int64  `json:"updatedAt"`
			} `json:"agents"`
		} `json:"result"`
	}
	if err := json.Unmarshal(text, &in); err != nil {
		return nil, err
	}
	var all []Outside
	for _, a := range in.Result.Agents {
		title := a.Title
		if title == "" {
			title = a.Workspace
		}
		all = append(all, Outside{ID: a.ID, App: "Orca", Agent: a.Agent, Title: short(title),
			State: state(a.State, time.UnixMilli(a.Updated), now), Updated: a.Updated, Worktree: a.Worktree})
	}
	return all, nil
}

func fromOrca(home string, now time.Time) ([]Outside, error) {
	// Asking must not start Orca.
	if !orcaRunning() {
		return nil, nil
	}
	out, err := output("orca", "agent", "list", "--json")
	if err != nil {
		return nil, err
	}
	all, err := parseOrca(out, now)
	if err != nil {
		return nil, err
	}
	chats, err := botChats(now)
	if err != nil {
		return all, err
	}
	workers, err := botWorkers(home, now)
	return underBots(all, chats, workers, now), err
}

// Codex's chats, without the ones Orca starts as workers.
func fromCodex(home string, now time.Time) ([]Outside, error) {
	dbs, _ := filepath.Glob(filepath.Join(home, ".codex", "state_*.sqlite"))
	if len(dbs) == 0 {
		return nil, nil
	}
	sort.Slice(dbs, func(i, j int) bool { return len(dbs[i]) < len(dbs[j]) || len(dbs[i]) == len(dbs[j]) && dbs[i] < dbs[j] })
	var rows []struct {
		ID, Title, Cwd string
		At             int64
	}
	err := query(dbs[len(dbs)-1], fmt.Sprintf(`select id, coalesce(nullif(name,''), title) title, cwd, recency_at at from threads
		where archived=0 and recency_at > %d and source not like '{%%' and title not like 'You are working inside Orca%%'
		order by recency_at desc limit %d`, now.AddDate(0, 0, -elsewhereDays).Unix(), elsewhereMost), &rows)
	var all []Outside
	for _, r := range rows {
		at := time.Unix(r.At, 0)
		all = append(all, Outside{ID: r.ID, App: "Codex", Agent: "codex", Title: short(r.Title), State: state("", at, now),
			Updated: at.UnixMilli(), Folder: folderIfThere(r.Cwd), Argv: []string{"codex", "resume", r.ID}})
	}
	return all, err
}

type agyRow struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	At      string `json:"at"`
	Folders string `json:"folders"`
	Status  string `json:"status"`
}

func agyOutside(r agyRow, cli bool, now time.Time) (Outside, bool) {
	at, err := time.Parse("2006-01-02 15:04:05.999999999-07:00", r.At)
	if err != nil {
		return Outside{}, false
	}
	said := ""
	if strings.HasSuffix(r.Status, "RUNNING") && now.Sub(at) < 10*time.Minute {
		said = "running"
	}
	o := Outside{ID: r.ID, App: "Antigravity", Agent: "antigravity", Title: short(r.Title), State: state(said, at, now), Updated: at.UnixMilli()}
	var uris []string
	if json.Unmarshal([]byte(r.Folders), &uris) == nil && len(uris) > 0 {
		if u, err := url.Parse(uris[0]); err == nil {
			o.Folder = folderIfThere(u.Path)
		}
	}
	if cli {
		o.Argv = []string{"agy", "--conversation=" + r.ID}
	}
	return o, true
}

// Antigravity's chats, from the app and from its terminal version, without Orca's bots.
func fromAntigravity(home string, now time.Time) ([]Outside, error) {
	var all []Outside
	seen := map[string]bool{}
	for _, dir := range []string{"antigravity-cli", "antigravity", "antigravity-ide"} {
		path := filepath.Join(home, ".gemini", dir, "conversation_summaries.db")
		if _, err := os.Stat(path); err != nil {
			continue
		}
		var rows []agyRow
		if err := query(path, fmt.Sprintf(`select conversation_id id, coalesce(nullif(title,''), preview) title, last_modified_time at, workspace_uris folders, status
			from conversation_summaries where parent_conversation_id='' and killed=0 and last_modified_time > '%s'
			and workspace_uris not like '%%/.orca/%%' and workspace_uris not like '%%/orca/acp%%' and coalesce(nullif(title,''), preview) not in ('')
			and preview not like '[%%' and preview not like 'You are working inside Orca%%'
			order by last_modified_time desc limit %d`, now.UTC().AddDate(0, 0, -elsewhereDays).Format("2006-01-02 15:04:05"), elsewhereMost), &rows); err != nil {
			continue // not every version has this table
		}
		for _, r := range rows {
			if o, ok := agyOutside(r, dir == "antigravity-cli", now); ok && !seen[r.ID] {
				seen[r.ID] = true
				all = append(all, o)
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Updated > all[j].Updated })
	return all[:min(len(all), elsewhereMost)], nil
}

func elsewhere() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	now := time.Now()
	sources := []func() ([]Outside, error){
		func() ([]Outside, error) { return fromOrca(home, now) },
		func() ([]Outside, error) { return fromCodex(home, now) },
		func() ([]Outside, error) { return fromAntigravity(home, now) },
	}
	found := make([][]Outside, len(sources))
	var wait sync.WaitGroup
	for i, read := range sources {
		wait.Add(1)
		go func() {
			defer wait.Done()
			list, err := read()
			if err != nil {
				fmt.Fprintln(os.Stderr, "mine:", err)
			}
			found[i] = list
		}()
	}
	wait.Wait()
	all := []Outside{}
	for _, list := range found {
		all = append(all, list...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Updated > all[j].Updated })
	return json.NewEncoder(os.Stdout).Encode(all)
}
