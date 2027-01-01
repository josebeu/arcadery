package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTurnIn(t *testing.T) {
	for _, c := range []struct {
		agent, line, text string
		mine              bool
	}{
		{claude, `{"type":"user","timestamp":"2026-12-12T09:00:00Z","message":{"content":"hi"}}`, "hi", false},
		{claude, `{"type":"assistant","message":{"content":[{"type":"text","text":"yes"},{"type":"tool_use"}]}}`, "yes", true},
		{claude, `{"type":"assistant","message":{"model":"<synthetic>","content":[{"type":"text","text":"You've hit your limit"}]}}`, "", false},
		{claude, `{"type":"user","isMeta":true,"message":{"content":"x"}}`, "", false},
		{claude, `{"type":"user","message":{"content":[{"type":"tool_result"}]}}`, "", false},
		{agy, `{"type":"USER_INPUT","created_at":"2026-12-12T09:00:00Z","content":"<USER_REQUEST>\nhi\n</USER_REQUEST>\n<META>x</META>"}`, "hi", false},
		{agy, `{"type":"PLANNER_RESPONSE","content":"yes"}`, "yes", true},
		{agy, `{"type":"GENERIC","content":"file"}`, "", false},
		{codexCLI, `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}}`, "hi", false},
		{codexCLI, `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>x"}]}}`, "", false},
		{codexCLI, `{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"yes"}]}}`, "yes", true},
		{codexCLI, `{`, "", false},
		{grokCLI, `{"role":"user","message":{"content":[{"type":"text","text":"<timestamp>Thursday, Dec 17, 2026, 4:38 PM (UTC)</timestamp>\n<user_query>\nYou are Jack, running on Grok Build.\n</user_query>"}]}}`, "You are Jack, running on Grok Build.", false},
		{grokCLI, `{"role":"assistant","message":{"content":[{"type":"text","text":"Standing by."},{"type":"tool_use","name":"Read"}]}}`, "Standing by.", true},
		{grokCLI, `{"role":"user","message":{"content":[{"type":"text","text":"tool output"}]}}`, "", false},
		{grokCLI, `{"role":"assistant","message":{"content":[{"type":"tool_use","name":"Read"}]}}`, "", false},
	} {
		got, ok := turnIn(c.agent, []byte(c.line))
		if got.text != c.text || ok != (c.text != "") || ok && got.mine != c.mine {
			t.Errorf("%s %s: %+v %v", c.agent, c.line, got, ok)
		}
	}
}

func TestSince(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2026, 12, 12, 9, m, 0, 0, time.UTC) }
	talks := map[string][]turn{
		claude:   {{at(1), claude, false, "a"}, {at(2), claude, true, "b"}, {at(9), claude, true, "e"}},
		agy:      {{at(3), agy, false, "You are Jack, running on Antigravity. Read"}, {at(3), agy, true, "Here I am"}, {at(4), agy, false, "?"}, {at(4), agy, true, "c"}},
		codexCLI: {{at(5), codexCLI, false, "d"}},
	}
	for agent, want := range map[string]string{claude: "", agy: "de", codexCLI: "ab?ce"} {
		got := ""
		for _, x := range since(agent, talks) {
			got += x.text
		}
		if got != want {
			t.Errorf("%s: %q, want %q", agent, got, want)
		}
	}
}

func TestGrokTurn(t *testing.T) {
	line := `{"role":"user","message":{"content":[{"type":"text","text":"<timestamp>Thursday, Dec 17, 2026, 4:38 PM (UTC)</timestamp>\n<user_query>\nYou are Jack, running on Grok Build.\n</user_query>"}]}}`
	got, ok := turnIn(grokCLI, []byte(line))
	want := time.Date(2026, 12, 17, 16, 38, 0, 0, time.UTC)
	if !ok || got.mine || got.text != "You are Jack, running on Grok Build." || !got.at.Equal(want) {
		t.Fatalf("%+v %v", got, ok)
	}
	turns := fillTimes(grokCLI, []turn{got, {agent: grokCLI, mine: true, text: "here"}})
	if !turns[1].at.Equal(want) {
		t.Fatalf("assistant time %s", turns[1].at)
	}
}

func TestGrokID(t *testing.T) {
	dir := t.TempDir()
	id, err := grokID(dir)
	if err != nil || len(id) != 36 {
		t.Fatal(err, id)
	}
	again, err := grokID(dir)
	if err != nil || again != id {
		t.Fatalf("again %s (%v), want %s", again, err, id)
	}
	if text, _ := os.ReadFile(filepath.Join(dir, ".grok")); strings.TrimSpace(string(text)) != id {
		t.Fatalf("file %q", text)
	}
	if _, err := os.Stat(filepath.Join(dir, ".session")); !os.IsNotExist(err) {
		t.Fatal("grok id wrote .session")
	}
	if grokTalked("00000000-0000-4000-8000-000000000000") {
		t.Fatal("a missing session looked resumed")
	}
}

func TestGrokArgs(t *testing.T) {
	home := t.TempDir()
	const id = "01234567-89ab-4def-8123-456789abcdef"
	s := sitter{name: "Jack", home: home, folder: home}
	hello := s.mark(grokCLI)
	// Home is the working directory, so it is not passed again.
	dirs := []string{"--add-dir", filepath.Join(mineDir(), "bin"), "--add-dir", askDir()}
	ids := map[string]string{grokCLI: id}
	fresh := append(append([]string{"--permission-mode", "auto", "-s", id}, dirs...), hello)
	if got, err := s.commandArgs(grokCLI, ids, true, hello); err != nil || !slices.Equal(got, fresh) {
		t.Errorf("fresh:\n got %q (%v)\nwant %q", got, err, fresh)
	}
	// -r keeps the folders the conversation was opened with. --add-dir beside it
	// is refused, so a lead's session would never come back.
	resume := []string{"--permission-mode", "auto", "-r", id}
	if got, err := s.commandArgs(grokCLI, ids, false, ""); err != nil || !slices.Equal(got, resume) {
		t.Errorf("resume:\n got %q (%v)\nwant %q", got, err, resume)
	}
	back, err := s.commandArgs(grokCLI, ids, false, hello)
	if err != nil || len(back) == 0 || back[2] != "-r" || back[len(back)-1] != hello || slices.Contains(back, "--add-dir") {
		t.Errorf("handover: %q %v", back, err)
	}
	s.models = map[string]string{grokCLI: "grok-test"}
	with := append(append([]string{"--permission-mode", "auto", "--model", "grok-test", "-s", id}, dirs...), hello)
	if got, err := s.commandArgs(grokCLI, ids, true, hello); err != nil || !slices.Equal(got, with) {
		t.Errorf("model:\n got %q (%v)\nwant %q", got, err, with)
	}
	for _, args := range [][]string{fresh, resume, back, with} {
		for _, a := range args {
			if a == "--always-approve" || strings.Contains(a, "bypassPermissions") {
				t.Errorf("forbidden flag %s in %q", a, args)
			}
		}
	}
	// Pan's place is inside the repo, next to the helper and the asks. None of
	// those can be added, or Grok stops on the welcome screen.
	pan := sitter{name: "Pan", home: panDir(), folder: panDir()}
	got, err := pan.commandArgs(grokCLI, ids, true, hello)
	if err != nil {
		t.Fatal(err)
	}
	for i, a := range got {
		if a == "--add-dir" {
			t.Errorf("added %s to a session that already contains it", got[i+1])
		}
	}
}

