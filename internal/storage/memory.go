package storage

import (
	"encoding/json"
	"time"
)

const deleteOtherMemories = `
DELETE FROM memory
WHERE session_id = ? AND record_uuid NOT IN (SELECT value FROM json_each(?))`

const deleteOldLinks = `
DELETE FROM memory_link
WHERE memory_id = (SELECT id FROM memory WHERE session_id = ? AND record_uuid = ? AND content <> ?)`

const saveMemory = `
INSERT INTO memory (session_id, record_uuid, kind, content, source, branch, files, created_at)
VALUES (?, ?, NULLIF(?, ''), ?, ?, NULLIF(?, ''), ?, ?)
ON CONFLICT (session_id, record_uuid) DO UPDATE SET
	kind = excluded.kind,
	content = excluded.content,
	source = excluded.source,
	branch = excluded.branch,
	files = excluded.files`

const selectMemories = `
SELECT memory.id, session_id, project, record_uuid, COALESCE(kind, ''), content, source,
	COALESCE(memory.branch, ''), files, created_at
FROM memory JOIN sessions ON sessions.id = session_id
WHERE ? IS NULL OR memory.id IN (SELECT value FROM json_each(?))
ORDER BY created_at, memory.id`

// Memory is one stretch of a session. RecordUUID and Source are those of the record it starts at, and Kind may be empty.
type Memory struct {
	ID         int64
	SessionID  string
	Project    string
	RecordUUID string
	Kind       string
	Content    string
	Source     string
	Branch     string
	Files      []string
	CreatedAt  time.Time
}

// StoreMemories makes memories the only ones of a session. One that starts at the same record as before keeps its ID, and its links too if its content is the same.
func (s *Store) StoreMemories(sessionID string, memories []Memory) error {
	starts := make([]string, len(memories))
	for i, m := range memories {
		starts[i] = m.RecordUUID
	}
	keep, err := json.Marshal(starts)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(deleteOtherMemories, sessionID, string(keep)); err != nil {
		return err
	}
	for _, m := range memories {
		if _, err := tx.Exec(deleteOldLinks, sessionID, m.RecordUUID, m.Content); err != nil {
			return err
		}
		files, err := json.Marshal(append([]string{}, m.Files...))
		if err != nil {
			return err
		}
		createdAt := m.CreatedAt.UTC().Format(timeFormat)
		if _, err := tx.Exec(saveMemory, sessionID, m.RecordUUID, m.Kind, m.Content, m.Source, m.Branch, string(files), createdAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Memories returns every memory, oldest first.
func (s *Store) Memories() ([]Memory, error) {
	return s.memories(nil)
}

// MemoriesByID returns the memories with these IDs, oldest first.
func (s *Store) MemoriesByID(ids []int64) ([]Memory, error) {
	list, err := json.Marshal(append([]int64{}, ids...))
	if err != nil {
		return nil, err
	}
	return s.memories(string(list))
}

func (s *Store) memories(ids any) ([]Memory, error) {
	rows, err := s.db.Query(selectMemories, ids, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var memories []Memory
	for rows.Next() {
		var m Memory
		var files, createdAt string
		if err := rows.Scan(&m.ID, &m.SessionID, &m.Project, &m.RecordUUID, &m.Kind, &m.Content, &m.Source, &m.Branch, &files, &createdAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(files), &m.Files); err != nil {
			return nil, err
		}
		if m.CreatedAt, err = time.Parse(timeFormat, createdAt); err != nil {
			return nil, err
		}
		memories = append(memories, m)
	}
	return memories, rows.Err()
}
