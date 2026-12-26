package store

import (
	"database/sql"

	"agentmem/internal/model"
)

// Upsert inserts or updates chunks in one transaction, keyed on (session_id, source_ref,
// window_idx). It returns the number of newly inserted rows; updated rows are not counted.
// It decides per chunk with an indexed existence check inside the transaction, never a
// table scan. An empty slice is a no-op.
func Upsert(db *sql.DB, cs []model.Chunk) (int, error) {
	if len(cs) == 0 {
		return 0, nil
	}
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var inserted int
	for _, c := range cs {
		var one int
		err := tx.QueryRow(`SELECT 1 FROM chunks WHERE session_id=? AND source_ref=? AND window_idx=? LIMIT 1`,
			c.SessionID, c.SourceRef, c.WindowIdx).Scan(&one)
		isNew := err == sql.ErrNoRows
		if err != nil && !isNew {
			return 0, err
		}
		isErr := 0
		if c.IsError {
			isErr = 1
		}
		_, err = tx.Exec(`INSERT INTO chunks(session_id,source_store,agent,project,source_path,source_ref,seq,window_idx,ts,role,text,content_hash,is_error,tool_id,tool_name)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(session_id,source_ref,window_idx) DO UPDATE SET
 text=excluded.text, content_hash=excluded.content_hash, ts=excluded.ts, seq=excluded.seq, project=excluded.project`,
			c.SessionID, c.SourceStore, c.Agent, c.Project, c.SourcePath, c.SourceRef, c.Seq, c.WindowIdx,
			c.TS, c.Role, c.Text, c.ContentHash, isErr, c.ToolID, c.ToolName)
		if err != nil {
			return 0, err
		}
		if isNew {
			inserted++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return inserted, nil
}
