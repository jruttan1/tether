package storage

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func TestStoreSession(t *testing.T) {
	first := time.Date(2026, 3, 4, 9, 30, 0, 0, time.FixedZone("EST", -5*60*60))
	type save struct {
		branch    string
		startedAt time.Time
	}
	tests := []struct {
		name  string
		saves []save
		want  sql.NullString
	}{
		{"new session", []save{{"main", first}}, sql.NullString{String: "main", Valid: true}},
		{"unknown branch", []save{{"", first}}, sql.NullString{}},
		{"saved again", []save{{"main", first}, {"teapot", first.Add(time.Hour)}}, sql.NullString{String: "teapot", Valid: true}},
		{"saved again with unknown branch", []save{{"main", first}, {"", first.Add(time.Hour)}}, sql.NullString{String: "main", Valid: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, err := Open(filepath.Join(t.TempDir(), "tether.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer store.db.Close()
			for _, s := range tt.saves {
				if err := store.StoreSession("s1", "/code/teashop", s.branch, s.startedAt); err != nil {
					t.Fatal(err)
				}
			}
			var project, startedAt string
			var branch sql.NullString
			row := store.db.QueryRow("SELECT project, branch, started_at FROM sessions WHERE id = ?", "s1")
			if err := row.Scan(&project, &branch, &startedAt); err != nil {
				t.Fatal(err)
			}
			if project != "/code/teashop" || branch != tt.want || startedAt != "2026-03-04T14:30:00.000Z" {
				t.Errorf("got project %q, branch %v, started at %q", project, branch, startedAt)
			}
		})
	}
}
