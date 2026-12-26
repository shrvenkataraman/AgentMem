package store

import (
	"testing"

	"agentmem/internal/model"
)

func chunk(sid, ref string) model.Chunk {
	return model.Chunk{
		Message: model.Message{
			Agent: "claude", SourceStore: "claude", SessionID: sid, SourcePath: "/p/s.jsonl",
			SourceRef: ref, Seq: 1, TS: 1, Role: "user", Text: "t " + ref, Project: "proj",
		},
		WindowIdx:   0,
		ContentHash: "h" + ref,
	}
}

func TestUpsertCounts(t *testing.T) {
	db, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if n, err := Upsert(db, nil); err != nil || n != 0 {
		t.Fatalf("empty upsert: n=%d err=%v", n, err)
	}
	c1, c2 := chunk("s1", "1#0"), chunk("s1", "2#0")
	// New chunks plus a duplicate of c1 inside one batch: only the two new keys count.
	if n, err := Upsert(db, []model.Chunk{c1, c2, c1}); err != nil || n != 2 {
		t.Fatalf("first upsert: n=%d err=%v", n, err)
	}
	if n, err := Upsert(db, []model.Chunk{c1, c1, c2}); err != nil || n != 0 {
		t.Fatalf("second upsert: n=%d err=%v", n, err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM chunks").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Errorf("chunk count = %d, want 2", count)
	}
}
