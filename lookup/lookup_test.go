package lookup

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseRef(t *testing.T) {
	cases := []struct {
		in   string
		kind Kind
		id   string
	}{
		{"10.1038/s41586-020-2649-2", KindDOI, "10.1038/s41586-020-2649-2"},
		{"doi:10.1093/BIOINFORMATICS/btz123.", KindDOI, "10.1093/bioinformatics/btz123"},
		{"https://doi.org/10.1016/S0092-8674(20)30123-4", KindDOI, "10.1016/s0092-8674(20)30123-4"},
		{"(see https://doi.org/10.1000/xyz123)", KindDOI, "10.1000/xyz123"},
		{"https://dx.doi.org/10.1000%2Fabc", KindDOI, "10.1000/abc"},
		{"doi.org/10.1000/abc", KindDOI, "10.1000/abc"},
		{"https://www.biorxiv.org/content/10.1101/2020.03.22.002386v3.full.pdf", KindDOI, "10.1101/2020.03.22.002386"},
		{"https://www.medrxiv.org/content/10.1101/2021.01.01.21249123v1", KindDOI, "10.1101/2021.01.01.21249123"},
		{"https://onlinelibrary.wiley.com/doi/epdf/10.1002/bies.201900001", KindDOI, "10.1002/bies.201900001"},
		{"https://www.frontiersin.org/articles/10.3389/fimmu.2020.01234/full", KindDOI, "10.3389/fimmu.2020.01234"},
		{"https://journals.plos.org/plosone/article?id=10.1371/journal.pone.0123456", KindDOI, "10.1371/journal.pone.0123456"},
		{"https://www.nature.com/articles/s41586-020-2649-2", KindDOI, "10.1038/s41586-020-2649-2"},
		{"https://www.nature.com/articles/s41586-020-2649-2.pdf", KindDOI, "10.1038/s41586-020-2649-2"},
		{"https://arxiv.org/abs/2106.09685v2", KindDOI, "10.48550/arxiv.2106.09685"},
		{"https://arxiv.org/pdf/2106.09685v2.pdf", KindDOI, "10.48550/arxiv.2106.09685"},
		{"arXiv:2106.09685", KindDOI, "10.48550/arxiv.2106.09685"},
		{"https://arxiv.org/abs/q-bio/0401001", KindDOI, "10.48550/arxiv.q-bio/0401001"},
		{"https://pubmed.ncbi.nlm.nih.gov/31234567/", KindPMID, "31234567"},
		{"https://www.ncbi.nlm.nih.gov/pubmed/31234567", KindPMID, "31234567"},
		{"PMID: 31234567", KindPMID, "31234567"},
		{"31234567", KindPMID, "31234567"},
		{"https://pmc.ncbi.nlm.nih.gov/articles/PMC7654321/", KindPMCID, "7654321"},
		{"https://www.ncbi.nlm.nih.gov/pmc/articles/PMC7654321/", KindPMCID, "7654321"},
		{"PMC7654321", KindPMCID, "7654321"},
		{"https://europepmc.org/article/MED/31234567", KindPMID, "31234567"},
		{"https://academic.oup.com/nar/article/48/D1/D1/5612345", KindURL, ""},
		{"https://www.sciencedirect.com/science/article/pii/S0092867420301234", KindURL, ""},
	}
	for _, c := range cases {
		ref, err := ParseRef(c.in)
		if err != nil {
			t.Errorf("ParseRef(%q): %v", c.in, err)
			continue
		}
		if ref.Kind != c.kind || ref.ID != c.id {
			t.Errorf("ParseRef(%q) = kind %d id %q, want kind %d id %q", c.in, ref.Kind, ref.ID, c.kind, c.id)
		}
	}
	for _, bad := range []string{"", "   ", "hello world", "ftp://example.org/x"} {
		if _, err := ParseRef(bad); err == nil {
			t.Errorf("ParseRef(%q): want error", bad)
		}
	}
}

const crossrefCSL = `{
  "type": "article-journal",
  "DOI": "10.1093/Bioinformatics/btz123",
  "title": "Gene regulatory network inference: an <i>in silico</i> benchmark",
  "author": [
    {"family": "Müller", "given": "Anna"},
    {"family": "Smith", "given": "J. R."},
    {"literal": "The GRN Consortium"}
  ],
  "issued": {"date-parts": [[2020, 5, 1]]},
  "container-title": "Bioinformatics",
  "publisher": "Oxford University Press (OUP)"
}`

