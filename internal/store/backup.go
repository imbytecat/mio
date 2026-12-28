package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

var (
	// ErrBackup is returned when a file given to Restore is not an intact
	// database of Mio.
	ErrBackup = errors.New("这不是 Mio 的备份文件")
	// ErrBackupFormat is returned for a backup this Mio cannot read.
	ErrBackupFormat = errors.New("备份来自其他版本的 Mio，请用那个版本恢复")
	// ErrBackupData is returned when the tables of a backup do not load.
	ErrBackupData = errors.New("备份已损坏，无法恢复")
)

// unfinished ends the names of the files a backup is written to or read
// from. They are gone afterwards, unless Mio is killed. SQLite may leave its
// own next to them then, with more in them than belongs into a backup.
const unfinished = "*.tmp"

func removeUnfinished(dir string) {
	for _, name := range []string{"backup-", "restore-"} {
		left, _ := filepath.Glob(filepath.Join(dir, name+unfinished+"*"))
		for _, path := range left {
			os.Remove(path)
		}
	}
}

// BackupBeforeUpdate keeps a backup, as downloaded from the panel, next to
// the database.
func (s *Store) BackupBeforeUpdate() error {
	path, err := s.Export()
	if err != nil {
		return err
	}
	// Renamed once complete, so a failure keeps the previous one.
	if err := os.Rename(path, filepath.Join(s.dir, "mio-before-update.sqlite")); err != nil {
		os.Remove(path)
		return Failed(err)
	}
	return nil
}

// A backup holds what the user made. Sessions, the password and the download
// cache stay out: restoring must neither log anyone out nor change the
// password, and Mio downloads the cache again.
//
// Listed in the order they can be inserted; deleting goes the other way.
var backupTables = []string{"sources", "rulesets", "geo", "profiles", "versions", "devices"}

// Counts is what a restore brought in.
type Counts struct {
	Profiles int `json:"profiles"`
	Sources  int `json:"sources"`
	RuleSets int `json:"ruleSets"`
	Devices  int `json:"devices"`
}

// Export writes a consistent copy of the user data to a new temporary file
// in the data directory and returns its path. The caller removes it.
func (s *Store) Export() (string, error) {
	f, err := os.CreateTemp(s.dir, "backup-"+unfinished)
	if err != nil {
		return "", Failed(err)
	}
	path := f.Name()
	f.Close()
	// VACUUM INTO accepts an empty file and reads one snapshot, even in WAL mode.
	if _, err = s.db.Exec(`VACUUM INTO ?`, path); err == nil {
		err = stripBackup(path)
	}
	if err != nil {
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
			return fmt.Errorf("%s 不是文件，请加上文件名", path)
		}
		for _, end := range []string{"", "-wal", "-shm"} {
			own, err := os.Stat(filepath.Join(s.dir, dbFile+end))
			if err == nil && os.SameFile(own, there) {
				return fmt.Errorf("Mio 正在使用 %s，请换一个文件名", path)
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

// stripBackup drops every table that is not user data and compacts the file.
func stripBackup(path string) error {
	db, err := sql.Open("sqlite", dataSource(path, nil))
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	rows, err := db.Query(`SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\'`)
	tables, err := all(rows, err, scanText)
	if err != nil {
		return err
	}
	for _, name := range tables {
		if slices.Contains(backupTables, name) {
			continue
		}
		if _, err := db.Exec(`DROP TABLE "` + name + `"`); err != nil {
			return err
		}
	}
	// A single file, whatever journal mode the copy inherited.
	if _, err := db.Exec(`PRAGMA journal_mode = DELETE`); err != nil {
		return err
	}
	_, err = db.Exec(`VACUUM`)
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

// received puts an upload into a file next to the database, and looks whether
// it is a backup. An error from reading r is returned as it is.
func (s *Store) received(r io.Reader) (path string, err error) {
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
	return f.Name(), checkBackup(f.Name())
}

// Restore replaces profiles, versions, devices and the library with those of
// a backup in one transaction. Sessions, the password and downloads stay. An
// error from reading r is returned as it is.
func (s *Store) Restore(r io.Reader) (Counts, error) {
	path, err := s.received(r)
	if err != nil {
		return Counts{}, err
	}
	defer os.Remove(path)

	// ATTACH belongs to one connection, so pin it.
	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return Counts{}, Failed(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS backup`, path); err != nil {
		return Counts{}, ErrBackup
	}
	// Detach before the file goes away; Windows cannot delete it while open.
	defer conn.ExecContext(ctx, `DETACH DATABASE backup`)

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
	for _, t := range slices.Backward(backupTables) {
		if _, err := tx.ExecContext(ctx, `DELETE FROM main.`+t); err != nil {
			return counts, Failed(err)
		}
	}
	for _, t := range backupTables {
		res, err := tx.ExecContext(ctx, `INSERT INTO main.`+t+` SELECT * FROM backup.`+t)
		if err != nil && ofTheDisk(err) {
			return counts, Failed(err)
		} else if err != nil {
			return counts, ErrBackupData
		}
		if to := count[t]; to != nil {
			n, _ := res.RowsAffected()
			*to = int(n)
		}
	}
	// Editors still have what was there before open. Revisions beyond every
	// one there has been keep them from saving over what was restored.
	rev := time.Now().UnixMilli()
	for _, query := range []string{`UPDATE main.profiles SET draft_rev = ?`, `UPDATE main.sources SET rev = ?`, `UPDATE main.rulesets SET rev = ?`} {
		if _, err := tx.ExecContext(ctx, query, rev); err != nil {
			return counts, Failed(err)
		}
	}
	return counts, nil
}

// ofTheDisk tells a disk that takes no more from rows SQLite refuses.
func ofTheDisk(err error) bool {
	e, ok := errors.AsType[*sqlite.Error](err)
	return ok && slices.Contains([]int{sqlite3.SQLITE_FULL, sqlite3.SQLITE_IOERR, sqlite3.SQLITE_READONLY}, e.Code()&0xff)
}

// checkBackup verifies that a file is an intact database of Mio, in the
// format this one reads.
func checkBackup(path string) error {
	db, err := sql.Open("sqlite", dataSource(path, nil))
	if err != nil {
		return Failed(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var verdict string
	if err := db.QueryRow(`PRAGMA quick_check`).Scan(&verdict); err != nil || verdict != "ok" {
		return ErrBackup
	}
	rows, err := db.Query(`SELECT name FROM sqlite_schema WHERE type = 'table'`)
	tables, err := all(rows, err, scanText)
	if err != nil || !slices.Contains(tables, "profiles") || !slices.Contains(tables, "sources") {
		return ErrBackup
	}
	if _, err := readable(db); err != nil {
		return ErrBackupFormat
	}
	// Leave a single file, whatever journal mode it came with.
	if _, err := db.Exec(`PRAGMA journal_mode = DELETE`); err != nil {
		return Failed(err)
	}
	return nil
}
