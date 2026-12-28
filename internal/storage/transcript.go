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
INSERT INTO transcript (uuid, position, session_id, time, source, kind, tool, content, is_error, agent_id)
VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, NULLIF(?, ''))`

// Session is one Claude Code session, with an empty Branch if it isn't known.
type Session struct {
	ID        string
	Project   string
	Branch    string
	StartedAt time.Time
}

// Entry is one block of a transcript record at Position, with an empty AgentID on the main thread.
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
		if _, err := insert.Exec(e.UUID, e.Position, e.SessionID, e.Time.UTC().Format(timeFormat), e.Source, e.Kind, e.Tool, e.Content, e.IsError, e.AgentID); err != nil {
			return err
		}
	}
	return nil
}