func TestOpencodeID(t *testing.T) {
	dir := t.TempDir()
	id, err := opencodeID(dir)
	if err != nil || !strings.HasPrefix(id, "ses_") || len(id) != 30 {
		t.Fatal(err, id)
	}
	again, err := opencodeID(dir)
	if err != nil || again != id {
		t.Fatalf("again %s (%v), want %s", again, err, id)
	}
	if text, _ := os.ReadFile(filepath.Join(dir, ".opencode-session")); strings.TrimSpace(string(text)) != id {
		t.Fatalf("file %q", text)
	}
	if opencodeTalked(id) {
		t.Fatal("a missing session looked continued")
	}
}

func TestOpencodeArgs(t *testing.T) {
	home := t.TempDir()
	const id = "ses_0123456789abcdefghjkmnpqrs"
	s := sitter{name: "Jack", home: home, folder: home}
	hello := s.mark(opencodeCLI)
	ids := map[string]string{opencodeCLI: id}
	// -s continues or creates, fresh or not, and never -p: a prompt at TUI launch creates
	// the conversation on the built-in Build agent. The hello rides opencodeHelloScript.
	fresh := []string{"--standalone", "-s", id}
	if got, err := s.commandArgs(opencodeCLI, ids, true, hello); err != nil || !slices.Equal(got, fresh) {
		t.Errorf("fresh:\n got %q (%v)\nwant %q", got, err, fresh)
	}
	resume := []string{"--standalone", "-s", id}
	if got, err := s.commandArgs(opencodeCLI, ids, false, ""); err != nil || !slices.Equal(got, resume) {
		t.Errorf("resume:\n got %q (%v)\nwant %q", got, err, resume)
	}
	script := opencodeHelloScript(id, "it's here")
	want := "opencode run --standalone --agent arcadery -s '" + id + "' 'it'\\''s here'; exec opencode --standalone -s '" + id + "'"
	if script != want {
		t.Errorf("hello script:\n got %q\nwant %q", script, want)
	}
}

