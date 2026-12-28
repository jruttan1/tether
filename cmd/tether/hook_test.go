package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestImportThenHook(t *testing.T) {
	repo, folder := t.TempDir(), t.TempDir()
	db, file := filepath.Join(folder, "tether.db"), filepath.Join(repo, "tea.go")
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(date string) {
		t.Helper()
		for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "tea"}} {
			cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
			cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+date)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		}
	}
	hook := func(event map[string]string) string {
		t.Helper()
		event["cwd"] = repo
		raw, _ := json.Marshal(event)
		var out bytes.Buffer
		if err := run([]string{"hook", "-db", db}, bytes.NewReader(raw), &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	const before, after = "package tea\n\nfunc steep() int { return 3 }\n", "package tea\n\nfunc steep() int { return 4 }\n"
	write(file, before)
	commit("2026-03-04T08:00:00Z")

	line := func(kind, uuid, minute string, content any) string {
		raw, _ := json.Marshal(map[string]any{"type": kind, "uuid": uuid, "sessionId": "s1", "cwd": repo, "gitBranch": "main",
			"timestamp": "2026-03-04T09:" + minute + ":00Z", "message": map[string]any{"content": content}})
		return string(raw) + "\n"
	}
	block := func(b map[string]any) []any { return []any{b} }
	path := filepath.Join(folder, "s1.jsonl")
	write(path, line("user", "r1", "01", "steep oolong leaves longer")+
		line("assistant", "r2", "02", block(map[string]any{"type": "tool_use", "id": "t1", "name": "Edit",
			"input": map[string]any{"file_path": file, "old_string": "return 3", "new_string": "return 4"}}))+
		line("user", "r3", "03", block(map[string]any{"type": "tool_result", "tool_use_id": "t1", "content": "ok"}))+
		line("assistant", "r4", "04", block(map[string]any{"type": "text", "text": strings.Repeat("é", 20000)})))
	if err := run([]string{"import", "-db", db, path}, nil, io.Discard); err != nil {
		t.Fatal(err)
	}

	prompt := func(session string) map[string]string {
		return map[string]string{"hook_event_name": "UserPromptSubmit", "session_id": session, "prompt": "should oolong steep less"}
	}
	if got := hook(prompt("a")); got != "" {
		t.Errorf("showed a memory of code that isn't on disk: %q", got)
	}
	write(file, after)
	for _, event := range []map[string]string{prompt("b"), {"hook_event_name": "SessionStart", "session_id": "c", "source": "startup"}} {
		got := hook(event)
		if !strings.Contains(got, "steep oolong leaves longer") || !strings.Contains(got, "hasn't changed") || utf8.RuneCountInString(got) > 3300 {
			t.Errorf("%s printed %d characters: %.300q", event["hook_event_name"], utf8.RuneCountInString(got), got)
		}
	}
	write(file, strings.Replace(after, "4", "5", 1))
	if got := hook(prompt("d")); got != "" {
		t.Errorf("showed a memory after its code changed: %q", got)
	}
}
