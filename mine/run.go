package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// A run is one version being carried by `arcadery workflow` (workflow.go), kept in
// ~/.cache/mine/runs. It is written before everything the runner starts, so that a runner
// started again finds it; while the process in it lives, nobody else moves the version's stage.
// What step the version is in is in roadmap.json, never here.
type run struct {
	Folder   string `json:"folder"`
	Version  string `json:"version"`
	Pid      int    `json:"pid"`
	Began    string `json:"began"`              // when that process started: numbers are used again
	Terminal string `json:"terminal,omitempty"` // where the runner says what it does
	Space    string `json:"space,omitempty"`    // the project's place in the window
	State    string `json:"state"`              // running, stopped, ended (waits for the person), flagged, done, taken (Solo has it)
	Say      string `json:"say,omitempty"`
	Waiting  string `json:"waiting,omitempty"` // what the person must do; also on the stage once there is one
	Code     string `json:"code,omitempty"`    // which kind of failure that is (failureCodes), gone with it
	Left     string `json:"left,omitempty"`    // the sessions it left open when it stopped or ended, as it said then
	Ending   string `json:"ending,omitempty"`  // what Left begins with, however many are still open
	Open     []open `json:"open,omitempty"`    // those sessions, to say it again as it is by then

	Branch   string `json:"branch,omitempty"`
	Worktree string `json:"worktree,omitempty"`
	Base     string `json:"base,omitempty"`   // the commit of main it was built on
	Commit   string `json:"commit,omitempty"` // what is being reviewed and tested

	Asked    *inquiry   `json:"asked,omitempty"`
	Brief    string     `json:"brief,omitempty"`
	Findings *findings  `json:"findings,omitempty"`
	Told     string     `json:"told,omitempty"` // the commit it was told is ready to ship
	Sessions []*session `json:"sessions,omitempty"`
	Updated  time.Time  `json:"updated"`

	path string
}

// open is a session a run left open.
type open struct {
	Name     string `json:"name"`
	Why      string `json:"why"`
	Terminal string `json:"terminal"`
	Born     int64  `json:"born,omitempty"`
	Current  bool   `json:"current,omitempty"` // Continue goes back to it
}

// inquiry is what the shepherd was asked; the answer comes with `arcadery roadmap answer`.
type inquiry struct {
	About string    `json:"about"`
	At    time.Time `json:"at"`
	Tried time.Time `json:"tried,omitzero"` // when sending it last began
	Sent  bool      `json:"sent"`           // and hc said it arrived
	Say   string    `json:"say,omitempty"`  // go or stop
	Text  string    `json:"text,omitempty"`
}

// findings are what sends a version back to its builder, for one round.
type findings struct {
	Round int    `json:"round"`
	Text  string `json:"text"`
}

// session is one agent's part in one round of a step. The builder keeps its conversation, so
// it has an entry for each round with the same ID.
type session struct {
	Step     string    `json:"step"`
	Round    int       `json:"round"`
	Skill    string    `json:"skill"`
	Print    string    `json:"fingerprint"`
	Harness    string    `json:"harness"`
	Model      string    `json:"model"`
	Effort     string    `json:"effort,omitempty"`
	ID       string    `json:"id,omitempty"`     // its conversation's
	Mark     string    `json:"mark"`             // how that one began
	Reopen   bool      `json:"reopen,omitempty"` // on another model: its old terminal is closed first
	Ref      string    `json:"ref"`              // in the last message it was sent
	Message  string    `json:"message"`          // that message
	Sent     bool      `json:"sent"`             // about to be sent, or sent
	Opening  time.Time `json:"opening,omitzero"` // when its terminal was asked for, until that is known
	Terminal string    `json:"terminal,omitempty"`
	Born     int64     `json:"born,omitempty"`
	Folder     string    `json:"folder"`
	Commit     string    `json:"commit,omitempty"`
	ReviewSize string    `json:"reviewSize,omitempty"`
	Started     time.Time     `json:"started"`
	Ended       time.Time     `json:"ended,omitzero"`
	LegStarted  time.Time     `json:"leg_started,omitzero"` // when this leg's budget started (reset on go after STOPPED)
	Paused      time.Duration `json:"paused,omitempty"`     // non-counting time (person-waits + stopped/crashed gaps)
	WaitBegan   time.Time     `json:"wait_began,omitzero"`  // start of the current wait stretch
	LastLook    time.Time     `json:"last_look,omitzero"`   // last look while runner was alive (for Stop/crash gap)
	WrapUpAt    time.Time     `json:"wrap_up_at,omitzero"`  // when wrap-up was sent in this leg
	WrapPaused  time.Duration `json:"wrap_paused,omitempty"` // Paused when wrap-up was sent
	Nudged      bool          `json:"nudged,omitempty"`     // asked once for its verdict
	Retried     bool          `json:"retried,omitempty"`    // broke down and was opened again, which is done once
	Stops       int       `json:"stops,omitempty"`         // times the shepherd has sent a stopped builder on
	LastStop    string    `json:"last_stop,omitempty"`     // reason of the last STOPPED the shepherd answered go to
	LastStopSet bool      `json:"last_stop_set,omitempty"` // LastStop is set, including for a bare STOPPED
	Skills   string    `json:"skills,omitempty"` // its own copy of its skill: all of it that the session can reach
	Dialog   bool      `json:"dialog,omitempty"` // one covered it before its task arrived
	Resent   bool      `json:"resent,omitempty"` // and the task was typed in once more
	Verdict  string    `json:"verdict,omitempty"`
	Report   string    `json:"report,omitempty"`

	Unlimited []string `json:"unlimited,omitempty"` // what its harness loads all the same

	Tab     string      `json:"tab,omitempty"`     // its terminal's, in the window
	Tokens  *tokenCount `json:"tokens,omitempty"`  // what it had used when its step was recorded
	Over    bool        `json:"over,omitempty"`    // its step ended: its terminal and worktree go
	Closed  bool        `json:"closed,omitempty"`  // and have gone
	Cleanup string      `json:"cleanup,omitempty"` // what held that up, or what was kept
}

func runsDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cache", "mine", "runs")
}

func (r *run) save() error {
	for i := 1; r.path == ""; i++ {
		name := fmt.Sprintf("%s-%s", filepath.Base(r.Folder), r.Version)
		if i > 1 {
			name += "-" + folderKey(r.Folder)
		}
		if i > 2 {
			name += fmt.Sprintf("-%d", i-1)
		}
		path := filepath.Join(runsDir(), name+".json")
		// Never over another project with a folder of the same name, nor over what can't be read.
		if had, err := readRun(path); errors.Is(err, os.ErrNotExist) || err == nil && sameFolder(had.Folder, r.Folder) && had.Version == r.Version {
			r.path = path
		}
		if i == 20 {
			return fmt.Errorf("no place for the run in %s", runsDir())
		}
	}
	if err := os.MkdirAll(runsDir(), 0o700); err != nil {
		return err
	}
	r.Updated = time.Now().UTC().Truncate(time.Second)
	text, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(r.path, append(text, '\n'), 0o600)
}

// sameFolder says whether two spellings name one folder.
func sameFolder(a, b string) bool { return folderID(a) == folderID(b) }

// folderID is what all spellings of a folder have in common. Mac and Windows don't tell upper from
// lower case.
func folderID(folder string) string {
	folder = cleanPath(folder)
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		folder = strings.ToLower(folder)
	}
	return folder
}

func folderKey(folder string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(folder)))[:8]
}

func readRun(path string) (*run, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	r := &run{path: path}
	if err := json.Unmarshal(text, r); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return r, nil
}

func allRuns() []*run {
	files, _ := filepath.Glob(filepath.Join(runsDir(), "*.json"))
	var out []*run
	for _, f := range files {
		if r, err := readRun(f); err == nil && r.Version != "" {
			out = append(out, r)
		}
	}
	return out
}

func runOf(folder, version string) *run {
	for _, r := range allRuns() {
		if r.Version == version && sameFolder(r.Folder, folder) {
			return r
		}
	}
	return nil
}

// handedOver is a version that is with its shepherd: the runner only closes what it opened.
func (r *run) handedOver() bool {
	return r.State == "done" || r.State == "flagged" || r.State == takenState
}

func (r *run) alive() bool {
	if !processAlive(r.Pid) {
		return false
	}
	now := beganAt(r.Pid)
	return now == "" || r.Began == "" || now == r.Began
}

// certain is alive without a doubt, as a signal needs: the process there is the one that began then.
func (r *run) certain() bool {
	return r.alive() && r.Began != "" && beganAt(r.Pid) == r.Began
}

// carriedBy is the living runner that has this version, if it isn't this process. Asked from one
// of its sessions' worktrees, which hold a copy of roadmap.json, the answer is the same.
func carriedBy(folder, version string) *run {
	for _, r := range allRuns() {
		// One that has handed its version over only closes what it opened.
		if r.Version != version || r.Pid == os.Getpid() || r.handedOver() {
			continue
		}
		places := []string{r.Folder, r.Worktree}
		for _, s := range r.Sessions {
			places = append(places, s.Folder)
		}
		for _, p := range places {
			if p != "" && sameFolder(folder, p) && r.alive() {
				return r
			}
		}
	}
	return nil
}

// holdProject lets one runner into a project. The system lets go of it when the process ends,
// however it ends.
func holdProject(folder string) (*os.File, error) {
	if err := os.MkdirAll(runsDir(), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(runsDir(), fmt.Sprintf("%s-%s.lock", filepath.Base(folderID(folder)), folderKey(folderID(folder)))), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFileExclusive(f, true); err != nil {
		f.Close()
		return nil, errors.New("a runner is already carrying a version of this project")
	}
	return f, nil
}
