package cite

import (
	"reflect"
	"testing"
)

func TestRenderGroupsNumeric(t *testing.T) {
	// Lee2018 first appears in the second group, after a missing key, so it
	// is number 2: missing papers use up no number.
	got := style(t, "vancouver").RenderGroups([]string{"@Smith2020", "@Nope; @Lee2018", "@Smith2020; @Doe2019"}, lib)
	if want := []string{"[1]", "[2,Nope]", "[1,3]"}; !reflect.DeepEqual(got.InText, want) {
		t.Errorf("in-text: got %q, want %q", got.InText, want)
	}
	if want := []string{"Smith2020", "Lee2018", "Doe2019"}; !reflect.DeepEqual(got.Order, want) {
		t.Errorf("order: got %q, want %q", got.Order, want)
	}
	if got.Refs["Doe2019"].Num != 3 || got.Refs["Smith2020"].Num != 1 {
		t.Errorf("numbers: %+v", got.Refs)
	}
	if want := []string{"Nope"}; !reflect.DeepEqual(got.Missing, want) {
		t.Errorf("missing: got %q", got.Missing)
	}
	if !got.Style.Numeric || got.Style.Key != "vancouver" {
		t.Errorf("style info: %+v", got.Style)
	}
}

func TestRenderGroupsAuthorDate(t *testing.T) {
	got := style(t, "apa").RenderGroups([]string{"@Smith2020", "@Lee2018; @Doe2019", "not a citation"}, lib)
	if want := []string{"(Smith, 2020)", "(Lee et al., 2018; Doe & Roe, 2019)", "[not a citation]"}; !reflect.DeepEqual(got.InText, want) {
		t.Errorf("in-text: got %q, want %q", got.InText, want)
	}
	// Author-date lists go by first author: Doe, Lee, Smith.
	if want := []string{"Doe2019", "Lee2018", "Smith2020"}; !reflect.DeepEqual(got.Order, want) {
		t.Errorf("order: got %q, want %q", got.Order, want)
	}
	if got.Refs["Doe2019"].Num != 0 {
		t.Errorf("author-date entries carry no number: %+v", got.Refs["Doe2019"])
	}
	if len(got.Missing) != 0 {
		t.Errorf("missing: %q", got.Missing)
	}
}

func TestRenderGroupsEmpty(t *testing.T) {
	got := style(t, "nlm").RenderGroups(nil, lib)
	if got.InText == nil || got.Order == nil || got.Missing == nil || got.Refs == nil {
		t.Errorf("empty result should encode as empty lists, not null: %+v", got)
	}
}
