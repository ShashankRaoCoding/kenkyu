package decks

import "strings"

// sentences splits text after ., ! or ? followed by a space and a capital
// letter, a digit or an opening bracket, never inside [ ] (citations hold
// full stops, as in "[@Smith2020, p. 4]").
func sentences(text string) []string {
	var out []string
	rs := []rune(text)
	start, depth := 0, 0
	for i := 0; i < len(rs); i++ {
		switch rs[i] {
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		case '.', '!', '?':
			if depth == 0 && i+2 < len(rs) && rs[i+1] == ' ' {
				n := rs[i+2]
				if (n >= 'A' && n <= 'Z') || (n >= '0' && n <= '9') || n == '(' || n == '[' || n == '"' {
					out = append(out, strings.TrimSpace(string(rs[start:i+1])))
					start = i + 2
				}
			}
		}
	}
	if s := strings.TrimSpace(string(rs[start:])); s != "" {
		out = append(out, s)
	}
	return out
}
