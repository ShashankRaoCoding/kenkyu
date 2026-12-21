package docx

import (
	"regexp"
	"strings"
	"unicode"
)

const placeholderBase = ''

var (
	authorYearParen = regexp.MustCompile(`\(([^()]*\b(?:1[89]|20)\d{2}[a-z]?\b[^()]*)\)`)
	numericBracket  = regexp.MustCompile(`\[\s*\d+(?:\s*[-–,]\s*\d+)*\s*\]`)
	yearRe          = regexp.MustCompile(`\b((?:1[89]|20)\d{2})[a-z]?\b`)
	surnameRe       = regexp.MustCompile(`\p{Lu}[\p{L}'’\-]+`)
	trailingAuthor  = regexp.MustCompile(`(\p{Lu}[\p{L}'’\-]+)(?:\s+et\s+al\.?|\s+(?:and|&)\s+\p{Lu}[\p{L}'’\-]+)?\s*$`)
	onlyYears       = regexp.MustCompile(`^[\s,]*(?:(?:1[89]|20)\d{2}[a-z]?[\s,]*)+$`)
	spaceRe         = regexp.MustCompile(`\s+`)
	spaceBeforeP    = regexp.MustCompile(`\s+([.,;:!?])`)
	emptyParens     = regexp.MustCompile(`\(\s*\)|\[\s*\]`)
)

var notSurnames = map[string]bool{"See": true, "In": true, "For": true, "Cf": true, "Reviewed": true, "Table": true, "Figure": true, "Fig": true}

func sentences(paraNo int, segs []segment) []Sentence {
	var b strings.Builder
	var cites []Citation
	for _, s := range segs {
		if s.cite != nil {
			b.WriteRune(placeholderBase + rune(len(cites)))
			cites = append(cites, *s.cite)
			continue
		}
		b.WriteString(s.text)
	}
	var out []Sentence
	for _, raw := range splitSentences(b.String()) {
		if s, ok := buildSentence(paraNo, raw, cites); ok {
			out = append(out, s)
		}
	}
	return out
}

func isPlaceholder(r rune) bool { return r >= placeholderBase && r < placeholderBase+6000 }

var abbreviations = map[string]bool{
	"al": true, "e.g": true, "i.e": true, "eg": true, "ie": true, "fig": true, "figs": true, "eq": true,
	"vs": true, "cf": true, "approx": true, "ca": true, "dr": true, "prof": true, "no": true, "vol": true,
	"pp": true, "p": true, "ref": true, "refs": true, "resp": true, "sp": true, "spp": true, "etc": true,
	"mr": true, "mrs": true, "ms": true, "st": true, "ch": true, "sec": true, "suppl": true,
}

// splitSentences splits on . ! ? followed by space and a non-lowercase
// letter, keeping a citation that sits just after the full stop with the
// sentence before it.
func splitSentences(s string) []string {
	rs := []rune(s)
	var out []string
	start := 0
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if r != '.' && r != '!' && r != '?' {
			continue
		}
		if r == '.' && isAbbrev(rs[start:i]) {
			continue
		}
		if r == '.' && i+1 < len(rs) && unicode.IsDigit(rs[i+1]) {
			continue // 3.5
		}
		j := i + 1
		for j < len(rs) && (isPlaceholder(rs[j]) || strings.ContainsRune(`"'”’)]`, rs[j])) {
			j++
		}
		k := j
		for k < len(rs) && unicode.IsSpace(rs[k]) {
			k++
		}
		if k < len(rs) && (k == j || unicode.IsLower(rs[k])) {
			continue
		}
		out = append(out, string(rs[start:j]))
		start = k
		i = k - 1
	}
	if start < len(rs) {
		out = append(out, string(rs[start:]))
	}
	return out
}

func isAbbrev(before []rune) bool {
	k := len(before)
	j := k
	for j > 0 && (unicode.IsLetter(before[j-1]) || before[j-1] == '.') {
		j--
	}
	w := strings.ToLower(string(before[j:k]))
	if abbreviations[w] {
		return true
	}
	// single capital initial: "J. Smith"
	return k-j == 1 && unicode.IsUpper(before[j])
}

func buildSentence(paraNo int, raw string, cites []Citation) (Sentence, bool) {
	var used []Citation
	var orig strings.Builder
	for _, r := range raw {
		if isPlaceholder(r) {
			c := cites[r-placeholderBase]
			used = append(used, c)
			orig.WriteString(c.Text)
			continue
		}
		orig.WriteRune(r)
	}
	claim := strings.Map(func(r rune) rune {
		if isPlaceholder(r) {
			return ' '
		}
		return r
	}, raw)

	// plain-text author-year citations
	var kept strings.Builder
	last := 0
	for _, m := range authorYearParen.FindAllStringSubmatchIndex(claim, -1) {
		items := textItems(claim[m[2]:m[3]], claim[:m[0]])
		if len(items) == 0 {
			continue // "(between 1990 and 2000)" is prose, not a citation
		}
		used = append(used, Citation{Text: claim[m[0]:m[1]], Source: "text", Items: items})
		kept.WriteString(claim[last:m[0]])
		kept.WriteString(" ")
		last = m[1]
	}
	kept.WriteString(claim[last:])
	claim = kept.String()
	for _, m := range numericBracket.FindAllString(claim, -1) {
		used = append(used, Citation{Text: m, Source: "numeric"})
	}
	claim = numericBracket.ReplaceAllString(claim, " ")

	if len(used) == 0 {
		return Sentence{}, false
	}
	return Sentence{
		Paragraph: paraNo,
		Original:  tidy(orig.String()),
		Claim:     tidy(claim),
		Citations: used,
	}, true
}

// textItems reads "Smith et al., 2020; Doe and Roe, 2019a, 2021". If a part
// has a year but no name (narrative "Smith et al. (2020)"), the name is
// taken from the text just before the parenthesis.
func textItems(inner, before string) []Item {
	var out []Item
	for _, part := range strings.Split(inner, ";") {
		years := yearRe.FindAllStringSubmatch(part, -1)
		if len(years) == 0 {
			continue
		}
		family := ""
		for _, w := range surnameRe.FindAllString(part, -1) {
			if !notSurnames[strings.TrimSuffix(w, ".")] {
				family = w
				break
			}
		}
		if family == "" && before != "" && onlyYears.MatchString(part) {
			if m := trailingAuthor.FindStringSubmatch(before); m != nil {
				family = m[1]
			}
		}
		if family == "" {
			continue
		}
		for _, y := range years {
			out = append(out, Item{Family: family, Year: y[1]})
		}
	}
	return out
}

func tidy(s string) string {
	s = emptyParens.ReplaceAllString(s, " ")
	s = spaceRe.ReplaceAllString(s, " ")
	s = spaceBeforeP.ReplaceAllString(s, "$1")
	return strings.TrimSpace(s)
}
