package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDocsCheckLiveRepo(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	issues, err := checkDocs(root)
	if err != nil {
		t.Fatalf("checkDocs error: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("expected clean docs tree, got %d issues:\n%s", len(issues), strings.Join(issues, "\n"))
	}
}

func makeValidDocsFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(rel string, data []byte) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("README.md", []byte("# Arcadery\n\n<a id=\"quick-start\"></a>\n## Quick Start\n\nSee [Guide](docs/guides/first-run-setup.md#step-1) and [Quick](#quick-start).\n\n<picture><source media=\"(prefers-color-scheme: dark)\" srcset=\"docs/media/readme/hero-dark.svg\"><img src=\"docs/media/readme/hero-light.svg\" alt=\"Hero\"></picture>\n"))
	write("CHANGELOG.md", []byte("# Changelog\n\n## v1.1.0\n\nInitial docs.\n"))
	write("CONTRIBUTING.md", []byte("# Contributing\n\nSee [Manual](docs/README.md).\n"))
	write("docs/README.md", []byte("# Documentation\n\n- [Install](manual/installation.md)\n"))

	for _, name := range canonicalManualPages {
		write("docs/manual/"+name, []byte("# Manual\n\nContent for "+name+".\n"))
	}
	for _, name := range canonicalGuidePages {
		write("docs/guides/"+name, []byte("# Guide\n\n## Step 1\n\n![Demo](../media/demo.webp)\n"))
	}
	for _, name := range canonicalReadmeSVGs {
		write("docs/media/readme/"+name, []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>\n"))
	}
	// Minimal valid WebP RIFF header + small PNG.
	webp := append([]byte("RIFF\x04\x00\x00\x00WEBP"), []byte("VP8 ")...)
	write("docs/media/demo.webp", webp)
	write("docs/media/shot.png", []byte("\x89PNG\r\n\x1a\n"))
	return dir
}

func TestDocsCheckFixtures(t *testing.T) {
	t.Run("valid fixture passes including HTML a-id anchor", func(t *testing.T) {
		dir := makeValidDocsFixture(t)
		issues, err := checkDocs(dir)
		if err != nil {
			t.Fatalf("checkDocs error: %v", err)
		}
		if len(issues) > 0 {
			t.Fatalf("expected 0 issues, got:\n%s", strings.Join(issues, "\n"))
		}
	})

	t.Run("broken relative link fails with file and line", func(t *testing.T) {
		dir := makeValidDocsFixture(t)
		p := filepath.Join(dir, "docs", "README.md")
		if err := os.WriteFile(p, []byte("# Docs\n\nSee [Missing](manual/does-not-exist.md)\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		issues, err := checkDocs(dir)
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(issues, "\n")
		if !strings.Contains(joined, "docs/README.md:3:") || !strings.Contains(joined, "manual/does-not-exist.md") {
			t.Fatalf("expected broken link issue at docs/README.md:3, got:\n%s", joined)
		}
	})

	t.Run("broken fragment anchor fails with file and line", func(t *testing.T) {
		dir := makeValidDocsFixture(t)
		p := filepath.Join(dir, "README.md")
		if err := os.WriteFile(p, []byte("# Arcadery\n\nSee [Bad](#no-such-anchor)\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		issues, err := checkDocs(dir)
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(issues, "\n")
		if !strings.Contains(joined, "README.md:3:") || !strings.Contains(joined, "#no-such-anchor") {
			t.Fatalf("expected broken anchor issue at README.md:3, got:\n%s", joined)
		}
	})

	t.Run("non-kebab filename under docs fails", func(t *testing.T) {
		dir := makeValidDocsFixture(t)
		bad := filepath.Join(dir, "docs", "guides", "Bad_Name.md")
		if err := os.WriteFile(bad, []byte("# Bad\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		issues, err := checkDocs(dir)
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(issues, "\n")
		if !strings.Contains(joined, "docs/guides/Bad_Name.md") || !strings.Contains(joined, "kebab-case") {
			t.Fatalf("expected kebab-case issue, got:\n%s", joined)
		}
	})

	t.Run("oversized PNG fails", func(t *testing.T) {
		dir := makeValidDocsFixture(t)
		big := bytes.Repeat([]byte{0x41}, 1024*1024+1)
		if err := os.WriteFile(filepath.Join(dir, "docs", "media", "big.png"), big, 0o644); err != nil {
			t.Fatal(err)
		}
		issues, err := checkDocs(dir)
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(issues, "\n")
		if !strings.Contains(joined, "docs/media/big.png") || !strings.Contains(joined, "1 MB") {
			t.Fatalf("expected oversized PNG issue, got:\n%s", joined)
		}
	})

	t.Run("invalid WebP magic bytes and oversized WebP fail", func(t *testing.T) {
		dir := makeValidDocsFixture(t)
		if err := os.WriteFile(filepath.Join(dir, "docs", "media", "bad.webp"), []byte("NOT_A_WEBP_FILE"), 0o644); err != nil {
			t.Fatal(err)
		}
		big := append([]byte("RIFF\x00\x00\x00\x00WEBP"), bytes.Repeat([]byte{0x00}, 2*1024*1024)...)
		if err := os.WriteFile(filepath.Join(dir, "docs", "media", "huge.webp"), big, 0o644); err != nil {
			t.Fatal(err)
		}
		issues, err := checkDocs(dir)
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(issues, "\n")
		if !strings.Contains(joined, "docs/media/bad.webp") || !strings.Contains(joined, "RIFF") {
			t.Fatalf("expected invalid WebP header issue, got:\n%s", joined)
		}
		if !strings.Contains(joined, "docs/media/huge.webp") || !strings.Contains(joined, "2 MB") {
			t.Fatalf("expected oversized WebP issue, got:\n%s", joined)
		}
	})

	t.Run("external image CDN rejected while native GitHub Actions workflow badges allowed", func(t *testing.T) {
		dir := makeValidDocsFixture(t)
		okReadme := "# Arcadery\n\n[![CI](https://github.com/josebeu/arcadery/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/josebeu/arcadery/actions/workflows/ci.yml)\n"
		if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(okReadme), 0o644); err != nil {
			t.Fatal(err)
		}
		issues, err := checkDocs(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(issues) > 0 {
			t.Fatalf("expected native GitHub Actions badge allowed, got:\n%s", strings.Join(issues, "\n"))
		}

		badReadme := "# Arcadery\n\n![Shield](https://img.shields.io/badge/build-passing-green)\n<img src=\"https://cdn.example.com/pic.png\" alt=\"CDN\">\n"
		if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(badReadme), 0o644); err != nil {
			t.Fatal(err)
		}
		issues, err = checkDocs(dir)
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(issues, "\n")
		if !strings.Contains(joined, "README.md:3:") || !strings.Contains(joined, "shields.io") {
			t.Fatalf("expected shields.io external image rejected at line 3, got:\n%s", joined)
		}
		if !strings.Contains(joined, "README.md:4:") || !strings.Contains(joined, "cdn.example.com") {
			t.Fatalf("expected external img src rejected at line 4, got:\n%s", joined)
		}
	})

	t.Run("shields.io is allowed for this repository's GitHub badges only", func(t *testing.T) {
		const base = "https://img.shields.io/github/"
		for url, allowed := range map[string]bool{
			base + "check-runs/josebeu/arcadery/main?nameFilter=Agent%20Skills&label=Agent%20Skills": true,
			base + "actions/workflow/status/josebeu/arcadery/ci.yml?branch=main":                     true,
			base + "v/release/josebeu/arcadery":                                                      true,
			base + "go-mod/go-version/josebeu/arcadery?filename=mine%2Fgo.mod":                       true,
			base + "check-runs/someone/arcadery/main":                                                false,
			base + "check-runs/josebeu/arcadery-other/main":                                          false,
			base + "check-runs/someone/else/josebeu/arcadery":                                        false,
			base + "check-runs/josebeu/arcadery/../../someone/else":                                  false,
			"https://img.shields.io/badge/build-passing-green":                                       false,
			"https://img.shields.io/endpoint?url=https://github.com/josebeu/arcadery":                false,
			"http://img.shields.io/github/v/release/josebeu/arcadery":                                false,
			"https://img.shields.io.example.com/github/v/release/josebeu/arcadery":                   false,
		} {
			dir := makeValidDocsFixture(t)
			if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# A\n\n<img src=\""+url+"\" alt=\"b\">\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			issues, err := checkDocs(dir)
			if err != nil {
				t.Fatal(err)
			}
			if (len(issues) == 0) != allowed {
				t.Errorf("%s: allowed = %v, want %v %v", url, len(issues) == 0, allowed, issues)
			}
		}
	})

	t.Run("missing canonical docs file fails", func(t *testing.T) {
		dir := makeValidDocsFixture(t)
		if err := os.Remove(filepath.Join(dir, "docs", "media", "readme", "hero-dark.svg")); err != nil {
			t.Fatal(err)
		}
		issues, err := checkDocs(dir)
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(issues, "\n")
		if !strings.Contains(joined, "docs/media/readme/hero-dark.svg") {
			t.Fatalf("expected missing canonical SVG reported, got:\n%s", joined)
		}
	})
}
