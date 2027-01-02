package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Pan and the shepherds run on Claude Code, Antigravity, Codex, Grok Build, OpenCode or Mistral Vibe, all on
// the same one: mine/on says which (Claude Code when missing). `mine on <agent>` changes it, and each
// session moves by itself (keepGoing watches the file). On each agent a session keeps one conversation
// and goes back to it; what was said on the others meanwhile goes along in LAST.md (talk.go).

const claude, agy, codexCLI, grokCLI, opencodeCLI, vibeCLI = "claude", "agy", "codex", "grok", "opencode", "vibe"

var agentNames = map[string]string{claude: "Claude Code", agy: "Antigravity", codexCLI: "Codex", grokCLI: "Grok Build", opencodeCLI: "OpenCode", vibeCLI: "Mistral Vibe"}

func mineDir() string { return filepath.Dir(panDir()) }

func runsOn() string {
	text, _ := os.ReadFile(filepath.Join(mineDir(), "on"))
	if agent := strings.TrimSpace(string(text)); agentNames[agent] != "" {
		return agent
	}
	return claude
}

// wayNames are the internal CLI names kept stable for existing CLI contracts and tests.
var wayNames = map[string]string{barrageWay: "Barrage", flockWay: "Flock", soloWay: "Solo"}

// defaultModeLabels are the default UI display names for the three delivery modes.
var defaultModeLabels = map[string]string{
	barrageWay: "Pipeline",
	flockWay:   "Multi-Harness",
	soloWay:    "Single-Harness",
}

// modeAliases maps canonical slugs and human-friendly CLI aliases to canonical mode slugs.
var modeAliases = map[string]string{
	"barrage":        barrageWay,
	"pipeline":       barrageWay,
	"flock":          flockWay,
	"multi-harness":  flockWay,
	"solo":           soloWay,
	"single-harness": soloWay,
}

func normalizeModeArg(raw string) string {
	return modeAliases[strings.ToLower(strings.TrimSpace(raw))]
}

func effectiveModeLabels() (labels map[string]string, custom map[string]bool) {
	labels = map[string]string{
		barrageWay: defaultModeLabels[barrageWay],
		flockWay:   defaultModeLabels[flockWay],
		soloWay:    defaultModeLabels[soloWay],
	}
	custom = map[string]bool{barrageWay: false, flockWay: false, soloWay: false}
	if cfg, err := loadPanConfig(); err == nil {
		for _, k := range []string{barrageWay, flockWay, soloWay} {
			if v := strings.TrimSpace(cfg.ModeLabels[k]); v != "" && validateModeLabel(v) == nil {
				labels[k] = v
				custom[k] = v != defaultModeLabels[k]
			}
		}
	}
	return labels, custom
}

func validateModeLabel(label string) error {
	trimmed := strings.TrimSpace(label)
	if trimmed == "" {
		return errors.New("mode label cannot be empty")
	}
	if utf8.RuneCountInString(trimmed) > 32 {
		return errors.New("mode label must be at most 32 characters")
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return errors.New("mode label cannot contain control characters or newlines")
		}
	}
	return nil
}

func modeFile() string { return filepath.Join(mineDir(), "mode") }

// modeSet is the way the person has every version started, in all projects, or "" when none is set.
func modeSet() string {
	text, _ := os.ReadFile(modeFile())
	if way := strings.TrimSpace(string(text)); wayNames[way] != "" {
		return way
	}
	return ""
}

// notBarrage says that a mode is set which Barrage may not start a version in.
func notBarrage(set string) bool { return set == flockWay || set == soloWay }

