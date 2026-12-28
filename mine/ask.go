package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// A decision for the person: an agent asks with `arcadery ask`, Arcadery shows the options
// (mods/arcadery/asks.js), the person picks, and `arcadery answer` types it into the agent's
// terminal. One file per ask in mine/asks while it is open.

const askUsage = `usage:
  arcadery ask "<question>" [--why "<what they need to know>"] [--many] [--version <v>]
               --best "<option>: <what it means>" --option "<option>: <what it means>" ...
               [--and "<next question>" --option ... ]
                          put up to 4 questions to the person, each with 2 to 4 options. --best is the
                          option you recommend. --many: more than one may be picked. End your turn after
                          it: the answer arrives as the person's next message
  arcadery ask --list      what is open from here
  arcadery ask --drop <id> take it back: answered in the chat, or no longer needed`

type option struct {
	Label string `json:"label"`
	About string `json:"about,omitempty"`
	Best  bool   `json:"best,omitempty"`
}

type question struct {
	Text    string   `json:"text"`
	Why     string   `json:"why,omitempty"`
	Many    bool     `json:"many,omitempty"`
	Options []option `json:"options"`
}

type ask struct {
	ID        string     `json:"id"`
	Terminal  string     `json:"terminal"`
	Born      int64      `json:"born,omitempty"` // when that terminal started: numbers are used again
	Lead      string     `json:"lead,omitempty"` // a shepherd's id, or pan: their session may move to another terminal
	Folder    string     `json:"folder"`
	Version   string     `json:"version,omitempty"`
	Asked     time.Time  `json:"asked"`
	Questions []question `json:"questions"`
}

func askDir() string { return filepath.Join(mineDir(), "asks") }

func askRun(args []string) error {
	terminal := os.Getenv("HC_TERMINAL_ID")
	if len(args) == 1 && args[0] == "--list" {
		for _, a := range openAsks(askDir()) {
			if terminal == "" || a.Terminal == terminal {
				fmt.Printf("%s  %s\n", a.ID, a.Questions[0].Text)
			}
		}
		return nil
	}
	if len(args) == 2 && args[0] == "--drop" {
		a, err := readAsk(askDir(), args[1])
		if err != nil {
			return err
		}
		if terminal != "" && a.Terminal != terminal {
			return errors.New("another session asked that")
		}
		return os.Remove(askPath(askDir(), a.ID))
	}
	a, err := parseAsk(args)
	if err != nil {
		return err
	}
	if terminal == "" {
		return errors.New("run this in the session that asks: the answer goes back to it")
	}
	a.Terminal, a.Asked = terminal, time.Now().UTC().Truncate(time.Second)
	a.Folder, _ = os.Getwd()
	if s, err := seatOf(terminal); err == nil {
		a.Lead, a.Born = s.lead(), s.Created
		if s.Cwd != "" {
			a.Folder = s.Cwd
		}
	}
	for _, old := range openAsks(askDir()) {
		if s, err := seatOf(old.Terminal); old.Lead == "" && (err != nil || !s.asked(old)) {
			os.Remove(askPath(askDir(), old.ID)) // whoever asked it is gone
			continue
		}
		if old.Terminal == terminal && old.Questions[0].Text == a.Questions[0].Text {
			a.ID = old.ID // asked again: the newer wording counts
		}
	}
	if a.ID == "" {
		a.ID = strconv.FormatInt(time.Now().UnixMilli(), 36)
	}
	text, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(askDir(), 0o755); err != nil {
		return err
	}
	if err := replaceFile(askPath(askDir(), a.ID), append(text, '\n'), 0o600); err != nil {
		return err
	}
	fmt.Printf("Asked (%s). The person sees it in Arcadery. End your turn now: the answer arrives as their next message.\nIf they answer here in the chat instead, run: arcadery ask --drop %s\n", a.ID, a.ID)
	return nil
}

// seat is a terminal, and who sits there.
type seat struct {
	Name    string   `json:"name"`
	Argv    []string `json:"argv"`
	Cwd     string   `json:"cwd"`
	State   string   `json:"state"`
	Created int64    `json:"created_ms"`
}

func seatOf(terminal string) (seat, error) {
	var s seat
	out, err := exec.Command("hc", "get", terminal, "--json").Output()
	if err == nil {
		err = json.Unmarshal(out, &s)
	}
	if err == nil && s.State != "live" {
		err = errors.New("that session has ended")
	}
	return s, err
}

func (s seat) lead() string {
	if n := len(s.Argv); n > 1 && s.Argv[n-2] == "lead" {
		return s.Argv[n-1]
	}
	if s.Name == "pan" || s.Name == "jack" { // migration-allow
		return "pan"
	}
	return ""
}

func (s seat) asked(a ask) bool {
	if a.Lead != "" {
		return s.lead() == a.Lead
	}
	return a.Born == 0 || a.Born == s.Created
}

