package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCleanExportAndCheck(t *testing.T) {
	repo, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gitTopLevel(repo); err != nil {
		t.Skipf("skipping clean export test outside a git checkout: %v", err)
	}
	dest := filepath.Join(t.TempDir(), "arc-clean")
	if err := exportClean(repo, dest); err != nil {
		t.Fatalf("exportClean failed: %v", err)
	}

	// Standalone git repo with clean history.
	if _, err := os.Stat(filepath.Join(dest, ".git")); err != nil {
		t.Fatalf("expected .git in clean export: %v", err)
	}
	// Required legal files & starter templates exist.
	for _, mustExist := range []string{
		"LICENSE",
		"LICENSES/Elastic-2.0.txt",
		"LICENSES/Apache-2.0.txt",
		"LICENSES/OFL-1.1.txt",
		"REUSE.toml",
		".gitleaks.toml",
		"security/openvex.json",
		"TRADEMARKS.md",
		"CLA.md",
		"THIRD-PARTY-NOTICES.txt",
		"CHANGELOG.md",
		"SECURITY.md",
		"CONTRIBUTING.md",
		"CODE_OF_CONDUCT.md",
		"SUPPORT.md",
		".github/CODEOWNERS",
		".github/pull_request_template.md",
		".github/ISSUE_TEMPLATE/bug_report.yml",
		".github/ISSUE_TEMPLATE/feature_request.yml",
		".github/ISSUE_TEMPLATE/config.yml",
		"docs/README.md",
		"mine/templates/ROLE.md",
		"mine/templates/shepherd-ROLE.md",
		"mine/templates/lead.json",
		"mine/templates/roadmap.json",
		"mine/templates/roadmap-jira.json",
		"mine/templates/pan-claude-settings.json",
		"mine/pan/ROLE.md",
		"layouts/arcadery.json",
		"mods/arcadery/main.js",
		"mods/arcadery-sidebar/spaces.js",
		"mods/arcadery-dialog/main.js",
		"mods/arcadery-dialog/mod.json",
	} {
		if _, err := os.Stat(filepath.Join(dest, mustExist)); err != nil {
			t.Errorf("missing expected file in clean export: %s", mustExist)
		}
	}
	// Adapted sidebar files carry Apache-2.0 §4(b) modification header.
	for _, f := range []string{"spaces.js", "agents.js", "sidebar.js", "menus.js", "main.js"} {
		data, err := os.ReadFile(filepath.Join(dest, "mods", "arcadery-sidebar", f))
		if err != nil {
			t.Fatalf("read sidebar %s: %v", f, err)
		}
		head := string(data)
		if len(head) > 300 {
			head = head[:300]
		}
		if !strings.Contains(head, "Apache-2.0") || !strings.Contains(head, "Modified") {
			t.Errorf("mods/arcadery-sidebar/%s missing Apache-2.0 §4(b) modification header", f)
		}
	}
	// Personal data and Herdr-shipped files are absent.
	for _, mustNotExist := range []string{
		"mine/leads/alpha/MEMORY.md",
		"mine/leads/beta/lead.json",
		"mine/leads/gamma/lead.json",
		"mine/pan/HANDOFF.md",
		"mine/pan/roadmap.json",
		"mine/pan/.claude/settings.json",
		"AGENTS.local.md",
		"mods/arcadery/leads/alpha/idle.svg",
		"frame/welcome/main.js",
		"icons/claude.svg",
		"AGENTS.md",
		"gpui-kit.d.ts",
		"herdr.d.ts",
		"mods/arcadery/gpui-kit.d.ts",
		"mods/arcadery-sidebar/gpui-kit.d.ts",
		"mods/win98/main.js",
		"mods/workspace-chrome/main.js",
		"layouts/main.json",
	} {
		if _, err := os.Stat(filepath.Join(dest, mustNotExist)); err == nil {
			t.Errorf("forbidden file leaked into clean export: %s", mustNotExist)
		}
	}

	// checkClean passes on the exported repo.
	if issues, err := checkClean(dest); err != nil || len(issues) > 0 {
		t.Fatalf("checkClean failed on exported repo: err=%v issues=\n%s", err, strings.Join(issues, "\n"))
	}

	// Staging a private path, personal lead, or Herdr-shipped file makes checkClean fail naming file and line.
	addAndStage := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dest, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("git", "-C", dest, "add", "-f", rel).CombinedOutput(); err != nil {
			t.Fatalf("git add %s: %v %s", rel, err, out)
		}
	}
	addAndStage("mine/leak.txt", "line1\npath=/Users/jdoe/secret\n")
	addAndStage("mine/leak-linux.txt", "ok=/Users/user/a real=/home/jdoe/secret\n")
	addAndStage("mine/leak-win.txt", "ok=C:/Users/user/a real=C:/Users/jdoe/secret\n")
	addAndStage("mine/leak-tokens.txt", "tok=ghu_1234567890123456789012345\n-----BEGIN ENCRYPTED PRIVATE KEY-----\n")
	addAndStage("docs/leak.md", "line1\npath=/Users/jdoe/secret\n")
	addAndStage("docs/media/leak.svg", "<svg><text>/Users/jdoe/secret</text></svg>\n")
	addAndStage("mine/leads/alpha/MEMORY.md", "private\n")
	addAndStage("mine/before-agy.json", "{}\n")
	addAndStage("mine/skills-manifest.json", "{}\n")
	addAndStage("mods/arcadery/main.error", "err\n")
	addAndStage("data/local.db", "db\n")
	addAndStage("AGENTS.local.md", "local notes\n")
	addAndStage("frame/welcome/main.js", "herdr\n")
	addAndStage("gpui-kit.d.ts", "types\n")
	// Stage a tracked git symlink (mode 120000) via git update-index so this works on unprivileged Windows too.
	hashCmd := exec.Command("git", "-C", dest, "hash-object", "-w", "--stdin")
	hashCmd.Stdin = strings.NewReader("main.go")
	blobOut, err := hashCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git hash-object: %v %s", err, blobOut)
	}
	blob := strings.TrimSpace(string(blobOut))
	if out, err := exec.Command("git", "-C", dest, "update-index", "--add", "--cacheinfo", "120000,"+blob+",mine/bad-link").CombinedOutput(); err != nil {
		t.Fatalf("git update-index symlink: %v %s", err, out)
	}

	issues, err := checkClean(dest)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(issues, "\n")
	for _, want := range []string{
		"mine/leak.txt:2:",
		"mine/leak-linux.txt:1:",
		"mine/leak-win.txt:1:",
		"mine/leak-tokens.txt:1:",
		"mine/leak-tokens.txt:2:",
		"docs/leak.md:2:",
		"docs/media/leak.svg:1:",
		"mine/leads/alpha/MEMORY.md",
		"mine/before-agy.json",
		"mine/skills-manifest.json",
		"mods/arcadery/main.error",
		"data/local.db",
		"AGENTS.local.md",
		"frame/welcome/main.js",
		"gpui-kit.d.ts",
		"mine/bad-link:1: tracked symlink",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("checkClean output missing %q:\n%s", want, joined)
		}
	}

	// exportClean refuses tracked symlinks.
	if err := exportClean(dest, filepath.Join(t.TempDir(), "arc-link-out")); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("exportClean on repo with symlink = %v, want symlink error", err)
	}

	// Removing REUSE.toml or LICENSES/OFL-1.1.txt makes checkClean fail.
	for _, legal := range []string{"REUSE.toml", "LICENSES/OFL-1.1.txt"} {
		cleanCopy := filepath.Join(t.TempDir(), "arc-legal-"+strings.ReplaceAll(legal, "/", "_"))
		if err := exportClean(repo, cleanCopy); err != nil {
			t.Fatalf("exportClean %s: %v", legal, err)
		}
		if out, err := exec.Command("git", "-C", cleanCopy, "rm", "-f", legal).CombinedOutput(); err != nil {
			t.Fatalf("git rm %s: %v %s", legal, err, out)
		}
		issues, err := checkClean(cleanCopy)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(strings.Join(issues, "\n"), legal+":1: missing required legal/notice file") {
			t.Errorf("removing %s did not trigger missing required legal file error:\n%s", legal, strings.Join(issues, "\n"))
		}
	}
}

