// Package store keeps profiles, their published versions, device links, the
// libraries of sources and rule sets, and upstream snapshots in one SQLite
// database. The draft of a profile is the working copy, versions are
// immutable published snapshots.
package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/imbytecat/mio/internal/clientinfo"
)

var (
	ErrNotFound = errors.New("指定的项目不存在")
	ErrConflict = errors.New("草稿已在别处修改，请刷新后再试")
	ErrStorage  = errors.New("无法读写数据库，请检查数据目录")
	// ErrFormat is returned for a database this Mio cannot read, which stays
	// as it is.
	ErrFormat = errors.New("数据目录中的数据库由其他版本的 Mio 创建，此版本无法读取。原有数据未改动，请指定空目录")
)

// format numbers what a database looks like: its tables, and the configs and
// specs kept in them. Mio reads no other than this one, so a change to any of
// it takes another number.
const format = 1

// Keep at most this many published versions per profile. The version that
// devices currently receive is never pruned.
const keepVersions = 50

const schema = `
CREATE TABLE profiles(
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  position INTEGER NOT NULL DEFAULT 0,
  draft TEXT NOT NULL,
  draft_rev INTEGER NOT NULL DEFAULT 1,
  published INTEGER,
  -- Whose traffic and expiry devices are shown: '' the first
  -- subscription reporting them, '*' all added up, or a provider's name.
  usage TEXT NOT NULL DEFAULT '',
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL
);
CREATE TABLE versions(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  profile TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  number INTEGER NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  body TEXT NOT NULL,
  created INTEGER NOT NULL,
  UNIQUE(profile, number)
);
CREATE TABLE links(
  id TEXT PRIMARY KEY,
  profile TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  token TEXT UNIQUE NOT NULL,
  label TEXT NOT NULL,
  created INTEGER NOT NULL,
  last_used INTEGER NOT NULL DEFAULT 0,
  uses INTEGER NOT NULL DEFAULT 0
);
-- What devices asked the links for, the latest keepVisits of each. Not
-- user data: backups leave it out.
CREATE TABLE visits(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  link TEXT NOT NULL REFERENCES links(id) ON DELETE CASCADE,
  at INTEGER NOT NULL,
  ip TEXT NOT NULL,
  agent TEXT NOT NULL,
  -- 'config' in the format name, or 'geo' the database name.
  kind TEXT NOT NULL,
  name TEXT NOT NULL,
  -- The published version a config came from.
  version INTEGER NOT NULL DEFAULT 0,
  -- Why the device got nothing; '' when it got the file.
  error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX visits_link ON visits(link, id);
-- The libraries every profile can use: node sources and rule sets. spec
-- is the JSON of a source.Spec or a ruleset.Spec.
CREATE TABLE sources(
  id TEXT PRIMARY KEY,
  spec TEXT NOT NULL,
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL
);
CREATE UNIQUE INDEX sources_name ON sources(spec ->> 'name');
CREATE TABLE rulesets(
  id TEXT PRIMARY KEY,
  spec TEXT NOT NULL,
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL
);
CREATE UNIQUE INDEX rulesets_name ON rulesets(spec ->> 'name');
-- body stays the last column: SQLite then reads the metadata of a row
-- without walking the overflow pages of a large download.
CREATE TABLE upstream(
  key TEXT PRIMARY KEY,
  info TEXT NOT NULL DEFAULT '',
  fetched INTEGER NOT NULL DEFAULT 0,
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
		err = secureFile(path)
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
		return nil, err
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
	if _, err := os.Stat(path); err != nil {
		return errors.New("未找到 Mio 数据库，请检查 -data 参数")
	}
	db, err := sql.Open("sqlite", dataSource(path, url.Values{"mode": {"ro"}, "_pragma": {"busy_timeout(5000)"}}))
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = readable(db)
	return err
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

// failed is the error for what a query failed with. Only the log says why.
func failed(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	}
	slog.Error("数据库操作失败", "error", err)
	return ErrStorage
}

type scanner interface{ Scan(...any) error }

// all reads what a query found.
func all[T any](rows *sql.Rows, err error, scan func(scanner) (T, error)) ([]T, error) {
	if err != nil {
		return nil, failed(err)
	}
	defer rows.Close()
	var list []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, failed(err)
		}
		list = append(list, v)
	}
	return list, failed(rows.Err())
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
		return failed(err)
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
		return failed(err)
	}
	defer tx.Rollback()
	if err := do(tx); err != nil {
		return err
	}
	return failed(tx.Commit())
}

type VersionInfo struct {
	ID      int64
	Number  int
	Note    string
	Created int64
	Size    int
}

type Version struct {
	VersionInfo
	Profile string
	Body    string
}

type ProfileInfo struct {
	ID        string
	Name      string
	DraftRev  int64
	Dirty     bool
	Published *VersionInfo
	Links     int
	Usage     string
	Created   int64
	Updated   int64
}

type Profile struct {
	ProfileInfo
	Draft         string
	PublishedBody string
}

const (
	profileColumns = `p.id, p.name, p.draft_rev, coalesce(v.body <> p.draft, 1), p.usage, p.created, p.updated,
  (SELECT count(*) FROM links WHERE profile = p.id),
  coalesce(v.id, 0), coalesce(v.number, 0), coalesce(v.note, ''), coalesce(v.created, 0), coalesce(octet_length(v.body), 0)`
	profileTables = ` FROM profiles p LEFT JOIN versions v ON v.id = p.published `
)

// scanProfile reads profileColumns, and into more what a query has after
// them.
func scanProfile(row scanner, more ...any) (ProfileInfo, error) {
	var p ProfileInfo
	var v VersionInfo
	err := row.Scan(append([]any{&p.ID, &p.Name, &p.DraftRev, &p.Dirty, &p.Usage, &p.Created, &p.Updated,
		&p.Links, &v.ID, &v.Number, &v.Note, &v.Created, &v.Size}, more...)...)
	if v.ID != 0 {
		p.Published = &v
	}
	return p, err
}

func (s *Store) Profiles() ([]ProfileInfo, error) {
	rows, err := s.db.Query(`SELECT ` + profileColumns + profileTables + `ORDER BY p.position, p.created`)
	return all(rows, err, func(row scanner) (ProfileInfo, error) { return scanProfile(row) })
}

func (s *Store) Profile(id string) (*Profile, error) {
	var draft, body string
	row := s.db.QueryRow(`SELECT `+profileColumns+`, p.draft, coalesce(v.body, '')`+profileTables+`WHERE p.id = ?`, id)
	info, err := scanProfile(row, &draft, &body)
	if err != nil {
		return nil, failed(err)
	}
	return &Profile{info, draft, body}, nil
}

func (s *Store) CreateProfile(name, draft string) (*Profile, error) {
	id, t := newID(), now()
	if err := exec1(s.db, `INSERT INTO profiles(id, name, position, draft, created, updated)
		VALUES(?, ?, (SELECT coalesce(max(position), 0) + 1 FROM profiles), ?, ?, ?)`, id, name, draft, t, t); err != nil {
		return nil, err
	}
	return s.Profile(id)
}

func (s *Store) RenameProfile(id, name string) error {
	return exec1(s.db, `UPDATE profiles SET name = ?, updated = ? WHERE id = ?`, name, now(), id)
}

// SetUsage chooses whose traffic and expiry devices of the profile are shown.
func (s *Store) SetUsage(id, usage string) error {
	return exec1(s.db, `UPDATE profiles SET usage = ? WHERE id = ?`, usage, id)
}

// ReorderProfiles assigns positions in the given order. Unknown IDs are ignored.
func (s *Store) ReorderProfiles(ids []string) error {
	return s.atomically(func(tx *sql.Tx) error {
		for i, id := range ids {
			if _, err := tx.Exec(`UPDATE profiles SET position = ? WHERE id = ?`, i+1, id); err != nil {
				return failed(err)
			}
		}
		return nil
	})
}

func (s *Store) DeleteProfile(id string) error {
	return exec1(s.db, `DELETE FROM profiles WHERE id = ?`, id)
}

// ProfilesMentioning names the profiles whose draft or published version
// contains text, in the panel's order.
func (s *Store) ProfilesMentioning(text string) ([]string, error) {
	rows, err := s.db.Query(`SELECT p.name`+profileTables+`WHERE instr(p.draft, ?) > 0 OR instr(v.body, ?) > 0
		ORDER BY p.position, p.created`, text, text)
	return all(rows, err, scanText)
}

// SaveDraft replaces the working copy only if nobody saved since base.
func (s *Store) SaveDraft(id, draft string, base int64) (int64, error) {
	err := exec1(s.db, `UPDATE profiles SET draft = ?, draft_rev = draft_rev + 1, updated = ? WHERE id = ? AND draft_rev = ?`,
		draft, now(), id, base)
	return base + 1, s.outdated(id, err)
}

// outdated tells a profile that is gone from one with a draft of another
// revision, when there was none with the revision asked for.
func (s *Store) outdated(id string, err error) error {
	if !errors.Is(err, ErrNotFound) {
		return err
	}
	if _, err := s.Profile(id); err != nil {
		return err
	}
	return ErrConflict
}

const versionColumns = `id, number, note, created, octet_length(body)`

func scanVersion(row scanner) (VersionInfo, error) {
	var v VersionInfo
	err := row.Scan(&v.ID, &v.Number, &v.Note, &v.Created, &v.Size)
	return v, err
}

// Publish snapshots the draft at revision rev. The caller validates the body
// first; this only guarantees that the reviewed draft is what gets published.
func (s *Store) Publish(id string, rev int64, note string) (*VersionInfo, error) {
	var v VersionInfo
	err := s.atomically(func(tx *sql.Tx) error {
		var err error
		if v, err = scanVersion(tx.QueryRow(`INSERT INTO versions(profile, number, note, body, created)
			SELECT id, (SELECT coalesce(max(number), 0) + 1 FROM versions WHERE profile = p.id), ?, draft, ?
			FROM profiles p WHERE id = ? AND draft_rev = ? RETURNING `+versionColumns, note, now(), id, rev)); err != nil {
			return failed(err)
		}
		if err := exec1(tx, `UPDATE profiles SET published = ?, updated = ? WHERE id = ?`, v.ID, v.Created, id); err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM versions WHERE profile = ? AND number <= ?`, id, v.Number-keepVersions)
		return failed(err)
	})
	if err != nil {
		return nil, s.outdated(id, err)
	}
	return &v, nil
}

