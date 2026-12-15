package store

import (
	"database/sql"
	"errors"
	"strings"
)

// ErrNameTaken is returned when another source already has the name.
var ErrNameTaken = errors.New("订阅库里已经有这个名字了")

// SourceRow is a source of the library as stored.
type SourceRow struct {
	ID      string
	Name    string
	Spec    string
	Created int64
	Updated int64
}

const sourceColumns = `id, name, spec, created, updated`

func scanSource(row scanner) (*SourceRow, error) {
	var r SourceRow
	if err := row.Scan(&r.ID, &r.Name, &r.Spec, &r.Created, &r.Updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, ErrStorage
	}
	return &r, nil
}

func (s *Store) Sources() ([]SourceRow, error) {
	rows, err := s.db.Query(`SELECT ` + sourceColumns + ` FROM sources ORDER BY position, created`)
	if err != nil {
		return nil, ErrStorage
	}
	defer rows.Close()
	list := []SourceRow{}
	for rows.Next() {
		r, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *r)
	}
	if rows.Err() != nil {
		return nil, ErrStorage
	}
	return list, nil
}

func (s *Store) Source(id string) (*SourceRow, error) {
	return scanSource(s.db.QueryRow(`SELECT `+sourceColumns+` FROM sources WHERE id = ?`, id))
}

func (s *Store) CreateSource(name, spec string) (*SourceRow, error) {
	id := newID()
	t := now()
	_, err := s.db.Exec(`INSERT INTO sources(id, name, position, spec, created, updated)
		VALUES(?, ?, (SELECT coalesce(max(position), 0) + 1 FROM sources), ?, ?, ?)`, id, name, spec, t, t)
	if err != nil {
		return nil, uniqueError(err)
	}
	return s.Source(id)
}

func (s *Store) UpdateSource(id, name, spec string) error {
	res, err := s.db.Exec(`UPDATE sources SET name = ?, spec = ?, updated = ? WHERE id = ?`, name, spec, now(), id)
	if err != nil {
		return uniqueError(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func uniqueError(err error) error {
	if strings.Contains(err.Error(), "UNIQUE") {
		return ErrNameTaken
	}
	return ErrStorage
}

func (s *Store) DeleteSource(id string) error {
	return s.exec1(`DELETE FROM sources WHERE id = ?`, id)
}

// ReorderSources assigns positions in the given order. Unknown IDs are ignored.
func (s *Store) ReorderSources(ids []string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return ErrStorage
	}
	defer tx.Rollback()
	for i, id := range ids {
		if _, err := tx.Exec(`UPDATE sources SET position = ? WHERE id = ?`, i+1, id); err != nil {
			return ErrStorage
		}
	}
	if tx.Commit() != nil {
		return ErrStorage
	}
	return nil
}

// ProfilesMentioning names the profiles whose draft or published version
// contains text, in the panel's order.
func (s *Store) ProfilesMentioning(text string) ([]string, error) {
	rows, err := s.db.Query(`SELECT p.name FROM profiles p LEFT JOIN versions v ON v.id = p.published
		WHERE instr(p.draft, ?) > 0 OR instr(coalesce(v.body, ''), ?) > 0 ORDER BY p.position, p.created`, text, text)
	if err != nil {
		return nil, ErrStorage
	}
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var name string
		if rows.Scan(&name) != nil {
			return nil, ErrStorage
		}
		names = append(names, name)
	}
	if rows.Err() != nil {
		return nil, ErrStorage
	}
	return names, nil
}
