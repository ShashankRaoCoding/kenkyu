package docx

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
)

// cslCitation is the citation data (CSL JSON) that Mendeley and Zotero keep
// in the document.
type cslCitation struct {
	CitationItems []struct {
		ItemData struct {
			DOI    string `json:"DOI"`
			Title  string `json:"title"`
			Author []struct {
				Family  string `json:"family"`
				Literal string `json:"literal"`
			} `json:"author"`
			Issued struct {
				DateParts [][]any `json:"date-parts"`
			} `json:"issued"`
		} `json:"itemData"`
	} `json:"citationItems"`
}

func cslItems(js string) []Item {
	var c cslCitation
	if err := json.NewDecoder(strings.NewReader(js)).Decode(&c); err != nil {
		return nil
	}
	var out []Item
	for _, ci := range c.CitationItems {
		d := ci.ItemData
		it := Item{DOI: d.DOI, Title: d.Title}
		if len(d.Author) > 0 {
			it.Family = d.Author[0].Family
			if it.Family == "" {
				it.Family = d.Author[0].Literal
			}
		}
		if len(d.Issued.DateParts) > 0 && len(d.Issued.DateParts[0]) > 0 {
			it.Year = fmt.Sprint(d.Issued.DateParts[0][0])
		}
		out = append(out, it)
	}
	return out
}

func mendeleyTag(tag string) []Item {
	enc := strings.TrimPrefix(tag, "MENDELEY_CITATION_v3_")
	if enc == tag {
		return nil
	}
	for _, e := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := e.DecodeString(enc); err == nil {
			return cslItems(string(b))
		}
	}
	return nil
}