func (s *Store) Versions(profile string) ([]VersionInfo, error) {
	rows, err := s.db.Query(`SELECT `+versionColumns+` FROM versions WHERE profile = ? ORDER BY number DESC`, profile)
	return all(rows, err, scanVersion)
}

// VersionWithBody is the number of the newest version of a profile with
// exactly this body, or 0 when there is none.
func (s *Store) VersionWithBody(profile, body string) int {
	var number int
	s.db.QueryRow(`SELECT number FROM versions WHERE profile = ? AND body = ? ORDER BY number DESC LIMIT 1`, profile, body).Scan(&number)
	return number
}

func (s *Store) Version(id int64) (*Version, error) {
	var v Version
	err := s.db.QueryRow(`SELECT profile, body, `+versionColumns+` FROM versions WHERE id = ?`, id).
		Scan(&v.Profile, &v.Body, &v.ID, &v.Number, &v.Note, &v.Created, &v.Size)
	if err != nil {
		return nil, failed(err)
	}
	return &v, nil
}

type Link struct {
	ID       string
	Profile  string
	Token    string
	Label    string
	Created  int64
	LastUsed int64
	Uses     int64
	// LastVisit is the latest request of a device, whether or not it got
	// anything.
	LastVisit *Visit
}

const linkQuery = `SELECT l.id, l.profile, l.token, l.label, l.created, l.last_used, l.uses,
  coalesce(v.at, 0), coalesce(v.ip, ''), coalesce(v.agent, ''), coalesce(v.kind, ''), coalesce(v.name, ''),
  coalesce(v.version, 0), coalesce(v.error, '')
FROM links l LEFT JOIN visits v ON v.id = (SELECT max(id) FROM visits WHERE link = l.id) `

