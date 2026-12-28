package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCollectPromptReportAllHarnesses(t *testing.T) {
	home := t.TempDir()
	now := time.Date(2026, 12, 27, 13, 0, 0, 0, time.UTC)
	ts := func(minsAgo int) string {
		return now.Add(-time.Duration(minsAgo) * time.Minute).Format(time.RFC3339)
	}

	// 1. Claude Code: 2 turns, one streaming-duplicated by message.id (max wins) + 1 out-of-window turn
	claudeDir := filepath.Join(home, ".claude", "projects", "demo")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	claudeJSONL := "" +
		`{"type":"assistant","timestamp":"` + ts(60) + `","message":{"id":"m1","usage":{"input_tokens":500,"cache_creation_input_tokens":500,"cache_read_input_tokens":9000}}}` + "\n" +
		`{"type":"assistant","timestamp":"` + ts(60) + `","message":{"id":"m1","usage":{"input_tokens":1000,"cache_creation_input_tokens":1000,"cache_read_input_tokens":18000}}}` + "\n" +
		`{"type":"assistant","timestamp":"` + ts(30) + `","message":{"id":"m2","usage":{"input_tokens":2000,"cache_creation_input_tokens":0,"cache_read_input_tokens":38000}}}` + "\n" +
		`{"type":"assistant","timestamp":"2026-12-01T00:00:00Z","message":{"id":"old","usage":{"input_tokens":999999,"cache_creation_input_tokens":0,"cache_read_input_tokens":0}}}` + "\n"
	if err := os.WriteFile(filepath.Join(claudeDir, "s1.jsonl"), []byte(claudeJSONL), 0o600); err != nil {
		t.Fatal(err)
	}

	// 2. Antigravity: 3 turns (odd count -> exact median)
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", "conv-1", ".system_generated", "logs")
	if err := os.MkdirAll(agyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	agyJSONL := "" +
		`{"type":"PLANNER_RESPONSE","created_at":"` + ts(40) + `","input_tokens":1000,"cache_read_tokens":9000}` + "\n" +
		`{"type":"PLANNER_RESPONSE","created_at":"` + ts(20) + `","input_tokens":2000,"cache_read_tokens":18000}` + "\n" +
		`{"type":"PLANNER_RESPONSE","created_at":"` + ts(10) + `","input_tokens":3000,"cache_read_tokens":57000}` + "\n"
	if err := os.WriteFile(filepath.Join(agyDir, "transcript.jsonl"), []byte(agyJSONL), 0o600); err != nil {
		t.Fatal(err)
	}

	// 3. Codex: cumulative total_token_usage deltas (input_tokens includes cached)
	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "27")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	codexJSONL := "" +
		`{"type":"event_msg","timestamp":"` + ts(50) + `","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":10000,"cached_input_tokens":8000}}}}` + "\n" +
		`{"type":"event_msg","timestamp":"` + ts(25) + `","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":40000,"cached_input_tokens":32000}}}}` + "\n"
	if err := os.WriteFile(filepath.Join(codexDir, "rollout-abc.jsonl"), []byte(codexJSONL), 0o600); err != nil {
		t.Fatal(err)
	}

	// 4. Grok & 5. OpenCode sitter session IDs + mocked CLI queries
	jackHome := filepath.Join(home, ".config", "herdr-app", "mine", "pan")
	if err := os.MkdirAll(jackHome, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(jackHome, ".grok"), []byte("grok-id-1\n"), 0o600)
	os.WriteFile(filepath.Join(jackHome, ".opencode-session"), []byte("oc-id-1\n"), 0o600)

	origGrok, origOpen := promptGrokQuery, promptOpencodeQuery
	defer func() { promptGrokQuery, promptOpencodeQuery = origGrok, origOpen }()
	promptGrokQuery = func(ctx context.Context, id string) ([]byte, error) {
		return []byte(`{"turns":[{"endedAt":"` + ts(15) + `","inputTokens":50000,"cachedReadTokens":40000}]}`), nil
	}
	promptOpencodeQuery = func(ctx context.Context, id string) ([]byte, error) {
		ms := now.Add(-12 * time.Minute).UnixMilli()
		payload, _ := json.Marshal(map[string]any{
			"messages": []map[string]any{
				{"type": "assistant", "time": map[string]any{"created": ms}, "tokens": map[string]any{"input": 500, "cache": map[string]any{"write": 500, "read": 9000}}},
			},
		})
		return payload, nil
	}

	rep := collectPromptReport(home, 7, now)
	byKey := map[string]harnessPrompt{}
	for _, h := range rep.Harnesses {
		byKey[h.Key] = h
	}

	// Claude: turns 20000 (2000 uncached + 18000 cached) and 40000 (2000 + 38000) -> avg 30000, med 30000, cache 56/60 = 93%
	if c := byKey[claude]; c.Turns != 2 || c.Sessions != 1 || c.AvgPrompt != 30000 || c.MedPrompt != 30000 || c.AvgUncached != 2000 || c.AvgCached != 28000 || c.CacheHit != 93 {
		t.Errorf("claude mismatch: %+v", c)
	}
	// Antigravity: turns 10000, 20000, 60000 -> avg 30000, med 20000, cache 84/90 = 93%
	if a := byKey[agy]; a.Turns != 3 || a.Sessions != 1 || a.AvgPrompt != 30000 || a.MedPrompt != 20000 || a.AvgUncached != 2000 || a.AvgCached != 28000 || a.CacheHit != 93 {
		t.Errorf("agy mismatch: %+v", a)
	}
	// Codex: deltas 10000 (2000+8000) and 30000 (6000+24000) -> avg 20000, med 20000, cache 32/40 = 80%
	if x := byKey[codexCLI]; x.Turns != 2 || x.Sessions != 1 || x.AvgPrompt != 20000 || x.MedPrompt != 20000 || x.AvgUncached != 4000 || x.AvgCached != 16000 || x.CacheHit != 80 {
		t.Errorf("codex mismatch: %+v", x)
	}
	// Grok: 1 turn 50000 (10000+40000) -> avg 50000, cache 80%
	if g := byKey[grokCLI]; g.Turns != 1 || g.Sessions != 1 || g.AvgPrompt != 50000 || g.AvgUncached != 10000 || g.AvgCached != 40000 || g.CacheHit != 80 {
		t.Errorf("grok mismatch: %+v", g)
	}
	// OpenCode: 1 turn 10000 (1000+9000) -> avg 10000, cache 90%
	if o := byKey[opencodeCLI]; o.Turns != 1 || o.Sessions != 1 || o.AvgPrompt != 10000 || o.AvgUncached != 1000 || o.AvgCached != 9000 || o.CacheHit != 90 {
		t.Errorf("opencode mismatch: %+v", o)
	}
}

