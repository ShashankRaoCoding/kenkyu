// Package challenge looks for evidence against a claim: the devil's
// advocate. It asks PubMed for papers that share the claim's words and say
// something negative ("no association", "failed to replicate", "contrary
// to"...), then reads each abstract and ranks the papers by the single
// sentence that most directly pushes back on the claim.
//
// Everything that decides the ranking is a pure function in this file, so
// every result can be explained: the sentence that put a paper on the list
// is shown, with the claim's words and the negative wording marked.
package challenge

import (
	"html"
	"html/template"
	"regexp"
	"sort"
	"strings"

	"github.com/ShashankRaoCoding/kensen/lookup"
	"github.com/ShashankRaoCoding/kensen/search"
)

// MaxTerms caps the claim words sent to PubMed. Longer claims are cut to
// their longest words, which tend to be the specific ones.
const MaxTerms = 6

// Terms picks the words of a claim that the PubMed query uses.
func Terms(claim string) []string {
	terms := search.Parse(claim).Terms
	if len(terms) <= MaxTerms {
		return terms
	}
	// Keep the longest words, then restore the claim's order.
	idx := make([]int, len(terms))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return len(terms[idx[a]]) > len(terms[idx[b]]) })
	keep := idx[:MaxTerms]
	sort.Ints(keep)
	out := make([]string, 0, MaxTerms)
	for _, i := range keep {
		out = append(out, terms[i])
	}
	return out
}

// queryCues narrow PubMed to abstracts that contain negative wording. They
// only filter; the ranking below reads the actual sentences.
var queryCues = []string{
	`"no association"`, `"not associated"`, `"no significant"`, `"no evidence"`,
	`"no effect"`, `"no difference"`, `"no correlation"`, `"no relationship"`,
	`"failed to"`, `"did not"`, `"does not"`, `"not support"`, `"not replicate"`,
	`inconsistent`, `contrary`, `conflicting`, `contradict*`, `refut*`,
}

// Query builds the PubMed search for a claim's terms. Strict mode needs
// every term (AND); broad mode needs any (OR) and relies on PubMed's Best
// Match ordering.
func Query(terms []string, broad bool) string {
	if len(terms) == 0 {
		return ""
	}
	op := " AND "
	if broad {
		op = " OR "
	}
	cues := make([]string, len(queryCues))
	for i, c := range queryCues {
		cues[i] = c + "[tiab]"
	}
	return "(" + strings.Join(terms, op) + ") AND (" + strings.Join(cues, " OR ") + ")"
}

// ---------- reading abstracts ----------

// Article is one PubMed record.
type Article struct {
	PMID     string
	Meta     lookup.Meta
	Abstract string
}

// Result is an article with the sentence that argues against the claim.
type Result struct {
	Article
	Rank     int      // position in PubMed's own ordering, from 1
	Evidence string   // the sentence, with \x02 \x03 around claim words and \x04 \x05 around negative wording
	Plain    string   // the same sentence without marks
	Cue      bool     // the sentence has negative wording
	Matched  []string // claim terms found in the sentence
}

// cues are the negative wordings looked for in each sentence. One
// alternation, matched case-insensitively at word boundaries.
var cueRe = regexp.MustCompile(`(?i)\b(?:` + strings.Join([]string{
	`no (?:significant |clear |strong |consistent )?(?:association|correlation|effect|difference|relationship|evidence|link|impact|benefit|improvement|change|increase|decrease)s?`,
	`not (?:significantly |consistently )?(?:associated|correlated|linked|related|supported|replicated|confirmed|observed|affected|improved?|differ(?:ent)?|predictive|required|necessary|sufficient)`,
	`(?:did|does|do|was|were|is|are|could|can|has|have|had)(?: not|n't)`,
	`cannot`, `failed to`, `fails? to`, `unable to`, `lack(?:s|ed)? of`, `absence of`,
	`contrary to`, `in contrast to`, `inconsistent with`, `conflicting`, `contradict\w*`,
	`refut\w*`, `disput\w*`, `challeng(?:e|es|ed|ing) (?:the|this|previous|prior|current)`,
	`neither`, `no longer`, `unrelated`, `independent of`, `null (?:result|finding|effect)s?`,
	`not replicat\w*`, `did not replicate`, `poor(?:ly)? (?:predict\w*|perform\w*|correlat\w*)`,
}, "|") + `)\b`)

// cueSpans finds negative wording in s, skipping "not only".
func cueSpans(s string) [][2]int {
	var out [][2]int
	for _, m := range cueRe.FindAllStringIndex(s, -1) {
		rest := strings.ToLower(s[m[1]:])
		if strings.HasPrefix(rest, " only") {
			continue
		}
		out = append(out, [2]int{m[0], m[1]})
	}
	return out
}

// Negative reports whether s contains negative wording, the same wording
// the ranking looks for ("no association", "did not", "contrary to"...).
func Negative(s string) bool { return len(cueSpans(s)) > 0 }

var wordRe = regexp.MustCompile(`[\p{L}\p{N}]+`)

// suffixes are stripped, longest first, so that word forms compare equal:
// regulate, regulates, regulation and regulatory all become "regulat".
var suffixes = []string{
	"ments", "ment", "ings", "ing", "ions", "ion", "ances", "ance", "ences", "ence",
	"ities", "ity", "ory", "ies", "ied", "ive", "ers", "er", "es", "ed", "ly", "al", "s", "e", "y",
}