func TestParseCSL(t *testing.T) {
	m, err := ParseCSL([]byte(crossrefCSL))
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "Gene regulatory network inference: an in silico benchmark" {
		t.Errorf("title %q", m.Title)
	}
	if got := m.AuthorString(); got != "Müller, Anna; Smith, J. R.; The GRN Consortium" {
		t.Errorf("authors %q", got)
	}
	if m.Year != "2020" || m.Venue != "Bioinformatics" || m.DOI != "10.1093/bioinformatics/btz123" {
		t.Errorf("got %+v", m)
	}

	// DataCite (arXiv): list-valued title, no container, year as a string.
	m, err = ParseCSL([]byte(`{"title":["LoRA: Low-Rank Adaptation"],"author":[{"family":"Hu","given":"Edward J."}],
		"issued":{"date-parts":[["2021"]]},"publisher":"arXiv"}`))
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "LoRA: Low-Rank Adaptation" || m.Year != "2021" || m.Venue != "arXiv" {
		t.Errorf("got %+v", m)
	}
}

const esummaryJSON = `{"header":{},"result":{"uids":["31234567"],"31234567":{
  "uid":"31234567","pubdate":"2019 Jul 15","source":"Nat Genet",
  "fulljournalname":"Nature genetics",
  "title":"Networks of &amp; genes.",
  "authors":[{"name":"Smith JA","authtype":"Author"},{"name":"Doe J","authtype":"Author"},{"name":"GTEx Consortium","authtype":"CollectiveName"}],
  "articleids":[{"idtype":"pubmed","value":"31234567"},{"idtype":"doi","value":"10.1038/s41588-019-0001-x"}]}}}`

func TestParseESummary(t *testing.T) {
	m, err := ParseESummary([]byte(esummaryJSON), "31234567")
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "Networks of & genes" || m.Year != "2019" || m.Venue != "Nature genetics" {
		t.Errorf("got %+v", m)
	}
	if got := m.AuthorString(); got != "Smith, JA; Doe, J" {
		t.Errorf("authors %q", got)
	}
	if m.DOI != "10.1038/s41588-019-0001-x" {
		t.Errorf("doi %q", m.DOI)
	}
	if _, err := ParseESummary([]byte(esummaryJSON), "1"); err == nil {
		t.Error("missing id: want error")
	}
}

const articlePage = `<html><head>
<meta name="citation_title" content="Benchmarking network inference &amp; you">
<meta name="citation_author" content="Rao, Shashank">
<meta name="citation_author" content="Jane Q. Doe">
<meta name="citation_publication_date" content="2024/03/02">
<meta content="Journal of Tools" name="citation_journal_title">
<meta name='dc.identifier' content='doi:10.5555/ABC.123'>
</head><body></body></html>`

func TestPageMeta(t *testing.T) {
	m, ok := PageMeta(articlePage)
	if !ok {
		t.Fatal("no meta found")
	}
	if m.Title != "Benchmarking network inference & you" || m.Year != "2024" || m.Venue != "Journal of Tools" {
		t.Errorf("got %+v", m)
	}
	if got := m.AuthorString(); got != "Rao, Shashank; Doe, Jane Q." {
		t.Errorf("authors %q", got)
	}
	if m.DOI != "10.5555/abc.123" {
		t.Errorf("doi %q", m.DOI)
	}
	if _, ok := PageMeta(`<html><head><title>Blog</title></head></html>`); ok {
		t.Error("plain page: want ok=false")
	}
}

func TestCitekey(t *testing.T) {
	m := Meta{Authors: []Author{{Family: "Müller-Ødegård", Given: "A"}}, Year: "2020"}
	if got := CitekeyBase(m); got != "MullerOdegard2020" {
		t.Errorf("base %q", got)
	}
	if got := CitekeyBase(Meta{Title: "  The ‘big’ picture", Year: "1999"}); got != "The1999" {
		t.Errorf("title fallback %q", got)
	}
	taken := map[string]bool{"Smith2020": true, "Smith2020a": true}
	if got := UniqueCitekey("Smith2020", func(k string) bool { return taken[k] }); got != "Smith2020b" {
		t.Errorf("unique %q", got)
	}
	if suffix(0) != "a" || suffix(25) != "z" || suffix(26) != "aa" || suffix(27) != "ab" {
		t.Errorf("suffixes %s %s %s %s", suffix(0), suffix(25), suffix(26), suffix(27))
	}
}

