package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/eval"
)

// Eval measures search against an answer key.
func Eval(args []string) error {
	fs, db := flags("eval")
	verbose := fs.Bool("v", false, "show every case")
	files := parse(fs, args)
	if len(files) != 1 {
		return fmt.Errorf("eval: give one TSV file with 'rewrite' and 'citekeys' columns")
	}
	f, err := os.Open(files[0])
	if err != nil {
		return err
	}
	defer f.Close()
	cases, err := eval.ReadCases(f)
	if err != nil {
		return err
	}
	st, err := open(*db)
	if err != nil {
		return err
	}
	defer st.Close()
	sum, err := eval.Run(cases, eval.StoreSearcher(st))
	if err != nil {
		return err
	}
	for _, r := range sum.Results {
		if !*verbose && r.Rank >= 1 && r.Rank <= 3 {
			continue
		}
		rank := "miss"
		if r.Rank > 0 {
			rank = fmt.Sprintf("#%d", r.Rank)
		}
		fmt.Printf("%-5s %s\n      want %s; top 3: %s\n", rank, r.Case.Rewrite,
			strings.Join(r.Case.Citekeys, ";"), strings.Join(r.Top, " | "))
	}
	fmt.Println(sum)
	return nil
}
