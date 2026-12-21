// Package counts runs keyword counts for the Count page. A count reads
// PubMed for minutes, so it runs in the background and the page follows its
// progress. Finished counts are kept in the library, without abstracts, so
// their papers can be added later.
package counts

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/ShashankRaoCoding/kenrei/app/problem"
	"github.com/ShashankRaoCoding/kenrei/count"
	"github.com/ShashankRaoCoding/kenrei/pubmed"
	"github.com/ShashankRaoCoding/kenrei/store"
)

// Runner starts and stops counts.
type Runner struct {
	st     *store.Store
	client *pubmed.Client
	log    *log.Logger
	jobs   jobs
}

// NewRunner makes a Runner that keeps its counts in st.
func NewRunner(st *store.Store, client *pubmed.Client, logger *log.Logger) *Runner {
	return &Runner{st: st, client: client, log: logger}
}

// Start checks a count, starts it in the background and returns its id.
// keywords holds one keyword per line.
func (r *Runner) Start(query, keywords string, includeTitle bool, mode string) (int64, error) {
	kws, _, err := count.Compile(lines(keywords))
	switch {
	case !ValidMode(mode):
		return 0, problem.New(problem.Invalid, "Choose what to search.")
	case query == "":
		return 0, problem.New(problem.Invalid, "Give a PubMed query.")
	case err != nil:
		return 0, problem.New(problem.Invalid, "%v.", err)
	}
	id, err := r.st.CreateCountRun(query, kws, includeTitle, mode)
	if err != nil {
		return 0, err
	}
	go r.run(r.jobs.start(id), id, options(query, kws, includeTitle, mode))
	return id, nil
}

// lines reads one keyword per line, so keywords may hold spaces.
func lines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func (r *Runner) run(ctx context.Context, id int64, o count.Options) {
	defer r.jobs.done(id)
	progress := func(f string, a ...any) { r.st.CountRunProgress(id, fmt.Sprintf(f, a...)) }
	res, err := count.Run(ctx, r.client, o, progress)
	switch {
	case ctx.Err() != nil && err != nil:
		err = r.st.FinishCountRun(id, "stopped", "Stopped.", "", "")
	case err != nil:
		err = r.st.FinishCountRun(id, "failed", err.Error(), "", "")
	default:
		summary, _ := json.Marshal(summarise(res))
		papers, _ := json.Marshal(papersOf(res))
		err = r.st.FinishCountRun(id, "done", "", string(summary), string(papers))
	}
	if err != nil {
		r.log.Printf("count %d: %v", id, err)
	}
}

// Stop ends a count. The count records "stopped" as it ends, so Stop waits a
// moment (at most a second) for the page that follows to say so already.
func (r *Runner) Stop(id int64) {
	r.jobs.stop(id)
	for i := 0; i < 20; i++ {
		if run, err := r.st.CountRunByID(id); err != nil || run.Status != "running" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Delete stops a count if it is running and forgets it.
func (r *Runner) Delete(id int64) error {
	r.jobs.stop(id)
	return r.st.DeleteCountRun(id)
}

// Reset marks counts that an earlier kenrei left running as stopped. Call it
// at start-up, when none can be running.
func Reset(st *store.Store) error { return st.StopRunningCounts() }