func TestOpencodeConfig(t *testing.T) {
	s := sitter{name: "Jack", roleText: "SHARED ROLE"}
	content, err := opencodeConfig(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"default_agent":"arcadery"`, `"model":"` + opencodeModel + `"`, `"system":"SHARED ROLE"`, `"action":"edit"`, `"action":"skill"`, `"resource":"*"`, `"effect":"deny"`, `"resource":"build-spec"`, `"resource":"plan-version"`, `"effect":"allow"`} {
		if !strings.Contains(content, want) {
			t.Errorf("config lacks %s: %s", want, content)
		}
	}
	// The legacy object form under "permission" is dropped by OpenCode: the ruleset array is the contract.
	if strings.Contains(content, `"permission":{`) {
		t.Errorf("config carries the dropped permission object: %s", content)
	}
	var doc struct {
		Agents map[string]struct {
			Permissions []struct {
				Action   string `json:"action"`
				Resource string `json:"resource"`
				Effect   string `json:"effect"`
			} `json:"permissions"`
		} `json:"agents"`
	}
	if err := json.Unmarshal([]byte(content), &doc); err != nil {
		t.Fatal(err)
	}
	denyAll, allowed := false, map[string]bool{}
	for _, r := range doc.Agents["arcadery"].Permissions {
		if r.Action == "skill" && r.Resource == "*" && r.Effect == "deny" {
			denyAll = true
		}
		if r.Action == "skill" && r.Effect == "allow" {
			allowed[r.Resource] = true
		}
	}
	if !denyAll {
		t.Errorf("no skill deny-all in %s", content)
	}
	for _, skill := range arcaderySkills() {
		if !allowed[skill] {
			t.Errorf("skill %s not allowed in %s", skill, content)
		}
	}
	for _, other := range []string{"hallmark", "impeccable", "find-skills", "xlsx", "morning"} {
		if allowed[other] {
			t.Errorf("unrelated skill %s allowed", other)
		}
	}
	s.roleText = ""
	content, err = opencodeConfig(s)
	if err != nil || !strings.Contains(content, "a shepherd in Arcadery") {
		t.Fatalf("lead config %q %v", content, err)
	}
}

// An Arcadery start on OpenCode gets its own config folder (only the model and provider,
// copied from the person's config), no Claude compatibility and no project config:
// that is what keeps the Herdr manual and unrelated skills out of its prompt.
func TestOpencodeIsolationEnv(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	writeFile(t, filepath.Join(home, ".config/opencode/opencode.json"), `{"model":"omlx/test-model","small_model":"omlx/test-model","provider":{"omlx":{"npm":"@ai-sdk/openai-compatible","options":{"baseURL":"http://127.0.0.1:8008/v1","apiKey":"k"},"models":{"test-model":{"name":"t"}}}},"mcp":{"pencil":{"command":["x"],"enabled":true}}}`+"\n")
	env, err := opencodeIsolationEnv()
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(env, " ")
	for _, want := range []string{"OPENCODE_CONFIG_DIR=" + filepath.Join(home, ".cache/mine/opencode-config"), "OPENCODE_DISABLE_CLAUDE_CODE=1", "OPENCODE_DISABLE_PROJECT_CONFIG=1"} {
		if !strings.Contains(joined, want) {
			t.Errorf("env %q lacks %q", joined, want)
		}
	}
	text, err := os.ReadFile(filepath.Join(home, ".cache/mine/opencode-config/opencode.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"model": "omlx/test-model"`, `"provider"`} {
		if !strings.Contains(string(text), want) {
			t.Errorf("generated config lacks %s: %s", want, text)
		}
	}
	for _, never := range []string{"mcp", "pencil"} {
		if strings.Contains(string(text), never) {
			t.Errorf("generated config carries %q: %s", never, text)
		}
	}
	// Unchanged global config: the generated file is left alone.
	before, _ := os.Stat(filepath.Join(home, ".cache/mine/opencode-config/opencode.json"))
	if _, err := opencodeIsolationEnv(); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.Stat(filepath.Join(home, ".cache/mine/opencode-config/opencode.json")); !after.ModTime().Equal(before.ModTime()) {
		t.Error("unchanged global config rewrote the generated one")
	}
}

func TestOpencodeConfigDirSyncsSplashAndOverridesGlobal(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	// Seed an outdated cached file carrying only stale omlx provider.
	cachedPath := filepath.Join(home, ".cache/mine/opencode-config/opencode.json")
	writeFile(t, cachedPath, `{"model":"omlx/Qwen4-35B-A3B-4bit","provider":{"omlx":{}}}`+"\n")
	// Live global config sets explicit omlx model/small_model AND defines provider "splash".
	global := `{
		"model": "omlx/Qwen4-35B-A3B-4bit",
		"small_model": "omlx/Qwen4-35B-A3B-4bit",
		"provider": {
			"omlx": {"options": {"baseURL": "http://127.0.0.1:8008/v1"}},
			"splash": {
				"npm": "@ai-sdk/openai-compatible",
				"options": {"baseURL": "http://127.0.0.1:8000/v1"},
				"models": {
					"unsloth/Qwen4-35B-A3B-GGUF:UD-IQ4_XS": {
						"limit": {"context": 131072},
						"variants": {
							"low": {"reasoningEffort": "low"},
							"high": {"reasoningEffort": "high"}
						}
					}
				}
			}
		}
	}`
	writeFile(t, filepath.Join(home, ".config/opencode/opencode.json"), global)
	dir, err := opencodeConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(home, ".cache/mine/opencode-config") {
		t.Fatalf("dir = %q", dir)
	}
	raw, err := os.ReadFile(cachedPath)
	if err != nil {
		t.Fatal(err)
	}
	wantModel := "splash/unsloth/Qwen4-35B-A3B-GGUF:UD-IQ4_XS"
	var doc struct {
		Model      string                     `json:"model"`
		SmallModel string                     `json:"small_model"`
		Provider   map[string]json.RawMessage `json:"provider"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, raw)
	}
	if doc.Model != wantModel || doc.SmallModel != wantModel {
		t.Errorf("got model=%q small_model=%q, want %q for both", doc.Model, doc.SmallModel, wantModel)
	}
	if _, ok := doc.Provider["splash"]; !ok {
		t.Errorf("synced config missing provider splash: %s", raw)
	}
	if !strings.Contains(string(doc.Provider["splash"]), `"reasoningEffort": "high"`) {
		t.Errorf("synced splash provider missing reasoningEffort variants: %s", raw)
	}
	// opencodeRunnerConfig sets s.Model without inventing an agent-level reasoningEffort field.
	cfg := opencodeRunnerConfig(&session{Harness: opencodeCLI, Model: wantModel, Folder: t.TempDir()})
	if !strings.Contains(cfg, `"model":"`+wantModel+`"`) {
		t.Errorf("opencodeRunnerConfig missing model %q: %s", wantModel, cfg)
	}
	if strings.Contains(cfg, "reasoningEffort") {
		t.Errorf("opencodeRunnerConfig should not invent agent-level reasoningEffort: %s", cfg)
	}
}

// With no usable global config the generated one names Splash's model, so it must define
// that provider too, or OpenCode starts on a model it doesn't know.
func TestOpencodeConfigDirDefaultsSplashProvider(t *testing.T) {
	for _, tc := range []struct{ name, global string }{
		{"missing", ""},
		{"invalid JSON", `{"model": "omlx/test-model", "provider": `},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			setHome(t, home)
			if tc.global != "" {
				writeFile(t, filepath.Join(home, ".config/opencode/opencode.json"), tc.global)
			}
			dir, err := opencodeConfigDir()
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(dir, "opencode.json"))
			if err != nil {
				t.Fatal(err)
			}
			var doc struct {
				Model      string `json:"model"`
				SmallModel string `json:"small_model"`
				Provider   map[string]struct {
					NPM     string `json:"npm"`
					Options struct {
						BaseURL string `json:"baseURL"`
					} `json:"options"`
					Models map[string]struct {
						Limit struct {
							Context int `json:"context"`
						} `json:"limit"`
					} `json:"models"`
				} `json:"provider"`
			}
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatalf("invalid json: %v\n%s", err, raw)
			}
			const id = "unsloth/Qwen4-35B-A3B-GGUF:UD-IQ4_XS"
			if doc.Model != "splash/"+id || doc.SmallModel != "splash/"+id {
				t.Errorf("model=%q small_model=%q, want splash/%s for both", doc.Model, doc.SmallModel, id)
			}
			splash, ok := doc.Provider["splash"]
			if !ok {
				t.Fatalf("no provider splash for %q: %s", doc.Model, raw)
			}
			if splash.NPM != "@ai-sdk/openai-compatible" || splash.Options.BaseURL != "http://127.0.0.1:8000/v1" {
				t.Errorf("splash npm=%q baseURL=%q", splash.NPM, splash.Options.BaseURL)
			}
			if m, ok := splash.Models[id]; !ok || m.Limit.Context != 131072 {
				t.Errorf("splash models = %+v, want %s with context 131072", splash.Models, id)
			}
		})
	}
}

func TestOpencodeConfigDirIgnoresNullEmptyAndHonorsCustomSplash(t *testing.T) {
	cases := []struct {
		name      string
		global    string
		wantModel string
		wantSmall string
	}{
		{
			name:      "splash null",
			global:    `{"model":"omlx/test-model","small_model":"omlx/test-model","provider":{"omlx":{"options":{"baseURL":"http://127.0.0.1:8008/v1"}},"splash":null}}`,
			wantModel: "omlx/test-model",
			wantSmall: "omlx/test-model",
		},
		{
			name:      "splash empty object",
			global:    `{"model":"omlx/test-model","small_model":"omlx/test-model","provider":{"omlx":{"options":{"baseURL":"http://127.0.0.1:8008/v1"}},"splash":{}}}`,
			wantModel: "omlx/test-model",
			wantSmall: "omlx/test-model",
		},
		{
			name:      "custom splash overrides omlx",
			global:    `{"model":"omlx/old","small_model":"omlx/old","provider":{"splash":{"options":{"baseURL":"http://127.0.0.1:9000/v1"},"models":{"org/custom-qwen":{"limit":{"context":131072}}}}}}`,
			wantModel: "splash/org/custom-qwen",
			wantSmall: "splash/org/custom-qwen",
		},
		{
			name:      "omlx only",
			global:    `{"model":"omlx/test-model","small_model":"omlx/test-model","provider":{"omlx":{"options":{"baseURL":"http://127.0.0.1:8008/v1"}}}}`,
			wantModel: "omlx/test-model",
			wantSmall: "omlx/test-model",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			setHome(t, home)
			writeFile(t, filepath.Join(home, ".config/opencode/opencode.json"), tc.global)
			dir, err := opencodeConfigDir()
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(dir, "opencode.json"))
			if err != nil {
				t.Fatal(err)
			}
			var doc struct {
				Model      string `json:"model"`
				SmallModel string `json:"small_model"`
			}
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatalf("invalid json: %v\n%s", err, raw)
			}
			if doc.Model != tc.wantModel || doc.SmallModel != tc.wantSmall {
				t.Errorf("opencodeConfigDir model=%q small_model=%q, want %q / %q", doc.Model, doc.SmallModel, tc.wantModel, tc.wantSmall)
			}
			if got := modelFor(opencodeCLI, false); got != tc.wantModel {
				t.Errorf("modelFor(opencode, false) = %q, want %q", got, tc.wantModel)
			}
		})
	}
}

func TestOpencodeExportTurns(t *testing.T) {
	export := `{"info":{"id":"ses_x"},"messages":[
		{"type":"system","text":"sys"},
		{"type":"user","text":"hello there","time":{"created":1000}},
		{"type":"assistant","time":{"created":2000},"content":[{"type":"reasoning","text":"thinking"},{"type":"text","text":"hi "},{"type":"text","text":"back"}]},
		{"type":"idle"},
		{"type":"assistant","time":{"created":3000},"content":[{"type":"reasoning","text":"only thinking"}]}
	]}`
	turns := parseOpencodeExport([]byte(export))
	if len(turns) != 2 || turns[0].mine || turns[0].text != "hello there" || !turns[1].mine || turns[1].text != "hi back" {
		t.Fatalf("turns %+v", turns)
	}
	if turns[0].at != time.UnixMilli(1000) || turns[1].at != time.UnixMilli(2000) {
		t.Fatalf("times %v %v", turns[0].at, turns[1].at)
	}
}

func TestJackRoleOneHarness(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ROLE.md"), []byte("SHARED\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "harnesses"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"grok.md": "GROKONLY", "claude.md": "CLAUDEONLY", "codex.md": "CODEXONLY", "opencode.md": "OPENCODEONLY"} {
		if err := os.WriteFile(filepath.Join(dir, "harnesses", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	text, file, err := composeRole(dir, grokCLI)
	if err != nil || file != "" || !strings.Contains(text, "SHARED") || !strings.Contains(text, "GROKONLY") || strings.Contains(text, "CLAUDEONLY") || strings.Contains(text, "CODEXONLY") {
		t.Fatalf("grok %q %q %v", text, file, err)
	}
	text, file, err = composeRole(dir, opencodeCLI)
	if err != nil || file != "" || !strings.Contains(text, "OPENCODEONLY") || strings.Contains(text, "GROKONLY") || strings.Contains(text, "CLAUDEONLY") {
		t.Fatalf("opencode %q %q %v", text, file, err)
	}
	text, file, err = composeRole(dir, claude)
	if err != nil || strings.Contains(text, "GROKONLY") || !strings.Contains(text, "CLAUDEONLY") {
		t.Fatalf("claude %q %v", text, err)
	}
	body, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(body), "CLAUDEONLY") || strings.Contains(string(body), "GROKONLY") {
		t.Fatalf("claude file %s %q %v", file, body, err)
	}
	text, file, err = composeRole(dir, agy)
	if err != nil || file != "" || text != "SHARED" {
		t.Fatalf("agy %q %q %v", text, file, err)
	}
}

func TestJackRoleArgs(t *testing.T) {
	const role = "SHARED ROLE\nwith a \"quote\""
	const file = "/tmp/jack-role-claude.md"
	s := sitter{
		name: "Jack", home: t.TempDir(), folder: t.TempDir(),
		roleText: role, roleFile: file,
		claude: panArgs,
	}
	setHome(t, t.TempDir())
	ids := map[string]string{claude: "id", agy: "agyid", codexCLI: "cx", grokCLI: "gid"}
	for _, fresh := range []bool{true, false} {
		got, err := s.commandArgs(claude, ids, fresh, "")
		if err != nil {
			t.Fatalf("claude fresh=%v err=%v", fresh, err)
		}
		if !slices.Contains(got, "--append-system-prompt-file") || !slices.Contains(got, file) {
			t.Fatalf("claude fresh=%v %q", fresh, got)
		}
		for _, banned := range []string{"--system-prompt", "--system-prompt-file", "--bare", "--safe-mode", "--rules"} {
			if slices.Contains(got, banned) {
				t.Fatalf("claude banned %s in %q", banned, got)
			}
		}
	}
	got, err := s.commandArgs(grokCLI, ids, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.Index(got, "--rules"); i < 0 || got[i+1] != role || slices.Contains(got, "--system-prompt") {
		t.Fatalf("grok %q", got)
	}
	got, err = s.commandArgs(codexCLI, ids, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != "-c" || !strings.Contains(got[1], "developer_instructions") || !strings.Contains(got[1], "SHARED ROLE") || !strings.Contains(got[1], `"quote"`) {
		t.Fatalf("codex note %q", got)
	}
	if slices.Index(got, "resume") < 4 || !slices.Contains(got, "project_doc_max_bytes=0") {
		t.Fatalf("codex order %q", got)
	}
	hello := "HELLO"
	got, err = s.commandArgs(agy, ids, true, hello)
	if err != nil {
		t.Fatal(err)
	}
	// On Antigravity, the role lives in GEMINI.md (surviving /compact) instead of
	// being stuffed into turn-1 hello.
	if !slices.Contains(got, "--prompt-interactive") || got[len(got)-1] != hello || strings.Contains(got[len(got)-1], role) {
		t.Fatalf("agy fresh %q", got)
	}
	if !slices.Contains(got, "--settings") {
		t.Fatalf("agy missing --settings: %q", got)
	}
	quiet, err := s.commandArgs(agy, ids, false, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range quiet {
		if a == "--prompt-interactive" || strings.Contains(a, role) {
			t.Fatalf("agy resume repeated the role: %q", quiet)
		}
	}
	lead := sitter{claude: func(id string, resume bool) ([]string, error) {
		return []string{"--resume", id, "--name", "Alpha", "--append-system-prompt", "LEAD PROMPT"}, nil
	}}
	got, err = lead.commandArgs(claude, ids, false, "hi")
	if err != nil {
		t.Fatal(err)
	}
	appends := 0
	for _, a := range got {
		if a == "--append-system-prompt" || a == "--append-system-prompt-file" {
			appends++
		}
	}
	if appends != 1 || !slices.Contains(got, "LEAD PROMPT") || slices.Contains(got, role) {
		t.Fatalf("lead %q", got)
	}
	plain := sitter{}
	got, err = plain.commandArgs(codexCLI, ids, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != "resume" || slices.Contains(got, "project_doc_max_bytes=0") {
		t.Fatalf("lead codex %q", got)
	}
}

func TestLeadPlant(t *testing.T) {
	withSpace := hcTerm{
		Address: "t1", Cwd: "/proj",
		Argv:   []string{"/bin/zsh", "/bin/jackery", "lead", "no-such-lead"},
		Labels: map[string]string{"herdr.space": "sp1"},
	}
	command, args, who := leadPlant(withSpace, "/bin/jackery")
	if command != "tab.new" || who != "no-such-lead" || args["space"] != "sp1" || args["folder"] != "/proj" || args["name"] != "no-such-lead" || args["focus"] != false {
		t.Fatalf("tab %+v %s %s", args, command, who)
	}
	if argv, _ := args["argv"].([]string); len(argv) != 3 || argv[0] != "/bin/jackery" || argv[2] != "no-such-lead" {
		t.Fatalf("argv %v", args["argv"])
	}
	gone := hcTerm{Cwd: "/proj", Fg: struct {
		Pid  int      `json:"pid"`
		Argv []string `json:"argv"`
	}{Argv: []string{"/bin/jackery", "lead", "no-such-lead"}}}
	command, args, who = leadPlant(gone, "/bin/jackery")
	if command != "space.new" || args["name"] != "no-such-lead" || args["tab"] != "no-such-lead" || args["folder"] != "/proj" || args["focus"] != false {
		t.Fatalf("space %+v %s", args, command)
	}
	if command, _, _ := leadPlant(hcTerm{Address: "t9"}, ""); command != "" {
		t.Fatal("planted a terminal with no helper")
	}
}

func TestGrokExtra(t *testing.T) {
	root := t.TempDir()
	jack := filepath.Join(root, "mine", "pan")
	if grokExtra(jack, jack) || grokExtra(jack, root) || grokExtra(jack, filepath.Join(root, "mine", "bin")) {
		t.Fatal("the working directory, its parent or a sibling was added")
	}
	if !grokExtra(jack, filepath.Join(root, "elsewhere")) {
		t.Fatal("a folder under another parent was dropped")
	}
}

func TestHelperStale(t *testing.T) {
	built := time.Date(2026, 12, 17, 16, 37, 58, 0, time.Local)
	older := time.Date(2026, 12, 12, 22, 2, 54, 0, time.Local)
	if !helperStale(older, built) {
		t.Fatal("a helper from before this build should be restarted")
	}
	if helperStale(built, built) {
		t.Fatal("a helper started with this build should keep its terminal")
	}
	if !helperStale(time.Time{}, built) || !helperStale(older, time.Time{}) {
		t.Fatal("an unknown time is stale")
	}
	if got := parseStarted("Sat Dec 12 22:02:54 2026"); !got.Equal(older) {
		t.Fatalf("parse %s", got)
	}
	bin, cmd, arg, ok := helperCommand([]string{"/bin/zsh", "-lic", "exec", "/Users/user/.config/herdr-app/mine/bin/mine", "lead", "alpha"})
	if !ok || bin != "mine" || cmd != "lead" || arg != "alpha" {
		t.Fatalf("command %s %s %s %v", bin, cmd, arg, ok)
	}
	lead := hcTerm{Argv: []string{"/bin/zsh", "/Users/user/mine/bin/mine", "lead", "beta"}}
	if !isLead(lead) {
		t.Fatal("lead argv not recognised")
	}
	pan := hcTerm{Fg: struct {
		Pid  int      `json:"pid"`
		Argv []string `json:"argv"`
	}{Pid: 7, Argv: []string{"/Users/user/mine/bin/mine", "pan-run"}}}
	if pid := helperPid(pan); pid != 7 {
		t.Fatalf("helper pid %d", pid)
	}
	if isLead(pan) {
		t.Fatal("pan counted as a lead")
	}
}

func TestMoved(t *testing.T) {
	dir := t.TempDir()
	// First time on Claude Code is no move; every change after is.
	for i, step := range []struct {
		agent string
		want  bool
	}{{claude, false}, {claude, false}, {agy, true}, {agy, false}, {codexCLI, true}, {claude, true}} {
		if got := moved(dir, step.agent); got != step.want {
			t.Errorf("step %d: %v", i, got)
		}
	}
}

func TestAgyNeverFallsBackToClaude(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	// Even when Gemini quota is 100% used, Antigravity sitters and runner sessions stay on Gemini (never Claude Opus/Sonnet).
	writeFile(t, filepath.Join(home, ".cache", "mine", "gemini.json"), `{"limits":[{"used":100,"resets":9999999999},{"group":"Claude/GPT","used":10,"resets":9999999999}]}`)
	if got := modelFor(agy, true); got != gemini {
		t.Errorf("modelFor(agy, true) = %q, want %q", got, gemini)
	}
	if got := modelFor(agy, false); got != geminiLead {
		t.Errorf("modelFor(agy, false) = %q, want %q", got, geminiLead)
	}
	pan := sitter{name: "Pan", home: panDir(), folder: panDir()}
	args, err := pan.commandArgs(agy, map[string]string{agy: "conv1"}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.Index(args, "--model"); i < 0 || args[i+1] != gemini {
		t.Errorf("pan agy args = %q, want --model %s", args, gemini)
	}
	if agySoloModel("claude-opus-5-5-medium") || agySoloModel("claude-sonnet-5-5-high") || agyReviewModel("claude-sonnet-5-5-high") {
		t.Error("Antigravity Solo/Review must not accept Claude Opus/Sonnet models")
	}
}

func TestJackAgyDir(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	dir, err := panAgyDir()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, ".cache", "mine", "pan-cwd")
	if dir != want {
		t.Fatalf("panAgyDir() = %q, want %q", dir, want)
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		t.Fatalf("dir missing or not a directory: %v", err)
	}
}

func TestJCK117AgySitterRotateOnContext(t *testing.T) {
	cases := []struct {
		name       string
		statusLogs []string // JSON payloads fed to agyLine()
		wantRotate bool
	}{
		{
			name: "at 40 percent rotates",
			statusLogs: []string{
				`{"conversation_id":"conv-agy-123","context_window":{"used_percentage":40}}`,
			},
			wantRotate: true,
		},
		{
			name: "above 40 percent via session_id fallback rotates",
			statusLogs: []string{
				`{"session_id":"conv-agy-123","context_window":{"used_percentage":55.2}}`,
			},
			wantRotate: true,
		},
		{
			name: "below 40 percent resumes",
			statusLogs: []string{
				`{"conversation_id":"conv-agy-123","context_window":{"used_percentage":39.9}}`,
			},
			wantRotate: false,
		},
		{
			name:       "unknown context resumes",
			statusLogs: nil,
			wantRotate: false,
		},
		{
			name: "compacted below 40 after earlier high resumes",
			statusLogs: []string{
				`{"conversation_id":"conv-agy-123","context_window":{"used_percentage":60}}`,
				`{"conversation_id":"conv-agy-123","context_window":{"used_percentage":25}}`,
			},
			wantRotate: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			setHome(t, home)

			// runsOn() reads <home>/.config/herdr-app/mine/on.
			mineOn := filepath.Join(home, ".config", "herdr-app", "mine", "on")
			if err := os.MkdirAll(filepath.Dir(mineOn), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(mineOn, []byte("agy\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			sitterHome := filepath.Join(home, "sitter")
			if err := os.MkdirAll(sitterHome, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(sitterHome, ".ran-on"), []byte("agy\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			handoff := filepath.Join(sitterHome, "HANDOFF.md")
			memory := filepath.Join(sitterHome, "MEMORY.md")
			if err := os.WriteFile(handoff, []byte("handoff\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(memory, []byte("memory\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			// Realistic Antigravity transcript (no used_percentage keys).
			convID := "conv-agy-123"
			logPath := filepath.Join(home, ".gemini", "antigravity-cli", "brain", convID, ".system_generated", "logs", "transcript.jsonl")
			if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
				t.Fatal(err)
			}
			transcript := strings.Join([]string{
				`{"type":"USER_INPUT","created_at":"2026-12-20T10:00:00Z","content":"<USER_REQUEST>\nYou are Alpha, running on Antigravity.\n</USER_REQUEST>"}`,
				`{"type":"PLANNER_RESPONSE","created_at":"2026-12-20T10:01:00Z","content":"ok","input_tokens":100,"cache_read_tokens":500,"output_tokens":20}`,
			}, "\n") + "\n"
			if err := os.WriteFile(logPath, []byte(transcript), 0o600); err != nil {
				t.Fatal(err)
			}

			// Persist context via the real statusLine reader agyLine().
			for i, payload := range tc.statusLogs {
				agyLine([]byte(payload), time.Unix(1_000_000+int64(i*60), 0))
			}

			s := sitter{
				name:   "Alpha",
				home:   sitterHome,
				folder: sitterHome,
				read:   []string{memory},
			}
			cmd, err := s.next()
			if err != nil {
				t.Fatalf("sitter.next() error: %v", err)
			}
			hasConv := slices.Contains(cmd.Args, "--conversation")
			if tc.wantRotate {
				if hasConv {
					t.Errorf("expected fresh conversation (no --conversation), got args: %q", cmd.Args)
				}
				if !slices.Contains(cmd.Args, "--prompt-interactive") {
					t.Errorf("expected --prompt-interactive opening brief, got args: %q", cmd.Args)
				}
				brief := cmd.Args[len(cmd.Args)-1]
				for _, want := range []string{handoff, memory, filepath.Join(sitterHome, "LAST.md")} {
					if !strings.Contains(brief, want) {
						t.Errorf("opening brief %q missing %q", brief, want)
					}
				}
			} else {
				idx := slices.Index(cmd.Args, "--conversation")
				if idx < 0 || idx+1 >= len(cmd.Args) || cmd.Args[idx+1] != convID {
					t.Errorf("expected resume with --conversation %s, got args: %q", convID, cmd.Args)
				}
				if slices.Contains(cmd.Args, "--prompt-interactive") {
					t.Errorf("expected quiet resume without --prompt-interactive, got args: %q", cmd.Args)
				}
			}
		})
	}
}

func TestModeIsOneForEveryProject(t *testing.T) {
	setHome(t, t.TempDir())
	os.MkdirAll(mineDir(), 0o755)
	says := func(want string, args ...string) {
		t.Helper()
		var err error
		if got := captured(t, func() { err = mode(args) }); err != nil || !strings.Contains(got, want) {
			t.Errorf("%v: %q %v, want %q", args, got, err, want)
		}
	}
	path := filepath.Join(mineDir(), "mode")
	says("no mode is set")
	for _, way := range []string{"barrage", "flock", "solo"} {
		says(way, way)
		says(way)
		if got := readFile(t, path); got != way+"\n" {
			t.Errorf("%s: %q", way, got)
		}
	}
	for _, args := range [][]string{{"swarm"}, {""}, {"solo", "flock"}} {
		if err := mode(args); err == nil {
			t.Errorf("%q was taken", args)
		}
	}
	if got := readFile(t, path); got != "solo\n" {
		t.Errorf("a refused word changed it: %q", got)
	}
	writeFile(t, path, "swarm\n")
	says("no mode is set: ")
	says("swarm")
	if modeSet() != "" {
		t.Error("an unknown word counts as a mode")
	}
}

func TestAgySitterNoHerdrAddDirAndPersistentRole(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	herdrRoot := filepath.Join(home, ".config", "herdr-app")
	jDir := panDir()
	if err := os.MkdirAll(jDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mineDir(), "on"), []byte("agy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jDir, "ROLE.md"), []byte("PAN_PERSISTENT_ROLE\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jDir, "HANDOFF.md"), []byte("handoff\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Seed existing global Antigravity permissions to ensure --settings preserves them.
	agyCfgDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(agyCfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agyCfgDir, "settings.json"), []byte(`{"permissions":{"allow":["command(hc)"],"deny":["command(rm -rf)"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	assertNoHerdrAddDir := func(t *testing.T, args []string) {
		t.Helper()
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "--add-dir" {
				dir := filepath.Clean(args[i+1])
				if dir == herdrRoot || strings.HasPrefix(dir, herdrRoot+string(os.PathSeparator)) {
					t.Errorf("agy --add-dir %q is inside %q (would inject Herdr AGENTS.md)", dir, herdrRoot)
				}
			}
		}
	}
	parseSettings := func(t *testing.T, args []string) (allow, deny []string) {
		t.Helper()
		idx := slices.Index(args, "--settings")
		if idx < 0 || idx+1 >= len(args) {
			t.Fatalf("missing --settings in %q", args)
		}
		var doc struct {
			Permissions struct {
				Allow []string `json:"allow"`
				Deny  []string `json:"deny"`
			} `json:"permissions"`
		}
		if err := json.Unmarshal([]byte(args[idx+1]), &doc); err != nil {
			t.Fatalf("bad --settings json: %v", err)
		}
		return doc.Permissions.Allow, doc.Permissions.Deny
	}

	// 1. Pan on Antigravity
	panCmd, err := sitter{name: "Pan", home: jDir, folder: jDir}.next()
	if err != nil {
		t.Fatal(err)
	}
	wantPanDir := filepath.Join(home, ".cache", "mine", "pan-cwd")
	if panCmd.Dir != wantPanDir {
		t.Fatalf("pan Dir = %q, want %q", panCmd.Dir, wantPanDir)
	}
	assertNoHerdrAddDir(t, panCmd.Args)
	panGemini := readFile(t, filepath.Join(wantPanDir, "GEMINI.md"))
	if !strings.Contains(panGemini, "PAN_PERSISTENT_ROLE") {
		t.Fatalf("pan GEMINI.md missing role: %q", panGemini)
	}
	allow, deny := parseSettings(t, panCmd.Args)
	for _, want := range []string{"command(hc)", "read_file(" + herdrRoot + ")", "write_file(" + herdrRoot + ")", "write_file(" + herdrRoot + "-worktrees)"} {
		if !slices.Contains(allow, want) {
			t.Errorf("pan allow missing %q: %q", want, allow)
		}
	}
	if !slices.Contains(deny, "command(rm -rf)") {
		t.Errorf("pan deny dropped existing rule: %q", deny)
	}

	// 2. Lead on Antigravity
	leadHome := filepath.Join(mineDir(), "leads", "acme")
	leadProj := filepath.Join(home, "proj", "acme")
	if err := os.MkdirAll(leadHome, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(leadProj, 0o755); err != nil {
		t.Fatal(err)
	}
	leadCmd, err := sitter{
		name: "Acme", home: leadHome, folder: leadProj,
		read:        []string{filepath.Join(mineDir(), "orchestrator.md"), filepath.Join(leadHome, "ROLE.md"), filepath.Join(leadHome, "MEMORY.md")},
		agyRoleText: "ORCH_AND_ACME_ROLE",
	}.next()
	if err != nil {
		t.Fatal(err)
	}
	assertNoHerdrAddDir(t, leadCmd.Args)
	wantLeadRoleDir := filepath.Join(home, ".cache", "mine", "agy-roles", "acme")
	if !slices.Contains(leadCmd.Args, wantLeadRoleDir) {
		t.Fatalf("lead missing --add-dir %q in %q", wantLeadRoleDir, leadCmd.Args)
	}
	leadGemini := readFile(t, filepath.Join(wantLeadRoleDir, "GEMINI.md"))
	if !strings.Contains(leadGemini, "ORCH_AND_ACME_ROLE") {
		t.Fatalf("lead GEMINI.md missing role: %q", leadGemini)
	}
	hello := leadCmd.Args[len(leadCmd.Args)-1]
	if strings.Contains(hello, "orchestrator.md") || strings.Contains(hello, "ROLE.md") || !strings.Contains(hello, "MEMORY.md") {
		t.Errorf("lead agy hello should read only MEMORY.md (role is in GEMINI.md): %q", hello)
	}
	lAllow, _ := parseSettings(t, leadCmd.Args)
	for _, want := range []string{
		"command(hc)",
		"write_file(" + leadHome + ")",
		"read_file(" + filepath.Join(mineDir(), "bin") + ")",
		"write_file(" + askDir() + ")",
		"write_file(" + leadProj + "-worktrees)",
	} {
		if !slices.Contains(lAllow, want) {
			t.Errorf("lead allow missing %q: %q", want, lAllow)
		}
	}
	if slices.Contains(lAllow, "write_file("+filepath.Join(mineDir(), "bin")+")") {
		t.Errorf("lead should mount mine/bin read-only, got write_file in %q", lAllow)
	}

	// 3. Token attribution rootScope still matches Pan's pan-cwd
	scope := projectRoots(jDir)
	if !slices.Contains(scope.include, cleanPath(wantPanDir)) {
		t.Errorf("projectRoots(jackDir) = %q, want %q included", scope.include, cleanPath(wantPanDir))
	}

	// 4. Edge cases: invalid/null settings.json and root/empty s.folder never emit malformed rules.
	sep := string(os.PathSeparator)
	for _, raw := range []string{"{bad json", `{"permissions":null}`, `{"permissions":{"allow":null}}`} {
		os.WriteFile(filepath.Join(agyCfgDir, "settings.json"), []byte(raw), 0o600)
		s := sitter{name: "Root", home: leadHome, folder: string(os.PathSeparator)}
		got := agySitterSettings(s)
		if got == "" || strings.Contains(got, sep+"-worktrees") || strings.Contains(got, "read_file("+sep+")") {
			t.Errorf("raw=%s produced malformed settings: %q", raw, got)
		}
	}
}

// TestIsRootPath: a root is a place with nothing under it. Mounting one would make a whole drive
// or share writable, so each root is refused under the flag it is listed with.
func TestIsRootPath(t *testing.T) {
	for _, c := range []struct {
		path    string
		windows bool
		root    bool
	}{
		{"", false, true},
		{".", false, true},
		{"./", false, true},
		{"/", false, true},
		{"/tmp/..", false, true},
		// Ordinary Unix names: a Windows host has no such folders, so it skips these rows.
		{"/repo", false, false},
		{`C:\`, false, false},

		{`\\`, true, true},
		{"", true, true},
		{".", true, true},
		{"./", true, true},
		{"/", true, true},
		{"/tmp/..", true, true},
		{`C:\`, true, true},
		{`D:\`, true, true},
		{`C:/`, true, true},
		{`C:`, true, true},
		{`C:.`, true, true},
		{`C:\foo\..`, true, true},
		{`\\server\share`, true, true},
		{`\\server\share\`, true, true},
		{`//server/share`, true, true},
		{`\\server`, true, true},
		{`\\?\C:\`, true, true},
		{`\\?\UNC\server\share`, true, true},
		{`\\.\C:\`, true, true},

		{`C:\repo`, true, false},
		{`C:/repo`, true, false},
		{`\\server\share\repo`, true, false},
		{`//server/share/repo`, true, false},
		{`\\?\C:\repo`, true, false},
		{`\\?\UNC\server\share\repo`, true, false},
	} {
		if runtime.GOOS == "windows" && !c.windows && !c.root {
			continue
		}
		if got := isRootPath(c.path, c.windows); got != c.root {
			t.Errorf("isRootPath(%q, %v) = %v, want %v", c.path, c.windows, got, c.root)
		}
	}
}

// TestAgySitterSettingsForOS: the sandbox never mounts a root, and a folder inside a git repo
// gets its repo's <repo>-worktrees, on every OS.
func TestAgySitterSettingsForOS(t *testing.T) {
	setHome(t, t.TempDir())
	sep := string(os.PathSeparator)
	allowOf := func(t *testing.T, s sitter, windows bool) []string {
		t.Helper()
		var doc struct {
			Permissions struct {
				Allow []string `json:"allow"`
			} `json:"permissions"`
		}
		if err := json.Unmarshal([]byte(agySitterSettingsForOS(s, windows)), &doc); err != nil {
			t.Fatalf("bad settings for folder %q home %q: %v", s.folder, s.home, err)
		}
		return doc.Permissions.Allow
	}
	// ruleArg is the path inside a rule: write_file(X) gives X.
	ruleArg := func(rule string) string {
		if i := strings.IndexByte(rule, '('); i >= 0 && strings.HasSuffix(rule, ")") {
			return rule[i+1 : len(rule)-1]
		}
		return rule
	}

	t.Run("roots mount nothing", func(t *testing.T) {
		for _, c := range []struct {
			root    string
			windows bool
		}{
			{"", false}, {".", false}, {"./", false}, {"/", false}, {"/tmp/..", false},
			{`\\`, true}, {`C:\`, true}, {`D:\`, true}, {`C:/`, true}, {`C:`, true}, {`C:.`, true},
			{`C:\foo\..`, true}, {`\\server\share`, true}, {`\\server\share\`, true},
			{`//server/share`, true}, {`\\server`, true}, {`\\?\C:\`, true},
			{`\\?\UNC\server\share`, true}, {`\\.\C:\`, true},
			{"", true}, {".", true}, {"./", true}, {"/", true}, {"/tmp/..", true},
		} {
			base := strings.TrimRight(c.root, `/\`)
			for _, s := range []sitter{{home: c.root, folder: c.root}, {folder: c.root}} {
				for _, rule := range allowOf(t, s, c.windows) {
					arg := ruleArg(rule)
					if strings.Contains(rule, "-worktrees") {
						t.Errorf("root %q (windows=%v) gave rule %q", c.root, c.windows, rule)
					}
					if arg == c.root || arg == base+"/*" || arg == base+`\*` {
						t.Errorf("root %q (windows=%v) was mounted: %q", c.root, c.windows, rule)
					}
				}
			}
		}
	})

	t.Run("windows folders keep their own worktrees", func(t *testing.T) {
		for _, c := range []struct{ folder, want string }{
			{`C:\repo`, `C:\repo-worktrees`},
			{`C:/repo`, `C:\repo-worktrees`},
			{`\\server\share\repo`, `\\server\share\repo-worktrees`},
			{`//server/share/repo`, `\\server\share\repo-worktrees`},
			{`\\?\C:\repo`, `\\?\C:\repo-worktrees`},
			{`\\?\UNC\server\share\repo`, `\\?\UNC\server\share\repo-worktrees`},
		} {
			if isRootPath(c.folder, true) {
				t.Errorf("isRootPath(%q, true) = true, want false", c.folder)
			}
			allow := allowOf(t, sitter{folder: c.folder}, true)
			if !slices.Contains(allow, "write_file("+c.want+")") {
				t.Errorf("folder %q: allow lacks write_file(%s): %q", c.folder, c.want, allow)
			}
			for _, rule := range allow {
				if strings.Contains(rule, "-worktrees") && !strings.HasPrefix(ruleArg(rule), c.want) {
					t.Errorf("folder %q: unexpected worktrees rule %q", c.folder, rule)
				}
			}
		}
	})

	t.Run("a folder outside git falls back to itself", func(t *testing.T) {
		dir := t.TempDir()
		allow := allowOf(t, sitter{folder: dir}, runtime.GOOS == "windows")
		want := "write_file(" + filepath.Clean(dir) + "-worktrees)"
		if !slices.Contains(allow, want) {
			t.Errorf("allow lacks %s: %q", want, allow)
		}
	})

	t.Run("a folder in git names its main checkout", func(t *testing.T) {
		// Git runs with GIT_* stripped (a hook or outer repo may set them) and no global config.
		gitIn := func(dir string, args ...string) {
			t.Helper()
			cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "protocol.file.allow=always"}, args...)...)
			cmd.Dir = dir
			cmd.Env = []string{"GIT_CONFIG_GLOBAL=" + os.DevNull}
			for _, e := range os.Environ() {
				if !strings.HasPrefix(e, "GIT_") {
					cmd.Env = append(cmd.Env, e)
				}
			}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
			}
		}
		base := t.TempDir()
		repo := filepath.Join(base, "repo")
		lib := filepath.Join(base, "lib")
		other := filepath.Join(base, "other")
		for _, dir := range []string{repo, lib, other} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			gitIn(dir, "init", "-q")
			gitIn(dir, "commit", "-q", "--allow-empty", "-m", "init")
		}
		if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		wt := filepath.Join(base, "wt")
		gitIn(repo, "worktree", "add", "-q", "--detach", wt)
		gitIn(repo, "submodule", "add", "-q", lib, "libsub")
		gitIn(repo, "commit", "-q", "-m", "submodule")
		sub := filepath.Join(repo, "libsub")
		subWt := filepath.Join(base, "subwt")
		gitIn(sub, "worktree", "add", "-q", "--detach", subWt)
		bare := filepath.Join(base, "bare.git")
		gitIn(base, "clone", "-q", "--bare", repo, bare)
		bareWt := filepath.Join(base, "bwt")
		gitIn(bare, "worktree", "add", "-q", "--detach", bareWt)

		// A GIT_DIR from elsewhere must not pick the repo: the folder does.
		t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
		cases := []struct{ name, folder, want string }{
			{"main checkout", repo, repo},
			{"subfolder", filepath.Join(repo, "sub"), repo},
			{"linked worktree", wt, repo},
			{"submodule", sub, sub},
			{"linked worktree of a submodule", subWt, subWt},
			{"linked worktree of a bare repo", bareWt, bareWt},
		}
		link := filepath.Join(base, "link")
		if err := os.Symlink(filepath.Join(repo, "sub"), link); err == nil { // Windows may not allow it
			cases = append(cases, struct{ name, folder, want string }{"link to a subfolder", link, repo})
		}
		for _, c := range cases {
			allow := allowOf(t, sitter{name: c.name, folder: c.folder}, runtime.GOOS == "windows")
			var bases []string
			for _, rule := range allow {
				if arg := ruleArg(rule); strings.HasSuffix(arg, "-worktrees") {
					bases = append(bases, strings.TrimSuffix(arg, "-worktrees"))
				}
			}
			if len(bases) == 0 {
				t.Errorf("%s: no -worktrees rule in %q", c.name, allow)
			}
			want, err := filepath.EvalSymlinks(c.want)
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range bases {
				if got, err := filepath.EvalSymlinks(b); err != nil || got != want {
					t.Errorf("%s: worktrees base %q resolves to %q (%v), want %q", c.name, b, got, err, want)
				}
			}
			for _, rule := range allow {
				if strings.Contains(rule, sep+".git") {
					t.Errorf("%s: rule inside a .git folder: %q", c.name, rule)
				}
			}
		}
	})
}
