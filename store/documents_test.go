package store

import (
	"errors"
	"testing"
)

func TestDocuments(t *testing.T) {
	st := open(t)
	id, err := st.CreateDocument("  ")
	if err != nil {
		t.Fatal(err)
	}
	d, err := st.DocumentByID(id)
	if err != nil || d.Title != "Untitled" || d.Body != "" {
		t.Fatalf("new: %+v %v", d, err)
	}
	d.Title, d.Body = "Chapter 2", "GRNs help [@A2020]."
	if err := st.SaveDocument(d); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.DocumentByID(id); got.Body != d.Body || got.Title != "Chapter 2" {
		t.Errorf("saved: %+v", got)
	}
	list, err := st.Documents()
	if err != nil || len(list) != 1 || list[0].Body != "" || list[0].Title != "Chapter 2" {
		t.Errorf("list: %+v %v", list, err)
	}
	if err := st.SaveDocument(Document{ID: 999}); !errors.Is(err, ErrNotFound) {
		t.Errorf("save missing: %v", err)
	}
	if err := st.DeleteDocument(id); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DocumentByID(id); !errors.Is(err, ErrNotFound) {
		t.Errorf("after delete: %v", err)
	}
}
