package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// What a theme file can't say: the picture behind the window, and the glass over it. Herdr decides
// the theme (its Settings, or the Theme button beside it); the bottom bar sees the change and runs
// `arcadery paint`. The app keeps a picture by its file name until it quits: a redrawn one needs a
// new name. A theme without a skin of its own gets the one of its lightness.
type skin struct{ picture, rail, session, line string }

var skins = map[string]skin{
	"umbra":  {"backgrounds/arcadery.png", "#111312b8", "#090b0aa6", "#ffffff24"},
	"cloud9": {"backgrounds/cloud9-2.png", "#b4d2dae4", "#e0e9e1f0", "#8cabb2ff"},
	"dawn":   {"backgrounds/dawn-2.png", "#dfc7b8e4", "#f1e4d5f0", "#b79f91ff"},
}

func skinFor(theme string, light bool) skin {
	if s, ok := skins[theme]; ok {
		return s
	}
	if light {
		return skins["cloud9"]
	}
	return skins["umbra"]
}

var rails = []string{"top-rail", "sidebar", "panel", "bar"}
var sessions = []string{"main", "pan-view"}

// paint is `arcadery paint <theme> light|dark [--keep]`. --keep also makes that lightness the
// person's choice, for the Theme button.
func paint(args []string) error {
	if len(args) < 2 || (args[1] != "light" && args[1] != "dark") || len(args) > 3 || (len(args) == 3 && args[2] != "--keep") {
		return errors.New("usage: arcadery paint <theme> light|dark [--keep]")
	}
	app, light := filepath.Join(mineDir(), ".."), args[1] == "light"
	err := change(filepath.Join(app, "layouts", "arcadery.json"), func(root *object) bool {
		return repaint(root, skinFor(args[0], light))
	})
	if err != nil {
		return err
	}
	if err := paintClaude(args[0], light); err != nil {
		return err
	}
	return change(filepath.Join(app, "settings.json"), func(s *object) bool {
		was := string(s.bytes())
		if len(args) == 3 {
			s.set("appearance", args[1])
		}
		contrast(s, light)
		return string(s.bytes()) != was
	})
}

// paintClaude gives Claude Code the colors that go with the theme (mine/claude/<theme>.json). It
// reloads the file by itself, in running sessions too. The person agreed to this on 2026-12-13.
// Nothing happens when they have no such theme.
func paintClaude(theme string, light bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if _, ok := skins[theme]; !ok {
		theme = map[bool]string{true: "cloud9", false: "umbra"}[light]
	}
	return dress(filepath.Join(home, ".claude", "themes", "umbra.json"), filepath.Join(mineDir(), "claude"), theme)
}

func dress(path, ours, theme string) error {
	now, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	// Edited by the person while on Umbra: that is the Umbra to come back to.
	known := false
	for name := range skins {
		if text, err := os.ReadFile(filepath.Join(ours, name+".json")); err == nil && string(text) == string(now) {
			known = true
		}
	}
	if !known && strings.Contains(string(now), `"base": "dark"`) {
		if err := replaceFile(filepath.Join(ours, "umbra.json"), now, 0o644); err != nil {
			return err
		}
	}
	want, err := os.ReadFile(filepath.Join(ours, theme+".json"))
	if err != nil || string(want) == string(now) {
		return err
	}
	return replaceFile(path, want, 0o644)
}

// contrast keeps terminals readable: programs that print pale text for a dark screen get it
// darkened on a light one. A value the person chose stays.
func contrast(s *object, light bool) {
	now := strings.TrimSpace(string(mustJSON(s.get("minimum_contrast"))))
	if light && (now == "1" || now == "null") {
		s.set("minimum_contrast", json.Number("4.5"))
	} else if !light && now == "4.5" {
		s.set("minimum_contrast", json.Number("1"))
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func repaint(root *object, s skin) bool {
	changed := false
	put := func(o *object, key, value string) {
		if o.text(key) != value {
			o.set(key, value)
			changed = true
		}
	}
	if picture, ok := root.get("background").(*object); ok {
		put(picture, "image", s.picture)
	}
	var walk func(n *object)
	walk = func(n *object) {
		id := n.text("id")
		if contains(rails, id) {
			put(n, "background", s.rail)
		}
		if contains(sessions, id) {
			put(n, "background", s.session)
		}
		if line, ok := n.get("divider").(*object); ok && strings.HasPrefix(line.text("color"), "#") {
			put(line, "color", s.line)
		}
		for _, c := range n.objects("children") {
			walk(c)
		}
	}
	walk(root)
	return changed
}

// change edits one of the app's files in place, in its own order, unless the app wrote meanwhile.
func change(path string, edit func(*object) bool) error {
	for range 5 {
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		o, err := parseOrdered(text)
		if err != nil {
			return err
		}
		if !edit(o) {
			return nil
		}
		if again, err := os.ReadFile(path); err != nil || string(again) != string(text) {
			continue
		}
		return replaceFile(path, o.bytes(), 0o644)
	}
	return errors.New(filepath.Base(path) + " keeps changing: try again")
}
