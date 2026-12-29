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
// name and a key no other entry on the shelf has.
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

// List returns the entries in their order, new ones last.
func (l Shelf[T]) List() ([]*Entry[T], error) {
	rows, err := l.store.db.Query(entryColumns + l.table + ` ORDER BY position, created, rowid`)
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

// Has reports whether an entry has a key.
func (l Shelf[T]) Has(key string) bool {
	return l.store.db.QueryRow(`SELECT 1 FROM `+l.table+` WHERE spec ->> 'key' = ?`, key).Scan(new(int)) == nil
}

func (l Shelf[T]) Add(spec T) (*Entry[T], error) {
	id := newID()
	if err := l.insert(l.store.db, id, spec); err != nil {
		return nil, err
	}
	return l.Get(id)
}

func (l Shelf[T]) insert(db querier, id string, spec T) error {
	t := now()
	return l.write(db, spec, `INSERT INTO `+l.table+`(spec, updated, id, created, position)
		SELECT ?, ?, ?, ?, coalesce(max(position), 0) + 1 FROM `+l.table, t, id, t)
}

// Reorder puts the entries in the given order. Unknown IDs are ignored.
func (l Shelf[T]) Reorder(ids []string) error { return l.store.reorder(l.table, ids) }

// Update changes an entry only if nobody did since rev, and the drafts that
// mention it along with it: follow gives what becomes of one, or nil when that
// stays as it is. Without it, all do.
func (l Shelf[T]) Update(id string, rev int64, spec T, follow func(draft []byte) []byte) (*Entry[T], error) {
	err := l.store.atomically(func(tx *sql.Tx) error {
		if err := l.update(tx, id, rev, spec); err != nil || follow == nil {
			return err
		}
		rows, err := tx.Query(`SELECT id, draft FROM profiles WHERE instr(draft, ?)`, id)
		drafts, err := all(rows, err, func(row scanner) (p struct {
			id   string
			text []byte
		}, err error) {
			err = row.Scan(&p.id, &p.text)
			return p, err
		})
		if err != nil {
			return err
		}
		for _, p := range drafts {
			if text := follow(p.text); text != nil {
				if err := exec1(tx, `UPDATE profiles SET draft = ?, draft_rev = draft_rev + 1, updated = ? WHERE id = ?`, string(text), now(), p.id); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return l.Get(id)
}

func (l Shelf[T]) update(db querier, id string, rev int64, spec T) error {
	err := l.write(db, spec, `UPDATE `+l.table+` SET spec = ?, updated = ?, rev = rev + 1 WHERE id = ? AND rev = ?`, now(), id, rev)
	if errors.Is(err, ErrNotFound) && db.QueryRow(`SELECT 1 FROM `+l.table+` WHERE id = ?`, id).Scan(new(int)) == nil {
		return ErrConflict
	}
	return err
}

// Try fails where Update would, or Add without an ID, and saves nothing.
func (l Shelf[T]) Try(id string, rev int64, spec T) error {
	tx, err := l.store.db.Begin()
	if err != nil {
		return Failed(err)
	}
	defer tx.Rollback()
	if id == "" {
		return l.insert(tx, newID(), spec)
	}
	return l.update(tx, id, rev, spec)
}

// write runs a query that takes the spec first.
func (l Shelf[T]) write(db querier, spec T, query string, args ...any) error {
	body, err := json.Marshal(spec)
	if err != nil {
		return err
	}
	return exec1(db, query, append([]any{string(body)}, args...)...)
}

// InUse is the error for deleting an entry some profiles use, and names them.
type InUse []string

func (e InUse) Error() string {
	return "“" + strings.Join(e, "”“") + "”正在使用，请先从中移除并发布"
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

// GeoAddress is where a Geo database comes from.
type GeoAddress struct {
	URL string
	// Outside says that it is from an agent, and leads into no private network.
	Outside bool
}

// GeoAddresses returns where the Geo databases come from, by name, but for
// those from their default address.
func (s *Store) GeoAddresses() (map[string]GeoAddress, error) {
	type named struct {
		name string
		GeoAddress
	}
	rows, err := s.db.Query(`SELECT name, url, outside FROM geo`)
	list, err := all(rows, err, func(row scanner) (a named, err error) {
		err = row.Scan(&a.name, &a.URL, &a.Outside)
		return a, err
	})
	out := make(map[string]GeoAddress, len(list))
	for _, a := range list {
		out[a.name] = a.GeoAddress
	}
	return out, err
}

// SetGeoAddress has a Geo database come from another address, or from the
// default one without any.
func (s *Store) SetGeoAddress(name string, to GeoAddress) error {
	if to.URL == "" {
		_, err := s.db.Exec(`DELETE FROM geo WHERE name = ?`, name)
		return Failed(err)
	}
	return exec1(s.db, `INSERT OR REPLACE INTO geo(name, url, outside) VALUES(?, ?, ?)`, name, to.URL, to.Outside)
}
