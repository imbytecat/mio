// Package store keeps profiles, their published versions, device links, the
// libraries of sources and rule sets, and upstream snapshots in one SQLite
// database. A profile is
// a Mihomo config: the draft is the working copy, versions are immutable
// published snapshots.
package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/imbytecat/mio/internal/clientinfo"
)

var (
	ErrNotFound = errors.New("指定的项目不存在")
	ErrConflict = errors.New("草稿已在别处修改，请刷新后再试")
	ErrStorage  = errors.New("无法读写数据库，请检查数据目录")
)

// Keep at most this many published versions per profile. The version that
// devices currently receive is never pruned.
const keepVersions = 50

const schema = `
CREATE TABLE IF NOT EXISTS profiles(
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
CREATE TABLE IF NOT EXISTS versions(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  profile TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  number INTEGER NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  body TEXT NOT NULL,
  created INTEGER NOT NULL,
  UNIQUE(profile, number)
);
CREATE TABLE IF NOT EXISTS links(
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
CREATE TABLE IF NOT EXISTS visits(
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
CREATE INDEX IF NOT EXISTS visits_link ON visits(link, id);
-- The libraries every profile can use: node sources and rule sets. spec
-- is JSON the source and ruleset packages read.
CREATE TABLE IF NOT EXISTS sources(
  id TEXT PRIMARY KEY,
  name TEXT UNIQUE NOT NULL,
  position INTEGER NOT NULL DEFAULT 0,
  spec TEXT NOT NULL,
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS rulesets(
  id TEXT PRIMARY KEY,
  name TEXT UNIQUE NOT NULL,
  position INTEGER NOT NULL DEFAULT 0,
  spec TEXT NOT NULL,
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL
);
-- body stays the last column: SQLite then reads the metadata of a row
-- without walking the overflow pages of a large download.
CREATE TABLE IF NOT EXISTS upstream(
  key TEXT PRIMARY KEY,
  url TEXT NOT NULL,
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
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	} else if _, err := os.Stat(path); err != nil {
		return nil, errors.New("未找到 Mio 数据库，请检查 -data 参数")
	}
	// SQLite expects file:///C:/... on Windows.
	uriPath := filepath.ToSlash(path)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Set("_txlock", "immediate")
	u := url.URL{Scheme: "file", Path: uriPath, RawQuery: q.Encode()}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	if err := checkSchema(db); err != nil {
		db.Close()
		return nil, err
	}
	if create {
		os.Chmod(path, 0o600)
	}
	return &Store{db: db, dir: filepath.Dir(path)}, nil
}

// ErrOldSchema is a database written by an earlier Mio. Mio keeps no
// migrations: it refuses the file rather than fail on every query.
var ErrOldSchema = errors.New("数据目录中的数据库版本不兼容，请指定空目录")

// checkSchema verifies db has every column of the current schema.
func checkSchema(db *sql.DB) error {
	fresh, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return err
	}
	defer fresh.Close()
	if _, err := fresh.Exec(schema); err != nil {
		return err
	}
	want, err := schemaColumns(fresh)
	if err != nil {
		return err
	}
	have, err := schemaColumns(db)
	if err != nil {
		return err
	}
	for _, c := range want {
		if !slices.Contains(have, c) {
			return ErrOldSchema
		}
	}
	return nil
}

// schemaColumns lists the columns of db's tables as table.column.
func schemaColumns(db *sql.DB) ([]string, error) {
	rows, err := db.Query(`SELECT t.name || '.' || c.name FROM sqlite_schema t JOIN pragma_table_info(t.name) c WHERE t.type = 'table'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) DB() *sql.DB  { return s.db }
func (s *Store) Close() error { return s.db.Close() }

func now() int64 { return time.Now().Unix() }

// newID returns a short identifier for URLs. Tokens use rand.Text instead.
func newID() string { return strings.ToLower(rand.Text()[:10]) }

type VersionInfo struct {
	ID      int64  `json:"id"`
	Number  int    `json:"number"`
	Note    string `json:"note"`
	Created int64  `json:"created"`
	Size    int    `json:"size"`
}

type Version struct {
	VersionInfo
	Profile string `json:"profile"`
	Body    string `json:"body"`
}

