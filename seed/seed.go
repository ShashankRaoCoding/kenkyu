// Package seed builds a starting library from the cited sentences of a
// finished document: each cited sentence becomes a claim, linked as
// "supports" to the papers it cites.
package seed

import (
	"encoding/csv"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/ShashankRaoCoding/kensen/bib"
	"github.com/ShashankRaoCoding/kensen/docx"
	"github.com/ShashankRaoCoding/kensen/store"
)

// Matcher finds library papers for cited items: by DOI, then exact title,
// then first-author family name plus year.
type Matcher struct {
	byDOI        map[string]store.Paper
	byTitle      map[string]store.Paper
	byFamilyYear map[string][]store.Paper
}

func NewMatcher(papers []store.Paper) *Matcher {
	m := &Matcher{map[string]store.Paper{}, map[string]store.Paper{}, map[string][]store.Paper{}}
	for _, p := range papers {
		if p.DOI != "" {
			m.byDOI[p.DOI] = p
		}
		if t := normTitle(p.Title); t != "" {
			m.byTitle[t] = p
		}
		if f := firstFamily(p.Authors); f != "" && p.Year != "" {
			k := fold(f) + "|" + p.Year
			m.byFamilyYear[k] = append(m.byFamilyYear[k], p)
		}
	}
	return m
}

// Match returns the paper for it, or the candidates when it is ambiguous.
func (m *Matcher) Match(it docx.Item) (store.Paper, []store.Paper, bool) {
	if d := bib.NormaliseDOI(it.DOI); d != "" {
		if p, ok := m.byDOI[d]; ok {
			return p, nil, true
		}
	}
	if t := normTitle(it.Title); t != "" {
		if p, ok := m.byTitle[t]; ok {
			return p, nil, true
		}
	}
	if it.Family != "" && it.Year != "" {
		c := m.byFamilyYear[fold(it.Family)+"|"+it.Year]
		if len(c) == 1 {
			return c[0], nil, true
		}
		return store.Paper{}, c, false
	}
	return store.Paper{}, nil, false
}

// firstFamily reads the first family name from "Smith, J.; Doe, J.".
func firstFamily(authors string) string {
	first := strings.SplitN(authors, ";", 2)[0]
	return strings.TrimSpace(strings.SplitN(first, ",", 2)[0])
}

var nonWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)

func normTitle(t string) string {
	return strings.TrimSpace(nonWord.ReplaceAllString(fold(bib.Clean(t)), " "))
}

var foldAccents = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ä", "a", "ã", "a", "å", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o", "ø", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ñ", "n", "ç", "c", "č", "c", "ć", "c", "š", "s", "ś", "s",
	"ž", "z", "ř", "r", "ě", "e", "ł", "l", "ß", "ss", "æ", "ae", "’", "'",
)

func fold(s string) string { return foldAccents.Replace(strings.ToLower(s)) }

// Row is one cited sentence and what it was matched to.
type Row struct {
	Sentence  docx.Sentence
	ClaimID   int64
	Citekeys  []string
	Unmatched []string // citations or items that matched no paper
	Ambiguous []string // items that matched several papers
}

// Report summarises a seed run.
type Report struct {
	Sentences     int
	ClaimsCreated int
	ClaimsReused  int
	LinksAdded    int
	Rows          []Row
}

func (r Report) String() string {
	var unmatched, ambiguous, skipped int
	for _, row := range r.Rows {
		unmatched += len(row.Unmatched)
		ambiguous += len(row.Ambiguous)
		if row.ClaimID == 0 {
			skipped++
		}
	}
	return fmt.Sprintf("%d cited sentences: %d claims created, %d reused, %d links; %d sentences skipped (no paper matched); %d unmatched and %d ambiguous citations",
		r.Sentences, r.ClaimsCreated, r.ClaimsReused, r.LinksAdded, skipped, unmatched, ambiguous)
}

// Seed adds claims and links for every cited sentence in the .docx at path.
// Papers must already be imported. With dryRun, nothing is written.
func Seed(st *store.Store, path string, dryRun bool) (Report, error) {
	sents, err := docx.ExtractFile(path)
	if err != nil {
		return Report{}, err
	}
	papers, err := st.Papers("", 0)
	if err != nil {
		return Report{}, err
	}
	m := NewMatcher(papers)
	rep := Report{Sentences: len(sents)}

	tx, err := st.Begin()
	if err != nil {
		return rep, err
	}
	defer tx.Rollback()
	note := "Seeded from " + filepath.Base(path)

	for _, s := range sents {
		row := Row{Sentence: s}
		seen := map[int64]bool{}
		var matched []store.Paper
		for _, c := range s.Citations {
			if c.Source == "numeric" || len(c.Items) == 0 {
				row.Unmatched = append(row.Unmatched, c.Text)
				continue
			}
			for _, it := range c.Items {
				p, cands, ok := m.Match(it)
				switch {
				case ok:
					if !seen[p.ID] {
						seen[p.ID] = true
						matched = append(matched, p)
						row.Citekeys = append(row.Citekeys, p.Citekey)
					}
				case len(cands) > 1:
					keys := make([]string, len(cands))
					for i, cp := range cands {
						keys[i] = cp.Citekey
					}
					sort.Strings(keys)
					row.Ambiguous = append(row.Ambiguous, fmt.Sprintf("%s %s → %s", it.Family, it.Year, strings.Join(keys, " / ")))
				default:
					row.Unmatched = append(row.Unmatched, describe(it, c.Text))
				}
			}
		}
		if len(matched) > 0 && s.Claim != "" && !dryRun {
			existing, err := tx.ClaimByText(s.Claim)
			switch {
			case err == nil:
				row.ClaimID = existing.ID
				rep.ClaimsReused++
			case err == store.ErrNotFound:
				id, err := tx.CreateClaim(store.Claim{Text: s.Claim, Note: note})
				if err != nil {
					return rep, err
				}
				row.ClaimID = id
				rep.ClaimsCreated++
			default:
				return rep, err
			}
			for _, p := range matched {
				if err := tx.AddLink(store.Link{ClaimID: row.ClaimID, PaperID: p.ID, Type: "supports"}); err != nil {
					return rep, err
				}
				rep.LinksAdded++
			}
		} else if len(matched) > 0 && dryRun {
			rep.ClaimsCreated++
			rep.LinksAdded += len(matched)
		}
		rep.Rows = append(rep.Rows, row)
	}
	if dryRun {
		return rep, nil
	}
	return rep, tx.Commit()
}

func describe(it docx.Item, text string) string {
	var parts []string
	if it.Family != "" {
		parts = append(parts, it.Family)
	}
	if it.Year != "" {
		parts = append(parts, it.Year)
	}
	if it.DOI != "" {
		parts = append(parts, "doi:"+it.DOI)
	}
	if len(parts) == 0 {
		return text
	}
	return strings.Join(parts, " ")
}

// WriteAnswerKey writes the matched sentences as a TSV with an empty
// "rewrite" column. Fill in rewrites for ~30 rows, then run `kensen eval`.
func WriteAnswerKey(w io.Writer, rep Report) error {
	cw := csv.NewWriter(w)
	cw.Comma = '\t'
	if err := cw.Write([]string{"claim_id", "citekeys", "original", "rewrite"}); err != nil {
		return err
	}
	for _, r := range rep.Rows {
		if len(r.Citekeys) == 0 {
			continue
		}
		if err := cw.Write([]string{fmt.Sprint(r.ClaimID), strings.Join(r.Citekeys, ";"), r.Sentence.Original, ""}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
