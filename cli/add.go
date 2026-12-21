package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ShashankRaoCoding/kenrei/lookup"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// Add looks up links to papers and adds them to the library.
func Add(args []string) error {
	fs, db := flags("add")
	key := fs.String("key", "", "citekey to use (one link only); default is Mendeley style, e.g. Smith2020")
	dry := fs.Bool("dry-run", false, "look up and print without saving")
	links := parse(fs, args)
	if len(links) == 0 {
		return fmt.Errorf("add: give a DOI or a link to a paper")
	}
	if *key != "" && len(links) > 1 {
		return fmt.Errorf("add: --key works with one link at a time")
	}
	st, err := open(*db)
	if err != nil {
		return err
	}
	defer st.Close()
	res := &lookup.Resolver{}
	failed := 0
	for _, link := range links {
		if err := addOne(st, res, link, *key, *dry); err != nil {
			fmt.Printf("%s\n  not added: %v\n", link, err)
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d not added", failed, len(links))
	}
	return nil
}

func addOne(st *store.Store, res *lookup.Resolver, link, key string, dry bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ref, err := lookup.ParseRef(link)
	if err != nil {
		return err
	}
	if ref.Kind == lookup.KindDOI {
		if same, _ := st.PapersByDOI(ref.ID); len(same) > 0 {
			fmt.Printf("%s\n  already in the library as %s\n", link, same[0].Citekey)
			return nil
		}
	}
	m, err := res.Resolve(ctx, ref)
	if err != nil {
		return err
	}
	p := lookup.ToPaper(st, m)
	if key != "" {
		p.Citekey = key
	}
	fmt.Printf("%s\n  %s  %s (%s) %s\n", link, p.Citekey, p.Title, p.Year, p.Venue)
	if p.Authors != "" {
		fmt.Printf("  %s\n", p.Authors)
	}
	if dry {
		fmt.Println("  (dry run, not saved)")
		return nil
	}
	err = lookup.AddPaper(st, p)
	var dup *lookup.DuplicateError
	if errors.As(err, &dup) {
		fmt.Printf("  already in the library as %s\n", dup.Existing.Citekey)
		return nil
	}
	if err == nil {
		fmt.Printf("  added, from %s\n", m.Source)
	}
	return err
}
