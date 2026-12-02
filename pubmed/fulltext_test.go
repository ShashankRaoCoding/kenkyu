package pubmed

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ShashankRaoCoding/kenkyu/internal/xmltree"
)

const pmcXML = `<article xmlns:xlink="http://www.w3.org/1999/xlink"><front><article-meta>
<article-id pub-id-type="pmid">18545683</article-id><article-id pub-id-type="pmcid">PMC2408963</article-id>
</article-meta></front><body>
<sec><title>Introduction</title><p>Earlier RNAi screens found modifiers.</p></sec>
<sec sec-type="materials|methods"><title>Materials and Methods</title>
  <sec><title>Fly stocks</title><p>Lines from <xref>Bloomington</xref>.</p></sec></sec>
<sec><title>Fly genetics</title><p>Crosses at 25C.</p></sec>
</body><floats-group><fig><caption><p>Wing veins.</p></caption></fig></floats-group></article>`

func TestArticleText(t *testing.T) {
	node, err := xmltree.Parse([]byte(pmcXML))
	if err != nil {
		t.Fatal(err)
	}
	if PMCID(node) != "PMC2408963" {
		t.Errorf("PMCID = %q", PMCID(node))
	}
	all, ok := ArticleText(node, false)
	for _, s := range []string{"Earlier RNAi screens", "Bloomington", "Wing veins"} {
		if !ok || !strings.Contains(all, s) {
			t.Errorf("full text missing %q: %s", s, all)
		}
	}
	m, ok := ArticleText(node, true)
	if !ok || strings.Contains(m, "Earlier RNAi") || strings.Count(m, "Bloomington") != 1 || !strings.Contains(m, "Crosses") {
		t.Errorf("methods text wrong: %q", m)
	}
	empty, _ := xmltree.Parse([]byte(`<article><front/></article>`))
	if _, ok := ArticleText(empty, false); ok {
		t.Error("an article without a body has no full text")
	}
}

func TestFullTextBatches(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		calls++
		if r.Form.Get("db") != "pmc" {
			t.Errorf("db = %q", r.Form.Get("db"))
		}
		if calls == 2 {
			http.Error(w, "bad", http.StatusBadRequest) // the second batch fails
			return
		}
		ids := strings.Split(r.Form.Get("id"), ",")
		w.Write([]byte("<pmc-articleset>"))
		w.Write([]byte(strings.Replace(pmcXML, "PMC2408963", "PMC"+ids[0], 1)))
		w.Write([]byte(`<article><front><article-meta><article-id pub-id-type="pmc">` + ids[1] + `</article-id></article-meta></front></article>`)) // withheld
		w.Write([]byte("</pmc-articleset>"))
	}))
	defer srv.Close()
	ids := make([]string, 25)
	for i := range ids {
		ids[i] = "PMC" + string(rune('A'+i))
	}
	var skips []error
	got, err := (&Client{Base: srv.URL + "/"}).FullText(context.Background(), ids, false, nil, func(e error) { skips = append(skips, e) })
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(skips) != 1 || len(got) != 1 || !strings.Contains(got["PMCA"], "RNAi") {
		t.Errorf("calls %d, skipped %v, got %v", calls, skips, got)
	}
}
