package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"

	"github.com/imbytecat/mio/internal/clientinfo"
)

// Device gets something from Mio, at an address only it has.
type Device struct {
	ID string
	DeviceSpec
	Token   string
	Created int64
	// LastUsed and Uses say when and how often it got what it is there for, since
	// it has this token and profile.
	LastUsed int64
	Uses     int64
	// LastVisit is its latest request for that, whether or not it got it.
	LastVisit *Visit
}

// DeviceSpec is what people say of a device.
type DeviceSpec struct {
	Name string
	// Profile is the one whose published version it gets, "" for a device of
	// someone else. That gets the nodes of the Sources.
	Profile string
	Sources []SharedSource
	// Disabled is for one that gets nothing for now.
	Disabled bool
}

// SharedSource is a source that others get the nodes of.
type SharedSource struct {
	ID string `json:"id"`
	// Without are the names of those they do not get.
	Without []string `json:"without,omitempty"`
}

const deviceQuery = `SELECT d.id, d.name, d.token, coalesce(d.profile, ''), coalesce(d.sources, 'null'), d.disabled, d.created, d.last_used, d.uses,
  coalesce(v.at, 0), coalesce(v.ip, ''), coalesce(v.agent, ''), coalesce(v.kind, ''), coalesce(v.name, ''),
  coalesce(v.version, 0), coalesce(v.error, '')
FROM devices d LEFT JOIN visits v ON v.id = (SELECT max(id) FROM visits WHERE device = d.id AND kind <> '` + VisitGeo + `') `

func scanDevice(row scanner) (Device, error) {
	var d Device
	var v Visit
	var sources []byte
	if err := row.Scan(&d.ID, &d.Name, &d.Token, &d.Profile, &sources, &d.Disabled, &d.Created, &d.LastUsed, &d.Uses,
		&v.At, &v.IP, &v.Agent, &v.Kind, &v.Name, &v.Version, &v.Error); err != nil {
		return d, err
	}
	if v.At != 0 {
		d.LastVisit = &v
	}
	return d, json.Unmarshal(sources, &d.Sources)
}

// Devices lists the devices of a profile or, for "", those of others, the oldest
// first.
func (s *Store) Devices(profile string) ([]Device, error) {
	rows, err := s.db.Query(deviceQuery+`WHERE d.profile IS nullif(?, '') ORDER BY d.created, d.rowid`, profile)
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

// columns has what a spec is kept as: its name, profile, sources and whether it
// is disabled.
func (d DeviceSpec) columns() []any {
	if d.Profile != "" {
		return []any{d.Name, d.Profile, nil, d.Disabled}
	}
	sources, _ := json.Marshal(append([]SharedSource{}, d.Sources...))
	return []any{d.Name, nil, string(sources), d.Disabled}
}

func (s *Store) CreateDevice(d DeviceSpec) (*Device, error) {
	id := newID()
	if err := exec1(s.db, `INSERT INTO devices(name, profile, sources, disabled, id, token, created) VALUES(?, ?, ?, ?, ?, ?, ?)`,
		append(d.columns(), id, rand.Text(), now())...); err != nil {
		return nil, err
	}
	return s.Device(id)
}

// UpdateDevice changes what is said of a device, at the address it has. With
// another profile it starts over: what it got before says nothing about the new
// one.
func (s *Store) UpdateDevice(id string, d DeviceSpec) error {
	return s.atomically(func(tx *sql.Tx) error {
		var there bool
		if err := tx.QueryRow(`SELECT profile IS nullif(?, '') FROM devices WHERE id = ?`, d.Profile, id).Scan(&there); err != nil {
			return Failed(err)
		}
		if err := exec1(tx, `UPDATE devices SET name = ?, profile = ?, sources = ?, disabled = ? WHERE id = ?`, append(d.columns(), id)...); err != nil || there {
			return err
		}
		return startOver(tx, id)
	})
}

// RotateDevice gives a device another address. The old one stops working at
// once, and the device starts over: no uses, no visits.
func (s *Store) RotateDevice(id string) error {
	return s.atomically(func(tx *sql.Tx) error {
		if err := exec1(tx, `UPDATE devices SET token = ? WHERE id = ?`, rand.Text(), id); err != nil {
			return err
		}
		return startOver(tx, id)
	})
}

func startOver(tx *sql.Tx, id string) error {
	_, err := tx.Exec(`UPDATE devices SET uses = 0, last_used = 0 WHERE id = ?1; DELETE FROM visits WHERE device = ?1`, id)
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
	VisitNodes  = "nodes"
	VisitGeo    = "geo"
)

// Visit is one request of a device.
type Visit struct {
	At    int64
	IP    string
	Agent string
	// Kind is VisitConfig, VisitNodes with the Name of what they are written in,
	// or VisitGeo with that of the database.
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

// Visit records a request of a device, as of now. What it is there for is a use.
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
		if v.Kind != VisitGeo && v.Error == "" {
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
