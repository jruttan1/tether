// Package transcript reads Claude Code session transcripts.
package transcript

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Source says who a piece of content came from.
type Source string

const (
	// Human is text the user typed or picked.
	Human Source = "human"
	// Tool is the output of a tool call.
	Tool Source = "tool"
	// System is text written by Claude Code itself.
	System Source = "system"
	// Agent is text written by the model, including prompts to subagents.
	Agent Source = "agent"
	// Unsure is text that could be from Claude Code or pasted by the user.
	Unsure Source = "unsure"
)

// Record is one user or assistant message in a transcript.
type Record struct {
	Type          string          `json:"type"`
	UUID          string          `json:"uuid"`
	SessionID     string          `json:"sessionId"`
	AgentID       string          `json:"agentId"`
	Time          time.Time       `json:"timestamp"`
	CWD           string          `json:"cwd"`
	GitBranch     string          `json:"gitBranch"`
	ToolUseResult json.RawMessage `json:"toolUseResult"`
	Blocks        []Block         `json:"-"`
}

// Block is one piece of content in a Record, labelled with its Source.
type Block struct {
	Kind    string
	Source  Source
	Text    string
	IsError bool
	Call    *ToolCall
}

// ToolCall is a tool the agent ran, with its full input.
type ToolCall struct {
	ID    string
	Name  string
	Input json.RawMessage
}

// Stats counts the lines Parse did not turn into records.
type Stats struct {
	Broken  int
	Skipped map[string]int
}

// Parse calls fn for each user and assistant message in r, in order, and stops at the first read or fn error.
func Parse(r io.Reader, fn func(Record) error) (Stats, error) {
	stats := Stats{Skipped: map[string]int{}}
	calls := map[string]*ToolCall{}
	br := bufio.NewReader(r)
	for {
		line, readErr := br.ReadBytes('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return stats, readErr
		}
		if line = bytes.TrimSpace(line); len(line) > 0 {
			var head struct{ Type string }
			if json.Unmarshal(line, &head) != nil {
				stats.Broken++
			} else if head.Type != "user" && head.Type != "assistant" && !isQueuedMessage(head.Type, line) {
				stats.Skipped[head.Type]++
			} else if rec, err := parseRecord(line, calls); err != nil {
				stats.Broken++
			} else if err := fn(rec); err != nil {
				return stats, err
			}
		}
		if readErr != nil {
			return stats, nil
		}
	}
}

func isQueuedMessage(recordType string, line []byte) bool {
	var raw struct{ Attachment struct{ Type string } }
	return recordType == "attachment" && json.Unmarshal(line, &raw) == nil && raw.Attachment.Type == "queued_command"
}

type origin struct{ Kind string }

type rawRecord struct {
	Record
	IsMeta           bool
	IsCompactSummary bool
	IsSidechain      bool
	Origin           origin
	Message          struct{ Content json.RawMessage }
	Attachment       json.RawMessage
}

type rawBlock struct {
	Type      string
	Text      string
	Thinking  string
	ID        string
	Name      string
	Input     json.RawMessage
	ToolUseID string `json:"tool_use_id"`
	Content   json.RawMessage
	IsError   bool `json:"is_error"`
}

func parseRecord(line []byte, calls map[string]*ToolCall) (Record, error) {
	var raw rawRecord
	if err := json.Unmarshal(line, &raw); err != nil {
		return Record{}, err
	}
	if raw.Type == "attachment" {
		var queued struct {
			Prompt json.RawMessage
			Origin origin
			IsMeta bool
		}
		if err := json.Unmarshal(raw.Attachment, &queued); err != nil {
			return Record{}, err
		}
		raw.Type, raw.Message.Content, raw.Origin, raw.IsMeta = "user", queued.Prompt, queued.Origin, queued.IsMeta
	}
	content, err := parseContent(raw.Message.Content)
	if err != nil {
		return Record{}, err
	}
	rec := raw.Record
	for _, rb := range content {
		b := Block{Kind: rb.Type, Text: rb.Text}
		switch rb.Type {
		case "thinking":
			b.Text = rb.Thinking
		case "tool_use":
			b.Call = &ToolCall{ID: rb.ID, Name: rb.Name, Input: rb.Input}
			calls[rb.ID] = b.Call
		case "tool_result":
			b.Call = calls[rb.ToolUseID]
			b.IsError = rb.IsError
			if b.Text, err = resultText(rb.Content); err != nil {
				return Record{}, err
			}
		}
		b.Source = sourceOf(raw, b)

		var replies []string
		if b.Kind == "tool_result" {
			if b.IsError {
				if before, reason, ok := cutRejection(b.Text); ok {
					b.Text, replies = before, []string{reason}
				}
			} else if b.Call != nil && b.Call.Name == "AskUserQuestion" {
				replies = answers(raw.ToolUseResult)
			}
		}
		rec.Blocks = append(rec.Blocks, b)
		for _, text := range replies {
			rec.Blocks = append(rec.Blocks, Block{Kind: "text", Source: Human, Text: text, Call: b.Call})
		}
	}
	return rec, nil
}

func cutRejection(text string) (before, reason string, ok bool) {
	if !strings.HasPrefix(text, "The user doesn't want to proceed with this tool use.") {
		return text, "", false
	}
	const marker = "the user said:\n"
	before, reason, ok = strings.Cut(text, marker)
	if !ok {
		return text, "", false
	}
	return before + marker, reason, true
}

func answers(raw json.RawMessage) []string {
	var result struct{ Answers map[string]json.RawMessage }
	if json.Unmarshal(raw, &result) != nil {
		return nil
	}
	var out []string
	for _, question := range slices.Sorted(maps.Keys(result.Answers)) {
		answer := result.Answers[question]
		var one string
		var many []string
		if json.Unmarshal(answer, &one) == nil {
			many = []string{one}
		} else if json.Unmarshal(answer, &many) != nil {
			continue
		}
		if text := strings.Join(many, ", "); text != "" {
			out = append(out, text)
		}
	}
	return out
}

func parseContent(raw json.RawMessage) ([]rawBlock, error) {
	if len(raw) == 0 {
		return nil, errors.New("no content")
	}
	if raw[0] == '"' {
		var s string
		err := json.Unmarshal(raw, &s)
		return []rawBlock{{Type: "text", Text: s}}, err
	}
	var blocks []rawBlock
	err := json.Unmarshal(raw, &blocks)
	return blocks, err
}

func resultText(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}
	parts, err := parseContent(raw)
	var texts []string
	for _, p := range parts {
		if p.Type == "text" {
			texts = append(texts, p.Text)
		}
	}
	return strings.Join(texts, "\n"), err
}

var leadingTag = regexp.MustCompile(`^\s*<[a-zA-Z!?/]`)

func sourceOf(raw rawRecord, b Block) Source {
	switch {
	case raw.Type == "assistant":
		return Agent
	case b.Kind == "tool_result":
		return Tool
	case raw.Origin.Kind == "peer":
		return Agent
	case raw.IsMeta || raw.IsCompactSummary:
		return System
	case raw.IsSidechain:
		return Agent
	case raw.Origin.Kind == "task-notification" || raw.Origin.Kind == "plugin":
		return System
	case leadingTag.MatchString(b.Text):
		return Unsure
	case strings.HasPrefix(b.Text, "[Request interrupted by user"):
		return System
	default:
		return Human
	}
}
