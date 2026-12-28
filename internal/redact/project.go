package redact

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	envEntry    = regexp.MustCompile(`(?m)^[ \t]*(?:export[ \t]+)?([A-Za-z_][A-Za-z0-9_.]*)[ \t]*=[ \t]*(?:"([^"\r\n]*)"|'([^'\r\n]*)'|([^\s#]+))`)
	envTemplate = regexp.MustCompile(`(?i)\.(?:example|sample|template|dist)$`)
	escapeAtEnd = regexp.MustCompile(`\\[nrtbf]$`)
	commonWords = []string{"changeme", "change-me", "database", "development", "localhost", "password", "postgres", "postgresql", "production", "username"}
)

// ForProject returns a Redactor that also knows the secrets in the .env files of each dir and its parents, up to the git root.
func ForProject(dirs ...string) (Redactor, error) {
	var paths []string
	for _, dir := range dirs {
		found, err := envFiles(dir)
		if err != nil {
			return Redactor{}, err
		}
		paths = append(paths, found...)
	}
	var secrets []string
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if err != nil {
			return Redactor{}, err
		}
		secrets = append(secrets, envSecrets(string(content))...)
	}
	slices.SortFunc(secrets, func(a, b string) int {
		return cmp.Or(len(b)-len(a), strings.Compare(a, b))
	})
	return Redactor{slices.Compact(secrets)}, nil
}

func envFiles(dir string) ([]string, error) {
	var paths []string
	for {
		entries, err := os.ReadDir(dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		atRoot := false
		for _, entry := range entries {
			name := entry.Name()
			atRoot = atRoot || name == ".git"
			path := filepath.Join(dir, name)
			if isEnvName(name) && isRegularFile(path) {
				paths = append(paths, path)
			}
		}
		parent := filepath.Dir(dir)
		if atRoot || parent == dir {
			return paths, nil
		}
		dir = parent
	}
}

func isEnvName(name string) bool {
	return (name == ".env" || name == ".envrc" || strings.HasPrefix(name, ".env.")) && !envTemplate.MatchString(name)
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func envSecrets(content string) []string {
	var secrets []string
	for _, match := range envEntry.FindAllStringSubmatch(content, -1) {
		name, value := match[1], match[2]+match[3]+match[4]
		if login := urlUser.FindStringSubmatch(value); login != nil {
			value = login[1]
		} else if !secretField.MatchString(name) && !looksScrambled(value) {
			continue
		}
		if len(value) >= 6 && notReference(name, value) && !slices.Contains(commonWords, strings.ToLower(value)) {
			secrets = append(secrets, value)
		}
	}
	return secrets
}

func replaceWhole(s, secret string) string {
	var out strings.Builder
	copied := 0
	for from := 0; ; {
		at := strings.Index(s[from:], secret)
		if at < 0 {
			break
		}
		start := from + at
		end := start + len(secret)
		from = start + 1
		if joinsWord(secret, s[:start], s[end:]) {
			continue
		}
		out.WriteString(s[copied:start])
		out.WriteString(Marker)
		copied, from = end, end
	}
	out.WriteString(s[copied:])
	return out.String()
}

func joinsWord(secret, before, after string) bool {
	if len(secret) >= 16 {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(before)
	next, _ := utf8.DecodeRuneInString(after)
	return isWordRune(next) || isWordRune(last) && !escapeAtEnd.MatchString(before)
}

func isWordRune(c rune) bool {
	return unicode.IsLetter(c) || unicode.IsDigit(c)
}