func parseAsk(args []string) (ask, error) {
	var a ask
	if len(args) == 0 || strings.HasPrefix(args[0], "--") {
		return a, errors.New(askUsage)
	}
	a.Questions = []question{{Text: clean(args[0])}}
	for i := 1; i < len(args); i++ {
		q := &a.Questions[len(a.Questions)-1]
		if args[i] == "--many" {
			q.Many = true
			continue
		}
		if i+1 >= len(args) {
			return a, errors.New(askUsage)
		}
		name, value := args[i], clean(args[i+1])
		i++
		switch name {
		case "--why":
			q.Why = value
		case "--version":
			a.Version = value
		case "--and":
			a.Questions = append(a.Questions, question{Text: value})
		case "--option", "--best":
			title, about, _ := strings.Cut(value, ": ")
			q.Options = append(q.Options, option{Label: strings.TrimSpace(title), About: strings.TrimSpace(about), Best: name == "--best"})
		default:
			return a, errors.New(askUsage)
		}
	}
	if len(a.Questions) > 4 {
		return a, errors.New("at most 4 questions at once: ask the ones that hold you up")
	}
	for _, q := range a.Questions {
		best := 0
		seen := map[string]bool{}
		for _, o := range q.Options {
			if o.Best {
				best++
			}
			if o.Label == "" || seen[o.Label] {
				return a, fmt.Errorf("%q has an empty option or the same one twice", q.Text)
			}
			seen[o.Label] = true
			if len([]rune(o.Label)) > 48 {
				return a, fmt.Errorf("keep an option's name short (48 letters), what it means goes after a colon: %q", o.Label)
			}
		}
		switch {
		case q.Text == "":
			return a, errors.New("a question is empty")
		case len([]rune(q.Text)) > 220:
			return a, fmt.Errorf("keep the question to one sentence, the background goes in --why: %q", q.Text)
		case len(q.Options) < 2 || len(q.Options) > 4:
			return a, fmt.Errorf("give 2 to 4 options for %q. They can always write something else", q.Text)
		case best > 1 && !q.Many:
			return a, fmt.Errorf("recommend one option, not %d, for %q", best, q.Text)
		}
	}
	return a, nil
}

func clean(s string) string { return strings.Join(strings.Fields(s), " ") }

func askPath(dir, id string) string { return filepath.Join(dir, filepath.Base(id)+".json") }

func readAsk(dir, id string) (ask, error) {
	var a ask
	text, err := os.ReadFile(askPath(dir, id))
	if errors.Is(err, os.ErrNotExist) {
		return a, errors.New("that question isn't open any more")
	} else if err != nil {
		return a, err
	}
	err = json.Unmarshal(text, &a)
	if err == nil && (a.ID != id || len(a.Questions) == 0) {
		err = errors.New("that question can't be read")
	}
	return a, err
}

func openAsks(dir string) []ask {
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	var out []ask
	for _, f := range files {
		if a, err := readAsk(dir, strings.TrimSuffix(filepath.Base(f), ".json")); err == nil {
			out = append(out, a)
		}
	}
	return out
}

// What was picked for one question, by the option's place, and what the person wrote.
type picked struct {
	Options []int  `json:"options"`
	Text    string `json:"text"`
}

// answerRun is `arcadery answer <id> <terminal> '<json: a picked per question>'`: Arcadery's own, from
// a click of the person. No agent answers for them.
func answerRun(args []string) error {
	if os.Getenv("HC_TERMINAL_ID") != "" {
		return errors.New("only the person answers, in Arcadery")
	}
	if len(args) != 3 {
		return errors.New("usage: arcadery answer <id> <terminal> <answers>")
	}
	a, err := readAsk(askDir(), args[0])
	if err != nil {
		return err
	}
	var picks []picked
	if err := json.Unmarshal([]byte(args[2]), &picks); err != nil {
		return err
	}
	say, err := answerText(a, picks)
	if err != nil {
		return err
	}
	// Never to another program that now has the same number.
	if s, err := seatOf(args[1]); err != nil || !s.asked(a) {
		return errors.New("the session that asked is gone: answer in its project's chat")
	}
	// Taken away first, so that a second click can't answer twice. Put back if it can't be delivered.
	path := askPath(askDir(), a.ID)
	sending := path + ".sending"
	if err := os.Rename(path, sending); err != nil {
		return errors.New("that question isn't open any more")
	}
	if out, err := exec.Command("hc", "send", args[1], say).CombinedOutput(); err != nil {
		os.Rename(sending, path)
		return fmt.Errorf("the answer didn't get through: %s", clean(string(out)))
	}
	return os.Remove(sending)
}

func answerText(a ask, picks []picked) (string, error) {
	if len(picks) != len(a.Questions) {
		return "", errors.New("every question needs an answer")
	}
	var b strings.Builder
	b.WriteString("My answer, picked in Arcadery")
	if a.Version != "" {
		b.WriteString(" (" + a.Version + ")")
	}
	b.WriteString(":")
	for i, q := range a.Questions {
		var parts []string
		for _, n := range picks[i].Options {
			if n < 0 || n >= len(q.Options) {
				return "", errors.New("there is no such option")
			}
			parts = append(parts, q.Options[n].Label)
		}
		if len(parts) > 1 && !q.Many {
			return "", errors.New("pick one option")
		}
		text := strings.TrimSpace(picks[i].Text)
		if len(parts) == 0 && text == "" {
			return "", errors.New("every question needs an answer")
		}
		fmt.Fprintf(&b, "\n- %s → %s", q.Text, strings.Join(parts, ", "))
		if text != "" {
			if len(parts) > 0 {
				b.WriteString(". ")
			}
			b.WriteString(text)
		}
	}
	return b.String(), nil
}
