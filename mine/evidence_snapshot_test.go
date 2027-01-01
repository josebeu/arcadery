package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// snapEnv gives a test a git that reads only its own settings, and temp folders inside t.TempDir(),
// so nothing outside the test is read, created or pruned. It returns that temp folder.
func snapEnv(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	snapWrite(t, filepath.Join(home, ".gitconfig"), "[user]\n\tname = Test\n\temail = test@example.invalid\n[init]\n\tdefaultBranch = main\n")
	return tmp
}

func snapAddConfig(t *testing.T, text string) {
	t.Helper()
	path := filepath.Join(os.Getenv("HOME"), ".gitconfig")
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	snapWrite(t, path, string(old)+text)
}

func snapWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// snapScript writes a shell script, which is what git runs for a filter or a hook.
func snapScript(t *testing.T, path, body string) string {
	t.Helper()
	snapWrite(t, path, "#!/bin/sh\n"+body+"\n")
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(path)
}

// snapTry runs git in dir with this process's git variables left out, and returns what it printed.
func snapTry(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(kv), "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

func snapMust(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := snapTry(dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func snapRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "project")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	snapMust(t, dir, "init", "-q", "-b", "main")
	return dir
}

// snapCommit writes files, commits them on the current branch and returns the commit.
func snapCommit(t *testing.T, repo string, files map[string]string, msg string) string {
	t.Helper()
	for name, body := range files {
		snapWrite(t, filepath.Join(repo, filepath.FromSlash(name)), body)
		snapMust(t, repo, "add", "--", name)
	}
	snapMust(t, repo, "commit", "-q", "--no-gpg-sign", "-m", msg)
	return snapMust(t, repo, "rev-parse", "HEAD")
}

func snapCommitAll(t *testing.T, repo, msg string) string {
	t.Helper()
	snapMust(t, repo, "add", "-A")
	snapMust(t, repo, "commit", "-q", "--no-gpg-sign", "-m", msg)
	return snapMust(t, repo, "rev-parse", "HEAD")
}

// snapAddSubmodule adds source as a submodule at path. Git refuses the file protocol for a
// submodule unless it is told to allow it, and the test needs local repositories.
func snapAddSubmodule(t *testing.T, repo, source, path string) {
	t.Helper()
	snapMust(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", source, path)
}

type snapAnswer struct {
	Dir        string `json:"dir"`
	Commit     string `json:"commit"`
	Base       string `json:"base"`
	DiffPath   string `json:"diff_path"`
	Submodules bool   `json:"submodules"`
}

// snapCall runs the snapshot command and returns what it printed.
func snapCall(args ...string) (string, error) {
	var out bytes.Buffer
	err := evidenceSnapshot(args, &out)
	return out.String(), err
}

// snapArgs asks for a snapshot of commit in a new folder of the test's own.
func snapArgs(t *testing.T, repo, commit string, extra ...string) []string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "snap")
	return append([]string{"--repo", repo, "--commit", commit, "--out", out}, extra...)
}

func snapTake(t *testing.T, repo, commit string, extra ...string) snapAnswer {
	t.Helper()
	args := append(snapArgs(t, repo, commit, extra...), "--json")
	text, err := snapCall(args...)
	if err != nil {
		t.Fatalf("snapshot %v: %v", args, err)
	}
	var ans snapAnswer
	if err := json.Unmarshal([]byte(text), &ans); err != nil {
		t.Fatalf("snapshot printed no JSON %q: %v", text, err)
	}
	return ans
}

// snapFails runs the snapshot command, which must fail, and returns its error.
func snapFails(t *testing.T, args ...string) string {
	t.Helper()
	_, err := snapCall(args...)
	if err == nil {
		t.Fatalf("snapshot %v succeeded, want a failure", args)
	}
	return err.Error()
}

