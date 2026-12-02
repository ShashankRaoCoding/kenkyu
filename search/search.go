// Package search turns a draft sentence into a ranked-retrieval query.
// Everything here is a pure function: no database, no randomness, so the
// same sentence always produces the same query and the same ranking.
//
// v0.1 ranking is SQLite FTS5 with BM25 (see store.Search). This package
// decides which words of the sentence take part.
package search

import (
	"html"
	"html/template"
	"regexp"
	"strings"
	"unicode"
)

// Query is a parsed draft sentence.
type Query struct {
	Sentence string   // what the user typed
	Terms    []string // the words that will be matched, in order, deduplicated
	Match    string   // the FTS5 MATCH expression built from Terms
}

var (
	// (Smith et al., 2020), (Smith and Jones, 2019; Doe, 2021a)
	authorYearCite = regexp.MustCompile(`\([^()]*\b(?:1[89]|20)\d{2}[a-z]?\b[^()]*\)`)
	// [12], [3, 4], [5-7], [8–10]
	numericCite = regexp.MustCompile(`\[\s*\d+(?:\s*[-–,]\s*\d+)*\s*\]`)
	etAl        = regexp.MustCompile(`(?i)\bet\s+al\.?`)
	// Pandoc keys, as written on the Write page: [@Smith2020; @Doe2019, p. 4], @Smith2020
	pandocGroup = regexp.MustCompile(`\[[^\[\]\n]*-?@[\w:.#$%&\-+?<>~/]+[^\[\]\n]*\]`)
	pandocKey   = regexp.MustCompile(`(^|[\s(])-?@[\w:.#$%&\-+?<>~/]*[\w#$%&+?<>~/]`)
)

// StripCitations removes in-text citations so they do not pollute matching.
func StripCitations(s string) string {
	s = pandocGroup.ReplaceAllString(s, " ")
	s = pandocKey.ReplaceAllString(s, "$1 ")
	s = authorYearCite.ReplaceAllString(s, " ")
	s = numericCite.ReplaceAllString(s, " ")
	s = etAl.ReplaceAllString(s, " ")
	return s
}

// Tokenize splits on anything that is not a letter or digit, the same way
// FTS5's unicode61 tokenizer does, and lower-cases.
func Tokenize(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// Parse builds a Query from a draft sentence.
func Parse(sentence string) Query {
	q := Query{Sentence: sentence}
	seen := map[string]bool{}
	for _, t := range Tokenize(StripCitations(sentence)) {
		if len([]rune(t)) < 2 || Stopwords[t] || seen[t] {
			continue
		}
		seen[t] = true
		q.Terms = append(q.Terms, t)
	}
	q.Match = MatchExpr(q.Terms)
	return q
}

// MatchExpr ORs the terms together, each quoted so FTS5 never reads them as
// operators (AND, NOT, NEAR, column filters...). BM25 then rewards claims
// that share more, and rarer, terms with the sentence.
func MatchExpr(terms []string) string {
	parts := make([]string, 0, len(terms))
	for _, t := range terms {
		parts = append(parts, `"`+strings.ReplaceAll(t, `"`, `""`)+`"`)
	}
	return strings.Join(parts, " OR ")
}

// HighlightHTML converts store.Hit.Highlight (matches wrapped in \x02 \x03)
// into safe HTML with <mark> tags.
func HighlightHTML(s string) template.HTML {
	s = html.EscapeString(s)
	s = strings.ReplaceAll(s, "\x02", "<mark>")
	s = strings.ReplaceAll(s, "\x03", "</mark>")
	return template.HTML(s)
}

// Stopwords are dropped from queries: common English function words plus a
// few that appear in almost every academic sentence.
var Stopwords = func() map[string]bool {
	words := `a about above after again against all also am an and any are as at be because been before being
	below between both but by can could did do does doing down during each either et etc few for from further
	had has have having he her here hers herself him himself his how however i if in into is it its itself
	just me more most my myself no nor not now of off on once only or other our ours ourselves out over own
	per same she should so some such than that the their theirs them themselves then there these they this
	those through thus to too under until up upon very via was we were what when where whether which while
	who whom why will with within without would you your yours yourself yourselves al eg ie may might must
	shall one two us therefore hence moreover furthermore although though yet`
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}()
