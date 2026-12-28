package main

import (
	"strings"
	"testing"
)

func TestParseAsk(t *testing.T) {
	a, err := parseAsk([]string{"Which first?", "--why", "Both  are live", "--version", "1.2.0", "--best", "Login: safer", "--option", "Pages",
		"--and", "Drop what?", "--many", "--option", "A", "--option", "B: the old one"})
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Questions) != 2 || a.Version != "1.2.0" || a.Questions[0].Why != "Both are live" || !a.Questions[0].Options[0].Best ||
		a.Questions[0].Options[0].About != "safer" || !a.Questions[1].Many || a.Questions[1].Options[1].Label != "B" {
		t.Errorf("%+v", a)
	}
	for name, args := range map[string][]string{
		"no question": {"--option", "A"},
		"one option":  {"Q", "--option", "A"},
		"five":        {"Q", "--option", "A", "--option", "B", "--option", "C", "--option", "D", "--option", "E"},
		"same twice":  {"Q", "--option", "A", "--option", "A: again"},
		"two best":    {"Q", "--best", "A", "--best", "B"},
		"long name":   {"Q", "--option", strings.Repeat("a", 60), "--option", "B"},
		"no value":    {"Q", "--option"},
		"unknown":     {"Q", "--maybe", "A"},
	} {
		if _, err := parseAsk(args); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestAsked(t *testing.T) {
	beta := seat{Argv: []string{"arcadery", "lead", "beta"}, Created: 5}
	for name, c := range map[string]struct {
		s    seat
		a    ask
		want bool
	}{
		"same session":         {seat{Created: 3}, ask{Born: 3}, true},
		"number used again":    {seat{Created: 9}, ask{Born: 3}, false},
		"orchestrator moved":   {beta, ask{Lead: "beta", Born: 3}, true},
		"another orchestrator": {beta, ask{Lead: "alpha", Born: 5}, false},
		"pan moved":            {seat{Name: "pan", Created: 9}, ask{Lead: "pan", Born: 3}, true},
		"legacy jack moved":    {seat{Name: "jack", Created: 9}, ask{Lead: "pan", Born: 3}, true},
	} {
		if got := c.s.asked(c.a); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestAnswerText(t *testing.T) {
	a, _ := parseAsk([]string{"Which first?", "--option", "Login", "--option", "Pages", "--and", "Drop what?", "--many", "--option", "A", "--option", "B"})
	got, err := answerText(a, []picked{{Options: []int{0}, Text: "today"}, {Options: []int{0, 1}}})
	if want := "My answer, picked in Arcadery:\n- Which first? → Login. today\n- Drop what? → A, B"; err != nil || got != want {
		t.Errorf("%q %v", got, err)
	}
	for _, bad := range [][]picked{{{Options: []int{0}}}, {{}, {Text: "x"}}, {{Options: []int{0, 1}}, {Text: "x"}}, {{Options: []int{7}}, {Text: "x"}}} {
		if _, err := answerText(a, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	t.Setenv("HC_TERMINAL_ID", "t1")
	if answerRun([]string{"x", "t1", "[]"}) == nil {
		t.Error("an agent answered for the person")
	}
}
