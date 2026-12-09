package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ShashankRaoCoding/kensen/count"
	"github.com/ShashankRaoCoding/kensen/pubmed"
	"github.com/ShashankRaoCoding/kensen/store"
)

// The Count page: kensen count in the browser. A count reads PubMed for
// minutes, so it runs in the background and the page follows its progress.
// Finished counts are kept in the library, without abstracts, so their
// papers can be added later.

// countJobs holds the cancel function of each count running in this process.
type countJobs struct {
	mu      sync.Mutex
	running map[int64]context.CancelFunc
}

func (j *countJobs) start(id int64) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	j.mu.Lock()
	if j.running == nil {
		j.running = map[int64]context.CancelFunc{}
	}
	j.running[id] = cancel
	j.mu.Unlock()
	return ctx
}

func (j *countJobs) stop(id int64) {
	j.mu.Lock()
	if cancel := j.running[id]; cancel != nil {
		cancel()
	}
	j.mu.Unlock()
}

func (j *countJobs) done(id int64) {
	j.mu.Lock()
	if cancel := j.running[id]; cancel != nil {
		cancel()
		delete(j.running, id)
	}
	j.mu.Unlock()
}

// countSummary and countPaper are what a finished run keeps, as JSON.
type countSummary struct {
	Found    int         `json:"found"`
	Read     int         `json:"read"`
	Searched int         `json:"searched"`
	Sources  string      `json:"sources"` // "full text 30, abstract 80"
	Rows     []count.Row `json:"rows"`
}

// countModes are the Count page's choices of what to search.
var countModes = []struct{ Value, Label, Help string }{
	{"abstract", "Abstracts", "Every paper with an abstract."},
	{"fulltext", "Full text where available", "Open-access full text from PubMed Central, abstracts for the rest. Mixed, so shares are diluted."},
	{"fulltext-only", "Full text only", "Only papers with open-access full text. Counts mentions anywhere, including introductions citing other work."},
	{"methods-only", "Methods sections only", "Only the Methods of open-access papers: a hit means the paper used it."},
}

func modeOptions(mode string, o *count.Options) bool {
	switch mode {
	case "abstract":
	case "fulltext":
		o.FullText = true
	case "fulltext-only":
		o.FullTextOnly = true
	case "methods-only":
		o.MethodsOnly = true
	default:
		return false
	}
	return true
}

func modeLabel(mode string) string {
	for _, m := range countModes {
		if m.Value == mode {
			return m.Label
		}
	}
	return mode
}

type countPaper struct {
	PMID     string `json:"pmid"`
	Year     string `json:"year,omitempty"`
	Title    string `json:"title,omitempty"`
	Authors  string `json:"authors,omitempty"` // "Smith et al."
	Journal  string `json:"journal,omitempty"`
	DOI      string `json:"doi,omitempty"`
	PMCID    string `json:"pmcid,omitempty"`
	Source   string `json:"source"`
	Searched bool   `json:"searched"`
	Hits     []bool `json:"hits"`
}

// ---------- the list and the form ----------

type countRunView struct {
	store.CountRun
	Summary *countSummary
}

type countListData struct {
	Runs         []countRunView
	Query        string
	Keywords     string
	IncludeTitle bool
	Mode         string
	Err          string
}

func (u *UI) countPage(w http.ResponseWriter, r *http.Request) {
	u.renderCountList(w, r, countListData{Mode: "abstract"})
}

func (u *UI) renderCountList(w http.ResponseWriter, r *http.Request, d countListData) {
	runs, err := u.st.CountRuns()
	if err != nil {
		u.fail(w, err)
		return
	}
	for _, run := range runs {
		d.Runs = append(d.Runs, countRunView{CountRun: run, Summary: parseSummary(run.Summary)})
	}
	u.render(w, r, "count", "count", "Count", d)
}

func parseSummary(s string) *countSummary {
	if s == "" {
		return nil
	}
	var sum countSummary
	if json.Unmarshal([]byte(s), &sum) != nil {
		return nil
	}
	return &sum
}