func TestBuildVersionDefaultAndLdflags(t *testing.T) {
	if buildVersion != "dev" {
		t.Errorf("default buildVersion = %q, want dev", buildVersion)
	}
	bin := filepath.Join(t.TempDir(), "arcadery-ver")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("go", "build", "-ldflags", "-X main.buildVersion=v0.8.0-test", "-o", bin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build with ldflags failed: %v\n%s", err, out)
	}
	out, err := exec.Command(bin, "version").CombinedOutput()
	if err != nil {
		t.Fatalf("arcadery version failed: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(string(out)); got != "v0.8.0-test" {
		t.Errorf("arcadery version = %q, want v0.8.0-test", got)
	}
}

func TestReproducibleBuild(t *testing.T) {
	buildTo := func(dir string) string {
		t.Helper()
		bin := filepath.Join(dir, "arcadery")
		if runtime.GOOS == "windows" {
			bin += ".exe"
		}
		cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false",
			"-ldflags=-s -w -buildid= -X main.buildVersion=v1.2.0-repro",
			"-o", bin, ".")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("reproducible go build failed: %v\n%s", err, out)
		}
		data, err := os.ReadFile(bin)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:])
	}
	sumA := buildTo(t.TempDir())
	sumB := buildTo(t.TempDir())
	if sumA != sumB {
		t.Fatalf("reproducible builds diverged: %s != %s", sumA, sumB)
	}
}

func TestOpenVEXDocumentValid(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "security", "openvex.json"))
	if err != nil {
		t.Fatalf("read security/openvex.json: %v", err)
	}
	var doc struct {
		Context    string `json:"@context"`
		ID         string `json:"@id"`
		Author     string `json:"author"`
		Timestamp  string `json:"timestamp"`
		Version    int    `json:"version"`
		Statements []struct {
			Vulnerability struct {
				Name string `json:"name"`
			} `json:"vulnerability"`
			Products []struct {
				ID string `json:"@id"`
			} `json:"products"`
			Status string `json:"status"`
		} `json:"statements"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse security/openvex.json: %v", err)
	}
	if doc.Context != "https://openvex.dev/ns/v0.2.0" {
		t.Errorf("@context = %q, want https://openvex.dev/ns/v0.2.0", doc.Context)
	}
	if doc.ID == "" || doc.Author == "" || doc.Timestamp == "" || doc.Version < 1 {
		t.Errorf("missing required OpenVEX header fields: %+v", doc)
	}
	if len(doc.Statements) == 0 {
		t.Fatalf("expected at least one OpenVEX statement")
	}
	for i, st := range doc.Statements {
		if st.Vulnerability.Name == "" || len(st.Products) == 0 || st.Status == "" {
			t.Errorf("statement[%d] missing required fields: %+v", i, st)
		}
	}
}
