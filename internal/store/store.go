// Package store keeps profiles, their published versions, the devices using
// them, the library every profile shares, and what Mio downloaded in one
// SQLite database. The draft of a profile is the working copy, versions are
// immutable published snapshots.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

var (
	ErrNotFound = errors.New("内容不存在，可能已被删除")
	// ErrConflict is returned for a change to something that someone else
	// changed meanwhile.
	ErrConflict = errors.New("内容已在其他地方修改，请刷新后重试")
	// ErrGone is returned for a version using what was deleted meanwhile.
	ErrGone    = errors.New("配置使用的节点来源或规则集刚被删除，请检查后再发布")
	ErrStorage = errors.New("无法读写数据库，请检查数据目录")
	// ErrFormat is returned for a database this Mio cannot read, which stays
	// as it is.
	ErrFormat = errors.New("数据库来自其他版本的 Mio，这个版本无法读取。请换回原来的版本，或指定空的数据目录。数据没有改动")
)

// format numbers what a database looks like: its tables, and the configs and
// specs kept in them. A change to any of it takes another number, and converts
// databases and backups of those before, down to the 4 of Mio 7.1.0.
const format = 4

const schema = `
CREATE TABLE profiles(
  id TEXT PRIMARY KEY,
  name TEXT UNIQUE NOT NULL,
  position INTEGER NOT NULL DEFAULT 0,
  draft TEXT NOT NULL,
  draft_rev INTEGER NOT NULL DEFAULT 1,
  -- The number of the version devices get.
  published INTEGER,
  -- Whose traffic and expiry devices are shown: '' that of the first
  -- subscription reporting any, '*' all added up, or the ID of a source.
  usage TEXT NOT NULL DEFAULT '',
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL
);
CREATE TABLE versions(
  profile TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  number INTEGER NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  created INTEGER NOT NULL,
  -- sha256 of body: what was read or written from a version is reused for as
  -- long as devices get the same.
  hash TEXT NOT NULL,
  body TEXT NOT NULL,
  PRIMARY KEY(profile, number)
);
CREATE TABLE devices(
  id TEXT PRIMARY KEY,
  profile TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  -- What its address ends with, and all it takes to get the config.
  token TEXT UNIQUE NOT NULL,
  created INTEGER NOT NULL,
  last_used INTEGER NOT NULL DEFAULT 0,
  uses INTEGER NOT NULL DEFAULT 0
);
-- What devices asked for, the latest keepVisits of each. Not user data:
-- backups leave it out.
CREATE TABLE visits(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  device TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  at INTEGER NOT NULL,
  ip TEXT NOT NULL,
  agent TEXT NOT NULL,
  -- 'config', or 'geo' for a Geo database.
  kind TEXT NOT NULL,
  -- Which database.
  name TEXT NOT NULL,
  -- The published version a config came from.
  version INTEGER NOT NULL DEFAULT 0,
  -- Why the device got nothing; '' when it got the file.
  error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX visits_device ON visits(device, id);
-- The library every profile can use: node sources and rule sets. spec is
-- the JSON of a source.Spec or a ruleset.Spec.
CREATE TABLE sources(
  id TEXT PRIMARY KEY,
  rev INTEGER NOT NULL DEFAULT 1,
  spec TEXT NOT NULL,
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL
);
CREATE UNIQUE INDEX sources_name ON sources(spec ->> 'name');
CREATE TABLE rulesets(
  id TEXT PRIMARY KEY,
  rev INTEGER NOT NULL DEFAULT 1,
  spec TEXT NOT NULL,
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL
);
CREATE UNIQUE INDEX rulesets_name ON rulesets(spec ->> 'name');
-- Where the Geo databases of the library come from, if not from the
-- default addresses.
CREATE TABLE geo(
  name TEXT PRIMARY KEY,
  url TEXT NOT NULL
);
-- body stays the last column: SQLite then reads the metadata of a row
-- without walking the overflow pages of a large download.
CREATE TABLE upstream(
  key TEXT PRIMARY KEY,
  -- Tells what was asked for to get body.
  way TEXT NOT NULL DEFAULT '',
  info TEXT NOT NULL DEFAULT '',
  fetched INTEGER NOT NULL DEFAULT 0,
  -- When a download last got something else than the one before.
  changed INTEGER NOT NULL DEFAULT 0,
  attempted INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  -- sha256 of body: what was parsed or compiled from a copy is reused
  -- for as long as the content stays the same.
  hash TEXT NOT NULL DEFAULT '',
  body BLOB
);
`

const dbFile = "mio.sqlite"

type Store struct {
	db *sql.DB
	// Temporary backup files go next to the database: same volume, same
	// permissions.
	dir string
}

// Open creates the data directory and database when create is set. Commands
// that only operate on an existing installation pass false, so a mistyped
// path fails instead of silently creating an empty instance.
func Open(dir string, create bool) (*Store, error) {
	path, err := filepath.Abs(filepath.Join(dir, dbFile))
	if err != nil {
		return nil, err
	}
	if create {
		err = explained(dir, secureFile(path))
	} else {
		err = Check(dir)
	}
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dataSource(path, url.Values{
		"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", "foreign_keys(1)"},
		"_txlock": {"immediate"},
	}))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, dir: filepath.Dir(path)}
	if err := s.prepare(); err != nil {
		db.Close()
		return nil, explained(dir, err)
	}
	if create {
		removeUnfinished(s.dir)
	}
	return s, nil
}

