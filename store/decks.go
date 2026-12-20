package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Deck is a presentation. Scene is the deck editor's JSON, kept as text:
// the browser draws and animates it, and Go only looks inside it to find
// citations and figures.
type Deck struct {
	ID         int64
	Title      string
	Scene      string
	Style      string
	DocumentID int64 // 0 when the deck is not linked to a draft
	CreatedAt  string
	UpdatedAt  string
}

// SlideIDs lists the deck's slide ids in order; a scene that has never
// been saved by the editor has none.
func (d Deck) SlideIDs() []string {
	var s struct {
		Slides []struct {
			ID string `json:"id"`
		} `json:"slides"`
	}
	json.Unmarshal([]byte(d.Scene), &s)
	out := make([]string, 0, len(s.Slides))
	for _, sl := range s.Slides {
		out = append(out, sl.ID)
	}
	return out
}

// Slides counts the deck's slides.
func (d Deck) Slides() int { return len(d.SlideIDs()) }

// FirstSlide is the first slide's id, for a thumbnail, or "".
func (d Deck) FirstSlide() string {
	if ids := d.SlideIDs(); len(ids) > 0 {
		return ids[0]
	}
	return ""
}

// DeckFrame is one slide's final look, as a PNG.
type DeckFrame struct {
	DeckID int64
	Slide  string
	Hash   string
	PNG    []byte
}

const deckCols = `id, title, scene, style, coalesce(document_id, 0), created_at, updated_at`

func scanDeck(sc interface{ Scan(...any) error }) (Deck, error) {
	var d Deck
	err := sc.Scan(&d.ID, &d.Title, &d.Scene, &d.Style, &d.DocumentID, &d.CreatedAt, &d.UpdatedAt)
	return d, err
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// CreateDeck starts a deck and returns its id. scene may be empty: the
// editor starts a new one. documentID 0 means no linked draft.
func (s *Store) CreateDeck(title, scene string, documentID int64) (int64, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Untitled deck"
	}
	res, err := s.q.ExecContext(bg,
		`INSERT INTO decks (title, scene, document_id) VALUES (?, ?, ?)`, title, scene, nullID(documentID))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) DeckByID(id int64) (Deck, error) {
	d, err := scanDeck(s.q.QueryRowContext(bg, `SELECT `+deckCols+` FROM decks WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	return d, err
}

// Decks lists decks, most recently edited first. Scenes are left out.
func (s *Store) Decks() ([]Deck, error) {
	return s.decks(`SELECT id, title, '', style, coalesce(document_id, 0), created_at, updated_at
		FROM decks ORDER BY updated_at DESC, id DESC`)
}

func (s *Store) decks(query string, args ...any) ([]Deck, error) {
	rows, err := s.q.QueryContext(bg, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Deck
	for rows.Next() {
		d, err := scanDeck(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// SaveDeckScene replaces a deck's scene.
func (s *Store) SaveDeckScene(id int64, scene string) error {
	return s.updateDeck(`UPDATE decks SET scene = ?, updated_at = datetime('now') WHERE id = ?`, scene, id)
}

// RenameDeck sets a deck's title.
func (s *Store) RenameDeck(id int64, title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Untitled deck"
	}
	return s.updateDeck(`UPDATE decks SET title = ?, updated_at = datetime('now') WHERE id = ?`, title, id)
}

// SetDeckStyle sets a deck's reference style key.
func (s *Store) SetDeckStyle(id int64, style string) error {
	return s.updateDeck(`UPDATE decks SET style = ?, updated_at = datetime('now') WHERE id = ?`, style, id)
}

func (s *Store) updateDeck(query string, args ...any) error {
	res, err := s.q.ExecContext(bg, query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteDeck(id int64) error {
	_, err := s.q.ExecContext(bg, `DELETE FROM decks WHERE id = ?`, id)
	return err
}

// DecksForDocument lists the decks made from a draft.
func (s *Store) DecksForDocument(documentID int64) ([]Deck, error) {
	return s.decks(`SELECT id, title, '', style, coalesce(document_id, 0), created_at, updated_at
		FROM decks WHERE document_id = ? ORDER BY updated_at DESC, id DESC`, documentID)
}

// DecksUsingFlow lists the decks with a figure from this flow. A figure's
// src sits in the scene JSON as "/fig/3/7.png" or "/fig/3@2/7.png".
func (s *Store) DecksUsingFlow(id int64) ([]Deck, error) {
	ref := fmt.Sprintf(`"/fig/%d`, id)
	return s.decks(`SELECT id, title, '', style, coalesce(document_id, 0), created_at, updated_at
		FROM decks WHERE instr(scene, ? || '/') > 0 OR instr(scene, ? || '@') > 0
		ORDER BY updated_at DESC, id DESC`, ref, ref)
}

// DeckFrameHashes returns each stored slide's hash, so the editor sends only
// slides whose look changed.
func (s *Store) DeckFrameHashes(id int64) (map[string]string, error) {
	rows, err := s.q.QueryContext(bg, `SELECT slide, hash FROM deck_frames WHERE deck_id = ?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var slide, hash string
		if err := rows.Scan(&slide, &hash); err != nil {
			return nil, err
		}
		out[slide] = hash
	}
	return out, rows.Err()
}

// SaveDeckFrame stores (or replaces) one slide's picture.
func (s *Store) SaveDeckFrame(f DeckFrame) error {
	_, err := s.q.ExecContext(bg,
		`INSERT INTO deck_frames (deck_id, slide, hash, png) VALUES (?, ?, ?, ?)
		 ON CONFLICT (deck_id, slide) DO UPDATE SET hash = excluded.hash, png = excluded.png`,
		f.DeckID, f.Slide, f.Hash, f.PNG)
	return err
}

// KeepDeckFrames deletes the pictures of slides that are no longer in the deck.
func (s *Store) KeepDeckFrames(id int64, slides []string) error {
	keep := map[string]bool{}
	for _, sl := range slides {
		keep[sl] = true
	}
	hashes, err := s.DeckFrameHashes(id)
	if err != nil {
		return err
	}
	for sl := range hashes {
		if !keep[sl] {
			if _, err := s.q.ExecContext(bg, `DELETE FROM deck_frames WHERE deck_id = ? AND slide = ?`, id, sl); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) DeckFrame(id int64, slide string) (DeckFrame, error) {
	var f DeckFrame
	err := s.q.QueryRowContext(bg, `SELECT deck_id, slide, hash, png FROM deck_frames WHERE deck_id = ? AND slide = ?`, id, slide).
		Scan(&f.DeckID, &f.Slide, &f.Hash, &f.PNG)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	return f, err
}