// keywordLines reads one keyword per line, so keywords may hold spaces.
func keywordLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func (u *UI) startCount(w http.ResponseWriter, r *http.Request) {
	d := countListData{
		Query:        strings.TrimSpace(r.FormValue("query")),
		Keywords:     r.FormValue("keywords"),
		IncludeTitle: r.FormValue("include_title") != "",
		Mode:         r.FormValue("mode"),
	}
	o := count.Options{Query: d.Query, IncludeTitle: d.IncludeTitle}
	kws, _, err := count.Compile(keywordLines(d.Keywords))
	switch {
	case !modeOptions(d.Mode, &o):
		d.Mode, d.Err = "abstract", "Choose what to search."
	case d.Query == "":
		d.Err = "Give a PubMed query."
	case err != nil:
		d.Err = err.Error() + "."
	}
	if d.Err != "" {
		u.renderCountList(w, r, d)
		return
	}
	id, err := u.st.CreateCountRun(d.Query, kws, d.IncludeTitle, d.Mode)
	if err != nil {
		u.fail(w, err)
		return
	}
	o.Keywords = kws
	go u.runCount(id, o)
	redirect(w, r, fmt.Sprintf("/count/%d", id))
}

func (u *UI) runCount(id int64, o count.Options) {
	ctx := u.counts.start(id)
	defer u.counts.done(id)
	logf := func(f string, a ...any) { u.st.CountRunProgress(id, fmt.Sprintf(f, a...)) }
	res, err := count.Run(ctx, u.countClient, o, logf)
	if err != nil {
		status, msg := "failed", err.Error()
		if ctx.Err() != nil {
			status, msg = "stopped", "Stopped."
		}
		if err := u.st.FinishCountRun(id, status, msg, "", ""); err != nil {
			u.log.Printf("count %d: %v", id, err)
		}
		return
	}
	sum, _ := json.Marshal(countSummary{Found: res.Found, Read: len(res.Papers), Searched: res.Searched, Sources: res.SourceLine(), Rows: res.Rows})
	papers := make([]countPaper, 0, len(res.Papers))
	for _, p := range res.Papers {
		cp := countPaper{PMID: p.PMID, Year: p.Year, Title: p.Title, Journal: p.Journal, DOI: p.DOI, PMCID: p.PMCID,
			Source: p.Source, Searched: p.Searched, Hits: p.Hits}
		if len(p.Authors) > 0 {
			cp.Authors = p.Authors[0].Family
			if len(p.Authors) > 1 {
				cp.Authors += " et al."
			}
		}
		papers = append(papers, cp)
	}
	pj, _ := json.Marshal(papers)
	if err := u.st.FinishCountRun(id, "done", "", string(sum), string(pj)); err != nil {
		u.log.Printf("count %d: %v", id, err)
	}
}

// ---------- one run ----------

const papersShown = 200

type countRunData struct {
	Run     store.CountRun
	Summary *countSummary
	Show    string // "any", "all" or a keyword's index
	Label   string // what Show means, for the heading
	Papers  []countPaperRow
	Matched int // papers that fit Show, of which Papers holds the first papersShown
}

type countPaperRow struct {
	countPaper
	Existing *store.Paper
}

func (u *UI) countRunPage(w http.ResponseWriter, r *http.Request) {
	run, ok := u.countRunFromPath(w, r)
	if !ok {
		return
	}
	d := countRunData{Run: run, Summary: parseSummary(run.Summary), Show: r.URL.Query().Get("show")}
	if run.Status == "done" {
		var papers []countPaper
		if err := json.Unmarshal([]byte(run.Papers), &papers); err != nil {
			u.fail(w, fmt.Errorf("count %d: %w", run.ID, err))
			return
		}
		u.selectPapers(&d, papers)
	}
	u.render(w, r, "count_run", "count", "Count #"+strconv.FormatInt(run.ID, 10), d)
}

