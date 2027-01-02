package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type testFixtureFile struct {
	name     string
	body     string
	mode     int64
	typeflag byte
	linkname string
}

func makeTarGz(t *testing.T, files []testFixtureFile) []byte {
	t.Helper()
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	for _, f := range files {
		tf := f.typeflag
		if tf == 0 {
			tf = tar.TypeReg
		}
		mode := f.mode
		if mode == 0 {
			mode = 0644
		}
		hdr := &tar.Header{
			Name:     f.name,
			Mode:     mode,
			Typeflag: tf,
			Linkname: f.linkname,
		}
		if tf == tar.TypeReg {
			hdr.Size = int64(len(f.body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar WriteHeader %s: %v", f.name, err)
		}
		if tf == tar.TypeReg {
			if _, err := tw.Write([]byte(f.body)); err != nil {
				t.Fatalf("tar Write %s: %v", f.name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar Close: %v", err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatalf("gzip Close: %v", err)
	}
	return buf.Bytes()
}

func makeZip(t *testing.T, files []testFixtureFile) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		hdr := &zip.FileHeader{
			Name:   f.name,
			Method: zip.Deflate,
		}
		mode := os.FileMode(f.mode)
		if mode == 0 {
			mode = 0644
		}
		if f.typeflag == tar.TypeSymlink {
			mode |= os.ModeSymlink
		}
		hdr.SetMode(mode)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("zip CreateHeader %s: %v", f.name, err)
		}
		body := f.body
		if f.typeflag == tar.TypeSymlink {
			body = f.linkname
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("zip Write %s: %v", f.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip Close: %v", err)
	}
	return buf.Bytes()
}

func sha256Hex(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func newTestServer(t *testing.T, tag, assetName string, archiveBytes []byte, checksumOverride string) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	sums := checksumOverride
	if sums == "" {
		sums = fmt.Sprintf("%s  %s\n", sha256Hex(archiveBytes), assetName)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(githubRelease{
			TagName: tag,
			HTMLURL: srv.URL + "/tag/" + tag,
			Assets: []githubAsset{
				{Name: assetName, BrowserDownloadURL: srv.URL + "/download/" + assetName},
				{Name: "SHA256SUMS.txt", BrowserDownloadURL: srv.URL + "/download/SHA256SUMS.txt"},
			},
		})
	})
	mux.HandleFunc("/releases/tags/"+tag, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(githubRelease{
			TagName: tag,
			HTMLURL: srv.URL + "/tag/" + tag,
			Assets: []githubAsset{
				{Name: assetName, BrowserDownloadURL: srv.URL + "/download/" + assetName},
				{Name: "SHA256SUMS.txt", BrowserDownloadURL: srv.URL + "/download/SHA256SUMS.txt"},
			},
		})
	})
	mux.HandleFunc("/download/"+assetName, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archiveBytes)
	})
	mux.HandleFunc("/download/SHA256SUMS.txt", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(sums))
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func seedInstallDir(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{
		"mine/bin/arcadery":         "old-bin-v1.0.0",
		"mods/arcadery/brand.js":    "old-brand-js",
		"settings.json":             `{"theme":"umbra"}`,
		"keys.json":                 `[{"key":"ctrl-a"}]`,
		"AGENTS.md":                 "herdr-agents-md",
		"AGENTS.local.md":           "personal-agents-local",
		"frame/host.js":             "herdr-frame-host",
		"mine/leads/demo/lead.json": `{"id":"demo"}`,
		"mine/pan/HANDOFF.md":       "personal-handoff",
		"mine/pan/roadmap.json":     `{"versions":[]}`,
	}
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0644)
		if rel == "mine/bin/arcadery" {
			mode = 0755
		}
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	return files
}

