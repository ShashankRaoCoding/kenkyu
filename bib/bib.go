// Package bib reads BibTeX files such as the ones Mendeley exports.
// It handles braces and quotes (nested), @string macros and # concatenation,
// and skips @comment and @preamble blocks.
package bib

import (
	"fmt"
	"strings"
	"unicode"
)

// Entry is one BibTeX record. Field names are lower-cased.
type Entry struct {
	Type   string // article, book, ...
	Key    string // citekey
	Fields map[string]string
	Line   int
}

func (e Entry) Get(name string) string { return e.Fields[strings.ToLower(name)] }

// ParseError reports a malformed entry; parsing continues after it.
type ParseError struct {
	Line int
	Msg  string
}

func (e ParseError) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

type parser struct {
	src     []rune
	pos     int
	line    int
	strings map[string]string
}

// Parse returns every entry it can read and an error per malformed entry.
func Parse(src string) ([]Entry, []error) {
	p := &parser{src: []rune(src), line: 1, strings: map[string]string{
		"jan": "January", "feb": "February", "mar": "March", "apr": "April", "may": "May", "jun": "June",
		"jul": "July", "aug": "August", "sep": "September", "oct": "October", "nov": "November", "dec": "December",
	}}
	var entries []Entry
	var errs []error
	for {
		if !p.skipTo('@') {
			break
		}
		start := p.line
		p.pos++ // '@'
		typ := strings.ToLower(p.ident())
		p.ws()
		if p.eof() {
			break
		}
		open := p.peek()
		if open != '{' && open != '(' {
			continue // e.g. an email address in a comment
		}
		closer := '}'
		if open == '(' {
			closer = ')'
		}
		p.next()
		switch typ {
		case "comment", "preamble":
			p.skipBalanced(open, closer)
			continue
		case "string":
			p.ws()
			name := strings.ToLower(p.ident())
			p.ws()
			if p.peek() == '=' {
				p.next()
				v, err := p.value()
				if err != nil {
					errs = append(errs, ParseError{start, err.Error()})
				}
				p.strings[name] = v
			}
			p.skipBalanced(open, closer)
			continue
		}
		e, err := p.entry(typ, closer)
		e.Line = start
		if err != nil {
			errs = append(errs, ParseError{start, err.Error()})
			p.skipBalanced(open, closer)
			continue
		}
		entries = append(entries, e)
	}
	return entries, errs
}

func (p *parser) eof() bool { return p.pos >= len(p.src) }

func (p *parser) peek() rune {
	if p.eof() {
		return 0
	}
	return p.src[p.pos]
}

func (p *parser) next() rune {
	r := p.src[p.pos]
	p.pos++
	if r == '\n' {
		p.line++
	}
	return r
}

func (p *parser) ws() {
	for !p.eof() && unicode.IsSpace(p.peek()) {
		p.next()
	}
}

func (p *parser) skipTo(r rune) bool {
	for !p.eof() {
		if p.peek() == r {
			return true
		}
		p.next()
	}
	return false
}

// skipBalanced moves past the closer of a block we are inside.
func (p *parser) skipBalanced(open, closer rune) {
	depth := 1
	for !p.eof() && depth > 0 {
		switch p.next() {
		case open:
			depth++
		case closer:
			depth--
		}
	}
}

func (p *parser) ident() string {
	var b strings.Builder
	for !p.eof() {
		r := p.peek()
		if unicode.IsSpace(r) || strings.ContainsRune("{}(),=#\"", r) {
			break
		}
		b.WriteRune(p.next())
	}
	return b.String()
}

func (p *parser) entry(typ string, closer rune) (Entry, error) {
	e := Entry{Type: typ, Fields: map[string]string{}}
	p.ws()
	var key strings.Builder
	depth := 0
	for !p.eof() && (depth > 0 || (p.peek() != ',' && p.peek() != closer)) {
		r := p.next()
		switch r {
		case '{':
			depth++
		case '}':
			depth--
		}
		if !unicode.IsSpace(r) {
			key.WriteRune(r)
		}
	}
	e.Key = key.String()
	if e.Key == "" {
		return e, fmt.Errorf("@%s entry without a citekey", typ)
	}
	for {
		p.ws()
		if p.eof() {
			return e, fmt.Errorf("entry %s is not closed", e.Key)
		}
		switch p.peek() {
		case closer:
			p.next()
			return e, nil
		case ',':
			p.next()
			continue
		}
		name := strings.ToLower(p.ident())
		if name == "" {
			return e, fmt.Errorf("entry %s: unexpected %q", e.Key, p.peek())
		}
		p.ws()
		if p.eof() || p.peek() != '=' {
			return e, fmt.Errorf("entry %s: field %s has no '='", e.Key, name)
		}
		p.next()
		v, err := p.value()
		if err != nil {
			return e, fmt.Errorf("entry %s, field %s: %w", e.Key, name, err)
		}
		e.Fields[name] = v
	}
}

// value reads `{...}`, `"..."`, a number or a macro name, joined by '#'.
func (p *parser) value() (string, error) {
	var out strings.Builder
	for {
		p.ws()
		if p.eof() {
			return "", fmt.Errorf("unexpected end of file")
		}
		switch r := p.peek(); {
		case r == '{':
			p.next()
			s, err := p.until('}')
			if err != nil {
				return "", err
			}
			out.WriteString(s)
		case r == '"':
			p.next()
			s, err := p.until('"')
			if err != nil {
				return "", err
			}
			out.WriteString(s)
		default:
			id := p.ident()
			if id == "" {
				return "", fmt.Errorf("missing value")
			}
			if v, ok := p.strings[strings.ToLower(id)]; ok {
				out.WriteString(v)
			} else {
				out.WriteString(id)
			}
		}
		p.ws()
		if p.peek() != '#' {
			return out.String(), nil
		}
		p.next()
	}
}

// until reads up to an unnested terminator, keeping inner braces.
func (p *parser) until(term rune) (string, error) {
	var b strings.Builder
	depth := 0
	for !p.eof() {
		r := p.next()
		switch {
		case r == '\\' && !p.eof():
			b.WriteRune(r)
			b.WriteRune(p.next())
			continue
		case r == '{':
			depth++
		case r == '}' && depth > 0:
			depth--
		case r == term && depth == 0:
			return b.String(), nil
		case r == '}' && depth == 0:
			return "", fmt.Errorf("unbalanced '}'")
		}
		b.WriteRune(r)
	}
	return "", fmt.Errorf("unterminated value")
}
