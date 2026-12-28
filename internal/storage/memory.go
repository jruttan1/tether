package storage

import "time"

const insertMemory = `
INSERT INTO memory (session_id, record_uuid, kind, content, source, branch, created_at)
VALUES (?, ?, ?, ?, ?, NULLIF(?, ''), ?)`

// Memory is something worth remembering from a session.
type Memory struct {
	SessionID  string
	RecordUUID string
	Kind       string
	Content    string
	Source     string
	Branch     string
	CreatedAt  time.Time
}

// StoreMemory saves a memory and returns the ID SQLite gave it.
func (s *Store) StoreMemory(m Memory) (int64, error) {
	createdAt := m.CreatedAt.UTC().Format(timeFormat)
	result, err := s.db.Exec(insertMemory, m.SessionID, m.RecordUUID, m.Kind, m.Content, m.Source, m.Branch, createdAt)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}