func snapDiff(t *testing.T, ans snapAnswer) string {
	t.Helper()
	body, err := os.ReadFile(ans.DiffPath)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func snapContains(t *testing.T, text, want string) {
	t.Helper()
	if !strings.Contains(text, want) {
		t.Fatalf("want %q in:\n%s", want, text)
	}
}

func snapLacks(t *testing.T, text, unwanted string) {
	t.Helper()
	if strings.Contains(text, unwanted) {
		t.Fatalf("%q must not be in:\n%s", unwanted, text)
	}
}

// snapBaseIs checks the base the snapshot chose, and what its diff shows.
func snapBaseIs(t *testing.T, repo, commit, wantBase string, in, out []string, extra ...string) {
	t.Helper()
	ans := snapTake(t, repo, commit, extra...)
	if ans.Base != wantBase {
		t.Fatalf("base %s, want %s", ans.Base, wantBase)
	}
	if len(ans.Commit) != 40 || len(ans.Base) != 40 {
		t.Fatalf("commit and base must be full SHAs: %+v", ans)
	}
	diff := snapDiff(t, ans)
	for _, s := range in {
		snapContains(t, diff, s)
	}
	for _, s := range out {
		snapLacks(t, diff, s)
	}
}

func TestEvidenceSnapshotBase(t *testing.T) {
	t.Run("main moved on after the branch point", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		base := snapCommit(t, repo, map[string]string{"base.txt": "1\n"}, "base")
		snapMust(t, repo, "checkout", "-q", "-b", "feature")
		feat := snapCommit(t, repo, map[string]string{"feature.txt": "f\n"}, "feature")
		snapMust(t, repo, "checkout", "-q", "main")
		snapCommit(t, repo, map[string]string{"main-moved.txt": "m\n"}, "main moves on")
		snapBaseIs(t, repo, feat, base, []string{"feature.txt"}, []string{"main-moved.txt"})
	})

	t.Run("only origin main exists", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		a := snapCommit(t, repo, map[string]string{"a.txt": "a\n"}, "a")
		snapMust(t, repo, "update-ref", "refs/remotes/origin/main", a)
		snapMust(t, repo, "checkout", "-q", "-b", "feat")
		f := snapCommit(t, repo, map[string]string{"feat.txt": "f\n"}, "feat")
		snapMust(t, repo, "branch", "-q", "-D", "main")
		snapBaseIs(t, repo, f, a, []string{"feat.txt"}, []string{"a.txt"})
	})

	t.Run("two unpushed commits on local main", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		a := snapCommit(t, repo, map[string]string{"a.txt": "a\n"}, "a")
		snapMust(t, repo, "update-ref", "refs/remotes/origin/main", a)
		snapCommit(t, repo, map[string]string{"b.txt": "b\n"}, "b")
		c := snapCommit(t, repo, map[string]string{"c.txt": "c\n"}, "c")
		snapBaseIs(t, repo, c, a, []string{"b.txt", "c.txt"}, []string{"a.txt"})
	})

	t.Run("feature branch from unpushed local main", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		a := snapCommit(t, repo, map[string]string{"a.txt": "a\n"}, "a")
		snapMust(t, repo, "update-ref", "refs/remotes/origin/main", a)
		l := snapCommit(t, repo, map[string]string{"local.txt": "l\n"}, "local")
		snapMust(t, repo, "checkout", "-q", "-b", "feat")
		f := snapCommit(t, repo, map[string]string{"feat.txt": "f\n"}, "feat")
		snapBaseIs(t, repo, f, l, []string{"feat.txt"}, []string{"local.txt", "a.txt"})
	})

	t.Run("commit that is on origin main has its parent as base", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		a := snapCommit(t, repo, map[string]string{"a.txt": "a\n"}, "a")
		b := snapCommit(t, repo, map[string]string{"b.txt": "b\n"}, "b")
		snapMust(t, repo, "update-ref", "refs/remotes/origin/main", b)
		snapBaseIs(t, repo, b, a, []string{"b.txt"}, []string{"a.txt"})
	})

	t.Run("root commit is compared with the empty tree", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		r := snapCommit(t, repo, map[string]string{"root.txt": "r\n"}, "root")
		snapBaseIs(t, repo, r, emptyTree, []string{"root.txt"}, nil)
	})

	t.Run("root commit with an unrelated main is compared with the empty tree", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		snapCommit(t, repo, map[string]string{"old.txt": "old\n"}, "old")
		snapMust(t, repo, "checkout", "-q", "--orphan", "fresh")
		snapMust(t, repo, "rm", "-q", "-r", "--cached", ".")
		if err := os.Remove(filepath.Join(repo, "old.txt")); err != nil {
			t.Fatal(err)
		}
		r := snapCommit(t, repo, map[string]string{"root.txt": "r\n"}, "root")
		snapBaseIs(t, repo, r, emptyTree, []string{"root.txt"}, []string{"old.txt"})
	})

	t.Run("explicit base is used and checked", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		a := snapCommit(t, repo, map[string]string{"a.txt": "a\n"}, "a")
		snapCommit(t, repo, map[string]string{"b.txt": "b\n"}, "b")
		c := snapCommit(t, repo, map[string]string{"c.txt": "c\n"}, "c")
		snapBaseIs(t, repo, c, a, []string{"b.txt", "c.txt"}, []string{"a.txt"}, "--base", a)

		unknown := snapFails(t, snapArgs(t, repo, c, "--base", "no-such-ref", "--json")...)
		snapContains(t, unknown, "no-such-ref")
		snapContains(t, snapFails(t, snapArgs(t, repo, c, "--base", c)...), "already has the commit")
	})

	t.Run("explicit base with no common ancestor fails", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		snapCommit(t, repo, map[string]string{"a.txt": "a\n"}, "a")
		c := snapCommit(t, repo, map[string]string{"b.txt": "b\n"}, "b")
		snapMust(t, repo, "checkout", "-q", "--orphan", "other")
		snapMust(t, repo, "rm", "-q", "-r", "--cached", ".")
		root := snapCommit(t, repo, map[string]string{"x.txt": "x\n"}, "unrelated")
		snapContains(t, snapFails(t, snapArgs(t, repo, c, "--base", root)...), "shares no history")
	})

	t.Run("two merge bases that do not descend from each other fail", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		r := snapCommit(t, repo, map[string]string{"r.txt": "r\n"}, "root")
		snapMust(t, repo, "checkout", "-q", "-b", "side-a", r)
		a1 := snapCommit(t, repo, map[string]string{"a.txt": "a\n"}, "a1")
		snapMust(t, repo, "update-ref", "refs/remotes/origin/main", a1)
		snapMust(t, repo, "checkout", "-q", "main")
		snapCommit(t, repo, map[string]string{"b.txt": "b\n"}, "b1")
		snapMust(t, repo, "checkout", "-q", "-b", "merged")
		snapMust(t, repo, "merge", "-q", "--no-edit", "--no-ff", a1)
		merged := snapMust(t, repo, "rev-parse", "HEAD")
		msg := snapFails(t, snapArgs(t, repo, merged)...)
		snapContains(t, msg, "--base")
	})

	t.Run("unpushed local commit with no origin main fails", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		snapCommit(t, repo, map[string]string{"a.txt": "a\n"}, "a")
		b := snapCommit(t, repo, map[string]string{"b.txt": "b\n"}, "b")
		msg := snapFails(t, snapArgs(t, repo, b)...)
		snapContains(t, msg, "--base")
	})

	t.Run("unpushed local commit with an unrelated origin main fails", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		snapCommit(t, repo, map[string]string{"a.txt": "a\n"}, "a")
		b := snapCommit(t, repo, map[string]string{"b.txt": "b\n"}, "b")
		u := snapMust(t, repo, "commit-tree", emptyTree, "-m", "unrelated")
		snapMust(t, repo, "update-ref", "refs/remotes/origin/main", u)
		msg := snapFails(t, snapArgs(t, repo, b)...)
		snapContains(t, msg, "--base")
	})
}

