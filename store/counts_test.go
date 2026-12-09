package store

import (
	"reflect"
	"testing"
)

func TestCountRuns(t *testing.T) {
	st := open(t)
	id, err := st.CreateCountRun("drosophila", []string{"RNAi", "screen*"}, true, "methods-only")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CountRunProgress(id, "read 200/400"); err != nil {
		t.Fatal(err)
	}
	c, err := st.CountRunByID(id)
	if err != nil || c.Status != "running" || c.Progress != "read 200/400" || !c.IncludeTitle || c.Mode != "methods-only" ||
		!reflect.DeepEqual(c.Keywords, []string{"RNAi", "screen*"}) {
		t.Fatalf("running: %+v %v", c, err)
	}

	if err := st.FinishCountRun(id, "done", "", `{"rows":1}`, `[{"pmid":"1"}]`); err != nil {
		t.Fatal(err)
	}
	// Progress no longer changes once a run has finished.
	st.CountRunProgress(id, "late line")
	c, _ = st.CountRunByID(id)
	if c.Status != "done" || c.Papers != `[{"pmid":"1"}]` || c.Progress != "read 200/400" || c.FinishedAt == "" {
		t.Errorf("done: %+v", c)
	}
	list, err := st.CountRuns()
	if err != nil || len(list) != 1 || list[0].Summary != `{"rows":1}` || list[0].Papers != "" {
		t.Errorf("list leaves out papers: %+v %v", list, err)
	}

	// A run left going when kensen stopped is marked stopped at start-up.
	id2, _ := st.CreateCountRun("x", []string{"y"}, false, "")
	if err := st.StopRunningCounts(); err != nil {
		t.Fatal(err)
	}
	if c, _ := st.CountRunByID(id2); c.Status != "stopped" || c.Error == "" || c.Mode != "abstract" {
		t.Errorf("interrupted: %+v", c)
	}
	if c, _ := st.CountRunByID(id); c.Status != "done" {
		t.Errorf("finished runs are left alone: %+v", c)
	}

	if err := st.DeleteCountRun(id); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CountRunByID(id); err != ErrNotFound {
		t.Errorf("after delete: %v", err)
	}
}