func scanLink(row scanner) (Link, error) {
	var l Link
	var v Visit
	err := row.Scan(&l.ID, &l.Profile, &l.Token, &l.Label, &l.Created, &l.LastUsed, &l.Uses,
		&v.At, &v.IP, &v.Agent, &v.Kind, &v.Name, &v.Version, &v.Error)
	if v.At != 0 {
		l.LastVisit = &v
	}
	return l, err
}

func (s *Store) Links(profile string) ([]Link, error) {
	rows, err := s.db.Query(linkQuery+`WHERE l.profile = ? ORDER BY l.created`, profile)
	return all(rows, err, scanLink)
}

func (s *Store) Link(id string) (*Link, error) { return s.link(`WHERE l.id = ?`, id) }

func (s *Store) LinkByToken(token string) (*Link, error) { return s.link(`WHERE l.token = ?`, token) }

func (s *Store) link(where, value string) (*Link, error) {
	l, err := scanLink(s.db.QueryRow(linkQuery+where, value))
	if err != nil {
		return nil, failed(err)
	}
	return &l, nil
}

func (s *Store) CreateLink(profile, label string) (*Link, error) {
	if _, err := s.Profile(profile); err != nil {
		return nil, err
	}
	id := newID()
	if err := exec1(s.db, `INSERT INTO links(id, profile, token, label, created) VALUES(?, ?, ?, ?, ?)`,
		id, profile, rand.Text(), label, now()); err != nil {
		return nil, err
	}
	return s.Link(id)
}

func (s *Store) UpdateLink(id, label string) error {
	return exec1(s.db, `UPDATE links SET label = ? WHERE id = ?`, label, id)
}

