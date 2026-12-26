package store

import (
	"crypto/sha256"
	"encoding/hex"
)

// Snapshot is what is known about a download. Body is what the last
// successful one got, kept when a later attempt fails.
type Snapshot struct {
	Key string
	// Way tells what was asked for to get Body.
	Way     string
	Info    string
	Fetched int64
	// Changed is when Body last became another one.
	Changed   int64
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
	err := s.db.QueryRow(`SELECT key, way, info, fetched, changed, attempted, error, hash, coalesce(length(body), 0), CASE WHEN ? THEN body END
		FROM upstream WHERE key = ?`, withBody, key).
		Scan(&sn.Key, &sn.Way, &sn.Info, &sn.Fetched, &sn.Changed, &sn.Attempted, &sn.Error, &sn.Hash, &sn.Size, &sn.Body)
	if err != nil {
		return nil, Failed(err)
	}
	return &sn, nil
}

// PutSnapshot records a successful download, setting its Hash, Size and
// Changed.
func (s *Store) PutSnapshot(sn *Snapshot) error {
	sum := sha256.Sum256(sn.Body)
	sn.Hash, sn.Size = hex.EncodeToString(sum[:]), len(sn.Body)
	return Failed(s.db.QueryRow(`INSERT INTO upstream(key, way, info, fetched, changed, attempted, hash, body) VALUES(?1, ?2, ?3, ?4, ?4, ?5, ?6, ?7)
		ON CONFLICT(key) DO UPDATE SET way = excluded.way, info = excluded.info, fetched = excluded.fetched,
			changed = CASE WHEN hash = excluded.hash THEN changed ELSE excluded.changed END,
			attempted = excluded.attempted, error = '', hash = excluded.hash, body = excluded.body
		RETURNING changed`, sn.Key, sn.Way, sn.Info, sn.Fetched, sn.Attempted, sn.Hash, sn.Body).Scan(&sn.Changed))
}

// MoveSnapshot keeps a snapshot under another key, in place of the one there.
func (s *Store) MoveSnapshot(from, to string) error {
	return exec1(s.db, `UPDATE OR REPLACE upstream SET key = ? WHERE key = ?`, to, from)
}

// FailSnapshot records a failed download and keeps the last good body.
func (s *Store) FailSnapshot(key string, attempted int64, msg string) error {
	return exec1(s.db, `INSERT INTO upstream(key, attempted, error) VALUES(?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET attempted = excluded.attempted, error = excluded.error`, key, attempted, msg)
}

// PruneSnapshots deletes the snapshots not in keep that nobody tried to
// download since before, and reports how many it deleted.
func (s *Store) PruneSnapshots(keep []string, before int64) (int64, error) {
	list, err := listOf(keep)
	if err != nil {
		return 0, err
	}
	res, err := s.db.Exec(`DELETE FROM upstream WHERE attempted < ? AND key NOT IN (SELECT value FROM json_each(?))`, before, list)
	if err != nil {
		return 0, Failed(err)
	}
	return res.RowsAffected()
}