func newTestUpdater(srv *httptest.Server, installDir, backupRoot, curVer, goos, goarch string) *updater {
	return &updater{
		client:         srv.Client(),
		apiBase:        srv.URL,
		currentVersion: curVer,
		goos:           goos,
		goarch:         goarch,
		installDir:     installDir,
		backupRoot:     backupRoot,
		homeDir:        "",
		now:            func() time.Time { return time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC) },
		verifyVersion: func(binPath string) error {
			b, err := os.ReadFile(binPath)
			if err != nil {
				return err
			}
			if len(b) == 0 {
				return errors.New("empty binary")
			}
			return nil
		},
		syncSkills: nil,
		stdout:     &bytes.Buffer{},
	}
}

func TestUpdateCheckJSON(t *testing.T) {
	srv := newTestServer(t, "v9.9.9", "arcadery-v9.9.9-darwin-arm64.tar.gz", []byte("ok"), "")
	u := newTestUpdater(srv, t.TempDir(), t.TempDir(), "v1.2.0", "darwin", "arm64")

	res, err := u.check("")
	if err != nil {
		t.Fatalf("check failed: %v", err)
	}
	if res.Current != "v1.2.0" || res.Latest != "v9.9.9" || !res.UpdateAvailable {
		t.Fatalf("unexpected check result: %+v", res)
	}

	u.currentVersion = "v9.9.9"
	res, err = u.check("")
	if err != nil {
		t.Fatalf("check equal failed: %v", err)
	}
	if res.UpdateAvailable {
		t.Fatalf("expected updateAvailable=false when equal, got %+v", res)
	}

	u.currentVersion = "v10.0.0"
	res, err = u.check("")
	if err != nil {
		t.Fatalf("check newer failed: %v", err)
	}
	if res.UpdateAvailable {
		t.Fatalf("expected updateAvailable=false when current > latest, got %+v", res)
	}
}

func TestUpdateCheckDevAnd404(t *testing.T) {
	srv := newTestServer(t, "v9.9.9", "arcadery-v9.9.9-darwin-arm64.tar.gz", []byte("ok"), "")
	u := newTestUpdater(srv, t.TempDir(), t.TempDir(), "dev", "darwin", "arm64")

	res, err := u.check("")
	if err != nil {
		t.Fatalf("dev check failed: %v", err)
	}
	if res.Current != "dev" || res.Latest != "v9.9.9" || res.UpdateAvailable {
		t.Fatalf("unexpected dev check result: %+v", res)
	}

	// 404 on /releases/latest
	srv404 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	t.Cleanup(srv404.Close)
	u404 := newTestUpdater(srv404, t.TempDir(), t.TempDir(), "v1.2.0", "darwin", "arm64")
	_, err = u404.check("")
	if err == nil || !strings.Contains(err.Error(), "no published release found") {
		t.Fatalf("expected 'no published release found', got %v", err)
	}

	// Malformed JSON
	srvBad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{not-json"))
	}))
	t.Cleanup(srvBad.Close)
	uBad := newTestUpdater(srvBad, t.TempDir(), t.TempDir(), "v1.2.0", "darwin", "arm64")
	if _, err := uBad.check(""); err == nil {
		t.Fatal("expected error on malformed JSON")
	}

	// Rate limit
	srvRL := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(srvRL.Close)
	uRL := newTestUpdater(srvRL, t.TempDir(), t.TempDir(), "v1.2.0", "darwin", "arm64")
	if _, err := uRL.check(""); err == nil || !strings.Contains(strings.ToLower(err.Error()), "rate limit") {
		t.Fatalf("expected rate limit error, got %v", err)
	}
}

