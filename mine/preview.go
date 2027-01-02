package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// `arcadery preview <checkout>` shows a checkout's Roadmap panel or Delivery in a second window of the app
// for a moment, and keeps pictures of it: the mods of a worktree aren't live, and the person's window is
// not the place to try them. Everything runs on a copy in a folder of its own, with a home, a core and
// a shepherd of its own, and all of it is gone at the end.

const previewUsage = `usage: arcadery preview <checkout> --panel roadmap|delivery|overview [--width <px>] [--do "<action>"]... [--shot <file.png>]
                       [--roadmap <file>] [--run <file> [--alive]] [--asks <file>] [--mode barrage|flock|solo] [--keep]
  opens a second window with that checkout's panel, on a made-up project or a copy of --roadmap, does the actions
  in order and saves a picture after each (file-1.png, file-2.png), or one alone when there is one or none
  --run      a run file (as in ~/.cache/mine/runs) of the project shown; with --alive its runner is a stand-in that can be stopped
  --asks     a JSON file (single ask or array of asks) seeded into the preview's mine/asks before opening
  --mode     the person's mode there; without it none is set
  --keep     leaves the window open, and prints the command that ends it
actions:
  ask <version>        press Start
  pick <way>           press barrage, flock or solo in the start box
  cancel               press Cancel in it
  plan <version>       press Plan
  continue <version>   press Continue, or Tell it again
  stop <version>       press Stop; once more is Stop it
  dismiss <version>    press Dismiss
  step <key>           open Step Config dialog for a step (plan|build|review|test|ship|live|retro)
  confirm              open Step Config confirmation view
  risk <version>       open Start Risk Warning dialog for a version
  wizard               open Setup Wizard dialog
  automap              open Auto-map disclosure dialog
  modes                open Mode Labels settings dialog
  decide <id>          open Ask decision overlay for a seeded ask id
  closeDialog          close the active Arcadery dialog
  wait <seconds>
  agents <n>           the subagents the running Solo version's session has at work, from then on; those no longer
                       at work are done. In --roadmap, that step's "by" names the session "preview"
  hold <seconds>       the next message to the shepherd, or saving the mode, takes so long
  shepherd working|idle|blocked|none
                       what the stand-in shepherd reports; none ends it`

//go:embed testdata/preview
var previewFiles embed.FS

// What never goes into the copy: history, agents' notes and conversations, open questions, the
// person's mode, the built helper, old errors, and what the app itself remembers.
var previewLeft = []string{"shared.json", "seen.json", "window.json", "view.json", "telemetry", "data", "herdr-app.sock", ".git", "mine/leads", "mine/asks", "mine/pan", "mine/jack", "mine/mode", "mine/dynamic-workflows", "mine/bin", "*.error"} // migration-allow

const (
	previewLoads          = 30 * time.Second // the panel has its roadmap
	previewOpens          = 30 * time.Second // the window answers
	previewHeld           = 1200 * time.Millisecond
	previewHidden         = " || !window()?.visible"                    // in working.js: asks nothing while hidden
	previewAnchor         = "    this.runner = new RunnerControls();\n" // where the driver goes in roadmap & delivery
	previewOverviewAnchor = "    this.handle = cx.focus_handle();\n"    // where the driver goes in overview
)

type previewAsked struct {
	checkout, panel, shot, roadmap, run, asks, mode string
	width                                           int
	alive, keep                                     bool
	do                                              [][]string
}

var previewAskIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func previewRun(args []string) error {
	a, err := previewArgs(args)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), termSignals()...)
	defer cancel()
	return a.show(ctx, os.Stdout)
}

