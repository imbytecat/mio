// Package service owns a single Mio installation. Published configurations
// and snapshots are immutable. Readers may finish rendering while edits commit.
package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"
	"golang.org/x/sync/singleflight"
	_ "modernc.org/sqlite"

	"github.com/imbytecat/mio/internal/engine"
	"github.com/imbytecat/mio/internal/kernel"
)

var (
	conflict     = errors.New("配置或上游内容已更新，请重新预览")
	storageError = errors.New("无法读写数据库，请检查数据目录")
	missing      = errors.New("找不到这个项目")
)

type Service struct {
	db      *sql.DB
	auth    *panelAuth
	client  *http.Client
	kernel  *kernel.Kernel
	slots   chan struct{}
	flights singleflight.Group
	mu      sync.Mutex
	current *state
	drafts  map[string]*draft
}

type state struct {
	id        int64
	doc       *engine.Document
	snapshots map[string]snapshot
	indexMu   sync.Mutex
	index     *engine.Rules
	expires   int64
}

type Version struct {
	ID    int64  `json:"id"`
	Note  string `json:"note"`
	Saved int64  `json:"saved"`
}

const schema = `
CREATE TABLE history(id INTEGER PRIMARY KEY AUTOINCREMENT, saved INTEGER NOT NULL, note TEXT NOT NULL, document BLOB NOT NULL);
CREATE TABLE cache(name TEXT PRIMARY KEY, data BLOB NOT NULL);
CREATE TABLE links(id TEXT PRIMARY KEY, token TEXT UNIQUE NOT NULL, kind TEXT NOT NULL, name TEXT NOT NULL, label TEXT NOT NULL, used INTEGER DEFAULT 0, version INTEGER DEFAULT 0);
CREATE TABLE bots(id TEXT PRIMARY KEY, digest BLOB UNIQUE NOT NULL, label TEXT NOT NULL, scope TEXT NOT NULL);
`