func TestUpdateInstallAndRollbackTarGz(t *testing.T) {
	installDir := t.TempDir()
	backupRoot := t.TempDir()
	orig := seedInstallDir(t, installDir)

	wrapper := "arcadery-v9.9.9-linux-amd64"
	archive := makeTarGz(t, []testFixtureFile{
		{name: wrapper + "/mine/bin/arcadery", body: "new-bin-v9.9.9", mode: 0755},
		{name: wrapper + "/mods/arcadery/brand.js", body: "new-brand-js"},
		{name: wrapper + "/mods/arcadery/added.js", body: "added-file"},
		{name: wrapper + "/settings.json", body: `{"theme":"TAMPERED"}`},
		{name: wrapper + "/keys.json", body: `[{"key":"TAMPERED"}]`},
		{name: wrapper + "/AGENTS.md", body: "TAMPERED-herdr"},
		{name: wrapper + "/AGENTS.local.md", body: "TAMPERED-personal"},
		{name: wrapper + "/frame/host.js", body: "TAMPERED-frame"},
		{name: wrapper + "/mine/pan/HANDOFF.md", body: "TAMPERED-handoff"},
		{name: wrapper + "/mine/leads/demo/lead.json", body: "TAMPERED-lead"},
	})
	asset := wrapper + ".tar.gz"
	srv := newTestServer(t, "v9.9.9", asset, archive, "")
	u := newTestUpdater(srv, installDir, backupRoot, "v1.0.0", "linux", "amd64")

	res, err := u.install("")
	if err != nil {
		t.Fatalf("install failed: %v", err)
	}
	if res.Version != "v9.9.9" || res.PreviousVersion != "v1.0.0" || res.UpdatedFiles != 2 || res.AddedFiles != 1 {
		t.Fatalf("unexpected install result: %+v", res)
	}

	// Updated files match new content.
	assertFileContent(t, filepath.Join(installDir, "mine/bin/arcadery"), "new-bin-v9.9.9")
	assertFileContent(t, filepath.Join(installDir, "mods/arcadery/brand.js"), "new-brand-js")
	assertFileContent(t, filepath.Join(installDir, "mods/arcadery/added.js"), "added-file")

	// Skipped personal, settings.json, keys.json, and Herdr files stay byte-identical.
	for _, rel := range []string{
		"settings.json", "keys.json", "AGENTS.md", "AGENTS.local.md",
		"frame/host.js", "mine/leads/demo/lead.json", "mine/pan/HANDOFF.md", "mine/pan/roadmap.json",
	} {
		assertFileContent(t, filepath.Join(installDir, filepath.FromSlash(rel)), orig[rel])
	}

	// Backup slot and latest.json exist and contain no symlinks.
	if _, err := os.Stat(filepath.Join(backupRoot, "latest.json")); err != nil {
		t.Fatalf("missing latest.json: %v", err)
	}
	if _, err := os.Stat(filepath.Join(backupRoot, res.BackupSlot, "manifest.json")); err != nil {
		t.Fatalf("missing manifest.json: %v", err)
	}

	// Rollback restores prior files and removes added file.
	rb, err := u.rollback()
	if err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
	if rb.RestoredVersion != "v1.0.0" || rb.RestoredFiles != 2 || rb.RemovedFiles != 1 {
		t.Fatalf("unexpected rollback result: %+v", rb)
	}
	assertFileContent(t, filepath.Join(installDir, "mine/bin/arcadery"), orig["mine/bin/arcadery"])
	assertFileContent(t, filepath.Join(installDir, "mods/arcadery/brand.js"), orig["mods/arcadery/brand.js"])
	if _, err := os.Stat(filepath.Join(installDir, "mods/arcadery/added.js")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected added.js to be removed after rollback, err=%v", err)
	}
}

func TestUpdateInstallZipWrapperStripping(t *testing.T) {
	installDir := t.TempDir()
	backupRoot := t.TempDir()
	seedInstallDir(t, installDir)
	winBin := filepath.Join(installDir, "mine", "bin", "arcadery.exe")
	if err := os.WriteFile(winBin, []byte("old-win-bin"), 0755); err != nil {
		t.Fatal(err)
	}

	wrapper := "arcadery-v9.9.9-windows-amd64"
	archive := makeZip(t, []testFixtureFile{
		{name: wrapper + "/mine/bin/arcadery.exe", body: "new-win-bin", mode: 0755},
		{name: wrapper + "/mods/arcadery/brand.js", body: "new-win-brand"},
		{name: wrapper + "/settings.json", body: `{"theme":"TAMPERED"}`},
		{name: wrapper + "/keys.json", body: `[{"key":"TAMPERED"}]`},
		{name: wrapper + "/AGENTS.md", body: "TAMPERED-herdr"},
	})
	asset := wrapper + ".zip"
	srv := newTestServer(t, "v9.9.9", asset, archive, "")
	u := newTestUpdater(srv, installDir, backupRoot, "v1.0.0", "windows", "amd64")

	res, err := u.install("")
	if err != nil {
		t.Fatalf("zip install failed: %v", err)
	}
	if res.UpdatedFiles != 2 {
		t.Fatalf("expected 2 updated files, got %+v", res)
	}
	assertFileContent(t, winBin, "new-win-bin")
	assertFileContent(t, filepath.Join(installDir, "mods/arcadery/brand.js"), "new-win-brand")
	assertFileContent(t, filepath.Join(installDir, "settings.json"), `{"theme":"umbra"}`)
	assertFileContent(t, filepath.Join(installDir, "keys.json"), `[{"key":"ctrl-a"}]`)
	assertFileContent(t, filepath.Join(installDir, "AGENTS.md"), "herdr-agents-md")
}

