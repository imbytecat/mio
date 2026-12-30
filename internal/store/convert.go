package store

import (
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
)

// oldest is the format of Mio 7.1.0, the first that is converted.
const oldest = 4

// conversions take a database from one format to the next, the first of them
// from the oldest. Backups go through them as well. A step stays as it is once
// it was pushed, as every push is released as a nightly.
//
// To change a table that others refer to, fill a new one, drop the old one, and
// only then give the new one its name.
var conversions = [...]func(*sql.Tx) error{
	// The store has all tables now, also in a backup, where those that are not
	// for it are empty. What a key may do has a name instead of a rank.
	statements(`
CREATE TABLE IF NOT EXISTS admin(
  id INTEGER PRIMARY KEY CHECK (id = 1),
  password_hash TEXT NOT NULL,
  generation INTEGER NOT NULL
);
INSERT OR IGNORE INTO admin(id, password_hash, generation) VALUES(1, '', 0);
CREATE TABLE IF NOT EXISTS sessions(token TEXT PRIMARY KEY, data BLOB NOT NULL, expiry REAL NOT NULL);
CREATE INDEX IF NOT EXISTS sessions_expiry_idx ON sessions(expiry);
CREATE TABLE IF NOT EXISTS visits(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  device TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  at INTEGER NOT NULL,
  ip TEXT NOT NULL,
  agent TEXT NOT NULL,
  kind TEXT NOT NULL,
  name TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS visits_device ON visits(device, id);
CREATE TABLE IF NOT EXISTS upstream(
  key TEXT PRIMARY KEY,
  way TEXT NOT NULL DEFAULT '',
  info TEXT NOT NULL DEFAULT '',
  fetched INTEGER NOT NULL DEFAULT 0,
  changed INTEGER NOT NULL DEFAULT 0,
  attempted INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  hash TEXT NOT NULL DEFAULT '',
  body BLOB
);
CREATE TABLE IF NOT EXISTS mcp_keys(id, name, digest, prefix, access, profile, created, expires, last_used);
ALTER TABLE mcp_keys RENAME TO ranked_keys;
CREATE TABLE mcp_keys(
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  digest BLOB NOT NULL UNIQUE,
  prefix TEXT NOT NULL,
  access TEXT NOT NULL,
  profile TEXT REFERENCES profiles(id) ON DELETE CASCADE,
  created INTEGER NOT NULL,
  expires INTEGER NOT NULL,
  last_used INTEGER NOT NULL DEFAULT 0
);
INSERT INTO mcp_keys(id, name, digest, prefix, access, profile, created, expires, last_used)
  SELECT id, name, digest, prefix, CASE access WHEN 1 THEN 'inspect' WHEN 2 THEN 'read' WHEN 3 THEN 'edit' ELSE 'publish' END,
    profile, created, expires, last_used FROM ranked_keys ORDER BY rowid;
DROP TABLE ranked_keys;
`),
	// The library is in an order of its own. Sources can be switched off, and so
	// can nodes written by hand, and what configs have. Agents can change where
	// Geo databases come from, and what sources are downloaded through.
	statements(`
ALTER TABLE geo RENAME TO inside;
CREATE TABLE geo(
  name TEXT PRIMARY KEY,
  url TEXT NOT NULL,
  outside INTEGER NOT NULL DEFAULT 0
);
INSERT INTO geo(name, url) SELECT name, url FROM inside;
DROP TABLE inside;
ALTER TABLE sources RENAME TO unordered;
CREATE TABLE sources(
  id TEXT PRIMARY KEY,
  rev INTEGER NOT NULL DEFAULT 1,
  position INTEGER NOT NULL DEFAULT 0,
  spec TEXT NOT NULL,
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL
);
INSERT INTO sources(id, rev, position, spec, created, updated)
  SELECT id, rev, row_number() OVER (ORDER BY created, rowid), spec, created, updated FROM unordered ORDER BY rowid;
DROP TABLE unordered;
CREATE UNIQUE INDEX sources_name ON sources(spec ->> 'name');
ALTER TABLE rulesets RENAME TO unordered;
CREATE TABLE rulesets(
  id TEXT PRIMARY KEY,
  rev INTEGER NOT NULL DEFAULT 1,
  position INTEGER NOT NULL DEFAULT 0,
  spec TEXT NOT NULL,
  created INTEGER NOT NULL,
  updated INTEGER NOT NULL
);
INSERT INTO rulesets(id, rev, position, spec, created, updated)
  SELECT id, rev, row_number() OVER (ORDER BY created, rowid), spec, created, updated FROM unordered ORDER BY rowid;
DROP TABLE unordered;
CREATE UNIQUE INDEX rulesets_name ON rulesets(spec ->> 'name');
`),
	addIDs,
	// A source can have a script, and texts for it. There is nothing to convert,
	// but a Mio from before would lose them.
	func(*sql.Tx) error { return nil },
	// Agents get to see these texts, but for secret ones. They saw none so far, so
	// all there are become secret.
	statements(`
UPDATE sources SET spec = json_set(json_remove(spec, '$.params'), '$.variables', json((
  SELECT json_group_object(key, json_object('value', value, 'secret', json('true'))) FROM json_each(spec, '$.params')
))) WHERE spec -> '$.params' IS NOT NULL;
`),
	// Scripts fetch what they need themselves. A device can be someone else's, who
	// gets nodes of the library instead of a config, and can be switched off.
	func(tx *sql.Tx) error {
		if err := scriptsFetch(tx); err != nil {
			return err
		}
		return statements(`
ALTER TABLE visits RENAME TO visits_before;
ALTER TABLE devices RENAME TO devices_before;
CREATE TABLE devices(
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  token TEXT UNIQUE NOT NULL,
  profile TEXT REFERENCES profiles(id) ON DELETE CASCADE,
  sources TEXT,
  disabled INTEGER NOT NULL DEFAULT 0,
  created INTEGER NOT NULL,
  last_used INTEGER NOT NULL DEFAULT 0,
  uses INTEGER NOT NULL DEFAULT 0,
  CHECK ((profile IS NULL) <> (sources IS NULL))
);
CREATE TABLE visits(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  device TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  at INTEGER NOT NULL,
  ip TEXT NOT NULL,
  agent TEXT NOT NULL,
  kind TEXT NOT NULL,
  name TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT ''
);
INSERT INTO devices(id, name, token, profile, created, last_used, uses)
  SELECT id, name, token, profile, created, last_used, uses FROM devices_before ORDER BY rowid;
INSERT INTO visits(id, device, at, ip, agent, kind, name, version, error)
  SELECT id, device, at, ip, agent, kind, name, version, error FROM visits_before ORDER BY id;
DROP TABLE visits_before;
DROP TABLE devices_before;
CREATE INDEX visits_device ON visits(device, id);
`)(tx)
	},
	// Rule sets written by hand are read line by line.
	spellSuffixes,
}

