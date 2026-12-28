package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestRepaint(t *testing.T) {
	r := load(t, `{"background": {"fit": "cover", "image": "backgrounds/arcadery.png"}, "divider": {"color": "#ffffff24"}, "children": [
  {"id": "sidebar", "background": "#111312b8", "divider": {"color": "accent"}, "children": [{"id": "main", "background": "#090b0aa6"}, {"id": "other", "background": "#123456"}]}]}`)
	before := string(r.bytes())
	if repaint(r, skinFor("umbra", false)) {
		t.Error("nothing to change, yet it did")
	}
	if !repaint(r, skinFor("dawn", true)) {
		t.Error("not repainted")
	}
	got := string(r.bytes())
	for _, want := range []string{skins["dawn"].picture, skins["dawn"].rail, skins["dawn"].session, skins["dawn"].line, `"accent"`, "#123456"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
	repaint(r, skinFor("umbra", false))
	if string(r.bytes()) != before {
		t.Error("going back left something behind")
	}
	if skinFor("paper", true) != skins["cloud9"] || skinFor("moss", false) != skins["umbra"] {
		t.Error("a theme without a skin gets the one of its lightness")
	}
}

func TestContrast(t *testing.T) {
	s := load(t, `{"minimum_contrast": 1}`)
	contrast(s, true)
	if !strings.Contains(string(s.bytes()), "4.5") {
		t.Error("light needs more contrast")
	}
	contrast(s, false)
	if strings.Contains(string(s.bytes()), "4.5") {
		t.Error("dark goes back")
	}
	s = load(t, `{"minimum_contrast": 3}`)
	contrast(s, true)
	if !strings.Contains(string(s.bytes()), "3") {
		t.Error("the person's own value was lost")
	}
}

func TestDress(t *testing.T) {
	dir := t.TempDir()
	path, ours := filepath.Join(dir, "umbra.json"), filepath.Join(dir, "ours")
	os.Mkdir(ours, 0o755)
	put := func(p, text string) {
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	is := func(want string) {
		t.Helper()
		if got, _ := os.ReadFile(path); string(got) != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	put(filepath.Join(ours, "umbra.json"), `{"base": "dark"}`)
	put(filepath.Join(ours, "dawn.json"), `{"base": "light"}`)
	if err := dress(path, ours, "dawn"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("made a theme the person doesn't have")
	}
	put(path, `{"base": "dark", "mine": 1}`)
	dress(path, ours, "dawn")
	is(`{"base": "light"}`)
	dress(path, ours, "umbra")
	is(`{"base": "dark", "mine": 1}`)
}

// The light themes must read wherever text sits: on the rails, the sessions and the panels, with
// the darkest part of the picture behind them.
func TestLightThemesRead(t *testing.T) {
	lum := func(c [3]float64) float64 {
		var l [3]float64
		for i, v := range c {
			if l[i] = v / 12.92; v > .04045 {
				l[i] = math.Pow((v+.055)/1.055, 2.4)
			}
		}
		return .2126*l[0] + .7152*l[1] + .0722*l[2]
	}
	hex := func(s string) (c [3]float64, alpha float64) {
		n, err := strconv.ParseUint((s + "ff")[1:9], 16, 64)
		if err != nil {
			t.Fatal(s, err)
		}
		return [3]float64{float64(n>>24) / 255, float64(n>>16&255) / 255, float64(n>>8&255) / 255}, float64(n&255) / 255
	}
	for name, dark := range map[string]string{"dawn": "#775d73", "cloud9": "#4a8fae"} {
		var theme struct {
			Foreground string
			Ansi       []string
			Colors     map[string]string
		}
		text, err := os.ReadFile(filepath.Join("..", "themes", name+".json"))
		if err != nil || json.Unmarshal(text, &theme) != nil {
			t.Fatal(name, err)
		}
		reads := func(what, ink, glass string, want float64) {
			t.Helper()
			top, a := hex(glass)
			under, _ := hex(dark)
			for i := range top {
				top[i] = top[i]*a + under[i]*(1-a)
			}
			c, _ := hex(ink)
			x, y := lum(c), lum(top)
			if got := (math.Max(x, y) + .05) / (math.Min(x, y) + .05); got < want {
				t.Errorf("%s: %s on %s is %.2f, want %.1f", name, what, glass, got, want)
			}
		}
		for _, glass := range []string{skins[name].rail, skins[name].session, theme.Colors["surface"] + "ee"} {
			reads("text", theme.Foreground, glass, 7)
			reads("muted", theme.Colors["muted"], glass, 7)
			for _, k := range []string{"dim", "accent", "working", "blocked", "done"} {
				reads(k, theme.Colors[k], glass, 4.9)
			}
			reads("idle", theme.Colors["idle"], glass, 3)
		}
		for _, c := range theme.Ansi {
			reads("terminal "+c, c, skins[name].session, 4.9)
		}
	}
}