func TestEvidenceSnapshotDiff(t *testing.T) {
	t.Run("a Go file marked -diff still shows its lines", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		base := snapCommit(t, repo, map[string]string{"main.go": "package main\n"}, "base")
		snapPushed(t, repo)
		c := snapCommit(t, repo, map[string]string{".gitattributes": "*.go -diff\n", "main.go": "package main\n\n// a changed line\n"}, "change")
		ans := snapTake(t, repo, c)
		if ans.Base != base {
			t.Fatalf("base %s, want %s", ans.Base, base)
		}
		snapContains(t, snapDiff(t, ans), "+// a changed line")
	})

	t.Run("a gitlink moved under ignore all shows both commits", func(t *testing.T) {
		snapEnv(t)
		sub := snapRepo(t)
		snapCommit(t, sub, map[string]string{"lib.txt": "one\n"}, "s1")
		s1 := snapMust(t, sub, "rev-parse", "HEAD")
		repo := snapRepo(t)
		snapCommit(t, repo, map[string]string{"README": "x\n"}, "start")
		snapAddSubmodule(t, repo, sub, "sub")
		base := snapCommitAll(t, repo, "add sub")
		s2 := snapCommit(t, sub, map[string]string{"lib.txt": "two\n"}, "s2")
		subInRepo := filepath.Join(repo, "sub")
		snapMust(t, subInRepo, "-c", "protocol.file.allow=always", "fetch", "-q", sub, "main")
		snapMust(t, subInRepo, "checkout", "-q", "--detach", s2)
		snapMust(t, repo, "add", "sub") // before the mark: since Git 2.54, add skips a submodule under ignore all
		snapMust(t, repo, "config", "-f", ".gitmodules", "submodule.sub.ignore", "all")
		snapPushed(t, repo)
		c := snapCommitAll(t, repo, "move sub under ignore all")
		if got := snapMust(t, repo, "rev-parse", c+":sub"); got != s2 {
			t.Fatalf("the commit has sub at %s, want %s: the test didn't make its change", got, s2)
		}
		ans := snapTake(t, repo, c)
		if ans.Base != base {
			t.Fatalf("base %s, want %s", ans.Base, base)
		}
		diff := snapDiff(t, ans)
		snapContains(t, diff, "-Subproject commit "+s1)
		snapContains(t, diff, "+Subproject commit "+s2)
		if !ans.Submodules {
			t.Fatal("submodules must be true when the commit has a gitlink")
		}
	})
}