func statements(text string) func(*sql.Tx) error {
	return func(tx *sql.Tx) error {
		_, err := tx.Exec(text)
		return err
	}
}

// formatOf reads the format of a database, which is 0 for one without
// anything in it.
func formatOf(q querier) (int, error) {
	var tables, number int
	err := q.QueryRow(`SELECT (SELECT count(*) FROM sqlite_schema), user_version FROM pragma_user_version`).Scan(&tables, &number)
	if err != nil || tables == 0 {
		return 0, err
	}
	if number < oldest {
		return number, ErrOlder
	}
	if number > format {
		return number, ErrNewer
	}
	return number, nil
}

// convert takes a database to the format of today. Its foreign keys have to be
// off: with a table that is dropped, SQLite would delete all that refers to it.
func convert(tx *sql.Tx, from int) error {
	before, err := orphans(tx)
	if err != nil {
		return err
	}
	for i, step := range conversions[from-oldest:] {
		if err := step(tx); err != nil {
			return fmt.Errorf("无法将数据库从格式 %d 升级到 %d：%w", from+i, from+i+1, err)
		}
	}
	if after, err := orphans(tx); err != nil {
		return err
	} else if after > before {
		return fmt.Errorf("无法升级数据库：有 %d 项内容将失去所属的配置或设备", after-before)
	}
	return setFormat(tx)
}

// orphans counts the rows that refer to something that is not there.
func orphans(tx *sql.Tx) (n int, err error) {
	err = tx.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&n)
	return n, err
}

func setFormat(tx *sql.Tx) error {
	_, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, format))
	return err
}

// upToDate creates the tables of a new database, and converts an older one. It
// refuses one it cannot read.
func upToDate(path string) error {
	s, err := openFile(path, false)
	if err != nil {
		return err
	}
	defer s.Close()
	from, err := formatOf(s.db)
	if err != nil || from == format {
		return err
	}
	var kept string
	if from > 0 {
		if kept, err = s.keepCopy(); err != nil {
			return err
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if from > 0 {
		err = convert(tx, from)
	} else if _, err = tx.Exec(schema); err == nil {
		err = setFormat(tx)
	}
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if from > 0 {
		slog.Info("已升级数据库，并备份原数据库", "format", format, "backup", kept)
	}
	return nil
}

// keepCopy puts a copy of the whole database next to it, in place of an
// earlier one. The Mio from before can go on with it.
func (s *Store) keepCopy() (string, error) {
	path, err := s.vacuumInto("update-")
	if err != nil {
		return "", err
	}
	to := filepath.Join(s.dir, "mio-before-update.sqlite")
	if err := os.Rename(path, to); err != nil {
		os.Remove(path)
		return "", err
	}
	return to, nil
}
