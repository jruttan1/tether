// Package recall finds past memories that fit what a session is doing and still match the code.
package recall

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jruttan1/tether/internal/storage"
)

const (
	maxShown      = 3
	maxCandidates = 20
	minWords      = 2
	minWordBytes  = 3
	rankOffset    = 60
	fadeDays      = 30
)

var (
	word     = regexp.MustCompile(`[\p{L}\p{N}]+`)
	fileName = regexp.MustCompile(`[\w./-]*\w\.\w+`)
	filler   = strings.Fields(`about after all also and any are because been before but can could did does doing done dont
		for from get going good had has have here how its just know let like look make maybe more need new not now off okay
		one only our out over please really should some still sure than that the them then there these they thing think
		this those through use want was way well were what when where which who why will with work would yeah yes you your
		human agent tool ran bash edit write read command description content file path old new string replace true false`)
)

// Query is what a session is doing. Files are in play now, and more are taken from Prompt.
type Query struct {
	Scope  storage.Scope
	Event  string
	Prompt string
	Files  []string
	Time   time.Time
}

type candidate struct {
	memory  storage.Memory
	score   float64
	checked bool
}

// Find returns the best few memories for q whose code hasn't changed, and records them with the ones it held back.
func Find(store *storage.Store, q Query) ([]storage.Memory, error) {
	ranked, err := rank(store, q)
	if err != nil || len(ranked) == 0 {
		return nil, err
	}
	links, err := store.Links(ids(ranked))
	if err != nil {
		return nil, err
	}
	check := checker{}
	var shown []storage.Memory
	var retrievals []storage.Retrieval
	for _, c := range ranked {
		if len(shown) == maxShown {
			break
		}
		outcome := check.outcome(c.memory, links[c.memory.ID])
		if outcome == storage.Shown {
			shown = append(shown, c.memory)
		}
		retrievals = append(retrievals, storage.Retrieval{MemoryID: c.memory.ID, Score: c.score, Outcome: outcome})
	}
	if err := store.StoreRetrievals(q.Scope.SessionID, q.Event, q.Time, retrievals); err != nil {
		return nil, err
	}
	return shown, nil
}

func ids(ranked []candidate) []int64 {
	var all []int64
	for _, c := range ranked {
		all = append(all, c.memory.ID)
	}
	return all
}

func rank(store *storage.Store, q Query) ([]candidate, error) {
	byFile, err := matchFiles(store, q)
	if err != nil {
		return nil, err
	}
	byWord, err := matchWords(store, q)
	if err != nil {
		return nil, err
	}
	scores := map[int64]float64{}
	for _, list := range [][]int64{byFile, byWord} {
		for i, id := range list {
			scores[id] += 1 / float64(rankOffset+i+1)
		}
	}
	memories, err := store.MemoriesByID(slices.Collect(maps.Keys(scores)))
	if err != nil {
		return nil, err
	}
	var ranked []candidate
	for _, m := range memories {
		c := candidate{m, scores[m.ID], len(m.Files) > 0}
		if !c.checked {
			c.score *= freshness(m, q.Time)
		}
		ranked = append(ranked, c)
	}
	slices.SortFunc(ranked, func(a, b candidate) int {
		if a.checked != b.checked {
			if a.checked {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(b.memory.ID, a.memory.ID))
	})
	return ranked, nil
}

func freshness(m storage.Memory, now time.Time) float64 {
	days := max(0, now.Sub(m.CreatedAt).Hours()/24)
	return fadeDays / (fadeDays + days)
}

func matchFiles(store *storage.Store, q Query) ([]int64, error) {
	wanted := append(fileName.FindAllString(q.Prompt, -1), q.Files...)
	if len(wanted) == 0 {
		return nil, nil
	}
	all, err := store.Files(q.Scope)
	if err != nil {
		return nil, err
	}
	hits := map[int64]int{}
	var matched []int64
	for _, m := range all {
		for _, file := range m.Files {
			if slices.ContainsFunc(wanted, func(name string) bool { return names(file, name) }) {
				hits[m.ID]++
			}
		}
		if hits[m.ID] > 0 {
			matched = append(matched, m.ID)
		}
	}
	slices.SortStableFunc(matched, func(a, b int64) int { return hits[b] - hits[a] })
	return matched[:min(len(matched), maxCandidates)], nil
}

func names(file, name string) bool {
	return strings.HasSuffix("/"+file, "/"+strings.TrimPrefix(name, "./"))
}

func matchWords(store *storage.Store, q Query) ([]int64, error) {
	wanted := keywords(q.Prompt)
	if len(wanted) < minWords {
		return nil, nil
	}
	found, err := store.Search(q.Scope, `"`+strings.Join(slices.Sorted(maps.Keys(wanted)), `" OR "`)+`"`, maxCandidates)
	if err != nil {
		return nil, err
	}
	memories, err := store.MemoriesByID(found)
	if err != nil {
		return nil, err
	}
	enough := map[int64]bool{}
	for _, m := range memories {
		shared := 0
		for w := range keywords(m.Content) {
			if wanted[w] {
				shared++
			}
		}
		enough[m.ID] = shared >= minWords
	}
	return slices.DeleteFunc(found, func(id int64) bool { return !enough[id] }), nil
}

func keywords(text string) map[string]bool {
	found := map[string]bool{}
	for _, w := range word.FindAllString(strings.ToLower(text), -1) {
		if len(w) >= minWordBytes && !slices.Contains(filler, w) {
			found[w] = true
		}
	}
	return found
}
