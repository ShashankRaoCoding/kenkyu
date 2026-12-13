package bib

import (
	"regexp"
	"strings"
)

var accents = map[string]map[rune]string{
	`"`: {'a': "ä", 'o': "ö", 'u': "ü", 'e': "ë", 'i': "ï", 'A': "Ä", 'O': "Ö", 'U': "Ü"},
	`'`: {'a': "á", 'e': "é", 'i': "í", 'o': "ó", 'u': "ú", 'c': "ć", 'n': "ń", 's': "ś", 'E': "É", 'A': "Á"},
	"`": {'a': "à", 'e': "è", 'i': "ì", 'o': "ò", 'u': "ù", 'E': "È"},
	`^`: {'a': "â", 'e': "ê", 'i': "î", 'o': "ô", 'u': "û"},
	`~`: {'a': "ã", 'n': "ñ", 'o': "õ", 'N': "Ñ"},
	`c`: {'c': "ç", 'C': "Ç"},
	`v`: {'c': "č", 's': "š", 'z': "ž", 'r': "ř", 'e': "ě", 'C': "Č", 'S': "Š", 'Z': "Ž"},
}

var (
	accentRe  = regexp.MustCompile(`\\(?:([."'^~` + "`" + `])\{?|([cv])(?:\s+|\{))\\?([A-Za-z])\}?`)
	symbolRe  = regexp.MustCompile(`\\(?:(ss|o|O|ae|AE|aa|AA|l|L)\b(?:\{\})?\s?|([&%_$#]))`)
	commandRe = regexp.MustCompile(`\\[A-Za-z]+\*?\s*`)
	spaceRe   = regexp.MustCompile(`\s+`)
)

var symbols = map[string]string{
	"ss": "ß", "o": "ø", "O": "Ø", "ae": "æ", "AE": "Æ", "aa": "å", "AA": "Å", "l": "ł", "L": "Ł",
	"&": "&", "%": "%", "_": "_", "$": "$", "#": "#",
}

// Clean turns a BibTeX field into plain text: common accents become
// Unicode, other commands and protective braces are dropped, whitespace is
// collapsed.
func Clean(s string) string {
	s = accentRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := accentRe.FindStringSubmatch(m)
		mark := sub[1] + sub[2]
		if table, ok := accents[mark]; ok {
			if out, ok := table[rune(sub[3][0])]; ok {
				return out
			}
		}
		return sub[3]
	})
	s = symbolRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := symbolRe.FindStringSubmatch(m)
		return symbols[sub[1]+sub[2]]
	})
	s = commandRe.ReplaceAllString(s, "")
	s = strings.NewReplacer("{", "", "}", "", "~", " ", "--", "–").Replace(s)
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

// Author is one name from an author list.
type Author struct{ Family, Given string }

// Authors splits "Smith, John and Doe, Jane and {World Health Organization}".
func Authors(field string) []Author {
	var out []Author
	for _, raw := range splitAnd(field) {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if strings.HasPrefix(name, "{") && strings.HasSuffix(name, "}") && strings.Count(name, "{") == 1 {
			out = append(out, Author{Family: Clean(name)}) // corporate author
			continue
		}
		name = Clean(name)
		if i := strings.Index(name, ","); i >= 0 {
			out = append(out, Author{Family: strings.TrimSpace(name[:i]), Given: strings.TrimSpace(name[i+1:])})
			continue
		}
		parts := strings.Fields(name)
		if len(parts) == 1 {
			out = append(out, Author{Family: parts[0]})
			continue
		}
		out = append(out, Author{Family: parts[len(parts)-1], Given: strings.Join(parts[:len(parts)-1], " ")})
	}
	return out
}

// splitAnd splits on " and " outside braces.
func splitAnd(s string) []string {
	var parts []string
	depth, last := 0, 0
	lower := strings.ToLower(s)
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
		}
		if depth == 0 && i+5 <= len(s) && lower[i:i+5] == " and " {
			parts = append(parts, s[last:i])
			last = i + 5
			i += 4
		}
	}
	return append(parts, s[last:])
}

// FormatAuthors renders "Smith, J.; Doe, J." for storage and display.
func FormatAuthors(as []Author) string {
	names := make([]string, 0, len(as))
	for _, a := range as {
		if a.Given == "" {
			names = append(names, a.Family)
			continue
		}
		names = append(names, a.Family+", "+a.Given)
	}
	return strings.Join(names, "; ")
}

var doiPrefix = regexp.MustCompile(`(?i)^(?:https?://(?:dx\.)?doi\.org/|doi:\s*)`)

// NormaliseDOI lower-cases a DOI and strips URL or "doi:" prefixes.
func NormaliseDOI(s string) string {
	s = strings.TrimSpace(Clean(s))
	s = doiPrefix.ReplaceAllString(s, "")
	return strings.ToLower(s)
}
