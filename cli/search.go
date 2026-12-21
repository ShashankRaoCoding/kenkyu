package cli

import (
	"fmt"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/search"
)

// Search prints the claims closest to a sentence.
func Search(args []string) error {
	fs, db := flags("search")
	n := fs.Int("n", 5, "number of results")
	words := parse(fs, args)
	st, err := open(*db)
	if err != nil {
		return err
	}
	defer st.Close()
	q := search.Parse(strings.Join(words, " "))
	hits, err := st.Search(q.Match, *n)
	if err != nil {
		return err
	}
	fmt.Printf("terms: %s\n", strings.Join(q.Terms, " "))
	for i, h := range hits {
		text := strings.NewReplacer("\x02", "\x1b[1m", "\x03", "\x1b[0m").Replace(h.Highlight)
		fmt.Printf("\n%d. %s  (score %.2f, claim #%d)\n", i+1, text, h.Score, h.Claim.ID)
		for _, l := range h.Links {
			fmt.Printf("   %-18s %s  %s\n", l.Type, l.Paper.Citekey, l.Paper.Title)
		}
	}
	if len(hits) == 0 {
		fmt.Println("no matching claims")
	}
	return nil
}
