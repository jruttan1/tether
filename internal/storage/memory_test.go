package storage

import (
	"path/filepath"
	"reflect"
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

func TestStoreMemories(t *testing.T) {
	store := openWithSession(t)
	createdAt := time.Date(2026, 3, 4, 9, 30, 0, 0, time.FixedZone("EST", -5*60*60))
	memory := func(id int64, record, content, branch string, files ...string) Memory {
		return Memory{ID: id, SessionID: "s1", Project: "/code/teashop", RecordUUID: record, Content: content,
			Source: "human", Branch: branch, Files: append([]string{}, files...), CreatedAt: createdAt.UTC()}
	}
	steps := []struct {
		name string
		save []Memory
		want []Memory
	}{
		{"new", []Memory{memory(0, "r1", "oolong", ""), memory(0, "r2", "green", "main", "a.go")},
			[]Memory{memory(1, "r1", "oolong", ""), memory(2, "r2", "green", "main", "a.go")}},
		{"grown", []Memory{memory(0, "r1", "oolong", ""), memory(0, "r2", "it's \"green\"; hot", "teapot", "a.go", "b.go")},
			[]Memory{memory(1, "r1", "oolong", ""), memory(2, "r2", "it's \"green\"; hot", "teapot", "a.go", "b.go")}},
		{"one gone", []Memory{memory(0, "r2", "green", "main")}, []Memory{memory(2, "r2", "green", "main")}},
		{"all gone", nil, nil},
	}
	for _, step := range steps {
		if err := store.StoreMemories("s1", step.save); err != nil {
			t.Fatal(err)
		}
		got, err := store.Memories()
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, step.want) {
			t.Errorf("%s: got %+v, want %+v", step.name, got, step.want)
		}
	}
}

func TestStoreMemoriesLeavesOtherSessions(t *testing.T) {
	store := openWithSession(t)
	if err := store.StoreSession("s2", "/code/teashop", "main", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"s1", "s2"} {
		if err := store.StoreMemories(id, []Memory{{RecordUUID: "r1"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.StoreMemories("s1", nil); err != nil {
		t.Fatal(err)
	}
	got, err := store.Memories()
	if err != nil || len(got) != 1 || got[0].SessionID != "s2" {
		t.Errorf("got %+v and error %v, want only the memory of s2", got, err)
	}
}

func TestStoreMemoriesNeedsSession(t *testing.T) {
	store := openWithSession(t)
	if err := store.StoreMemories("missing", []Memory{{RecordUUID: "r1"}}); err == nil {
		t.Error("stored a memory for a session that doesn't exist")
	}
}

func TestDeletingSessionDeletesMemories(t *testing.T) {
	store := openWithSession(t)
	if err := store.StoreMemories("s1", []Memory{{RecordUUID: "r1"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec("INSERT INTO memory_link (memory_id, file, fingerprint, code) VALUES (1, 'tea.go', 'f1', 'x')"); err != nil {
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

func TestLinksLastAsLongAsTheContent(t *testing.T) {
	store := openWithSession(t)
	steps := []struct {
		name, content string
		link          bool
		want          int
	}{
		{"new", "oolong", true, 1},
		{"same content", "oolong", false, 1},
		{"new content", "green", false, 0},
	}
	for _, step := range steps {
		if err := store.StoreMemories("s1", []Memory{{RecordUUID: "r1", Content: step.content, Files: []string{"/a.go"}}}); err != nil {
			t.Fatal(err)
		}
		unlinked, err := store.Unlinked("s1")
		if err != nil {
			t.Fatal(err)
		}
		if step.link {
			if err := store.StoreLinks(map[int64][]Link{unlinked["r1"]: {{File: "/a.go", Fingerprint: "f1"}}}); err != nil {
				t.Fatal(err)
			}
		}
		links, err := store.Links([]int64{1})
		if err != nil || len(links[1]) != step.want {
			t.Errorf("%s: got links %v and error %v, want %d", step.name, links, err, step.want)
		}
	}
}

func TestSearchFollowsContent(t *testing.T) {
	store := openWithSession(t)
	scope := Scope{Project: "/code/teashop", SessionID: "other"}
	steps := []struct {
		save          []Memory
		green, oolong int
	}{
		{[]Memory{{RecordUUID: "r1", Content: "oolong"}}, 0, 1},
		{[]Memory{{RecordUUID: "r1", Content: "green"}}, 1, 0},
		{nil, 0, 0},
	}
	for i, step := range steps {
		if err := store.StoreMemories("s1", step.save); err != nil {
			t.Fatal(err)
		}
		for word, want := range map[string]int{"green": step.green, "oolong": step.oolong} {
			if got, err := store.Search(scope, word, 5); err != nil || len(got) != want {
				t.Errorf("step %d: %s found %v with error %v, want %d", i, word, got, err, want)
			}
		}
	}
	if _, err := store.db.Exec("INSERT INTO memory_text (memory_text) VALUES ('integrity-check')"); err != nil {
		t.Error(err)
	}
}
