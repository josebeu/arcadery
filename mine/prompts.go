package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type promptReport struct {
	WindowDays  int             `json:"windowDays"`
	GeneratedAt string          `json:"generatedAt"`
	Harnesses   []harnessPrompt `json:"harnesses"`
}

type harnessPrompt struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Turns       int    `json:"turns"`
	Sessions    int    `json:"sessions"`
	AvgPrompt   int64  `json:"avgPrompt"`
	MedPrompt   int64  `json:"medPrompt"`
	AvgUncached int64  `json:"avgUncached"`
	AvgCached   int64  `json:"avgCached"`
	CacheHit    int    `json:"cacheHit"`
}

type promptSample struct {
	uncached int64
	cached   int64
}

const (
	defaultPromptDays = 7
	promptCacheTTL    = 30 * time.Second
	promptExecTimeout = 2 * time.Second
	promptTotalBudget = 4 * time.Second
)

// Test hooks for Grok / OpenCode CLI queries (skipped cleanly if binary not on PATH).
var (
	promptGrokQuery = func(ctx context.Context, id string) ([]byte, error) {
		path, err := exec.LookPath("grok")
		if err != nil {
			return nil, err
		}
		return exec.CommandContext(ctx, path, "usage", id).Output()
	}
	promptOpencodeQuery = func(ctx context.Context, id string) ([]byte, error) {
		path, err := exec.LookPath("opencode")
		if err != nil {
			return nil, err
		}
		return exec.CommandContext(ctx, path, "session", "export", id).Output()
	}
)