// secureFile creates a database only its owner can read. SQLite gives the
// files next to it the same permissions.
func secureFile(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	f.Chmod(0o600)
	return f.Close()
}

// prepare creates the tables of a new database, and refuses one it cannot
// read.
func (s *Store) prepare() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if empty, err := readable(tx); err != nil || !empty {
		return err
	}
	if _, err := tx.Exec(schema + fmt.Sprintf(`PRAGMA user_version = %d`, format)); err != nil {
		return err
	}
	return tx.Commit()
}

// readable refuses a database in another format, and tells whether there is
// anything in it.
func readable(q interface {
	QueryRow(query string, args ...any) *sql.Row
}) (empty bool, err error) {
	var tables, number int
	err = q.QueryRow(`SELECT (SELECT count(*) FROM sqlite_schema), user_version FROM pragma_user_version`).Scan(&tables, &number)
	if err == nil && tables > 0 && number != format {
		err = ErrFormat
	}
	return tables == 0, err
}

// Check tells whether this Mio can use the database in dir, which has to be
// there. It is only read, so another Mio may be running on it.
func Check(dir string) error {
	path, err := filepath.Abs(filepath.Join(dir, dbFile))
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return errors.New("数据目录中没有 Mio 的数据库，请检查 -data 参数")
	} else if err != nil {
		return explained(dir, err)
	}
	db, err := sql.Open("sqlite", dataSource(path, url.Values{"mode": {"ro"}, "_pragma": {"busy_timeout(5000)"}}))
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = readable(db)
	return explained(dir, err)
}

// explained says who lacks the rights to the data directory, if that is why it
// could not be used. In a container this is a user the host does not know,
// while Docker creates the directory of a bind mount for root.
func explained(dir string, err error) error {
	e, ok := errors.AsType[*sqlite.Error](err)
	denied := ok && slices.Contains([]int{sqlite3.SQLITE_CANTOPEN, sqlite3.SQLITE_READONLY_DIRECTORY}, e.Code())
	if !denied && !errors.Is(err, fs.ErrPermission) {
		return err
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	user := ""
	// Windows has no such numbers.
	if uid := os.Getuid(); uid >= 0 {
		user = fmt.Sprintf(" %d:%d ", uid, os.Getgid())
	}
	return fmt.Errorf("当前用户%s不能读写数据目录 %s。请把这个目录（使用 Docker 时是挂载的主机目录）和其中的文件改为属于该用户：%w", user, dir, err)
}

// dataSource names a database file for the driver.
func dataSource(path string, q url.Values) string {
	// SQLite expects file:///C:/... on Windows.
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}).String()
}

func (s *Store) DB() *sql.DB  { return s.db }
func (s *Store) Close() error { return s.db.Close() }

func now() int64 { return time.Now().Unix() }

// newID returns a short identifier for URLs. Tokens use rand.Text instead.
func newID() string { return strings.ToLower(rand.Text()[:10]) }

// NameTaken is the error for a name that something else of the kind has.
type NameTaken string

func (e NameTaken) Error() string { return string(e) }

const profileNameTaken NameTaken = "已有同名的配置"

// taken has the errors by what SQLite says of the names.
var taken = map[string]NameTaken{
	"UNIQUE constraint failed: profiles.name":         profileNameTaken,
	"UNIQUE constraint failed: index 'sources_name'":  "节点库中已有同名的来源",
	"UNIQUE constraint failed: index 'rulesets_name'": "规则库中已有同名的规则集",
}

// Failed is the error for what a query failed with. Only the log says why.
func Failed(err error) error {
	switch {
	case err == nil:
		return nil
	// What a new row belongs to may have been deleted a moment ago.
	case errors.Is(err, sql.ErrNoRows), strings.Contains(err.Error(), "FOREIGN KEY constraint failed"):
		return ErrNotFound
	// Whoever asked has left, which is no failure.
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	}
	for cause, name := range taken {
		if strings.Contains(err.Error(), cause) {
			return name
		}
	}
	slog.Error("数据库操作失败", "error", err)
	return ErrStorage
}

// listOf has a query read a list with json_each.
func listOf(values []string) (string, error) {
	// null would be a list of one.
	list, err := json.Marshal(append([]string{}, values...))
	return string(list), err
}

type scanner interface{ Scan(...any) error }

// all reads what a query found.
func all[T any](rows *sql.Rows, err error, scan func(scanner) (T, error)) ([]T, error) {
	if err != nil {
		return nil, Failed(err)
	}
	defer rows.Close()
	var list []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, Failed(err)
		}
		list = append(list, v)
	}
	return list, Failed(rows.Err())
}

func scanText(row scanner) (string, error) {
	var s string
	err := row.Scan(&s)
	return s, err
}

type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// exec1 changes something that has to be there.
func exec1(db execer, query string, args ...any) error {
	res, err := db.Exec(query, args...)
	if err != nil {
		return Failed(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// atomically has either all of do happen or nothing.
func (s *Store) atomically(do func(tx *sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return Failed(err)
	}
	defer tx.Rollback()
	if err := do(tx); err != nil {
		return err
	}
	return Failed(tx.Commit())
}
