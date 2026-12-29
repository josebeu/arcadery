package main

import (
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func makeGrokSQLite(t *testing.T, home, id string, blobs ...struct {
	key string
	raw []byte
}) string {
	t.Helper()
	db := filepath.Join(home, ".grok", "agent-host", "sessions", id, "session.sqlite")
	if err := os.MkdirAll(filepath.Dir(db), 0o755); err != nil {
		t.Fatal(err)
	}
	var sql strings.Builder
	sql.WriteString("CREATE TABLE IF NOT EXISTS cursorDiskKV (key TEXT PRIMARY KEY, value BLOB);\n")
	for _, b := range blobs {
		h := strings.ToUpper(hex.EncodeToString(b.raw))
		sql.WriteString("INSERT OR REPLACE INTO cursorDiskKV (key, value) VALUES ('" + b.key + "', X'" + h + "');\n")
	}
	cmd := exec.Command(sqlite3Bin(t), db)
	cmd.Stdin = strings.NewReader(sql.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sqlite3 setup: %v: %s", err, out)
	}
	return db
}

func TestGrokSQLiteReadsJSONAndIgnoresProtobuf(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	id := "grok-sess-1"
	proto := []byte{0x0a, 0x05, 0xff, 0xfe, 0x00, 0x01, 0x80} // invalid UTF-8 / protobuf
	userJSON := []byte(`{"role":"user","message":{"content":"<user_query>(Barrage, ref abc123)\nBuild it</user_query>"}}`)
	assistantJSON := []byte(`{"role":"assistant","message":{"content":"BUILT 1234567890abcdef"}}`)
	makeGrokSQLite(t, home, id,
		struct {
			key string
			raw []byte
		}{"kv:1", proto},
		struct {
			key string
			raw []byte
		}{"kv:2", userJSON},
		struct {
			key string
			raw []byte
		}{"kv:3", assistantJSON},
	)

	turns := turnsOf(grokCLI, id)
	if len(turns) != 2 {
		t.Fatalf("got %d turns, want 2: %+v", len(turns), turns)
	}
	if turns[0].mine || !strings.Contains(turns[0].text, "ref abc123") {
		t.Errorf("user turn = %+v", turns[0])
	}
	if !turns[1].mine || turns[1].text != "BUILT 1234567890abcdef" {
		t.Errorf("assistant turn = %+v", turns[1])
	}
}

func TestGrokSQLiteDirectContentField(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	id := "grok-sess-direct"
	makeGrokSQLite(t, home, id,
		struct {
			key string
			raw []byte
		}{"kv:1", []byte(`{"role":"user","content":"(Barrage, ref def456)\nDo it"}`)},
		struct {
			key string
			raw []byte
		}{"kv:2", []byte(`{"role":"assistant","content":"BUILT deadbeef1234"}`)},
	)

	turns := turnsOf(grokCLI, id)
	if len(turns) != 2 {
		t.Fatalf("got %d turns, want 2: %+v", len(turns), turns)
	}
	if !turns[1].mine || turns[1].text != "BUILT deadbeef1234" {
		t.Errorf("assistant turn = %+v", turns[1])
	}
}

func TestGrokSQLiteReadsWAL(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	id := "grok-sess-wal"
	db := makeGrokSQLite(t, home, id,
		struct {
			key string
			raw []byte
		}{"kv:1", []byte(`{"role":"user","content":"(Barrage, ref wal001)\nBuild"}`)},
	)
	// Switch to WAL mode and hold an open reader transaction so the subsequent write stays
	// uncheckpointed in session.sqlite-wal only.
	sqlite := sqlite3Bin(t)
	if out, err := exec.Command(sqlite, db, "PRAGMA journal_mode=WAL;").CombinedOutput(); err != nil {
		t.Fatalf("wal pragma: %v %s", err, out)
	}
	reader := exec.Command(sqlite, db)
	readerIn, err := reader.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	readerOut, err := reader.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		readerIn.Close()
		reader.Wait()
	}()
	if _, err := readerIn.Write([]byte("BEGIN;\nSELECT count(*) FROM cursorDiskKV;\n")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 16)
	if _, err := readerOut.Read(buf); err != nil {
		t.Fatal(err)
	}

	assistantHex := strings.ToUpper(hex.EncodeToString([]byte(`{"role":"assistant","content":"BUILT abcdef123456"}`)))
	if out, err := exec.Command(sqlite, db, "INSERT INTO cursorDiskKV (key, value) VALUES ('kv:2', X'"+assistantHex+"');").CombinedOutput(); err != nil {
		t.Fatalf("wal insert: %v %s", err, out)
	}

	walPath := db + "-wal"
	if st, err := os.Stat(walPath); err != nil || st.Size() == 0 {
		t.Fatalf("expected non-empty WAL file %s, got stat=%v err=%v", walPath, st, err)
	}
	// Confirm immutable=1 truly cannot see the WAL-only row.
	immOut, err := exec.Command(sqlite, "-readonly", "-json", "file:"+filepath.ToSlash(db)+"?immutable=1", "select key from cursorDiskKV where key='kv:2'").Output()
	if err != nil {
		t.Fatalf("immutable=1 read failed, so the check below would prove nothing: %v", err)
	}
	if strings.Contains(string(immOut), "kv:2") {
		t.Fatalf("immutable=1 unexpectedly saw kv:2; test did not isolate verdict in WAL")
	}

	turns := turnsOf(grokCLI, id)
	if len(turns) != 2 || turns[1].text != "BUILT abcdef123456" {
		t.Fatalf("got turns %+v, want WAL assistant verdict", turns)
	}
}

