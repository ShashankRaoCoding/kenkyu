package cite

import (
	"strconv"
	"strings"
)

// ---------- APA (7th edition, author–date) ----------

var apa = Style{
	Key: "apa", Name: "APA",
	group: func(s Style, items []Item, refs map[string]Ref, _ map[string]int) string {
		parts := make([]string, 0, len(items))
		for _, it := range items {
			r, ok := refs[it.Key]
			switch {
			case ok && it.SuppressAuthor:
				parts = append(parts, year(r.Year))
			case ok:
				parts = append(parts, apaInText(r.Authors)+", "+year(r.Year))
			case it.SuppressAuthor:
				parts = append(parts, "n.d.")
			default:
				parts = append(parts, it.Key)
			}
		}
		return "(" + strings.Join(parts, "; ") + ")"
	},
	bare: func(_ Style, it Item, r Ref, ok bool, _ int) string {
		switch {
		case it.SuppressAuthor && ok:
			return year(r.Year)
		case it.SuppressAuthor:
			return "n.d."
		case ok:
			return apaInText(r.Authors) + " (" + year(r.Year) + ")"
		}
		return it.Key
	},
	entry: func(r Ref, _ int) []Run {
		head := apaAuthors(r.Authors) + " (" + year(r.Year) + "). "
		if r.Title != "" {
			head += r.Title + "."
		}
		tail := ""
		if d := doiOf(r.DOI); d != "" {
			tail = " https://doi.org/" + d
		}
		if r.Venue == "" {
			return []Run{{Text: strings.TrimSpace(head + tail)}}
		}
		return runs(head+" ", r.Venue, strings.TrimRight("."+tail, " "))
	},
}

// apaInText: Smith; Smith & Doe; Smith et al.
func apaInText(authors string) string {
	names := Names(authors)
	switch len(names) {
	case 0:
		return "Unknown author"
	case 1:
		return Family(names[0])
	case 2:
		return Family(names[0]) + " & " + Family(names[1])
	}
	return Family(names[0]) + " et al."
}

// apaAuthors: Smith, J. A., Doe, B., & Lee, C.
func apaAuthors(authors string) string {
	names := Names(authors)
	if len(names) == 0 {
		return "Unknown author"
	}
	out := make([]string, 0, len(names))
	for _, name := range names {
		fam, given, ok := strings.Cut(name, ",")
		fam, given = strings.TrimSpace(fam), strings.TrimSpace(given)
		if !ok || given == "" {
			out = append(out, strings.TrimSpace(name))
			continue
		}
		var in strings.Builder
		for _, part := range strings.Fields(given) {
			if part = strings.Trim(part, ".- "); part != "" {
				in.WriteString(string([]rune(part)[:1]) + ". ")
			}
		}
		out = append(out, fam+", "+strings.TrimSpace(in.String()))
	}
	switch len(out) {
	case 1:
		return out[0]
	case 2:
		return out[0] + " & " + out[1]
	}
	return strings.Join(out[:len(out)-1], ", ") + ", & " + out[len(out)-1]
}

// ---------- Harvard (Cite Them Right) ----------

var harvard = Style{
	Key: "harvard", Name: "Harvard",
	group: func(s Style, items []Item, refs map[string]Ref, _ map[string]int) string {
		parts := make([]string, 0, len(items))
		for _, it := range items {
			r, ok := refs[it.Key]
			switch {
			case ok && it.SuppressAuthor:
				parts = append(parts, year(r.Year))
			case ok:
				parts = append(parts, harvardInText(r.Authors)+", "+year(r.Year))
			case it.SuppressAuthor:
				parts = append(parts, "n.d.")
			default:
				parts = append(parts, it.Key)
			}
		}
		return "(" + strings.Join(parts, "; ") + ")"
	},
	bare: func(_ Style, it Item, r Ref, ok bool, _ int) string {
		switch {
		case it.SuppressAuthor && ok:
			return year(r.Year)
		case it.SuppressAuthor:
			return "n.d."
		case ok:
			return harvardInText(r.Authors) + " (" + year(r.Year) + ")"
		}
		return it.Key
	},
	entry: func(r Ref, _ int) []Run {
		names := Names(r.Authors)
		list := make([]string, 0, len(names))
		for _, n := range names {
			fam, in := split(n, ".")
			if in != "" {
				fam += ", " + in
			}
			list = append(list, fam)
		}
		head := joinAnd(list, " and ")
		if head == "" {
			head = "Unknown author"
		}
		head += " (" + year(r.Year) + ") "
		if r.Title != "" {
			head += "‘" + r.Title + "’"
			if r.Venue != "" {
				head += ", "
			} else {
				head += "."
			}
		}
		tail := "."
		if r.Venue == "" {
			tail = ""
		}
		if d := doiOf(r.DOI); d != "" {
			tail += " Available at: https://doi.org/" + d + "."
		}
		return runs(head, r.Venue, tail)
	},
}

