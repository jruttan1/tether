package recall

import (
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/jruttan1/tether/internal/code"
	"github.com/jruttan1/tether/internal/storage"
)

const boil = "func boil() int { return 100 }"

var now = time.Date(2026, 3, 30, 9, 0, 0, 0, time.UTC)

type shelf struct {
	t        *testing.T
	store    *storage.Store
	db, root string
}

func newShelf(t *testing.T) *shelf {
	t.Helper()
	s := &shelf{t: t, db: filepath.Join(t.TempDir(), "tether.db"), root: t.TempDir()}
	store, err := storage.Open(s.db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	s.store = store
	return s
}

func (s *shelf) write(name, content string) string {
	s.t.Helper()
	path := filepath.Join(s.root, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		s.t.Fatal(err)
	}
	return path
}

func (s *shelf) add(session, project, content string, daysOld int, files []string, links ...storage.Link) {
	s.t.Helper()
	at := now.AddDate(0, 0, -daysOld)
	if err := s.store.StoreSession(session, project, "", at); err != nil {
		s.t.Fatal(err)
	}
	if err := s.store.StoreMemories(session, []storage.Memory{{RecordUUID: session, Content: content, Files: files, CreatedAt: at}}); err != nil {
		s.t.Fatal(err)
	}
	all, err := s.store.Memories()
	if err != nil {
		s.t.Fatal(err)
	}
	for _, m := range all {
		if m.SessionID == session {
			if err := s.store.StoreLinks(map[int64][]storage.Link{m.ID: links}); err != nil {
				s.t.Fatal(err)
			}
		}
	}
}

func (s *shelf) find(session, prompt string, files ...string) []string {
	s.t.Helper()
	found, err := Find(s.store, Query{Scope: storage.Scope{Project: s.root, SessionID: session}, Event: "test", Prompt: prompt, Files: files, Time: now})
	if err != nil {
		s.t.Fatal(err)
	}
	var sessions []string
	for _, m := range found {
		sessions = append(sessions, m.SessionID)
	}
	return sessions
}

func (s *shelf) outcomes() map[string]string {
	s.t.Helper()
	db, err := sql.Open("sqlite", s.db)
	if err != nil {
		s.t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT memory.session_id, outcome FROM retrieval JOIN memory ON memory.id = memory_id")
	if err != nil {
		s.t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var session, outcome string
		if err := rows.Scan(&session, &outcome); err != nil {
			s.t.Fatal(err)
		}
		got[session] = outcome
	}
	return got
}

func TestFindChecksTheCode(t *testing.T) {
	s := newShelf(t)
	path := s.write("tea.go", "package tea\n\nfunc boil() int {\n\t// hot\n\treturn 100\n}\n")
	missing := filepath.Join(s.root, "gone.go")
	link := func(file, function, source string) storage.Link {
		return storage.Link{File: file, Function: function, Fingerprint: code.Fingerprint(file, source), Code: source}
	}
	cases := []struct {
		session, want string
		links         []storage.Link
	}{
		{"same", "shown", []storage.Link{link(path, "boil", boil)}},
		{"edited", "changed", []storage.Link{link(path, "boil", "func boil() int { return 90 }")}},
		{"one of two edited", "changed", []storage.Link{link(path, "", "package tea"), link(path, "boil", boil)}},
		{"function gone", "gone", []storage.Link{link(path, "steep", boil)}},
		{"file gone", "gone", []storage.Link{link(missing, "", "")}},
		{"old code unknown", "unknown", []storage.Link{{File: path}}},
		{"never linked", "unknown", nil},
	}
	want := map[string]string{}
	for _, c := range cases {
		s.add(c.session, s.root, "human: warm the pot", 1, []string{path}, c.links...)
		want[c.session] = c.want
	}
	if got := s.find("now", "", path); !reflect.DeepEqual(got, []string{"same"}) {
		t.Errorf("showed %v, want only the unchanged one", got)
	}
	if got := s.outcomes(); !reflect.DeepEqual(got, want) {
		t.Errorf("recorded %v, want %v", got, want)
	}
	if got := s.find("now", "", path); got != nil {
		t.Errorf("showed %v to the same session again", got)
	}
}

func TestFindMatchesAndRanks(t *testing.T) {
	s := newShelf(t)
	path := s.write("tea.txt", "mint")
	link := storage.Link{File: path, Fingerprint: code.Fingerprint(path, "mint"), Code: "mint"}
	s.add("old note", s.root, "human: docker must run before kettle tests", 200, nil)
	s.add("new note", s.root+"/sub", "human: docker must run before kettle tests", 1, nil)
	s.add("linked", s.root, "human: kettle tests need docker on every single machine we have in the shop", 100, []string{path}, link)
	s.add("elsewhere", s.root+"-other", "human: docker must run before kettle tests", 1, nil)
	tests := []struct {
		name, prompt string
		want         []string
	}{
		{"words", "why do the kettle tests need docker?", []string{"linked", "new note", "old note"}},
		{"one shared word", "clean the kettle", nil},
		{"only filler", "can you please just do that now", nil},
		{"file in the prompt", "open `tea.txt:3`", []string{"linked"}},
		{"part of a file name", "open a.txt", nil},
		{"search syntax", `kettle" OR docker* NEAR(`, []string{"linked", "new note", "old note"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s.t = t
			if got := s.find(tt.name, tt.prompt); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
	if got := s.find("linked", "docker kettle tests"); !reflect.DeepEqual(got, []string{"new note", "old note"}) {
		t.Errorf("got %v, want a session never to see its own memory", got)
	}
}