func TestPromptReportEmptyAndCacheAndFresh(t *testing.T) {
	home := t.TempDir()
	now := time.Now()

	origGrok, origOpen := promptGrokQuery, promptOpencodeQuery
	defer func() { promptGrokQuery, promptOpencodeQuery = origGrok, origOpen }()
	promptGrokQuery = func(ctx context.Context, id string) ([]byte, error) { return nil, errors.New("not installed") }
	promptOpencodeQuery = func(ctx context.Context, id string) ([]byte, error) { return nil, errors.New("not installed") }

	rep, err := loadPromptReport(home, 7, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Harnesses) != 5 {
		t.Fatalf("got %d harnesses, want 5", len(rep.Harnesses))
	}
	for _, h := range rep.Harnesses {
		if h.Turns != 0 || h.AvgPrompt != 0 || h.CacheHit != 0 {
			t.Errorf("empty home had non-zero %+v", h)
		}
	}

	// Add an Antigravity turn; within TTL cached report still has 0 turns, --fresh picks it up.
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", "c2", ".system_generated", "logs")
	os.MkdirAll(agyDir, 0o755)
	os.WriteFile(filepath.Join(agyDir, "transcript.jsonl"), []byte(`{"type":"PLANNER_RESPONSE","created_at":"`+now.UTC().Format(time.RFC3339)+`","input_tokens":4000,"cache_read_tokens":16000}`+"\n"), 0o600)

	cachedRep, err := loadPromptReport(home, 7, false, now.Add(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if cachedRep.Harnesses[1].Turns != 0 {
		t.Errorf("expected cached 0 turns within TTL, got %+v", cachedRep.Harnesses[1])
	}
	freshRep, err := loadPromptReport(home, 7, true, now.Add(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if freshRep.Harnesses[1].Turns != 1 || freshRep.Harnesses[1].AvgPrompt != 20000 {
		t.Errorf("expected fresh 1 turn (20000), got %+v", freshRep.Harnesses[1])
	}
}
