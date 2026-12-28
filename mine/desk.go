package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// A desk is all the runner (workflow.go) has to do with the world besides files and git: the
// sessions in their terminals, and the time. Tests give it another one.
type desk interface {
	// orchestrator finds the project's shepherd: its terminal and its project's place in the window.
	orchestrator(folder string) (terminal, space string)
	open(o opening) (terminal string, err error)
	// find is the terminal that was started with this text and still has its agent, "" when there is none.
	find(ref string) (string, error)
	look(terminal string) (glance, error)
	// screen is what the terminal shows now, without its history.
	screen(terminal string) (string, error)
	// wait returns when a session stops working, or after a while.
	wait(terminal string)
	send(terminal, text string) error
	// command is sent as the person's own button sends it: an agent's message can't run one.
	command(terminal, text string) error
	end(terminal string)
	// tabs are the window's, with the terminals in each.
	tabs() ([]appTab, error)
	closeTab(id string) error
	// plugins are the ids of those Claude Code would load in a folder.
	plugins(folder string) ([]string, error)
	now() time.Time
	sleep(d time.Duration)
}

type opening struct {
	Name, Space, Folder string
	Argv                []string
	Task                string
}

// glance is a terminal as hc sees it.
type glance struct {
	live   bool
	left   bool   // its agent ended: only the shell is there
	status string // working, blocked, idle, done, error, or "" when none is told yet
	msg    string
	born   int64
}

// theDesk is the real one: Arcadery's window and herdr-core.
type theDesk struct{ ctx context.Context }

func (d theDesk) now() time.Time { return time.Now() }

func (d theDesk) sleep(t time.Duration) {
	select {
	case <-d.ctx.Done():
	case <-time.After(t):
	}
}

// waitMost is how long a session is waited for before it is looked at again, whatever hc does.
var waitMost = 5 * time.Minute

func (d theDesk) wait(terminal string) {
	if _, err := bounded(d.ctx, waitMost, nil, "hc", "wait", terminal, "--json"); err != nil {
		d.sleep(time.Second)
	}
}

