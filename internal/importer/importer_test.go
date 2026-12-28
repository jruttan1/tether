package importer

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jruttan1/tether/internal/storage"
)

type line struct {
	uuid, session, agent, branch, cwd, text string
	minute                                  int
}

func (l line) String() string {
	raw, _ := json.Marshal(map[string]any{
		"type": "user", "uuid": l.uuid, "sessionId": l.session, "agentId": l.agent, "gitBranch": l.branch, "cwd": l.cwd,
		"timestamp": time.Date(2026, 3, 4, 9, l.minute, 0, 0, time.UTC),
		"message":   map[string]any{"content": l.text},
	})
	return string(raw) + "\n"
}

type session struct{ id, branch, startedAt string }

type fixture struct {
	t            *testing.T
	folder, work string
	dbPath       string
	store        *storage.Store
	files        int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, folder: t.TempDir(), work: t.TempDir(), dbPath: filepath.Join(t.TempDir(), "tether.db")}
	store, err := storage.Open(f.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	f.store = store
	return f
}

func (f *fixture) write(name, content string) {
	f.t.Helper()
	path := filepath.Join(f.folder, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
	f.files++
	modified := time.Date(2026, 3, 5, 0, f.files, 0, 0, time.UTC)
	if err := os.Chtimes(path, modified, modified); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) importAll(want Summary) {
	f.t.Helper()
	got, err := Import(f.store, f.folder)
	if err != nil {
		f.t.Fatal(err)
	}
	if got != want {
		f.t.Errorf("got %+v, want %+v", got, want)
	}
}

func (f *fixture) checkSessions(want ...session) {
	f.t.Helper()
	db, err := sql.Open("sqlite", f.dbPath)
	if err != nil {
		f.t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT id, COALESCE(branch, ''), started_at FROM sessions ORDER BY id")
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var got []session
	for rows.Next() {
		var s session
		if err := rows.Scan(&s.id, &s.branch, &s.startedAt); err != nil {
			f.t.Fatal(err)
		}
		got = append(got, s)
	}
	if !reflect.DeepEqual(got, want) {
		f.t.Errorf("got sessions %v, want %v", got, want)
	}
}

func TestImportAgainAndGrow(t *testing.T) {
	f := newFixture(t)
	empty := `{"type":"user","uuid":"r0","sessionId":"s1","timestamp":"2026-03-04T09:00:00Z","cwd":"/x","gitBranch":"old","message":{"content":[]}}` + "\n"
	start := empty + line{"r1", "s1", "", "main", f.work, "warm the pot", 1}.String() + line{"r2", "s1", "", "teapot", f.work, "add leaves", 2}.String()
	last := line{"r3", "s1", "", "HEAD", f.work, "pour", 3}.String()
	want := session{"s1", "teapot", "2026-03-04T09:01:00.000Z"}

	f.write("s1.jsonl", start+last[:20])
	f.importAll(Summary{Sessions: 1, Entries: 2, Broken: 1})
	f.importAll(Summary{Broken: 1})
	f.checkSessions(want)

	f.write("s1.jsonl", start+last)
	f.importAll(Summary{Sessions: 1, Entries: 1})
	f.checkSessions(want)
}

func TestImportResumedCopy(t *testing.T) {
	f := newFixture(t)
	f.write("z-original.jsonl", line{"r1", "s1", "", "main", f.work, "hello", 1}.String())
	f.write("a-only-copies.jsonl", line{"r1", "s2", "", "teapot", f.work, "hello", 1}.String())
	f.write("b-resumed.jsonl", line{"r1", "s3", "", "main", f.work, "hello", 1}.String()+line{"r2", "s3", "", "kettle", f.work, "again", 5}.String())
	f.importAll(Summary{Sessions: 2, Entries: 2})
	f.checkSessions(session{"s1", "main", "2026-03-04T09:01:00.000Z"}, session{"s3", "kettle", "2026-03-04T09:05:00.000Z"})
}

func TestImportSubagents(t *testing.T) {
	f := newFixture(t)
	f.write("p/s1/subagents/agent-a1.jsonl", line{"r2", "s1", "a1", "side", f.work, "look around", 0}.String())
	f.write("p/s1.jsonl", line{"r1", "s1", "", "main", f.work, "hello", 1}.String())
	f.write("p/s2/subagents/agent-a2.jsonl", line{"r3", "s2", "a2", "side", f.work, "alone", 2}.String())
	f.importAll(Summary{Sessions: 2, Entries: 3})
	f.checkSessions(session{"s1", "main", "2026-03-04T09:00:00.000Z"}, session{"s2", "", "2026-03-04T09:02:00.000Z"})
}

func TestImportOneFileIncludesItsSubagents(t *testing.T) {
	f := newFixture(t)
	f.write("s1.jsonl", line{"r1", "s1", "", "main", f.work, "hello", 1}.String())
	f.write("s1/subagents/agent-a1.jsonl", line{"r2", "s1", "a1", "side", f.work, "look around", 2}.String())
	f.write("s2.jsonl", line{"r3", "s2", "", "main", f.work, "other", 3}.String())
	got, err := Import(f.store, filepath.Join(f.folder, "s1.jsonl"))
	if want := (Summary{Sessions: 1, Entries: 2}); err != nil || got != want {
		t.Errorf("got %+v and error %v, want %+v", got, err, want)
	}
}

func TestImportCountsIncompleteRecords(t *testing.T) {
	f := newFixture(t)
	f.write("s1.jsonl", line{"", "s1", "", "main", f.work, "no uuid", 1}.String()+
		line{"r1", "", "", "main", f.work, "no session", 1}.String()+
		`{"type":"user","uuid":"r2","sessionId":"s1","message":{"content":"no time"}}`)
	f.importAll(Summary{Incomplete: 3})
	f.checkSessions()
}

func TestImportCarriesOnAfterFailure(t *testing.T) {
	f := newFixture(t)
	locked := t.TempDir()
	if err := os.WriteFile(filepath.Join(locked, ".env"), nil, 0o000); err != nil {
		t.Fatal(err)
	}
	f.write("s1.jsonl", line{"r1", "s1", "", "main", locked, "hello", 1}.String())
	f.write("s2.jsonl", line{"r2", "s2", "", "main", "", "nowhere", 2}.String())
	f.write("s3.jsonl", line{"r3", "s3", "", "main", f.work, "hello", 3}.String())
	got, err := Import(f.store, f.folder)
	if want := (Summary{Sessions: 1, Entries: 1}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if err == nil || strings.Count(err.Error(), "could not import") != 2 {
		t.Errorf("got error %v, want two failed sessions", err)
	}
	f.checkSessions(session{"s3", "main", "2026-03-04T09:03:00.000Z"})
}

func TestImportRedactsEveryFoldersSecrets(t *testing.T) {
	f := newFixture(t)
	other := t.TempDir()
	short := strings.Join([]string{"plum", "kettle"}, "-")
	long := short + "-" + "zanzibar"
	for folder, secret := range map[string]string{f.work: short, other: long} {
		if err := os.WriteFile(filepath.Join(folder, ".env"), []byte("DB_PASSWORD="+secret+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	toolUse, _ := json.Marshal(map[string]any{
		"type": "assistant", "uuid": "r3", "sessionId": "s1", "cwd": f.work, "timestamp": "2026-03-04T09:03:00Z",
		"message": map[string]any{"content": []any{
			map[string]any{"type": "tool_use", "id": "t1", "name": "Bash", "input": map[string]string{"command": "login " + long + " " + short}},
		}},
	})
	f.write("s1.jsonl", line{"r1", "s1", "", "fix/" + long, f.work, "first " + long, 1}.String()+
		line{"r2", "s1", "", "", filepath.Join(other, short), "then " + short, 2}.String()+string(toolUse)+"\n")
	f.write("s2.jsonl", line{"r4", "s2", "", "", filepath.Join(other, long), "hello", 4}.String())
	f.importAll(Summary{Sessions: 2, Entries: 4})

	var stored []byte
	for _, suffix := range []string{"", "-wal"} {
		raw, err := os.ReadFile(f.dbPath + suffix)
		if err != nil {
			t.Fatal(err)
		}
		stored = append(stored, raw...)
	}
	for _, secret := range []string{short, "zanzibar"} {
		if bytes.Contains(stored, []byte(secret)) {
			t.Errorf("%q reached the database", secret)
		}
	}
	for _, want := range []string{"fix/[REDACTED]", "first [REDACTED]", "then [REDACTED]", `{"command":"login [REDACTED] [REDACTED]"}`} {
		if !bytes.Contains(stored, []byte(want)) {
			t.Errorf("%q is not in the database", want)
		}
	}
}

func TestImportKeepsErrorsAndAgents(t *testing.T) {
	f := newFixture(t)
	result := func(uuid, agent string, failed bool) string {
		raw, _ := json.Marshal(map[string]any{
			"type": "user", "uuid": uuid, "sessionId": "s1", "agentId": agent, "cwd": f.work, "timestamp": "2026-03-04T09:00:00Z",
			"message": map[string]any{"content": []any{map[string]any{"type": "tool_result", "tool_use_id": "t1", "is_error": failed, "content": "done"}}},
		})
		return string(raw) + "\n"
	}
	f.write("s1.jsonl", result("failed", "", true)+result("worked", "", false))
	f.write("s1/subagents/agent-a1.jsonl", result("subagent", "a1", true))
	f.importAll(Summary{Sessions: 1, Entries: 3})

	db, err := sql.Open("sqlite", f.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tests := []struct {
		uuid    string
		isError int
		agentID sql.NullString
	}{
		{"failed", 1, sql.NullString{}},
		{"worked", 0, sql.NullString{}},
		{"subagent", 1, sql.NullString{String: "a1", Valid: true}},
	}
	for _, tt := range tests {
		t.Run(tt.uuid, func(t *testing.T) {
			var isError int
			var agentID sql.NullString
			if err := db.QueryRow("SELECT is_error, agent_id FROM transcript WHERE uuid = ?", tt.uuid).Scan(&isError, &agentID); err != nil {
				t.Fatal(err)
			}
			if isError != tt.isError || agentID != tt.agentID {
				t.Errorf("got is_error %d and agent %v, want %d and %v", isError, agentID, tt.isError, tt.agentID)
			}
		})
	}
}
