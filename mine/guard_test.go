package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestGuard(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	herdr := filepath.Join(home, ".config", "herdr-app")
	os.MkdirAll(herdr, 0o755)
	os.MkdirAll(filepath.Join(home, "shop"), 0o755)
	linkErr := os.Symlink(filepath.Join(home, "shop"), filepath.Join(herdr, "link"))
	slug := strings.NewReplacer("/", "-", ".", "-")
	jackMem := filepath.Join(home, ".claude", "projects", slug.Replace(filepath.Join(herdr, "mine", "pan")), "memory", "MEMORY.md")
	rootMem := filepath.Join(home, ".claude", "projects", slug.Replace(herdr), "memory", "MEMORY.md")
	otherMem := filepath.Join(home, ".claude", "projects", "-other", "memory", "MEMORY.md")
	cases := map[string]bool{
		herdr + "/mods/arcadery/bar.js":    true,
		"notes.md":                         true, // relative to his folder
		jackMem:                            true,
		rootMem:                            true,
		otherMem:                           false,
		home + "/shop/main.go":             false,
		herdr + "/../../shop/main.go":      false,
		home + "/.config/herdr-app2/x":     false,
		// The copies of Arcadery his versions are built in, and nothing named like them.
		herdr + "-worktrees/1.0.0-build/mine/x.go": true,
		herdr + "-worktrees2/x":                    false,
		"":                                         false,
	}
	if linkErr == nil {
		cases[herdr+"/link/main.go"] = false
	} else if runtime.GOOS != "windows" {
		t.Fatalf("symlink failed: %v", linkErr)
	}
	for path, ok := range cases {
		var out strings.Builder
		panGuard(strings.NewReader(fmt.Sprintf(`{"cwd":%q,"tool_input":{"file_path":%q}}`, herdr+"/mine/pan", path)), &out)
		if got := !strings.Contains(out.String(), `"deny"`); got != ok {
			t.Errorf("%q: allowed %v, want %v", path, got, ok)
		}
	}
}

func TestJCK059GuardBrokenLinks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	herdr := filepath.Join(home, ".config", "herdr-app")
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.MkdirAll(herdr, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(herdr, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Regular file for ENOTDIR test (file.txt/sub)
	if err := os.WriteFile(filepath.Join(herdr, "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// (1) Direct broken symlink -> /tmp/.../outside/missing.txt
	hasSymlinks := true
	if err := os.Symlink(filepath.Join(outside, "missing.txt"), filepath.Join(herdr, "broken-direct")); err != nil {
		if runtime.GOOS == "windows" {
			hasSymlinks = false
		} else {
			t.Fatal(err)
		}
	}
	if hasSymlinks {
		// (2) Broken symlink directory -> outside-dir
		if err := os.Symlink(filepath.Join(outside, "missing-dir"), filepath.Join(herdr, "broken-dir")); err != nil {
			t.Fatal(err)
		}
		// (3) Relative broken symlink -> ../../../outside-rel/missing.txt
		if err := os.Symlink("../../../outside-rel/missing.txt", filepath.Join(herdr, "broken-rel")); err != nil {
			t.Fatal(err)
		}
		// (4) Chained broken symlinks: chain-a -> chain-b -> outside/missing.txt
		if err := os.Symlink(filepath.Join(outside, "missing-chain.txt"), filepath.Join(herdr, "chain-b")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(herdr, "chain-b"), filepath.Join(herdr, "chain-a")); err != nil {
			t.Fatal(err)
		}
		// (5) Symlink loop: loop-a -> loop-b -> loop-a
		if err := os.Symlink(filepath.Join(herdr, "loop-b"), filepath.Join(herdr, "loop-a")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(herdr, "loop-a"), filepath.Join(herdr, "loop-b")); err != nil {
			t.Fatal(err)
		}
		// (6) Symlink pointing outside followed by .. (must NOT collapse .. before resolving link)
		if err := os.Symlink(filepath.Join(outside, "dir"), filepath.Join(herdr, "escape-dir")); err != nil {
			t.Fatal(err)
		}
		// (8) Broken symlink whose resolved target stays inside herdr-app
		if err := os.Symlink(filepath.Join(herdr, "nonexistent-inside.txt"), filepath.Join(herdr, "broken-inside")); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		name        string
		cwd         string
		path        string
		want        bool
		needSymlink bool
	}{
		{"(1) direct broken symlink outside", herdr, filepath.Join(herdr, "broken-direct"), false, true},
		{"(2) new file under broken symlink dir", herdr, filepath.Join(herdr, "broken-dir", "sub", "new.txt"), false, true},
		{"(3) relative broken symlink outside", herdr, filepath.Join(herdr, "broken-rel"), false, true},
		{"(4) chained broken symlinks outside", herdr, filepath.Join(herdr, "chain-a"), false, true},
		{"(5) symlink loop", herdr, filepath.Join(herdr, "loop-a"), false, true},
		{"(6) .. after symlink pointing outside", herdr, herdr + "/escape-dir/../inside.txt", false, true},
		{"(6b) relative .. after symlink pointing outside", herdr, "escape-dir/../inside.txt", false, true},
		{"(7a) ENOTDIR file.txt/sub", herdr, filepath.Join(herdr, "file.txt", "sub"), false, false},
		{"(7b) relative path with empty cwd", "", "notes.md", false, false},
		{"(8) broken symlink staying inside", herdr, filepath.Join(herdr, "broken-inside"), true, true},
		{"(9) normal new file inside", herdr, filepath.Join(herdr, "new", "path.txt"), true, false},
		{"(10) herdr-app itself", herdr, herdr, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.needSymlink && !hasSymlinks {
				t.Skip("symlink privilege unavailable on Windows")
			}
			var out strings.Builder
			if err := panGuard(strings.NewReader(fmt.Sprintf(`{"cwd":%q,"tool_input":{"file_path":%q}}`, tc.cwd, tc.path)), &out); err != nil {
				t.Fatalf("jackGuard error: %v", err)
			}
			got := !strings.Contains(out.String(), `"deny"`)
			if got != tc.want {
				t.Errorf("%q (cwd=%q): allowed %v, want %v", tc.path, tc.cwd, got, tc.want)
			}
		})
	}
}
