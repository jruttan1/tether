package storage

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStoreTranscriptIsAllOrNothing(t *testing.T) {
	store := openWithSession(t)
	entry := Entry{UUID: "r1", SessionID: "s2", Time: time.Now()}
	if err := store.StoreTranscript([]Session{{ID: "s2", StartedAt: time.Now()}}, []Entry{entry, entry}); err == nil {
		t.Fatal("stored the same entry twice")
	}
	var sessions int
	if err := store.db.QueryRow("SELECT count(*) FROM sessions WHERE id = 's2'").Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	found, err := store.HasRecord("r1")
	if err != nil {
		t.Fatal(err)
	}
	if sessions != 0 || found {
		t.Errorf("a failed write left %d sessions, entry stored: %v", sessions, found)
	}
}

func TestOpenKeepsFilesPrivate(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "new")
	path := filepath.Join(folder, "tether.db")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	files := []string{path, path + "-wal", path + "-shm"}
	checkMode(t, folder, 0o700)
	for _, file := range files {
		checkMode(t, file, 0o600)
		if err := os.Chmod(file, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	for _, file := range files {
		checkMode(t, file, 0o600)
	}
}

func checkMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s has mode %o, want %o", filepath.Base(path), got, want)
	}
}