func TestQueryDoesNotFallbackToImmutableWithWAL(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a read-only folder doesn't stop SQLite making its -shm and -wal files on Windows, so this check can't fail there")
	}
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	home := t.TempDir()
	id := "grok-sess-wal-ro"
	db := makeGrokSQLite(t, home, id,
		struct {
			key string
			raw []byte
		}{"kv:1", []byte(`{"role":"user","content":"old"}`)},
	)
	sqlite := sqlite3Bin(t)
	if out, err := exec.Command(sqlite, db, "PRAGMA journal_mode=WAL;").CombinedOutput(); err != nil {
		t.Fatalf("wal pragma: %v %s", err, out)
	}
	reader := exec.Command(sqlite, db)
	readerIn, err := reader.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	readerOut, err := reader.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		readerIn.Close()
		reader.Wait()
	}()
	if _, err := readerIn.Write([]byte("BEGIN;\nSELECT count(*) FROM cursorDiskKV;\n")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 16)
	if _, err := readerOut.Read(buf); err != nil {
		t.Fatal(err)
	}
	newHex := strings.ToUpper(hex.EncodeToString([]byte(`{"role":"assistant","content":"BUILT new"}`)))
	if out, err := exec.Command(sqlite, db, "INSERT INTO cursorDiskKV (key, value) VALUES ('kv:2', X'"+newHex+"');").CombinedOutput(); err != nil {
		t.Fatalf("wal insert: %v %s", err, out)
	}
	// Remove -shm and make dir read-only so plain sqlite3 -readonly -json fails while -wal is non-empty.
	dir := filepath.Dir(db)
	os.Remove(db + "-shm")
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })

	var rows []map[string]any
	if err := query(db, "select key, hex(value) value from cursorDiskKV", &rows); err == nil {
		t.Fatalf("query() fell back to immutable=1 despite non-empty -wal; got rows=%+v", rows)
	}
}

