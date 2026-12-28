package link

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jruttan1/tether/internal/code"
	"github.com/jruttan1/tether/internal/redact"
	"github.com/jruttan1/tether/internal/storage"
)

const kettle = "package tea\n\nfunc boil() int { return 100 }\n\nfunc steep() int { return boil() + 1 }\n\nfunc sip() {}\n"

var start = time.Date(2026, 3, 4, 9, 0, 0, 0, time.UTC)

type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) repo {
	t.Helper()
	r := repo{t, t.TempDir()}
	r.git(0, "init", "-q", "-b", "main")
	return r
}

func (r repo) git(minute int, args ...string) {
	r.t.Helper()
	date := start.Add(time.Duration(minute) * time.Minute).Format(time.RFC3339)
	cmd := exec.Command("git", append([]string{"-C", r.dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+date, "GIT_AUTHOR_DATE="+date)
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (r repo) commit(minute int, name, content string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, name), []byte(content), 0o600); err != nil {
		r.t.Fatal(err)
	}
	r.git(minute, "add", ".")
	r.git(minute, "commit", "-q", "-m", "tea")
}

func (r repo) call(record string, minute int, name, tool string, input map[string]any) Edit {
	raw, _ := json.Marshal(input)
	return Edit{Record: record, File: filepath.Join(r.dir, name), Worked: true,
		Call: storage.Entry{Tool: tool, Content: string(raw), Branch: "main", Time: start.Add(time.Duration(minute) * time.Minute)}}
}

func (r repo) edit(record string, minute int, name, from, to string) Edit {
	return r.call(record, minute, name, "Edit", map[string]any{"old_string": from, "new_string": to})
}

func (r repo) write(record string, minute int, name, content string) Edit {
	return r.call(record, minute, name, "Write", map[string]any{"content": content})
}

func (r repo) check(links []storage.Link, want map[string]string) {
	r.t.Helper()
	got := map[string]string{}
	for _, l := range links {
		got[strings.TrimPrefix(l.File, r.dir+"/")+" "+l.Function] = l.Fingerprint
	}
	for key, source := range want {
		fingerprint := ""
		if source != "" {
			fingerprint = code.Fingerprint(strings.Fields(key)[0], source)
		}
		if actual, ok := got[key]; !ok || actual != fingerprint {
			r.t.Errorf("link %q is missing or has the wrong fingerprint", key)
		}
	}
	if len(got) != len(want) {
		r.t.Errorf("got links %v, want %v", got, want)
	}
}

func TestBuild(t *testing.T) {
	r := newRepo(t)
	r.commit(0, "kettle.go", kettle)
	r.commit(1, "menu.txt", "green\n")
	r.commit(1, "cup.go", "package tea\n\nfunc (c *Cup) fill() {}\n\nfunc wash() {}\n")
	r.commit(50, "kettle.go", strings.ReplaceAll(kettle, "100", "7"))
	r.commit(50, "menu.txt", "later\n")
	failed := r.edit("r1", 10, "menu.txt", "green", "black")
	failed.Worked = false
	tests := []struct {
		name  string
		edits []Edit
		want  map[string]string
	}{
		{"function and what it calls, as they were",
			[]Edit{r.edit("r1", 10, "kettle.go", "+ 1", "+ 2")},
			map[string]string{"kettle.go steep": "func steep() int { return boil() + 2 }", "kettle.go boil": "func boil() int { return 100 }"}},
		{"call into another file",
			[]Edit{r.edit("r1", 10, "kettle.go", "sip() {}", "sip() { wash() }")},
			map[string]string{"kettle.go sip": "func sip() { wash() }", "cup.go wash": "func wash() {}"}},
		{"no function changed",
			[]Edit{r.edit("r1", 10, "kettle.go", "package tea\n", "package tea\n\nconst hot = 1\n")},
			map[string]string{"kettle.go ": strings.Replace(kettle, "package tea\n", "package tea\n\nconst hot = 1\n", 1)}},
		{"other language",
			[]Edit{r.edit("r1", 10, "menu.txt", "green", "black")}, map[string]string{"menu.txt ": "black\n"}},
		{"failed edit",
			[]Edit{failed}, map[string]string{"menu.txt ": "green\n"}},
		{"old text isn't in git",
			[]Edit{r.edit("r1", 10, "menu.txt", "oolong", "black")}, map[string]string{"menu.txt ": ""}},
		{"stays unknown after a later edit",
			[]Edit{r.edit("r1", 10, "menu.txt", "oolong", "black"), r.edit("r1", 11, "menu.txt", "green", "white")}, map[string]string{"menu.txt ": ""}},
		{"known again once rewritten",
			[]Edit{r.edit("r1", 10, "menu.txt", "oolong", "black"), r.write("r1", 11, "menu.txt", "white\n")}, map[string]string{"menu.txt ": "white\n"}},
		{"notebook",
			[]Edit{r.call("r1", 10, "a.ipynb", "NotebookEdit", map[string]any{"new_source": "x"})}, map[string]string{"a.ipynb ": ""}},
		{"several edits at once",
			[]Edit{r.call("r1", 10, "menu.txt", "MultiEdit", map[string]any{"edits": []any{
				map[string]any{"old_string": "e", "new_string": "o", "replace_all": true}, map[string]any{"old_string": "groon", "new_string": "mint"}}})},
			map[string]string{"menu.txt ": "mint\n"}},
		{"commit made after the last edit",
			[]Edit{r.write("r0", 10, "menu.txt", "white\n"), r.edit("r1", 60, "menu.txt", "later", "sooner")}, map[string]string{"menu.txt ": "sooner\n"}},
		{"uncommitted work carries over",
			[]Edit{r.write("r0", 10, "menu.txt", "white\n"), r.edit("r1", 11, "menu.txt", "white", "red")}, map[string]string{"menu.txt ": "red\n"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo{t, r.dir}.check(Build(NewHistory(), tt.edits, redact.Redactor{})["r1"], tt.want)
		})
	}
}

func TestBuildWithoutGit(t *testing.T) {
	r := repo{t, t.TempDir()}
	gone := repo{t, filepath.Join(r.dir, "deleted")}
	r.check(Build(NewHistory(), []Edit{r.write("r1", 1, "a.txt", "mint")}, redact.Redactor{})["r1"], map[string]string{"a.txt ": "mint"})
	gone.check(Build(NewHistory(), []Edit{gone.edit("r1", 1, "a.txt", "mint", "sage")}, redact.Redactor{})["r1"], map[string]string{"a.txt ": ""})
}

func TestBuildRedactsSavedCode(t *testing.T) {
	r := newRepo(t)
	secret := "AKIA" + strings.Repeat("Q7", 8)
	r.commit(0, "keys.go", "package tea\n\nfunc key() string { x := 1; return \""+secret+"\" }\n")
	links := Build(NewHistory(), []Edit{r.edit("r1", 1, "keys.go", "x := 1", "x := 2")}, redact.Redactor{})["r1"]
	r.check(links, map[string]string{"keys.go key": "func key() string { x := 2; return \"" + secret + "\" }"})
	if slices.ContainsFunc(links, func(l storage.Link) bool { return strings.Contains(l.Code, secret) }) {
		t.Error("saved a secret from git")
	}
}
