package recall

import (
	"os"

	"github.com/jruttan1/tether/internal/code"
	"github.com/jruttan1/tether/internal/storage"
)

const (
	changed = "changed"
	gone    = "gone"
	unknown = "unknown"
)

type current struct {
	missing   bool
	content   string
	functions map[string]code.Function
}

type checker map[string]current

// outcome says whether m can be shown, or why not. A memory that touched no files has nothing to check.
func (c checker) outcome(m storage.Memory, links []storage.Link) string {
	if len(m.Files) > 0 && len(links) == 0 {
		return unknown
	}
	for _, l := range links {
		if reason := c.compare(l); reason != storage.Shown {
			return reason
		}
	}
	return storage.Shown
}

func (c checker) compare(l storage.Link) string {
	if l.Fingerprint == "" {
		return unknown
	}
	now := c.read(l.File)
	source := now.content
	if l.Function != "" {
		function, ok := now.functions[l.Function]
		if !ok {
			return gone
		}
		source = function.Code
	}
	switch {
	case now.missing:
		return gone
	case code.Fingerprint(l.File, source) != l.Fingerprint:
		return changed
	default:
		return storage.Shown
	}
}

func (c checker) read(file string) current {
	if now, ok := c[file]; ok {
		return now
	}
	content, err := os.ReadFile(file)
	c[file] = current{err != nil, string(content), code.Functions(file, string(content))}
	return c[file]
}
