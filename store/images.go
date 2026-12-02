package store

import (
	"database/sql"
	"errors"
)

// Image is a picture used in a draft. The bytes live in the library file,
// so a draft and its images move together.
type Image struct {
	ID   int64
	Name string
	Mime string
	Data []byte
}

// CreateImage stores an image and returns its id.
func (s *Store) CreateImage(name, mime string, data []byte) (int64, error) {
	res, err := s.q.ExecContext(bg, `INSERT INTO images (name, mime, data) VALUES (?, ?, ?)`, name, mime, data)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) ImageByID(id int64) (Image, error) {
	var im Image
	err := s.q.QueryRowContext(bg, `SELECT id, name, mime, data FROM images WHERE id = ?`, id).
		Scan(&im.ID, &im.Name, &im.Mime, &im.Data)
	if errors.Is(err, sql.ErrNoRows) {
		return im, ErrNotFound
	}
	return im, err
}