func TestGrokSQLiteTalkCacheSourceSwitchesToSameSizeJSONL(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	id := "grok-sess-same-size"
	db := makeGrokSQLite(t, home, id,
		struct {
			key string
			raw []byte
		}{"kv:1", []byte(`{"role":"assistant","content":"BUILT 1111111111111"}`)},
	)
	var dbSize int64
	for _, f := range []string{db, db + "-wal"} {
		if st, err := os.Stat(f); err == nil {
			dbSize += st.Size()
		}
	}

	w := &workflow{}
	s := &session{Harness: grokCLI, ID: id, Ref: "r1"}
	first := w.talk(s)
	if len(first.turns) != 1 || first.turns[0].text != "BUILT 1111111111111" {
		t.Fatalf("expected sqlite prime, got %+v", first.turns)
	}

	line := `{"role":"assistant","message":{"content":"BUILT 2222222222222"}}` + "\n"
	if int64(len(line)) > dbSize {
		t.Fatalf("test assumption failed: line %d > dbSize %d", len(line), dbSize)
	}
	padded := line + strings.Repeat(" ", int(dbSize)-len(line))
	jsonlPath := filepath.Join(home, ".grok", "agent-host", "projects", "proj", "agent-transcripts", id, id+".jsonl")
	writeFile(t, jsonlPath, padded)

	second := w.talk(s)
	if len(second.turns) != 1 || second.turns[0].text != "BUILT 2222222222222" {
		t.Fatalf("expected same-sized jsonl to win over cached sqlite, got %+v", second.turns)
	}
}

func TestGrokSQLitePrefersJSONL(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	id := "grok-sess-both"
	makeGrokSQLite(t, home, id,
		struct {
			key string
			raw []byte
		}{"kv:1", []byte(`{"role":"assistant","content":"BUILT 1111111111111"}`)},
	)
	jsonlPath := filepath.Join(home, ".grok", "agent-host", "projects", "proj", "agent-transcripts", id, id+".jsonl")
	writeFile(t, jsonlPath, `{"role":"assistant","message":{"content":"BUILT 2222222222222"}}`+"\n")

	w := &workflow{}
	s := &session{Harness: grokCLI, ID: id, Ref: "r1"}
	got := w.talk(s)
	if len(got.turns) != 1 || got.turns[0].text != "BUILT 2222222222222" {
		t.Fatalf("expected jsonl to win over sqlite, got %+v", got.turns)
	}
}

func TestGrokSQLiteMissingOrUnreadableNotCached(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	id := "grok-sess-fail"
	w := &workflow{}
	s := &session{Harness: grokCLI, ID: id, Ref: "ref1"}

	// Missing db -> empty turns, not cached.
	if got := w.talk(s); len(got.turns) != 0 {
		t.Fatalf("missing sqlite returned turns: %+v", got.turns)
	}
	if _, cached := w.talks[id]; cached {
		t.Fatalf("failed/missing sqlite read must not be cached in w.talks")
	}

	db := makeGrokSQLite(t, home, id,
		struct {
			key string
			raw []byte
		}{"kv:1", []byte(`{"role":"assistant","content":"BUILT 9999999999999"}`)},
	)
	// Unreadable db (chmod 000). Windows' chmod only sets read-only, so there the file stays readable
	// and this part is left out: a read that fails can't be made that way on Windows.
	if runtime.GOOS != "windows" {
		if err := os.Chmod(db, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(db, 0o644) })

		if got := w.talk(s); len(got.turns) != 0 {
			// Note: running as root would bypass chmod 0; skip only if root can read it.
			if os.Geteuid() != 0 {
				t.Fatalf("unreadable sqlite invented turns: %+v", got.turns)
			}
		}
		if os.Geteuid() != 0 {
			if _, cached := w.talks[id]; cached {
				t.Fatalf("unreadable sqlite read must not be cached in w.talks")
			}
		}
	}

	// Now restore permissions: next w.talk(s) must succeed without recreating w.
	if err := os.Chmod(db, 0o644); err != nil {
		t.Fatal(err)
	}
	got := w.talk(s)
	if len(got.turns) != 1 || got.turns[0].text != "BUILT 9999999999999" {
		t.Fatalf("after restoring readability, got %+v", got.turns)
	}
	if _, cached := w.talks[id]; !cached {
		t.Errorf("successful sqlite read should be cached")
	}
	// Ensure lastWrite reflects session.sqlite mtime.
	if w.lastWrite(s).IsZero() {
		t.Errorf("lastWrite for grok sqlite session should be non-zero")
	}
	_ = time.Now()
}