// mode is `arcadery mode`: it prints the person's mode, sets it, or manages custom UI mode labels.
func mode(args []string) error {
	if len(args) > 0 && args[0] == "labels" {
		return modeLabelsCmd(args[1:])
	}
	if len(args) > 0 && args[0] == "label" {
		return modeLabelSetCmd(args[1:])
	}
	switch {
	case len(args) == 0:
		text, _ := os.ReadFile(modeFile())
		if way := modeSet(); way != "" {
			fmt.Println(way)
		} else if other := strings.TrimSpace(string(text)); other != "" {
			fmt.Printf("no mode is set: %s says %q, which is none\n", modeFile(), other)
		} else {
			fmt.Println("no mode is set")
		}
		return nil
	case len(args) > 1:
		return errors.New("usage: arcadery mode [barrage|pipeline | flock|multi-harness | solo|single-harness | labels | label ...]")
	}
	canonical := normalizeModeArg(args[0])
	if canonical == "" {
		return errors.New("usage: arcadery mode [barrage|pipeline | flock|multi-harness | solo|single-harness | labels | label ...]")
	}
	if err := replaceFile(modeFile(), []byte(canonical+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Println(canonical)
	return nil
}

func modeLabelsCmd(args []string) error {
	asJSON := false
	for _, a := range args {
		if a == "--json" {
			asJSON = true
		} else {
			return errors.New("usage: arcadery mode labels [--json]")
		}
	}
	labels, custom := effectiveModeLabels()
	if asJSON {
		out, err := json.MarshalIndent(map[string]any{
			"labels":   labels,
			"defaults": defaultModeLabels,
			"custom":   custom,
		}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(out))
		return nil
	}
	for _, k := range []string{barrageWay, flockWay, soloWay} {
		fmt.Printf("%-8s %s\n", k, labels[k])
	}
	return nil
}

func modeLabelSetCmd(args []string) error {
	const usage = "usage: arcadery mode label <barrage|flock|solo> <new-label> | --reset | --reset-all [--json]"
	asJSON := false
	reset := false
	resetAll := false
	var pos []string
	for _, a := range args {
		switch a {
		case "--json":
			asJSON = true
		case "--reset":
			reset = true
		case "--reset-all":
			resetAll = true
		default:
			pos = append(pos, a)
		}
	}
	cfgPath := filepath.Join(panDir(), "config.json")
	if resetAll {
		if len(pos) != 0 {
			return errors.New(usage)
		}
		if err := updateJSONFile(cfgPath, func(m map[string]any) error {
			delete(m, "modeLabels")
			return nil
		}); err != nil {
			return err
		}
	} else if reset {
		if len(pos) != 1 {
			return errors.New(usage)
		}
		way := normalizeModeArg(pos[0])
		if way == "" {
			return fmt.Errorf("unknown mode %q\n%s", pos[0], usage)
		}
		if err := updateJSONFile(cfgPath, func(m map[string]any) error {
			if raw, ok := m["modeLabels"].(map[string]any); ok {
				delete(raw, way)
				if len(raw) == 0 {
					delete(m, "modeLabels")
				} else {
					m["modeLabels"] = raw
				}
			}
			return nil
		}); err != nil {
			return err
		}
	} else {
		if len(pos) != 2 {
			return errors.New(usage)
		}
		way := normalizeModeArg(pos[0])
		if way == "" {
			return fmt.Errorf("unknown mode %q\n%s", pos[0], usage)
		}
		val := strings.TrimSpace(pos[1])
		if err := validateModeLabel(val); err != nil {
			return err
		}
		if err := updateJSONFile(cfgPath, func(m map[string]any) error {
			ml := map[string]any{}
			if raw, ok := m["modeLabels"].(map[string]any); ok {
				for k, v := range raw {
					ml[k] = v
				}
			}
			ml[way] = val
			m["modeLabels"] = ml
			return nil
		}); err != nil {
			return err
		}
	}
	labels, custom := effectiveModeLabels()
	if asJSON {
		out, _ := json.MarshalIndent(map[string]any{
			"labels":   labels,
			"defaults": defaultModeLabels,
			"custom":   custom,
		}, "", "  ")
		fmt.Println(string(out))
		return nil
	}
	for _, k := range []string{barrageWay, flockWay, soloWay} {
		fmt.Printf("%-8s %s\n", k, labels[k])
	}
	return nil
}

func on(args []string) error {
	if len(args) != 1 || agentNames[args[0]] == "" {
		return errors.New("usage: arcadery on claude | agy | codex | grok | opencode | vibe")
	}
	if _, err := exec.LookPath(args[0]); err != nil {
		// The window's PATH is short on Unix: ask the login shell, where the sessions start.
		if !loginShellHasCommand(args[0]) {
			return fmt.Errorf("%s isn't installed", agentNames[args[0]])
		}
	}
	if err := replaceFile(filepath.Join(mineDir(), "on"), []byte(args[0]+"\n"), 0o644); err != nil {
		return err
	}
	// This build notices the file and moves itself. A sitter still on an older build does not
	// know a new agent, so it would stay where it was: end that terminal and the bar starts it
	// again on this build.
	return wakeSitters()
}

// wakeSitters ends Pan and the shepherds whose helper is older than this program.
func wakeSitters() error {
	built := binaryBuilt()
	var panErr error
	if name := livePanTerminal(); name != "" {
		if out, err := exec.Command("hc", "get", name).Output(); err == nil && isLive(out) {
			var t hcTerm
			if json.Unmarshal(out, &t) == nil {
				runner, _ := os.ReadFile(filepath.Join(panDir(), ".runner"))
				pid := helperPid(t)
				if strings.TrimSpace(string(runner)) != strconv.Itoa(t.Pid) || pid == 0 || helperStale(processStarted(pid), built) {
					panErr = exec.Command("hc", "kill", name).Run()
				}
			}
		}
	}
	// A lead lives in its project's space. Killing its only terminal closes that
	// space, and nothing opens it again. Plant the new helper first.
	for _, t := range staleLeads(built) {
		if err := plantLead(t); err != nil {
			if panErr != nil {
				return panErr
			}
			return err
		}
		exec.Command("hc", "kill", t.Address).Run()
	}
	return panErr
}

type hcTerm struct {
	Address string            `json:"address"`
	Name    string            `json:"name"`
	State   string            `json:"state"`
	Cwd     string            `json:"cwd"`
	Pid     int               `json:"pid"`
	Argv    []string          `json:"argv"`
	Labels  map[string]string `json:"labels"`
	Fg      struct {
		Pid  int      `json:"pid"`
		Argv []string `json:"argv"`
	} `json:"foreground"`
}

func helperPid(t hcTerm) int {
	if _, cmd, _, ok := helperCommand(t.Fg.Argv); ok && (cmd == "pan-run" || cmd == "jack-run" || cmd == "lead") { // migration-allow
		return t.Fg.Pid
	}
	if _, cmd, _, ok := helperCommand(t.Argv); ok && (cmd == "pan-run" || cmd == "jack-run" || cmd == "lead") { // migration-allow
		return t.Pid
	}
	return 0
}

func helperCommand(argv []string) (bin, cmd, arg string, ok bool) {
	for i, a := range argv {
		base := filepath.Base(a)
		if base != "mine" && base != "jackery" && base != "arcadery" { // migration-allow
			continue
		}
		if i+1 >= len(argv) {
			return base, "", "", true
		}
		if i+2 < len(argv) {
			arg = argv[i+2]
		}
		return base, argv[i+1], arg, true
	}
	return "", "", "", false
}

func isLead(t hcTerm) bool {
	_, cmd, arg, ok := helperCommand(t.Argv)
	if ok && cmd == "lead" && arg != "" {
		return true
	}
	_, cmd, arg, ok = helperCommand(t.Fg.Argv)
	return ok && cmd == "lead" && arg != ""
}

func binaryBuilt() time.Time {
	self, err := os.Executable()
	if err != nil {
		return time.Time{}
	}
	info, err := os.Stat(self)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

func parseStarted(text string) time.Time {
	text = strings.TrimSpace(text)
	for _, layout := range []string{"Mon Jan _2 15:04:05 2006", "Mon Jan 2 15:04:05 2006"} {
		if t, err := time.ParseInLocation(layout, text, time.Local); err == nil {
			return t
		}
	}
	return time.Time{}
}

// helperStale is a sitter started before this program was built. The same second counts as current.
func helperStale(started, built time.Time) bool {
	if started.IsZero() || built.IsZero() {
		return true
	}
	return started.Truncate(time.Second).Before(built.Truncate(time.Second))
}

func staleLeads(built time.Time) []hcTerm {
	out, err := exec.Command("hc", "ls", "--json").Output()
	if err != nil {
		return nil
	}
	var doc struct {
		Terminals []hcTerm `json:"terminals"`
	}
	if json.Unmarshal(out, &doc) != nil {
		return nil
	}
	var leads []hcTerm
	for _, t := range doc.Terminals {
		address := t.Address
		if t.State != "live" || t.Name == "pan" || t.Name == "jack" || address == "" { // migration-allow
			continue
		}
		full, err := exec.Command("hc", "get", address).Output()
		if err != nil || json.Unmarshal(full, &t) != nil || !isLead(t) {
			continue
		}
		pid := helperPid(t)
		if pid == 0 || helperStale(processStarted(pid), built) {
			leads = append(leads, t)
		}
	}
	return leads
}

// leadPlant is the tab (or space, when the old one has already gone) that keeps
// a shepherd in the window while its terminal is replaced.
func leadPlant(t hcTerm, exe string) (command string, args map[string]any, who string) {
	_, _, name, ok := helperCommand(t.Argv)
	if !ok || name == "" {
		_, _, name, ok = helperCommand(t.Fg.Argv)
	}
	if !ok || name == "" || exe == "" {
		return "", nil, ""
	}
	var l lead
	if text, err := os.ReadFile(filepath.Join(mineDir(), "leads", name, "lead.json")); err == nil {
		json.Unmarshal(text, &l)
	}
	folder := t.Cwd
	if folder == "" {
		folder = l.Folder
	}
	who = l.Name
	if who == "" {
		who = name
	}
	argv := []string{exe, "lead", name}
	if space := t.Labels["herdr.space"]; space != "" {
		return "tab.new", map[string]any{"space": space, "folder": folder, "name": who, "argv": argv, "focus": false}, who
	}
	spaceName := l.Project
	if spaceName == "" {
		spaceName = who
	}
	return "space.new", map[string]any{"name": spaceName, "folder": folder, "tab": who, "argv": argv, "focus": false}, who
}

// plantLead opens the shepherd's next terminal before the old one is ended.
func plantLead(t hcTerm) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	command, args, who := leadPlant(t, exe)
	if command == "" {
		return fmt.Errorf("couldn't tell which shepherd %s is", t.Address)
	}
	body, err := json.Marshal(args)
	if err != nil {
		return err
	}
	out, err := exec.Command("herdr-app", "do", command, string(body)).CombinedOutput()
	if err != nil {
		return fmt.Errorf("couldn't keep %s's space: %s", who, strings.TrimSpace(string(out)))
	}
	return nil
}

// moved says whether a session last ran on another agent, and notes the one it runs on now.
func moved(home, agent string) bool {
	path := filepath.Join(home, ".ran-on")
	text, err := os.ReadFile(path)
	if strings.TrimSpace(string(text)) == agent {
		return false
	}
	os.WriteFile(path, []byte(agent+"\n"), 0o600)
	return err == nil || agent != claude
}

// A sitter is a session that moves between agents: Pan or a shepherd.
type sitter struct {
	name, legacyName, home, folder string
	read                           []string // files a lead's first message names; Pan's role is not one of them
	models                         map[string]string
	claude                         func(id string, resume bool) ([]string, error)
	roleText                       string // Pan's ROLE.md plus this harness's addendum; empty for a lead
	roleFile                       string // Claude reads that text from here
	agyRoleText                    string // lead's orchestrator.md + ROLE.md for Antigravity GEMINI.md
	agyRoleDir                     string // cache dir holding GEMINI.md for a lead on Antigravity
}

// mark begins the first message on an agent, and is how its conversation is found again.
func (s sitter) mark(agent string) string {
	return fmt.Sprintf("You are %s, running on %s.", s.name, agentNames[agent])
}

// findID finds an existing conversation by the current mark, else by legacyName (e.g. Jack -> Pan).
func (s sitter) findID(agent string) string {
	if id := findTalk(agent, s.mark(agent)); id != "" {
		return id
	}
	if s.legacyName != "" {
		return findTalk(agent, fmt.Sprintf("You are %s, running on %s.", s.legacyName, agentNames[agent]))
	}
	return ""
}

// next is one run, on the agent mine/on names.
func (s sitter) next() (*exec.Cmd, error) {
	agent := runsOn()
	session, err := panSession(filepath.Join(s.home, ".session"))
	if err != nil {
		return nil, err
	}
	// Grok's id is one we choose, kept beside Claude's. Made on the first start, resumed after.
	gID, err := grokID(s.home)
	if err != nil {
		return nil, err
	}
	oID, err := opencodeID(s.home)
	if err != nil {
		return nil, err
	}
	vID, err := vibeID(s.home)
	if err != nil {
		return nil, err
	}
	ids := map[string]string{claude: session, agy: s.findID(agy), codexCLI: s.findID(codexCLI), grokCLI: gID, opencodeCLI: oID, vibeCLI: vID}
	fresh := ids[agent] == "" || agent == claude && !hasTalked(session) || agent == grokCLI && !grokTalked(gID) || agent == opencodeCLI && !opencodeTalked(oID) || agent == vibeCLI && !vibeTalked(vID)
	if agent == agy && !fresh {
		if pct, ok := agyContextUsedPct(ids[agy]); ok && pct >= agyRotatePct {
			fresh = true
		}
	}
	hello := ""
	if moved(s.home, agent) || fresh && agent != claude {
		last := filepath.Join(s.home, "LAST.md")
		news, err := keepLast(agent, ids, last)
		if err != nil {
			return nil, err
		}
		// Back where it was, with nothing new said meanwhile: there is nothing to tell it. Switching
		// to and fro left the same message twice in a row.
		if news || fresh && agent != claude {
			hello = s.mark(agent)
		}
		if fresh && agent != claude && len(s.read) > 0 {
			reads := s.read
			if agent == agy && s.agyRoleText != "" {
				// orchestrator.md and ROLE.md are loaded persistently via GEMINI.md;
				// keep MEMORY.md read live on session start.
				var live []string
				for _, p := range s.read {
					if filepath.Base(p) != "orchestrator.md" && filepath.Base(p) != "ROLE.md" {
						live = append(live, p)
					}
				}
				reads = live
			}
			if len(reads) > 0 {
				hello += " First read these, in this order: " + strings.Join(reads, ", ") + "."
			}
		}
		if hello != "" {
			// The handover is where things stand; the record only tells how they got there, and its end can be older.
			if hand := filepath.Join(s.home, "HANDOFF.md"); fileExists(hand) {
				hello += " Read " + hand + " first: it says where things stand now, and it wins over the record."
			}
			hello += " " + last + " has what was said on the other agents since you last ran here, as history behind that: read it and carry on as the same " + s.name +
				". Anything asked there and not answered still waits for the person's yes. Start nothing now: say in two lines where things stand, and wait."
		}
	}
	// A new conversation on Claude Code starts from the handover, when there is one.
	if hand := filepath.Join(s.home, "HANDOFF.md"); hello == "" && fresh && agent == claude && fileExists(hand) {
		hello = s.mark(agent) + " This is a new conversation. Read " + hand + " first: it says where things stand. Say in a few lines where things stand, then carry on with what it says the person approved and is under way. Start nothing else, and what it says is not answered still waits for their yes."
	}

	if s.home == panDir() {
		text, file, err := panRole(agent)
		if err != nil {
			return nil, err
		}
		s.roleText, s.roleFile = text, file
	}
	var panCwd string
	if agent == agy {
		if s.home == panDir() {
			// Keep Pan outside ~/.config/herdr-app so Antigravity never walks up
			// into Herdr's 95 KB AGENTS.md. Write Pan's composed role to GEMINI.md
			// here so it stays loaded in <user_rules> across every turn and /compact.
			dir, err := panAgyDir()
			if err != nil {
				return nil, err
			}
			if s.roleText != "" {
				if err := writeAgyRole(dir, s.roleText); err != nil {
					return nil, err
				}
			}
			panCwd = dir
		} else if s.agyRoleText != "" {
			dir, err := leadAgyRoleDir(s.home)
			if err != nil {
				return nil, err
			}
			if err := writeAgyRole(dir, s.agyRoleText); err != nil {
				return nil, err
			}
			s.agyRoleDir = dir
		}
	}
	if agent == vibeCLI {
		dir, err := s.vibeRole()
		if err != nil {
			return nil, err
		}
		if s.home == panDir() {
			panCwd = dir // as on Antigravity: outside Herdr's manual
		}
	}
	args, err := s.commandArgs(agent, ids, fresh, hello)
	if err != nil {
		return nil, err
	}
	c := exec.Command(agent, args...)
	if agent == opencodeCLI && hello != "" {
		// The first message goes through `opencode run` on the arcadery agent, then the
		// TUI continues the same conversation: -p at TUI launch would create it on the
		// built-in Build agent with a recent model instead (seen live).
		c = opencodeHelloCmd(ids[opencodeCLI], hello)
	}
	c.Dir = s.folder
	if panCwd != "" {
		c.Dir = panCwd
	}
	if agent == opencodeCLI {
		content, err := opencodeConfig(s)
		if err != nil {
			return nil, err
		}
		env, err := opencodeIsolationEnv()
		if err != nil {
			return nil, err
		}
		c.Env = append(os.Environ(), "OPENCODE_CONFIG_CONTENT="+content)
		c.Env = append(c.Env, env...)
	}
	return c, nil
}

// commandArgs is one run's arguments. The first message, when there is one, is last.
func (s sitter) commandArgs(agent string, ids map[string]string, fresh bool, hello string) ([]string, error) {
	var args []string
	switch agent {
	case claude:
		var err error
		args, err = s.claude(ids[claude], !fresh)
		if err != nil {
			return nil, err
		}
		if s.roleFile != "" {
			args = append(args, "--append-system-prompt-file", s.roleFile)
		}
	case agy:
		primary := geminiLead
		if s.home == panDir() {
			primary = gemini
		}
		// Never pass --add-dir inside ~/.config/herdr-app: Antigravity walks up to
		// the .git root and injects Herdr's 95 KB AGENTS.md (~24 KB truncated) into
		// every turn. Instead mount needed Arcadery paths via --settings permissions
		// and load the session role persistently via GEMINI.md outside ~/.config/herdr-app.
		// Antigravity always stays on its own Gemini model (never falls back to Claude Opus/Sonnet).
		args = []string{"--model", primary, "--mode", "auto"}
		if s.agyRoleDir != "" {
			args = append(args, "--add-dir", s.agyRoleDir)
		}
		if settings := agySitterSettings(s); settings != "" {
			args = append(args, "--settings", settings)
		}
		if !fresh {
			args = append(args, "--conversation", ids[agy])
		}
		if hello != "" {
			args = append(args, "--prompt-interactive")
		}
	case codexCLI:
		// -c is a top-level flag, so it has to come before resume. The developer
		// note is appended; it does not replace Codex's own prompt. Zero stops
		// the repo manual loading as Pan's instructions.
		if s.roleText != "" {
			args = append(args, "-c", "developer_instructions="+tomlMultiline(s.roleText), "-c", "project_doc_max_bytes=0")
		}
		if !fresh {
			args = append(args, "resume", ids[codexCLI])
		}
		args = append(args, "--add-dir", s.home, "--add-dir", askDir())
	case grokCLI:
		// auto asks before a risky step. A model only when this sitter was given one.
		// --rules appends. --system-prompt would replace the tool instructions.
		args = []string{"--permission-mode", "auto"}
		if s.roleText != "" {
			args = append(args, "--rules", s.roleText)
		}
		if model := s.models[grokCLI]; model != "" {
			args = append(args, "--model", model)
		}
		flag := "-s"
		if !fresh {
			flag = "-r"
		}
		args = append(args, flag, ids[grokCLI])
		// --add-dir cannot go with -r: Grok refuses the pair and the session
		// never opens. A resumed conversation already has its folders.
		// On a new one, the working directory is already included. Grok also
		// refuses a second copy of it, a folder that contains it, and a
		// sibling under the same parent.
		if fresh {
			for _, dir := range []string{s.home, filepath.Join(mineDir(), "bin"), askDir()} {
				if grokExtra(s.folder, dir) {
					args = append(args, "--add-dir", dir)
				}
			}
		}
	case opencodeCLI:
		// --standalone: the shared server would ignore OPENCODE_CONFIG_CONTENT, which next()
		// sets with this sitter's role as its agent's system prompt. -s continues or creates
		// the conversation, so there is no separate resume flag. No -p: see next().
		args = []string{"--standalone", "-s", ids[opencodeCLI]}
	case vibeCLI:
		args = s.vibeArgs(ids[vibeCLI], fresh)
	}
	if s.home == panDir() && agent != claude && agent != agy && agent != opencodeCLI && agent != vibeCLI && (agent != grokCLI || grokExtra(s.folder, filepath.Dir(mineDir()))) {
		dirs := []string{"--add-dir", filepath.Dir(mineDir())}
		args = append(args, dirs...)
	}
	if hello != "" && agent != opencodeCLI {
		args = append(args, hello)
	}
	return args, nil
}

// shQuote is one shell word, single-quoted.
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// opencodeHelloScript is a sitter's first start on OpenCode: the hello spoken on the
// arcadery agent by `opencode run`, then the TUI continuing that conversation.
func opencodeHelloScript(id, hello string) string {
	return "opencode run --standalone --agent arcadery -s " + shQuote(id) + " " + shQuote(hello) + "; exec opencode --standalone -s " + shQuote(id)
}

// tomlMultiline is a TOML basic multiline string. Codex parses a -c value as TOML.
func tomlMultiline(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"""`, `""\"`)
	return "\"\"\"\n" + s + "\n\"\"\""
}

// grokID is this sitter's Grok conversation, kept in its home. Delete the file for a fresh one.
func grokID(home string) (string, error) {
	return panSession(filepath.Join(home, ".grok"))
}

// makeOpencodeID is a fresh OpenCode conversation id (ses_...).
func makeOpencodeID() (string, error) {
	const letters = "0123456789abcdefghjkmnpqrstvwxyz"
	raw := make([]byte, 26)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	for i, b := range raw {
		raw[i] = letters[int(b)%len(letters)]
	}
	return "ses_" + string(raw), nil
}

// opencodeID is this sitter's OpenCode conversation (ses_...), kept in its home like Grok's.
// Delete the file for a fresh one.
func opencodeID(home string) (string, error) {
	path := filepath.Join(home, ".opencode-session")
	if text, err := os.ReadFile(path); err == nil {
		if id := strings.TrimSpace(string(text)); strings.HasPrefix(id, "ses_") {
			return id, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	id, err := makeOpencodeID()
	if err != nil {
		return "", err
	}
	return id, replaceFile(path, []byte(id+"\n"), 0o600)
}

// opencodeModel is the default for a sitter on OpenCode and for every runner step on it:
// local Splash Qwen4-35B-A3B (128K context, high effort). opencodeLocalModel is the legacy
// oMLX fallback kept for omlx-only global configs.
const (
	opencodeSplashBaseURL = "http://127.0.0.1:8000/v1"
	opencodeSplashModelID = "unsloth/Qwen4-35B-A3B-GGUF:UD-IQ4_XS"
	opencodeModel         = "splash/" + opencodeSplashModelID
	opencodeLocalModel    = "omlx/Qwen4-35B-A3B-4bit"
)

// opencodeSplashProvider defines Splash for a start with no usable global OpenCode config:
// opencodeModel means nothing to OpenCode without its provider.
const opencodeSplashProvider = `{"splash": {
	"npm": "@ai-sdk/openai-compatible",
	"options": {"baseURL": "` + opencodeSplashBaseURL + `"},
	"models": {"` + opencodeSplashModelID + `": {"limit": {"context": 131072}}}
}}`

// arcaderySkills are the skills in mine/skills: the only ones an Arcadery session on OpenCode
// may load. Their names also stay out of its prompt unless listed here or allowed by name.
func arcaderySkills() []string {
	entries, err := os.ReadDir(skillDir(""))
	if err != nil {
		return []string{"adversarial-review", "build-spec", "catch-up", "deliver", "draft-spec", "groom-version", "humanizer", "plan-version", "retro", "test-as-user"}
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			if _, err := os.Stat(filepath.Join(skillDir(""), e.Name(), "SKILL.md")); err == nil {
				names = append(names, e.Name())
			}
		}
	}
	if len(names) == 0 {
		return []string{"adversarial-review", "build-spec", "catch-up", "deliver", "draft-spec", "groom-version", "humanizer", "plan-version", "retro", "test-as-user"}
	}
	sort.Strings(names)
	return names
}

type opencodeSplashTarget struct {
	baseURL string
	modelID string
	model   string
}

// opencodeSplashFromProviders extracts the Splash baseURL and model when provider.splash
// is validly configured (a JSON object with non-empty options.baseURL and at least one
// non-empty model key). Prefers an explicit splash/<model> choice if present in models,
// then opencodeSplashModelID, else the first sorted model key.
func opencodeSplashFromProviders(providerRaw, modelRaw json.RawMessage) (opencodeSplashTarget, bool) {
	var providers map[string]json.RawMessage
	if len(providerRaw) == 0 || json.Unmarshal(providerRaw, &providers) != nil {
		return opencodeSplashTarget{}, false
	}
	splashRaw, ok := providers["splash"]
	if !ok || strings.TrimSpace(string(splashRaw)) == "null" {
		return opencodeSplashTarget{}, false
	}
	var splash struct {
		Options struct {
			BaseURL string `json:"baseURL"`
		} `json:"options"`
		Models map[string]json.RawMessage `json:"models"`
	}
	if json.Unmarshal(splashRaw, &splash) != nil {
		return opencodeSplashTarget{}, false
	}
	baseURL := strings.TrimSpace(splash.Options.BaseURL)
	if baseURL == "" || len(splash.Models) == 0 {
		return opencodeSplashTarget{}, false
	}
	var keys []string
	for k := range splash.Models {
		if strings.TrimSpace(k) != "" {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return opencodeSplashTarget{}, false
	}
	sort.Strings(keys)
	modelID := keys[0]
	var explicit string
	if len(modelRaw) > 0 && json.Unmarshal(modelRaw, &explicit) == nil {
		if id, ok := strings.CutPrefix(explicit, "splash/"); ok {
			if _, exists := splash.Models[id]; exists {
				modelID = id
				return opencodeSplashTarget{baseURL: baseURL, modelID: modelID, model: "splash/" + modelID}, true
			}
		}
	}
	if _, exists := splash.Models[opencodeSplashModelID]; exists {
		modelID = opencodeSplashModelID
	}
	return opencodeSplashTarget{baseURL: baseURL, modelID: modelID, model: "splash/" + modelID}, true
}

// resolveOpencodeConfig reads home/.config/opencode/opencode.json (when present) and
// returns the effective model plus whether a Splash server /models check is required.
func resolveOpencodeConfig(home string) (model string, splash opencodeSplashTarget, checkSplash bool) {
	defaultTarget := opencodeSplashTarget{baseURL: opencodeSplashBaseURL, modelID: opencodeSplashModelID, model: opencodeModel}
	text, err := os.ReadFile(filepath.Join(home, ".config", "opencode", "opencode.json"))
	if err != nil {
		return opencodeModel, defaultTarget, true
	}
	var global map[string]json.RawMessage
	if json.Unmarshal(text, &global) != nil {
		return opencodeModel, defaultTarget, true
	}
	if target, ok := opencodeSplashFromProviders(global["provider"], global["model"]); ok {
		return target.model, target, true
	}
	var explicit string
	if raw, ok := global["model"]; ok && json.Unmarshal(raw, &explicit) == nil && strings.TrimSpace(explicit) != "" {
		explicit = strings.TrimSpace(explicit)
		if id, ok := strings.CutPrefix(explicit, "splash/"); ok {
			return explicit, opencodeSplashTarget{baseURL: opencodeSplashBaseURL, modelID: id, model: explicit}, true
		}
		return explicit, opencodeSplashTarget{}, false
	}
	return opencodeModel, defaultTarget, true
}

// opencodeConfigDir is Arcadery's own OpenCode config folder, under the cache: only the
// person's model and provider definitions, copied from ~/.config/opencode/opencode.json,
// refreshed when that file changes. A session started here loads no global commands,
// plugins or MCP servers from the person's config folder, and no other folder's skills
// or instructions of its own: those are cut off by opencodeIsolationEnv and the agent's
// permissions, which is what keeps an unrelated skill catalog, the Herdr manual and
// synced Claude skills out of its prompt.
func opencodeConfigDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".cache", "mine", "opencode-config")
	doc := map[string]json.RawMessage{}
	if text, err := os.ReadFile(filepath.Join(home, ".config", "opencode", "opencode.json")); err == nil {
		var global map[string]json.RawMessage
		if json.Unmarshal(text, &global) == nil {
			for _, k := range []string{"model", "small_model", "provider"} {
				if v, ok := global[k]; ok {
					doc[k] = v
				}
			}
		}
	}
	if target, hasSplash := opencodeSplashFromProviders(doc["provider"], doc["model"]); hasSplash {
		doc["model"] = json.RawMessage(strconv.Quote(target.model))
		doc["small_model"] = json.RawMessage(strconv.Quote(target.model))
	}
	if _, ok := doc["model"]; !ok {
		doc["model"] = json.RawMessage(strconv.Quote(opencodeModel))
		if _, ok := doc["provider"]; !ok {
			doc["provider"] = json.RawMessage(opencodeSplashProvider)
		}
	}
	if _, ok := doc["small_model"]; !ok {
		// Titles and other small phases ride the local model when its provider came over.
		if strings.Contains(string(doc["provider"]), `"omlx"`) {
			doc["small_model"] = json.RawMessage(strconv.Quote(opencodeLocalModel))
		} else {
			doc["small_model"] = doc["model"]
		}
	}
	text, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", err
	}
	text = append(text, '\n')
	path := filepath.Join(dir, "opencode.json")
	if had, err := os.ReadFile(path); err == nil && string(had) == string(text) {
		return dir, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := replaceFile(path, text, 0o600); err != nil {
		return "", err
	}
	return dir, nil
}

// opencodeIsolationEnv is the environment of an Arcadery start on OpenCode, sitter or runner:
// its own config folder, no Claude Code compatibility (its skills, instructions and synced
// skills) and no project config (the AGENTS.md files above the working folder, the Herdr
// manual among them). The agent's permissions in the config content say the rest.
func opencodeIsolationEnv() ([]string, error) {
	dir, err := opencodeConfigDir()
	if err != nil {
		return nil, err
	}
	return []string{
		"OPENCODE_CONFIG_DIR=" + dir,
		"OPENCODE_DISABLE_CLAUDE_CODE=1",
		"OPENCODE_DISABLE_PROJECT_CONFIG=1",
	}, nil
}

// opencodeConfig is the OPENCODE_CONFIG_CONTENT for one start on OpenCode: one agent whose
// system prompt is the sitter's role, the model, edits allowed only under Arcadery's own
// folder, and only Arcadery's own skills loadable. The permissions are the agent's ruleset
// array: the object form under "permission" is legacy and is dropped, which would leave
// every skill loadable and every edit allowed. It is per-process, so a lead's project
// config is never touched.
func opencodeConfig(s sitter) (string, error) {
	model := s.models[opencodeCLI]
	if model == "" {
		model = opencodeModel
	}
	system := s.roleText
	if system == "" {
		system = "You are " + s.name + ", a shepherd in Arcadery, running on OpenCode. Your first message names the files that hold your role and memory: read them."
	}
	rules := []any{
		map[string]any{"action": "edit", "resource": "*", "effect": "deny"},
		map[string]any{"action": "edit", "resource": filepath.Join(filepath.Dir(mineDir()), "**"), "effect": "allow"},
		map[string]any{"action": "skill", "resource": "*", "effect": "deny"},
	}
	for _, skill := range arcaderySkills() {
		rules = append(rules, map[string]any{"action": "skill", "resource": skill, "effect": "allow"})
	}
	config := map[string]any{
		"model":         model,
		"default_agent": "arcadery",
		"agents": map[string]any{
			"arcadery": map[string]any{
				"description": "Arcadery sitter role",
				"mode":        "primary",
				"model":       model,
				"system":      system,
				"permissions": rules,
			},
		},
	}
	b, err := json.Marshal(config)
	return string(b), err
}

// grokExtra says whether Grok will take dir in addition to the working directory.
// The same folder twice, a folder inside another, or two folders side by side
// under one parent are refused: the session never opens.
func grokExtra(cwd, dir string) bool {
	cwd, dir = filepath.Clean(cwd), filepath.Clean(dir)
	if cwd == dir || cwd == "." || dir == "." {
		return false
	}
	sep := string(os.PathSeparator)
	if strings.HasPrefix(cwd, dir+sep) || strings.HasPrefix(dir, cwd+sep) {
		return false
	}
	return filepath.Dir(cwd) != filepath.Dir(dir)
}

// On Antigravity Pan and strong builds stay on Helium High; leads and standard steps run on Helium Medium.
// Antigravity also has Claude's models, with a limit of their own: those are for when Gemini's is used up.
const (
	gemini       = "gemini-helium-high"
	geminiLead   = "gemini-helium-medium"
	agyRotatePct = 40.0
)

func panAgyDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".cache", "mine", "pan-cwd")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func leadAgyRoleDir(sitterHome string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	name := filepath.Base(strings.TrimRight(sitterHome, string(os.PathSeparator)))
	if name == "" || name == "." || name == string(os.PathSeparator) {
		name = "lead"
	}
	dir := filepath.Join(home, ".cache", "mine", "agy-roles", name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

const agyRoleHeader = "<!-- Generated by Arcadery for this shepherd session (survives /compact). Subagents: follow your assigned task prompt and skill. -->\n\n"

func writeAgyRole(dir, text string) error {
	body := agyRoleHeader + strings.TrimSpace(text) + "\n"
	return replaceFile(filepath.Join(dir, "GEMINI.md"), []byte(body), 0o600)
}

// agySitterSettings builds the session --settings JSON that mounts Arcadery's paths
// into Antigravity's terminal sandbox without passing --add-dir under ~/.config/herdr-app
// (which would pull Herdr's 95 KB AGENTS.md into every turn). Existing global permissions
// from ~/.gemini/antigravity-cli/settings.json are preserved.
func agySitterSettings(s sitter) string {
	return agySitterSettingsForOS(s, runtime.GOOS == "windows")
}

// agySitterSettingsForOS is agySitterSettings with the OS's path rules given, so both can be tested anywhere.
func agySitterSettingsForOS(s sitter, windows bool) string {
	perms := map[string]any{}
	if home, err := os.UserHomeDir(); err == nil {
		raw, err := os.ReadFile(filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"))
		if err == nil {
			var doc map[string]any
			if json.Unmarshal(raw, &doc) == nil {
				if existing, ok := doc["permissions"].(map[string]any); ok {
					for k, v := range existing {
						perms[k] = v
					}
				}
			}
		}
	}
	var allow []string
	seen := map[string]bool{}
	addRule := func(r string) {
		if r != "" && !seen[r] {
			seen[r] = true
			allow = append(allow, r)
		}
	}
	if prev, ok := perms["allow"].([]any); ok {
		for _, item := range prev {
			if str, ok := item.(string); ok {
				addRule(str)
			}
		}
	}
	mount := func(dir string, writable bool) {
		// Checked before cleaning (so /tmp/.. is refused) and after (so the result is a folder).
		dir = agyInputPath(dir, windows)
		if !agyUsablePath(dir, windows) {
			return
		}
		dir = cleanForOS(dir, windows)
		if isRootPath(dir, windows) {
			return
		}
		glob := joinForOS(dir, "*", windows)
		addRule("read_file(" + dir + ")")
		addRule("read_file(" + glob + ")")
		if writable {
			addRule("write_file(" + dir + ")")
			addRule("write_file(" + glob + ")")
		}
	}
	if s.home == panDir() {
		root := filepath.Dir(mineDir())
		mount(root, true)
		mount(root+"-worktrees", true)
	} else {
		if s.home != "" {
			mount(s.home, true)
		}
		mount(filepath.Join(mineDir(), "bin"), false)
		mount(askDir(), true)
		// A folder in a git checkout gets that checkout's worktrees. git runs only once the folder is
		// known to be usable, and a folder outside git keeps its own name.
		if f := agyInputPath(s.folder, windows); agyUsablePath(f, windows) {
			root := cleanForOS(f, windows)
			if top := agyRepoRoot(f, windows); agyUsablePath(top, windows) {
				root = cleanForOS(top, windows)
			}
			if !isRootPath(root, windows) {
				mount(root+"-worktrees", true)
			}
		}
	}
	perms["allow"] = allow
	out, err := json.Marshal(map[string]any{"permissions": perms})
	if err != nil {
		return ""
	}
	return string(out)
}

// isRootPath reports whether path names a root: nothing is left once . and .. are resolved past the
// volume (a drive, a share, a \\?\ or \\.\ device, or the Unix /), or the volume names only a server.
// windows selects the Windows rules whatever the host, where / is read as \.
func isRootPath(path string, windows bool) bool {
	if !windows {
		return len(resolveDots(strings.Split(path, "/"))) == 0
	}
	_, rest, whole := windowsVolume(strings.ReplaceAll(path, "/", `\`))
	if !whole {
		return true
	}
	return len(resolveDots(splitPathComponents(rest, true))) == 0
}

// windowsVolume splits a Windows path, with \ separators, into its volume and the rest: a drive,
// a UNC share or a \\?\ or \\.\ device prefix (\\?\UNC\server\share is three parts). whole is
// false for a prefix that names only a server, which is never a folder.
func windowsVolume(p string) (vol, rest string, whole bool) {
	if strings.HasPrefix(p, `\\?\`) || strings.HasPrefix(p, `\\.\`) {
		parts := strings.SplitN(p[4:], `\`, 4)
		n := 1
		if strings.EqualFold(parts[0], "UNC") {
			n = 3
		}
		if len(parts) < n || slices.Contains(parts[:n], "") {
			return p, "", false
		}
		vol = p[:4] + strings.Join(parts[:n], `\`)
		return vol, p[len(vol):], true
	}
	vol = volumeForOS(p, true)
	if strings.HasPrefix(p, `\\`) && vol == "" {
		return p, "", false
	}
	return vol, p[len(vol):], true
}

// resolveDots returns the names left once . and .. are applied; a .. past the top is dropped.
func resolveDots(parts []string) []string {
	var stack []string
	for _, part := range parts {
		switch part {
		case "", ".":
		case "..":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		default:
			stack = append(stack, part)
		}
	}
	return stack
}

// cleanForOS cleans a path by the OS's rules: filepath.Clean on Unix; on Windows, \ separators with
// any \\?\ or \\.\ prefix kept as it is (filepath.Clean does neither on a Unix host).
func cleanForOS(path string, windows bool) string {
	if !windows {
		return filepath.Clean(path)
	}
	vol, rest, _ := windowsVolume(strings.ReplaceAll(path, "/", `\`))
	sep := ""
	if strings.HasPrefix(rest, `\`) {
		sep = `\`
	}
	return vol + sep + strings.Join(resolveDots(splitPathComponents(rest, true)), `\`)
}

// joinForOS joins one name under dir, cleaned by the OS's rules.
func joinForOS(dir, name string, windows bool) string {
	if !windows {
		return filepath.Join(dir, name)
	}
	return cleanForOS(dir+`\`+name, true)
}

// agyInputPath is a folder as it was given: trimmed, and with / read as \ for Windows.
func agyInputPath(p string, windows bool) string {
	p = strings.TrimSpace(p)
	if windows {
		p = strings.ReplaceAll(p, "/", `\`)
	}
	return p
}

// agyUsablePath is true for an absolute path, for the target OS, that is not a root.
func agyUsablePath(p string, windows bool) bool {
	return p != "" && isAbsForOS(p, windows) && !isRootPath(p, windows)
}

// agyRepoRoot is the checkout that Arcadery keeps worktrees beside (mine/workflow.go:2941): the
// parent of a main checkout's .git; else the top level, which is a submodule's own or a linked
// worktree's of a bare repo. It is "" when folder is not in git.
func agyRepoRoot(folder string, windows bool) string {
	common, err := git(folder, "rev-parse", "--git-common-dir")
	if err != nil || common == "" {
		return ""
	}
	if !isAbsForOS(common, windows) {
		// Git counts ../ from where the folder really is, which a link to it doesn't show.
		if real, err := filepath.EvalSymlinks(folder); err == nil && common != ".git" {
			folder = real
		}
		common = joinForOS(folder, common, windows)
	}
	common = cleanForOS(common, windows)
	if parts := splitPathComponents(common, windows); len(parts) > 0 && parts[len(parts)-1] == ".git" {
		return cleanForOS(joinForOS(common, "..", windows), windows)
	}
	top, err := git(folder, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	return top
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
