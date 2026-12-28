package episode

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jruttan1/tether/internal/storage"
)

func human(uuid, text string) storage.Entry {
	return storage.Entry{UUID: uuid, Source: "human", Kind: "text", Content: text}
}

func agent(uuid, text string) storage.Entry {
	return storage.Entry{UUID: uuid, Source: "agent", Kind: "text", Content: text}
}

func call(uuid, tool, input string) storage.Entry {
	return storage.Entry{UUID: uuid, Source: "agent", Kind: "tool_use", Tool: tool, Content: input}
}

func result(uuid, tool, text string, failed bool) storage.Entry {
	return storage.Entry{UUID: uuid, Source: "tool", Kind: "tool_result", Tool: tool, Content: text, IsError: failed}
}

func from(agentID string, e storage.Entry) storage.Entry {
	e.AgentID = agentID
	return e
}

func answer(uuid, text string) storage.Entry {
	e := human(uuid, text)
	e.Tool = "AskUserQuestion"
	return e
}

func TestSplit(t *testing.T) {
	tests := []struct {
		name    string
		entries []storage.Entry
		starts  []string
		want    []string
	}{
		{"nothing", nil, nil, nil},
		{"one episode per goal",
			[]storage.Entry{human("r1", "build the tea timer"), agent("r2", "built"), human("r3", "now sort the menu"), agent("r4", "sorted")},
			[]string{"r1", "r3"},
			[]string{"human: build the tea timer\n\nagent: built", "human: now sort the menu\n\nagent: sorted"}},
		{"short follow-ups continue",
			[]storage.Entry{human("r1", "build the tea timer"), human("r2", "yah"), human("r3", "please do it")},
			[]string{"r1"},
			[]string{"human: build the tea timer\n\nhuman: yah\n\nhuman: please do it"}},
		{"short first message is a goal",
			[]storage.Entry{human("r1", "whats next"), human("r2", "now sort the menu")},
			[]string{"r1", "r2"},
			[]string{"human: whats next", "human: now sort the menu"}},
		{"answers to the agent continue",
			[]storage.Entry{human("r1", "build the tea timer"), answer("r2", "use the loud bell please")},
			[]string{"r1"},
			[]string{"human: build the tea timer\n\nhuman: use the loud bell please"}},
		{"blocks of one message stay together",
			[]storage.Entry{human("r1", "build the tea timer"), human("r2", "now sort"), human("r2", "the whole menu")},
			[]string{"r1", "r2"},
			[]string{"human: build the tea timer", "human: now sort\n\nhuman: the whole menu"}},
		{"text before the first message joins it",
			[]storage.Entry{agent("r1", "hello"), human("r2", "build the tea timer")},
			[]string{"r1"},
			[]string{"agent: hello\n\nhuman: build the tea timer"}},
		{"subagents stay where they started",
			[]storage.Entry{human("r1", "build the tea timer"), from("a1", agent("r2", "looking")), human("r3", "now sort the menu"), from("a1", agent("r4", "found it"))},
			[]string{"r1", "r3"},
			[]string{"human: build the tea timer\n\nagent: looking\n\nagent: found it", "human: now sort the menu"}},
		{"keeps calls, command output and failures only",
			[]storage.Entry{
				human("r1", "build the tea timer"),
				{UUID: "r2", Source: "agent", Kind: "thinking", Content: "hmm"},
				call("r3", "Bash", `{"command":"brew"}`), result("r4", "Bash", "kettle is locked", false),
				result("r5", "Read", "a long file", false), result("r6", "Edit", "no match", true),
				{UUID: "r7", Source: "system", Kind: "text", Content: "reminder"},
			},
			[]string{"r1"},
			[]string{"human: build the tea timer\n\nagent ran Bash: {\"command\":\"brew\"}\n\ntool: kettle is locked\n\ntool failed: no match"}},
		{"nothing worth keeping",
			[]storage.Entry{{UUID: "r1", Source: "system", Kind: "text", Content: "reminder"}}, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var starts, contents []string
			for _, m := range Split(tt.entries) {
				starts = append(starts, m.RecordUUID)
				contents = append(contents, m.Content)
			}
			if !reflect.DeepEqual(starts, tt.starts) || !reflect.DeepEqual(contents, tt.want) {
				t.Errorf("got episodes at %q: %q, want them at %q: %q", starts, contents, tt.starts, tt.want)
			}
		})
	}
}

func TestSplitRecordsFilesAndBranch(t *testing.T) {
	first, side, last := human("r1", "build the tea timer"), from("a1", agent("r5", "hi")), agent("r6", "done")
	first.Branch, side.Branch, last.Branch = "main", "side", "timer"
	got := Split([]storage.Entry{
		first,
		call("r2", "Edit", `{"file_path":"/tea/a.go"}`), call("r3", "Edit", `{"file_path":"/tea/a.go"}`),
		call("r4", "Read", `{"file_path":"/tea/b.go"}`), last, side,
		call("r7", "NotebookEdit", `{"notebook_path":"/tea/c.ipynb"}`),
	})
	if want := []string{"/tea/a.go", "/tea/c.ipynb"}; len(got) != 1 || !reflect.DeepEqual(got[0].Files, want) || got[0].Branch != "timer" {
		t.Errorf("got %+v, want one episode on timer with files %v", got, want)
	}
}

func TestSplitKeepsEndOfLongOutput(t *testing.T) {
	got := Split([]storage.Entry{result("r1", "Bash", strings.Repeat("é", maxResultBytes)+"x FAIL", false)})
	content := got[0].Content
	if !strings.HasPrefix(content, "tool: [...]é") || !strings.HasSuffix(content, "x FAIL") || len(content) > maxResultBytes+20 {
		t.Errorf("got %d bytes: %.20q", len(content), content)
	}
}

func TestSaveAllAsSessionGrows(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "tether.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	at := time.Date(2026, 3, 4, 9, 0, 0, 0, time.UTC)
	grow := func(entries ...storage.Entry) []storage.Memory {
		t.Helper()
		for i := range entries {
			at = at.Add(time.Minute)
			entries[i].SessionID, entries[i].Time = "s1", at
		}
		if err := store.StoreTranscript([]storage.Session{{ID: "s1", Project: "/tea", StartedAt: at}}, entries); err != nil {
			t.Fatal(err)
		}
		if err := SaveAll(store); err != nil {
			t.Fatal(err)
		}
		memories, err := store.Memories()
		if err != nil {
			t.Fatal(err)
		}
		return memories
	}
	first := grow(human("r1", "build the tea timer"))
	if again := grow(); !reflect.DeepEqual(again, first) {
		t.Errorf("saving again changed %+v to %+v", first, again)
	}
	grown := grow(human("r2", "yah"), agent("r3", "built"), human("r4", "now sort the menu"))
	if len(grown) != 2 || grown[0].ID != first[0].ID || grown[0].Content != "human: build the tea timer\n\nhuman: yah\n\nagent: built" {
		t.Errorf("got %+v, want the first episode grown and one new", grown)
	}
}