// RotateLink invalidates the old URL immediately. The link starts over:
// no uses, no visits.
func (s *Store) RotateLink(id string) error {
	return s.atomically(func(tx *sql.Tx) error {
		if err := exec1(tx, `UPDATE links SET token = ?, uses = 0, last_used = 0 WHERE id = ?`, rand.Text(), id); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM visits WHERE link = ?`, id)
		return failed(err)
	})
}

func (s *Store) DeleteLink(id string) error {
	return exec1(s.db, `DELETE FROM links WHERE id = ?`, id)
}

// keepVisits is how many requests of devices a link remembers.
const keepVisits = 200

// What a device asks a link for.
const (
	VisitConfig = "config"
	VisitGeo    = "geo"
)

// Visit is one request of a device to a link.
type Visit struct {
	At    int64
	IP    string
	Agent string
	// Kind is VisitConfig, Name the format; or VisitGeo, Name the
	// database.
	Kind string
	Name string
	// Version is the number of the published version a config came from.
	Version int
	// Error is why the device got nothing.
	Error string
}

// Visit records a request of a device to a link, as of now. A config the
// device got is a use of the link. Losing a visit loses nothing else, so
// failing to record one is not an error.
func (s *Store) Visit(link string, v Visit) {
	at := now()
	s.atomically(func(tx *sql.Tx) error {
		if err := exec1(tx, `INSERT INTO visits(link, at, ip, agent, kind, name, version, error) VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
			link, at, v.IP, clientinfo.Clean(v.Agent, clientinfo.VisitLimit), v.Kind, v.Name, v.Version, v.Error); err != nil {
			return err
		}
		if v.Kind == VisitConfig && v.Error == "" {
			if err := exec1(tx, `UPDATE links SET last_used = ?, uses = uses + 1 WHERE id = ?`, at, link); err != nil {
				return err
			}
		}
		_, err := tx.Exec(`DELETE FROM visits WHERE link = ? AND id <= (SELECT id FROM visits WHERE link = ? ORDER BY id DESC LIMIT 1 OFFSET ?)`,
			link, link, keepVisits)
		return failed(err)
	})
}

// Visits lists what devices asked a link for, newest first.
func (s *Store) Visits(link string) ([]Visit, error) {
	if _, err := s.Link(link); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT at, ip, agent, kind, name, version, error FROM visits WHERE link = ? ORDER BY id DESC`, link)
	return all(rows, err, func(row scanner) (Visit, error) {
		var v Visit
		err := row.Scan(&v.At, &v.IP, &v.Agent, &v.Kind, &v.Name, &v.Version, &v.Error)
		return v, err
	})
}

// Snapshot is the last known state of one upstream URL. Body is the last
// successful download, kept when a later attempt fails.
type Snapshot struct {
	Key       string
	Info      string
	Fetched   int64
	Attempted int64
	Error     string
	// Hash identifies the content of Body.
	Hash string
	Size int
	Body []byte
}

// SnapshotInfo returns a snapshot without its body.
func (s *Store) SnapshotInfo(key string) (*Snapshot, error) { return s.snapshot(key, false) }

// Snapshot returns a snapshot with its body.
func (s *Store) Snapshot(key string) (*Snapshot, error) { return s.snapshot(key, true) }

func (s *Store) snapshot(key string, withBody bool) (*Snapshot, error) {
	var sn Snapshot
	err := s.db.QueryRow(`SELECT key, info, fetched, attempted, error, hash, coalesce(length(body), 0), CASE WHEN ? THEN body END
		FROM upstream WHERE key = ?`, withBody, key).
		Scan(&sn.Key, &sn.Info, &sn.Fetched, &sn.Attempted, &sn.Error, &sn.Hash, &sn.Size, &sn.Body)
	if err != nil {
		return nil, failed(err)
	}
	return &sn, nil
}

// PutSnapshot records a successful download, setting its Hash and Size.
func (s *Store) PutSnapshot(sn *Snapshot) error {
	sum := sha256.Sum256(sn.Body)
	sn.Hash, sn.Size = hex.EncodeToString(sum[:]), len(sn.Body)
	return exec1(s.db, `INSERT OR REPLACE INTO upstream(key, info, fetched, attempted, hash, body) VALUES(?, ?, ?, ?, ?, ?)`,
		sn.Key, sn.Info, sn.Fetched, sn.Attempted, sn.Hash, sn.Body)
}

// FailSnapshot records a failed download and keeps the last good body.
func (s *Store) FailSnapshot(key string, attempted int64, msg string) error {
	return exec1(s.db, `INSERT INTO upstream(key, attempted, error) VALUES(?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET attempted = excluded.attempted, error = excluded.error`, key, attempted, msg)
}

// PruneSnapshots deletes the snapshots not in keep that nobody tried to
// download since before, and reports how many it deleted.
func (s *Store) PruneSnapshots(keep []string, before int64) (int64, error) {
	// JSON null would match no key, and keep everything.
	list, err := json.Marshal(append([]string{}, keep...))
	if err != nil {
		return 0, err
	}
	res, err := s.db.Exec(`DELETE FROM upstream WHERE attempted < ? AND key NOT IN (SELECT value FROM json_each(?))`, before, string(list))
	if err != nil {
		return 0, failed(err)
	}
	return res.RowsAffected()
}
