package transcript

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func parseAll(t *testing.T, in string) ([]Record, Stats) {
	t.Helper()
	var recs []Record
	stats, err := Parse(strings.NewReader(in), func(r Record) error {
		recs = append(recs, r)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return recs, stats
}

func TestSource(t *testing.T) {
	const bash = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"b","name":"Bash","input":{}}]}}` + "\n"
	tests := []struct {
		name, line string
		want       Source
	}{
		{"string", `{"type":"user","message":{"content":"fix the bug"}}`, Human},
		{"text block", `{"type":"user","message":{"content":[{"type":"text","text":"a < b"}]}}`, Human},
		{"image", `{"type":"user","message":{"content":[{"type":"image","source":{}}]}}`, Human},
		{"leading tag", `{"type":"user","message":{"content":"<command-name>/clear</command-name>"}}`, Unsure},
		{"meta", `{"type":"user","isMeta":true,"message":{"content":"<x>hi"}}`, System},
		{"compact summary", `{"type":"user","isCompactSummary":true,"message":{"content":"summary"}}`, System},
		{"interrupt", `{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}`, System},
		{"subagent prompt", `{"type":"user","isSidechain":true,"agentId":"a1","message":{"content":"look around"}}`, Agent},
		{"tool result", `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"b","content":"ok"}]}}`, Tool},
		{"subagent tool result", `{"type":"user","isSidechain":true,"message":{"content":[{"type":"tool_result","tool_use_id":"b","content":"ok"}]}}`, Tool},
		{"result without a call", `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"?","content":"ok"}]}}`, Tool},
		{"task notification", `{"type":"user","origin":{"kind":"task-notification"},"message":{"content":"<task-notification>done"}}`, System},
		{"plugin", `{"type":"user","origin":{"kind":"plugin"},"message":{"content":"plugin text"}}`, System},
		{"queued human", `{"type":"attachment","attachment":{"type":"queued_command","prompt":"use make","origin":{"kind":"human"}}}`, Human},
		{"queued blocks", `{"type":"attachment","attachment":{"type":"queued_command","prompt":[{"type":"text","text":"use make"}],"origin":{"kind":"human"}}}`, Human},
		{"queued paste", `{"type":"attachment","attachment":{"type":"queued_command","prompt":"<div>","origin":{"kind":"human"}}}`, Unsure},
		{"queued notification", `{"type":"attachment","attachment":{"type":"queued_command","prompt":"<x>done","origin":{"kind":"task-notification"}}}`, System},
		{"queued peer", `{"type":"attachment","attachment":{"type":"queued_command","prompt":"<x>hi","isMeta":true,"origin":{"kind":"peer"}}}`, Agent},
		{"human paste", `{"type":"user","origin":{"kind":"human"},"message":{"content":"<div>why is this broken"}}`, Unsure},
		{"doctype", `{"type":"user","message":{"content":"<!DOCTYPE html>"}}`, Unsure},
		{"xml", `{"type":"user","message":{"content":"<?xml version='1.0'?>"}}`, Unsure},
		{"namespaced tag", `{"type":"user","message":{"content":"<soap:Envelope>"}}`, Unsure},
		{"heart", `{"type":"user","message":{"content":"<3 nice"}}`, Human},
		{"assistant", `{"type":"assistant","message":{"content":[{"type":"text","text":"<b>done</b>"}]}}`, Agent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recs, _ := parseAll(t, bash+tt.line)
			if len(recs) != 2 || len(recs[1].Blocks) != 1 || recs[1].Type == "attachment" {
				t.Fatalf("got %+v", recs)
			}
			if got := recs[1].Blocks[0].Source; got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestToolCallPairing(t *testing.T) {
	recs, _ := parseAll(t, `
{"type":"assistant","sessionId":"s1","agentId":"a1","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"go test ./... && echo ok"}}]}}
{"type":"user","uuid":"u2","timestamp":"2026-01-02T03:04:05Z","cwd":"/work","gitBranch":"fix","toolUseResult":{"stdout":"FAIL"},"sessionId":"s1","agentId":"a1","message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":[{"type":"text","text":"FAIL"},{"type":"image"},{"type":"text","text":"exit 1"}]}]}}`)
	call, result := recs[0].Blocks[0], recs[1].Blocks[0]
	if result.Call == nil || result.Call != call.Call {
		t.Fatal("result is not linked to its call")
	}
	if got := string(result.Call.Input); got != `{"command":"go test ./... && echo ok"}` {
		t.Errorf("input = %s", got)
	}
	if result.Call.Name != "Bash" || !result.IsError || result.Text != "FAIL\nexit 1" {
		t.Errorf("got %+v", result)
	}
	got := recs[1]
	got.Blocks = nil
	want := Record{Type: "user", UUID: "u2", SessionID: "s1", AgentID: "a1", Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), CWD: "/work", GitBranch: "fix", ToolUseResult: []byte(`{"stdout":"FAIL"}`)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestHumanRepliesInToolResults(t *testing.T) {
	const calls = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"q","name":"AskUserQuestion","input":{}},{"type":"tool_use","id":"b","name":"Bash","input":{}}]}}` + "\n"
	const rejected = "The user doesn't want to proceed with this tool use. To tell you how to proceed, the user said:\n"
	tests := []struct {
		name, line string
		toolText   string
		human      []string
	}{
		{"answers",
			`{"type":"user","toolUseResult":{"answers":{"Which?":["a","b"],"Drop it?":"No"}},"message":{"content":[{"type":"tool_result","tool_use_id":"q","content":"Drop it?=No Which?=a, b"}]}}`,
			"Drop it?=No Which?=a, b", []string{"No", "a, b"}},
		{"answers missing",
			`{"type":"user","toolUseResult":"odd","message":{"content":[{"type":"tool_result","tool_use_id":"q","content":"Drop it?=No"}]}}`,
			"Drop it?=No", nil},
		{"failed question",
			`{"type":"user","toolUseResult":"Error","message":{"content":[{"type":"tool_result","tool_use_id":"q","is_error":true,"content":"bad input"}]}}`,
			"bad input", nil},
		{"rejected with a reason",
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"b","is_error":true,"content":"The user doesn't want to proceed with this tool use. To tell you how to proceed, the user said:\nuse make\nnot npm"}]}}`,
			rejected, []string{"use make\nnot npm"}},
		{"rejected without a reason",
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"b","is_error":true,"content":"The user doesn't want to proceed with this tool use. STOP"}]}}`,
			"The user doesn't want to proceed with this tool use. STOP", nil},
		{"command output that looks like a reason",
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"b","is_error":true,"content":"log: the user said:\nhi"}]}}`,
			"log: the user said:\nhi", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recs, _ := parseAll(t, calls+tt.line)
			blocks := recs[1].Blocks
			if blocks[0].Source != Tool || blocks[0].Text != tt.toolText {
				t.Errorf("tool block = %+v", blocks[0])
			}
			var human []string
			for _, b := range blocks[1:] {
				if b.Source != Human || b.Call != blocks[0].Call {
					t.Errorf("reply block = %+v", b)
				}
				human = append(human, b.Text)
			}
			if !reflect.DeepEqual(human, tt.human) {
				t.Errorf("human = %q, want %q", human, tt.human)
			}
		})
	}
}

func TestSkipsAndLongLines(t *testing.T) {
	long := strings.Repeat("x", 5<<20)
	recs, stats := parseAll(t, strings.Join([]string{
		`{"type":"user","message":{"content":"first"}}`,
		`{not json`,
		`{"type":"user","message":{"content":42}}`,
		`{"type":"user"}`,
		``,
		`{"type":"mode"}`,
		`{"type":"brand-new-type","message":"any shape"}`,
		`{"type":"attachment","attachment":{"type":"skill_listing"}}`,
		`{"type":"attachment","attachment":"any shape"}`,
		`{"type":"attachment","attachment":{"type":"queued_command","prompt":42}}`,
		`{"type":"user","message":{"content":"` + long + `"}}`,
		`{"type":"user","message":{"cont`,
	}, "\n"))
	if len(recs) != 2 || recs[0].Blocks[0].Text != "first" || recs[1].Blocks[0].Text != long {
		t.Errorf("got %d records", len(recs))
	}
	want := Stats{Broken: 5, Skipped: map[string]int{"mode": 1, "brand-new-type": 1, "attachment": 2}}
	if !reflect.DeepEqual(stats, want) {
		t.Errorf("stats = %+v, want %+v", stats, want)
	}
}

