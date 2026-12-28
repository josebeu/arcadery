package main

// Orca's bots are shepherds: each has chats, and a chat starts workers. Orca's own list
// shows only a bot's home chat, so the rest comes from its chat list and its records.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	chatsFresh = 3 * time.Minute // asking Orca for every bot's chats takes a second of work
	chatsMost  = 8               // per bot
)

type botChat struct {
	Bot     string `json:"bot"`
	ID      string `json:"id"`
	Title   string `json:"title"`
	Updated int64  `json:"lastActivityAt"`
	Home    bool   `json:"home"`
	Closed  bool   `json:"closed"`
}

// Every bot's chats, newest first, remembered for a few minutes.
func botChats(now time.Time) ([]botChat, error) {
	path := filepath.Join(cacheDir(), "orca", "chats.json")
	var chats []botChat
	if st, err := os.Stat(path); err == nil && now.Sub(st.ModTime()) < chatsFresh {
		if text, err := os.ReadFile(path); err == nil && json.Unmarshal(text, &chats) == nil {
			return chats, nil
		}
	}
	out, err := output("orca", "bot", "list", "--json")
	if err != nil {
		return nil, err
	}
	var bots struct {
		Result struct {
			Bots []struct {
				Name string `json:"name"`
			} `json:"bots"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &bots); err != nil {
		return nil, err
	}
	lists := make([][]botChat, len(bots.Result.Bots))
	var wait sync.WaitGroup
	for i, b := range bots.Result.Bots {
		wait.Add(1)
		go func() {
			defer wait.Done()
			var in struct {
				Result struct {
					Chats []botChat `json:"chats"`
				} `json:"result"`
			}
			if out, err := output("orca", "bot", "chats", "--bot", b.Name, "--all", "--json"); err == nil && json.Unmarshal(out, &in) == nil {
				for _, c := range in.Result.Chats {
					c.Bot = b.Name
					lists[i] = append(lists[i], c)
				}
			}
		}()
	}
	wait.Wait()
	for _, l := range lists {
		chats = append(chats, l...)
	}
	if text, err := json.Marshal(chats); err == nil && os.MkdirAll(filepath.Dir(path), 0o700) == nil {
		_ = replaceFile(path, text, 0o600)
	}
	return chats, nil
}

type workerRow struct {
	ID      string `json:"id"`
	Chat    string `json:"chat"`
	Title   string `json:"title"`
	State   string `json:"state"`
	Agent   string `json:"agent"`
	Updated string `json:"updated"`
}

// Workers started in the last days, newest first, with the chat that started each.
func botWorkers(home string, now time.Time) ([]workerRow, error) {
	db := filepath.Join(home, "Library", "Application Support", "orca", "orchestration.db")
	if _, err := os.Stat(db); err != nil {
		return nil, nil
	}
	var rows []workerRow
	err := query(db, fmt.Sprintf(`select w.dispatch_id id, coalesce(d.creator_orca_session_id, r.coordinator_orca_session_id, '') chat,
		coalesce(nullif(t.display_name,''), nullif(t.task_title,''), 'Worker') title, w.state state,
		coalesce(json_extract(w.start_options,'$.agent'),'') agent, w.updated_at updated
		from worker_dispatches w join dispatch_contexts d on d.id=w.dispatch_id join tasks t on t.id=d.task_id left join runs r on r.id=t.run_id
		where w.created_at > '%s' order by w.rowid desc`, now.UTC().AddDate(0, 0, -elsewhereDays).Format("2006-01-02 15:04:05")), &rows)
	return rows, err
}

func workerOutside(w workerRow, now time.Time) Outside {
	at, err := time.Parse(time.RFC3339, w.Updated)
	if err != nil {
		at, _ = time.Parse("2006-01-02 15:04:05", w.Updated)
	}
	o := Outside{ID: w.ID, App: "Orca", Agent: w.Agent, Title: short(w.Title), Updated: at.UnixMilli()}
	switch w.State {
	case "succeeded":
		o.State = state("", at, now)
	case "failed", "stopped", "abandoned":
		o.State = "idle"
	default:
		o.State = "working"
	}
	return o
}

// busiest is the state a parent shows: its own, unless something below works or waits.
func busiest(own string, kids []Outside) string {
	for _, want := range []string{"blocked", "working"} {
		if own == want {
			return own
		}
		for _, k := range kids {
			if k.State == want {
				return want
			}
		}
	}
	return own
}

// projectOf is the project a bot leads: the name its chats are titled after, as in
// "Alpha · Delivery exceptions run 5".
func projectOf(bot string, chats []botChat) string {
	count, best := map[string]int{}, ""
	for _, c := range chats {
		if name, _, ok := strings.Cut(c.Title, " · "); ok && c.Bot == bot {
			if count[name]++; count[name] > count[best] {
				best = name
			}
		}
	}
	return best
}

// underBots hangs each bot's chats, its agent sessions, below the bot's own row. Workers are
// their subagents: never listed, they only make the chat and the bot above them show as working.
func underBots(all []Outside, chats []botChat, workers []workerRow, now time.Time) []Outside {
	byChat, isWorker := map[string][]Outside{}, map[string]bool{}
	for _, w := range workers {
		byChat[w.Chat] = append(byChat[w.Chat], workerOutside(w, now))
		isWorker[w.Title] = true
	}
	since := now.AddDate(0, 0, -elsewhereDays).UnixMilli()
	for i := range all {
		o := &all[i]
		for _, c := range chats {
			if c.ID == o.ID {
				o.Bot = c.Bot
			}
		}
		if o.Bot == "" {
			continue
		}
		o.Project = projectOf(o.Bot, chats)
		o.State = busiest(o.State, byChat[o.ID])
		for _, c := range chats {
			if c.Bot != o.Bot || c.ID == o.ID {
				continue
			}
			s := busiest(state("", time.UnixMilli(c.Updated), now), byChat[c.ID])
			o.State = busiest(o.State, []Outside{{State: s}})
			// A worker that runs as a chat is titled after its task.
			if c.Closed || c.Updated < since || isWorker[c.Title] || len(o.Kids) == chatsMost {
				continue
			}
			title := c.Title
			if _, rest, ok := strings.Cut(title, " · "); ok {
				title = rest
			}
			if title == "" {
				title = "Chat"
			}
			o.Kids = append(o.Kids, Outside{ID: c.ID, App: "Orca", Agent: o.Agent, Title: short(title), Bot: o.Bot, State: s, Updated: c.Updated})
		}
	}
	return all
}
