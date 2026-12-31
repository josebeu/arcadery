package main

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Pan is one Claude Code conversation that is always there: a herdr-core terminal named
// "pan", outside every space. This starts it when it isn't running, and picks the same
// conversation up again. Running it twice does nothing.
//
// He lives in mine/pan: Claude Code remembers trusting that folder (it never does for the
// home folder). ROLE.md is who he is. guard.go holds his file edits to this folder.

var legacyPanDotfiles = []string{
	".session", ".session-before", ".grok", ".opencode-session",
	".runner", ".ran-on", ".role-claude", "LAST.md",
}

// migrateLegacyPanDotfiles copies untracked runtime dotfiles from the legacy pan dir into mine/pan
// once without overwriting newer files already present in mine/pan.
func migrateLegacyPanDotfiles(legacyDir, dir string) {
	if _, err := os.Stat(legacyDir); err != nil {
		return
	}
	if _, err := os.Stat(dir); err != nil {
		return
	}
	for _, name := range legacyPanDotfiles {
		src := filepath.Join(legacyDir, name)
		dst := filepath.Join(dir, name)
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		info, err := os.Stat(src)
		if err != nil || info.IsDir() {
			continue
		}
		data, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		_ = replaceFile(dst, data, info.Mode().Perm())
	}
}

func panDir() string {
	base := filepath.Join(appHomeDir(), "mine")
	dir := filepath.Join(base, "pan")
	legacy := filepath.Join(base, "jack") // migration-allow
	if _, err := os.Stat(dir); err != nil {
		if _, lerr := os.Stat(legacy); lerr == nil {
			return legacy
		}
		return dir
	}
	migrateLegacyPanDotfiles(legacy, dir)
	return dir
}

// livePanTerminal returns the name of the running Pan terminal ("pan", or legacy "jack" during upgrade), or "" if stopped.
func livePanTerminal() string {
	if out, err := exec.Command("hc", "get", "pan").Output(); err == nil && isLive(out) {
		return "pan"
	}
	if out, err := exec.Command("hc", "get", "jack").Output(); err == nil && isLive(out) { // migration-allow
		return "jack"
	}
	return ""
}