type ProfileInfo struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	DraftRev  int64        `json:"draftRev"`
	Dirty     bool         `json:"dirty"`
	Published *VersionInfo `json:"published"`
	Links     int          `json:"links"`
	Usage     string       `json:"usage"`
	Created   int64        `json:"created"`
	Updated   int64        `json:"updated"`
}

type Profile struct {
	ProfileInfo
	Draft         string `json:"draft"`
	PublishedBody string `json:"publishedBody"`
}

const profileColumns = `p.id, p.name, p.draft_rev, p.usage, p.created, p.updated,
  v.id, v.number, v.note, v.created, length(v.body), coalesce(v.body = p.draft, 0),
  (SELECT count(*) FROM links l WHERE l.profile = p.id)`

type scanner interface{ Scan(...any) error }

func scanProfile(row scanner, extra ...any) (*Profile, error) {
	var p Profile
	var vid, vnum, vcreated, vsize sql.NullInt64
	var vnote sql.NullString
	var same bool
	dest := []any{&p.ID, &p.Name, &p.DraftRev, &p.Usage, &p.Created, &p.Updated,
		&vid, &vnum, &vnote, &vcreated, &vsize, &same, &p.Links}
	if err := row.Scan(append(dest, extra...)...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, ErrStorage
	}
	if vid.Valid {
		p.Published = &VersionInfo{ID: vid.Int64, Number: int(vnum.Int64), Note: vnote.String, Created: vcreated.Int64, Size: int(vsize.Int64)}
	}
	p.Dirty = p.Published == nil || !same
	return &p, nil
}

func (s *Store) Profiles() ([]ProfileInfo, error) {
	rows, err := s.db.Query(`SELECT ` + profileColumns + ` FROM profiles p LEFT JOIN versions v ON v.id = p.published ORDER BY p.position, p.created`)
	if err != nil {
		return nil, ErrStorage
	}
	defer rows.Close()
	list := []ProfileInfo{}
	for rows.Next() {
		p, err := scanProfile(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, p.ProfileInfo)
	}
	if rows.Err() != nil {
		return nil, ErrStorage
	}
	return list, nil
}

func (s *Store) Profile(id string) (*Profile, error) {
	var body sql.NullString
	var draft string
	row := s.db.QueryRow(`SELECT `+profileColumns+`, p.draft, v.body FROM profiles p LEFT JOIN versions v ON v.id = p.published WHERE p.id = ?`, id)
	p, err := scanProfile(row, &draft, &body)
	if err != nil {
		return nil, err
	}
	p.Draft = draft
	p.PublishedBody = body.String
	return p, nil
}

func (s *Store) CreateProfile(name, draft string) (*Profile, error) {
	id := newID()
	t := now()
	_, err := s.db.Exec(`INSERT INTO profiles(id, name, position, draft, draft_rev, created, updated)
		VALUES(?, ?, (SELECT coalesce(max(position), 0) + 1 FROM profiles), ?, 1, ?, ?)`, id, name, draft, t, t)
	if err != nil {
		return nil, ErrStorage
	}
	return s.Profile(id)
}

func (s *Store) RenameProfile(id, name string) error {
	return s.exec1(`UPDATE profiles SET name = ?, updated = ? WHERE id = ?`, name, now(), id)
}

// SetUsage chooses whose traffic and expiry devices of the profile are shown.
func (s *Store) SetUsage(id, usage string) error {
	return s.exec1(`UPDATE profiles SET usage = ? WHERE id = ?`, usage, id)
}

// ReorderProfiles assigns positions in the given order. Unknown IDs are ignored.
func (s *Store) ReorderProfiles(ids []string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return ErrStorage
	}
	defer tx.Rollback()
	for i, id := range ids {
		if _, err := tx.Exec(`UPDATE profiles SET position = ? WHERE id = ?`, i+1, id); err != nil {
			return ErrStorage
		}
	}
	if tx.Commit() != nil {
		return ErrStorage
	}
	return nil
}

func (s *Store) DeleteProfile(id string) error {
	return s.exec1(`DELETE FROM profiles WHERE id = ?`, id)
}

