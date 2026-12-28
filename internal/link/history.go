package link

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jruttan1/tether/internal/git"
)

// History reads old versions of files from git, and remembers what it read.
type History struct {
	commits map[string][]commit
	blobs   map[string]string
}

type commit struct {
	id   string
	time int64
}

// NewHistory returns an empty History.
func NewHistory() *History {
	return &History{map[string][]commit{}, map[string]string{}}
}

func (h *History) revision(dir, branch string, at time.Time) string {
	refs := []string{"HEAD"}
	if branch != "" {
		refs = []string{"refs/heads/" + branch, "refs/remotes/origin/" + branch, "HEAD"}
	}
	for _, ref := range refs {
		for _, c := range h.log(dir, ref) {
			if c.time <= at.Unix() {
				return c.id
			}
		}
	}
	return ""
}

func (h *History) log(dir, ref string) []commit {
	key := dir + "\x00" + ref
	if known, ok := h.commits[key]; ok {
		return known
	}
	var commits []commit
	for line := range strings.Lines(git.Output(dir, "log", "--format=%H %ct", ref, "--")) {
		id, seconds, _ := strings.Cut(strings.TrimSpace(line), " ")
		if at, err := strconv.ParseInt(seconds, 10, 64); err == nil {
			commits = append(commits, commit{id, at})
		}
	}
	h.commits[key] = commits
	return commits
}

func (h *History) committed(dir, rev, path string) string {
	inside, err := filepath.Rel(dir, path)
	if err != nil || rev == "" {
		return ""
	}
	key := rev + "\x00" + path
	if known, ok := h.blobs[key]; ok {
		return known
	}
	h.blobs[key] = git.Output(dir, "cat-file", "blob", rev+":./"+filepath.ToSlash(inside))
	return h.blobs[key]
}

func filesDefining(dir, rev string, functions []string) []string {
	if rev == "" || len(functions) == 0 {
		return nil
	}
	var names []string
	for _, function := range functions {
		names = append(names, function[strings.LastIndex(function, ".")+1:])
	}
	pattern := `^func (\([^)]*\) )?(` + strings.Join(names, "|") + `)[[(]`
	var paths []string
	for line := range strings.Lines(git.Output(dir, "grep", "-l", "-E", "-e", pattern, rev, "--", ":(glob)*.go")) {
		paths = append(paths, filepath.Join(dir, strings.TrimPrefix(strings.TrimSpace(line), rev+":")))
	}
	return paths
}

func existingFolder(path string) string {
	dir := filepath.Dir(path)
	for dir != filepath.Dir(dir) {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	return dir
}