func TestEvidenceSnapshotHostUntouched(t *testing.T) {
	snapEnv(t)
	repo := snapRepo(t)
	c1 := snapCommit(t, repo, map[string]string{"a.txt": "one\n"}, "one")
	snapPushed(t, repo)
	c2 := snapCommit(t, repo, map[string]string{"b.txt": "two\n"}, "two")
	snapWrite(t, filepath.Join(repo, "a.txt"), "dirty\n")
	snapWrite(t, filepath.Join(repo, "new.txt"), "new\n")
	snapMust(t, repo, "add", "new.txt")
	before := snapHostState(t, repo)

	t.Setenv("GIT_DIR", filepath.Join(repo, ".git"))
	t.Setenv("GIT_WORK_TREE", repo)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(repo, ".git", "index"))
	ans := snapTake(t, repo, c2)

	snap := filepath.Join(ans.Dir, "repo")
	if got := snapMust(t, snap, "rev-parse", "HEAD"); got != c2 {
		t.Fatalf("snapshot HEAD %s, want %s", got, c2)
	}
	snapMust(t, snap, "cat-file", "-e", c1)
	if got := snapMust(t, snap, "status", "--porcelain"); got != "" {
		t.Fatalf("snapshot is not clean: %q", got)
	}
	body, err := os.ReadFile(filepath.Join(snap, "a.txt"))
	if err != nil || string(body) != "one\n" {
		t.Fatalf("snapshot a.txt = %q, %v; want the commit's content", body, err)
	}
	if after := snapHostState(t, repo); after != before {
		t.Fatalf("the host repository changed:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// snapHostState is what a snapshot must leave of the host repository: HEAD, status, the index file
// and every file in the folder.
func snapHostState(t *testing.T, repo string) string {
	t.Helper()
	status := snapMust(t, repo, "status", "--porcelain")
	index, err := os.ReadFile(filepath.Join(repo, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "HEAD %s\nstatus %s\nindex %x\n", snapMust(t, repo, "rev-parse", "HEAD"), status, index)
	err = filepath.WalkDir(repo, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		body, err := os.ReadFile(path)
		fmt.Fprintf(&b, "%s %x\n", path, body)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestEvidenceSnapshotObjects(t *testing.T) {
	t.Run("stash, dropped commit and once-staged blob stay behind", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		c := snapCommit(t, repo, map[string]string{"a.txt": "one\n"}, "one")
		snapWrite(t, filepath.Join(repo, "a.txt"), "only-in-stash\n")
		snapMust(t, repo, "stash", "push", "-q")
		stash := snapMust(t, repo, "rev-parse", "stash@{0}")
		stashBlob := snapMust(t, repo, "rev-parse", "stash@{0}:a.txt")
		snapMust(t, repo, "checkout", "-q", "-b", "gone")
		dropped := snapCommit(t, repo, map[string]string{"dropped.txt": "dropped\n"}, "dropped")
		snapMust(t, repo, "checkout", "-q", "main")
		snapMust(t, repo, "branch", "-q", "-D", "gone")
		snapWrite(t, filepath.Join(repo, "staged.txt"), "only-staged\n")
		snapMust(t, repo, "add", "staged.txt")
		stagedBlob := snapMust(t, repo, "rev-parse", ":staged.txt")
		snapMust(t, repo, "rm", "-q", "--cached", "staged.txt")
		if err := os.Remove(filepath.Join(repo, "staged.txt")); err != nil {
			t.Fatal(err)
		}

		ans := snapTake(t, repo, c)
		snap := filepath.Join(ans.Dir, "repo")
		for _, sha := range []string{stash, stashBlob, dropped, stagedBlob} {
			if _, err := snapTry(snap, "cat-file", "-e", sha); err == nil {
				t.Fatalf("object %s is in the snapshot", sha)
			}
		}
		snapMust(t, snap, "cat-file", "-e", c)
	})

	t.Run("detached commit and one only a remote branch names can be snapshotted", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		snapCommit(t, repo, map[string]string{"a.txt": "a\n"}, "a")
		snapMust(t, repo, "checkout", "-q", "--detach")
		det := snapCommit(t, repo, map[string]string{"detached.txt": "d\n"}, "detached")
		snapMust(t, repo, "checkout", "-q", "main")
		snapMust(t, repo, "checkout", "-q", "-b", "side")
		rem := snapCommit(t, repo, map[string]string{"side.txt": "s\n"}, "side")
		snapMust(t, repo, "checkout", "-q", "main")
		snapMust(t, repo, "branch", "-q", "-D", "side")
		snapMust(t, repo, "update-ref", "refs/remotes/origin/side", rem)

		snapContains(t, snapDiff(t, snapTake(t, repo, det)), "detached.txt")
		snapContains(t, snapDiff(t, snapTake(t, repo, rem)), "side.txt")

		snapAddConfig(t, "[protocol]\n\tversion = 0\n")
		snapContains(t, snapDiff(t, snapTake(t, repo, det)), "detached.txt")
	})
}

func TestEvidenceSnapshotGitConfig(t *testing.T) {
	snapEnv(t)
	repo := snapRepo(t)
	pointer := "version https://git-lfs.github.com/spec/v1\noid sha256:" + strings.Repeat("a", 64) + "\nsize 12\n"
	snapCommit(t, repo, map[string]string{"a.txt": "one\n"}, "one")
	snapPushed(t, repo)
	c := snapCommit(t, repo, map[string]string{
		".gitattributes": "*.bin filter=lfs diff=lfs merge=lfs -text\n*.txt filter=evil\n",
		"big.bin":        pointer,
		"a.txt":          "two\n",
	}, "two")

	// Written only now: a required filter with no clean command would stop the commit above.
	marks := t.TempDir()
	smudge := snapScript(t, filepath.Join(marks, "smudge.sh"), "echo ran >> \""+filepath.ToSlash(filepath.Join(marks, "smudge.mark"))+"\"\ncat")
	hook := snapScript(t, filepath.Join(marks, "hooks", "post-checkout"), "echo ran >> \""+filepath.ToSlash(filepath.Join(marks, "hook.mark"))+"\"")
	tpl := snapScript(t, filepath.Join(marks, "tpl", "hooks", "post-checkout"), "echo ran >> \""+filepath.ToSlash(filepath.Join(marks, "template.mark"))+"\"")
	snapAddConfig(t, "[filter \"lfs\"]\n\trequired = true\n\tsmudge = "+smudge+"\n"+
		"[filter \"evil\"]\n\tsmudge = "+smudge+"\n"+
		"[color]\n\tui = always\n"+
		"[core]\n\thooksPath = "+filepath.ToSlash(filepath.Join(marks, "hooks"))+"\n"+
		"[init]\n\ttemplateDir = "+filepath.ToSlash(filepath.Join(marks, "tpl"))+"\n")
	_ = hook
	_ = tpl

	ans := snapTake(t, repo, c)
	for _, mark := range []string{"smudge.mark", "hook.mark", "template.mark"} {
		if _, err := os.Stat(filepath.Join(marks, mark)); err == nil {
			t.Fatalf("%s was written: a filter or hook of the person's ran", mark)
		}
	}
	body, err := os.ReadFile(filepath.Join(ans.Dir, "repo", "big.bin"))
	if err != nil || string(body) != pointer {
		t.Fatalf("big.bin = %q, %v; want the LFS pointer", body, err)
	}
	diff := snapDiff(t, ans)
	snapContains(t, diff, "+two")
	snapLacks(t, diff, "\x1b")
}

func TestEvidenceSnapshotSubmodules(t *testing.T) {
	t.Run("nested submodule on disk is filled in, with update none", func(t *testing.T) {
		snapEnv(t)
		leaf := snapRepo(t)
		leafCommit := snapCommit(t, leaf, map[string]string{"leaf.txt": "leaf\n"}, "leaf")
		mid := snapRepo(t)
		snapCommit(t, mid, map[string]string{"mid.txt": "mid\n"}, "mid")
		snapAddSubmodule(t, mid, leaf, "leaf")
		snapCommitAll(t, mid, "add leaf")
		repo := snapRepo(t)
		snapCommit(t, repo, map[string]string{"top.txt": "top\n"}, "top")
		snapAddSubmodule(t, repo, mid, "mid")
		snapMust(t, repo, "config", "-f", ".gitmodules", "submodule.mid.update", "none")
		snapPushed(t, repo)
		c := snapCommitAll(t, repo, "add mid")
		snapMust(t, filepath.Join(repo, "mid"), "-c", "protocol.file.allow=always", "submodule", "update", "--init", "--", "leaf")

		ans := snapTake(t, repo, c)
		if !ans.Submodules {
			t.Fatal("submodules must be true")
		}
		snap := filepath.Join(ans.Dir, "repo")
		if got := snapMust(t, filepath.Join(snap, "mid", "leaf"), "rev-parse", "HEAD"); got != leafCommit {
			t.Fatalf("nested submodule at %s, want %s", got, leafCommit)
		}
		if _, err := os.Stat(filepath.Join(snap, "mid", "mid.txt")); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a gitlink whose module is not on this computer fails by name", func(t *testing.T) {
		snapEnv(t)
		repo, c := snapGhostRepo(t)
		msg := snapFails(t, snapArgs(t, repo, c)...)
		snapContains(t, msg, "ghost")
		snapContains(t, msg, "isn't on this computer")
	})

	t.Run("a path listed twice in gitmodules fails", func(t *testing.T) {
		snapEnv(t)
		sub := snapRepo(t)
		snapCommit(t, sub, map[string]string{"lib.txt": "lib\n"}, "lib")
		repo := snapRepo(t)
		snapCommit(t, repo, map[string]string{"top.txt": "top\n"}, "top")
		snapAddSubmodule(t, repo, sub, "sub")
		snapMust(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", "--name", "twin", sub, "other")
		snapMust(t, repo, "rm", "-q", "--cached", "other")
		snapMust(t, repo, "config", "-f", ".gitmodules", "submodule.twin.path", "sub")
		snapMust(t, repo, "add", ".gitmodules")
		snapPushed(t, repo)
		c := snapCommitStaged(t, repo, "twice")
		msg := snapFails(t, snapArgs(t, repo, c)...)
		snapContains(t, msg, "more than once")
	})

	t.Run("a path not listed in gitmodules fails", func(t *testing.T) {
		snapEnv(t)
		sub := snapRepo(t)
		snapCommit(t, sub, map[string]string{"lib.txt": "lib\n"}, "lib")
		repo := snapRepo(t)
		snapCommit(t, repo, map[string]string{"top.txt": "top\n"}, "top")
		snapAddSubmodule(t, repo, sub, "sub")
		snapPushed(t, repo)
		snapMust(t, repo, "rm", "-q", "-f", ".gitmodules")
		c := snapCommit(t, repo, map[string]string{"other.txt": "o\n"}, "no gitmodules")
		msg := snapFails(t, snapArgs(t, repo, c)...)
		snapContains(t, msg, "isn't in .gitmodules")
	})

	t.Run("addresses in gitmodules are never used", func(t *testing.T) {
		snapEnv(t)
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Skipf("no loopback listener here: %v", err)
		}
		defer listener.Close()
		connected := make(chan string, 8)
		go func() {
			for {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				connected <- conn.RemoteAddr().String()
				conn.Close()
			}
		}()

		other := snapRepo(t)
		snapCommit(t, other, map[string]string{"unrelated-marker.txt": "not yours\n"}, "other")
		lib := snapRepo(t)
		snapCommit(t, lib, map[string]string{"lib.txt": "lib\n"}, "lib")
		repo := snapRepo(t)
		snapCommit(t, repo, map[string]string{"top.txt": "top\n"}, "top")
		snapAddSubmodule(t, repo, lib, "sub")
		snapAddSubmodule(t, repo, lib, "ext")
		snapAddSubmodule(t, repo, lib, "local")
		marker := filepath.Join(t.TempDir(), "ext-ran")
		snapMust(t, repo, "config", "-f", ".gitmodules", "submodule.sub.url", "git://"+listener.Addr().String()+"/lib.git")
		snapMust(t, repo, "config", "-f", ".gitmodules", "submodule.ext.url", "ext::sh -c touch "+marker)
		snapMust(t, repo, "config", "-f", ".gitmodules", "submodule.local.url", fileURL(other))
		snapMust(t, repo, "add", ".gitmodules")
		snapPushed(t, repo)
		c := snapCommitAll(t, repo, "addresses")

		ans := snapTake(t, repo, c)
		select {
		case who := <-connected:
			t.Fatalf("the address in gitmodules was used: connection from %s", who)
		default:
		}
		if _, err := os.Stat(marker); err == nil {
			t.Fatal("the ext:: address ran a command")
		}
		snap := filepath.Join(ans.Dir, "repo")
		if _, err := os.Stat(filepath.Join(snap, "local", "lib.txt")); err != nil {
			t.Fatalf("local submodule not filled in from its module: %v", err)
		}
		filepath.WalkDir(snap, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.Name() == "unrelated-marker.txt" {
				t.Fatalf("content of the unrelated repository is in the snapshot: %s", path)
			}
			return nil
		})
	})

	t.Run("a shallow repository is refused with the command that completes it", func(t *testing.T) {
		snapEnv(t)
		origin := snapRepo(t)
		snapCommit(t, origin, map[string]string{"a.txt": "a\n"}, "a")
		c := snapCommit(t, origin, map[string]string{"b.txt": "b\n"}, "b")
		clone := filepath.Join(t.TempDir(), "clone")
		snapMust(t, t.TempDir(), "clone", "-q", "--depth", "1", fileURL(origin), clone)
		msg := snapFails(t, snapArgs(t, clone, c)...)
		snapContains(t, msg, "git fetch --unshallow")
	})
}

// snapGhostRepo commits a gitlink whose commit no module on this computer has.
func snapGhostRepo(t *testing.T) (string, string) {
	t.Helper()
	repo := snapRepo(t)
	snapCommit(t, repo, map[string]string{"top.txt": "top\n"}, "top")
	snapMust(t, repo, "update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("1", 40)+",ghost")
	snapMust(t, repo, "config", "-f", ".gitmodules", "submodule.ghost.path", "ghost")
	snapMust(t, repo, "config", "-f", ".gitmodules", "submodule.ghost.url", "https://example.invalid/ghost.git")
	snapMust(t, repo, "add", ".gitmodules")
	snapPushed(t, repo)
	return repo, snapCommitStaged(t, repo, "ghost")
}

// snapLink commits a link at name that leads to target. The entry goes straight into the index, so
// every system has the same commit, also one where making a link needs a privilege.
func snapLink(t *testing.T, repo, target, name string) string {
	t.Helper()
	text := filepath.Join(t.TempDir(), "target")
	snapWrite(t, text, filepath.ToSlash(target))
	snapMust(t, repo, "update-index", "--add", "--cacheinfo", "120000,"+snapMust(t, repo, "hash-object", "-w", text)+","+name)
	return snapCommitStaged(t, repo, "link")
}

// snapNoWayOut takes a snapshot of a commit whose link leads out. It must be refused, naming the
// link. Git on Windows may write a link as a text file: then nothing in the snapshot may be a link.
func snapNoWayOut(t *testing.T, repo, commit, link string) {
	t.Helper()
	args := snapArgs(t, repo, commit)
	_, err := snapCall(args...)
	if err != nil {
		snapContains(t, err.Error(), link)
		return
	}
	if runtime.GOOS != "windows" {
		t.Fatalf("snapshot %v succeeded, want a failure", args)
	}
	found := false
	err = filepath.WalkDir(args[len(args)-1], func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			t.Errorf("the snapshot has a live link: %s", path)
		}
		if strings.HasSuffix(filepath.ToSlash(path), "/"+link) {
			found = d.Type().IsRegular()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatalf("%s isn't a plain file in the snapshot", link)
	}
}

func TestEvidenceSnapshotLinks(t *testing.T) {
	t.Run("a link that leads out of the snapshot is refused", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		snapCommit(t, repo, map[string]string{"a.txt": "a\n"}, "a")
		snapPushed(t, repo)
		snapNoWayOut(t, repo, snapLink(t, repo, t.TempDir(), "escape"), "escape")
	})

	t.Run("a link inside a submodule that leads out is refused", func(t *testing.T) {
		snapEnv(t)
		sub := snapRepo(t)
		snapCommit(t, sub, map[string]string{"lib.txt": "lib\n"}, "lib")
		snapLink(t, sub, t.TempDir(), "link")
		repo := snapRepo(t)
		snapCommit(t, repo, map[string]string{"top.txt": "top\n"}, "top")
		snapAddSubmodule(t, repo, sub, "sub")
		snapPushed(t, repo)
		snapNoWayOut(t, repo, snapCommitAll(t, repo, "add sub"), "sub/link")
	})

	t.Run("out inside the repository or its git folder is refused", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		c := snapCommit(t, repo, map[string]string{"a.txt": "a\n"}, "a")
		snapContains(t, snapFails(t, "--repo", repo, "--commit", c, "--out", filepath.Join(repo, "snap")), "is inside")
		snapContains(t, snapFails(t, "--repo", repo, "--commit", c, "--out", filepath.Join(repo, ".git", "snap")), "is inside")
	})
}

func TestEvidenceSnapshotFailureCleanup(t *testing.T) {
	t.Run("an existing empty out stays, and only what was made goes", func(t *testing.T) {
		snapEnv(t)
		repo, c := snapGhostRepo(t)
		out := t.TempDir()
		snapFails(t, "--repo", repo, "--commit", c, "--out", out)
		if _, err := os.Stat(out); err != nil {
			t.Fatalf("the empty out folder is gone: %v", err)
		}
		entries, err := os.ReadDir(out)
		if err != nil || len(entries) != 0 {
			t.Fatalf("out is not empty after the failure: %v, %v", entries, err)
		}
	})

	t.Run("a new out path that failed leaves no new folder", func(t *testing.T) {
		snapEnv(t)
		repo, c := snapGhostRepo(t)
		parent := t.TempDir()
		deep := filepath.Join(parent, "new", "deep")
		snapFails(t, "--repo", repo, "--commit", c, "--out", deep)
		if _, err := os.Stat(filepath.Join(parent, "new")); !os.IsNotExist(err) {
			t.Fatalf("a folder the snapshot made is left behind: %v", err)
		}
	})

	t.Run("a refused non-empty out keeps its files", func(t *testing.T) {
		snapEnv(t)
		repo := snapRepo(t)
		c := snapCommit(t, repo, map[string]string{"a.txt": "a\n"}, "a")
		out := t.TempDir()
		snapWrite(t, filepath.Join(out, "keep.txt"), "keep\n")
		snapContains(t, snapFails(t, "--repo", repo, "--commit", c, "--out", out), "isn't empty")
		body, err := os.ReadFile(filepath.Join(out, "keep.txt"))
		if err != nil || string(body) != "keep\n" {
			t.Fatalf("keep.txt = %q, %v", body, err)
		}
		if _, err := os.Stat(filepath.Join(out, "repo")); !os.IsNotExist(err) {
			t.Fatal("a snapshot was made in a refused folder")
		}
	})
}

func TestEvidenceSnapshotFolders(t *testing.T) {
	snapEnv(t)
	repo := snapRepo(t)
	snapCommit(t, repo, map[string]string{"a.txt": "a\n"}, "a")
	snapPushed(t, repo)
	c := snapCommit(t, repo, map[string]string{"b.txt": "b\n"}, "b")
	ans := snapTake(t, repo, c)
	if ans.DiffPath != filepath.Join(ans.Dir, "diff.patch") {
		t.Fatalf("diff_path %s, want it inside %s", ans.DiffPath, ans.Dir)
	}
	if ans.Submodules {
		t.Fatal("submodules must be false when the commit has no gitlink")
	}
	if got := snapMust(t, filepath.Join(ans.Dir, "repo"), "remote"); got != "" {
		t.Fatalf("snapshot has remotes: %q", got)
	}
	if runtime.GOOS == "windows" {
		return // unix permission bits mean nothing on Windows
	}
	for path, want := range map[string]os.FileMode{ans.Dir: 0o700, ans.DiffPath: 0o600} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != want {
			t.Fatalf("%s is %o, want %o", path, info.Mode().Perm(), want)
		}
	}
}