// SaveDraft replaces the working copy only if nobody saved since base.
func (s *Store) SaveDraft(id, draft string, base int64) (int64, error) {
	res, err := s.db.Exec(`UPDATE profiles SET draft = ?, draft_rev = draft_rev + 1, updated = ? WHERE id = ? AND draft_rev = ?`, draft, now(), id, base)
	if err != nil {
		return 0, ErrStorage
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.Profile(id); err != nil {
			return 0, err
		}
		return 0, ErrConflict
	}
	return base + 1, nil
}

// Publish snapshots the draft at revision rev. The caller validates the body
// first; this only guarantees that the reviewed draft is what gets published.
func (s *Store) Publish(id string, rev int64, note string) (*VersionInfo, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, ErrStorage
	}
	defer tx.Rollback()
	var draft string
	var current int64
	if err := tx.QueryRow(`SELECT draft, draft_rev FROM profiles WHERE id = ?`, id).Scan(&draft, &current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, ErrStorage
	}
	if current != rev {
		return nil, ErrConflict
	}
	t := now()
	var number int
	if tx.QueryRow(`SELECT coalesce(max(number), 0) + 1 FROM versions WHERE profile = ?`, id).Scan(&number) != nil {
		return nil, ErrStorage
	}
	res, err := tx.Exec(`INSERT INTO versions(profile, number, note, body, created) VALUES(?, ?, ?, ?, ?)`, id, number, note, draft, t)
	if err != nil {
		return nil, ErrStorage
	}
	vid, _ := res.LastInsertId()
	if _, err := tx.Exec(`UPDATE profiles SET published = ?, updated = ? WHERE id = ?`, vid, t, id); err != nil {
		return nil, ErrStorage
	}
	if _, err := tx.Exec(`DELETE FROM versions WHERE profile = ? AND id <> ? AND id NOT IN
		(SELECT id FROM versions WHERE profile = ? ORDER BY number DESC LIMIT ?)`, id, vid, id, keepVersions); err != nil {
		return nil, ErrStorage
	}
	if tx.Commit() != nil {
		return nil, ErrStorage
	}
	return &VersionInfo{ID: vid, Number: number, Note: note, Created: t, Size: len(draft)}, nil
}

func (s *Store) Versions(profile string) ([]VersionInfo, error) {
	rows, err := s.db.Query(`SELECT id, number, note, created, length(body) FROM versions WHERE profile = ? ORDER BY number DESC`, profile)
	if err != nil {
		return nil, ErrStorage
	}
	defer rows.Close()
	list := []VersionInfo{}
	for rows.Next() {
		var v VersionInfo
		if rows.Scan(&v.ID, &v.Number, &v.Note, &v.Created, &v.Size) != nil {
			return nil, ErrStorage
		}
		list = append(list, v)
	}
	return list, rows.Err()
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
	err := s.db.QueryRow(`SELECT id, profile, number, note, created, length(body), body FROM versions WHERE id = ?`, id).
		Scan(&v.ID, &v.Profile, &v.Number, &v.Note, &v.Created, &v.Size, &v.Body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, ErrStorage
	}
	return &v, nil
}

type Link struct {
	ID       string `json:"id"`
	Profile  string `json:"profile"`
	Token    string `json:"token"`
	Label    string `json:"label"`
	Created  int64  `json:"created"`
	LastUsed int64  `json:"lastUsed"`
	Uses     int64  `json:"uses"`
	// LastVisit is the latest request of a device, whether or not it got
	// anything. Only the panel's lists of links carry it.
	LastVisit *Visit `json:"lastVisit,omitempty"`
}

const linkColumns = `id, profile, token, label, created, last_used, uses`

// linkView selects links with their latest visit.
const linkView = `SELECT l.id, l.profile, l.token, l.label, l.created, l.last_used, l.uses,
  v.at, v.ip, v.agent, v.kind, v.name, v.version, v.error
FROM links l LEFT JOIN visits v ON v.id = (SELECT max(id) FROM visits WHERE link = l.id)`

func scanLink(row scanner) (*Link, error) {
	var l Link
	err := row.Scan(&l.ID, &l.Profile, &l.Token, &l.Label, &l.Created, &l.LastUsed, &l.Uses)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, ErrStorage
	}
	return &l, nil
}

