package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// snapGit runs git on a snapshot. The commit in it isn't trusted and the project's own repository
// must not be touched, so nothing of the person's git reaches it: no variable that names another
// repository, no global filter, hook or template, and no protocol but files on this computer.
func snapGit(dir string, to io.Writer, args ...string) (string, error) {
	env := []string{"GIT_TERMINAL_PROMPT=0", "LC_ALL=C", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_LITERAL_PATHSPECS=1"}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(e), "GIT_") && !strings.HasPrefix(e, "LC_ALL=") {
			env = append(env, e)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false",
		"-c", "protocol.version=2", "-c", "protocol.allow=never", "-c", "protocol.file.allow=always", "-c", "gc.auto=0"}, args...)...)
	c.Env = env
	setProcessGroup(c)
	c.WaitDelay = 2 * time.Second
	var said, failed bytes.Buffer
	if to == nil {
		to = &said
	}
	c.Stdout, c.Stderr = to, &failed
	if err := c.Run(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, inQuotes(failed.String()))
	}
	return strings.TrimRight(said.String(), "\r\n"), nil
}

func fileURL(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") { // C:/x
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

// --- snapshot

// reviewBase is what a commit is compared with: where it left the main branch, here or on the
// remote, whichever is nearer.
func reviewBase(repo, commit, asked string) (string, error) {
	if asked != "" {
		from, err := fullCommit(repo, asked)
		if err != nil {
			return "", err
		}
		base, err := git(repo, "merge-base", from, commit)
		if err != nil || !fullSHA.MatchString(base) {
			return "", fmt.Errorf("--base %s shares no history with the commit", inQuotes(asked))
		}
		if base == commit {
			return "", fmt.Errorf("--base %s already has the commit: nothing to compare", inQuotes(asked))
		}
		return base, nil
	}
	name := defaultBranch(repo)
	tips, err := mainTips(repo, name, commit)
	if err != nil {
		return "", err
	}
	remote, bases := "", []string{}
	for _, t := range tips {
		if t.remote {
			remote = t.tip
		}
		if t.base != "" && t.base != commit {
			bases = append(bases, t.base)
		}
	}
	descends := func(old, new string) bool {
		_, err := git(repo, "merge-base", "--is-ancestor", old, new)
		return err == nil
	}
	if len(bases) > 0 {
		base, ok, err := latestOf(repo, bases)
		if err == nil && !ok {
			err = fmt.Errorf("%s here and on the remote went different ways: say what to compare with, --base <ref>", name)
		}
		return base, err
	}
	parent, err := fullCommit(repo, commit+"^")
	if err != nil {
		return emptyTree, nil
	}
	if remote != "" && descends(commit, remote) {
		return parent, nil
	}
	return "", fmt.Errorf("the commit is on %s and the remote doesn't have it, so its last commit alone could hide others: say what to compare with, --base <ref>", name)
}

// mainTip is the default branch in one of its two places, and where a commit's branch left it.
type mainTip struct {
	tip, base string // base is "" when the two share no history
	remote    bool
}

// mainTips is the default branch on the remote, as last fetched, and here: each where it exists.
func mainTips(repo, name, commit string) ([]mainTip, error) {
	var out []mainTip
	remote, _ := remoteOf(repo)
	if remote == "" {
		remote = "origin" // one that is gone may have left its branches
	}
	for _, ref := range []string{"refs/remotes/" + remote + "/" + name, "refs/heads/" + name} {
		tip, there, err := gitAsk(repo, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
		if err != nil {
			return nil, err
		}
		if !there {
			continue
		}
		base, _, err := gitAsk(repo, "merge-base", tip, commit)
		if err != nil {
			return nil, err
		}
		out = append(out, mainTip{tip, base, strings.HasPrefix(ref, "refs/remotes/")})
	}
	return out, nil
}

// latestOf is the one of these commits that has all the others; ok is false when none does.
func latestOf(repo string, commits []string) (latest string, ok bool, err error) {
	for _, x := range commits {
		all := true
		for _, y := range commits {
			if y != x && all {
				if _, all, err = gitAsk(repo, "merge-base", "--is-ancestor", y, x); err != nil {
					return "", false, err
				}
			}
		}
		if all {
			return x, true, nil
		}
	}
	return "", false, nil
}

func evidenceSnapshot(args []string, out io.Writer) (err error) {
	f, err := parseEvidence(args, []string{"repo", "commit"}, []string{"base", "out"}, []string{"json"})
	if err != nil {
		return err
	}
	if len(f.cmd) > 0 {
		return errors.New(evidenceUsage)
	}
	repo, err := filepath.Abs(f.value["repo"])
	if err != nil {
		return err
	}
	common, err := gitPlace(repo, "--git-common-dir")
	if err != nil {
		return fmt.Errorf("%s is no git repository", repo)
	}
	gitDir, err := gitPlace(repo, "--git-dir")
	if err != nil {
		return err
	}
	if shallow, _ := git(repo, "rev-parse", "--is-shallow-repository"); shallow == "true" {
		return fmt.Errorf("%s has only part of its history. Complete it first: git fetch --unshallow", repo)
	}
	commit, err := fullCommit(repo, f.value["commit"])
	if err != nil {
		return err
	}
	base, err := reviewBase(repo, commit, f.value["base"])
	if err != nil {
		return err
	}
	dir, undo, err := snapshotFolder(repo, f.value["out"])
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			undo()
		}
	}()

	work := filepath.Join(dir, "repo")
	if _, err = snapGit(dir, nil, "init", "-q", "--template=", work); err != nil {
		return err
	}
	// Asking for the commit by name, not copying the store: a stash, a dropped commit and a file that
	// was only staged once stay behind.
	fetch := []string{"fetch", "-q", "--no-tags", "--no-recurse-submodules", fileURL(common), commit}
	if base != emptyTree {
		fetch = append(fetch, base)
	}
	if _, err = snapGit(work, nil, append(fetch, "refs/tags/*:refs/tags/*")...); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(work, ".git", "FETCH_HEAD"))
	if _, err = snapGit(work, nil, "checkout", "-q", "--detach", commit); err != nil {
		return err
	}
	if err = linksStayIn(dir); err != nil {
		return err
	}
	links, err := gitlinks(work)
	if err != nil {
		return err
	}
	if err = fillSubmodules(work, []string{gitDir, common}); err != nil {
		return err
	}
	if err = linksStayIn(dir); err != nil {
		return err
	}
	diffPath := filepath.Join(dir, "diff.patch")
	diff, err := os.OpenFile(diffPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	// --text and --ignore-submodules: else the commit's own files can hide its changes.
	_, err = snapGit(work, diff, "diff", "--text", "--ignore-submodules=none", "--no-color", "--no-ext-diff", "--no-textconv", base, commit)
	if closed := diff.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return err
	}
	return say(out, f.value["json"] != "", struct {
		Dir        string `json:"dir"`
		Commit     string `json:"commit"`
		Base       string `json:"base"`
		DiffPath   string `json:"diff_path"`
		Submodules bool   `json:"submodules"`
	}{dir, commit, base, diffPath, len(links) > 0})
}

