package main

import (
	"bufio"
	"encoding/base64"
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
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	errSymlinkLoop = errors.New("too many levels of symbolic links")
	errNotDir      = errors.New("not a directory")
	errLockBusy    = errors.New("resource temporarily unavailable")
)

var httpURLRe = regexp.MustCompile(`^https?://\S+$`)

func isHTTPURL(s string) bool {
	return httpURLRe.MatchString(s)
}

func appHomeFor(home string) string {
	if v := strings.TrimSpace(os.Getenv("HERDR_APP_HOME")); v != "" {
		return filepath.Clean(v)
	}
	return filepath.Join(home, ".config", "herdr-app")
}

// appHomeDir returns Arcadery's home directory, honoring HERDR_APP_HOME so Go and Herdr's
// appHome() always agree on every platform (especially Windows).
func appHomeDir() string {
	home, _ := os.UserHomeDir()
	return appHomeFor(home)
}

func arcaderyBinName() string {
	if runtime.GOOS == "windows" {
		return "arcadery.exe"
	}
	return "arcadery"
}

func arcaderyBin() string {
	return filepath.Join(mineDir(), "bin", arcaderyBinName())
}

// formatOursForOS quotes exe for the target platform's shell (cmd.exe on Windows needs
// plain double quotes without Go %q backslash escaping).
func formatOursForOS(goos, exe, name string) string {
	if goos == "windows" {
		return fmt.Sprintf("\"%s\" %s", exe, name)
	}
	return fmt.Sprintf("%q %s", exe, name)
}

func openCmd(args []string) error {
	if len(args) == 2 && args[0] == "--app" {
		app := strings.TrimSpace(args[1])
		if app == "" {
			return errors.New("usage: arcadery open <https://...> | arcadery open --app <name>")
		}
		return sysOpenApp(app)
	}
	if len(args) != 1 {
		return errors.New("usage: arcadery open <https://...> | arcadery open --app <name>")
	}
	raw := strings.TrimSpace(args[0])
	if !isHTTPURL(raw) {
		return fmt.Errorf("refused to open non-http(s) URL: %q", raw)
	}
	return sysOpenURL(raw)
}

func listLeadsCmd(out io.Writer) error {
	root := filepath.Join(mineDir(), "leads")
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			_, werr := fmt.Fprintln(out, "[]")
			return werr
		}
		return err
	}
	leads := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		id := entry.Name()
		raw, err := os.ReadFile(filepath.Join(root, id, "lead.json"))
		if err != nil {
			continue
		}
		var item map[string]any
		if json.Unmarshal(raw, &item) != nil || item == nil {
			continue
		}
		item["id"] = id
		leads = append(leads, item)
	}
	sort.Slice(leads, func(i, j int) bool {
		a, _ := leads[i]["id"].(string)
		b, _ := leads[j]["id"].(string)
		return a < b
	})
	raw, err := json.Marshal(leads)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, string(raw))
	return err
}

func listAsksCmd(out io.Writer) error {
	dir := filepath.Join(mineDir(), "asks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	asks := make([]json.RawMessage, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		var check map[string]any
		if json.Unmarshal(raw, &check) != nil || check == nil {
			continue
		}
		asks = append(asks, json.RawMessage(raw))
	}
	raw, err := json.Marshal(asks)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, string(raw))
	return err
}

// copyDirNoSymlinks copies src tree into dst using pure Go file I/O without os.Symlink.
func copyDirNoSymlinks(src, dst string, skip func(rel string, d fs.DirEntry) bool) error {
	src = filepath.Clean(src)
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		relSlash := filepath.ToSlash(rel)
		if skip != nil && skip(relSlash, d) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		info, err := os.Stat(path) // dereferences symlinks when copying into non-symlink destination
		if err != nil {
			if d.Type()&os.ModeSymlink != 0 {
				return nil // skip dangling symlinks
			}
			return err
		}
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

func consumePreviewHold() {
	path := strings.TrimSpace(os.Getenv("PREVIEW_HOLD"))
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return
	}
	_ = os.Remove(path)
	if secs, err := strconv.ParseFloat(text, 64); err == nil && secs > 0 {
		time.Sleep(time.Duration(secs * float64(time.Second)))
	}
}

func previewGuardCheck(args []string) error {
	if len(args) == 0 {
		return nil
	}
	switch args[0] {
	case "pan", "pan-run", "pan-restart", "pan-view",
		"jack", "jack-run", "jack-restart", "jack-view", // deprecated alias: jack
		"lead", "on", "codex", "grok", "connect", "disconnect", "preview":
		return fmt.Errorf("this is a preview: it starts no agent and no runner (%s)", args[0])
	case "workflow":
		sub := ""
		if len(args) > 1 {
			sub = args[1]
		}
		switch sub {
		case "status", "stop", "dismiss":
			return nil
		default:
			if sub != "" {
				return fmt.Errorf("this is a preview: it starts no agent and no runner (workflow %s)", sub)
			}
			return errors.New("this is a preview: it starts no agent and no runner (workflow)")
		}
	case "mode":
		if len(args) == 2 && normalizeModeArg(args[1]) != "" {
			consumePreviewHold()
		}
	case "dynamic":
		if len(args) == 2 && (args[1] == "on" || args[1] == "off") {
			consumePreviewHold()
		}
	}
	return nil
}

func previewHC(args []string) int {
	if len(args) > 0 && args[0] == "send" {
		consumePreviewHold()
	}
	realHC := strings.TrimSpace(os.Getenv("PREVIEW_HC"))
	if realHC == "" {
		fmt.Fprintln(os.Stderr, "arcadery: PREVIEW_HC is not set")
		return 1
	}
	c := exec.Command(realHC, args...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode()
		}
		fmt.Fprintln(os.Stderr, "arcadery:", err)
		return 1
	}
	return 0
}

func previewShepherd(args []string) error {
	if len(args) < 1 {
		return errors.New("usage: _preview-shepherd <dir>")
	}
	dir := args[0]
	sentPath := filepath.Join(dir, "sent")
	statusPath := filepath.Join(dir, "status")

	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			line := sc.Text()
			if line == "" {
				continue
			}
			if f, err := os.OpenFile(sentPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
				_, _ = fmt.Fprintln(f, line)
				_ = f.Close()
			}
		}
	}()

	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, termSignals()...)
	defer signal.Stop(sigs)

	was := ""
	emit := func() {
		raw, err := os.ReadFile(statusPath)
		if err != nil {
			return
		}
		now := strings.TrimSpace(string(raw))
		if now == "" || now == was {
			return
		}
		was = now
		msg := base64.StdEncoding.EncodeToString([]byte("A stand-in, " + now))
		fmt.Printf("\x1b]7501;state=%s:app=claude-code:msg=%s\x1b\\", now, msg)
	}
	emit()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-sigs:
			return nil
		case <-done:
			return nil
		case <-tick.C:
			emit()
		}
	}
}

func previewSleep(args []string) error {
	secs := 3600
	if len(args) > 0 {
		if n, err := strconv.Atoi(args[0]); err == nil && n >= 0 {
			secs = n
		}
	}
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, termSignals()...)
	defer signal.Stop(sigs)
	select {
	case <-sigs:
		return nil
	case <-time.After(time.Duration(secs) * time.Second):
		return nil
	}
}

func previewReady(args []string) error {
	if len(args) != 2 {
		return errors.New("usage: _preview-ready <path> <text>")
	}
	if err := os.MkdirAll(filepath.Dir(args[0]), 0o755); err != nil {
		return err
	}
	return os.WriteFile(args[0], []byte(args[1]), 0o644)
}