var previewActions = map[string]func(arg string) bool{
	"ask":         func(x string) bool { return semver(x) != nil || isJiraKey(x) },
	"plan":        func(x string) bool { return semver(x) != nil || isJiraKey(x) },
	"continue":    func(x string) bool { return semver(x) != nil || isJiraKey(x) },
	"stop":        func(x string) bool { return semver(x) != nil || isJiraKey(x) },
	"dismiss":     func(x string) bool { return semver(x) != nil || isJiraKey(x) },
	"cancel":      func(x string) bool { return x == "" },
	"pick":        func(x string) bool { return normalizeModeArg(x) != "" },
	"step":        func(x string) bool { return isValidStep(x) },
	"confirm":     func(x string) bool { return x == "" || isValidStep(x) },
	"risk":        func(x string) bool { return x == "" || semver(x) != nil || isJiraKey(x) },
	"wizard":      func(x string) bool { return x == "" },
	"automap":     func(x string) bool { return x == "" },
	"modes":       func(x string) bool { return x == "" },
	"decide":      func(x string) bool { return previewAskIDRe.MatchString(x) },
	"closeDialog": func(x string) bool { return x == "" },
	"wait":        isSeconds,
	"hold":        isSeconds,
	"agents":      func(x string) bool { n, err := strconv.Atoi(x); return err == nil && n >= 0 && n <= 20 },
	"shepherd":    func(x string) bool { return contains([]string{"working", "idle", "blocked", "none"}, x) },
}

func isSeconds(x string) bool { n, err := strconv.Atoi(x); return err == nil && n > 0 && n <= 600 }

func previewArgs(args []string) (previewAsked, error) {
	a := previewAsked{shot: "preview.png"}
	for i := 0; i < len(args); i++ {
		name, isFlag := strings.CutPrefix(args[i], "--")
		if !isFlag {
			if a.checkout != "" {
				return a, errors.New(previewUsage)
			}
			a.checkout = args[i]
			continue
		}
		if name == "keep" || name == "alive" {
			a.keep, a.alive = a.keep || name == "keep", a.alive || name == "alive"
			continue
		}
		if i++; i == len(args) {
			return a, errors.New(previewUsage)
		}
		switch x := args[i]; name {
		case "panel":
			a.panel = x
		case "width":
			n, err := strconv.Atoi(x)
			if err != nil || n < 160 || n > 3000 {
				return a, fmt.Errorf("--width %s: say it in pixels, 160 to 3000", x)
			}
			a.width = n
		case "shot":
			a.shot = x
		case "roadmap":
			a.roadmap = x
		case "run":
			a.run = x
		case "asks":
			a.asks = x
		case "mode":
			if wayNames[x] == "" {
				return a, fmt.Errorf("--mode %s: it is barrage, flock or solo", x)
			}
			a.mode = x
		case "do":
			words := strings.Fields(x)
			if len(words) == 0 || len(words) > 2 || previewActions[words[0]] == nil || !previewActions[words[0]](strings.Join(words[1:], " ")) {
				return a, fmt.Errorf("--do %q isn't an action\n%s", x, previewUsage)
			}
			a.do = append(a.do, words)
		default:
			return a, errors.New(previewUsage)
		}
	}
	if a.checkout == "" || (a.panel != "roadmap" && a.panel != "delivery" && a.panel != "overview") || a.alive && a.run == "" {
		return a, errors.New(previewUsage)
	}
	a.checkout = cleanPath(a.checkout)
	if s, err := os.Stat(filepath.Join(a.checkout, "mods", "arcadery")); err != nil || !s.IsDir() {
		return a, fmt.Errorf("%s isn't a checkout of Arcadery: it has no mods/arcadery", a.checkout)
	}
	var err error
	a.shot, err = filepath.Abs(a.shot)
	return a, err
}

// preview is one that is up: its folder and what runs in it.
type preview struct {
	home, app    string // the folder that is its HOME, and Arcadery's place in it
	env          []string
	window       *exec.Cmd
	died         chan struct{} // closed when the window's program ends
	runner       *exec.Cmd
	runnerCancel context.CancelFunc
	runnerDone   chan struct{} // closed when the stand-in runner exits
	n            int
	agentsAt     int // how many made-up subagents there are
}

