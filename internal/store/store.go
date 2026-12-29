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
	"strings"
	"syscall"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

var (
	ErrNotFound = errors.New("内容不存在，可能已被删除")
	// ErrConflict is returned for a change to something that someone else
	// changed meanwhile.
	ErrConflict = errors.New("内容已在其他位置修改，请刷新后重试")
	// ErrGone is returned for a version using what was deleted meanwhile.
	ErrGone    = errors.New("配置使用的节点来源或规则集已被删除，请检查后再发布")
	ErrStorage = errors.New("无法读写数据库，请检查数据目录")
	// ErrNewer and ErrOlder are returned for a database or a backup this Mio
	// cannot read, which stays as it is.
	ErrNewer = errors.New("数据来自更高版本的 Mio，当前版本无法读取，且未作任何改动。请更新 Mio")
	ErrOlder = errors.New("数据来自 7.1.0 之前的 Mio，当前版本无法读取，且未作任何改动。请使用原版本")
)

const dbFile = "mio.sqlite"

type Store struct {
	db *sql.DB
	// Temporary backup files go next to the database: same volume, same
	// permissions.
	dir string
}

// Open opens the database of the Mio that serves it, and creates one where
// there is none. An older one is converted, and a copy stays next to it.
func Open(dir string) (*Store, error) {
	path, err := filepath.Abs(filepath.Join(dir, dbFile))
	if err != nil {
		return nil, err
	}
	if err := secureFile(path); err != nil {
		return nil, explained(dir, err)
	}
	removeUnfinished(filepath.Dir(path))
	if err := upToDate(path); err != nil {
		return nil, explained(dir, err)
	}
	return openFile(path, true)
}

// OpenShared opens a database that is there, whether or not Mio is running on
// it.
func OpenShared(dir string) (*Store, error) {
	path, err := existing(dir)
	if err != nil {
		return nil, err
	}
	s, err := openFile(path, true)
	if err != nil {
		return nil, err
	}
	number, err := formatOf(s.db)
	if err == nil && number != format {
		err = errors.New("数据库仍为更新前的格式，请先启动 Mio")
	}
	if err != nil {
		s.Close()
		return nil, explained(dir, err)
	}
	return s, nil
}

// Check tells whether this Mio can go on with the database in dir. Another one
// may be running on it, and finds it as it was.
func Check(dir string) error {
	path, err := existing(dir)
	if err != nil {
		return err
	}
	s, err := openFile(path, false)
	if err != nil {
		return err
	}
	defer s.Close()
	number, err := formatOf(s.db)
	if err != nil || number == 0 || number == format {
		return explained(dir, err)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return explained(dir, err)
	}
	defer tx.Rollback()
	return explained(dir, convert(tx, number))
}

// existing is the path of the database in dir, which has to be there. A
// mistyped directory fails instead of getting an empty one.
func existing(dir string) (string, error) {
	path, err := filepath.Abs(filepath.Join(dir, dbFile))
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return "", errors.New("数据目录中没有 Mio 的数据库，请检查 -data 参数")
	} else if err != nil {
		return "", explained(dir, err)
	}
	return path, nil
}

// openFile opens a database. Only to convert it, foreign keys are off.
func openFile(path string, foreignKeys bool) (*Store, error) {
	db, err := sql.Open("sqlite", dataSource(path, url.Values{
		"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", fmt.Sprintf("foreign_keys(%t)", foreignKeys)},
		"_txlock": {"immediate"},
	}))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return &Store{db: db, dir: filepath.Dir(path)}, nil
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

// explained says what is wrong with the disk, or whose rights are missing, if
// that is why the database could not be used.
func explained(dir string, err error) error {
	if err == nil {
		return nil
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	code := codeOf(err)
	switch {
	case code&0xff == sqlite3.SQLITE_FULL, errors.Is(err, syscall.ENOSPC):
		return fmt.Errorf("磁盘空间不足，无法写入数据目录 %s：%w", dir, err)
	case code&0xff == sqlite3.SQLITE_CORRUPT, code&0xff == sqlite3.SQLITE_NOTADB:
		return fmt.Errorf("数据库 %s 已损坏，请使用备份替换：%w", filepath.Join(dir, dbFile), err)
	case code != sqlite3.SQLITE_CANTOPEN && code != sqlite3.SQLITE_READONLY_DIRECTORY && !errors.Is(err, fs.ErrPermission):
		return err
	}
	user := ""
	// Windows has no such numbers.
	if uid := os.Getuid(); uid >= 0 {
		user = fmt.Sprintf(" %d:%d ", uid, os.Getgid())
	}
	return fmt.Errorf("当前用户%s无法读写数据目录 %s。请将该目录（使用 Docker 时为挂载的主机目录）及其中文件的所有者改为该用户：%w", user, dir, err)
}

// codeOf is what SQLite says went wrong, 0 if it was something else.
func codeOf(err error) int {
	if e, ok := errors.AsType[*sqlite.Error](err); ok {
		return e.Code()
	}
	return 0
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

// NameTaken is the error for a name or an ID that something else of the kind
// has.
type NameTaken string

func (e NameTaken) Error() string { return string(e) }

const profileNameTaken NameTaken = "已有同名的配置"

// taken has the errors by what SQLite says of the names and IDs.
var taken = map[string]NameTaken{
	"UNIQUE constraint failed: profiles.name":         profileNameTaken,
	"UNIQUE constraint failed: index 'sources_name'":  "节点库中已有同名的来源",
	"UNIQUE constraint failed: index 'sources_key'":   "节点库中已有相同的 ID",
	"UNIQUE constraint failed: index 'rulesets_name'": "规则库中已有同名的规则集",
	"UNIQUE constraint failed: index 'rulesets_key'":  "规则库中已有相同的 ID",
}

// fullDisk is an ErrStorage that people can do something about.
type fullDisk struct{}

func (fullDisk) Error() string { return "磁盘空间不足，无法保存" }
func (fullDisk) Unwrap() error { return ErrStorage }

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
	if codeOf(err)&0xff == sqlite3.SQLITE_FULL || errors.Is(err, syscall.ENOSPC) {
		return fullDisk{}
	}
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

// querier is the database, or a transaction in it.
type querier interface {
	Exec(query string, args ...any) (sql.Result, error)
	QueryRow(query string, args ...any) *sql.Row
}

// exec1 changes something that has to be there.
func exec1(db querier, query string, args ...any) error {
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