// stem is a deliberately small stemmer: strip one suffix if at least four
// letters remain, then undo a doubled final consonant (inferred, infer).
func stem(w string) string {
	for _, suf := range suffixes {
		if strings.HasSuffix(w, suf) && len(w)-len(suf) >= 4 {
			w = w[:len(w)-len(suf)]
			break
		}
	}
	if n := len(w); n >= 5 && w[n-1] == w[n-2] && !strings.ContainsRune("aeiouls", rune(w[n-1])) {
		w = w[:n-1]
	}
	return w
}

// sameWord says whether a sentence word and a claim term are the same word
// up to its ending.
func sameWord(word, term string) bool { return word == term || stem(word) == stem(term) }

// termSpans finds the claim terms in s and which terms were found.
func termSpans(s string, terms []string) (spans [][2]int, found []string) {
	seen := map[string]bool{}
	for _, m := range wordRe.FindAllStringIndex(s, -1) {
		w := strings.ToLower(s[m[0]:m[1]])
		for _, t := range terms {
			if sameWord(w, t) {
				spans = append(spans, [2]int{m[0], m[1]})
				if !seen[t] {
					seen[t] = true
					found = append(found, t)
				}
				break
			}
		}
	}
	return spans, found
}

var sentenceEnd = regexp.MustCompile(`[.!?]\s+`)

// Sentences splits an abstract. Abbreviations can split a sentence early;
// that only shortens the evidence shown, it never hides a paper.
func Sentences(text string) []string {
	var out []string
	start := 0
	for _, m := range sentenceEnd.FindAllStringIndex(text, -1) {
		// Do not split inside "et al. " or "e.g. " or after a single capital.
		before := text[start:m[0]]
		if strings.HasSuffix(before, " al") || strings.HasSuffix(before, "e.g") || strings.HasSuffix(before, "i.e") ||
			strings.HasSuffix(before, " vs") || strings.HasSuffix(before, " Fig") || (len(before) >= 2 && before[len(before)-2] == ' ' && before[len(before)-1] >= 'A' && before[len(before)-1] <= 'Z') {
			continue
		}
		if s := strings.TrimSpace(text[start : m[0]+1]); s != "" {
			out = append(out, s)
		}
		start = m[1]
	}
	if s := strings.TrimSpace(text[start:]); s != "" {
		out = append(out, s)
	}
	return out
}

// mark wraps spans of s: terms in \x02 \x03, cues in \x04 \x05. Overlaps
// are resolved in favour of the cue.
func mark(s string, terms, cues [][2]int) string {
	kind := make([]byte, len(s)) // 0 none, 1 term, 2 cue
	for _, sp := range terms {
		for i := sp[0]; i < sp[1]; i++ {
			kind[i] = 1
		}
	}
	for _, sp := range cues {
		for i := sp[0]; i < sp[1]; i++ {
			kind[i] = 2
		}
	}
	var b strings.Builder
	var cur byte
	for i := 0; i < len(s); i++ {
		if kind[i] != cur {
			if cur == 1 {
				b.WriteByte('\x03')
			} else if cur == 2 {
				b.WriteByte('\x05')
			}
			if kind[i] == 1 {
				b.WriteByte('\x02')
			} else if kind[i] == 2 {
				b.WriteByte('\x04')
			}
			cur = kind[i]
		}
		b.WriteByte(s[i])
	}
	if cur == 1 {
		b.WriteByte('\x03')
	} else if cur == 2 {
		b.WriteByte('\x05')
	}
	return b.String()
}

// Best picks the sentence of an article that most directly argues against
// a claim with these terms: the most claim terms among sentences with
// negative wording, ties to the earlier sentence. The title counts as a
// sentence. Without any negative sentence it falls back to the sentence
// with the most claim terms, and Cue is false.
func Best(a Article, terms []string) Result {
	r := Result{Article: a}
	sents := append([]string{a.Meta.Title}, Sentences(a.Abstract)...)
	bestCue, bestAny := -1, -1
	var cueIdx, anyIdx int
	for i, s := range sents {
		_, found := termSpans(s, terms)
		if len(cueSpans(s)) > 0 && len(found) > bestCue {
			bestCue, cueIdx = len(found), i
		}
		if len(found) > bestAny {
			bestAny, anyIdx = len(found), i
		}
	}
	i := anyIdx
	if bestCue > 0 {
		i, r.Cue = cueIdx, true
	}
	if len(sents) == 0 {
		return r
	}
	s := sents[i]
	ts, found := termSpans(s, terms)
	var cs [][2]int
	if r.Cue {
		cs = cueSpans(s)
	}
	r.Plain, r.Matched, r.Evidence = s, found, mark(s, ts, cs)
	return r
}

// Rank orders articles: first those with a negative sentence that names
// claim terms (more terms first), then the rest; PubMed's order breaks ties.
func Rank(arts []Article, terms []string) []Result {
	out := make([]Result, len(arts))
	for i, a := range arts {
		out[i] = Best(a, terms)
		out[i].Rank = i + 1
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Cue != b.Cue {
			return a.Cue
		}
		if len(a.Matched) != len(b.Matched) {
			return len(a.Matched) > len(b.Matched)
		}
		return a.Rank < b.Rank
	})
	return out
}

// EvidenceHTML renders Result.Evidence safely: claim words as <mark>,
// negative wording as <strong class="cue">.
func EvidenceHTML(s string) template.HTML {
	s = html.EscapeString(s)
	s = strings.NewReplacer("\x02", "<mark>", "\x03", "</mark>", "\x04", `<strong class="cue">`, "\x05", "</strong>").Replace(s)
	return template.HTML(s)
}

// EvidenceANSI renders Result.Evidence for a terminal.
func EvidenceANSI(s string) string {
	return strings.NewReplacer("\x02", "\x1b[1m", "\x03", "\x1b[0m", "\x04", "\x1b[1;35m", "\x05", "\x1b[0m").Replace(s)
}
