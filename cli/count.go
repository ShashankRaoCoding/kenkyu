package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/ShashankRaoCoding/kenrei/count"
	"github.com/ShashankRaoCoding/kenrei/pubmed"
)

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ", ") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

const countUsage = `kenrei count: what share of the papers for a PubMed query mention each keyword

  kenrei count -q '(Drosophila AND "muscular dystrophy") NOT review' -k RNAi -k 'screen*' -k 're:CRISPR|Cas9'

Keywords are case-insensitive and match whole words:
  RNAi               a word or phrase
  "loss of function" spaces and hyphens are interchangeable
  'screen*'          * matches any word characters (screen, screens, screening)
  're:CRISPR|Cas9'   a Go regular expression (RE2: no lookarounds)

Abstracts are searched (titles too with --include-title). For open-access
papers in PubMed Central, full text can be searched instead; it is read in
memory and never saved:

  --fulltext        full text where there is any, abstracts otherwise (mixed, so diluted)
  --fulltext-only   only papers with full text, anywhere in it (introductions cite others' work)
  --methods-only    only the Methods sections of full text (a hit means the paper used it)

Papers with nothing to search are left out of the totals. With several
keywords, two more rows count papers mentioning ANY and ALL of them.

Options:
`

func Count(args []string) error {
	fs := flag.NewFlagSet("count", flag.ExitOnError)
	var kws listFlag
	fs.Var(&kws, "k", "keyword to count (repeatable)")
	fs.Var(&kws, "keyword", "same as -k")
	q := fs.String("q", "", "PubMed query")
	fs.StringVar(q, "query", "", "same as -q")
	title := fs.Bool("include-title", false, "search titles as well")
	full := fs.Bool("fulltext", false, "search PMC open-access full text where available, abstracts otherwise")
	fullOnly := fs.Bool("fulltext-only", false, "like --fulltext, but count only papers with full text")
	methods := fs.Bool("methods-only", false, "search only Methods sections of full text")
	max := fs.Int("max", pubmed.MaxSearch, "most papers to read (PubMed gives at most 10000)")
	sumOut := fs.String("summary-out", "keyword_ratio_summary.csv", `summary CSV ("" for none)`)
	papOut := fs.String("papers-out", "keyword_ratio_papers.csv", `per-paper CSV ("" for none)`)
	email := fs.String("email", os.Getenv("NCBI_EMAIL"), "your email, which NCBI asks for (default $NCBI_EMAIL)")
	key := fs.String("api-key", os.Getenv("NCBI_API_KEY"), "NCBI API key (default $NCBI_API_KEY)")
	fs.Usage = func() {
		fmt.Fprint(os.Stderr, countUsage)
		fs.PrintDefaults()
	}
	if rest := parse(fs, args); len(rest) > 0 {
		return fmt.Errorf("count: unexpected %q (quote keywords and queries that contain spaces)", rest[0])
	}
	if strings.TrimSpace(*q) == "" || len(kws) == 0 {
		fs.Usage()
		return fmt.Errorf("count: give a query with -q and at least one keyword with -k")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	logf := func(f string, a ...any) { fmt.Fprintf(os.Stderr, f+"\n", a...) }
	r, err := count.Run(ctx, &pubmed.Client{Email: *email, APIKey: *key},
		count.Options{Query: *q, Keywords: kws, IncludeTitle: *title, FullText: *full, FullTextOnly: *fullOnly, MethodsOnly: *methods, Max: *max}, logf)
	if err != nil {
		return err
	}
	count.Report(os.Stdout, r)
	for _, out := range []struct {
		path  string
		write func(io.Writer, count.Result) error
		what  string
	}{{*sumOut, count.WriteSummary, "Summary"}, {*papOut, count.WritePapers, "Per-paper"}} {
		if out.path == "" {
			continue
		}
		f, err := os.Create(out.path)
		if err != nil {
			return err
		}
		if err := out.write(f, r); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		fmt.Printf("%s -> %s\n", out.what, out.path)
	}
	return nil
}
