// Package importer saves Claude Code transcripts to the store with secrets removed.
package importer

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jruttan1/tether/internal/redact"
	"github.com/jruttan1/tether/internal/storage"
	"github.com/jruttan1/tether/internal/transcript"
)

// Summary counts what an import saved and what it couldn't use.
type Summary struct {
	Sessions   int
	Entries    int
	Broken     int
	Incomplete int
}

type importer struct {
	store      *storage.Store
	redactors  map[string]redact.Redactor
	sessions   map[string]bool
	entries    int
	broken     int
	incomplete int
}

// Import saves the transcript at path, or every transcript in that folder, and carries on past sessions that fail.
func Import(store *storage.Store, path string) (Summary, error) {
	imp := importer{store: store, redactors: map[string]redact.Redactor{}, sessions: map[string]bool{}}
	groups, err := findGroups(path)
	failures := []error{err}
	for _, files := range groups {
		if err := imp.importGroup(files); err != nil {
			failures = append(failures, fmt.Errorf("could not import %s: %w", files[0], err))
		}
	}
	return Summary{len(imp.sessions), imp.entries, imp.broken, imp.incomplete}, redactError(errors.Join(failures...))
}

func redactError(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(redact.Redactor{}.Text(err.Error()))
}

func (imp *importer) importGroup(files []string) error {
	records, err := imp.parse(files)
	if err != nil {
		return err
	}
	fresh, err := imp.newRecords(records)
	if err != nil || len(fresh) == 0 {
		return err
	}
	redactor, err := imp.redactorFor(records)
	if err != nil {
		return err
	}
	sessions, entries := convert(fresh, redactor)
	if err := imp.store.StoreTranscript(sessions, entries); err != nil {
		return err
	}
	for _, session := range sessions {
		imp.sessions[session.ID] = true
	}
	imp.entries += len(entries)
	return nil
}

func (imp *importer) parse(files []string) ([]transcript.Record, error) {
	var records []transcript.Record
	for _, path := range files {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		stats, err := transcript.Parse(file, func(rec transcript.Record) error {
			records = append(records, rec)
			return nil
		})
		file.Close()
		if err != nil {
			return nil, err
		}
		imp.broken += stats.Broken
	}
	return records, nil
}

func (imp *importer) newRecords(records []transcript.Record) ([]transcript.Record, error) {
	var fresh []transcript.Record
	seen := map[string]bool{}
	for _, rec := range records {
		if rec.UUID == "" || rec.SessionID == "" || rec.Time.IsZero() {
			imp.incomplete++
			continue
		}
		if len(rec.Blocks) == 0 || seen[rec.UUID] {
			continue
		}
		seen[rec.UUID] = true
		stored, err := imp.store.HasRecord(rec.UUID)
		if err != nil {
			return nil, err
		}
		if !stored {
			fresh = append(fresh, rec)
		}
	}
	return fresh, nil
}

func (imp *importer) redactorFor(records []transcript.Record) (redact.Redactor, error) {
	found := map[string]bool{}
	for _, rec := range records {
		if rec.CWD != "" {
			found[rec.CWD] = true
		}
	}
	dirs := slices.Sorted(maps.Keys(found))
	if len(dirs) == 0 || slices.ContainsFunc(dirs, isRelative) {
		return redact.Redactor{}, errors.New("no full project path to look for .env secrets in")
	}
	key := strings.Join(dirs, "\x00")
	if redactor, ok := imp.redactors[key]; ok {
		return redactor, nil
	}
	redactor, err := redact.ForProject(dirs...)
	if err != nil {
		return redact.Redactor{}, fmt.Errorf("could not read .env secrets: %w", err)
	}
	imp.redactors[key] = redactor
	return redactor, nil
}

func isRelative(dir string) bool { return !filepath.IsAbs(dir) }

func convert(records []transcript.Record, redactor redact.Redactor) ([]storage.Session, []storage.Entry) {
	sessions := map[string]storage.Session{}
	var entries []storage.Entry
	for _, rec := range records {
		session, ok := sessions[rec.SessionID]
		if !ok {
			session = storage.Session{ID: rec.SessionID, StartedAt: rec.Time}
		}
		if session.Project == "" {
			session.Project = redactor.Text(rec.CWD)
		}
		branch := branchOf(rec, redactor)
		if rec.AgentID == "" && branch != "" {
			session.Branch = branch
		}
		if rec.Time.Before(session.StartedAt) {
			session.StartedAt = rec.Time
		}
		sessions[rec.SessionID] = session
		for position, block := range rec.Blocks {
			entries = append(entries, convertBlock(rec, position, block, redactor))
		}
	}
	return slices.Collect(maps.Values(sessions)), entries
}

func branchOf(rec transcript.Record, redactor redact.Redactor) string {
	if rec.GitBranch == "HEAD" {
		return ""
	}
	return redactor.Text(rec.GitBranch)
}

func convertBlock(rec transcript.Record, position int, block transcript.Block, redactor redact.Redactor) storage.Entry {
	entry := storage.Entry{
		UUID:      rec.UUID,
		Position:  position,
		SessionID: rec.SessionID,
		Time:      rec.Time,
		Source:    string(block.Source),
		Kind:      block.Kind,
		IsError:   block.IsError,
		AgentID:   rec.AgentID,
		Branch:    branchOf(rec, redactor),
	}
	if block.Call != nil {
		entry.Tool = block.Call.Name
		entry.CallID = block.Call.ID
	}
	if block.Kind == "tool_use" {
		entry.Content = string(redactor.JSON(block.Call.Input))
	} else {
		entry.Content = redactor.Text(block.Text)
	}
	return entry
}