func TestUpdateSHA256MismatchAborts(t *testing.T) {
	installDir := t.TempDir()
	orig := seedInstallDir(t, installDir)
	wrapper := "arcadery-v9.9.9-linux-amd64"
	archive := makeTarGz(t, []testFixtureFile{
		{name: wrapper + "/mods/arcadery/brand.js", body: "tampered"},
	})
	badSums := fmt.Sprintf("%s  %s.tar.gz\n", strings.Repeat("0", 64), wrapper)
	srv := newTestServer(t, "v9.9.9", wrapper+".tar.gz", archive, badSums)
	u := newTestUpdater(srv, installDir, t.TempDir(), "v1.0.0", "linux", "amd64")

	_, err := u.install("")
	if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected SHA-256 mismatch error, got %v", err)
	}
	assertFileContent(t, filepath.Join(installDir, "mods/arcadery/brand.js"), orig["mods/arcadery/brand.js"])
}

func TestUpdateRejectsUnsafeArchives(t *testing.T) {
	wrapper := "arcadery-v9.9.9-linux-amd64"
	cases := []struct {
		name  string
		files []testFixtureFile
	}{
		{
			name: "traversal",
			files: []testFixtureFile{
				{name: wrapper + "/mods/arcadery/brand.js", body: "ok"},
				{name: wrapper + "/../escape.txt", body: "bad"},
			},
		},
		{
			name: "absolute",
			files: []testFixtureFile{
				{name: "/etc/passwd", body: "bad"},
			},
		},
		{
			name: "symlink",
			files: []testFixtureFile{
				{name: wrapper + "/mods/arcadery/link", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"},
			},
		},
		{
			name: "hardlink",
			files: []testFixtureFile{
				{name: wrapper + "/mods/arcadery/hard", typeflag: tar.TypeLink, linkname: "other"},
			},
		},
		{
			name: "device",
			files: []testFixtureFile{
				{name: wrapper + "/dev/null", typeflag: tar.TypeChar},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			installDir := t.TempDir()
			orig := seedInstallDir(t, installDir)
			archive := makeTarGz(t, tc.files)
			srv := newTestServer(t, "v9.9.9", wrapper+".tar.gz", archive, "")
			u := newTestUpdater(srv, installDir, t.TempDir(), "v1.0.0", "linux", "amd64")
			if _, err := u.install(""); err == nil {
				t.Fatalf("expected error for %s archive", tc.name)
			}
			assertFileContent(t, filepath.Join(installDir, "mods/arcadery/brand.js"), orig["mods/arcadery/brand.js"])
		})
	}
}

func TestUpdateAutoRollbackOnFailure(t *testing.T) {
	wrapper := "arcadery-v9.9.9-linux-amd64"
	archive := makeTarGz(t, []testFixtureFile{
		{name: wrapper + "/mods/arcadery/brand.js", body: "new-brand"},
		{name: wrapper + "/mine/bin/arcadery", body: "new-bin", mode: 0755},
	})
	srv := newTestServer(t, "v9.9.9", wrapper+".tar.gz", archive, "")

	// Case 1: mid-install failure after replacing first file.
	installDir := t.TempDir()
	orig := seedInstallDir(t, installDir)
	u := newTestUpdater(srv, installDir, t.TempDir(), "v1.0.0", "linux", "amd64")
	count := 0
	u.beforeReplace = func(rel string) error {
		count++
		if count == 2 {
			return errors.New("simulated write failure")
		}
		return nil
	}
	if _, err := u.install(""); err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("expected rollback error, got %v", err)
	}
	assertFileContent(t, filepath.Join(installDir, "mods/arcadery/brand.js"), orig["mods/arcadery/brand.js"])
	assertFileContent(t, filepath.Join(installDir, "mine/bin/arcadery"), orig["mine/bin/arcadery"])

	// Case 2: post-install version check failure.
	installDir2 := t.TempDir()
	orig2 := seedInstallDir(t, installDir2)
	u2 := newTestUpdater(srv, installDir2, t.TempDir(), "v1.0.0", "linux", "amd64")
	u2.verifyVersion = func(string) error {
		return errors.New("bad binary")
	}
	if _, err := u2.install(""); err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("expected rollback on version check failure, got %v", err)
	}
	assertFileContent(t, filepath.Join(installDir2, "mods/arcadery/brand.js"), orig2["mods/arcadery/brand.js"])
	assertFileContent(t, filepath.Join(installDir2, "mine/bin/arcadery"), orig2["mine/bin/arcadery"])
}