func TestStopsOnCallbackError(t *testing.T) {
	stop := errors.New("stop")
	n := 0
	line := `{"type":"user","message":{"content":"hi"}}` + "\n"
	_, err := Parse(strings.NewReader(line+line), func(Record) error { n++; return stop })
	if err != stop || n != 1 {
		t.Errorf("err = %v after %d records", err, n)
	}
}

func FuzzParse(f *testing.F) {
	f.Add(`{"type":"user","message":{"content":"hi"}}`)
	f.Add(`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"hm"},{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}]}}
{"type":"user","timestamp":"2026-01-02T03:04:05Z","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"text","text":"a"}]}]}}`)
	f.Add(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"q","name":"AskUserQuestion","input":{}}]}}
{"type":"user","toolUseResult":{"answers":{"Which?":["a","b"],"Drop it?":"No"}},"message":{"content":[{"type":"tool_result","tool_use_id":"q","content":"x"}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"q","is_error":true,"content":"The user doesn't want to proceed with this tool use. the user said:\nno"}]}}`)
	f.Add(`{"type":"attachment","attachment":{"type":"queued_command","prompt":"hi","origin":{"kind":"human"}}}`)
	f.Add("{\"type\":\"mode\"}\n{broken")
	f.Fuzz(func(t *testing.T, in string) {
		lines := 0
		for _, l := range strings.Split(in, "\n") {
			if strings.TrimSpace(l) != "" {
				lines++
			}
		}
		recs, stats := parseAll(t, in)
		got := len(recs) + stats.Broken
		for _, n := range stats.Skipped {
			got += n
		}
		if got != lines {
			t.Errorf("counted %d lines, want %d", got, lines)
		}
	})
}
