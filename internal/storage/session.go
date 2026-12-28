package storage

import "time"

const insertSession = `
INSERT INTO sessions (id, project, branch, started_at)
VALUES (?, ?, NULLIF(?, ''), ?)
ON CONFLICT (id) DO UPDATE SET branch = COALESCE(excluded.branch, branch)`

// StoreSession stores a session, or updates its branch if it is already stored.
func (s *Store) StoreSession(id, project, branch string, startedAt time.Time) error {
	_, err := s.db.Exec(insertSession, id, project, branch, startedAt.UTC().Format(timeFormat))
	return err
}