func scanLinkView(row scanner) (*Link, error) {
	var l Link
	var at, version sql.NullInt64
	var ip, agent, kind, name, reason sql.NullString
	err := row.Scan(&l.ID, &l.Profile, &l.Token, &l.Label, &l.Created, &l.LastUsed, &l.Uses,
		&at, &ip, &agent, &kind, &name, &version, &reason)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, ErrStorage
	}
	if at.Valid {
		l.LastVisit = &Visit{At: at.Int64, IP: ip.String, Agent: agent.String, Kind: kind.String, Name: name.String,
			Version: int(version.Int64), Error: reason.String}
	}
	return &l, nil
}

func (s *Store) Links(profile string) ([]Link, error) {
	rows, err := s.db.Query(linkView+` WHERE l.profile = ? ORDER BY l.created`, profile)
	if err != nil {
		return nil, ErrStorage
	}
	defer rows.Close()
	list := []Link{}
	for rows.Next() {
		l, err := scanLinkView(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, *l)
	}
	return list, rows.Err()
}

func (s *Store) Link(id string) (*Link, error) {
	return scanLinkView(s.db.QueryRow(linkView+` WHERE l.id = ?`, id))
}

func (s *Store) LinkByToken(token string) (*Link, error) {
	return scanLink(s.db.QueryRow(`SELECT `+linkColumns+` FROM links WHERE token = ?`, token))
}

func (s *Store) CreateLink(profile, label string) (*Link, error) {
	id := newID()
	_, err := s.db.Exec(`INSERT INTO links(id, profile, token, label, created) VALUES(?, ?, ?, ?, ?)`,
		id, profile, rand.Text(), label, now())
	if err != nil {
		if _, perr := s.Profile(profile); perr != nil {
			return nil, perr
		}
		return nil, ErrStorage
	}
	return s.Link(id)
}

func (s *Store) UpdateLink(id, label string) error {
	return s.exec1(`UPDATE links SET label = ? WHERE id = ?`, label, id)
}

// RotateLink invalidates the old URL immediately. The link starts over:
// no uses, no visits.
func (s *Store) RotateLink(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return ErrStorage
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE links SET token = ?, uses = 0, last_used = 0 WHERE id = ?`, rand.Text(), id)
	if err != nil {
		return ErrStorage
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(`DELETE FROM visits WHERE link = ?`, id); err != nil {
		return ErrStorage
	}
	if tx.Commit() != nil {
		return ErrStorage
	}
	return nil
}

func (s *Store) DeleteLink(id string) error {
	return s.exec1(`DELETE FROM links WHERE id = ?`, id)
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
	At    int64  `json:"at"`
	IP    string `json:"ip"`
	Agent string `json:"agent"`
	// Kind is VisitConfig, Name the format; or VisitGeo, Name the
	// database.
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Version is the number of the published version a config came from.
	Version int `json:"version,omitempty"`
	// Error is why the device got nothing.
	Error string `json:"error,omitempty"`
}

// MarshalJSON applies to both visit history and the latest visit on a link.
// Keep the legacy agent field readable without exposing the stored header.
func (v Visit) MarshalJSON() ([]byte, error) {
	type fields Visit
	client := clientinfo.Parse(v.Agent)
	v.Agent = client.Label("未知客户端")
	return json.Marshal(struct {
		fields
		Client clientinfo.Info `json:"client"`
	}{fields(v), client})
}

// Visit records a request of a device to a link, as of now. A config the
// device got is a use of the link. Losing a visit loses nothing else, so
// failing to record one is not an error.
func (s *Store) Visit(link string, v Visit) {
	v.Agent = clientinfo.Clean(v.Agent, clientinfo.VisitLimit)
	tx, err := s.db.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	at := now()
	if _, err := tx.Exec(`INSERT INTO visits(link, at, ip, agent, kind, name, version, error) VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
		link, at, v.IP, v.Agent, v.Kind, v.Name, v.Version, v.Error); err != nil {
		return
	}
	if v.Kind == VisitConfig && v.Error == "" {
		if _, err := tx.Exec(`UPDATE links SET last_used = ?, uses = uses + 1 WHERE id = ?`, at, link); err != nil {
			return
		}
	}
	if _, err := tx.Exec(`DELETE FROM visits WHERE link = ? AND id <= (SELECT id FROM visits WHERE link = ? ORDER BY id DESC LIMIT 1 OFFSET ?)`,
		link, link, keepVisits); err != nil {
		return
	}
	tx.Commit()
}

