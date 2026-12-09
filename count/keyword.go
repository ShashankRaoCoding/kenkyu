// Keyword matching, from kazu: keywords become case-insensitive regexps.
package count

import (
	"regexp"
	"strings"
	"unicode"
)

var sep = regexp.MustCompile(`[\s-]+`)

// compileKeyword converts a keyword:
//
//	RNAi              whole word, any case
//	loss of function  spaces and hyphens interchangeable
//	screen*           * matches any word characters
//	re:CRISPR|Cas9    raw Go (RE2) regexp, case-insensitive
func compileKeyword(kw string) (*regexp.Regexp, error) {
	if strings.HasPrefix(kw, "re:") {
		return regexp.Compile("(?i)" + kw[3:])
	}
	kw = strings.TrimSpace(kw)
	parts := sep.Split(kw, -1)
	for i, p := range parts {
		parts[i] = strings.ReplaceAll(regexp.QuoteMeta(p), `\*`, `\w*`)
	}
	body := strings.Join(parts, `[\s-]+`)
	if isWord(firstRune(kw)) {
		body = `\b` + body
	}
	if isWord(lastRune(kw)) {
		body += `\b`
	}
	return regexp.Compile("(?i)" + body)
}

func isWord(r rune) bool {
	return r == '_' || r == '*' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

func lastRune(s string) rune {
	r := []rune(s)
	if len(r) == 0 {
		return 0
	}
	return r[len(r)-1]
}