func promptsCmd(args []string) error {
	days := defaultPromptDays
	fresh := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--fresh":
			fresh = true
		case "--days":
			if i+1 >= len(args) {
				return fmt.Errorf("usage: arcadery prompts [--days N] [--fresh]")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 || n > 365 {
				return fmt.Errorf("--days must be an integer between 1 and 365")
			}
			days = n
		default:
			return fmt.Errorf("usage: arcadery prompts [--days N] [--fresh]")
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	now := time.Now()
	report, err := loadPromptReport(home, days, fresh, now)
	if err != nil {
		return err
	}
	out, err := json.Marshal(report)
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	return nil
}

func promptCachePath(home string, days int) string {
	return filepath.Join(home, ".cache", "mine", fmt.Sprintf("prompts-%dd.json", days))
}

func loadPromptReport(home string, days int, fresh bool, now time.Time) (promptReport, error) {
	cachePath := promptCachePath(home, days)
	if !fresh {
		if st, err := os.Stat(cachePath); err == nil && now.Sub(st.ModTime()) < promptCacheTTL {
			if raw, err := os.ReadFile(cachePath); err == nil {
				var cached promptReport
				if json.Unmarshal(raw, &cached) == nil && cached.WindowDays == days && len(cached.Harnesses) > 0 {
					return cached, nil
				}
			}
		}
	}
	report := collectPromptReport(home, days, now)
	if raw, err := json.Marshal(report); err == nil {
		_ = os.MkdirAll(filepath.Dir(cachePath), 0o700)
		_ = replaceFile(cachePath, raw, 0o600)
	}
	return report, nil
}

func collectPromptReport(home string, days int, now time.Time) promptReport {
	from := now.Add(-time.Duration(days) * 24 * time.Hour)
	claudeSamples, claudeSessions := claudePromptSamples(home, from, now)
	agySamples, agySessions := agyPromptSamples(home, from, now)
	codexSamples, codexSessions := codexPromptSamples(home, from, now)
	grokSamples, grokSessions := grokPromptSamples(home, from, now)
	openSamples, openSessions := opencodePromptSamples(home, from, now)

	return promptReport{
		WindowDays:  days,
		GeneratedAt: now.UTC().Format(time.RFC3339),
		Harnesses: []harnessPrompt{
			summarizePromptSamples(claude, agentNames[claude], claudeSessions, claudeSamples),
			summarizePromptSamples(agy, agentNames[agy], agySessions, agySamples),
			summarizePromptSamples(codexCLI, agentNames[codexCLI], codexSessions, codexSamples),
			summarizePromptSamples(grokCLI, agentNames[grokCLI], grokSessions, grokSamples),
			summarizePromptSamples(opencodeCLI, agentNames[opencodeCLI], openSessions, openSamples),
		},
	}
}

func summarizePromptSamples(key, name string, sessions int, samples []promptSample) harnessPrompt {
	h := harnessPrompt{Key: key, Name: name, Turns: len(samples), Sessions: sessions}
	if len(samples) == 0 {
		return h
	}
	totals := make([]int64, len(samples))
	var sumPrompt, sumUncached, sumCached int64
	for i, s := range samples {
		p := s.uncached + s.cached
		totals[i] = p
		sumPrompt += p
		sumUncached += s.uncached
		sumCached += s.cached
	}
	n := int64(len(samples))
	h.AvgPrompt = (sumPrompt + n/2) / n
	h.AvgUncached = (sumUncached + n/2) / n
	h.AvgCached = (sumCached + n/2) / n

	slices.Sort(totals)
	mid := len(totals) / 2
	if len(totals)%2 == 1 {
		h.MedPrompt = totals[mid]
	} else {
		h.MedPrompt = (totals[mid-1] + totals[mid] + 1) / 2
	}
	if sumPrompt > 0 {
		hit := int((sumCached*100 + sumPrompt/2) / sumPrompt)
		if hit < 0 {
			hit = 0
		}
		if hit > 100 {
			hit = 100
		}
		h.CacheHit = hit
	}
	return h
}

func claudePromptSamples(home string, from, to time.Time) ([]promptSample, int) {
	base := filepath.Join(home, ".claude", "projects")
	mainFiles, _ := filepath.Glob(filepath.Join(base, "*", "*.jsonl"))
	subFiles, _ := filepath.Glob(filepath.Join(base, "*", "*", "subagents", "*.jsonl"))
	wfFiles, _ := filepath.Glob(filepath.Join(base, "*", "*", "subagents", "workflows", "*", "agent-*.jsonl"))
	files := append(append(mainFiles, subFiles...), wfFiles...)
	byMsg := map[string]promptSample{}
	var anon []promptSample
	sessions := 0
	for _, path := range files {
		if st, err := os.Stat(path); err != nil || st.ModTime().Before(from) {
			continue
		}
		fileByMsg, fileAnon := claudeFilePromptSamplesSplit(path, from, to)
		if len(fileByMsg) > 0 || len(fileAnon) > 0 {
			sessions++
			for id, s := range fileByMsg {
				prev := byMsg[id]
				byMsg[id] = promptSample{
					uncached: max(prev.uncached, s.uncached),
					cached:   max(prev.cached, s.cached),
				}
			}
			anon = append(anon, fileAnon...)
		}
	}
	out := make([]promptSample, 0, len(byMsg)+len(anon))
	for _, s := range byMsg {
		out = append(out, s)
	}
	out = append(out, anon...)
	return out, sessions
}

func claudeFilePromptSamples(path string, from, to time.Time) []promptSample {
	byMsg, anon := claudeFilePromptSamplesSplit(path, from, to)
	out := make([]promptSample, 0, len(byMsg)+len(anon))
	for _, s := range byMsg {
		out = append(out, s)
	}
	out = append(out, anon...)
	return out
}

func claudeFilePromptSamplesSplit(path string, from, to time.Time) (map[string]promptSample, []promptSample) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil
	}
	defer f.Close()

	byMsg := map[string]promptSample{}
	var anon []promptSample
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var e struct {
				Type      string    `json:"type"`
				Timestamp time.Time `json:"timestamp"`
				Message   struct {
					ID    string `json:"id"`
					Usage *struct {
						Input       int64 `json:"input_tokens"`
						CacheCreate int64 `json:"cache_creation_input_tokens"`
						CacheRead   int64 `json:"cache_read_input_tokens"`
					} `json:"usage"`
				} `json:"message"`
			}
			if json.Unmarshal(line, &e) == nil && e.Type == "assistant" && e.Message.Usage != nil && inWindow(e.Timestamp, from, to) {
				u := e.Message.Usage
				s := promptSample{
					uncached: max(0, u.Input+u.CacheCreate),
					cached:   max(0, u.CacheRead),
				}
				if s.uncached+s.cached > 0 {
					if e.Message.ID != "" {
						prev := byMsg[e.Message.ID]
						byMsg[e.Message.ID] = promptSample{
							uncached: max(prev.uncached, s.uncached),
							cached:   max(prev.cached, s.cached),
						}
					} else {
						anon = append(anon, s)
					}
				}
			}
		}
		if err != nil {
			break
		}
	}
	return byMsg, anon
}