func (d theDesk) plugins(folder string) ([]string, error) {
	ctx, cancel := context.WithTimeout(d.ctx, time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, "claude", "plugin", "list", "--json")
	c.Dir, c.WaitDelay = folder, 2*time.Second // the folder's own settings add some
	out, err := c.Output()
	var all []struct{ ID string }
	if err == nil {
		err = json.Unmarshal(out, &all)
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, p := range all {
		ids = append(ids, p.ID)
	}
	return ids, nil
}

// bounded runs a command that can't hold the runner up: it has a limit, after which it ends with
// all it started. What it leaves behind when it is done (a program of its own, in the background)
// is left alone, and isn't waited for although it may still hold the output.
func bounded(ctx context.Context, limit time.Duration, env []string, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	c := exec.CommandContext(ctx, name, args...)
	c.Env = env
	setProcessGroup(c)
	c.WaitDelay = 2 * time.Second
	out, err := c.Output()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	if err != nil && ctx.Err() == context.DeadlineExceeded {
		err = fmt.Errorf("%s didn't end in %s", filepath.Base(name), limit)
	}
	return out, err
}

// whole runs a command that a stop of the runner must not cut in half.
func whole(limit time.Duration, name string, args ...string) ([]byte, error) {
	out, err := bounded(context.Background(), limit, nil, name, args...)
	var failed *exec.ExitError
	if errors.As(err, &failed) {
		if say := clean(string(failed.Stderr) + " " + string(out)); say != "" {
			err = errors.New(say)
		}
	}
	return out, err
}

func (d theDesk) send(terminal, text string) error {
	_, err := whole(100*time.Second, "hc", "send", terminal, text) // it waits for a draft, up to a minute
	return err
}

func (d theDesk) command(terminal, text string) error {
	_, err := bounded(context.Background(), 100*time.Second, cleanEnv(os.Environ()), "hc", "send", terminal, text)
	return err
}

func (d theDesk) end(terminal string) { whole(20*time.Second, "hc", "kill", terminal) }

func (d theDesk) open(o opening) (string, error) {
	args, err := json.Marshal(map[string]any{"name": o.Name, "space": o.Space, "folder": o.Folder, "argv": o.Argv, "task": o.Task, "focus": false})
	if err != nil {
		return "", err
	}
	out, err := whole(40*time.Second, "herdr-app", "do", "tab.new", string(args))
	if err != nil {
		return "", err
	}
	var made struct{ Terminal string }
	if err := json.Unmarshal(out, &made); err != nil || made.Terminal == "" {
		return "", fmt.Errorf("no session came of it: %s", clean(string(out)))
	}
	return made.Terminal, nil
}

type hcTerminal struct {
	Address    string
	Argv       []string
	Pid        int
	State      string
	Reported   bool
	Created    int64 `json:"created_ms"`
	Status     *struct{ State, Msg string }
	Foreground *struct{ Pid int }
}

func terminalOf(address string) (hcTerminal, error) {
	var t hcTerminal
	out, err := whole(20*time.Second, "hc", "get", address, "--json")
	if e := json.Unmarshal(out, &t); err == nil {
		err = e
	}
	return t, err
}

func (d theDesk) look(address string) (glance, error) {
	t, err := terminalOf(address)
	if err != nil {
		if strings.Contains(err.Error(), "not_found") {
			return glance{}, nil
		}
		return glance{}, err
	}
	return t.glance(), nil
}

func (d theDesk) screen(address string) (string, error) {
	out, err := whole(20*time.Second, "hc", "read", address)
	return string(out), err
}

func ruleOf(line string, mark rune) bool {
	line = strings.TrimSpace(line)
	return strings.HasPrefix(line, strings.Repeat(string(mark), 10)) && strings.HasSuffix(line, string(mark))
}

// dialog is the first line of a harness's dialog on a screen, "" when there is none: the harness's
// input box (Claude's prompt between its two rules, Antigravity's too) is gone from the bottom.
// Built from real screens (testdata). Ask it only of a session that isn't working.
func dialog(screen string) (line, folder string) {
	lines := strings.Split(screen, "\n")
	var rules []int
	var boxes [][2]int // Grok's rounded boxes, top over bottom: a menu's may stand over the input's
	top := -1
	for i, line := range lines {
		switch {
		case ruleOf(line, '─'):
			rules = append(rules, i)
		case borderOf(line, '╭', '╮') && top < 0:
			top = i
		case borderOf(line, '╰', '╯') && top >= 0:
			boxes = append(boxes, [2]int{top, i})
			top = -1
		}
	}
	if n := len(rules); n > 1 {
		prompt := strings.TrimSpace(lines[rules[n-2]+1])
		if strings.HasPrefix(prompt, "❯") || strings.HasPrefix(prompt, ">") {
			below := lines[rules[n-1]+1:]
			count := 0 // the harness's own footer, or the choices under what is being typed
			for _, line := range below {
				if strings.TrimSpace(line) != "" {
					count++
				}
			}
			if count <= 12 || !hasDialogMarker(below) {
				return "", ""
			}
		}
	}
	if len(boxes) > 0 {
		box := boxes[len(boxes)-1] // the last one is the input's own; a menu's stands over it
		for _, inside := range lines[box[0]+1 : box[1]] {
			prompt := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(inside), "│"))
			if strings.HasPrefix(prompt, "❯") || strings.HasPrefix(prompt, ">") {
				return "", "" // Grok's input box, idle
			}
		}
	}
	// OpenCode's prompt box is its ┃ lines: at rest the box says "Ask anything", which is
	// idle. Its permission panel is the same lines: "Permission required" over the command
	// it asks about, which is the dialog to name.
	for _, line := range lines {
		if inside := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "┃")); strings.HasPrefix(inside, "Ask anything") && strings.HasPrefix(strings.TrimSpace(line), "┃") {
			return "", ""
		}
	}
	for i, line := range lines {
		if !strings.Contains(line, "Permission required") {
			continue
		}
		for _, next := range lines[i+1:] {
			inside := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(next), "┃"))
			if strings.HasPrefix(inside, "$ ") {
				return "Permission required: " + shortened(strings.TrimSpace(strings.TrimPrefix(inside, "$"))), ""
			}
		}
		return "Permission required", ""
	}
	if shellPrompt(lines) {
		return "", "" // the program exited and left a shell: a failed start, not a dialog
	}
	// The dialog starts under Claude's line of its own, below what was said, under the rule
	// that opens its box, or inside Grok's rounded box: what a shell printed above it isn't
	// the dialog. Antigravity's trust prompt has no box and is read from the top of the screen.
	from := 0
	for i, line := range lines {
		if ruleOf(line, '▔') {
			from = i + 1
		}
	}
	if from == 0 && len(rules) > 0 {
		from = rules[len(rules)-1] + 1
	}
	end := len(lines)
	if len(boxes) > 0 {
		box := boxes[len(boxes)-1]
		from, end = box[0]+1, box[1]
	}
	var first, question, cmd string
	for _, line := range lines[from:end] {
		line = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "│")), "│"))
		switch {
		case line == "" || ruleOf(line, '─') || ruleOf(line, '▔') || borderOf(line, '╭', '╮') || borderOf(line, '╰', '╯'):
		case first == "":
			first = line
		case question == "" && strings.HasSuffix(line, "?"):
			question = line
		case cmd == "" && strings.HasPrefix(line, "$ "):
			cmd = line // the command an approval asks about (ARC-063)
		case folder == "" && question == "" && (strings.HasPrefix(line, "/") || strings.HasPrefix(line, "~/")) && !strings.ContainsRune(line, ' '):
			folder = line
		}
	}
	if first == "" {
		return "", ""
	}
	line = shortened(first)
	if question != "" {
		line += " " + shortened(question)
	} else if cmd != "" {
		line += " " + shortened(cmd)
	}
	return line, folder
}

