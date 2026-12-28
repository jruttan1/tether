package storage

import (
	"database/sql"
	"time"
)

const importSession = `
INSERT INTO sessions (id, project, branch, started_at)
VALUES (?, ?, NULLIF(?, ''), ?)
ON CONFLICT (id) DO UPDATE SET
	branch = COALESCE(excluded.branch, branch),
	started_at = MIN(started_at, excluded.started_at)`

const insertEntry = `
INSERT INTO transcript (uuid, position, session_id, time, source, kind, tool, content, is_error, agent_id, branch, call_id)
VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''))`

const selectTranscript = `
SELECT uuid, position, session_id, time, source, kind, COALESCE(tool, ''), content, is_error,
	COALESCE(agent_id, ''), COALESCE(branch, ''), COALESCE(call_id, '')
FROM transcript WHERE session_id = ?
ORDER BY time, rowid`

// Session is one Claude Code session, with an empty Branch if it isn't known.
type Session struct {
	ID        string
	Project   string
	Branch    string
	StartedAt time.Time
}

// Entry is one block of a transcript record at Position, with an empty AgentID on the main thread and an empty Branch if it isn't known. A tool call and its result share a CallID.
type Entry struct {
	UUID      string
	Position  int
	SessionID string
	Time      time.Time
	Source    string
	Kind      string
	Tool      string
	Content   string
	IsError   bool
	AgentID   string
	Branch    string
	CallID    string
}

// HasRecord reports whether any entry of the record with this uuid is stored.
func (s *Store) HasRecord(uuid string) (bool, error) {
	var found bool
	err := s.db.QueryRow("SELECT EXISTS (SELECT 1 FROM transcript WHERE uuid = ?)", uuid).Scan(&found)
	return found, err
}

// StoreTranscript saves sessions and their new entries together, or nothing if any of them fails.
func (s *Store) StoreTranscript(sessions []Session, entries []Entry) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, session := range sessions {
		startedAt := session.StartedAt.UTC().Format(timeFormat)
		if _, err := tx.Exec(importSession, session.ID, session.Project, session.Branch, startedAt); err != nil {
			return err
		}
	}
	if err := insertEntries(tx, entries); err != nil {
		return err
	}
	return tx.Commit()
}

func insertEntries(tx *sql.Tx, entries []Entry) error {
	insert, err := tx.Prepare(insertEntry)
	if err != nil {
		return err
	}
	defer insert.Close()
	for _, e := range entries {
		if _, err := insert.Exec(e.UUID, e.Position, e.SessionID, e.Time.UTC().Format(timeFormat), e.Source, e.Kind, e.Tool, e.Content, e.IsError, e.AgentID, e.Branch, e.CallID); err != nil {
			return err
		}
	}
	return nil
}

// SessionIDs returns the ID of every session.
func (s *Store) SessionIDs() ([]string, error) {
	rows, err := s.db.Query("SELECT id FROM sessions ORDER BY started_at, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// Transcript returns a session's entries in the order they happened, subagents included.
func (s *Store) Transcript(sessionID string) ([]Entry, error) {
	rows, err := s.db.Query(selectTranscript, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []Entry
	for rows.Next() {
		var e Entry
		var at string
		if err := rows.Scan(&e.UUID, &e.Position, &e.SessionID, &at, &e.Source, &e.Kind, &e.Tool, &e.Content, &e.IsError, &e.AgentID, &e.Branch, &e.CallID); err != nil {
			return nil, err
		}
		if e.Time, err = time.Parse(timeFormat, at); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}
