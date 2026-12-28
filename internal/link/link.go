// Package link ties memories to the code they touched, as that code was when the session happened.
package link

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jruttan1/tether/internal/code"
	"github.com/jruttan1/tether/internal/redact"
	"github.com/jruttan1/tether/internal/storage"
)

// Edit is a tool call that tried to change File during the memory that starts at Record.
type Edit struct {
	Record string
	File   string
	Call   storage.Entry
	Worked bool
}

type file struct {
	loaded    bool
	known     bool
	content   string
	committed string
}

type replay struct {
	history  *History
	files    map[string]*file
	before   map[string]map[string]string
	redactor redact.Redactor
}

// Build replays a session's edits, in order, on top of git history and returns the links of each memory by its Record.
//
// It never reads the working tree, which may have moved on since. A file it can't rebuild gets a link with no Fingerprint.
func Build(history *History, edits []Edit, redactor redact.Redactor) map[string][]storage.Link {
	r := replay{history: history, files: map[string]*file{}, before: map[string]map[string]string{}, redactor: redactor}
	last := map[string]int{}
	for i, edit := range edits {
		last[edit.Record] = i
	}
	links := map[string][]storage.Link{}
	for i, edit := range edits {
		r.apply(edit)
		if last[edit.Record] == i {
			links[edit.Record] = r.links(edit)
		}
	}
	return links
}

func (r *replay) apply(edit Edit) {
	f := r.files[edit.File]
	if f == nil {
		f = &file{}
		r.files[edit.File] = f
	}
	f.load(r.original(edit))
	if r.before[edit.Record] == nil {
		r.before[edit.Record] = map[string]string{}
	}
	if _, seen := r.before[edit.Record][edit.File]; !seen {
		r.before[edit.Record][edit.File] = f.content
	}
	if edit.Worked {
		f.change(edit.Call)
	}
}

func (r *replay) original(edit Edit) string {
	if !filepath.IsAbs(edit.File) {
		return ""
	}
	dir := existingFolder(edit.File)
	return r.history.committed(dir, r.history.revision(dir, edit.Call.Branch, edit.Call.Time), edit.File)
}

func (f *file) load(committed string) {
	if f.loaded && f.committed == committed {
		return
	}
	*f = file{loaded: true, known: committed != "", content: committed, committed: committed}
}

type replacement struct {
	Old string `json:"old_string"`
	New string `json:"new_string"`
	All bool   `json:"replace_all"`
}

func (f *file) change(call storage.Entry) {
	var input struct {
		Content *string
		Edits   []replacement
		replacement
	}
	if json.Unmarshal([]byte(call.Content), &input) != nil {
		f.known = false
		return
	}
	switch {
	case call.Tool == "Write" && input.Content != nil:
		f.known, f.content = true, *input.Content
	case call.Tool == "Edit":
		f.replace(input.replacement)
	case call.Tool == "MultiEdit":
		for _, one := range input.Edits {
			f.replace(one)
		}
	default:
		f.known = false
	}
}

func (f *file) replace(r replacement) {
	if r.Old == "" && f.content == "" {
		f.known, f.content = true, r.New
		return
	}
	count := strings.Count(f.content, r.Old)
	if r.Old == "" || count == 0 || count > 1 && !r.All {
		f.known = false
		return
	}
	f.content = strings.ReplaceAll(f.content, r.Old, r.New)
}

func (r *replay) links(edit Edit) []storage.Link {
	var links []storage.Link
	calls := map[string][]string{}
	for _, path := range slices.Sorted(maps.Keys(r.before[edit.Record])) {
		f := r.files[path]
		if !f.known {
			links = append(links, storage.Link{File: path})
			continue
		}
		functions := code.Functions(path, f.content)
		changed := changedFunctions(path, code.Functions(path, r.before[edit.Record][path]), functions)
		if len(changed) == 0 {
			links = append(links, r.link(path, "", f.content))
		}
		for _, name := range changed {
			links = append(links, r.link(path, name, functions[name].Code))
			calls[filepath.Dir(path)] = append(calls[filepath.Dir(path)], functions[name].Calls...)
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(calls)) {
		links = append(links, r.called(dir, calls[dir], edit)...)
	}
	slices.SortFunc(links, func(a, b storage.Link) int {
		return strings.Compare(a.File+"\x00"+a.Function, b.File+"\x00"+b.Function)
	})
	return slices.CompactFunc(links, func(a, b storage.Link) bool {
		return a.File == b.File && a.Function == b.Function
	})
}

func changedFunctions(path string, before, after map[string]code.Function) []string {
	var names []string
	for _, name := range slices.Sorted(maps.Keys(after)) {
		old, existed := before[name]
		if !existed || code.Fingerprint(path, old.Code) != code.Fingerprint(path, after[name].Code) {
			names = append(names, name)
		}
	}
	return names
}

func (r *replay) link(path, function, source string) storage.Link {
	return storage.Link{File: path, Function: function, Fingerprint: code.Fingerprint(path, source), Code: r.redactor.Text(source)}
}

func (r *replay) called(dir string, names []string, edit Edit) []storage.Link {
	slices.Sort(names)
	names = slices.Compact(names)
	sources := map[string]string{}
	if existingFolder(filepath.Join(dir, "x")) == dir {
		rev := r.history.revision(dir, edit.Call.Branch, edit.Call.Time)
		for _, path := range filesDefining(dir, rev, names) {
			sources[path] = r.history.committed(dir, rev, path)
		}
	}
	for path, f := range r.files {
		if filepath.Dir(path) == dir {
			sources[path] = f.content
		}
	}
	var links []storage.Link
	for path, source := range sources {
		functions := code.Functions(path, source)
		for _, name := range names {
			found, ok := functions[name]
			if f := r.files[path]; ok && f != nil && !f.known {
				links = append(links, storage.Link{File: path})
			} else if ok {
				links = append(links, r.link(path, name, found.Code))
			}
		}
	}
	return links
}