// hasDialogMarker reports whether lines below an active input box contain actual dialog prompts.
func hasDialogMarker(lines []string) bool {
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		low := strings.ToLower(line)
		switch {
		case strings.Contains(low, "enter to confirm"),
			strings.Contains(low, "esc to cancel"),
			strings.Contains(low, "esc to exit"),
			strings.Contains(low, "↑/↓"),
			strings.Contains(low, "permission required"),
			strings.Contains(low, "do you trust"),
			strings.Contains(line, "Approve running"),
			strings.HasPrefix(line, "Accessing workspace"):
			return true
		}
	}
	return false
}

func borderOf(line string, open, close rune) bool {
	line = strings.TrimSpace(line)
	return strings.HasPrefix(line, string(open)+strings.Repeat("─", 10)) && strings.HasSuffix(line, string(close))
}

// shellPrompt says whether the screen's last line is a shell's own prompt.
func shellPrompt(lines []string) bool {
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		return line == "%" || line == "$" || line == "#" ||
			strings.HasSuffix(line, " %") || strings.HasSuffix(line, " $") || strings.HasSuffix(line, " #")
	}
	return false
}

// shortened keeps a line of a screen to a length a message can hold.
func shortened(line string) string {
	if r := []rune(line); len(r) > 120 {
		return string(r[:119]) + "…"
	}
	return line
}

func (t hcTerminal) glance() glance {
	g := glance{live: t.State == "live", born: t.Created}
	if t.Status != nil {
		g.status, g.msg = t.Status.State, t.Status.Msg
	} else if t.Reported && t.Foreground != nil && t.Foreground.Pid == t.Pid {
		// tab.new runs an agent inside a login shell, which takes over the terminal when it ends.
		g.left = true
	}
	return g
}

func (d theDesk) find(ref string) (string, error) {
	if ref == "" { // it would be in any
		return "", nil
	}
	out, err := whole(20*time.Second, "hc", "ls", "--json")
	var all struct{ Terminals []struct{ Address string } }
	if err == nil {
		err = json.Unmarshal(out, &all)
	}
	if err != nil {
		return "", err
	}
	var unread error
	for _, x := range all.Terminals {
		t, err := terminalOf(x.Address)
		if err != nil && !strings.Contains(err.Error(), "not_found") { // it may be this one
			unread = err
		}
		if g := t.glance(); err == nil && g.live && !g.left && strings.Contains(strings.Join(t.Argv, "\n"), ref) {
			return x.Address, nil
		}
	}
	return "", unread
}

type appSpace struct {
	ID, Folder string
	Active     bool
	Machine    *string
	Tabs       []struct {
		ID, Name  string
		Active    bool
		Terminals []struct{ Terminal, App string }
	}
}

