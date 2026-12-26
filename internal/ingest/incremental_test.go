package ingest

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"agentmem/internal/store"
)

func testEnv(t *testing.T) *sql.DB {
	t.Helper()
	state := t.TempDir()
	t.Setenv("AGENTMEM_STATE_DIR", state)
	t.Setenv("AGENTMEM_HERMES_DB", filepath.Join(state, "no-hermes.db"))
	db, err := store.Open(state)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func appendFile(t *testing.T, path, content string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
}

func queryInt(t *testing.T, db *sql.DB, q string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func ingest(t *testing.T, db *sql.DB, storeName, path string) int {
	t.Helper()
	ins, sk, err := IngestJSONL(db, storeName, path)
	if err != nil || sk != 0 {
		t.Fatalf("ingest %s: skipped=%d err=%v", path, sk, err)
	}
	return ins
}

const chunks = "SELECT count(*) FROM chunks"

const claudeLine1 = `{"type": "user", "uuid": "u1", "sessionId": "sess-x", "timestamp": "2026-10-01T10:00:00.000Z", "cwd": "/home/u/Work/proj", "isSidechain": false, "message": {"role": "user", "content": "hello"}}` + "\n"
const claudeLine2 = `{"type": "assistant", "uuid": "a1", "sessionId": "sess-x", "timestamp": "2026-10-01T10:00:01.000Z", "cwd": "/home/u/Work/proj", "isSidechain": false, "message": {"role": "assistant", "content": [{"type": "text", "text": "world"}]}}` + "\n"
const piHeader = `{"type": "session", "version": 3, "id": "sess-pi-x", "timestamp": "2026-10-01T10:00:00.000Z", "cwd": "/home/u/Work/proj"}` + "\n"
const piMsg1 = `{"type": "message", "id": "e1", "parentId": null, "timestamp": "2026-10-01T10:00:01.000Z", "message": {"role": "user", "content": [{"type": "text", "text": "list the files"}]}}` + "\n"
const piMsg2 = `{"type": "message", "id": "e2", "parentId": null, "timestamp": "2026-10-01T10:00:02.000Z", "message": {"role": "assistant", "content": [{"type": "text", "text": "here they are"}]}}` + "\n"

func TestUnchangedFileDoesNoWrite(t *testing.T) {
	db := testEnv(t)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	writeFile(t, path, claudeLine1)
	if ins := ingest(t, db, "claude", path); ins == 0 {
		t.Fatal("first ingest: nothing inserted")
	}
	before, n := queryInt(t, db, "SELECT total_changes()"), queryInt(t, db, chunks)
	if ins := ingest(t, db, "claude", path); ins != 0 {
		t.Fatalf("second ingest: inserted=%d, want 0", ins)
	}
	if got := queryInt(t, db, "SELECT total_changes()"); got != before {
		t.Errorf("unchanged file wrote to the database: total_changes %d -> %d", before, got)
	}
	if queryInt(t, db, chunks) != n {
		t.Error("unchanged file changed the chunk count")
	}
}

func TestAppendedLinesIngestedExactlyOnce(t *testing.T) {
	db := testEnv(t)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	writeFile(t, path, claudeLine1)
	ingest(t, db, "claude", path)
	after1 := queryInt(t, db, chunks)
	appendFile(t, path, claudeLine2)
	ingest(t, db, "claude", path)
	after2 := queryInt(t, db, chunks)
	if after2 <= after1 {
		t.Fatalf("appended line not ingested: %d -> %d chunks", after1, after2)
	}
	if ins := ingest(t, db, "claude", path); ins != 0 {
		t.Fatalf("third ingest: inserted=%d, want 0", ins)
	}
	if queryInt(t, db, chunks) != after2 {
		t.Error("appended lines ingested more than once")
	}
}

func TestTruncatedFileIsReread(t *testing.T) {
	db := testEnv(t)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	writeFile(t, path, claudeLine1+claudeLine2)
	ingest(t, db, "claude", path)
	n := queryInt(t, db, chunks)
	writeFile(t, path, claudeLine1) // truncate below the cursor offset: re-read from the start
	if ins := ingest(t, db, "claude", path); ins != 0 {
		t.Errorf("re-read inserted %d chunks; existing keys must not count as new", ins)
	}
	if queryInt(t, db, chunks) != n {
		t.Error("truncated re-read changed the chunk count")
	}
}

func TestTornLineThenCompleted(t *testing.T) {
	db := testEnv(t)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	torn := claudeLine1[:len(claudeLine1)-20] // cut inside the final line, no newline
	writeFile(t, path, torn)
	before := queryInt(t, db, "SELECT total_changes()")
	if ins := ingest(t, db, "claude", path); ins != 0 {
		t.Fatalf("torn ingest: inserted=%d, want 0", ins)
	}
	if got := queryInt(t, db, "SELECT total_changes()"); got != before {
		t.Errorf("torn line wrote to the database: total_changes %d -> %d", before, got)
	}
	appendFile(t, path, claudeLine1[len(torn):])
	if ins := ingest(t, db, "claude", path); ins == 0 {
		t.Fatal("completed ingest: nothing inserted")
	}
}

func TestPiAppendAfterHeaderKeepsSessionAndCwd(t *testing.T) {
	db := testEnv(t)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	writeFile(t, path, piHeader+piMsg1)
	ingest(t, db, "pi", path)
	appendFile(t, path, piMsg2)
	ingest(t, db, "pi", path)
	rows, err := db.Query("SELECT DISTINCT session_id, project FROM chunks")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for ; rows.Next(); n++ {
		var sid, proj string
		if err := rows.Scan(&sid, &proj); err != nil {
			t.Fatal(err)
		}
		if sid != "sess-pi-x" {
			t.Errorf("session id lost after append: %q", sid)
		}
		if proj == "" {
			t.Errorf("cwd/project lost after append: %q", proj)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("no chunks stored")
	}
}

func TestIngestAllSecondRunIsQuiet(t *testing.T) {
	claude, pi := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(claude, "s.jsonl"), claudeLine1)
	writeFile(t, filepath.Join(pi, "s.jsonl"), piHeader+piMsg1)
	t.Setenv("AGENTMEM_CLAUDE_DIR", claude)
	t.Setenv("AGENTMEM_PI_DIR", pi)
	db := testEnv(t)
	r1, err := IngestAll(db)
	if err != nil || r1.Inserted == 0 || r1.Files != 2 {
		t.Fatalf("first IngestAll: %+v err=%v", r1, err)
	}
	before := queryInt(t, db, "SELECT total_changes()")
	r2, err := IngestAll(db)
	if err != nil || r2.Inserted != 0 {
		t.Fatalf("second IngestAll: %+v err=%v", r2, err)
	}
	if got := queryInt(t, db, "SELECT total_changes()"); got != before {
		t.Errorf("second IngestAll wrote to the database: total_changes %d -> %d", before, got)
	}
}

func TestTruncatedToEmptyThenRegrown(t *testing.T) {
	db := testEnv(t)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	writeFile(t, path, claudeLine1)
	ingest(t, db, "claude", path)
	n := queryInt(t, db, chunks)
	writeFile(t, path, "")
	ingest(t, db, "claude", path)
	// The new content is longer than the old cursor offset: it must still be read from line 1.
	writeFile(t, path, claudeLine2+claudeLine2)
	ingest(t, db, "claude", path)
	if got := queryInt(t, db, chunks); got <= n {
		t.Errorf("lines after a truncate to empty were missed: %d -> %d chunks", n, got)
	}
}