func agyPromptSamples(home string, from, to time.Time) ([]promptSample, int) {
	files, _ := filepath.Glob(filepath.Join(home, ".gemini", "antigravity-cli", "brain", "*", ".system_generated", "logs", "transcript.jsonl"))
	var out []promptSample
	sessions := 0
	for _, path := range files {
		if st, err := os.Stat(path); err != nil || st.ModTime().Before(from) {
			continue
		}
		got := agyFilePromptSamples(path, from, to)
		if len(got) > 0 {
			sessions++
			out = append(out, got...)
		}
	}
	return out, sessions
}

func agyFilePromptSamples(path string, from, to time.Time) []promptSample {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	var out []promptSample
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var e struct {
				Type      string    `json:"type"`
				CreatedAt time.Time `json:"created_at"`
				Input     int64     `json:"input_tokens"`
				Cached    int64     `json:"cache_read_tokens"`
			}
			if json.Unmarshal(line, &e) == nil && e.Type == "PLANNER_RESPONSE" && inWindow(e.CreatedAt, from, to) {
				s := promptSample{uncached: max(0, e.Input), cached: max(0, e.Cached)}
				if s.uncached+s.cached > 0 {
					out = append(out, s)
				}
			}
		}
		if err != nil {
			break
		}
	}
	return out
}

func codexPromptSamples(home string, from, to time.Time) ([]promptSample, int) {
	files, _ := filepath.Glob(filepath.Join(home, ".codex", "sessions", "*", "*", "*", "rollout-*.jsonl"))
	var out []promptSample
	sessions := 0
	for _, path := range files {
		if st, err := os.Stat(path); err != nil || st.ModTime().Before(from) {
			continue
		}
		got := codexFilePromptSamples(path, from, to)
		if len(got) > 0 {
			sessions++
			out = append(out, got...)
		}
	}
	return out, sessions
}

func codexFilePromptSamples(path string, from, to time.Time) []promptSample {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	var prevIn, prevCached int64
	hasPrev := false
	var out []promptSample
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var e struct {
				Type      string    `json:"type"`
				Timestamp time.Time `json:"timestamp"`
				Payload   struct {
					Type string `json:"type"`
					Info *struct {
						Total *struct {
							Input  int64 `json:"input_tokens"`
							Cached int64 `json:"cached_input_tokens"`
						} `json:"total_token_usage"`
					} `json:"info"`
				} `json:"payload"`
			}
			if json.Unmarshal(line, &e) == nil && e.Type == "event_msg" && e.Payload.Type == "token_count" && e.Payload.Info != nil && e.Payload.Info.Total != nil {
				cur := e.Payload.Info.Total
				var dIn, dCached int64
				if hasPrev {
					dIn = max(0, cur.Input-prevIn)
					dCached = max(0, cur.Cached-prevCached)
				} else {
					dIn, dCached = max(0, cur.Input), max(0, cur.Cached)
					hasPrev = true
				}
				if cur.Input >= prevIn {
					prevIn = cur.Input
				}
				if cur.Cached >= prevCached {
					prevCached = cur.Cached
				}
				if dIn > 0 && inWindow(e.Timestamp, from, to) {
					cached := min(dIn, dCached)
					out = append(out, promptSample{uncached: dIn - cached, cached: cached})
				}
			}
		}
		if err != nil {
			break
		}
	}
	return out
}

