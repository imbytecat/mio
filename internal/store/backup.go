package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"

	sqlite3 "modernc.org/sqlite/lib"
)

var (
	// ErrBackup is returned when a file given to Restore is not an intact
	// database of Mio.
	ErrBackup = errors.New("该文件不是 Mio 的备份")
	// ErrBackupData is returned when the tables of a backup do not load.
	ErrBackupData = errors.New("备份已损坏，无法恢复")
)

// A backup is a database that Mio can start with. It holds what the user made,
// in these tables. Those with the password, sessions, keys, visits and
// downloads are empty: restoring must neither log anyone out nor change the
// password, and Mio downloads everything again.
//
// Listed in the order they can be inserted; deleting goes the other way.
var backupTables = []string{"sources", "rulesets", "geo", "profiles", "versions", "devices"}

// unfinished ends the names of the files a copy of the database is written to
// or read from. They are gone afterwards, unless Mio is killed. SQLite may
// leave its own next to them then, with more in them than belongs into a
// backup.
const unfinished = "*.tmp"

func removeUnfinished(dir string) {
	for _, name := range []string{"backup-", "restore-", "update-"} {
		left, _ := filepath.Glob(filepath.Join(dir, name+unfinished+"*"))
		for _, path := range left {
			os.Remove(path)
		}
	}
}

