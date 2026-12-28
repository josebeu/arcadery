package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// target is a program whose status line can be ours.
type target struct {
	name, settings string
	extra          map[string]any
}

func targets() []target {
	home, _ := os.UserHomeDir()
	return []target{
		{"claude", filepath.Join(home, ".claude", "settings.json"), nil},
		{"agy", filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"), map[string]any{"stack_with_default": true}},
	}
}

// before is where the status line we replaced is kept.
func before(name string) string {
	return filepath.Join(mineDir(), "before-"+name+".json")
}

func ours(name string) (string, error) {
	exe, err := os.Executable()
	return formatOursForOS(runtime.GOOS, exe, name), err
}

type skillsManifest struct {
	Managed []string `json:"managed"`
}

func skillsManifestPath(mDir string) string {
	return filepath.Join(mDir, "skills-manifest.json")
}

func readSkillsManifest(mDir string) map[string]bool {
	managed := map[string]bool{}
	raw, err := os.ReadFile(skillsManifestPath(mDir))
	if err != nil {
		return managed
	}
	var m skillsManifest
	if json.Unmarshal(raw, &m) == nil {
		for _, name := range m.Managed {
			if name != "" {
				managed[name] = true
			}
		}
	}
	return managed
}

// installSkills copies Arcadery's managed skills into ~/.claude/skills without symlinks
// (skills-claude wins over skills, matching skillDirFor(claude, name)). Existing skills
// not recorded in skills-manifest.json are left untouched.
func installSkills(home, mDir string) error {
	claudeDir := filepath.Join(home, ".claude")
	if st, err := os.Stat(claudeDir); err != nil || !st.IsDir() {
		return nil // Claude Code not installed
	}
	sources := map[string]string{}
	for _, sub := range []string{"skills", "skills-claude"} {
		dir := filepath.Join(mDir, sub)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			src := filepath.Join(dir, entry.Name())
			if _, err := os.Stat(filepath.Join(src, "SKILL.md")); err != nil {
				continue
			}
			// skills-claude is read second and overrides skills.
			sources[entry.Name()] = src
		}
	}
	if len(sources) == 0 {
		return nil
	}
	destRoot := filepath.Join(claudeDir, "skills")
	if err := os.MkdirAll(destRoot, 0o755); err != nil {
		return err
	}
	prevManaged := readSkillsManifest(mDir)
	var names []string
	for name := range sources {
		names = append(names, name)
	}
	sort.Strings(names)

	var nextManaged []string
	for _, name := range names {
		dst := filepath.Join(destRoot, name)
		_, statErr := os.Lstat(dst)
		exists := statErr == nil
		if exists && !prevManaged[name] {
			// Pre-existing user/company skill: leave untouched and never record as managed.
			continue
		}
		if exists {
			if err := os.RemoveAll(dst); err != nil {
				return err
			}
		}
		if err := copyDirNoSymlinks(sources[name], dst, nil); err != nil {
			return err
		}
		nextManaged = append(nextManaged, name)
	}
	// Remove obsolete managed skills that are no longer shipped.
	for name := range prevManaged {
		if _, ok := sources[name]; ok {
			continue
		}
		if isSafeSkillName(name) {
			_ = os.RemoveAll(filepath.Join(destRoot, name))
		}
	}
	raw, err := json.MarshalIndent(skillsManifest{Managed: nextManaged}, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(skillsManifestPath(mDir), append(raw, '\n'), 0o644)
}

func isSafeSkillName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\")
}

func uninstallSkills(home, mDir string) error {
	path := skillsManifestPath(mDir)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	managed := readSkillsManifest(mDir)
	destRoot := filepath.Join(home, ".claude", "skills")
	for name := range managed {
		if !isSafeSkillName(name) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(destRoot, name))
	}
	_ = os.Remove(path)
	return nil
}

