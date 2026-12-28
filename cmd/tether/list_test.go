package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportThenList(t *testing.T) {
	work, folder := t.TempDir(), t.TempDir()
	db := filepath.Join(folder, "tether.db")
	record := func(kind, uuid, minute, content string) string {
		return `{"type":"` + kind + `","uuid":"` + uuid + `","sessionId":"s1","cwd":"` + work + `","gitBranch":"timer","timestamp":"2026-03-04T09:` + minute + `:00Z","message":{"content":` + content + `}}` + "\n"
	}
	session := record("user", "r1", "01", `"build the \u001b[31mtea timer\nwith a bell"`) +
		record("assistant", "r2", "02", `[{"type":"tool_use","id":"t1","name":"Write","input":{"file_path":"`+work+`/timer.go"}}]`) +
		record("user", "r3", "03", `"yah"`) +
		record("user", "r4", "04", `"now sort the menu"`)
	path := filepath.Join(folder, "s1.jsonl")
	if err := os.WriteFile(path, []byte(session), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := run([]string{"import", "-db", db, path}, nil, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name    string
		args    []string
		want    []string
		without string
	}{
		{"all", nil, []string{"1  2026-03-04", "timer\n  edited timer.go\n  human: build the [31mtea timer\n", "2  2026-03-04", "  human: now sort the menu\n"}, "yah"},
		{"one", []string{"1"}, []string{"with a bell", "agent ran Write", "human: yah"}, "menu"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := run(append([]string{"list", "-db", db}, tt.args...), nil, &out); err != nil {
				t.Fatal(err)
			}
			for _, want := range tt.want {
				if !strings.Contains(out.String(), want) {
					t.Errorf("%q is not in %q", want, out.String())
				}
			}
			if strings.Contains(out.String(), tt.without) || strings.Contains(out.String(), "\x1b") || strings.Contains(out.String(), "\n3  ") {
				t.Errorf("unwanted text in %q", out.String())
			}
		})
	}
	if err := run([]string{"list", "-db", db, "9"}, nil, io.Discard); err == nil {
		t.Error("listed an episode that doesn't exist")
	}
}