// selectPapers keeps the papers that mention the chosen keyword (or any,
// or all of them) and marks the ones already in the library.
func (u *UI) selectPapers(d *countRunData, papers []countPaper) {
	kws := d.Run.Keywords
	k := -1
	switch d.Show {
	case "all":
		d.Label = "all the keywords"
	default:
		if i, err := strconv.Atoi(d.Show); err == nil && i >= 0 && i < len(kws) {
			k, d.Label = i, kws[i]
		} else {
			d.Show, d.Label = "any", "any keyword"
			if len(kws) == 1 {
				d.Label = kws[0]
			}
		}
	}
	for _, p := range papers {
		if !p.Searched || len(p.Hits) != len(kws) {
			continue
		}
		anyHit, all := false, true
		for _, h := range p.Hits {
			anyHit, all = anyHit || h, all && h
		}
		fits := (k >= 0 && p.Hits[k]) || (k < 0 && d.Show == "all" && all) || (k < 0 && d.Show == "any" && anyHit)
		if !fits {
			continue
		}
		d.Matched++
		if len(d.Papers) == papersShown {
			continue
		}
		row := countPaperRow{countPaper: p}
		if p.DOI != "" {
			if same, err := u.st.PapersByDOI(p.DOI); err == nil && len(same) > 0 {
				row.Existing = &same[0]
			}
		}
		d.Papers = append(d.Papers, row)
	}
}

// countStatus is polled while a count runs. When it has finished, the page
// reloads to show the result.
func (u *UI) countStatus(w http.ResponseWriter, r *http.Request) {
	run, ok := u.countRunFromPath(w, r)
	if !ok {
		return
	}
	if run.Status != "running" {
		w.Header().Set("HX-Refresh", "true")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	u.partial(w, "count_run", "count_status", countRunData{Run: run})
}

func (u *UI) stopCount(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	u.counts.stop(id)
	// The runner records "stopped" as it ends; give it a moment so the
	// page that follows already says so.
	for i := 0; i < 20; i++ {
		if run, err := u.st.CountRunByID(id); err != nil || run.Status != "running" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	redirect(w, r, fmt.Sprintf("/count/%d", id))
}

func (u *UI) deleteCount(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return
	}
	u.counts.stop(id)
	if err := u.st.DeleteCountRun(id); err != nil {
		u.fail(w, err)
		return
	}
	redirect(w, r, withFlash("/count", fmt.Sprintf("Deleted count #%d.", id)))
}

// countCSV downloads a finished count as kensen count writes it. Abstracts
// are not kept, so the per-paper file has an empty abstract column.
func (u *UI) countCSV(w http.ResponseWriter, r *http.Request) {
	run, ok := u.countRunFromPath(w, r)
	if !ok {
		return
	}
	sum := parseSummary(run.Summary)
	if run.Status != "done" || sum == nil {
		http.Error(w, "this count has not finished", http.StatusConflict)
		return
	}
	res := count.Result{Query: run.Query, Keywords: run.Keywords, Found: sum.Found, Searched: sum.Searched, Rows: sum.Rows}
	which := "papers"
	if strings.HasSuffix(r.URL.Path, "/summary.csv") {
		which = "summary"
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="count-%d-%s.csv"`, run.ID, which))
	if which == "summary" {
		count.WriteSummary(w, res)
		return
	}
	var papers []countPaper
	json.Unmarshal([]byte(run.Papers), &papers)
	for _, p := range papers {
		res.Papers = append(res.Papers, count.Paper{
			Article: pubmed.Article{PMID: p.PMID, PMCID: p.PMCID, Year: p.Year, Title: p.Title, Journal: p.Journal, DOI: p.DOI},
			Source:  p.Source, Searched: p.Searched, Hits: p.Hits,
		})
	}
	count.WritePapers(w, res)
}

type countAdded struct {
	Paper store.Paper
	Added bool
	Err   string
}

// addCountPaper adds one of a count's papers to the library by PMID.
func (u *UI) addCountPaper(w http.ResponseWriter, r *http.Request) {
	pmid := strings.TrimSpace(r.FormValue("pmid"))
	d := countAdded{}
	if !pmidOnly.MatchString(pmid) {
		d.Err = "That is not a PMID."
	} else if p, added, err := u.paperForPMID(r.Context(), pmid); err != nil {
		d.Err = err.Error()
	} else {
		d.Paper, d.Added = p, added
	}
	u.partial(w, "count_run", "count_added", d)
}

func (u *UI) countRunFromPath(w http.ResponseWriter, r *http.Request) (store.CountRun, bool) {
	id, err := pathID(r)
	if err != nil {
		u.fail(w, err)
		return store.CountRun{}, false
	}
	run, err := u.st.CountRunByID(id)
	if err != nil {
		u.fail(w, err)
		return run, false
	}
	return run, true
}
