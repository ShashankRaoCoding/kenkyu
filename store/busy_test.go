package store

import (
	"path/filepath"
	"sync"
	"testing"
)

// The Write page saves a draft, searches and runs its argument checks over
// separate connections. When they overlap, one waits for the other instead of
// failing with "database is locked".
func TestSavingWhileSearching(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "lib.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, err := st.CreateDocument("Draft")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	repeat := func(what string, f func() error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				if err := f(); err != nil {
					t.Errorf("%s: %v", what, err)
					return
				}
			}
		}()
	}
	repeat("save", func() error { return st.SaveDocument(Document{ID: id, Title: "Draft", Body: "Text."}) })
	for range 3 {
		repeat("search", func() error { _, err := st.Search(`"gene"`, 10); return err })
	}
	wg.Wait()
}
