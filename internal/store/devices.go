package store

import (
	"crypto/rand"
	"database/sql"

	"github.com/imbytecat/mio/internal/clientinfo"
)

// Device gets the published version of a profile, in the format its client
// reads, at an address only it has.
type Device struct {
	ID      string
	Profile string
	Name    string
	// Target is the ID of the one it uses.
	Target  string
	Token   string
	Created int64
	// LastUsed and Uses say when and how often it got a config, since it has
	// this token and profile.
	LastUsed int64
	Uses     int64
	// LastVisit is its latest request for a config, whether or not it got
	// one.
	LastVisit *Visit
}

const deviceQuery = `SELECT d.id, d.profile, d.name, d.target, d.token, d.created, d.last_used, d.uses,
  coalesce(v.at, 0), coalesce(v.ip, ''), coalesce(v.agent, ''), coalesce(v.kind, ''), coalesce(v.name, ''),
  coalesce(v.version, 0), coalesce(v.error, '')
FROM devices d LEFT JOIN visits v ON v.id = (SELECT max(id) FROM visits WHERE device = d.id AND kind = '` + VisitConfig + `') `

func scanDevice(row scanner) (Device, error) {
	var d Device
	var v Visit
	err := row.Scan(&d.ID, &d.Profile, &d.Name, &d.Target, &d.Token, &d.Created, &d.LastUsed, &d.Uses,
		&v.At, &v.IP, &v.Agent, &v.Kind, &v.Name, &v.Version, &v.Error)
	if v.At != 0 {
		d.LastVisit = &v
	}
	return d, err
}

// Devices lists the devices of a profile, the oldest first.
func (s *Store) Devices(profile string) ([]Device, error) {
	rows, err := s.db.Query(deviceQuery+`WHERE d.profile = ? ORDER BY d.created, d.rowid`, profile)
	return all(rows, err, scanDevice)
}

func (s *Store) Device(id string) (*Device, error) { return s.device(`WHERE d.id = ?`, id) }

func (s *Store) DeviceByToken(token string) (*Device, error) {
	return s.device(`WHERE d.token = ?`, token)
}

func (s *Store) device(where, value string) (*Device, error) {
	d, err := scanDevice(s.db.QueryRow(deviceQuery+where, value))
	if err != nil {
		return nil, Failed(err)
	}
	return &d, nil
}

func (s *Store) CreateDevice(profile, name, target string) (*Device, error) {
	id := newID()
	if err := exec1(s.db, `INSERT INTO devices(id, profile, name, target, token, created) VALUES(?, ?, ?, ?, ?, ?)`,
		id, profile, name, target, rand.Text(), now()); err != nil {
		return nil, err
	}
	return s.Device(id)
}

// UpdateDevice changes what a device is called and what it gets, at the
// address it has. With another profile it starts over: what it got before
// says nothing about the new one.
func (s *Store) UpdateDevice(id, profile, name, target string) error {
	return s.atomically(func(tx *sql.Tx) error {
		if err := exec1(tx, `UPDATE devices SET name = ?, target = ? WHERE id = ?`, name, target, id); err != nil {
			return err
		}
		var there bool
		if err := tx.QueryRow(`SELECT profile = ? FROM devices WHERE id = ?`, profile, id).Scan(&there); err != nil || there {
			return Failed(err)
		}
		return startOver(tx, id, `profile = ?`, profile)
	})
}

// RotateDevice gives a device another address. The old one stops working at
// once, and the device starts over: no uses, no visits.
func (s *Store) RotateDevice(id string) error {
	return s.atomically(func(tx *sql.Tx) error { return startOver(tx, id, `token = ?`, rand.Text()) })
}

func startOver(tx *sql.Tx, id, change, value string) error {
	if err := exec1(tx, `UPDATE devices SET uses = 0, last_used = 0, `+change+` WHERE id = ?`, value, id); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM visits WHERE device = ?`, id)
	return Failed(err)
}

func (s *Store) DeleteDevice(id string) error {
	return exec1(s.db, `DELETE FROM devices WHERE id = ?`, id)
}

// keepVisits is how many requests of a device Mio remembers.
const keepVisits = 200

// What a device asks for.
const (
	VisitConfig = "config"
	VisitGeo    = "geo"
)

// Visit is one request of a device.
type Visit struct {
	At    int64
	IP    string
	Agent string
	// Kind is VisitConfig, Name the target; or VisitGeo, Name the
	// database.
	Kind string
	Name string
	// Version is the number of the published version a config came from.
	Version int
	// Error is why the device got nothing.
	Error string
}

// What a device says of itself can be of any length, and so can what goes
// wrong with it.
const (
	visitName  = 100
	visitError = 500
)

// Visit records a request of a device, as of now. A config it got is a use.
// Losing a visit loses nothing else, so failing to record one is not an
// error.
func (s *Store) Visit(device string, v Visit) {
	at := now()
	s.atomically(func(tx *sql.Tx) error {
		if err := exec1(tx, `INSERT INTO visits(device, at, ip, agent, kind, name, version, error) VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
			device, at, v.IP, clientinfo.Clean(v.Agent, clientinfo.VisitLimit), v.Kind, clientinfo.Clean(v.Name, visitName), v.Version,
			clientinfo.Clean(v.Error, visitError)); err != nil {
			return err
		}
		if v.Kind == VisitConfig && v.Error == "" {
			if err := exec1(tx, `UPDATE devices SET last_used = ?, uses = uses + 1 WHERE id = ?`, at, device); err != nil {
				return err
			}
		}
		_, err := tx.Exec(`DELETE FROM visits WHERE device = ? AND id <= (SELECT id FROM visits WHERE device = ? ORDER BY id DESC LIMIT 1 OFFSET ?)`,
			device, device, keepVisits)
		return Failed(err)
	})
}

// Visits lists what a device asked for, the latest first.
func (s *Store) Visits(device string) ([]Visit, error) {
	if _, err := s.Device(device); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT at, ip, agent, kind, name, version, error FROM visits WHERE device = ? ORDER BY id DESC`, device)
	return all(rows, err, func(row scanner) (Visit, error) {
		var v Visit
		err := row.Scan(&v.At, &v.IP, &v.Agent, &v.Kind, &v.Name, &v.Version, &v.Error)
		return v, err
	})
}