// pan makes sure his terminal is there.
func pan() error {
	if livePanTerminal() != "" {
		return nil
	}
	dir := panDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	c := panStartCmd(dir, exe)
	c.Env = cleanEnv(os.Environ())
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("couldn't start Pan: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// panRun is what his terminal runs. The terminal itself stays, and with it his place in
// the layout.
func panRun() error {
	os.WriteFile(filepath.Join(panDir(), ".runner"), []byte(fmt.Sprintln(os.Getpid())), 0o600)
	return keepGoing("Pan", sitter{
		name: "Pan", legacyName: "Jack", home: panDir(), folder: panDir(),
		claude: panArgs,
	}.next)
}

// keepGoing runs an agent, and again whenever it ends or mine/on names another one. `next`
// makes each run.
func keepGoing(name string, next func() (*exec.Cmd, error)) error {
	signal.Ignore(os.Interrupt) // ctrl-c is for Claude Code
	started := time.Now()
	for quick := 0; ; {
		agent := runsOn()
		c, err := next()
		if err != nil {
			return err
		}
		c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
		began := time.Now()
		var left bool
		if err = c.Start(); err == nil {
			left, err = waitOrMove(c, agent)
		}
		if left || time.Since(began) > 20*time.Second {
			quick = 0
			renew(started)
			continue
		}
		if quick++; quick < 3 {
			time.Sleep(time.Second)
			continue
		}
		// Ending as soon as it starts: don't spin, say so and wait.
		fmt.Printf("\n%s keeps stopping (%v). Press enter to start again.\n", name, err)
		if _, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil {
			return err
		}
		quick = 0
	}
}

// renew carries on as the helper's newest build, if there is one: a session runs for days, and
// would otherwise move by the rules of the day it started.
func renew(started time.Time) {
	self, err := os.Executable()
	if err != nil {
		return
	}
	if s, err := os.Stat(self); err == nil && s.ModTime().After(started) {
		renewExec(self, os.Args, os.Environ())
	}
}

// waitOrMove waits for an agent to end, and ends it when mine/on names another one.
func waitOrMove(c *exec.Cmd, agent string) (bool, error) {
	ended := make(chan error, 1)
	go func() { ended <- c.Wait() }()
	look := time.NewTicker(time.Second)
	defer look.Stop()
	for {
		select {
		case err := <-ended:
			return false, err
		case <-look.C:
			if runsOn() == agent {
				continue
			}
			_ = stopProcess(c.Process)
			select {
			case <-ended:
			case <-time.After(5 * time.Second):
				c.Process.Kill()
				<-ended
			}
			resetTerminal()
			return true, nil
		}
	}
}

// hasTalked says whether the conversation was ever saved: only then can it be resumed.
func hasTalked(id string) bool {
	home, _ := os.UserHomeDir()
	said, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", id+".jsonl"))
	return len(said) > 0
}

func isLive(out []byte) bool {
	var t struct {
		State string `json:"state"`
	}
	return json.Unmarshal(out, &t) == nil && t.State == "live"
}

// panRole is ROLE.md plus harnesses/<agent>.md when that file exists.
// Claude reads a file; the others take the text on their own flag.
// A lead never calls this.
func panRole(agent string) (string, string, error) {
	return composeRole(panDir(), agent)
}

func composeRole(dir, agent string) (string, string, error) {
	b, err := os.ReadFile(filepath.Join(dir, "ROLE.md"))
	if err != nil {
		return "", "", err
	}
	text := strings.TrimSpace(string(b))
	if text == "" {
		return "", "", fmt.Errorf("%s role is empty", dir)
	}
	add := ""
	extra, err := os.ReadFile(filepath.Join(dir, "harnesses", agent+".md"))
	if err == nil {
		add = strings.TrimSpace(string(extra))
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", err
	}
	if add != "" {
		text += "\n\n" + add
	}
	if agent != claude {
		return text, "", nil
	}
	file := filepath.Join(dir, "ROLE.md")
	if add != "" {
		// Beside the session files, so it is not a second copy of the role in git.
		file = filepath.Join(dir, ".role-"+agent)
		if err := replaceFile(file, []byte(text+"\n"), 0o600); err != nil {
			return "", "", err
		}
	}
	return text, file, nil
}

// noConnectors keeps the account's claude.ai connectors (mail, drive, calendar...) out of a
// sitter's session: their tools and instructions would load into every turn.
var noConnectors = []string{"--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`}

// noMods empties the list of mod folders the desktop app's sessions keep in ~/.claude/settings.json:
// every Claude Code reads that file, and those mods are drawn for the app, not for a terminal. Only
// --settings goes over it; an environment variable does not.
var noMods = map[string]string{"CLAUDE_CODE_PLUGIN_DIRS": ""}

// sitterSettings is the single --settings flag of a Claude Code sitter's session.
// The emptied plugin folders are included only when keepPlugins is false; enableWorkflows
// is included only when mine/dynamic-workflows is on. When neither applies, no --settings is passed.
func sitterSettings(keepPlugins bool) []string {
	settings := map[string]any{}
	if !keepPlugins {
		settings["env"] = noMods
	}
	if dynamicEnabled() {
		settings["enableWorkflows"] = true
	}
	if len(settings) == 0 {
		return nil
	}
	text, _ := json.Marshal(settings)
	return []string{"--settings", string(text)}
}

func panArgs(id string, resume bool) ([]string, error) {
	cfg, err := loadPanConfig()
	if err != nil {
		return nil, err
	}
	mcp, err := mcpArgs(cfg, panDir())
	if err != nil {
		return nil, err
	}
	session := "--session-id"
	if resume {
		session = "--resume"
	}
	args := []string{session, id, "--name", "Pan"}
	if cfg.Model != "" {
		args = append(args, "--model", cfg.Model)
	}
	if cfg.Effort != "" {
		args = append(args, "--effort", cfg.Effort)
	}
	keep := cfg.KeepPlugins != nil && *cfg.KeepPlugins
	args = append(args, sitterSettings(keep)...)
	return append(args, mcp...), nil
}

// cleanEnv drops what marks a process as running inside another agent's session.
func cleanEnv(env []string) []string {
	var out []string
	for _, e := range env {
		name, _, _ := strings.Cut(e, "=")
		if name == "CLAUDECODE" || name == "HC_TERMINAL_ID" || strings.HasPrefix(name, "CLAUDE_CODE_") {
			continue
		}
		out = append(out, e)
	}
	return out
}

// panSession is the conversation's id, made up once. Delete the file for a fresh Pan.
func panSession(path string) (string, error) {
	text, err := os.ReadFile(path)
	if id := strings.TrimSpace(string(text)); err == nil && len(id) == 36 {
		return id, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	id := newID()
	return id, replaceFile(path, []byte(id+"\n"), 0o600)
}

// newID is a conversation's id as Claude Code wants it.
func newID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// handoverFresh is how new HANDOFF.md has to be for Pan to leave his conversation behind.
const handoverFresh = 15 * time.Minute

// leaveTalk puts Pan's conversation aside, so that his next start is a new one that reads HANDOFF.md.
// Only right after the handover was written: what isn't in it is gone for the next one. It returns
// how to take it back.
func leaveTalk(home string, now time.Time) (func(), error) {
	s, err := os.Stat(filepath.Join(home, "HANDOFF.md"))
	if err != nil {
		return nil, err
	}
	if now.Sub(s.ModTime()) > handoverFresh {
		return nil, fmt.Errorf("HANDOFF.md is from %s: rewrite it first, then run this again", s.ModTime().Format("2 Jan 15:04"))
	}
	from, to := filepath.Join(home, ".session"), filepath.Join(home, ".session-before")
	if err := os.Rename(from, to); err != nil {
		return nil, err
	}
	return func() { os.Rename(to, from) }, nil
}

// panRestart restarts Pan's agent on the same conversation: `--update` updates Claude Code first,
// `--fresh` starts a new conversation from HANDOFF.md (Claude Code only).
// It ends the agent and leaves the rest to the runner, which starts it again (with the helper's
// newest build) and works the same on any runner, old or new.
func panRestart(args []string) error {
	b, err := os.ReadFile(filepath.Join(panDir(), ".runner"))
	pid, perr := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || perr != nil || pid <= 1 || !processAlive(pid) {
		return errors.New("Pan's terminal isn't running")
	}
	fresh := slices.Contains(args, "--fresh")
	if fresh && runsOn() != claude {
		return errors.New("a fresh start from the handover is for Claude Code only")
	}
	back := func() {}
	if fresh {
		if back, err = leaveTalk(panDir(), time.Now()); err != nil {
			return err
		}
	}
	if slices.Contains(args, "--update") && runsOn() == claude {
		exec.Command("claude", "update").Run() // a failed update still restarts, on what is there
	}
	ended := false
	for _, k := range kidsOf(pid) {
		if n, err := strconv.Atoi(k); err == nil && terminateProcess(n) == nil {
			ended = true
		}
	}
	if !ended {
		back()
		return errors.New("Pan's agent isn't running")
	}
	return nil
}
