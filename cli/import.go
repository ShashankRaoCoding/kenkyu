package cli

import (
	"fmt"
	"os"

	"github.com/ShashankRaoCoding/kenrei/bib"
)

// Import adds the papers in .bib files to the library.
func Import(args []string) error {
	fs, db := flags("import")
	files := parse(fs, args)
	if len(files) == 0 {
		return fmt.Errorf("import: give a .bib file")
	}
	st, err := open(*db)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		rep, err := bib.Import(st, string(b))
		if err != nil {
			return err
		}
		fmt.Printf("%s: %s\n", f, rep)
		for _, c := range rep.DOIClashes {
			fmt.Println("  clash:", c)
		}
		for _, e := range rep.Errors {
			fmt.Println("  skipped:", e)
		}
	}
	return nil
}
