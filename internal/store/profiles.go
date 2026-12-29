package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
)

// Keep at most this many published versions per profile. The version that
// devices currently receive is never pruned.
const keepVersions = 50

type VersionInfo struct {
	// Number tells the versions of a profile apart, counted from 1.
	Number  int
	Note    string
	Created int64
	Size    int
	// Hash is the sha256 of the body.
	Hash string
}

type Version struct {
	VersionInfo
	Body string
}

type ProfileInfo struct {
	ID        string
	Name      string
	DraftRev  int64
	Dirty     bool
	Published *VersionInfo
	Devices   int
	// Usage is whose traffic and expiry devices are shown: "" for the first
	// subscription that reports any, UsageSum, or the ID of a source.
	Usage   string
	Created int64
	Updated int64
}

type Profile struct {
	ProfileInfo
	Draft         string
	PublishedBody string
}

// UsageSum shows devices the traffic of every subscription added up.
const UsageSum = "*"

const (
	profileColumns = `p.id, p.name, p.draft_rev, coalesce(v.body <> p.draft, 1), p.usage, p.created, p.updated,
  (SELECT count(*) FROM devices WHERE profile = p.id),
  coalesce(v.number, 0), coalesce(v.note, ''), coalesce(v.created, 0), coalesce(octet_length(v.body), 0), coalesce(v.hash, '')`
	profileTables = ` FROM profiles p LEFT JOIN versions v ON v.profile = p.id AND v.number = p.published `
)

// scanProfile reads profileColumns, and into more what a query has after
// them.
func scanProfile(row scanner, more ...any) (ProfileInfo, error) {
	var p ProfileInfo
	var v VersionInfo
	err := row.Scan(append([]any{&p.ID, &p.Name, &p.DraftRev, &p.Dirty, &p.Usage, &p.Created, &p.Updated,
		&p.Devices, &v.Number, &v.Note, &v.Created, &v.Size, &v.Hash}, more...)...)
	if v.Number != 0 {
		p.Published = &v
	}
	return p, err
}

func (s *Store) Profiles() ([]ProfileInfo, error) {
	rows, err := s.db.Query(`SELECT ` + profileColumns + profileTables + `ORDER BY p.position, p.created`)
	return all(rows, err, func(row scanner) (ProfileInfo, error) { return scanProfile(row) })
}

// ProfileInfo is a profile without its texts, which can be long.
func (s *Store) ProfileInfo(id string) (*ProfileInfo, error) {
	info, err := scanProfile(s.db.QueryRow(`SELECT `+profileColumns+profileTables+`WHERE p.id = ?`, id))
	if err != nil {
		return nil, Failed(err)
	}
	return &info, nil
}

func (s *Store) Profile(id string) (*Profile, error) {
	var draft, body string
	row := s.db.QueryRow(`SELECT `+profileColumns+`, p.draft, coalesce(v.body, '')`+profileTables+`WHERE p.id = ?`, id)
	info, err := scanProfile(row, &draft, &body)
	if err != nil {
		return nil, Failed(err)
	}
	return &Profile{info, draft, body}, nil
}

// ProfileNameFree fails when a profile has a name already.
func (s *Store) ProfileNameFree(name string) error {
	var used bool
	if err := s.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM profiles WHERE name = ?)`, name).Scan(&used); err != nil {
		return Failed(err)
	}
	if used {
		return profileNameTaken
	}
	return nil
}

func (s *Store) CreateProfile(name, draft, usage string) (*Profile, error) {
	id, t := newID(), now()
	if err := exec1(s.db, `INSERT INTO profiles(id, name, position, draft, usage, created, updated)
		VALUES(?, ?, (SELECT coalesce(max(position), 0) + 1 FROM profiles), ?, ?, ?, ?)`, id, name, draft, usage, t, t); err != nil {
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

// ReorderProfiles puts the profiles in the given order. Unknown IDs are ignored.
func (s *Store) ReorderProfiles(ids []string) error { return s.reorder("profiles", ids) }

// reorder assigns the positions of what a table has.
func (s *Store) reorder(table string, ids []string) error {
	return s.atomically(func(tx *sql.Tx) error {
		for i, id := range ids {
			if _, err := tx.Exec(`UPDATE `+table+` SET position = ? WHERE id = ?`, i+1, id); err != nil {
				return Failed(err)
			}
		}
		return nil
	})
}

func (s *Store) DeleteProfile(id string) error {
	return exec1(s.db, `DELETE FROM profiles WHERE id = ?`, id)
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
	if _, err := s.ProfileInfo(id); err != nil {
		return err
	}
	return ErrConflict
}

const versionColumns = `number, note, created, octet_length(body), hash`

func scanVersion(row scanner) (VersionInfo, error) {
	var v VersionInfo
	err := row.Scan(&v.Number, &v.Note, &v.Created, &v.Size, &v.Hash)
	return v, err
}

func hashOf(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

// Publish snapshots the draft at revision rev. The caller validates the body
// first; this only guarantees that the reviewed draft is what gets published,
// and that the library still has the entries it uses.
func (s *Store) Publish(id string, rev int64, note string, uses ...string) (*VersionInfo, error) {
	list, err := listOf(uses)
	if err != nil {
		return nil, err
	}
	var v VersionInfo
	err = s.atomically(func(tx *sql.Tx) error {
		var draft string
		err := tx.QueryRow(`SELECT draft FROM profiles WHERE id = ? AND draft_rev = ?`, id, rev).Scan(&draft)
		if err != nil {
			return Failed(err)
		}
		var gone bool
		if err := tx.QueryRow(`SELECT EXISTS (SELECT value FROM json_each(?) EXCEPT SELECT id FROM sources EXCEPT SELECT id FROM rulesets)`, list).Scan(&gone); err != nil {
			return Failed(err)
		}
		if gone {
			return ErrGone
		}
		if v, err = scanVersion(tx.QueryRow(`INSERT INTO versions(profile, number, note, created, hash, body)
			SELECT id, coalesce(published, 0) + 1, ?, ?, ?, draft FROM profiles WHERE id = ?
			RETURNING `+versionColumns, note, now(), hashOf(draft), id)); err != nil {
			return Failed(err)
		}
		if err := exec1(tx, `UPDATE profiles SET published = ?, updated = ? WHERE id = ?`, v.Number, v.Created, id); err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM versions WHERE profile = ? AND number <= ?`, id, v.Number-keepVersions)
		return Failed(err)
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
	s.db.QueryRow(`SELECT number FROM versions WHERE profile = ? AND hash = ? ORDER BY number DESC LIMIT 1`, profile, hashOf(body)).Scan(&number)
	return number
}

func (s *Store) Version(profile string, number int) (*Version, error) {
	var v Version
	err := s.db.QueryRow(`SELECT body, `+versionColumns+` FROM versions WHERE profile = ? AND number = ?`, profile, number).
		Scan(&v.Body, &v.Number, &v.Note, &v.Created, &v.Size, &v.Hash)
	if err != nil {
		return nil, Failed(err)
	}
	return &v, nil
}