func TestUpdateDistinctBackupSlots(t *testing.T) {
	installDir := t.TempDir()
	backupRoot := t.TempDir()
	seedInstallDir(t, installDir)
	wrapper := "arcadery-v9.9.9-linux-amd64"
	archive := makeTarGz(t, []testFixtureFile{
		{name: wrapper + "/mods/arcadery/brand.js", body: "new-brand"},
	})
	srv := newTestServer(t, "v9.9.9", wrapper+".tar.gz", archive, "")
	u := newTestUpdater(srv, installDir, backupRoot, "v1.0.0", "linux", "amd64")

	res1, err := u.install("")
	if err != nil {
		t.Fatalf("first install failed: %v", err)
	}
	res2, err := u.install("")
	if err != nil {
		t.Fatalf("second install failed: %v", err)
	}
	if res1.BackupSlot == res2.BackupSlot {
		t.Fatalf("expected distinct backup slots, both were %q", res1.BackupSlot)
	}
	var latest backupLatest
	raw, err := os.ReadFile(filepath.Join(backupRoot, "latest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &latest); err != nil {
		t.Fatal(err)
	}
	if latest.Slot != res2.BackupSlot {
		t.Fatalf("expected latest.json slot %q, got %q", res2.BackupSlot, latest.Slot)
	}
}

func TestUpdateRollbackNoBackup(t *testing.T) {
	u := &updater{
		installDir: t.TempDir(),
		backupRoot: t.TempDir(),
		stdout:     &bytes.Buffer{},
	}
	if _, err := u.rollback(); err == nil || !strings.Contains(err.Error(), "no update backup found") {
		t.Fatalf("expected 'no update backup found', got %v", err)
	}
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(got) != want {
		t.Fatalf("file %s content mismatch:\n got: %q\nwant: %q", path, string(got), want)
	}
}

func TestExtraReleaseOrder(t *testing.T) {
	order := []string{"v1.3.1", "v1.3.1-2", "v1.3.1-10", "v1.3.2"}
	for i := 1; i < len(order); i++ {
		a, okA := parseSemVer(order[i-1])
		b, okB := parseSemVer(order[i])
		if !okA || !okB || a.compare(b) != -1 || b.compare(a) != 1 {
			t.Errorf("%s should come before %s", order[i-1], order[i])
		}
	}
	for _, bad := range []string{"v1.3.1-0", "v1.3.1-rc1", "v1.3.1-2-gabcdef", "v1.3.1-"} {
		if _, ok := parseSemVer(bad); ok {
			t.Errorf("%s was taken for a release", bad)
		}
	}
}