func connect() error {
	if err := os.MkdirAll(cacheDir(), 0o755); err != nil {
		return err
	}
	for _, t := range targets() {
		if _, err := os.Stat(filepath.Dir(t.settings)); err != nil {
			continue // not installed
		}
		cmd, err := ours(t.name)
		if err != nil {
			return err
		}
		doc, err := readDoc(t.settings)
		if err != nil {
			return err
		}
		if was := doc.get("statusLine"); was != nil && string(was) != "null" && commandOf(was) != cmd {
			if err := replaceFile(before(t.name), was, 0o600); err != nil {
				return err
			}
		}
		v := map[string]any{"type": "command", "command": cmd}
		for k, x := range t.extra {
			v[k] = x
		}
		raw, err := json.MarshalIndent(v, "  ", "  ")
		if err != nil {
			return err
		}
		doc.set("statusLine", raw)
		if err := doc.write(t.settings); err != nil {
			return err
		}
		fmt.Println("connected", t.name)
	}
	home, _ := os.UserHomeDir()
	if err := installSkills(home, mineDir()); err != nil {
		return err
	}
	return nil
}

func disconnect() error {
	for _, t := range targets() {
		doc, err := readDoc(t.settings)
		if err != nil {
			return err
		}
		cmd, err := ours(t.name)
		if err != nil {
			return err
		}
		if commandOf(doc.get("statusLine")) != cmd {
			continue // someone else's by now
		}
		was, _ := os.ReadFile(before(t.name))
		doc.set("statusLine", was)
		if err := doc.write(t.settings); err != nil {
			return err
		}
		os.Remove(before(t.name))
		fmt.Println("disconnected", t.name)
	}
	home, _ := os.UserHomeDir()
	return uninstallSkills(home, mineDir())
}

func commandOf(raw []byte) string {
	var v struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal(raw, &v)
	return v.Command
}

// forward hands the same input to the status line Claude Code had before ours, so
// whatever relied on it keeps working.
func forward(in []byte) {
	was, err := os.ReadFile(before("claude"))
	cmd := commandOf(was)
	if err != nil || cmd == "" {
		return
	}
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	c := shellCommandContext(ctx, cmd)
	c.Stdin = bytes.NewReader(in)
	c.WaitDelay = 200 * time.Millisecond
	out, _ := c.Output()
	if s := strings.TrimRight(string(out), "\n"); s != "" {
		fmt.Println(s)
	}
}

// doc is a JSON object edited in place: the order and text of every other key stay.
type doc struct {
	keys []string
	vals map[string]json.RawMessage
}

func readDoc(path string) (*doc, error) {
	d := &doc{vals: map[string]json.RawMessage{}}
	text, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) || (err == nil && len(bytes.TrimSpace(text)) == 0) {
		return d, nil
	}
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(text))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, fmt.Errorf("%s isn't a JSON object", path)
	}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		d.set(k.(string), v)
	}
	if _, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return d, nil
}

func (d *doc) get(key string) json.RawMessage { return d.vals[key] }

// set replaces a key where it stands, or adds it last; an empty value removes it.
func (d *doc) set(key string, v json.RawMessage) {
	_, had := d.vals[key]
	if len(v) == 0 {
		delete(d.vals, key)
		for i, k := range d.keys {
			if k == key {
				d.keys = append(d.keys[:i], d.keys[i+1:]...)
				break
			}
		}
		return
	}
	if !had {
		d.keys = append(d.keys, key)
	}
	d.vals[key] = v
}

func (d *doc) write(path string) error {
	var b bytes.Buffer
	b.WriteString("{")
	for i, k := range d.keys {
		if i > 0 {
			b.WriteString(",")
		}
		name, _ := json.Marshal(k)
		fmt.Fprintf(&b, "\n  %s: %s", name, d.vals[k])
	}
	b.WriteString("\n}\n")
	if !json.Valid(b.Bytes()) {
		return fmt.Errorf("refusing to write broken JSON to %s", path)
	}
	mode := os.FileMode(0o600)
	if i, err := os.Stat(path); err == nil {
		mode = i.Mode().Perm()
	}
	// Follow a link, so a settings file kept in a dotfiles repo stays linked.
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	return replaceFile(path, b.Bytes(), mode)
}