// vacuumInto writes a consistent copy of the database to a new temporary file
// in the data directory.
func (s *Store) vacuumInto(name string) (string, error) {
	f, err := os.CreateTemp(s.dir, name+unfinished)
	if err != nil {
		return "", err
	}
	path := f.Name()
	f.Close()
	// VACUUM INTO accepts an empty file and reads one snapshot, even in WAL mode.
	_, err = s.db.Exec(`VACUUM INTO ?`, path)
	if err == nil {
		err = flush(path)
	}
	if err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

// flush waits until a file is on the disk, which VACUUM INTO does not.
func flush(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// Export writes a backup to a new temporary file in the data directory and
// returns its path. The caller removes it.
func (s *Store) Export() (string, error) {
	path, err := s.vacuumInto("backup-")
	if err != nil {
		return "", Failed(err)
	}
	if err := stripBackup(path); err != nil {
		os.Remove(path)
		return "", Failed(err)
	}
	return path, nil
}

// ExportTo writes a backup to a file, which only its owner can read: there are
// passwords of nodes in it. What the file had in it stays until the backup is
// complete.
func (s *Store) ExportTo(path string) error {
	if file, err := filepath.EvalSymlinks(path); err == nil {
		path = file
	}
	if there, err := os.Stat(path); err == nil {
		if !there.Mode().IsRegular() {
			return fmt.Errorf("%s 不是文件，请指定文件名", path)
		}
		for _, end := range []string{"", "-wal", "-shm"} {
			own, err := os.Stat(filepath.Join(s.dir, dbFile+end))
			if err == nil && os.SameFile(own, there) {
				return fmt.Errorf("Mio 正在使用 %s，请更换文件名", path)
			}
		}
	}
	backup, err := s.Export()
	if err != nil {
		return err
	}
	defer os.Remove(backup)
	if err := replace(path, backup); err != nil {
		return fmt.Errorf("无法写入 %s：%w", path, err)
	}
	return nil
}

// replace puts a copy of another file in place of the one at path, at once.
func replace(path, with string) error {
	from, err := os.Open(with)
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+"."+unfinished)
	if err != nil {
		return err
	}
	defer os.Remove(to.Name())
	_, err = io.Copy(to, from)
	if err := errors.Join(err, to.Sync(), to.Close()); err != nil {
		return err
	}
	return os.Rename(to.Name(), path)
}

// stripBackup empties every table that is not for a backup, and compacts the
// file.
func stripBackup(path string) error {
	db, err := sql.Open("sqlite", dataSource(path, nil))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	rows, err := db.Query(`SELECT name FROM sqlite_schema WHERE type = 'table'`)
	tables, err := all(rows, err, scanText)
	if err != nil {
		return err
	}
	for _, name := range tables {
		if slices.Contains(backupTables, name) {
			continue
		}
		if _, err := db.Exec(`DELETE FROM "` + name + `"`); err != nil {
			return err
		}
	}
	// A single file, whatever journal mode the copy inherited, with nothing
	// left of what was deleted.
	_, err = db.Exec(firstAdmin + `PRAGMA journal_mode = DELETE; VACUUM`)
	return err
}

// errReader remembers why reading the upload failed, to tell it apart from
// failing to write it to disk.
type errReader struct {
	r   io.Reader
	err error
}

func (e *errReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err != nil && err != io.EOF {
		e.err = err
	}
	return n, err
}

// received puts an upload into a file next to the database, and prepares it as
// a backup. An error from reading r is returned as it is.
func (s *Store) received(ctx context.Context, r io.Reader) (path string, err error) {
	f, err := os.CreateTemp(s.dir, "restore-"+unfinished)
	if err != nil {
		return "", Failed(err)
	}
	defer func() {
		if err != nil {
			os.Remove(f.Name())
		}
	}()
	in := &errReader{r: r}
	_, err = io.Copy(f, in)
	header := make([]byte, 16)
	n, _ := f.ReadAt(header, 0)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	switch {
	case in.err != nil:
		return "", in.err
	case err != nil:
		return "", Failed(err)
	case !bytes.Equal(header[:n], []byte("SQLite format 3\x00")):
		return "", ErrBackup
	}
	return f.Name(), prepareBackup(ctx, f.Name())
}

// prepareBackup verifies that a file is an intact database of Mio, and
// converts one of an older Mio.
func prepareBackup(ctx context.Context, path string) error {
	db, err := sql.Open("sqlite", dataSource(path, url.Values{"_pragma": {"trusted_schema(0)", "foreign_keys(0)"}}))
	if err != nil {
		return Failed(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var verdict string
	if err := db.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&verdict); err != nil || verdict != "ok" {
		return ErrBackup
	}
	// Mio only makes tables of what is in them. Anything else can be made to
	// run forever.
	var tables, others int
	if err := db.QueryRowContext(ctx, `SELECT
  (SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name IN ('profiles', 'sources')),
  (SELECT count(*) FROM sqlite_schema WHERE type NOT IN ('table', 'index'))
    + (SELECT count(*) FROM pragma_table_list WHERE schema = 'main' AND type <> 'table')
    + (SELECT count(*) FROM sqlite_schema AS t, pragma_table_xinfo(t.name) AS c WHERE t.type = 'table' AND c.hidden <> 0)`).
		Scan(&tables, &others); err != nil || tables < 2 || others > 0 {
		return ErrBackup
	}
	number, err := formatOf(db)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Failed(err)
	}
	defer tx.Rollback()
	if err := convert(tx, number); err != nil && ofTheDisk(err) {
		return Failed(err)
	} else if err != nil {
		return ErrBackupData
	}
	if err := tx.Commit(); err != nil {
		return Failed(err)
	}
	// Leave a single file, whatever journal mode it came with.
	_, err = db.Exec(`PRAGMA journal_mode = DELETE`)
	return Failed(err)
}

// Counts is what a restore brought in.
type Counts struct {
	Profiles int `json:"profiles"`
	Sources  int `json:"sources"`
	RuleSets int `json:"ruleSets"`
	Devices  int `json:"devices"`
	// Shares are the devices of others.
	Shares int `json:"shares"`
}

// Restore replaces profiles, versions, devices and the library with those of
// a backup in one transaction. Sessions, the password and downloads stay. An
// error from reading r is returned as it is.
func (s *Store) Restore(ctx context.Context, r io.Reader) (Counts, error) {
	path, err := s.received(ctx, r)
	if err != nil {
		return Counts{}, err
	}
	defer os.Remove(path)

	// ATTACH belongs to one connection, so pin it.
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return Counts{}, Failed(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS backup`, path); err != nil {
		return Counts{}, ErrBackup
	}
	// Detach before the file goes away; Windows cannot delete it while open.
	defer conn.ExecContext(context.WithoutCancel(ctx), `DETACH DATABASE backup`)

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return Counts{}, Failed(err)
	}
	defer tx.Rollback()
	counts, err := takeOver(ctx, tx)
	if err != nil {
		return Counts{}, err
	}
	if err := tx.Commit(); err != nil {
		return Counts{}, Failed(err)
	}
	return counts, nil
}

// takeOver has the attached backup take the place of what there is.
func takeOver(ctx context.Context, tx *sql.Tx) (Counts, error) {
	var counts Counts
	count := map[string]*int{"profiles": &counts.Profiles, "sources": &counts.Sources, "rulesets": &counts.RuleSets, "devices": &counts.Devices}
	// Keys go with the profile they are for. Those of a profile the backup has
	// as well come back.
	if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE kept AS SELECT * FROM main.mcp_keys WHERE profile IS NOT NULL`); err != nil {
		return counts, Failed(err)
	}
	for _, t := range slices.Backward(backupTables) {
		if _, err := tx.ExecContext(ctx, `DELETE FROM main.`+t); err != nil {
			return counts, Failed(err)
		}
	}
	for _, t := range backupTables {
		var columns string
		if err := tx.QueryRowContext(ctx, `SELECT group_concat(name, ', ') FROM pragma_table_info(?, 'main')`, t).Scan(&columns); err != nil {
			return counts, Failed(err)
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO main.`+t+`(`+columns+`) SELECT `+columns+` FROM backup.`+t)
		if err != nil && (ofTheDisk(err) || ctx.Err() != nil) {
			return counts, Failed(err)
		} else if err != nil {
			return counts, ErrBackupData
		}
		if to := count[t]; to != nil {
			n, _ := res.RowsAffected()
			*to = int(n)
		}
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM main.devices WHERE profile IS NULL`).Scan(&counts.Shares); err != nil {
		return counts, Failed(err)
	}
	counts.Devices -= counts.Shares
	// Editors still have what was there before open. Revisions beyond every
	// one there has been keep them from saving over what was restored.
	_, err := tx.ExecContext(ctx, `
INSERT INTO main.mcp_keys SELECT * FROM kept WHERE profile IN (SELECT id FROM main.profiles);
DROP TABLE kept;
UPDATE main.profiles SET draft_rev = ?1;
UPDATE main.sources SET rev = ?1;
UPDATE main.rulesets SET rev = ?1;`, time.Now().UnixMilli())
	return counts, Failed(err)
}

// ofTheDisk tells a disk that takes no more from rows SQLite refuses.
func ofTheDisk(err error) bool {
	return slices.Contains([]int{sqlite3.SQLITE_FULL, sqlite3.SQLITE_IOERR, sqlite3.SQLITE_READONLY}, codeOf(err)&0xff)
}
