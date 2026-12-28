package importer

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const extension = ".jsonl"

func findGroups(path string) ([][]string, error) {
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	modified := map[string]time.Time{}
	if info.IsDir() {
		err := findFiles(path, modified)
		return groupFiles(path, modified), err
	}
	if filepath.Ext(path) != extension {
		return nil, fmt.Errorf("%s is not a %s file", path, extension)
	}
	modified[path] = info.ModTime()
	subagents := strings.TrimSuffix(path, extension)
	if _, statErr := os.Stat(subagents); statErr == nil {
		err = findFiles(subagents, modified)
	}
	return groupFiles(filepath.Dir(path), modified), err
}

func findFiles(root string, modified map[string]time.Time) error {
	var failures []error
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			failures = append(failures, err)
			return nil
		}
		if !entry.Type().IsRegular() || filepath.Ext(path) != extension {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			failures = append(failures, err)
			return nil
		}
		modified[path] = info.ModTime()
		return nil
	})
	return errors.Join(append(failures, err)...)
}

func groupFiles(root string, modified map[string]time.Time) [][]string {
	groups := map[string][]string{}
	for _, file := range slices.Sorted(maps.Keys(modified)) {
		main := mainFile(root, file, modified)
		if file == main {
			groups[main] = slices.Insert(groups[main], 0, file)
		} else {
			groups[main] = append(groups[main], file)
		}
	}
	return slices.SortedFunc(maps.Values(groups), func(a, b []string) int {
		return cmp.Or(modified[a[0]].Compare(modified[b[0]]), strings.Compare(a[0], b[0]))
	})
}

func mainFile(root, file string, modified map[string]time.Time) string {
	main := file
	for dir := filepath.Dir(file); len(dir) >= len(root) && dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if filepath.Base(dir) == "subagents" {
			main = filepath.Dir(dir) + extension
		} else if _, ok := modified[dir+extension]; ok {
			main = dir + extension
		}
	}
	return main
}
