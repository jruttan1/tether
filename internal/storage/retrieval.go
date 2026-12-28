package storage

import (
	"encoding/json"
	"time"
)

const inProject = `
session_id <> ? AND (project = ? OR substr(project, 1, length(?) + 1) = ? || '/')
AND NOT EXISTS (SELECT 1 FROM retrieval WHERE memory_id = memory.id AND retrieval.session_id = ? AND outcome = 'shown')`

const selectFiles = `
SELECT memory.id, files FROM memory JOIN sessions ON sessions.id = session_id
WHERE files <> '[]' AND ` + inProject + `
ORDER BY created_at DESC, memory.id DESC`

const searchText = `
SELECT memory.id FROM memory_text JOIN memory ON memory.id = memory_text.rowid JOIN sessions ON sessions.id = session_id
WHERE memory_text MATCH ? AND ` + inProject + `
ORDER BY bm25(memory_text) LIMIT ?`

const insertRetrieval = "INSERT INTO retrieval (memory_id, session_id, time, event, score, outcome) VALUES (?, ?, ?, ?, ?, ?)"

// Shown is the Outcome of a memory that was passed to an agent.
const Shown = "shown"

// Scope is what a session may be shown: memories from the same project that it doesn't have yet.
type Scope struct {
	Project   string
	SessionID string
}

func (c Scope) args() []any {
	return []any{c.SessionID, c.Project, c.Project, c.Project, c.SessionID}
}

// MemoryFiles is a memory's ID with the files it touched.
type MemoryFiles struct {
	ID    int64
	Files []string
}

// Retrieval is one memory that matched, with Shown or the reason it was held back as its Outcome.
type Retrieval struct {
	MemoryID int64
	Score    float64
	Outcome  string
}

// Files returns the memories in scope that touched files, newest first.
func (s *Store) Files(scope Scope) ([]MemoryFiles, error) {
	rows, err := s.db.Query(selectFiles, scope.args()...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []MemoryFiles
	for rows.Next() {
		var m MemoryFiles
		var files string
		if err := rows.Scan(&m.ID, &files); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(files), &m.Files); err != nil {
			return nil, err
		}
		all = append(all, m)
	}
	return all, rows.Err()
}

// Search returns the IDs of up to limit memories in scope that match an FTS5 query, best first.
func (s *Store) Search(scope Scope, match string, limit int) ([]int64, error) {
	rows, err := s.db.Query(searchText, append(append([]any{match}, scope.args()...), limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// StoreRetrievals records what a session was shown and what was held back at one event.
func (s *Store) StoreRetrievals(sessionID, event string, at time.Time, retrievals []Retrieval) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, r := range retrievals {
		if _, err := tx.Exec(insertRetrieval, r.MemoryID, sessionID, at.UTC().Format(timeFormat), event, r.Score, r.Outcome); err != nil {
			return err
		}
	}
	return tx.Commit()
}
