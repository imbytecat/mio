package store

import (
	"encoding/json"
	"strings"
)

// Library is a table of what every profile can use: the sources of nodes, or
// the rule sets. T describes an entry. It is kept as JSON, with a name no
// other entry of the library has.
type Library[T any] struct {
	store *Store
	table string
	taken NameTaken
}

// Sources is the library of node sources.
func Sources[T any](s *Store) Library[T] {
	return Library[T]{s, "sources", "节点库中已存在同名来源"}
}

// RuleSets is the library of rule sets.
func RuleSets[T any](s *Store) Library[T] {
	return Library[T]{s, "rulesets", "规则库中已存在同名规则集"}
}

// NameTaken is the error for a name another entry of the library has.
type NameTaken string

func (e NameTaken) Error() string { return string(e) }

// Entry is an entry of a library.
type Entry[T any] struct {
	ID      string
	Spec    T
	Created int64
	Updated int64
}

func scanEntry[T any](row scanner) (*Entry[T], error) {
	var e Entry[T]
	var spec []byte
	if err := row.Scan(&e.ID, &spec, &e.Created, &e.Updated); err != nil {
		return nil, err
	}
	return &e, json.Unmarshal(spec, &e.Spec)
}

const entryColumns = `SELECT id, spec, created, updated FROM `

// List returns the entries, the oldest first.
func (l Library[T]) List() ([]*Entry[T], error) {
	rows, err := l.store.db.Query(entryColumns + l.table + ` ORDER BY created, rowid`)
	return all(rows, err, scanEntry[T])
}

func (l Library[T]) Get(id string) (*Entry[T], error) {
	e, err := scanEntry[T](l.store.db.QueryRow(entryColumns+l.table+` WHERE id = ?`, id))
	if err != nil {
		return nil, failed(err)
	}
	return e, nil
}

func (l Library[T]) Add(spec T) (*Entry[T], error) {
	id, t := newID(), now()
	return l.write(id, spec, `INSERT INTO `+l.table+`(spec, updated, id, created) VALUES(?, ?, ?, ?)`, t, id, t)
}

func (l Library[T]) Update(id string, spec T) (*Entry[T], error) {
	return l.write(id, spec, `UPDATE `+l.table+` SET spec = ?, updated = ? WHERE id = ?`, now(), id)
}

// write runs a query that takes the spec first.
func (l Library[T]) write(id string, spec T, query string, args ...any) (*Entry[T], error) {
	body, err := json.Marshal(spec)
	if err == nil {
		_, err = l.store.db.Exec(query, append([]any{string(body)}, args...)...)
	}
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, l.taken
		}
		return nil, failed(err)
	}
	return l.Get(id)
}

func (l Library[T]) Delete(id string) error {
	return exec1(l.store.db, `DELETE FROM `+l.table+` WHERE id = ?`, id)
}
