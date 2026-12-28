package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// Shelf is a part of the library every profile can use: the sources of
// nodes, or the rule sets. T describes an entry. It is kept as JSON, with a
// name no other entry on the shelf has.
type Shelf[T any] struct {
	store *Store
	table string
}

// Sources is the shelf of node sources.
func Sources[T any](s *Store) Shelf[T] { return Shelf[T]{s, "sources"} }

// RuleSets is the shelf of rule sets.
func RuleSets[T any](s *Store) Shelf[T] { return Shelf[T]{s, "rulesets"} }

// Entry is an entry on a shelf.
type Entry[T any] struct {
	ID string
	// Rev goes up with every change.
	Rev     int64
	Spec    T
	Created int64
	Updated int64
	// Size is how many bytes the spec takes as JSON.
	Size int
}

func scanEntry[T any](row scanner) (*Entry[T], error) {
	var e Entry[T]
	var spec []byte
	if err := row.Scan(&e.ID, &e.Rev, &spec, &e.Created, &e.Updated); err != nil {
		return nil, err
	}
	e.Size = len(spec)
	return &e, json.Unmarshal(spec, &e.Spec)
}

const entryColumns = `SELECT id, rev, spec, created, updated FROM `

// List returns the entries, the oldest first.
func (l Shelf[T]) List() ([]*Entry[T], error) {
	rows, err := l.store.db.Query(entryColumns + l.table + ` ORDER BY created, rowid`)
	return all(rows, err, scanEntry[T])
}

func (l Shelf[T]) Get(id string) (*Entry[T], error) {
	e, err := scanEntry[T](l.store.db.QueryRow(entryColumns+l.table+` WHERE id = ?`, id))
	if err != nil {
		return nil, Failed(err)
	}
	return e, nil
}

// Rev returns the revision of an entry. There was never another one with the
// same, so whoever has it knows what the entry says.
func (l Shelf[T]) Rev(id string) (rev int64, err error) {
	err = l.store.db.QueryRow(`SELECT rev FROM `+l.table+` WHERE id = ?`, id).Scan(&rev)
	return rev, Failed(err)
}

func (l Shelf[T]) Add(spec T) (*Entry[T], error) {
	id, t := newID(), now()
	return l.write(id, spec, `INSERT INTO `+l.table+`(spec, updated, id, created) VALUES(?, ?, ?, ?)`, t, id, t)
}

// Update changes an entry only if nobody did since rev.
func (l Shelf[T]) Update(id string, rev int64, spec T) (*Entry[T], error) {
	e, err := l.write(id, spec, `UPDATE `+l.table+` SET spec = ?, updated = ?, rev = rev + 1 WHERE id = ? AND rev = ?`, now(), id, rev)
	if errors.Is(err, ErrNotFound) {
		if _, err := l.Get(id); err == nil {
			return nil, ErrConflict
		}
	}
	return e, err
}

// write runs a query that takes the spec first.
func (l Shelf[T]) write(id string, spec T, query string, args ...any) (*Entry[T], error) {
	body, err := json.Marshal(spec)
	if err != nil {
		return nil, err
	}
	if err := exec1(l.store.db, query, append([]any{string(body)}, args...)...); err != nil {
		return nil, err
	}
	return l.Get(id)
}

// InUse is the error for deleting an entry some profiles use, and names them.
type InUse []string

func (e InUse) Error() string {
	return "“" + strings.Join(e, "”“") + "”正在使用它，请先移除并发布"
}

// Delete removes an entry unless a draft or a version devices get uses it. uses
// reads which ones a config does.
func (l Shelf[T]) Delete(id string, uses func(config []byte) []string) error {
	return l.store.atomically(func(tx *sql.Tx) error {
		// What does not mention it does not use it.
		rows, err := tx.Query(`SELECT p.name, p.draft, coalesce(v.body, '')`+profileTables+
			`WHERE instr(p.draft, ?1) OR instr(v.body, ?1) ORDER BY p.position, p.created`, id)
		profiles, err := all(rows, err, func(row scanner) (p struct {
			name          string
			draft, served []byte
		}, err error) {
			err = row.Scan(&p.name, &p.draft, &p.served)
			return p, err
		})
		if err != nil {
			return err
		}
		var by InUse
		for _, p := range profiles {
			if slices.Contains(uses(p.draft), id) || slices.Contains(uses(p.served), id) {
				by = append(by, p.name)
			}
		}
		if len(by) > 0 {
			return by
		}
		return exec1(tx, `DELETE FROM `+l.table+` WHERE id = ?`, id)
	})
}

// GeoAddresses returns where the Geo databases come from, by name, but for
// those from their default address.
func (s *Store) GeoAddresses() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT name, url FROM geo`)
	list, err := all(rows, err, func(row scanner) (pair [2]string, err error) {
		err = row.Scan(&pair[0], &pair[1])
		return pair, err
	})
	out := make(map[string]string, len(list))
	for _, pair := range list {
		out[pair[0]] = pair[1]
	}
	return out, err
}

// SetGeoAddress has a Geo database come from another address, "" being the
// default one.
func (s *Store) SetGeoAddress(name, url string) error {
	if url == "" {
		_, err := s.db.Exec(`DELETE FROM geo WHERE name = ?`, name)
		return Failed(err)
	}
	return exec1(s.db, `INSERT OR REPLACE INTO geo(name, url) VALUES(?, ?)`, name, url)
}