func openDB(dir string, create bool) (*sql.DB, error) {
	if create {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
	}
	path, err := filepath.Abs(filepath.Join(dir, "mio.db"))
	if err != nil {
		return nil, err
	}
	if create {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
	}
	// SQLite expects file:///C:/... on Windows. Without the leading slash,
	// net/url puts the drive letter in the URI authority.
	uriPath := filepath.ToSlash(path)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	u := url.URL{Scheme: "file", Path: uriPath, RawQuery: "mode=rw&_busy_timeout=5000&_journal_mode=WAL&_txlock=immediate"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func Open(dir string, seed []byte, client *http.Client, k *kernel.Kernel) (*Service, error) {
	db, err := openDB(dir, true)
	if err != nil {
		return nil, err
	}
	s := &Service{db: db, client: client, kernel: k, slots: make(chan struct{}, 8), drafts: map[string]*draft{}}
	if err := s.load(seed); err != nil {
		db.Close()
		return nil, err
	}
	s.auth, err = newPanelAuth(db)
	if err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Service) Close() error {
	s.auth.stopCleanup()
	return s.db.Close()
}

func (s *Service) load(seed []byte) error {
	var empty bool
	if err := s.db.QueryRow("SELECT NOT EXISTS (SELECT 1 FROM sqlite_schema WHERE type='table')").Scan(&empty); err != nil {
		return err
	}
	v := &state{snapshots: map[string]snapshot{}}
	data := seed
	if !empty {
		if err := s.db.QueryRow("SELECT id,document FROM history ORDER BY id DESC LIMIT 1").Scan(&v.id, &data); err != nil {
			return errors.New("无法读取配置，请检查数据目录或使用空目录初始化")
		}
	}
	doc, err := engine.ReadDocument(data)
	if err != nil {
		return err
	}
	v.doc = doc
	if empty {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err := tx.Exec(schema); err != nil {
			return err
		}
		if err := tx.QueryRow("INSERT INTO history(saved,note,document) VALUES(?,?,?) RETURNING id", time.Now().Unix(), "初始化", seed).Scan(&v.id); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		s.current = v
		return nil
	}
	rows, err := s.db.Query("SELECT name,data FROM cache")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var snap snapshot
		if rows.Scan(&name, &data) != nil || json.Unmarshal(data, &snap) != nil {
			return storageError
		}
		v.snapshots[name] = snap
	}
	s.current = v
	return rows.Err()
}

func (s *Service) read() *state {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current
}

func (s *Service) history() ([]Version, error) {
	rows, err := s.db.Query("SELECT id,saved,note FROM history ORDER BY id DESC")
	if err != nil {
		return nil, storageError
	}
	defer rows.Close()
	out := []Version{}
	for rows.Next() {
		var v Version
		if rows.Scan(&v.ID, &v.Saved, &v.Note) != nil {
			return nil, storageError
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Service) document(id int64) (*engine.Document, error) {
	var raw []byte
	if s.db.QueryRow("SELECT document FROM history WHERE id=?", id).Scan(&raw) != nil {
		return nil, missing
	}
	return engine.ReadDocument(raw)
}

type draft struct {
	owner     string
	base      *state
	doc       *engine.Document
	snapshots map[string]snapshot
	note      string
	device    *Link
	expires   time.Time
}

func (s *Service) commit(ctx context.Context, key string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.drafts[key]
	if p == nil || p.owner != draftOwner(ctx) || p.base != s.current || time.Now().After(p.expires) {
		return 0, conflict
	}
	raw, err := yaml.Marshal(p.doc)
	if err != nil {
		return 0, errors.New("无法保存 YAML")
	}
	links, err := s.links()
	if err != nil {
		return 0, storageError
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, storageError
	}
	defer tx.Rollback()
	result, err := tx.Exec("INSERT INTO history(saved,note,document) SELECT ?,?,? WHERE (SELECT MAX(id) FROM history)=?", time.Now().Unix(), p.note, raw, p.base.id)
	if err != nil {
		return 0, storageError
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return 0, conflict
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, storageError
	}
	if _, err = tx.Exec("DELETE FROM history WHERE id<=?", id-20); err != nil {
		return 0, storageError
	}
	for _, l := range links {
		if !exists(p.doc, l.Kind, l.Name) {
			if _, err = tx.Exec("DELETE FROM links WHERE id=?", l.ID); err != nil {
				return 0, storageError
			}
		}
	}
	if p.device != nil {
		if err := insertLink(tx, *p.device); err != nil {
			return 0, err
		}
	}
	for name := range p.base.snapshots {
		if _, ok := p.snapshots[name]; !ok {
			if _, err = tx.Exec("DELETE FROM cache WHERE name=?", name); err != nil {
				return 0, storageError
			}
		}
	}
	for name, snap := range p.snapshots {
		if snap != p.base.snapshots[name] && writeSnapshot(tx, name, snap) != nil {
			return 0, storageError
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, storageError
	}
	s.current = &state{id: id, doc: p.doc, snapshots: p.snapshots}
	clear(s.drafts)
	return id, nil
}

type executor interface {
	Exec(string, ...any) (sql.Result, error)
}

func writeSnapshot(db executor, name string, snap snapshot) error {
	raw, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	_, err = db.Exec("INSERT OR REPLACE INTO cache(name,data) VALUES(?,?)", name, raw)
	return err
}

func (s *Service) publish(v *state, name string, snap snapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v.id != s.current.id {
		return conflict
	}
	old := s.current.snapshots[name]
	if old != v.snapshots[name] {
		return conflict
	}
	if snap == old {
		return nil
	}
	if err := writeSnapshot(s.db, name, snap); err != nil {
		return storageError
	}
	next := maps.Clone(s.current.snapshots)
	next[name] = snap
	s.current = &state{id: v.id, doc: v.doc, snapshots: next}
	return nil
}
