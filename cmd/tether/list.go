package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/jruttan1/tether/internal/storage"
)

const maxTitleRunes = 100

func listFrom(db, number string, out io.Writer) error {
	var id int64
	if number != "" {
		var err error
		if id, err = strconv.ParseInt(number, 10, 64); err != nil {
			return errors.New(usage)
		}
	}
	store, err := storage.Open(db)
	if err != nil {
		return err
	}
	defer store.Close()
	memories, err := store.Memories()
	if err != nil {
		return err
	}
	if number != "" {
		return printOne(memories, id, out)
	}
	if len(memories) == 0 {
		fmt.Fprintln(out, "no episodes yet, run tether import first")
	}
	for _, m := range memories {
		printHeader(m, out)
		fmt.Fprintf(out, "  %s\n\n", title(m.Content))
	}
	return nil
}

func printOne(memories []storage.Memory, id int64, out io.Writer) error {
	for _, m := range memories {
		if m.ID == id {
			printHeader(m, out)
			fmt.Fprintf(out, "\n%s\n", printable(m.Content))
			return nil
		}
	}
	return fmt.Errorf("no episode %d", id)
}

func printHeader(m storage.Memory, out io.Writer) {
	fields := []string{m.CreatedAt.Local().Format("2006-01-02 15:04"), filepath.Base(m.Project)}
	if m.Branch != "" {
		fields = append(fields, m.Branch)
	}
	fmt.Fprintf(out, "%d  %s\n", m.ID, printable(strings.Join(fields, "  ")))
	for _, file := range m.Files {
		if inside, err := filepath.Rel(m.Project, file); err == nil && filepath.IsLocal(inside) {
			file = inside
		}
		fmt.Fprintf(out, "  edited %s\n", printable(file))
	}
}

func title(content string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(content), "\n")
	runes := []rune(printable(line))
	if len(runes) > maxTitleRunes {
		return string(runes[:maxTitleRunes]) + "..."
	}
	return string(runes)
}

func printable(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, text)
}
