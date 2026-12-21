package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ShashankRaoCoding/kenrei/challenge"
)

// Challenge prints PubMed papers that argue against a claim.
func Challenge(args []string) error {
	fs, db := flags("challenge")
	n := fs.Int("n", 10, "number of papers to show")
	q := fs.String("q", "", "PubMed query to run instead of the one built from the claim")
	words := parse(fs, args)
	text := strings.Join(words, " ")
	if text == "" {
		return fmt.Errorf("challenge: give a claim number or the claim's text")
	}
	if id, err := strconv.ParseInt(text, 10, 64); err == nil {
		st, err := open(*db)
		if err != nil {
			return err
		}
		c, err := st.ClaimByID(id)
		st.Close()
		if err != nil {
			return fmt.Errorf("claim #%d: %w", id, err)
		}
		text = c.Text
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rep, err := (&challenge.Client{}).Challenge(ctx, text, *q)
	if err != nil {
		return err
	}
	fmt.Printf("claim: %s\nquery: %s\n%d results in PubMed", text, rep.Query, rep.Count)
	if rep.Broad {
		fmt.Print(" (any of the claim's words)")
	}
	fmt.Println()
	for i, r := range rep.Results {
		if i == *n {
			break
		}
		mark := " "
		if !r.Cue {
			mark = "?"
		}
		fmt.Printf("\n%d.%s PMID %s  %s (%s) %s\n", i+1, mark, r.PMID, r.Meta.Title, r.Meta.Year, r.Meta.Venue)
		if r.Plain != "" {
			fmt.Printf("   %s\n", challenge.EvidenceANSI(r.Evidence))
		}
	}
	fmt.Printf("\nAdd one with: kenrei add <PMID>\n")
	return nil
}
