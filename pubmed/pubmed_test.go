package pubmed

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../challenge/testdata/efetch.xml")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseEFetch(t *testing.T) {
	arts, err := ParseEFetch(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(arts) == 0 {
		t.Fatal("no articles")
	}
	for _, a := range arts {
		if a.PMID == "" || a.Title == "" || a.Year == "" {
			t.Errorf("incomplete article: %+v", a)
		}
		if strings.Contains(a.Abstract, "<") {
			t.Errorf("markup left in abstract: %q", a.Abstract)
		}
	}
}

// record is a minimal PubmedArticle.
func record(pmid string) string {
	return fmt.Sprintf(`<PubmedArticle><MedlineCitation><PMID>%s</PMID><Article><Journal><Title>J</Title><JournalIssue><PubDate><MedlineDate>2019 Spring</MedlineDate></PubDate></JournalIssue></Journal>`+
		`<ArticleTitle>Title <i>%s</i>.</ArticleTitle><Abstract><AbstractText Label="AIMS">Uses RNAi.</AbstractText><AbstractText>Then &amp; more.</AbstractText></Abstract>`+
		`<AuthorList><Author><LastName>Smith</LastName><Initials>J</Initials></Author><Author><CollectiveName>The Consortium</CollectiveName></Author></AuthorList></Article></MedlineCitation>`+
		`<PubmedData><ArticleIdList><ArticleId IdType="doi">10.1/x%s</ArticleId><ArticleId IdType="pmc">PMC%s</ArticleId></ArticleIdList></PubmedData></PubmedArticle>`, pmid, pmid, pmid, pmid)
}

func TestSearchAndFetch(t *testing.T) {
	var posts, gets int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			atomic.AddInt32(&posts, 1)
		} else {
			atomic.AddInt32(&gets, 1)
		}
		r.ParseForm()
		if r.Form.Get("tool") != "kenkyu" || r.Form.Get("api_key") != "k" {
			t.Errorf("missing tool or api_key: %v", r.Form)
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/esearch.fcgi"):
			if r.Form.Get("retmax") != "250" || r.Form.Get("term") != "rnai" {
				t.Errorf("esearch form %v", r.Form)
			}
			var ids []string
			for i := 0; i < 250; i++ {
				ids = append(ids, fmt.Sprintf(`"%d"`, 1000000+i))
			}
			fmt.Fprintf(w, `{"esearchresult":{"count":"9000","idlist":[%s]}}`, strings.Join(ids, ","))
		case strings.HasSuffix(r.URL.Path, "/efetch.fcgi"):
			ids := strings.Split(r.Form.Get("id"), ",")
			w.Write([]byte("<PubmedArticleSet>"))
			for i := len(ids) - 1; i >= 0; i-- { // reversed: Fetch must restore the order
				if ids[i] == "1000007" {
					continue // PubMed has no record for this one
				}
				w.Write([]byte(record(ids[i])))
			}
			w.Write([]byte("</PubmedArticleSet>"))
		}
	}))
	defer srv.Close()
	c := &Client{Base: srv.URL + "/", APIKey: "k"}

	total, ids, err := c.Search(context.Background(), "rnai", 250, "")
	if err != nil || total != 9000 || len(ids) != 250 {
		t.Fatalf("Search: %d %d %v", total, len(ids), err)
	}
	var batches []int
	arts, err := c.Fetch(context.Background(), ids, func(done, all int) { batches = append(batches, done) })
	if err != nil {
		t.Fatal(err)
	}
	if len(arts) != 249 || arts[0].PMID != "1000000" || arts[248].PMID != "1000249" {
		t.Fatalf("got %d articles, first %s", len(arts), arts[0].PMID)
	}
	if fmt.Sprint(batches) != "[200 250]" {
		t.Errorf("progress %v", batches)
	}
	a := arts[0]
	if a.Title != "Title 1000000" || a.Year != "2019" || a.DOI != "10.1/x1000000" || a.PMCID != "PMC1000000" ||
		a.Abstract != "Uses RNAi. Then & more." || len(a.Authors) != 2 || a.Authors[1].Family != "The Consortium" {
		t.Errorf("article %+v", a)
	}
	// 200 IDs do not fit in a URL; they are POSTed.
	if posts == 0 || gets == 0 {
		t.Errorf("posts %d, gets %d", posts, gets)
	}
}

func TestRetries(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) == 1 {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(`{"esearchresult":{"count":"1","idlist":["1"]}}`))
	}))
	defer srv.Close()
	c := &Client{Base: srv.URL + "/"}
	if _, _, err := c.Search(context.Background(), "x", 1, ""); err != nil || calls != 2 {
		t.Fatalf("503 then 200: calls %d, err %v", calls, err)
	}

	calls = 0
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		http.Error(w, "bad", http.StatusBadRequest)
	}))
	defer bad.Close()
	c = &Client{Base: bad.URL + "/"}
	if _, _, err := c.Search(context.Background(), "x", 1, ""); err == nil || calls != 1 {
		t.Fatalf("400 should not be retried: calls %d, err %v", calls, err)
	}
}

func TestThrottleSpacesCalls(t *testing.T) {
	start := time.Now()
	for i := 0; i < 4; i++ {
		if err := Throttle(context.Background(), true); err != nil {
			t.Fatal(err)
		}
	}
	// With a key: 100 ms apart, so the fourth call is at least 300 ms in.
	if d := time.Since(start); d < 290*time.Millisecond {
		t.Errorf("4 calls took %v", d)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for i := 0; i < 3; i++ {
		Throttle(ctx, false) // reserve turns so the next one has to wait
	}
	if err := Throttle(ctx, false); err == nil {
		t.Error("a cancelled wait should return the context's error")
	}
}
