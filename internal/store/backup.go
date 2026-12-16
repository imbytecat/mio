package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ErrBackup is returned when a file given to Restore is not a Mio backup.
var ErrBackup = errors.New("这不是 Mio 的备份文件")

// ErrBackupData is returned when the tables of a backup do not load.
var ErrBackupData = errors.New("备份数据无效，无法恢复")

// BackupBeforeUpdate keeps one restorable copy next to the live database.
// The export has the same exclusions as a backup downloaded from the panel.
func (s *Store) BackupBeforeUpdate() error {
	path, err := s.Export()
	if err != nil {
		return err
	}
	defer os.Remove(path)
	if err := os.Rename(path, filepath.Join(s.dir, "mio-before-update.sqlite")); err != nil {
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
	f, err := os.CreateTemp(s.dir, "backup-*.tmp")
	if err != nil {
		return "", ErrStorage
	}
	path := f.Name()
	f.Close()
	// VACUUM INTO accepts an empty file and reads one snapshot, even in WAL mode.
	if _, err := s.db.Exec(`VACUUM INTO ?`, path); err != nil {
		os.Remove(path)
		return "", ErrStorage
	}
	if err := stripBackup(path); err != nil {
		os.Remove(path)
		return "", ErrStorage
	}
	return path, nil
}

// stripBackup drops every table that is not user data and compacts the file.
func stripBackup(path string) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\'`)
	if err != nil {
		return err
	}
	var drop []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		if !slices.Contains(backupTables, name) {
			drop = append(drop, name)
		}
	}
	rows.Close()
	if rows.Err() != nil {
		return rows.Err()
	}
	for _, name := range drop {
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
	f, err := os.CreateTemp(s.dir, "restore-*.tmp")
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

	columns, err := checkBackup(ctx, conn)
	if err != nil {
		return counts, err
	}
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
		cols := strings.Join(columns[t], ", ")
		res, err := tx.ExecContext(ctx, `INSERT INTO main.`+t+`(`+cols+`) SELECT `+cols+` FROM backup.`+t)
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
	if tx.Commit() != nil {
		return Counts{}, ErrStorage
	}
	return counts, nil
}

// checkBackup verifies the attached file is intact and has every table with
// every column of the current schema. It returns those columns per table.
func checkBackup(ctx context.Context, conn *sql.Conn) (map[string][]string, error) {
	var verdict string
	if err := conn.QueryRowContext(ctx, `PRAGMA backup.quick_check`).Scan(&verdict); err != nil || verdict != "ok" {
		return nil, ErrBackup
	}
	columns := map[string][]string{}
	for _, t := range backupTables {
		have, err := tableColumns(ctx, conn, t, "main")
		if err != nil {
			return nil, ErrStorage
		}
		got, err := tableColumns(ctx, conn, t, "backup")
		if err != nil {
			return nil, ErrBackup
		}
		for _, c := range have {
			if !slices.Contains(got, c) {
				return nil, ErrBackup
			}
		}
		columns[t] = have
	}
	return columns, nil
}

func tableColumns(ctx context.Context, conn *sql.Conn, table, schema string) ([]string, error) {
	rows, err := conn.QueryContext(ctx, `SELECT name FROM pragma_table_info(?, ?)`, table, schema)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		list = append(list, name)
	}
	return list, rows.Err()
}
