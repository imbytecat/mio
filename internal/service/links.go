package service

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/imbytecat/mio/internal/engine"
)

// ID identifies the link in the panel. The token is only returned on creation
// or when an administrator explicitly requests a copy.
type Link struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Label   string `json:"label"`
	Used    int64  `json:"used"`
	Version int64  `json:"version"`
	Token   string `json:"token,omitempty"`
}

type linkRequest struct {
	Base  int64  `json:"base" jsonschema:"state 返回的当前配置版本"`
	Kind  string `json:"kind" jsonschema:"subscriptions、providers、rules 或 templates"`
	Name  string `json:"name" jsonschema:"资源 ID，templates 使用 routing"`
	Label string `json:"label" jsonschema:"接收人或设备备注"`
}

func exists(d *engine.Document, kind, name string) bool {
	switch kind {
	case "subscriptions":
		return slices.ContainsFunc(d.Subscriptions, func(x engine.Subscription) bool { return x.Name == name })
	case "providers":
		return slices.ContainsFunc(d.Sources, func(x engine.Source) bool { return x.Name == name })
	case "rules":
		return slices.ContainsFunc(d.RuleSets, func(x engine.RuleSet) bool { return x.Name == name })
	case "templates":
		return name == "routing"
	}
	return false
}

func (s *Service) links() ([]Link, error) {
	rows, err := s.db.Query("SELECT id,kind,name,label,used,version FROM links ORDER BY rowid")
	if err != nil {
		return nil, storageError
	}
	defer rows.Close()
	out := []Link{}
	for rows.Next() {
		var l Link
		if rows.Scan(&l.ID, &l.Kind, &l.Name, &l.Label, &l.Used, &l.Version) != nil {
			return nil, storageError
		}
		out = append(out, l)
	}
	if rows.Err() != nil {
		return nil, storageError
	}
	return out, nil
}

func newLink(kind, name, label string) Link {
	return Link{ID: rand.Text(), Token: rand.Text(), Kind: kind, Name: name, Label: strings.TrimSpace(label)}
}

func insertLink(db executor, l Link) error {
	if _, err := db.Exec("INSERT INTO links(id,token,kind,name,label) VALUES(?,?,?,?,?)", l.ID, l.Token, l.Kind, l.Name, l.Label); err != nil {
		return storageError
	}
	return nil
}

func (s *Service) createLink(b linkRequest) (Link, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current.id != b.Base {
		return Link{}, conflict
	}
	if !exists(s.current.doc, b.Kind, b.Name) {
		return Link{}, missing
	}
	l := newLink(b.Kind, b.Name, b.Label)
	if err := insertLink(s.db, l); err != nil {
		return Link{}, err
	}
	return l, nil
}

func (s *Service) copyLink(id string) (Link, error) {
	var l Link
	err := s.db.QueryRow("SELECT id,token,kind,name,label,used,version FROM links WHERE id=?", id).Scan(&l.ID, &l.Token, &l.Kind, &l.Name, &l.Label, &l.Used, &l.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return Link{}, missing
	}
	if err != nil {
		return Link{}, storageError
	}
	return l, nil
}

func (s *Service) deleteLink(id string) (bool, error) {
	res, err := s.db.Exec("DELETE FROM links WHERE id=?", id)
	if err != nil {
		return false, storageError
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, missing
	}
	return true, nil
}