func TestTurnsOfAgyPrefersFullTranscript(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	id := "agy-full-1"
	dir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", id, ".system_generated", "logs")
	writeFile(t, filepath.Join(dir, "transcript.jsonl"),
		`{"type":"PLANNER_RESPONSE","created_at":"2026-12-20T11:20:00Z","content":"BLOCKED abc1234\n<truncated 4533 bytes>"}`+"\n")
	// Without transcript_full.jsonl, fallback returns transcript.jsonl.
	if got := turnsOf(agy, id); len(got) != 1 || !strings.Contains(got[0].text, "<truncated") {
		t.Fatalf("fallback turnsOf = %+v, want compact transcript.jsonl", got)
	}
	// With transcript_full.jsonl beside it, turnsOf returns the untruncated text.
	full := "BLOCKED abc1234\n### Blocking\n1. Full finding details without truncation."
	writeFile(t, filepath.Join(dir, "transcript_full.jsonl"),
		`{"type":"PLANNER_RESPONSE","created_at":"2026-12-20T11:20:00Z","content":"BLOCKED abc1234\n### Blocking\n1. Full finding details without truncation."}`+"\n")
	got := turnsOf(agy, id)
	if len(got) != 1 || got[0].text != full {
		t.Fatalf("full turnsOf = %+v, want %q", got, full)
	}
}

func TestCodexVerdictReaderAndTalked(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	if !hasVerdictReader(codexCLI) {
		t.Fatal("hasVerdictReader(codexCLI) = false, want true")
	}
	id := "019a0000-0000-7000-8000-000000000222"
	if talked(codexCLI, id) {
		t.Fatal("talked(codexCLI, missing id) = true, want false")
	}
	dir := filepath.Join(home, ".codex", "sessions", "2026", "12", "21")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "rollout-2026-12-21T12-00-00-"+id+".jsonl")
	lines := strings.Join([]string{
		`{"type":"response_item","timestamp":"2026-12-21T12:00:00Z","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>skip me</environment_context>"}]}}`,
		`{"type":"response_item","timestamp":"2026-12-21T12:00:01Z","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"(Barrage, ref abc1234567)\nBuild it"}]}}`,
		`{"type":"response_item","timestamp":"2026-12-21T12:02:00Z","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"BUILT deadbeef123\nAll proofs green."}]}}`,
	}, "\n") + "\n"
	writeFile(t, path, lines)
	if !talked(codexCLI, id) {
		t.Fatal("talked(codexCLI, id) = false, want true")
	}
	turns := turnsOf(codexCLI, id)
	if len(turns) != 2 {
		t.Fatalf("turnsOf(codexCLI) = %d turns, want 2: %+v", len(turns), turns)
	}
	if turns[0].mine || !strings.Contains(turns[0].text, "ref abc1234567") {
		t.Errorf("user turn = %+v", turns[0])
	}
	if !turns[1].mine || !strings.HasPrefix(turns[1].text, "BUILT deadbeef123") {
		t.Errorf("assistant turn = %+v", turns[1])
	}
}

// A folder where the database should be can't be read on any system: nothing is cached, and the
// database is read once it is a file again.
func TestGrokSQLiteFolderInPlaceNotCached(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	id := "grok-sess-folder"
	row := struct {
		key string
		raw []byte
	}{"kv:1", []byte("{\"role\":\"assistant\",\"content\":\"BUILT 8888888888888\"}")}
	db := makeGrokSQLite(t, home, id, row)
	if err := os.Remove(db); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(db, 0o755); err != nil {
		t.Fatal(err)
	}
	w := &workflow{}
	s := &session{Harness: grokCLI, ID: id, Ref: "ref1"}
	if got := w.talk(s); len(got.turns) != 0 {
		t.Fatalf("a folder in place of the database gave turns: %+v", got.turns)
	}
	if _, cached := w.talks[id]; cached {
		t.Fatal("a folder read must not be cached in w.talks")
	}
	if err := os.Remove(db); err != nil {
		t.Fatal(err)
	}
	makeGrokSQLite(t, home, id, row)
	got := w.talk(s)
	if len(got.turns) != 1 || got.turns[0].text != "BUILT 8888888888888" {
		t.Fatalf("once the database is back, got %+v", got.turns)
	}
	if _, cached := w.talks[id]; !cached {
		t.Error("the database read should be cached")
	}
}
