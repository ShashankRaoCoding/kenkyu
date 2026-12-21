package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/seed"
)

// Seed turns the cited sentences of a .docx into claims.
func Seed(args []string) error {
	fs, db := flags("seed")
	key := fs.String("key", "", "write an answer-key TSV (for kenrei eval) to this file")
	dry := fs.Bool("dry-run", false, "report what would be added without writing")
	verbose := fs.Bool("v", false, "list every cited sentence and how it matched")
	files := parse(fs, args)
	if len(files) != 1 {
		return fmt.Errorf("seed: give one .docx file")
	}
	st, err := open(*db)
	if err != nil {
		return err
	}
	defer st.Close()
	if n, _, _, _ := st.Counts(); n == 0 {
		return fmt.Errorf("seed: the library has no papers; run `kenrei import` with the document's .bib first")
	}
	rep, err := seed.Seed(st, files[0], *dry)
	if err != nil {
		return err
	}
	for _, r := range rep.Rows {
		if !*verbose && len(r.Unmatched) == 0 && len(r.Ambiguous) == 0 {
			continue
		}
		fmt.Printf("¶%d %s\n", r.Sentence.Paragraph, r.Sentence.Original)
		if len(r.Citekeys) > 0 {
			fmt.Printf("    → %s\n", strings.Join(r.Citekeys, ", "))
		}
		for _, u := range r.Unmatched {
			fmt.Printf("    unmatched: %s\n", u)
		}
		for _, a := range r.Ambiguous {
			fmt.Printf("    ambiguous: %s\n", a)
		}
	}
	if *dry {
		fmt.Print("(dry run) ")
	}
	fmt.Println(rep)
	if *key != "" {
		f, err := os.Create(*key)
		if err != nil {
			return err
		}
		defer f.Close()
		if err := seed.WriteAnswerKey(f, rep); err != nil {
			return err
		}
		fmt.Printf("answer key written to %s: fill in the 'rewrite' column for ~30 rows, then run `kenrei eval %s`\n", *key, *key)
	}
	return nil
}