// appTab is a tab of the window. Front: the person has it in front of them.
type appTab struct {
	ID        string
	Front     bool
	Terminals []string
}

// tabsOf reads what `herdr-app ls` says.
func tabsOf(out []byte) []appTab {
	var all struct{ Spaces []appSpace }
	json.Unmarshal(out, &all)
	var tabs []appTab
	for _, s := range all.Spaces {
		for _, t := range s.Tabs {
			tab := appTab{ID: t.ID, Front: s.Active && t.Active}
			for _, x := range t.Terminals {
				tab.Terminals = append(tab.Terminals, x.Terminal)
			}
			tabs = append(tabs, tab)
		}
	}
	return tabs
}

func (d theDesk) tabs() ([]appTab, error) {
	out, err := whole(20*time.Second, "herdr-app", "ls")
	if err == nil && !json.Valid(out) {
		err = fmt.Errorf("herdr-app ls said %s", clean(string(out)))
	}
	if err != nil {
		return nil, err
	}
	return tabsOf(out), nil
}

// closeTab closes a tab. Confirmed: a space's last tab takes the space with it, which asks otherwise.
func (d theDesk) closeTab(id string) error {
	args, err := json.Marshal(map[string]any{"id": id, "confirmed": true})
	if err == nil {
		_, err = whole(20*time.Second, "herdr-app", "do", "tab.close", string(args))
	}
	return err
}

func (d theDesk) orchestrator(folder string) (string, string) {
	out, err := whole(20*time.Second, "herdr-app", "ls")
	var all struct{ Spaces []appSpace }
	if err != nil || json.Unmarshal(out, &all) != nil {
		if cleanPath(folder) == cleanPath(panDir()) {
			return panOrchestrator(nil, folder, panAddress)
		}
		return "", ""
	}
	if cleanPath(folder) == cleanPath(panDir()) {
		return panOrchestrator(all.Spaces, folder, panAddress)
	}
	return chiefOf(all.Spaces, folder, leadOf(folder), func(address string) []string {
		t, err := terminalOf(address)
		if err != nil || t.State != "live" {
			return nil
		}
		return t.Argv
	})
}

func panAddress() string {
	for _, name := range []string{"pan", "jack"} { // migration-allow
		t, err := terminalOf(name)
		if err == nil && t.State == "live" {
			if t.Address != "" {
				return t.Address
			}
			return name
		}
	}
	return ""
}

// panOrchestrator resolves Pan (live hc terminal named "pan", or legacy "jack") and also finds any
// space matching cleanPath(panDir()), so Runner starts receive both terminal and space.
func panOrchestrator(spaces []appSpace, folder string, pan func() string) (terminal, space string) {
	target := cleanPath(folder)
	for _, s := range spaces {
		if s.Machine == nil && s.Folder != "" && cleanPath(s.Folder) == target {
			space = s.ID
			break
		}
	}
	if pan != nil {
		terminal = pan()
	}
	return terminal, space
}

// leadOf is the name in mine/leads of a project's shepherd, if it is one of those.
func leadOf(folder string) string {
	files, _ := filepath.Glob(filepath.Join(mineDir(), "leads", "*", "lead.json"))
	for _, f := range files {
		var l lead
		if text, err := os.ReadFile(f); err == nil && json.Unmarshal(text, &l) == nil && cleanPath(l.Folder) == folder {
			return filepath.Base(filepath.Dir(f))
		}
	}
	return ""
}

// chiefOf finds the shepherd the way the Roadmap does: the session that runs the project's
// lead, else the agent in a tab called Shepherd (or legacy Orchestrator).
func chiefOf(spaces []appSpace, folder, lead string, argv func(string) []string) (terminal, space string) {
	for _, s := range spaces {
		if s.Machine != nil || s.Folder == "" || cleanPath(s.Folder) != folder {
			continue
		}
		for _, tab := range s.Tabs {
			for _, t := range tab.Terminals {
				if lead != "" {
					if a := argv(t.Terminal); len(a) > 1 && a[len(a)-2] == "lead" && a[len(a)-1] == lead {
						return t.Terminal, s.ID
					}
				} else if (tab.Name == "Shepherd" || tab.Name == "Orchestrator") && t.App != "" {
					return t.Terminal, s.ID
				}
			}
		}
	}
	return "", ""
}
