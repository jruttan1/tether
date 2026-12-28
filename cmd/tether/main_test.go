package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestRunRejectsBadArguments(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	tests := []struct {
		name string
		args []string
	}{
		{"no command", nil},
		{"unknown command", []string{"brew"}},
		{"flag after path", []string{"import", home, "-db", filepath.Join(home, "other.db")}},
		{"hook with an argument", []string{"hook", "tea"}},
		{"list with a word", []string{"list", "tea"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := run(tt.args, nil, io.Discard); err == nil || err.Error() != usage {
				t.Errorf("got error %v, want usage", err)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(home, ".tether")); !os.IsNotExist(err) {
		t.Error("created a database for a bad command")
	}
}