// fake serves doi.org, NCBI and a publisher page from one test server.
func fake(t *testing.T) (*Resolver, *httptest.Server) {
	mux := http.NewServeMux()
	mux.HandleFunc("/doi/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/vnd.citationstyles.csl+json" {
			t.Errorf("doi.org Accept = %q", r.Header.Get("Accept"))
		}
		switch strings.TrimPrefix(r.URL.Path, "/doi/") {
		case "10.1093/bioinformatics/btz123", "10.1038/s41588-019-0001-x":
			w.Write([]byte(crossrefCSL))
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("/eutils/esummary.fcgi", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(esummaryJSON))
	})
	mux.HandleFunc("/article", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Replace(articlePage, "doi:10.5555/ABC.123", "doi:10.1093/bioinformatics/btz123", 1)))
	})
	mux.HandleFunc("/nodoi", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Replace(articlePage, "<meta name='dc.identifier' content='doi:10.5555/ABC.123'>", "", 1)))
	})
	mux.HandleFunc("/blocked", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no bots", http.StatusForbidden)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &Resolver{Client: srv.Client(), DOIBase: srv.URL + "/doi/", EUtilBase: srv.URL + "/eutils/"}, srv
}

func TestResolve(t *testing.T) {
	r, srv := fake(t)
	ctx := context.Background()

	_, m, err := r.Lookup(ctx, "https://doi.org/10.1093/bioinformatics/btz123")
	if err != nil || m.Source != "doi.org" || m.Year != "2020" {
		t.Errorf("DOI: %+v %v", m, err)
	}

	// PubMed with a DOI: upgraded to doi.org's fuller names.
	_, m, err = r.Lookup(ctx, "https://pubmed.ncbi.nlm.nih.gov/31234567/")
	if err != nil || m.Source != "doi.org" || !strings.HasPrefix(m.AuthorString(), "Müller, Anna") {
		t.Errorf("PMID: %+v %v", m, err)
	}

	// Article page whose meta tags give a DOI.
	_, m, err = r.Lookup(ctx, srv.URL+"/article")
	if err != nil || m.Source != "doi.org" {
		t.Errorf("page with DOI: %+v %v", m, err)
	}

	// Article page without a DOI: the page's own tags are used.
	_, m, err = r.Lookup(ctx, srv.URL+"/nodoi")
	if err != nil || m.Title != "Benchmarking network inference & you" || m.DOI != "" {
		t.Errorf("page without DOI: %+v %v", m, err)
	}

	if _, _, err = r.Lookup(ctx, "10.9999/unknown"); err == nil || !strings.Contains(err.Error(), "does not know") {
		t.Errorf("unknown DOI: %v", err)
	}
	if _, _, err = r.Lookup(ctx, srv.URL+"/blocked"); err == nil || !strings.Contains(err.Error(), "paste the paper's DOI") {
		t.Errorf("blocked page: %v", err)
	}
}

func TestFromPage(t *testing.T) {
	r, _ := fake(t)
	ctx := context.Background()
	const link = "https://www.example-journal.org/article/123"

	// Tags with a DOI doi.org knows: doi.org's details win.
	withDOI := strings.Replace(articlePage, "doi:10.5555/ABC.123", "doi:10.1093/bioinformatics/btz123", 1)
	m, err := r.FromPage(ctx, link, withDOI)
	if err != nil || m.Source != "doi.org" {
		t.Errorf("tags with DOI: %+v %v", m, err)
	}

	// A DOI doi.org does not know: the page's own tags are used.
	m, err = r.FromPage(ctx, link, articlePage)
	if err != nil || m.Source != "example-journal.org" || m.Title != "Benchmarking network inference & you" || m.DOI != "10.5555/abc.123" {
		t.Errorf("unknown DOI: %+v %v", m, err)
	}

	// No usable tags.
	if _, err = r.FromPage(ctx, link, ""); err == nil || !strings.Contains(err.Error(), "example-journal.org") {
		t.Errorf("no tags: %v", err)
	}
	if _, err = r.FromPage(ctx, "", `<meta name="description" content="x">`); err == nil || !strings.Contains(err.Error(), "that page") {
		t.Errorf("no tags, no link: %v", err)
	}
}