func sitterSessionIDs(home, filename string) []string {
	mDir := filepath.Join(appHomeFor(home), "mine")
	candidates := []string{filepath.Join(mDir, "pan", filename), filepath.Join(mDir, "jack", filename)} // migration-allow
	leads, _ := filepath.Glob(filepath.Join(mDir, "leads", "*", filename))
	candidates = append(candidates, leads...)
	seen := map[string]bool{}
	var ids []string
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		id := strings.TrimSpace(string(raw))
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

func querySessionsBounded(ids []string, query func(context.Context, string) ([]byte, error), parse func([]byte) []promptSample) ([]promptSample, int) {
	if len(ids) == 0 {
		return nil, 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), promptTotalBudget)
	defer cancel()

	type res struct {
		samples []promptSample
	}
	results := make([]res, len(ids))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func(idx int, sid string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			callCtx, callCancel := context.WithTimeout(ctx, promptExecTimeout)
			defer callCancel()
			raw, err := query(callCtx, sid)
			if err != nil || len(raw) == 0 {
				return
			}
			results[idx].samples = parse(raw)
		}(i, id)
	}
	wg.Wait()

	var out []promptSample
	sessions := 0
	for _, r := range results {
		if len(r.samples) > 0 {
			sessions++
			out = append(out, r.samples...)
		}
	}
	return out, sessions
}

func grokPromptSamples(home string, from, to time.Time) ([]promptSample, int) {
	ids := sitterSessionIDs(home, ".grok")
	return querySessionsBounded(ids, promptGrokQuery, func(raw []byte) []promptSample {
		return parseGrokPromptSamples(raw, from, to)
	})
}

func parseGrokPromptSamples(raw []byte, from, to time.Time) []promptSample {
	var doc struct {
		Turns []struct {
			Ended  time.Time `json:"endedAt"`
			Input  int64     `json:"inputTokens"`
			Cached int64     `json:"cachedReadTokens"`
		} `json:"turns"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return nil
	}
	var out []promptSample
	for _, t := range doc.Turns {
		if t.Input > 0 && inWindow(t.Ended, from, to) {
			cached := min(t.Input, max(0, t.Cached))
			out = append(out, promptSample{uncached: t.Input - cached, cached: cached})
		}
	}
	return out
}

func opencodePromptSamples(home string, from, to time.Time) ([]promptSample, int) {
	ids := sitterSessionIDs(home, ".opencode-session")
	return querySessionsBounded(ids, promptOpencodeQuery, func(raw []byte) []promptSample {
		return parseOpencodePromptSamples(raw, from, to)
	})
}

func parseOpencodePromptSamples(raw []byte, from, to time.Time) []promptSample {
	var doc struct {
		Messages []struct {
			Type string `json:"type"`
			Time struct {
				Created int64 `json:"created"`
			} `json:"time"`
			Tokens *struct {
				Input int64 `json:"input"`
				Cache struct {
					Read  int64 `json:"read"`
					Write int64 `json:"write"`
				} `json:"cache"`
			} `json:"tokens"`
		} `json:"messages"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return nil
	}
	var out []promptSample
	for _, m := range doc.Messages {
		if m.Type != "assistant" || m.Tokens == nil {
			continue
		}
		if !inWindow(time.UnixMilli(m.Time.Created), from, to) {
			continue
		}
		uncached := max(0, m.Tokens.Input+m.Tokens.Cache.Write)
		cached := max(0, m.Tokens.Cache.Read)
		if uncached+cached > 0 {
			out = append(out, promptSample{uncached: uncached, cached: cached})
		}
	}
	return out
}
