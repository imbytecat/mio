package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"
)

var (
	// ErrBackup is returned when a file given to Restore is not an intact
	// database of Mio.
	ErrBackup = errors.New("这不是 Mio 的备份文件")
	// ErrBackupFormat is returned for a backup this Mio cannot read.
	ErrBackupFormat = errors.New("备份由其他版本的 Mio 导出，此版本无法恢复")
	// ErrBackupData is returned when the tables of a backup do not load.
	ErrBackupData = errors.New("备份数据无效，无法恢复")
)

// unfinished ends the names of the files a backup is written to or read
// from. They are gone afterwards, unless Mio is killed.
const unfinished = "*.tmp"

func removeUnfinished(dir string) {
	for _, name := range []string{"backup-", "restore-"} {
		left, _ := filepath.Glob(filepath.Join(dir, name+unfinished))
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
		return ErrStorage
	}
	return nil
}

// A backup holds what the user made. Sessions, the password and the download
// cache stay out: restoring must neither log anyone out nor change the
// password, and Mio downloads the cache again.
//
// Listed in the order they can be inserted; deleting goes the other way.
var backupTables = []string{"profiles", "sources", "rulesets", "versions", "links"}

// Counts is what a restore brought in.
type Counts struct {
	Profiles int `json:"profiles"`
	Sources  int `json:"sources"`
	RuleSets int `json:"ruleSets"`
	Links    int `json:"links"`
}

// Export writes a consistent copy of the user data to a new temporary file
// in the data directory and returns its path. The caller removes it.
func (s *Store) Export() (string, error) {
	f, err := os.CreateTemp(s.dir, "backup-"+unfinished)
	if err != nil {
		return "", ErrStorage
	}
	path := f.Name()
	f.Close()
	// VACUUM INTO accepts an empty file and reads one snapshot, even in WAL mode.
	if _, err = s.db.Exec(`VACUUM INTO ?`, path); err == nil {
		err = stripBackup(path)
	}
	if err != nil {
		slog.Error("无法备份数据库", "error", err)
		os.Remove(path)
		return "", ErrStorage
	}
	return path, nil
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

// Restore replaces profiles, versions, links and both libraries with the contents
// of a backup in one transaction. Sessions, the password and downloads stay.
// An error from reading r is returned as it is.
func (s *Store) Restore(r io.Reader) (Counts, error) {
	var counts Counts
	f, err := os.CreateTemp(s.dir, "restore-"+unfinished)
	if err != nil {
		return counts, ErrStorage
	}
	path := f.Name()
	defer os.Remove(path)
	in := &errReader{r: r}
	_, err = io.Copy(f, in)
	header := make([]byte, 16)
	n, _ := f.ReadAt(header, 0)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if in.err != nil {
		return counts, in.err
	}
	if err != nil {
		return counts, ErrStorage
	}
	if !bytes.Equal(header[:n], []byte("SQLite format 3\x00")) {
		return counts, ErrBackup
	}
	if err := checkBackup(path); err != nil {
		return counts, err
	}

	// ATTACH belongs to one connection, so pin it.
	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return counts, ErrStorage
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS backup`, path); err != nil {
		return counts, ErrBackup
	}
	// Detach before the file goes away; Windows cannot delete it while open.
	defer conn.ExecContext(ctx, `DETACH DATABASE backup`)

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return counts, ErrStorage
	}
	defer tx.Rollback()
	for _, t := range slices.Backward(backupTables) {
		if _, err := tx.ExecContext(ctx, `DELETE FROM main.`+t); err != nil {
			return counts, ErrStorage
		}
	}
	for _, t := range backupTables {
		res, err := tx.ExecContext(ctx, `INSERT INTO main.`+t+` SELECT * FROM backup.`+t)
		if err != nil {
			return counts, ErrBackupData
		}
		n, _ := res.RowsAffected()
		switch t {
		case "profiles":
			counts.Profiles = int(n)
		case "sources":
			counts.Sources = int(n)
		case "rulesets":
			counts.RuleSets = int(n)
		case "links":
			counts.Links = int(n)
		}
	}
	// Editors still have the drafts from before open. Revisions beyond every
	// one there has been keep them from saving over the restored ones.
	if _, err := tx.ExecContext(ctx, `UPDATE main.profiles SET draft_rev = ?`, time.Now().UnixMilli()); err != nil {
		return counts, ErrStorage
	}
	if tx.Commit() != nil {
		return Counts{}, ErrStorage
	}
	return counts, nil
}

// checkBackup verifies that a file is an intact database of Mio, in the
// format this one reads.
func checkBackup(path string) error {
	db, err := sql.Open("sqlite", dataSource(path, nil))
	if err != nil {
		return ErrStorage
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
		return ErrStorage
	}
	return nil
}
