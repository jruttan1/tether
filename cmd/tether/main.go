// Command tether saves Claude Code sessions to a local database.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/jruttan1/tether/internal/episode"
	"github.com/jruttan1/tether/internal/importer"
	"github.com/jruttan1/tether/internal/storage"
)

const usage = `usage: tether import [-db path] [path]
       tether list [-db path] [number]`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] != "import" && args[0] != "list" {
		return errors.New(usage)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet(args[0], flag.ExitOnError)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), usage)
		flags.PrintDefaults()
	}
	db := flags.String("db", filepath.Join(home, ".tether", "tether.db"), "database file")
	flags.Parse(args[1:])
	if flags.NArg() > 1 {
		return errors.New(usage)
	}
	if args[0] == "list" {
		return listFrom(*db, flags.Arg(0), out)
	}
	path := filepath.Join(home, ".claude", "projects")
	if flags.NArg() == 1 {
		path = flags.Arg(0)
	}
	return importTo(*db, path, out)
}

func importTo(db, path string, out io.Writer) error {
	store, err := storage.Open(db)
	if err != nil {
		return err
	}
	defer store.Close()
	summary, err := importer.Import(store, path)
	fmt.Fprintf(out, "sessions updated: %d\nnew entries: %d\nbroken lines: %d\nincomplete records: %d\n",
		summary.Sessions, summary.Entries, summary.Broken, summary.Incomplete)
	return errors.Join(err, episode.SaveAll(store))
}