func (a previewAsked) show(ctx context.Context, out io.Writer) (err error) {
	// Not in the system's temporary folder on Unix: a socket's path may have about 100 characters.
	home, err := os.MkdirTemp(previewTempBase(), "arc")
	if err != nil {
		return err
	}
	p := &preview{home: home, app: filepath.Join(home, ".config", "herdr-app")}
	hc, err := exec.LookPath("hc")
	if err != nil {
		os.RemoveAll(home)
		return err
	}
	p.env = previewEnv(os.Environ(), home, hc)
	defer func() {
		if a.keep && err == nil {
			fmt.Fprintf(out, "It is left open. To end it:\n  %s\n", p.endCommand())
			return
		}
		p.end()
	}()
	if err := p.prepare(ctx, a); err != nil {
		return previewStopped(ctx, err)
	}
	if err := p.open(ctx, a.panel); err != nil {
		return previewStopped(ctx, p.with(err))
	}
	shots := a.shots()
	if len(a.do) == 0 {
		if err := p.picture(ctx, shots[0], out); err != nil {
			return previewStopped(ctx, p.with(err))
		}
	}
	for i, words := range a.do {
		if err := p.act(ctx, a.panel, words); err != nil {
			return previewStopped(ctx, p.with(fmt.Errorf("%s: %w", strings.Join(words, " "), err)))
		}
		if err := p.picture(ctx, shots[i], out); err != nil {
			return previewStopped(ctx, p.with(err))
		}
	}
	for _, e := range p.errors() {
		fmt.Fprintln(out, e)
	}
	sent := strings.TrimSpace(p.read("shepherd/sent"))
	if sent == "" {
		sent = "nothing"
	}
	fmt.Fprintf(out, "The shepherd was sent: %s\n", sent)
	if len(p.errors()) > 0 {
		return errors.New("a mod has an error")
	}
	return nil
}

func previewStopped(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return errStopped
	}
	return err
}

// shots names the pictures: one alone keeps the name asked for.
func (a previewAsked) shots() []string {
	if len(a.do) < 2 {
		return []string{a.shot}
	}
	var out []string
	ext := filepath.Ext(a.shot)
	for i := range a.do {
		out = append(out, fmt.Sprintf("%s-%d%s", strings.TrimSuffix(a.shot, ext), i+1, ext))
	}
	return out
}

// previewEnv is what everything in a preview is started with: nothing in it leads to the person's app,
// core or files.
func previewEnv(from []string, home, hc string) []string {
	return previewEnvForOS(runtime.GOOS, from, home, hc)
}

func previewEnvForOS(goos string, from []string, home, hc string) []string {
	var env []string
	path := "/usr/bin:/bin"
	if goos == "windows" {
		path = ""
	}
	pathSep := string(os.PathListSeparator)
	if goos == "windows" {
		pathSep = ";"
	} else if goos != runtime.GOOS {
		pathSep = ":"
	}
	for _, x := range from {
		name, value, _ := strings.Cut(x, "=")
		upper := strings.ToUpper(name)
		if upper == "PATH" {
			path = value
			continue
		}
		if upper == "HOME" || upper == "USERPROFILE" || upper == "ARCADERY_PREVIEW_GUARD" ||
			strings.HasPrefix(upper, "HC_") || strings.HasPrefix(upper, "HERDR_") ||
			strings.HasPrefix(upper, "XDG_") || strings.HasPrefix(upper, "CLAUDE") ||
			strings.HasPrefix(upper, "ANTHROPIC") {
			continue
		}
		env = append(env, x)
	}
	binDir := filepath.Join(home, "bin")
	fullPath := binDir
	if path != "" {
		fullPath = binDir + pathSep + path
	}
	return append(env,
		"HOME="+home,
		"USERPROFILE="+home,
		"PATH="+fullPath,
		"HERDR_APP_HOME="+filepath.Join(home, ".config", "herdr-app"),
		"HERDR_APP_NO_UPDATE=1",
		"ARCADERY_PREVIEW_GUARD=1",
		"DO_NOT_TRACK=1", // each would count as a new user of the app
		"HC_SESSION="+filepath.Base(home),
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"XDG_STATE_HOME="+filepath.Join(home, ".local", "state"),
		"XDG_DATA_HOME="+filepath.Join(home, ".local", "share"),
		"XDG_CACHE_HOME="+filepath.Join(home, ".cache"),
		"XDG_RUNTIME_DIR="+filepath.Join(home, ".run"),
		"PREVIEW_HC="+hc,
		"PREVIEW_HOLD="+filepath.Join(home, "hold"),
	)
}

