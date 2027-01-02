package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	defaultUpdateAPIBase   = "https://api.github.com/repos/josebeu/arcadery"
	defaultUpdateRepoURL   = "https://github.com/josebeu/arcadery/releases"
	updateHTTPTimeout      = 30 * time.Second
	updateMaxArchiveBytes  = 200 << 20
	updateMaxChecksumBytes = 1 << 20
	updateMaxFileBytes     = 100 << 20
)

var (
	// vX.Y.Z, or vX.Y.Z-N for an extra release after it. Builds up to 1.3.1 refuse the second form, so
	// release.yml never makes one the latest.
	semVerRE     = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([1-9][0-9]*))?$`)
	backupSafeRE = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)
	errNoRelease = errors.New("no published release found")
)

type semVer struct {
	major int
	minor int
	patch int
	extra int
}

func parseSemVer(raw string) (semVer, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "dev" {
		return semVer{}, false
	}
	m := semVerRE.FindStringSubmatch(s)
	if m == nil {
		return semVer{}, false
	}
	maj, err1 := strconv.Atoi(m[1])
	min, err2 := strconv.Atoi(m[2])
	pat, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return semVer{}, false
	}
	extra := 0
	if m[4] != "" {
		var err error
		if extra, err = strconv.Atoi(m[4]); err != nil {
			return semVer{}, false
		}
	}
	return semVer{major: maj, minor: min, patch: pat, extra: extra}, true
}

func (a semVer) compare(b semVer) int {
	switch {
	case a.major != b.major:
		if a.major < b.major {
			return -1
		}
		return 1
	case a.minor != b.minor:
		if a.minor < b.minor {
			return -1
		}
		return 1
	case a.patch != b.patch:
		if a.patch < b.patch {
			return -1
		}
		return 1
	case a.extra != b.extra:
		if a.extra < b.extra {
			return -1
		}
		return 1
	default:
		return 0
	}
}

type githubRelease struct {
	TagName    string        `json:"tag_name"`
	Draft      bool          `json:"draft"`
	Prerelease bool          `json:"prerelease"`
	HTMLURL    string        `json:"html_url"`
	Assets     []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type updateCheckResult struct {
	Current         string `json:"current"`
	Latest          string `json:"latest"`
	UpdateAvailable bool   `json:"updateAvailable"`
	ReleaseURL      string `json:"releaseUrl,omitempty"`
	AssetName       string `json:"assetName,omitempty"`
	CheckedAt       string `json:"checkedAt"`
}

type updateInstallResult struct {
	PreviousVersion string `json:"previousVersion"`
	Version         string `json:"version"`
	BackupSlot      string `json:"backupSlot"`
	UpdatedFiles    int    `json:"updatedFiles"`
	AddedFiles      int    `json:"addedFiles"`
	SkippedFiles    int    `json:"skippedFiles"`
}

type updateRollbackResult struct {
	BackupSlot      string `json:"backupSlot"`
	RestoredVersion string `json:"restoredVersion"`
	RestoredFiles   int    `json:"restoredFiles"`
	RemovedFiles    int    `json:"removedFiles"`
}

type backupManifest struct {
	PreviousVersion string   `json:"previousVersion"`
	TargetVersion   string   `json:"targetVersion"`
	CreatedAt       string   `json:"createdAt"`
	Overwritten     []string `json:"overwritten"`
	Added           []string `json:"added"`
}

type backupLatest struct {
	Slot            string `json:"slot"`
	PreviousVersion string `json:"previousVersion"`
	TargetVersion   string `json:"targetVersion"`
	CreatedAt       string `json:"createdAt"`
}

type archiveEntry struct {
	rel  string
	mode os.FileMode
	data []byte
}

type updater struct {
	client         *http.Client
	apiBase        string
	currentVersion string
	goos           string
	goarch         string
	installDir     string
	backupRoot     string
	homeDir        string
	now            func() time.Time
	verifyVersion  func(binPath string) error
	syncSkills     func(home, mDir string) error
	beforeReplace  func(rel string) error
	stdout         io.Writer
}

func newUpdater() *updater {
	mDir := mineDir()
	home, _ := os.UserHomeDir()
	return &updater{
		client:         &http.Client{Timeout: updateHTTPTimeout},
		apiBase:        defaultUpdateAPIBase,
		currentVersion: buildVersion,
		goos:           runtime.GOOS,
		goarch:         runtime.GOARCH,
		installDir:     filepath.Dir(mDir),
		backupRoot:     filepath.Join(cacheDir(), "update-backup"),
		homeDir:        home,
		now:            time.Now,
		verifyVersion:  defaultVerifyVersion,
		syncSkills:     installSkills,
		stdout:         os.Stdout,
	}
}

func defaultVerifyVersion(binPath string) error {
	cmd := exec.Command(binPath, "version")
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("post-install version check failed: %w: %s", err, msg)
		}
		return fmt.Errorf("post-install version check failed: %w", err)
	}
	if strings.TrimSpace(string(out)) == "" {
		return errors.New("post-install version check returned empty output")
	}
	return nil
}

func updateCmd(args []string) error {
	u := newUpdater()
	var checkOnly, asJSON, doRollback bool
	var targetVer string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--check":
			checkOnly = true
		case "--json":
			asJSON = true
		case "--rollback":
			doRollback = true
		case "--version":
			if i+1 >= len(args) {
				return errors.New("--version requires a release tag like v1.2.3")
			}
			i++
			targetVer = strings.TrimSpace(args[i])
		case "-h", "--help":
			fmt.Fprintln(u.stdout, "usage: arcadery update [--check] [--json] [--version vX.Y.Z] [--rollback]")
			return nil
		default:
			if strings.HasPrefix(args[i], "--version=") {
				targetVer = strings.TrimSpace(strings.TrimPrefix(args[i], "--version="))
			} else {
				return fmt.Errorf("unknown update flag %q (usage: arcadery update [--check] [--json] [--version vX.Y.Z] [--rollback])", args[i])
			}
		}
	}
	if checkOnly && doRollback {
		return errors.New("cannot combine --check and --rollback")
	}
	if doRollback {
		res, err := u.rollback()
		if err != nil {
			return err
		}
		if asJSON {
			return writeJSONLine(u.stdout, res)
		}
		fmt.Fprintf(u.stdout, "rolled back to %s (restored %d, removed %d, slot %s)\n",
			res.RestoredVersion, res.RestoredFiles, res.RemovedFiles, res.BackupSlot)
		return nil
	}
	if checkOnly {
		res, err := u.check(targetVer)
		if err != nil {
			return err
		}
		if asJSON {
			return writeJSONLine(u.stdout, res)
		}
		if res.UpdateAvailable {
			fmt.Fprintf(u.stdout, "update available: %s -> %s (%s)\n", res.Current, res.Latest, res.ReleaseURL)
		} else if res.Current == "dev" {
			fmt.Fprintf(u.stdout, "current: %s (latest published: %s)\n", res.Current, res.Latest)
		} else {
			fmt.Fprintf(u.stdout, "up to date: %s (latest: %s)\n", res.Current, res.Latest)
		}
		return nil
	}
	res, err := u.install(targetVer)
	if err != nil {
		return err
	}
	if asJSON {
		return writeJSONLine(u.stdout, res)
	}
	fmt.Fprintf(u.stdout, "updated %s -> %s (updated %d, added %d, skipped %d, backup %s)\n",
		res.PreviousVersion, res.Version, res.UpdatedFiles, res.AddedFiles, res.SkippedFiles, res.BackupSlot)
	return nil
}

func writeJSONLine(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(b))
	return err
}

func (u *updater) archiveName(tag string) (string, error) {
	key := u.goos + "/" + u.goarch
	switch key {
	case "darwin/arm64", "darwin/amd64", "linux/arm64", "linux/amd64":
		return fmt.Sprintf("arcadery-%s-%s-%s.tar.gz", tag, u.goos, u.goarch), nil
	case "windows/amd64":
		return fmt.Sprintf("arcadery-%s-%s-%s.zip", tag, u.goos, u.goarch), nil
	default:
		return "", fmt.Errorf("unsupported platform %s", key)
	}
}

func (u *updater) binaryRelPath() string {
	if u.goos == "windows" {
		return "mine/bin/arcadery.exe"
	}
	return "mine/bin/arcadery"
}

func (u *updater) httpGet(url string, accept string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	ua := "arcadery-updater/" + strings.TrimSpace(u.currentVersion)
	if u.currentVersion == "" {
		ua = "arcadery-updater/dev"
	}
	req.Header.Set("User-Agent", ua)
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	return resp, nil
}

func (u *updater) fetchRelease(tag string) (*githubRelease, error) {
	base := strings.TrimRight(u.apiBase, "/")
	endpoint := base + "/releases/latest"
	if tag != "" {
		if _, ok := parseSemVer(tag); !ok {
			return nil, fmt.Errorf("invalid release version %q (expected vX.Y.Z)", tag)
		}
		if !strings.HasPrefix(tag, "v") {
			tag = "v" + tag
		}
		endpoint = base + "/releases/tags/" + tag
	}
	resp, err := u.httpGet(endpoint, "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		if tag == "" {
			return nil, errNoRelease
		}
		return nil, fmt.Errorf("release %s not found", tag)
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		if resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.StatusCode == http.StatusTooManyRequests {
			return nil, fmt.Errorf("GitHub API rate limit exceeded (HTTP %d)", resp.StatusCode)
		}
		return nil, fmt.Errorf("release check failed with HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("release check failed with HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, updateMaxChecksumBytes))
	if err != nil {
		return nil, fmt.Errorf("failed reading release response: %w", err)
	}
	var rel githubRelease
	if err := json.Unmarshal(body, &rel); err != nil {
		return nil, fmt.Errorf("malformed release metadata: %w", err)
	}
	if rel.TagName == "" {
		return nil, errors.New("release metadata missing tag_name")
	}
	if rel.Draft || rel.Prerelease {
		return nil, fmt.Errorf("release %s is not a published stable release", rel.TagName)
	}
	if _, ok := parseSemVer(rel.TagName); !ok {
		return nil, fmt.Errorf("release tag %q is not valid SemVer vX.Y.Z", rel.TagName)
	}
	if !strings.HasPrefix(rel.TagName, "v") {
		rel.TagName = "v" + rel.TagName
	}
	if rel.HTMLURL == "" {
		rel.HTMLURL = defaultUpdateRepoURL + "/tag/" + rel.TagName
	}
	return &rel, nil
}

func (u *updater) check(targetVer string) (*updateCheckResult, error) {
	rel, err := u.fetchRelease(targetVer)
	if err != nil {
		return nil, err
	}
	cur := strings.TrimSpace(u.currentVersion)
	if cur == "" {
		cur = "dev"
	}
	latestSV, _ := parseSemVer(rel.TagName)
	curSV, curOK := parseSemVer(cur)
	available := curOK && latestSV.compare(curSV) > 0
	asset, _ := u.archiveName(rel.TagName)
	return &updateCheckResult{
		Current:         cur,
		Latest:          rel.TagName,
		UpdateAvailable: available,
		ReleaseURL:      rel.HTMLURL,
		AssetName:       asset,
		CheckedAt:       u.now().UTC().Format(time.RFC3339),
	}, nil
}

func findAsset(rel *githubRelease, name string) (githubAsset, bool) {
	for _, a := range rel.Assets {
		if a.Name == name && a.BrowserDownloadURL != "" {
			return a, true
		}
	}
	return githubAsset{}, false
}

func parseSHA256Sums(data []byte) map[string]string {
	out := make(map[string]string)
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sum := strings.ToLower(fields[0])
		if len(sum) != 64 {
			continue
		}
		if _, err := hex.DecodeString(sum); err != nil {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		name = strings.TrimPrefix(name, "./")
		out[name] = sum
	}
	return out
}

func (u *updater) downloadBytes(url string, maxBytes int64) ([]byte, error) {
	resp, err := u.httpGet(url, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download failed with HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("download exceeded size limit (%d bytes)", maxBytes)
	}
	return data, nil
}

func (u *updater) downloadToTempFile(url string, maxBytes int64) (string, string, error) {
	resp, err := u.httpGet(url, "")
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("archive download failed with HTTP %d", resp.StatusCode)
	}
	tmp, err := os.CreateTemp("", "arcadery-update-*")
	if err != nil {
		return "", "", err
	}
	tmpPath := tmp.Name()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, maxBytes+1))
	closeErr := tmp.Close()
	if err != nil {
		_ = os.Remove(tmpPath)
		return "", "", err
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return "", "", closeErr
	}
	if n > maxBytes {
		_ = os.Remove(tmpPath)
		return "", "", fmt.Errorf("archive exceeded size limit (%d bytes)", maxBytes)
	}
	return tmpPath, hex.EncodeToString(h.Sum(nil)), nil
}

func isUpdateSkipped(rel string) bool {
	norm := strings.ToLower(filepath.ToSlash(rel))
	if norm == "mine/bin/arcadery" || norm == "mine/bin/arcadery.exe" {
		return false
	}
	if norm == "settings.json" || norm == "keys.json" {
		return true
	}
	return isHerdrShipped(rel) || isPersonalPath(rel)
}

func isUnsafeArchivePath(raw string) bool {
	if raw == "" || strings.ContainsRune(raw, 0) {
		return true
	}
	if strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, `\`) {
		return true
	}
	// Reject Windows drive letters like C: or C:/foo.
	if len(raw) >= 2 && raw[1] == ':' && ((raw[0] >= 'a' && raw[0] <= 'z') || (raw[0] >= 'A' && raw[0] <= 'Z')) {
		return true
	}
	slashed := strings.ReplaceAll(raw, `\`, "/")
	for _, seg := range strings.Split(slashed, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func stripWrapperDir(raw, wrapper string) (string, bool, error) {
	if isUnsafeArchivePath(raw) {
		return "", false, fmt.Errorf("unsafe archive path %q", raw)
	}
	slashed := strings.ReplaceAll(raw, `\`, "/")
	trimmed := strings.TrimSuffix(slashed, "/")
	if trimmed == wrapper {
		return "", true, nil
	}
	prefix := wrapper + "/"
	if !strings.HasPrefix(slashed, prefix) {
		return "", false, fmt.Errorf("archive entry %q is outside wrapper directory %q", raw, prefix)
	}
	rel := strings.TrimPrefix(slashed, prefix)
	if isUnsafeArchivePath(rel) {
		return "", false, fmt.Errorf("unsafe archive path %q", raw)
	}
	cleaned := path.Clean(strings.TrimSuffix(rel, "/"))
	if cleaned == "." || cleaned == "" || strings.HasPrefix(cleaned, "/") || strings.HasPrefix(cleaned, "..") {
		return "", false, fmt.Errorf("unsafe archive path %q", raw)
	}
	return cleaned, false, nil
}

func readArchiveEntries(archivePath, wrapper string) ([]archiveEntry, int, error) {
	if strings.HasSuffix(strings.ToLower(archivePath), ".zip") {
		return readZipEntries(archivePath, wrapper)
	}
	return readTarGzEntries(archivePath, wrapper)
}

func readTarGzEntries(archivePath, wrapper string) ([]archiveEntry, int, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	gzr, err := gzip.NewReader(f)
	if err != nil {
		return nil, 0, fmt.Errorf("invalid gzip archive: %w", err)
	}
	defer gzr.Close()
	tr := tar.NewReader(gzr)

	var entries []archiveEntry
	skipped := 0
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, 0, fmt.Errorf("invalid tar archive: %w", err)
		}
		switch hdr.Typeflag {
		case tar.TypeSymlink, tar.TypeLink:
			return nil, 0, fmt.Errorf("archive contains forbidden link entry %q", hdr.Name)
		case tar.TypeChar, tar.TypeBlock, tar.TypeFifo:
			return nil, 0, fmt.Errorf("archive contains forbidden device/fifo entry %q", hdr.Name)
		case tar.TypeDir:
			if _, _, err := stripWrapperDir(hdr.Name, wrapper); err != nil {
				return nil, 0, err
			}
			continue
		case tar.TypeReg, tar.TypeRegA:
		default:
			return nil, 0, fmt.Errorf("archive contains unsupported entry type %d (%q)", hdr.Typeflag, hdr.Name)
		}
		rel, isRoot, err := stripWrapperDir(hdr.Name, wrapper)
		if err != nil {
			return nil, 0, err
		}
		if isRoot {
			continue
		}
		if isUpdateSkipped(rel) {
			skipped++
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, updateMaxFileBytes+1))
		if err != nil {
			return nil, 0, fmt.Errorf("failed reading archive entry %q: %w", rel, err)
		}
		if int64(len(data)) > updateMaxFileBytes {
			return nil, 0, fmt.Errorf("archive entry %q exceeds size limit", rel)
		}
		mode := hdr.FileInfo().Mode().Perm()
		if mode == 0 {
			mode = 0644
		}
		entries = append(entries, archiveEntry{rel: rel, mode: mode, data: data})
	}
	return entries, skipped, nil
}

func readZipEntries(archivePath, wrapper string) ([]archiveEntry, int, error) {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return nil, 0, fmt.Errorf("invalid zip archive: %w", err)
	}
	defer zr.Close()

	var entries []archiveEntry
	skipped := 0
	for _, zf := range zr.File {
		mode := zf.Mode()
		if mode&os.ModeSymlink != 0 {
			return nil, 0, fmt.Errorf("archive contains forbidden symlink entry %q", zf.Name)
		}
		if mode&(os.ModeDevice|os.ModeCharDevice|os.ModeNamedPipe|os.ModeSocket) != 0 {
			return nil, 0, fmt.Errorf("archive contains forbidden special file %q", zf.Name)
		}
		if zf.FileInfo().IsDir() {
			if _, _, err := stripWrapperDir(zf.Name, wrapper); err != nil {
				return nil, 0, err
			}
			continue
		}
		rel, isRoot, err := stripWrapperDir(zf.Name, wrapper)
		if err != nil {
			return nil, 0, err
		}
		if isRoot {
			continue
		}
		if isUpdateSkipped(rel) {
			skipped++
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return nil, 0, fmt.Errorf("failed opening zip entry %q: %w", rel, err)
		}
		data, err := io.ReadAll(io.LimitReader(rc, updateMaxFileBytes+1))
		_ = rc.Close()
		if err != nil {
			return nil, 0, fmt.Errorf("failed reading zip entry %q: %w", rel, err)
		}
		if int64(len(data)) > updateMaxFileBytes {
			return nil, 0, fmt.Errorf("zip entry %q exceeds size limit", rel)
		}
		perm := mode.Perm()
		if perm == 0 {
			perm = 0644
		}
		entries = append(entries, archiveEntry{rel: rel, mode: perm, data: data})
	}
	return entries, skipped, nil
}

func (u *updater) resolveInstallPath(rel string) (string, error) {
	base := filepath.Clean(u.installDir)
	dst := filepath.Clean(filepath.Join(base, filepath.FromSlash(rel)))
	sep := string(os.PathSeparator)
	if dst != base && !strings.HasPrefix(dst, base+sep) {
		return "", fmt.Errorf("path %q escapes install directory", rel)
	}
	return dst, nil
}

func (u *updater) allocateBackupSlot(prevVersion string) (string, string, error) {
	if err := os.MkdirAll(u.backupRoot, 0755); err != nil {
		return "", "", err
	}
	safeVer := backupSafeRE.ReplaceAllString(strings.TrimSpace(prevVersion), "_")
	if safeVer == "" {
		safeVer = "dev"
	}
	ts := u.now().UTC().Format("20060102T150405Z")
	baseName := fmt.Sprintf("%s-%s", safeVer, ts)
	for n := 0; n < 1000; n++ {
		name := baseName
		if n > 0 {
			name = fmt.Sprintf("%s-%d", baseName, n+1)
		}
		dir := filepath.Join(u.backupRoot, name)
		err := os.Mkdir(dir, 0755)
		if err == nil {
			return name, dir, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", "", err
		}
	}
	return "", "", errors.New("could not allocate unique backup slot")
}

func writeFileAtomic(dst string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	tmp := dst + ".arcadery-tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := renameReplace(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func replaceBinary(dst string, data []byte, mode os.FileMode, isWindows bool) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	tmp := dst + ".new"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if !isWindows {
		if err := renameReplace(tmp, dst); err == nil {
			return nil
		}
		// Fallback to .old.exe dance below if direct rename fails on running executable.
	}
	oldPath := dst + ".old.exe"
	_ = os.Remove(oldPath)
	hadOld := false
	if _, err := os.Stat(dst); err == nil {
		if err := os.Rename(dst, oldPath); err != nil {
			_ = os.Remove(tmp)
			return fmt.Errorf("failed moving running binary aside: %w", err)
		}
		hadOld = true
	}
	if err := renameReplace(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		if hadOld {
			_ = os.Rename(oldPath, dst)
		}
		return fmt.Errorf("failed installing new binary: %w", err)
	}
	return nil
}

func (u *updater) writeBackupAndManifest(slotName, slotDir, targetVer string, entries []archiveEntry) (*backupManifest, error) {
	filesDir := filepath.Join(slotDir, "files")
	man := &backupManifest{
		PreviousVersion: u.currentVersion,
		TargetVersion:   targetVer,
		CreatedAt:       u.now().UTC().Format(time.RFC3339),
	}
	if man.PreviousVersion == "" {
		man.PreviousVersion = "dev"
	}
	for _, e := range entries {
		dst, err := u.resolveInstallPath(e.rel)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(dst)
		if errors.Is(err, os.ErrNotExist) {
			man.Added = append(man.Added, e.rel)
			continue
		}
		if err != nil {
			return nil, err
		}
		raw, err := os.ReadFile(dst)
		if err != nil {
			return nil, err
		}
		snap := filepath.Join(filesDir, filepath.FromSlash(e.rel))
		if err := writeFileAtomic(snap, raw, info.Mode().Perm()); err != nil {
			return nil, err
		}
		man.Overwritten = append(man.Overwritten, e.rel)
	}
	manBytes, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomic(filepath.Join(slotDir, "manifest.json"), manBytes, 0644); err != nil {
		return nil, err
	}
	latest := backupLatest{
		Slot:            slotName,
		PreviousVersion: man.PreviousVersion,
		TargetVersion:   man.TargetVersion,
		CreatedAt:       man.CreatedAt,
	}
	latestBytes, err := json.MarshalIndent(latest, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomic(filepath.Join(u.backupRoot, "latest.json"), latestBytes, 0644); err != nil {
		return nil, err
	}
	return man, nil
}

func (u *updater) restoreSlot(slotDir string) (*backupManifest, error) {
	manBytes, err := os.ReadFile(filepath.Join(slotDir, "manifest.json"))
	if err != nil {
		return nil, fmt.Errorf("failed reading backup manifest: %w", err)
	}
	var man backupManifest
	if err := json.Unmarshal(manBytes, &man); err != nil {
		return nil, fmt.Errorf("invalid backup manifest: %w", err)
	}
	filesDir := filepath.Join(slotDir, "files")
	binRel := strings.ToLower(u.binaryRelPath())
	for _, rel := range man.Overwritten {
		dst, err := u.resolveInstallPath(rel)
		if err != nil {
			return nil, err
		}
		snap := filepath.Join(filesDir, filepath.FromSlash(rel))
		info, err := os.Stat(snap)
		if err != nil {
			return nil, fmt.Errorf("missing backup file for %q: %w", rel, err)
		}
		raw, err := os.ReadFile(snap)
		if err != nil {
			return nil, err
		}
		isBin := strings.ToLower(filepath.ToSlash(rel)) == binRel || strings.ToLower(filepath.ToSlash(rel)) == "mine/bin/arcadery" || strings.ToLower(filepath.ToSlash(rel)) == "mine/bin/arcadery.exe"
		if isBin {
			if err := replaceBinary(dst, raw, info.Mode().Perm(), u.goos == "windows"); err != nil {
				return nil, fmt.Errorf("failed restoring binary %q: %w", rel, err)
			}
		} else {
			if err := writeFileAtomic(dst, raw, info.Mode().Perm()); err != nil {
				return nil, fmt.Errorf("failed restoring %q: %w", rel, err)
			}
		}
	}
	for _, rel := range man.Added {
		dst, err := u.resolveInstallPath(rel)
		if err != nil {
			return nil, err
		}
		if err := os.Remove(dst); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("failed removing added file %q: %w", rel, err)
		}
	}
	return &man, nil
}

func (u *updater) install(targetVer string) (*updateInstallResult, error) {
	rel, err := u.fetchRelease(targetVer)
	if err != nil {
		return nil, err
	}
	assetName, err := u.archiveName(rel.TagName)
	if err != nil {
		return nil, err
	}
	sumAsset, ok := findAsset(rel, "SHA256SUMS.txt")
	if !ok {
		return nil, errors.New("release is missing SHA256SUMS.txt")
	}
	arcAsset, ok := findAsset(rel, assetName)
	if !ok {
		return nil, fmt.Errorf("release is missing archive %s", assetName)
	}

	sumsData, err := u.downloadBytes(sumAsset.BrowserDownloadURL, updateMaxChecksumBytes)
	if err != nil {
		return nil, fmt.Errorf("failed downloading SHA256SUMS.txt: %w", err)
	}
	sums := parseSHA256Sums(sumsData)
	expectedHex, ok := sums[assetName]
	if !ok {
		return nil, fmt.Errorf("SHA256SUMS.txt missing entry for %s", assetName)
	}

	tmpArc, actualHex, err := u.downloadToTempFile(arcAsset.BrowserDownloadURL, updateMaxArchiveBytes)
	if err != nil {
		return nil, err
	}
	// Preserve extension so readArchiveEntries picks the right reader.
	ext := ".tar.gz"
	if strings.HasSuffix(strings.ToLower(assetName), ".zip") {
		ext = ".zip"
	}
	arcPath := tmpArc + ext
	if err := os.Rename(tmpArc, arcPath); err != nil {
		_ = os.Remove(tmpArc)
		return nil, err
	}
	defer os.Remove(arcPath)

	if subtle.ConstantTimeCompare([]byte(strings.ToLower(actualHex)), []byte(strings.ToLower(expectedHex))) != 1 {
		return nil, fmt.Errorf("SHA-256 mismatch for %s: expected %s, got %s", assetName, expectedHex, actualHex)
	}

	wrapper := fmt.Sprintf("arcadery-%s-%s-%s", rel.TagName, u.goos, u.goarch)
	entries, skipped, err := readArchiveEntries(arcPath, wrapper)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, errors.New("archive contains no installable files")
	}

	slotName, slotDir, err := u.allocateBackupSlot(u.currentVersion)
	if err != nil {
		return nil, err
	}
	man, err := u.writeBackupAndManifest(slotName, slotDir, rel.TagName, entries)
	if err != nil {
		return nil, fmt.Errorf("failed creating backup snapshot: %w", err)
	}

	rollbackWithErr := func(cause error) error {
		if _, rbErr := u.restoreSlot(slotDir); rbErr != nil {
			return fmt.Errorf("%w (automatic rollback also failed: %v)", cause, rbErr)
		}
		return fmt.Errorf("%w (rolled back to %s)", cause, man.PreviousVersion)
	}

	binRel := strings.ToLower(u.binaryRelPath())
	installedBin := ""
	for _, e := range entries {
		if u.beforeReplace != nil {
			if err := u.beforeReplace(e.rel); err != nil {
				return nil, rollbackWithErr(err)
			}
		}
		dst, err := u.resolveInstallPath(e.rel)
		if err != nil {
			return nil, rollbackWithErr(err)
		}
		lower := strings.ToLower(filepath.ToSlash(e.rel))
		if lower == binRel || lower == "mine/bin/arcadery" || lower == "mine/bin/arcadery.exe" {
			mode := e.mode
			if mode&0111 == 0 {
				mode |= 0755
			}
			if err := replaceBinary(dst, e.data, mode, u.goos == "windows"); err != nil {
				return nil, rollbackWithErr(err)
			}
			installedBin = dst
		} else {
			if err := writeFileAtomic(dst, e.data, e.mode); err != nil {
				return nil, rollbackWithErr(err)
			}
		}
	}

	if u.syncSkills != nil && u.homeDir != "" {
		if err := u.syncSkills(u.homeDir, filepath.Join(u.installDir, "mine")); err != nil {
			return nil, rollbackWithErr(fmt.Errorf("skill sync failed: %w", err))
		}
	}

	if installedBin != "" && u.verifyVersion != nil {
		if err := u.verifyVersion(installedBin); err != nil {
			return nil, rollbackWithErr(err)
		}
	}

	return &updateInstallResult{
		PreviousVersion: man.PreviousVersion,
		Version:         rel.TagName,
		BackupSlot:      slotName,
		UpdatedFiles:    len(man.Overwritten),
		AddedFiles:      len(man.Added),
		SkippedFiles:    skipped,
	}, nil
}

func (u *updater) rollback() (*updateRollbackResult, error) {
	latestBytes, err := os.ReadFile(filepath.Join(u.backupRoot, "latest.json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("no update backup found")
		}
		return nil, err
	}
	var latest backupLatest
	if err := json.Unmarshal(latestBytes, &latest); err != nil || latest.Slot == "" {
		return nil, errors.New("invalid backup index (latest.json)")
	}
	if isUnsafeArchivePath(latest.Slot) || strings.Contains(latest.Slot, "/") || strings.Contains(latest.Slot, `\`) {
		return nil, errors.New("invalid backup slot name")
	}
	slotDir := filepath.Join(u.backupRoot, latest.Slot)
	man, err := u.restoreSlot(slotDir)
	if err != nil {
		return nil, err
	}
	// Verify restored binary if one was overwritten.
	if u.verifyVersion != nil {
		for _, rel := range man.Overwritten {
			lower := strings.ToLower(filepath.ToSlash(rel))
			if lower == "mine/bin/arcadery" || lower == "mine/bin/arcadery.exe" {
				dst, err := u.resolveInstallPath(rel)
				if err == nil {
					if err := u.verifyVersion(dst); err != nil {
						return nil, fmt.Errorf("restored binary failed version check: %w", err)
					}
				}
				break
			}
		}
	}
	return &updateRollbackResult{
		BackupSlot:      latest.Slot,
		RestoredVersion: man.PreviousVersion,
		RestoredFiles:   len(man.Overwritten),
		RemovedFiles:    len(man.Added),
	}, nil
}
