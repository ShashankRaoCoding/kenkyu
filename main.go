// kenkyu is a local, LLM-free claim library: annotate papers with the
// claims they support, then search those claims while writing.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/ShashankRaoCoding/kenkyu/bib"
	"github.com/ShashankRaoCoding/kenkyu/challenge"
	"github.com/ShashankRaoCoding/kenkyu/count"
	"github.com/ShashankRaoCoding/kenkyu/eval"
	"github.com/ShashankRaoCoding/kenkyu/flow"
	"github.com/ShashankRaoCoding/kenkyu/lookup"
	"github.com/ShashankRaoCoding/kenkyu/pubmed"
	"github.com/ShashankRaoCoding/kenkyu/search"
	"github.com/ShashankRaoCoding/kenkyu/seed"
	"github.com/ShashankRaoCoding/kenkyu/server"
	"github.com/ShashankRaoCoding/kenkyu/store"
	"github.com/ShashankRaoCoding/kenkyu/ui"
)

const usage = `kenkyu — write the sentence, find the citation.

Usage:
  kenkyu [serve]  [--db FILE] [--addr HOST:PORT] [--open]   start the browser UI (default)
                  [--nodes DIR] [--kenryu CMD] [--kenryu-port 8650]
                                                            Flow: node functions, and the installed kenryu
  kenkyu import   [--db FILE] library.bib                   import or update papers from a Mendeley .bib
  kenkyu add      [--db FILE] [--key KEY] [--dry-run] LINK...
                                                            add papers from DOIs or links (doi.org, journal,
                                                            bioRxiv, arXiv, PubMed, PMC); goes online
  kenkyu seed     [--db FILE] [--key key.tsv] [--dry-run] [-v] thesis.docx
                                                            claims from the cited sentences of a finished .docx
  kenkyu search   [--db FILE] [-n 5] "draft sentence"       search from the terminal
  kenkyu challenge [--db FILE] [-n 10] [-q QUERY] CLAIM     look in PubMed for evidence against a claim
                                                            (a claim number, or the claim's text); goes online
  kenkyu count    -q QUERY -k KEYWORD [-k KEYWORD...] [--include-title] [--max N]
                  [--fulltext | --fulltext-only | --methods-only]
                  [--summary-out FILE] [--papers-out FILE]  share of PubMed papers that mention each
                                                            keyword; goes online
  kenkyu eval     [--db FILE] [-v] cases.tsv                top-3 hit rate for rewritten sentences

The library is one SQLite file: --db, else $KENKYU_DB, else ./kenkyu.db.
PubMed asks heavy users for an email and an API key: set $NCBI_EMAIL and $NCBI_API_KEY.
`

func main() {
	log.SetFlags(0)
	args := os.Args[1:]
	cmd := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve(args)
	case "import":
		err = importCmd(args)
	case "add":
		err = addCmd(args)
	case "seed":
		err = seedCmd(args)
	case "search":
		err = searchCmd(args)
	case "eval":
		err = evalCmd(args)
	case "challenge":
		err = challengeCmd(args)
	case "count":
		err = countCmd(args)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		log.Fatal("kenkyu: ", err)
	}
}

func defaultDB() string {
	if p := os.Getenv("KENKYU_DB"); p != "" {
		return p
	}
	return "kenkyu.db"
}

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

func serve(args []string) error {
	fs, db := flags("serve")
	addr := fs.String("addr", "127.0.0.1:8406", "listen address (use 127.0.0.1:0 for any free port)")
	openBrowser := fs.Bool("open", true, "open the UI in a browser")
	nodes := fs.String("nodes", "", "folder of Python functions for Flow (default: $KENKYU_NODES, else kenkyu-nodes beside the library)")
	kenryuCmd := fs.String("kenryu", "", "command that runs kenryu (default: $KENKYU_KENRYU, else kenryu, else python3 -m kenryu)")
	kenryuPort := fs.Int("kenryu-port", flow.DefaultPort, "port kenryu listens on; a kenryu already there is used")
	parse(fs, args)
	if *nodes == "" {
		*nodes = os.Getenv("KENKYU_NODES")
	}
	if *nodes == "" {
		*nodes = filepath.Join(filepath.Dir(*db), "kenkyu-nodes")
	}
	if abs, err := filepath.Abs(*nodes); err == nil {
		*nodes = abs
	}

	st, err := open(*db)
	if err != nil {
		return err
	}
	defer st.Close()

	s, err := server.New(*addr)
	if err != nil {
		return err
	}
	u, err := ui.New(st, s.Logger)
	if err != nil {
		return err
	}
	// Flow: the installed kenryu, on its own port. kenkyu uses a kenryu
	// already running there, or starts one the first time a flow or a
	// figure needs it and stops it on exit.
	rt := &flow.Runtime{Command: *kenryuCmd, Port: *kenryuPort, Nodes: *nodes, Logger: s.Logger}
	defer rt.Stop()
	u.UseFlow(rt)
	u.Routes(s)
	s.Logger.Printf("kenkyu: library %s, open %s", *db, s.URL())
	if *openBrowser {
		openURL(s.URL())
	}
	return s.Start()
}

func openURL(u string) {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		c = exec.Command("open", u)
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		c = exec.Command("xdg-open", u)
	}
	_ = c.Start()
}

func importCmd(args []string) error {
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

func addCmd(args []string) error {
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

func seedCmd(args []string) error {
	fs, db := flags("seed")
	key := fs.String("key", "", "write an answer-key TSV (for kenkyu eval) to this file")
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
		return fmt.Errorf("seed: the library has no papers; run `kenkyu import` with the document's .bib first")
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
		fmt.Printf("answer key written to %s: fill in the 'rewrite' column for ~30 rows, then run `kenkyu eval %s`\n", *key, *key)
	}
	return nil
}

func searchCmd(args []string) error {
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

func evalCmd(args []string) error {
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

func challengeCmd(args []string) error {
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
	fmt.Printf("\nAdd one with: kenkyu add <PMID>\n")
	return nil
}

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ", ") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

const countUsage = `kenkyu count: what share of the papers for a PubMed query mention each keyword

  kenkyu count -q '(Drosophila AND "muscular dystrophy") NOT review' -k RNAi -k 'screen*' -k 're:CRISPR|Cas9'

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

func countCmd(args []string) error {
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
