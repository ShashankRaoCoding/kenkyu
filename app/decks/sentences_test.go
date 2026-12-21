package decks

import (
	"strings"
	"testing"
)

func TestSentences(t *testing.T) {
	got := sentences(`First claim [@Smith2020, p. 4]. Second one! (Third) starts here. e.g. not a split. 4 cells died.`)
	want := []string{"First claim [@Smith2020, p. 4].", "Second one!", "(Third) starts here. e.g. not a split.", "4 cells died."}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q", got)
	}
}
