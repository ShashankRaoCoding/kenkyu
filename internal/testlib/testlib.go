// Package testlib opens throwaway libraries for tests.
package testlib

import (
	"path/filepath"
	"testing"

	"github.com/ShashankRaoCoding/kenrei/store"
)

// Open returns an empty library holding papers, closed when the test ends.
func Open(t *testing.T, papers ...store.Paper) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "lib.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	for _, p := range papers {
		if _, err := st.UpsertPaper(p); err != nil {
			t.Fatal(err)
		}
	}
	return st
}