// snapshotFolder is the empty folder a snapshot goes in, and what removes all of it that is new.
func snapshotFolder(repo, asked string) (dir string, undo func(), err error) {
	if asked == "" {
		if dir, err = os.MkdirTemp("", reviewPrefix+"*"); err != nil {
			return "", nil, err
		}
		undo = func() { os.RemoveAll(dir) }
		if err = outsideRepo(repo, dir); err != nil { // a project that holds the temp folder
			undo()
			return "", nil, err
		}
		_, _ = pruneReviews(reviewAge)
		return dir, undo, nil
	}
	if dir, err = filepath.Abs(asked); err != nil {
		return "", nil, err
	}
	if err = outsideRepo(repo, dir); err != nil {
		return "", nil, err
	}
	info, err := os.Lstat(dir)
	switch {
	case err == nil && !info.IsDir():
		return "", nil, fmt.Errorf("--out %s is no folder", dir)
	case err == nil:
		if there, err := os.ReadDir(dir); err != nil || len(there) > 0 {
			return "", nil, fmt.Errorf("--out %s isn't empty", dir)
		}
		undo = func() {
			os.RemoveAll(filepath.Join(dir, "repo"))
			os.Remove(filepath.Join(dir, "diff.patch"))
		}
	case os.IsNotExist(err):
		first := dir // the topmost folder that isn't there yet
		for up := filepath.Dir(first); up != filepath.Dir(up); up = filepath.Dir(up) {
			if _, err := os.Lstat(up); err == nil {
				break
			}
			first = up
		}
		undo = func() { os.RemoveAll(first) }
		if err := os.MkdirAll(dir, 0o700); err != nil {
			undo()
			return "", nil, err
		}
	default:
		return "", nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		undo()
		return "", nil, err
	}
	return dir, undo, nil
}

// linksStayIn refuses a link that leads out of the snapshot: a reviewer would follow it.
func linksStayIn(dir string) error {
	real, err := resolve(dir)
	if err != nil {
		return err
	}
	return filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.Type()&os.ModeSymlink == 0 {
			return err
		}
		to, err := resolve(path)
		if err != nil || !pathHasDirPrefix(to, real, os.PathSeparator, false) {
			rel, _ := filepath.Rel(dir, path)
			return fmt.Errorf("the commit has a link that leads out of it: %s", inQuotes(filepath.ToSlash(rel)))
		}
		return nil
	})
}

type gitlink struct{ path, commit string }

func gitlinks(work string) ([]gitlink, error) {
	var all bytes.Buffer
	if _, err := snapGit(work, &all, "ls-files", "-s", "-z"); err != nil {
		return nil, err
	}
	var links []gitlink
	for _, line := range strings.Split(all.String(), "\x00") {
		about, path, _ := strings.Cut(line, "\t")
		if words := strings.Fields(about); len(words) == 3 && words[0] == "160000" {
			links = append(links, gitlink{path, words[1]})
		}
	}
	return links, nil
}

