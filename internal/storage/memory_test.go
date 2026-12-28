package storage

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func openWithSession(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "tether.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.db.Close() })
	if err := store.StoreSession("s1", "/code/teashop", "main", time.Now()); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestStoreMemory(t *testing.T) {
	store := openWithSession(t)
	createdAt := time.Date(2026, 3, 4, 9, 30, 0, 0, time.FixedZone("EST", -5*60*60))
	tests := []struct {
		name   string
		id     int64
		branch string
		want   sql.NullString
	}{
		{"on a branch", 1, "teapot", sql.NullString{String: "teapot", Valid: true}},
		{"unknown branch", 2, "", sql.NullString{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := Memory{"s1", "r1", "decision", "it's oolong; not \"green\"", "human", tt.branch, createdAt}
			id, err := store.StoreMemory(in)
			if err != nil {
				t.Fatal(err)
			}
			if id != tt.id {
				t.Errorf("got ID %d, want %d", id, tt.id)
			}
			var got Memory
			var branch, retiredAt sql.NullString
			var savedAt string
			row := store.db.QueryRow(`SELECT session_id, record_uuid, kind, content, source, branch, created_at, retired_at
				FROM memory WHERE id = ?`, id)
			if err := row.Scan(&got.SessionID, &got.RecordUUID, &got.Kind, &got.Content, &got.Source, &branch, &savedAt, &retiredAt); err != nil {
				t.Fatal(err)
			}
			got.Branch, got.CreatedAt = in.Branch, in.CreatedAt
			if got != in {
				t.Errorf("got %+v, want %+v", got, in)
			}
			if branch != tt.want || retiredAt.Valid || savedAt != "2026-03-04T14:30:00.000Z" {
				t.Errorf("got branch %v, retired at %v, created at %q", branch, retiredAt, savedAt)
			}
		})
	}
}

func TestStoreMemoryNeedsSession(t *testing.T) {
	store := openWithSession(t)
	if _, err := store.StoreMemory(Memory{SessionID: "missing"}); err == nil {
		t.Error("stored a memory for a session that doesn't exist")
	}
}

func TestDeletingSessionDeletesMemories(t *testing.T) {
	store := openWithSession(t)
	id, err := store.StoreMemory(Memory{SessionID: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec("INSERT INTO memory_link (memory_id, file, fingerprint, code) VALUES (?, 'tea.go', 'f1', 'x')", id); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec("DELETE FROM sessions WHERE id = 's1'"); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"memory", "memory_link"} {
		var count int
		if err := store.db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Errorf("%d rows left in %s", count, table)
		}
	}
}