func TestEvidenceSnapshotUsage(t *testing.T) {
	snapEnv(t)
	repo := snapRepo(t)
	c := snapCommit(t, repo, map[string]string{"a.txt": "a\n"}, "a")
	snapFails(t, "--repo", repo, "--out", filepath.Join(t.TempDir(), "s"))
	snapFails(t, "--repo", repo, "--commit", c, "--out", filepath.Join(t.TempDir(), "s"), "--", "x")
	snapFails(t, "--repo", t.TempDir(), "--commit", c, "--out", filepath.Join(t.TempDir(), "s"))
	snapFails(t, "--repo", repo, "--commit", "no-such-commit", "--out", filepath.Join(t.TempDir(), "s"))
	text, err := snapCall(snapArgs(t, repo, c)...)
	if err != nil {
		t.Fatal(err)
	}
	snapContains(t, text, "commit: "+c)
	snapContains(t, text, "submodules: false")
}

// snapReview makes an arcadery-review folder in tmp, aged by age.
func snapReview(t *testing.T, tmp, name string, age time.Duration) string {
	t.Helper()
	dir := filepath.Join(tmp, name)
	snapWrite(t, filepath.Join(dir, "repo", "file.txt"), "x\n")
	if age > 0 {
		old := time.Now().Add(-age)
		for _, p := range []string{filepath.Join(dir, "repo"), dir} {
			if err := os.Chtimes(p, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dir
}

func TestEvidencePruneAges(t *testing.T) {
	t.Run("only the aged folders go, a link is left alone", func(t *testing.T) {
		tmp := snapEnv(t)
		old1 := snapReview(t, tmp, "arcadery-review-old1", 48*time.Hour)
		old2 := snapReview(t, tmp, "arcadery-review-old2", 48*time.Hour)
		fresh := snapReview(t, tmp, "arcadery-review-fresh", 0)
		other := snapReview(t, tmp, "unrelated-old", 48*time.Hour)
		target := filepath.Join(tmp, "link-target")
		snapWrite(t, filepath.Join(target, "keep.txt"), "keep\n")
		link := filepath.Join(tmp, "arcadery-review-link")
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("symlinks need a privilege on this system: %v", err)
		}

		var out bytes.Buffer
		if err := evidencePrune([]string{"--max-age", "1h", "--json"}, &out); err != nil {
			t.Fatal(err)
		}
		var answer struct {
			Removed []string `json:"removed"`
			Count   int      `json:"count"`
		}
		if err := json.Unmarshal(out.Bytes(), &answer); err != nil {
			t.Fatalf("not JSON %q: %v", out.String(), err)
		}
		if answer.Count != 2 || len(answer.Removed) != 2 {
			t.Fatalf("removed %v, want the two aged folders", answer.Removed)
		}
		want := map[string]bool{old1: true, old2: true}
		for _, p := range answer.Removed {
			if !want[p] {
				t.Fatalf("removed %s, which is not an aged review folder", p)
			}
		}
		for _, p := range []string{old1, old2} {
			if _, err := os.Stat(p); !os.IsNotExist(err) {
				t.Fatalf("%s still there: %v", p, err)
			}
		}
		for _, p := range []string{fresh, other, link, filepath.Join(target, "keep.txt")} {
			if _, err := os.Lstat(p); err != nil {
				t.Fatalf("%s was removed: %v", p, err)
			}
		}
	})

	t.Run("default age is 24 hours", func(t *testing.T) {
		tmp := snapEnv(t)
		snapReview(t, tmp, "arcadery-review-25h", 25*time.Hour)
		snapReview(t, tmp, "arcadery-review-23h", 23*time.Hour)
		var out bytes.Buffer
		if err := evidencePrune(nil, &out); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(tmp, "arcadery-review-25h")); !os.IsNotExist(err) {
			t.Fatal("the 25 hour folder is still there")
		}
		if _, err := os.Stat(filepath.Join(tmp, "arcadery-review-23h")); err != nil {
			t.Fatalf("the 23 hour folder was removed: %v", err)
		}
	})

	t.Run("no folders gives an empty list", func(t *testing.T) {
		snapEnv(t)
		var out bytes.Buffer
		if err := evidencePrune([]string{"--json"}, &out); err != nil {
			t.Fatal(err)
		}
		snapContains(t, out.String(), `"removed":[]`)
		snapContains(t, out.String(), `"count":0`)
	})

	t.Run("a bad max-age is refused", func(t *testing.T) {
		snapEnv(t)
		var out bytes.Buffer
		if err := evidencePrune([]string{"--max-age", "soon"}, &out); err == nil {
			t.Fatal("a bad duration was accepted")
		}
	})
}

func TestEvidencePruneSnapshot(t *testing.T) {
	t.Run("a snapshot without out prunes aged siblings and keeps its own", func(t *testing.T) {
		tmp := snapEnv(t)
		repo := snapRepo(t)
		c := snapCommit(t, repo, map[string]string{"a.txt": "a\n"}, "a")
		aged := snapReview(t, tmp, "arcadery-review-aged", 48*time.Hour)
		text, err := snapCall("--repo", repo, "--commit", c, "--json")
		if err != nil {
			t.Fatal(err)
		}
		var ans snapAnswer
		if err := json.Unmarshal([]byte(text), &ans); err != nil {
			t.Fatalf("not JSON %q: %v", text, err)
		}
		if !strings.HasPrefix(filepath.Base(ans.Dir), "arcadery-review-") || filepath.Dir(ans.Dir) != tmp {
			t.Fatalf("snapshot made in %s, want a folder in %s", ans.Dir, tmp)
		}
		if _, err := os.Stat(aged); !os.IsNotExist(err) {
			t.Fatalf("aged folder still there: %v", err)
		}
		if _, err := os.Stat(ans.Dir); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a folder that cannot be removed does not fail the snapshot", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("read-only folders cannot be made the same way on Windows")
		}
		if os.Geteuid() == 0 {
			t.Skip("root removes read-only folders anyway")
		}
		tmp := snapEnv(t)
		repo := snapRepo(t)
		c := snapCommit(t, repo, map[string]string{"a.txt": "a\n"}, "a")
		stuck := snapReview(t, tmp, "arcadery-review-stuck", 48*time.Hour)
		locked := filepath.Join(stuck, "locked")
		snapWrite(t, filepath.Join(locked, "inside.txt"), "x\n")
		if err := os.Chmod(locked, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(locked, 0o700) })
		text, err := snapCall("--repo", repo, "--commit", c, "--json")
		if err != nil {
			t.Fatalf("a folder that could not be pruned failed the snapshot: %v", err)
		}
		snapContains(t, text, "\"commit\":\""+c+"\"")
	})
}

// snapPushed says everything on main so far is on its remote, so the next commit is compared with
// its parent.
func snapPushed(t *testing.T, repo string) {
	t.Helper()
	snapMust(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
}

// snapCommitStaged commits what is already staged, and nothing else: a gitlink whose folder is gone
// would be staged as removed by a git add -A.
func snapCommitStaged(t *testing.T, repo, msg string) string {
	t.Helper()
	snapMust(t, repo, "commit", "-q", "--no-gpg-sign", "-m", msg)
	return snapMust(t, repo, "rev-parse", "HEAD")
}
