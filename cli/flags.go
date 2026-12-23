package cli

import (
	"flag"
	"fmt"
	"os"

	"github.com/ShashankRaoCoding/kenrei/store"
)

const usage = `kenrei — write the sentence, find the citation.

Usage:
  kenrei [--db FILE] [--addr HOST:PORT] [--open]
         [--nodes DIR] [--kenryu CMD] [--kenryu-port 8650]
         [--tenbin CMD] [--no-tenbin]

The library is one SQLite file: --db, else $KENREI_DB, else ./kenrei.db.
Kenrei has no CLI commands; all library workflows run in the browser.
`

// flags returns a FlagSet with --db, accepting flags before or after
// positional arguments.
func flags(name string) (*flag.FlagSet, *string) {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	db := fs.String("db", defaultDB(), "library file")
	return fs, db
}

func parse(fs *flag.FlagSet, args []string) []string {
	var pos []string
	for {
		fs.Parse(args)
		args = fs.Args()
		if len(args) == 0 {
			return pos
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func open(path string) (*store.Store, error) {
	st, err := store.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	return st, nil
}
