// Package episode splits saved sessions into stretches of work on one goal.
package episode

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jruttan1/tether/internal/link"
	"github.com/jruttan1/tether/internal/redact"
	"github.com/jruttan1/tether/internal/storage"
	"github.com/jruttan1/tether/internal/transcript"
)

// A message with fewer words than this continues the current episode.
const minGoalWords = 4

// Longer tool results keep only their end, where failures usually show.
const maxResultBytes = 1000

type builder struct {
	memory storage.Memory
	goal   string
	parts  []string
}

// SaveAll splits every stored session again, so a changed rule applies to old sessions too.
func SaveAll(store *storage.Store) error {
	ids, err := store.SessionIDs()
	if err != nil {
		return err
	}
	history := link.NewHistory()
	var failures []error
	for _, id := range ids {
		if err := save(store, history, id); err != nil {
			failures = append(failures, fmt.Errorf("could not split session %s: %w", id, err))
		}
	}
	return errors.Join(failures...)
}

func save(store *storage.Store, history *link.History, sessionID string) error {
	entries, err := store.Transcript(sessionID)
	if err != nil {
		return err
	}
	episodes, owners := split(entries)
	if err := store.StoreMemories(sessionID, finish(episodes)); err != nil {
		return err
	}
	unlinked, err := store.Unlinked(sessionID)
	if err != nil || len(unlinked) == 0 {
		return err
	}
	changes := edits(entries, owners)
	redactor, err := redact.ForProject(folders(changes)...)
	if err != nil {
		return err
	}
	links := map[int64][]storage.Link{}
	for record, found := range link.Build(history, changes, redactor) {
		if id, ok := unlinked[record]; ok {
			links[id] = found
		}
	}
	return store.StoreLinks(links)
}

func edits(entries []storage.Entry, owners []*builder) []link.Edit {
	worked := map[string]bool{}
	for _, e := range entries {
		if e.Kind == "tool_result" && !e.IsError {
			worked[e.CallID] = true
		}
	}
	var found []link.Edit
	for i, e := range entries {
		if file := editedFile(e); file != "" {
			found = append(found, link.Edit{Record: owners[i].memory.RecordUUID, File: file, Call: e, Worked: worked[e.CallID]})
		}
	}
	return found
}

func folders(changes []link.Edit) []string {
	var dirs []string
	for _, edit := range changes {
		if dir := filepath.Dir(edit.File); !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// Split turns one session's entries, in order, into one memory per episode.
func Split(entries []storage.Entry) []storage.Memory {
	episodes, _ := split(entries)
	return finish(episodes)
}

func split(entries []storage.Entry) (episodes, owners []*builder) {
	words := promptWords(entries)
	var current *builder
	subagents := map[string]*builder{}
	for _, e := range entries {
		if current == nil || startsNew(e, current.goal, words[e.UUID]) {
			current = start(e)
			episodes = append(episodes, current)
		}
		if current.goal == "" && isPrompt(e) {
			current.goal = e.UUID
		}
		owner := current
		if e.AgentID != "" {
			owner = cmp.Or(subagents[e.AgentID], current)
			subagents[e.AgentID] = owner
		}
		owner.add(e)
		owners = append(owners, owner)
	}
	return episodes, owners
}

func promptWords(entries []storage.Entry) map[string]int {
	words := map[string]int{}
	for _, e := range entries {
		if isPrompt(e) {
			words[e.UUID] += len(strings.Fields(e.Content))
		}
	}
	return words
}

func isPrompt(e storage.Entry) bool {
	return e.Source == string(transcript.Human) && e.Tool == "" && e.AgentID == ""
}

func startsNew(e storage.Entry, goal string, words int) bool {
	return isPrompt(e) && goal != "" && goal != e.UUID && words >= minGoalWords
}

func start(e storage.Entry) *builder {
	return &builder{memory: storage.Memory{
		SessionID:  e.SessionID,
		RecordUUID: e.UUID,
		Source:     e.Source,
		CreatedAt:  e.Time,
	}}
}

func (b *builder) add(e storage.Entry) {
	if e.AgentID == "" && e.Branch != "" {
		b.memory.Branch = e.Branch
	}
	if text := excerpt(e); text != "" {
		b.parts = append(b.parts, text)
	}
	if file := editedFile(e); file != "" && !slices.Contains(b.memory.Files, file) {
		b.memory.Files = append(b.memory.Files, file)
	}
}

func finish(episodes []*builder) []storage.Memory {
	var memories []storage.Memory
	for _, b := range episodes {
		if len(b.parts) > 0 {
			b.memory.Content = strings.Join(b.parts, "\n\n")
			memories = append(memories, b.memory)
		}
	}
	return memories
}

func excerpt(e storage.Entry) string {
	fromPerson := e.Source == string(transcript.Human)
	fromAgent := e.Source == string(transcript.Agent)
	switch {
	case strings.TrimSpace(e.Content) == "":
		return ""
	case e.Kind == "text" && (fromPerson || fromAgent):
		return e.Source + ": " + e.Content
	case e.Kind == "tool_use":
		return e.Source + " ran " + e.Tool + ": " + e.Content
	case e.Kind == "tool_result" && e.IsError:
		return "tool failed: " + ending(e.Content)
	case e.Kind == "tool_result" && e.Tool == "Bash":
		return "tool: " + ending(e.Content)
	default:
		return ""
	}
}

func ending(text string) string {
	if len(text) <= maxResultBytes {
		return text
	}
	return "[...]" + strings.ToValidUTF8(text[len(text)-maxResultBytes:], "")
}

func editedFile(e storage.Entry) string {
	if e.Kind != "tool_use" || !slices.Contains([]string{"Edit", "MultiEdit", "Write", "NotebookEdit"}, e.Tool) {
		return ""
	}
	var input struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
	}
	if json.Unmarshal([]byte(e.Content), &input) != nil {
		return ""
	}
	return cmp.Or(input.FilePath, input.NotebookPath)
}