// Visits lists what devices asked a link for, newest first.
func (s *Store) Visits(link string) ([]Visit, error) {
	if _, err := s.Link(link); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT at, ip, agent, kind, name, version, error FROM visits WHERE link = ? ORDER BY id DESC`, link)
	if err != nil {
		return nil, ErrStorage
	}
	defer rows.Close()
	list := []Visit{}
	for rows.Next() {
		var v Visit
		if err := rows.Scan(&v.At, &v.IP, &v.Agent, &v.Kind, &v.Name, &v.Version, &v.Error); err != nil {
			return nil, ErrStorage
		}
		list = append(list, v)
	}
	if rows.Err() != nil {
		return nil, ErrStorage
	}
	return list, nil
}

// Snapshot is the last known state of one upstream URL. Body is the last
// successful download, kept when a later attempt fails.
type Snapshot struct {
	Key       string
	URL       string
	Info      string
	Fetched   int64
	Attempted int64
	Error     string
	// Hash identifies the content of Body.
	Hash string
	Size int
	Body []byte
}

const snapshotColumns = `key, url, info, fetched, attempted, error, hash, coalesce(length(body), 0)`

func (s *Store) snapshot(key string, withBody bool) (*Snapshot, error) {
	var sn Snapshot
	dest := []any{&sn.Key, &sn.URL, &sn.Info, &sn.Fetched, &sn.Attempted, &sn.Error, &sn.Hash, &sn.Size}
	query := `SELECT ` + snapshotColumns
	if withBody {
		query += `, body`
		dest = append(dest, &sn.Body)
	}
	err := s.db.QueryRow(query+` FROM upstream WHERE key = ?`, key).Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, ErrStorage
	}
	return &sn, nil
}

// SnapshotInfo returns a snapshot without its body.
func (s *Store) SnapshotInfo(key string) (*Snapshot, error) { return s.snapshot(key, false) }

// Snapshot returns a snapshot with its body.
func (s *Store) Snapshot(key string) (*Snapshot, error) { return s.snapshot(key, true) }

// PutSnapshot records a successful download, setting its Hash and Size.
func (s *Store) PutSnapshot(sn *Snapshot) error {
	sum := sha256.Sum256(sn.Body)
	sn.Hash, sn.Size = hex.EncodeToString(sum[:]), len(sn.Body)
	_, err := s.db.Exec(`INSERT INTO upstream(key, url, info, fetched, attempted, error, hash, body) VALUES(?, ?, ?, ?, ?, '', ?, ?)
		ON CONFLICT(key) DO UPDATE SET url = excluded.url, info = excluded.info, fetched = excluded.fetched,
		attempted = excluded.attempted, error = '', hash = excluded.hash, body = excluded.body`,
		sn.Key, sn.URL, sn.Info, sn.Fetched, sn.Attempted, sn.Hash, sn.Body)
	if err != nil {
		return ErrStorage
	}
	return nil
}

// FailSnapshot records a failed download and keeps the last good body.
func (s *Store) FailSnapshot(key, url string, attempted int64, msg string) error {
	_, err := s.db.Exec(`INSERT INTO upstream(key, url, attempted, error) VALUES(?, ?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET url = excluded.url, attempted = excluded.attempted, error = excluded.error`,
		key, url, attempted, msg)
	if err != nil {
		return ErrStorage
	}
	return nil
}

// PruneSnapshots deletes the snapshots not in keep that nobody tried to
// download since before, and reports how many it deleted.
func (s *Store) PruneSnapshots(keep []string, before int64) (int64, error) {
	if keep == nil {
		keep = []string{} // JSON null would match no key, and keep everything.
	}
	list, err := json.Marshal(keep)
	if err != nil {
		return 0, err
	}
	res, err := s.db.Exec(`DELETE FROM upstream WHERE attempted < ? AND key NOT IN (SELECT value FROM json_each(?))`, before, string(list))
	if err != nil {
		return 0, ErrStorage
	}
	return res.RowsAffected()
}

func (s *Store) exec1(query string, args ...any) error {
	res, err := s.db.Exec(query, args...)
	if err != nil {
		return ErrStorage
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
