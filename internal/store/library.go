package store

import (
	"database/sql"
	"errors"
	"strings"
)

// Library is a table of what every profile can use: the sources of nodes,
// or the rule sets. Entries have unique names and an order of their own;
// their spec is JSON the source and ruleset packages read.
type Library struct {
	table string
	// name is what the panel calls it.
	name string
}

var (
	Sources  = Library{"sources", "节点库"}
	RuleSets = Library{"rulesets", "规则库"}
)

// ErrNameTaken is returned when another entry of the library has the name.
var ErrNameTaken = errors.New("名称已存在")

type nameTaken struct{ library string }

func (e nameTaken) Error() string {
	if e.library == Sources.name {
		return "节点库中已存在同名来源"
	}
	return "规则库中已存在同名规则集"
}
func (e nameTaken) Is(target error) bool { return target == ErrNameTaken }

// Entry is an entry of a library as stored.
type Entry struct {
	ID      string
	Name    string
	Spec    string
	Created int64
	Updated int64
}

const entryColumns = `id, name, spec, created, updated`

func scanEntry(row scanner) (*Entry, error) {
	var e Entry
	if err := row.Scan(&e.ID, &e.Name, &e.Spec, &e.Created, &e.Updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, ErrStorage
	}
	return &e, nil
}

// Entries lists a library in its order.
func (s *Store) Entries(l Library) ([]Entry, error) {
	rows, err := s.db.Query(`SELECT ` + entryColumns + ` FROM ` + l.table + ` ORDER BY position, created`)
	if err != nil {
		return nil, ErrStorage
	}
	defer rows.Close()
	list := []Entry{}
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *e)
	}
	if rows.Err() != nil {
		return nil, ErrStorage
	}
	return list, nil
}

func (s *Store) Entry(l Library, id string) (*Entry, error) {
	return scanEntry(s.db.QueryRow(`SELECT `+entryColumns+` FROM `+l.table+` WHERE id = ?`, id))
}

// CreateEntry adds an entry at the end of the library.
func (s *Store) CreateEntry(l Library, name, spec string) (*Entry, error) {
	id := newID()
	t := now()
	_, err := s.db.Exec(`INSERT INTO `+l.table+`(id, name, position, spec, created, updated)
		VALUES(?, ?, (SELECT coalesce(max(position), 0) + 1 FROM `+l.table+`), ?, ?, ?)`, id, name, spec, t, t)
	if err != nil {
		return nil, l.uniqueError(err)
	}
	return s.Entry(l, id)
}

func (s *Store) UpdateEntry(l Library, id, name, spec string) error {
	res, err := s.db.Exec(`UPDATE `+l.table+` SET name = ?, spec = ?, updated = ? WHERE id = ?`, name, spec, now(), id)
	if err != nil {
		return l.uniqueError(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (l Library) uniqueError(err error) error {
	if strings.Contains(err.Error(), "UNIQUE") {
		return nameTaken{l.name}
	}
	return ErrStorage
}

func (s *Store) DeleteEntry(l Library, id string) error {
	return s.exec1(`DELETE FROM `+l.table+` WHERE id = ?`, id)
}

// ReorderEntries assigns positions in the given order. Unknown IDs are
// ignored.
func (s *Store) ReorderEntries(l Library, ids []string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return ErrStorage
	}
	defer tx.Rollback()
	for i, id := range ids {
		if _, err := tx.Exec(`UPDATE `+l.table+` SET position = ? WHERE id = ?`, i+1, id); err != nil {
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
