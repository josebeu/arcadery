package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Mistral Vibe runs Pan and the shepherds. Runner steps never run on it: what its screen looks
// like at a question, and how a verdict is read there, isn't known yet, so they fall back.

// vibeID is this sitter's Vibe conversation, kept in its home. Delete the file for a fresh one.
func vibeID(home string) (string, error) {
	return panSession(filepath.Join(home, ".vibe-session"))
}

// vibeRoleDir holds the AGENTS.md a sitter's role is loaded from, outside ~/.config/herdr-app.
func (s sitter) vibeRoleDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".cache", "mine", "vibe-roles", filepath.Base(filepath.Clean(s.home))), nil
}

// vibeRole writes the role where Vibe reads it at every start, so it outlives a compaction.
func (s sitter) vibeRole() (string, error) {
	dir, err := s.vibeRoleDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	text := s.roleText
	if text == "" {
		text = s.agyRoleText // a shepherd's orchestrator.md and ROLE.md
	}
	return dir, replaceFile(filepath.Join(dir, "AGENTS.md"), []byte(strings.TrimSpace(text)+"\n"), 0o600)
}

// vibeArgs: smart-approve asks before a risky step. --trust counts for this start alone and skips
// the trust question. A new conversation takes our id, and --resume finds it from any folder.
func (s sitter) vibeArgs(id string, fresh bool) []string {
	args := []string{"--approval-policy", "smart-approve", "--trust"}
	if s.home != panDir() {
		if dir, err := s.vibeRoleDir(); err == nil {
			args = append(args, "--add-dir", dir)
		}
	}
	if fresh {
		return append(args, "--session-id", id)
	}
	return append(args, "--resume", id)
}

// vibeTurns reads a conversation from Vibe's own store: saved messages are in chunks, the newest
// still in the journal. The same message can be in both. Read only.
func vibeTurns(id string) []turn {
	if id == "" || id != filepath.Base(id) {
		return nil
	}
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".vibe", "logs", "session", "unified", id)
	chunks, _ := filepath.Glob(filepath.Join(dir, "chunks", "*.json"))
	journal, _ := filepath.Glob(filepath.Join(dir, "journal", "*.jsonl"))
	said := map[string]turn{}
	for _, path := range append(chunks, journal...) {
		text, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		lines := [][]byte{text}
		if strings.HasSuffix(path, ".jsonl") {
			lines = bytes.Split(text, []byte("\n"))
		}
		for _, line := range lines {
			var v any
			if json.Unmarshal(line, &v) == nil {
				vibeMessages(v, said)
			}
		}
	}
	turns := make([]turn, 0, len(said))
	for _, t := range said {
		turns = append(turns, t)
	}
	sort.Slice(turns, func(i, j int) bool { return turns[i].at.Before(turns[j].at) })
	return turns
}

// vibeMessages collects what was said, wherever it sits in one record; tools and reasoning aren't.
func vibeMessages(v any, said map[string]turn) {
	switch v := v.(type) {
	case []any:
		for _, x := range v {
			vibeMessages(x, said)
		}
	case map[string]any:
		role, _ := v["role"].(string)
		id, _ := v["id"].(string)
		at, _ := v["createdAt"].(float64)
		if v["type"] != "message" || id == "" || role != "user" && role != "assistant" {
			for _, x := range v {
				vibeMessages(x, said)
			}
			return
		}
		raw, _ := json.Marshal(v["content"])
		if text := textOf(raw); text != "" && len(text) >= len(said[id].text) {
			said[id] = turn{at: time.UnixMilli(int64(at)), agent: vibeCLI, mine: role == "assistant", text: text}
		}
	}
}

// vibeTalked says the conversation was saved, so it can be resumed. A new id has not been.
func vibeTalked(id string) bool { return len(vibeTurns(id)) > 0 }
