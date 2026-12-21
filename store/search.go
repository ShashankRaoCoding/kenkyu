package store

import (
	"strings"
)

// Hit is one search result: a claim, its BM25 score and the papers behind it.
type Hit struct {
	Claim     Claim
	Score     float64 // higher is better
	Highlight string  // claim text with matched terms wrapped in \x02 ... \x03
	Links     []Link
}

// Search runs an FTS5 MATCH query (see package search for how a draft
// sentence becomes one) and returns claims ranked by BM25, best first.
// Column weights: text 1.0, tags 2.0, note 0.5.
func (s *Store) Search(match string, limit int) ([]Hit, error) {
	if strings.TrimSpace(match) == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.q.QueryContext(bg, `
		SELECT `+claimCols+`,
		       bm25(claims_fts, 1.0, 2.0, 0.5) AS score,
		       highlight(claims_fts, 0, char(2), char(3))
		FROM claims_fts JOIN claims c ON c.id = claims_fts.rowid
		WHERE claims_fts MATCH ?
		ORDER BY score, c.id
		LIMIT ?`, match, limit)
	if err != nil {
		return nil, err
	}
	var hits []Hit
	var ids []int64
	for rows.Next() {
		var h Hit
		c, err := scanClaim(rows, &h.Score, &h.Highlight)
		if err != nil {
			rows.Close()
			return nil, err
		}
		h.Claim = c
		h.Score = -h.Score // bm25() is negative; flip so higher is better
		hits = append(hits, h)
		ids = append(ids, c.ID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	links, err := s.LinksForClaims(ids...)
	if err != nil {
		return nil, err
	}
	for i := range hits {
		hits[i].Links = links[hits[i].Claim.ID]
	}
	return hits, nil
}