// harvardInText: Smith; Smith and Doe; Smith, Doe and Lee; Smith et al.
func harvardInText(authors string) string {
	names := Names(authors)
	if len(names) == 0 {
		return "Unknown author"
	}
	if len(names) > 3 {
		return Family(names[0]) + " et al."
	}
	fams := make([]string, len(names))
	for i, n := range names {
		fams[i] = Family(n)
	}
	return joinAnd(fams, " and ")
}

// joinAnd: "A", "A and B", "A, B and C".
func joinAnd(xs []string, and string) string {
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	}
	return strings.Join(xs[:len(xs)-1], ", ") + and + xs[len(xs)-1]
}

// ---------- Vancouver (ICMJE) and NLM (Citing Medicine) ----------

// Both are numeric: [1], [1,3–5]. Vancouver lists six authors, then
// "et al."; NLM lists every author. Journal titles are not italic.

func numericGroup(s Style, items []Item, refs map[string]Ref, nums map[string]int) string {
	var ns []int
	var missing []string
	for _, it := range items {
		if _, known := refs[it.Key]; known && nums[it.Key] > 0 {
			n := nums[it.Key]
			ns = append(ns, n)
		} else {
			missing = append(missing, it.Key)
		}
	}
	parts := []string{}
	if len(ns) > 0 {
		parts = append(parts, compress(ns))
	}
	parts = append(parts, missing...)
	return "[" + strings.Join(parts, ",") + "]"
}

func numericBare(s Style, it Item, r Ref, ok bool, num int) string {
	if !ok || num == 0 {
		return it.Key
	}
	if it.SuppressAuthor {
		return "[" + strconv.Itoa(num) + "]"
	}
	names := Names(r.Authors)
	who := "Unknown author"
	switch {
	case len(names) == 1:
		who = Family(names[0])
	case len(names) == 2:
		who = Family(names[0]) + " and " + Family(names[1])
	case len(names) > 2:
		who = Family(names[0]) + " et al."
	}
	return who + " [" + strconv.Itoa(num) + "]"
}

func medicalAuthors(authors string, max int) string {
	names := Names(authors)
	list := make([]string, 0, len(names))
	for i, n := range names {
		if max > 0 && i == max {
			list = append(list, "et al")
			break
		}
		fam, in := split(n, "")
		if in != "" {
			fam += " " + in
		}
		list = append(list, fam)
	}
	return strings.Join(list, ", ")
}

func medicalEntry(max int, doiSep string) func(Ref, int) []Run {
	return func(r Ref, _ int) []Run {
		var parts []string
		if a := medicalAuthors(r.Authors, max); a != "" {
			parts = append(parts, a+".")
		}
		if r.Title != "" {
			parts = append(parts, strings.TrimRight(r.Title, ".")+".")
		}
		if r.Venue != "" {
			parts = append(parts, strings.TrimRight(r.Venue, ".")+".")
		}
		parts = append(parts, year(r.Year)+".")
		if d := doiOf(r.DOI); d != "" {
			parts = append(parts, "doi:"+doiSep+d)
		}
		return []Run{{Text: strings.Join(parts, " ")}}
	}
}

var vancouver = Style{
	Key: "vancouver", Name: "Vancouver", Numeric: true,
	group: numericGroup, bare: numericBare, entry: medicalEntry(6, ""),
}

var nlm = Style{
	Key: "nlm", Name: "NLM", Numeric: true,
	group: numericGroup, bare: numericBare, entry: medicalEntry(0, " "),
}