func (p *preview) project() string { return filepath.Join(p.app, "mine", "pan") }

func (p *preview) read(name string) string {
	text, _ := os.ReadFile(filepath.Join(p.app, name))
	return string(text)
}

func (p *preview) write(name, text string, mode os.FileMode) error {
	path := filepath.Join(p.app, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return replaceFile(path, []byte(text), mode)
}

// call runs a program of the preview's to its end.
func (p *preview) call(ctx context.Context, limit time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env, cmd.Dir, cmd.WaitDelay = p.env, p.home, time.Second
	if out := p.which(name); out != "" {
		cmd.Path, cmd.Err = out, nil
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args[:min(1, len(args))], ""), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// which finds a program the way the preview's own programs would: its small hc comes first.
func (p *preview) which(name string) string {
	if strings.ContainsAny(name, `/\`) {
		return ""
	}
	candidates := []string{name}
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(name), ".exe") {
		candidates = append(candidates, name+".exe")
	}
	for _, c := range candidates {
		path := filepath.Join(p.home, "bin", c)
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

// prepare makes the copy: the checkout's files, its helper, the layout, the driver and the project.
func (p *preview) prepare(ctx context.Context, a previewAsked) error {
	for _, d := range []string{p.app, filepath.Join(p.home, "bin"), filepath.Join(p.home, ".run"), filepath.Join(p.home, ".cache", "mine", "runs"), filepath.Join(p.app, "shepherd")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	if err := p.copy(ctx, a.checkout); err != nil {
		return err
	}
	if err := p.helper(ctx, a.checkout); err != nil {
		return err
	}
	builtBin := filepath.Join(p.app, "mine", "bin", arcaderyBinName())
	for _, tool := range []string{"stand-in-shepherd", "hc"} {
		dst := filepath.Join(p.home, "bin", previewExeName(tool))
		if err := copyBinaryFile(builtBin, dst); err != nil {
			return err
		}
	}
	layout, err := previewLayout([]byte(p.read("layouts/arcadery.json")), a.panel, a.width)
	if err != nil {
		return err
	}
	if err := p.write("layouts/arcadery.json", string(layout), 0o644); err != nil {
		return err
	}
	if err := p.write("mods/arcadery/drive.js", string(previewFile("drive.js")), 0o644); err != nil {
		return err
	}
	for file, cfg := range map[string]struct{ name, anchor string }{
		"roadmap.js":  {"roadmap", previewAnchor},
		"diagram.js":  {"delivery", previewAnchor},
		"overview.js": {"overview", previewOverviewAnchor},
	} {
		text := p.read("mods/arcadery/" + file)
		if strings.Count(text, cfg.anchor) != 1 {
			return fmt.Errorf("mods/arcadery/%s has no line %q for the preview's driver", file, strings.TrimSpace(cfg.anchor))
		}
		text = "import { drive } from \"./drive.js\";\n" + strings.Replace(text, cfg.anchor, cfg.anchor+"    drive(this, \""+cfg.name+"\", cx);\n", 1)
		if err := p.write("mods/arcadery/"+file, text, 0o644); err != nil {
			return err
		}
	}
	// The window may stand behind the person's others, which counts as hidden: its pictures need the numbers anyway.
	working := p.read("mods/arcadery/working.js")
	if strings.Count(working, previewHidden) != 1 {
		return fmt.Errorf("mods/arcadery/working.js has no %q for the preview to leave out", previewHidden)
	}
	if err := p.write("mods/arcadery/working.js", strings.Replace(working, previewHidden, "", 1), 0o644); err != nil {
		return err
	}
	plan := previewFile("roadmap.json")
	if a.roadmap != "" {
		if plan, err = os.ReadFile(a.roadmap); err != nil {
			return err
		}
	}
	if err := p.write("mine/pan/roadmap.json", string(plan), 0o644); err != nil {
		return err
	}
	if a.mode != "" {
		if err := p.write("mine/mode", a.mode+"\n", 0o644); err != nil {
			return err
		}
	}
	if a.run != "" {
		if err := p.carry(a); err != nil {
			return err
		}
	}
	if a.asks != "" {
		if err := p.seedAsks(a.asks); err != nil {
			return err
		}
	}
	// Without this the app greets a new home, over everything.
	if err := p.write("shared.json", `{"frame.welcomed":"finished"}`, 0o600); err != nil {
		return err
	}
	// A folder of its own for whatever asks git.
	if _, err := p.call(ctx, 20*time.Second, "git", "init", "-q", "-b", "main", p.app); err != nil {
		return err
	}
	if _, err := p.call(ctx, time.Minute, "herdr-app", "check", filepath.Join(p.app, "mods", "arcadery")); err != nil {
		return err
	}
	if s, statErr := os.Stat(filepath.Join(p.app, "mods", "arcadery-dialog")); statErr == nil && s.IsDir() {
		if _, err := p.call(ctx, time.Minute, "herdr-app", "check", filepath.Join(p.app, "mods", "arcadery-dialog")); err != nil {
			return err
		}
	}
	return nil
}

func previewExeName(name string) string {
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(name), ".exe") {
		return name + ".exe"
	}
	return name
}

func copyBinaryFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func previewShouldSkip(relSlash string) bool {
	base := filepath.Base(relSlash)
	for _, pat := range previewLeft {
		if strings.HasPrefix(pat, "*") {
			if ok, _ := filepath.Match(pat, base); ok {
				return true
			}
			continue
		}
		if relSlash == pat || strings.HasPrefix(relSlash, pat+"/") {
			return true
		}
	}
	return false
}

// copy takes the checkout's files, without what is left out, in pure Go (no rsync).
func (p *preview) copy(ctx context.Context, checkout string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return copyDirNoSymlinks(checkout, p.app, func(rel string, _ fs.DirEntry) bool {
		return previewShouldSkip(rel)
	})
}

func previewFile(name string) []byte {
	text, err := fs.ReadFile(previewFiles, "testdata/preview/"+name)
	if err != nil {
		panic(err)
	}
	return text
}

// helper builds the checkout's binary directly as mine/bin/arcadery(.exe). Preview safety is
// enforced inside main.go when ARCADERY_PREVIEW_GUARD=1 is set (no .sh wrappers or symlinks).
func (p *preview) helper(ctx context.Context, checkout string) error {
	bin := filepath.Join(p.app, "mine", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return err
	}
	ver := buildVersion
	if out, err := exec.CommandContext(ctx, "git", "-C", checkout, "describe", "--tags", "--always").Output(); err == nil {
		if v := strings.TrimSpace(string(out)); v != "" {
			ver = v
		}
	}
	args := []string{"build"}
	if ver != "" && ver != "dev" {
		args = append(args, "-ldflags", "-X main.buildVersion="+ver)
	}
	args = append(args, "-o", filepath.Join(bin, arcaderyBinName()), ".")
	build := exec.CommandContext(ctx, "go", args...)
	build.Dir = filepath.Join(checkout, "mine") // with the person's own build cache
	if out, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("its helper doesn't build: %w\n%s", err, out)
	}
	return nil
}

// carry puts the run file in the preview's own place. Whose process it names is looked up on the
// whole machine, and Stop ends it, so the one in the file is never kept.
func (p *preview) carry(a previewAsked) error {
	text, err := os.ReadFile(a.run)
	if err != nil {
		return err
	}
	pid, began := 0, ""
	if a.alive {
		p.runnerCtxStart()
		if err := p.runner.Start(); err != nil {
			p.runnerCancel()
			p.runner, p.runnerCancel, p.runnerDone = nil, nil, nil
			return err
		}
		done := p.runnerDone
		cmd := p.runner
		go func() {
			_ = cmd.Wait()
			close(done)
		}()
		pid, began = p.runner.Process.Pid, beganAt(p.runner.Process.Pid)
	}
	out, version, err := previewRunFile(text, p.project(), pid, began)
	if err != nil {
		return fmt.Errorf("%s: %w", a.run, err)
	}
	return os.WriteFile(filepath.Join(p.home, ".cache", "mine", "runs", "pan-"+version+".json"), out, 0o600)
}

func (p *preview) runnerCtxStart() {
	ctx, cancel := context.WithCancel(context.Background())
	p.runner = exec.CommandContext(ctx, filepath.Join(p.app, "mine", "bin", arcaderyBinName()), "_preview-sleep", "3600")
	p.runnerCancel = cancel
	p.runnerDone = make(chan struct{})
}

func previewRunFile(text []byte, folder string, pid int, began string) (out []byte, version string, err error) {
	var r map[string]any
	if err := json.Unmarshal(text, &r); err != nil {
		return nil, "", err
	}
	version, _ = r["version"].(string)
	if semver(version) == nil && !isJiraKey(version) {
		return nil, "", errors.New("it names no version")
	}
	r["folder"], r["pid"], r["began"] = folder, pid, began
	out, err = json.MarshalIndent(r, "", "  ")
	return out, version, err
}

func previewAsksFile(text []byte) ([]ask, error) {
	trimmed := strings.TrimSpace(string(text))
	if trimmed == "" {
		return nil, errors.New("asks file is empty")
	}
	var list []ask
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil, err
		}
	} else {
		var one ask
		if err := json.Unmarshal([]byte(trimmed), &one); err != nil {
			return nil, err
		}
		list = []ask{one}
	}
	if len(list) == 0 {
		return nil, errors.New("asks file has no asks")
	}
	now := time.Now().UTC().Truncate(time.Second)
	for i := range list {
		if !previewAskIDRe.MatchString(list[i].ID) {
			return nil, fmt.Errorf("invalid ask id %q", list[i].ID)
		}
		if len(list[i].Questions) == 0 {
			return nil, fmt.Errorf("ask %q has no questions", list[i].ID)
		}
		if strings.TrimSpace(list[i].Lead) == "" {
			list[i].Lead = "pan"
		}
		if list[i].Asked.IsZero() {
			list[i].Asked = now
		}
	}
	return list, nil
}

func (p *preview) seedAsks(path string) error {
	text, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	list, err := previewAsksFile(text)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for _, a := range list {
		if a.Folder == "" {
			a.Folder = p.project()
		}
		out, err := json.MarshalIndent(a, "", "  ")
		if err != nil {
			return err
		}
		if err := p.write(filepath.Join("mine", "asks", a.ID+".json"), string(out), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// previewLayout is Arcadery's own layout with only what is looked at: Delivery and the Roadmap panel side by
// side, the one asked for at that width, and the bar, which runs the watches both live on. Pan's
// terminal isn't in it.
func previewLayout(text []byte, panel string, width int) ([]byte, error) {
	var root map[string]any
	if err := json.Unmarshal(text, &root); err != nil {
		return nil, fmt.Errorf("layouts/arcadery.json: %w", err)
	}
	part := map[string]map[string]any{}
	for _, id := range []string{"sheet", "stage", "pan-view", "pan-body", "panel", "panel-body", "waiting", "bar"} {
		if part[id] = find(root, id); part[id] == nil {
			return nil, fmt.Errorf("layouts/arcadery.json has no %q", id)
		}
	}
	keep := func(in string, ids ...string) {
		children, _ := part[in]["children"].([]any)
		part[in]["children"] = slices.DeleteFunc(children, func(c any) bool {
			child, _ := c.(map[string]any)
			id, _ := child["id"].(string)
			return !contains(ids, id)
		})
	}
	keep("pan-body", "pan-diagram", "pan-flow")
	keep("pan-view", "pan-body")
	if panel == "overview" {
		keep("stage", "overview", "pan-view")
		part["pan-body"]["active"], part["stage"]["active"], part["panel-body"]["active"] = "pan-diagram", "overview", "roadmap"
		part["panel"]["hidden"] = true
	} else {
		keep("stage", "pan-view")
		part["pan-body"]["active"], part["stage"]["active"], part["panel-body"]["active"] = "pan-diagram", "pan-view", "roadmap"
		delete(part["panel"], "hidden")
	}
	if width > 0 {
		sized, other := part["panel"], part["stage"]
		if panel == "delivery" || panel == "overview" {
			sized, other = other, sized
			delete(other, "max")
		}
		sized["size"] = map[string]any{"px": width}
		sized["min"] = min(width, 52)
		delete(other, "size")
	}
	delete(root, "options")          // they name parts that are gone
	part["waiting"]["hidden"] = true // the bar shows and hides it
	root["children"] = []any{part["sheet"], part["waiting"], part["bar"]}
	return json.MarshalIndent(root, "", "  ")
}

// open starts the stand-in shepherd and the window, and returns once the panel is ready.
func (p *preview) open(ctx context.Context, panel string) error {
	if err := p.shepherd(ctx, "idle"); err != nil {
		return err
	}
	if err := p.start("herdr-app"); err != nil {
		return err
	}
	if err := p.until(ctx, previewOpens, "the window didn't open", func() bool {
		_, err := p.call(ctx, 5*time.Second, "herdr-app", "status")
		return err == nil
	}); err != nil {
		return err
	}
	if _, err := p.call(ctx, 10*time.Second, "herdr-app", "do", "layout.switch", `{"name":"arcadery"}`); err != nil {
		return err
	}
	return p.until(ctx, previewLoads, "the panel didn't load in 30 seconds", func() bool {
		if panel == "overview" {
			return p.read("ready-overview") != ""
		}
		return p.read("ready-roadmap") != "" && p.read("ready-delivery") != ""
	})
}

// start runs the window's program. What it prints goes into a file, not through this command: with --keep
// it goes on after the command, and the app aborts when it can't print.
func (p *preview) start(name string, args ...string) error {
	out, err := os.Create(filepath.Join(p.home, "window.log"))
	if err != nil {
		return err
	}
	defer out.Close()
	p.window = exec.Command(name, args...)
	p.window.Env, p.window.Dir = p.env, p.home
	p.window.Stdout, p.window.Stderr = out, out
	if err := p.window.Start(); err != nil {
		return err
	}
	p.died = make(chan struct{})
	go func() { p.window.Wait(); close(p.died) }()
	return nil
}

func (p *preview) said() string {
	text, _ := os.ReadFile(filepath.Join(p.home, "window.log"))
	return strings.TrimSpace(string(text))
}

func (p *preview) until(ctx context.Context, limit time.Duration, what string, done func() bool) error {
	for end := time.Now().Add(limit); ; {
		if done() {
			return nil
		}
		if e := p.errors(); len(e) > 0 {
			return errors.New("a mod doesn't load")
		}
		if time.Now().After(end) {
			return errors.New(what)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-p.died:
			return errors.New("the window closed by itself: " + p.said())
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// shepherd is a script in a terminal with Pan's name that reports a status, or no terminal at all.
func (p *preview) shepherd(ctx context.Context, status string) error {
	_, gone := p.call(ctx, 10*time.Second, "hc", "get", "pan")
	if status == "none" {
		if gone == nil {
			_, err := p.call(ctx, 20*time.Second, "hc", "kill", "pan")
			return err
		}
		return nil
	}
	if err := p.write("shepherd/status", status, 0o644); err != nil || gone == nil {
		return err
	}
	_, err := p.call(ctx, 30*time.Second, "hc", "run", "--bg", "--name", "pan", "--cwd", p.project(), "--", filepath.Join(p.home, "bin", previewExeName("stand-in-shepherd")), filepath.Join(p.app, "shepherd"))
	return err
}

// agents writes what Claude Code would for that many subagents at work: made-up transcripts of the session
// "preview", and a finished one for each that was at work before and no longer is.
func (p *preview) agents(n int) error {
	dir := filepath.Join(p.home, ".claude", "projects", "preview", "preview", "subagents")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for i := 1; i <= max(n, p.agentsAt); i++ {
		base := filepath.Join(dir, fmt.Sprintf("agent-%d", i))
		record := fmt.Sprintf(`{"type":"assistant","timestamp":%q,"message":{"stop_reason":"tool_use","content":[]}}`+"\n", time.Now().UTC().Format(time.RFC3339Nano))
		if err := os.WriteFile(base+".jsonl", []byte(record), 0o600); err != nil {
			return err
		}
		if err := os.WriteFile(base+".meta.json", []byte(fmt.Sprintf(`{"description":"build: piece %d","finished":%t}`, i, i > n)), 0o600); err != nil {
			return err
		}
	}
	p.agentsAt = max(n, p.agentsAt)
	return nil
}

func (p *preview) act(ctx context.Context, panel string, words []string) error {
	pause := previewHeld
	switch arg := words[len(words)-1]; words[0] {
	case "wait":
		n, _ := strconv.Atoi(arg)
		pause = time.Duration(n) * time.Second
	case "agents":
		n, _ := strconv.Atoi(arg)
		if err := p.agents(n); err != nil {
			return err
		}
		pause = 7 * time.Second // the app asks every five
	case "hold":
		if err := os.WriteFile(filepath.Join(p.home, "hold"), []byte(arg), 0o644); err != nil {
			return err
		}
	case "shepherd":
		if err := p.shepherd(ctx, arg); err != nil {
			return err
		}
		pause += time.Second // it looks once a second
	default:
		p.n++
		if err := p.write("drive", fmt.Sprintf("%d %s %s", p.n, panel, strings.Join(words, " ")), 0o644); err != nil {
			return err
		}
		did := fmt.Sprintf("did-%d", p.n)
		if err := p.until(ctx, 10*time.Second, "the panel didn't take it", func() bool { return p.read(did) != "" }); err != nil {
			return err
		}
		if said := p.read(did); said != "yes" {
			return errors.New(said)
		}
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-p.died:
		return errors.New("the window closed by itself: " + p.said())
	case <-time.After(pause):
		return nil
	}
}

func (p *preview) picture(ctx context.Context, to string, out io.Writer) error {
	if _, err := p.call(ctx, 20*time.Second, "herdr-app", "shot", to); err != nil {
		return err
	}
	if s, err := os.Stat(to); err != nil || s.Size() == 0 {
		return fmt.Errorf("no picture at %s", to)
	}
	fmt.Fprintln(out, to)
	return nil
}

// errors are the *.error files the app writes beside what it couldn't load.
func (p *preview) errors() []string {
	var out []string
	filepath.WalkDir(p.app, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".error") {
			text, _ := os.ReadFile(path)
			rel, relErr := filepath.Rel(p.app, path)
			if relErr != nil {
				rel = path
			}
			out = append(out, fmt.Sprintf("%s: %s", filepath.ToSlash(rel), strings.TrimSpace(string(text))))
		}
		return nil
	})
	return out
}

func (p *preview) with(err error) error {
	return errors.New(strings.Join(append([]string{err.Error()}, p.errors()...), "\n"))
}

// end stops everything of the preview's and takes its folder away, whatever state it is in.
func (p *preview) end() {
	if p.window != nil && p.window.Process != nil {
		_ = stopProcess(p.window.Process)
		select {
		case <-p.died:
		case <-time.After(5 * time.Second):
			p.window.Process.Kill()
			<-p.died
		}
	}
	if p.runnerCancel != nil {
		p.runnerCancel()
		if p.runnerDone != nil {
			<-p.runnerDone
		}
	}
	p.call(context.Background(), 20*time.Second, "hc", "server", "stop")
	for i := 0; i < 20 && os.RemoveAll(p.home) != nil; i++ { // something may still be writing its last
		time.Sleep(250 * time.Millisecond)
	}
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)

func shellQuote(s string) string {
	if plainWord.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// endCommand does by hand what end does.
func (p *preview) endCommand() string {
	pids := strconv.Itoa(p.window.Process.Pid)
	if p.runner != nil && p.runner.Process != nil {
		alive := true
		if p.runnerDone != nil {
			select {
			case <-p.runnerDone:
				alive = false
			default:
			}
		}
		if alive {
			pids += " " + strconv.Itoa(p.runner.Process.Pid)
		}
	}
	var env []string
	for _, x := range p.env {
		name, value, _ := strings.Cut(x, "=")
		if name == "HOME" || name == "HC_SESSION" || strings.HasPrefix(name, "XDG_") {
			env = append(env, name+"="+shellQuote(value))
		}
	}
	return fmt.Sprintf("kill %s; env -u HC_TERMINAL_ID %s hc server stop; rm -rf %s", pids, strings.Join(env, " "), shellQuote(p.home))
}
