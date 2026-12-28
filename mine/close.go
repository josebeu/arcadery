package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The runner closes what it opened, once its step is over: the session, its tab, and for a review
// or a test its worktree. Never a session that is at work or in front of the person, never a
// worktree with files git doesn't track, never the build branch's worktree.

// over marks the sessions whose part is done. sweep closes them when they can be.
func (w *workflow) over(which func(*session) bool) error {
	for _, s := range w.r.Sessions {
		if !s.Closed && which(s) {
			s.Over = true
		}
	}
	if err := w.r.save(); err != nil {
		return err
	}
	w.sweep()
	return nil
}

func (w *workflow) closing() (left []*session) {
	for _, s := range w.r.Sessions {
		if s.Over && !s.Closed {
			left = append(left, s)
		}
	}
	return left
}

// sweep closes what it can of what is over. It never waits: it is tried again at every pause.
func (w *workflow) sweep() {
	for _, s := range w.closing() {
		had := s.Cleanup
		done, why := w.close(s)
		s.Closed = done
		switch {
		case !done:
			s.Cleanup = "waiting: " + why
		case why != "" && strings.HasPrefix(had, "waiting: "):
			s.Cleanup = "waited until " + strings.TrimPrefix(had, "waiting: ") + " was over; " + why
		case strings.HasPrefix(had, "waiting: "):
			s.Cleanup = "waited: " + strings.TrimPrefix(had, "waiting: ") + ". Closed since"
		default:
			s.Cleanup = why
		}
		if s.Closed || s.Cleanup != had {
			w.r.save()
		}
	}
}

// close ends a session, closes its tab and removes its worktree. When it can't yet, why says so.
func (w *workflow) close(s *session) (done bool, why string) {
	// A later message to the same conversation has the terminal now.
	for _, x := range w.r.Sessions {
		if x != s && !x.Over && x.Terminal != "" && x.Terminal == s.Terminal {
			return true, ""
		}
	}
	note, why := w.closeTerminal(s)
	if why != "" {
		return false, why
	}
	if s.Harness == opencodeCLI {
		os.Remove(opencodeConfigPath(s.ID)) // its config file went with it
	}
	w.dropSkill(s) // first: the runner's own copy never keeps a worktree
	if kept := w.removeTree(s); kept != "" {
		note = append(note, kept)
	}
	return true, strings.Join(note, "; ")
}

// closeTerminal ends a session's program and closes its tab. When it can't yet, why says so.
func (w *workflow) closeTerminal(s *session) (note []string, why string) {
	if s.Terminal != "" {
		g, err := w.desk.look(s.Terminal)
		if err != nil {
			return nil, "its terminal couldn't be asked"
		}
		ours := g.live && (s.Born == 0 || g.born == 0 || g.born == s.Born) // else the address is another's by now
		tabs, err := w.desk.tabs()
		if err != nil {
			return nil, "the window's tabs couldn't be read"
		}
		var tab *appTab
		for i, t := range tabs {
			if t.ID == s.Tab || ours && slices.Contains(t.Terminals, s.Terminal) {
				tab = &tabs[i]
				break
			}
		}
		switch {
		case ours && !g.left && (g.status == "working" || g.status == "blocked"):
			return nil, "it was still at work"
		case tab != nil && tab.Front:
			return nil, "its tab was in front of you"
		}
		if ours {
			if tab != nil {
				s.Tab = tab.ID // ending it may take the terminal out of the tab
			}
			w.desk.end(s.Terminal)
		}
		if tab != nil {
			if slices.ContainsFunc(tab.Terminals, func(x string) bool { return x != s.Terminal }) {
				note = append(note, "its tab is kept: there is another terminal in it")
			} else if err := w.desk.closeTab(tab.ID); err != nil {
				// Ending its program may have closed it already.
				if now, e := w.desk.tabs(); e != nil || slices.ContainsFunc(now, func(t appTab) bool { return t.ID == tab.ID }) {
					return nil, "its tab couldn't be closed: " + clean(err.Error())
				}
			}
		}
	}
	return note, ""
}

// removeTree removes a review's or test's worktree, unless it holds something git doesn't have.
func (w *workflow) removeTree(s *session) string {
	if s.Step == "build" || s.Folder == "" || s.Folder == w.r.Worktree {
		return ""
	}
	if _, err := os.Stat(s.Folder); err != nil {
		return ""
	}
	for _, x := range w.r.Sessions {
		if x != s && !x.Over && x.Folder == s.Folder {
			return ""
		}
	}
	out, err := git(s.Folder, "status", "--porcelain", "--ignored", "--untracked-files=all")
	if err != nil {
		return "its worktree is kept: " + clean(err.Error())
	}
	if out == "" {
		if why := hidden(s); why != "" {
			return "its worktree is kept: " + why
		}
		if _, err := git(w.folder, "worktree", "remove", s.Folder); err != nil {
			return "its worktree is kept: " + clean(err.Error())
		}
		return ""
	}
	lines := strings.Split(out, "\n")
	files := make([]string, 0, 5)
	for _, line := range lines[:min(len(lines), 5)] {
		fields := strings.Fields(line)
		files = append(files, fields[len(fields)-1])
	}
	return "its worktree is kept: it has files git doesn't track (" + strings.Join(files, ", ") + ")"
}

// hidden is what git status can't show: commits made on its detached head, and edits to files
// marked assume-unchanged or skip-worktree. It is "" when there is none.
func hidden(s *session) string {
	if head, err := git(s.Folder, "rev-parse", "HEAD"); err != nil {
		return clean(err.Error())
	} else if s.Commit != "" && head != s.Commit {
		return fmt.Sprintf("its HEAD is %s, not the %s it was made at", sha10(head), sha10(s.Commit))
	}
	// -z: NUL between entries, and no name quoted, so each is the file's own.
	list, err := git(s.Folder, "ls-files", "-v", "-z")
	if err != nil {
		return clean(err.Error())
	}
	for _, entry := range strings.Split(list, "\x00") {
		if entry == "" || entry[0] == 'H' {
			continue
		}
		if len(entry) < 3 || entry[1] != ' ' {
			return fmt.Sprintf("git listed %q, which couldn't be checked", entry)
		}
		path := entry[2:]
		_, err := os.Stat(filepath.Join(s.Folder, path))
		switch {
		case errors.Is(err, fs.ErrNotExist) && entry[0] == 'S': // out of a sparse checkout, as it should be
			continue
		case errors.Is(err, fs.ErrNotExist):
			return "it has files marked unchanged that aren't there (" + path + ")"
		case err != nil:
			return "a file marked unchanged couldn't be checked (" + path + "): " + clean(err.Error())
		}
		blob, err := git(s.Folder, "rev-parse", "HEAD:"+path)
		if err != nil {
			return "it has a file marked unchanged that git doesn't have (" + path + ")"
		}
		if sum, err := git(s.Folder, "hash-object", "--", path); err != nil || sum != blob {
			return "it has an edited file marked unchanged (" + path + ")"
		}
	}
	return ""
}