// submoduleNames are the names .gitmodules has for each path. Git takes the last one, with its
// address, so the caller must not take a path that has two.
func submoduleNames(work string) map[string][]string {
	var all bytes.Buffer
	names := map[string][]string{}
	if _, err := snapGit(work, &all, "config", "--blob", "HEAD:.gitmodules", "-z", "--get-regexp", `^submodule\..*\.path$`); err != nil {
		return names // no such file, or nothing in it
	}
	for _, entry := range strings.Split(all.String(), "\x00") {
		key, path, found := strings.Cut(entry, "\n")
		if found {
			name := strings.TrimSuffix(strings.TrimPrefix(key, "submodule."), ".path")
			names[path] = append(names[path], name)
		}
	}
	return names
}

// fillSubmodules fills in what the commit's gitlinks point to, from the copies this computer has of
// them (in a git folder's modules). An address in .gitmodules is never used: the commit under review
// chose it, and a fetch would use the person's login.
func fillSubmodules(work string, gitDirs []string) error {
	links, err := gitlinks(work)
	if err != nil || len(links) == 0 {
		return err
	}
	names := submoduleNames(work)
	for _, l := range links { // all of them before any submodule command
		switch len(names[l.path]) {
		case 0:
			return fmt.Errorf("submodule %s isn't in .gitmodules", inQuotes(l.path))
		case 1:
		default:
			return fmt.Errorf("submodule %s is in .gitmodules more than once", inQuotes(l.path))
		}
	}
	for _, l := range links {
		name := names[l.path][0]
		module := moduleOnDisk(gitDirs, name, l.commit)
		if module == "" {
			return fmt.Errorf("submodule %s at %s isn't on this computer: git submodule update --init in the project first", inQuotes(l.path), sha10(l.commit))
		}
		key := "submodule." + name + ".url"
		if _, err := snapGit(work, nil, "config", key, fileURL(module)); err != nil {
			return err
		}
		if _, err := snapGit(work, nil, "submodule", "--quiet", "update", "--init", "--checkout", "--no-recommend-shallow", "--", l.path); err != nil {
			return fmt.Errorf("submodule %s: %w", inQuotes(l.path), err)
		}
		sub := filepath.Join(work, filepath.FromSlash(l.path))
		if head, err := snapGit(sub, nil, "rev-parse", "HEAD"); err != nil || head != l.commit {
			return fmt.Errorf("submodule %s was left empty or at another commit", inQuotes(l.path))
		}
		if err := fillSubmodules(sub, []string{module}); err != nil {
			return err
		}
		if _, err := snapGit(sub, nil, "remote", "remove", "origin"); err != nil {
			return err
		}
		if _, err := snapGit(work, nil, "config", "--unset", key); err != nil {
			return err
		}
	}
	return nil
}

func moduleOnDisk(gitDirs []string, name, commit string) string {
	for _, part := range strings.FieldsFunc(name, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return "" // git refuses such a name too
		}
	}
	for _, dir := range gitDirs {
		module := filepath.Join(dir, "modules", filepath.FromSlash(name))
		if _, err := os.Stat(filepath.Join(module, "HEAD")); err != nil {
			continue
		}
		if _, err := git(module, "cat-file", "-e", commit+"^{commit}"); err == nil {
			return module
		}
	}
	return ""
}

func evidencePrune(args []string, out io.Writer) error {
	f, err := parseEvidence(args, nil, []string{"max-age"}, []string{"json"})
	if err != nil {
		return err
	}
	age := reviewAge
	if given := f.value["max-age"]; given != "" {
		if age, err = time.ParseDuration(given); err != nil || age < 0 {
			return fmt.Errorf("--max-age is a duration, such as 24h, not %s", inQuotes(given))
		}
	}
	removed, failed := pruneReviews(age)
	if err := say(out, f.value["json"] != "", struct {
		Removed []string `json:"removed"`
		Count   int      `json:"count"`
	}{removed, len(removed)}); err != nil {
		return err
	}
	return failed
}

// pruneReviews removes old snapshots. A link of that name is left alone, with what it leads to.
func pruneReviews(age time.Duration) (removed []string, err error) {
	removed = []string{}
	all, err := os.ReadDir(os.TempDir())
	if err != nil {
		return removed, err
	}
	for _, e := range all {
		if !strings.HasPrefix(e.Name(), reviewPrefix) || !e.IsDir() {
			continue
		}
		info, gone := e.Info()
		if gone != nil || time.Since(info.ModTime()) <= age {
			continue
		}
		path := filepath.Join(os.TempDir(), e.Name())
		if failed := os.RemoveAll(path); failed != nil {
			err = errors.Join(err, failed)
			continue
		}
		removed = append(removed, path)
	}
	return removed, err
}
