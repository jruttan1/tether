package redact

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestForProject(t *testing.T) {
	outside := t.TempDir()
	root := filepath.Join(outside, "app")
	writeFile(t, filepath.Join(outside, ".env"), "TOKEN=outsider\n")
	writeFile(t, filepath.Join(root, ".git", "HEAD"), "")
	writeFile(t, filepath.Join(root, ".env"), `
# comment
DB_PASSWORD=marmalade
export ADMIN_PASSWORD="blue \ kettle" # note
DATABASE_URL=postgres://app:teaspoon@db/x
POSTGRES_PASSWORD=postgres
NODE_ENV=development
APP_NAME=wonderland
SHORT_SECRET=abc
PIN_SECRET=904352
OTHER_TOKEN=$DB_PASSWORD
`)
	writeFile(t, filepath.Join(root, ".env.example"), "DB_PASSWORD=placeholder\n")
	writeFile(t, filepath.Join(root, "web", ".env.local"), "DB_PASSWORD=marmalade2\n")
	redactor, err := ForProject(filepath.Join(root, "web"))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct{ name, in, want string }{
		{"in a sentence", "the password is marmalade, ok", "the password is [REDACTED], ok"},
		{"longest first", "try marmalade2", "try [REDACTED]"},
		{"inside a word", "marmalades and xmarmalade", "marmalades and xmarmalade"},
		{"inside a hash", "904352 in 1a904352bc", "[REDACTED] in 1a904352bc"},
		{"after escaped newline", `a\nmarmalade`, `a\n[REDACTED]`},
		{"with spaces", `it was blue \ kettle`, `it was [REDACTED]`},
		{"from a url", "teaspoon", "[REDACTED]"},
		{"not secret", "postgres development wonderland abc", "postgres development wonderland abc"},
		{"template and outside files", "placeholder outsider", "placeholder outsider"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := redactor.Text(tt.in); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
	if got, want := string(redactor.JSON([]byte(`["blue \\ kettle"]`))), `["[REDACTED]"]`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestForProjectWithoutFolder(t *testing.T) {
	if _, err := ForProject(filepath.Join(t.TempDir(), "deleted")); err != nil {
		t.Error(err)
	}
}

func TestForProjectWithSeveralFolders(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(first, ".env"), "DB_PASSWORD=marmalade\n")
	writeFile(t, filepath.Join(second, ".env"), "DB_PASSWORD=marmalade-two\n")
	redactor, err := ForProject(first, second)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := redactor.Text("marmalade then marmalade-two"), "[REDACTED] then [REDACTED]"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
