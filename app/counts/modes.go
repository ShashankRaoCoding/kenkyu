package counts

import (
	"github.com/ShashankRaoCoding/kenrei/count"
)

// Mode is a choice of what a count searches.
type Mode struct{ Value, Label, Help string }

// DefaultMode is the mode the form starts on.
const DefaultMode = "abstract"

// Modes are the Count page's choices, in order.
var Modes = []Mode{
	{DefaultMode, "Abstracts", "Every paper with an abstract."},
	{"fulltext", "Full text where available", "Open-access full text from PubMed Central, abstracts for the rest. Mixed, so shares are diluted."},
	{"fulltext-only", "Full text only", "Only papers with open-access full text. Counts mentions anywhere, including introductions citing other work."},
	{"methods-only", "Methods sections only", "Only the Methods of open-access papers: a hit means the paper used it."},
}

// ModeLabel is a mode's name on the page.
func ModeLabel(mode string) string {
	for _, m := range Modes {
		if m.Value == mode {
			return m.Label
		}
	}
	return mode
}

// ValidMode reports whether mode is one of Modes.
func ValidMode(mode string) bool {
	for _, m := range Modes {
		if m.Value == mode {
			return true
		}
	}
	return false
}

// options is what package count needs to run a count in this mode.
func options(query string, keywords []string, includeTitle bool, mode string) count.Options {
	return count.Options{
		Query: query, Keywords: keywords, IncludeTitle: includeTitle,
		FullText:     mode == "fulltext",
		FullTextOnly: mode == "fulltext-only",
		MethodsOnly:  mode == "methods-only",
	}
}
