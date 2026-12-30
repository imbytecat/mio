package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestSharedDatabaseHasToBeThere(t *testing.T) {
	dir := t.TempDir()
	if _, err := OpenShared(dir); err == nil {
		t.Error("opened a missing database")
	}
	if err := Check(dir); err == nil {
		t.Error("checked a missing database")
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Errorf("created %v", files)
	}
}

// Whoever starts Mio without the rights to its data learns which user needs
// them, whatever it is that cannot be opened.
func TestMissingRights(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("root may do anything, and Windows has no such modes")
	}
	who := fmt.Sprintf(" %d:%d ", os.Getuid(), os.Getgid())
	for name, modes := range map[string]struct{ dir, file os.FileMode }{
		"a closed directory":    {0, 0o600},
		"a read-only directory": {0o500, 0o600},
		"a closed file":         {0o700, 0},
	} {
		dir := t.TempDir()
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		s.Close()
		os.Chmod(filepath.Join(dir, dbFile), modes.file)
		os.Chmod(dir, modes.dir)
		t.Cleanup(func() { os.Chmod(dir, 0o700) })
		_, started := Open(dir)
		_, opened := OpenShared(dir)
		for what, err := range map[string]error{"start": started, "open": opened, "check": Check(dir)} {
			if err == nil || !strings.Contains(err.Error(), who) || !strings.Contains(err.Error(), dir) {
				t.Errorf("%s, %s: %v", name, what, err)
			}
		}
	}
	if _, err := OpenShared(filepath.Join(t.TempDir(), "missing")); err == nil || strings.Contains(err.Error(), who) {
		t.Errorf("a missing database: %v", err)
	}
}

func TestOtherFormat(t *testing.T) {
	for number, want := range map[int]error{oldest - 1: ErrOlder, format + 1: ErrNewer} {
		dir := t.TempDir()
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := Check(dir); err != nil {
			t.Errorf("a database in use: %v", err)
		}
		if _, err := s.CreateProfile("家里", "rules: []\n", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB().Exec(fmt.Sprintf(`PRAGMA user_version = %d`, number)); err != nil {
			t.Fatal(err)
		}
		s.Close()
		path := filepath.Join(dir, dbFile)
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		_, opened := Open(dir)
		_, shared := OpenShared(dir)
		for what, err := range map[string]error{"check": Check(dir), "open": opened, "open shared": shared} {
			if !errors.Is(err, want) {
				t.Errorf("format %d, %s: %v", number, what, err)
			}
		}
		if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
			t.Errorf("the refused database was changed: %v", err)
		}
	}
}

func TestDraftAndPublish(t *testing.T) {
	s := open(t)
	p, err := s.CreateProfile("家里", "rules: []\n", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.DraftRev != 1 || !p.Dirty || p.Published != nil {
		t.Fatalf("new profile: %+v", p.ProfileInfo)
	}
	const body = "rules:\n  - MATCH,直连\n"
	rev, err := s.SaveDraft(p.ID, body, 1)
	if err != nil || rev != 2 {
		t.Fatalf("save: %d %v", rev, err)
	}
	if _, err := s.SaveDraft(p.ID, "stale", 1); !errors.Is(err, ErrConflict) {
		t.Errorf("stale save: %v", err)
	}
	if _, err := s.SaveDraft("missing", "x", 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing profile: %v", err)
	}
	if _, err := s.Publish(p.ID, 1, ""); !errors.Is(err, ErrConflict) {
		t.Errorf("publishing an old revision: %v", err)
	}
	v, err := s.Publish(p.ID, 2, "第一版")
	sum := sha256.Sum256([]byte(body))
	if err != nil || v.Number != 1 || v.Size != len(body) || v.Created == 0 || v.Hash != hex.EncodeToString(sum[:]) {
		t.Fatalf("publish: %+v %v", v, err)
	}
	if list, err := s.Versions(p.ID); err != nil || len(list) != 1 || list[0] != *v {
		t.Errorf("versions: %+v %v", list, err)
	}
	p, _ = s.Profile(p.ID)
	if p.Dirty || *p.Published != *v || p.PublishedBody != body {
		t.Errorf("after publish: %+v", p)
	}
	s.SaveDraft(p.ID, "rules: []\n", 2)
	p, _ = s.Profile(p.ID)
	if !p.Dirty || p.PublishedBody == p.Draft {
		t.Error("editing after publishing should leave the published copy alone")
	}
	full, err := s.Version(p.ID, v.Number)
	if err != nil || full.Body != body || full.VersionInfo != *v {
		t.Errorf("version: %+v %v", full, err)
	}
	for id, number := range map[string]int{p.ID: 2, "missing": v.Number} {
		if _, err := s.Version(id, number); !errors.Is(err, ErrNotFound) {
			t.Errorf("version %d of %s: %v", number, id, err)
		}
	}
}

// Nobody could tell two profiles with the same name apart.
func TestProfileNames(t *testing.T) {
	s := open(t)
	a, _ := s.CreateProfile("家里", "", "")
	b, _ := s.CreateProfile("公司", "", "")
	taken := func(err error) {
		t.Helper()
		if name, ok := errors.AsType[NameTaken](err); !ok || name != "已有同名的配置" {
			t.Errorf("same name: %v", err)
		}
	}
	_, err := s.CreateProfile("家里", "", "")
	taken(err)
	taken(s.RenameProfile(b.ID, "家里"))
	for id, name := range map[string]string{a.ID: "家里", b.ID: "宿舍"} {
		if err := s.RenameProfile(id, name); err != nil {
			t.Errorf("rename to %s: %v", name, err)
		}
	}
	if err := s.RenameProfile("missing", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("rename a missing profile: %v", err)
	}
}

func TestVersionPruning(t *testing.T) {
	s := open(t)
	p, _ := s.CreateProfile("p", "a", "")
	rev := p.DraftRev
	// As the panel says.
	const kept = 50
	for i := range kept + 5 {
		var err error
		if rev, err = s.SaveDraft(p.ID, string(rune('a'+i%26))+"x", rev); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Publish(p.ID, rev, ""); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := s.Versions(p.ID)
	if len(list) != kept || list[0].Number != kept+5 {
		t.Errorf("kept %d versions, newest %d", len(list), list[0].Number)
	}
}

func TestProfilesOrderAndDelete(t *testing.T) {
	s := open(t)
	a, _ := s.CreateProfile("a", "", "")
	b, _ := s.CreateProfile("b", "", "")
	if err := s.ReorderProfiles([]string{b.ID, a.ID}); err != nil {
		t.Fatal(err)
	}
	list, _ := s.Profiles()
	if len(list) != 2 || list[0].ID != b.ID {
		t.Errorf("order: %+v", list)
	}
	d, _ := s.CreateDevice(DeviceSpec{Name: "手机", Profile: a.ID})
	if err := s.DeleteProfile(a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Device(d.ID); !errors.Is(err, ErrNotFound) {
		t.Error("devices survive their profile")
	}
	if err := s.DeleteProfile(a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
}

func TestDevices(t *testing.T) {
	s := open(t)
	p, _ := s.CreateProfile("p", "", "")
	if _, err := s.CreateDevice(DeviceSpec{Name: "x", Profile: "missing"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("device of a missing profile: %v", err)
	}
	d, err := s.CreateDevice(DeviceSpec{Name: "手机", Profile: p.ID})
	if err != nil || len(d.Token) < 20 || d.Profile != p.ID || d.Name != "手机" || d.Created == 0 {
		t.Fatalf("create: %+v %v", d, err)
	}
	s.Visit(d.ID, Visit{IP: "10.0.0.2", Agent: "clash-verge/v2", Kind: VisitConfig, Version: 3})
	s.Visit(d.ID, Visit{IP: "10.0.0.3", Agent: "FlClash", Kind: VisitConfig, Error: "配置尚未发布"})
	s.Visit(d.ID, Visit{IP: "10.0.0.2", Agent: "clash-verge/v2", Kind: VisitGeo, Name: "geosite"})
	if err := s.UpdateDevice(d.ID, DeviceSpec{Name: "电脑", Profile: p.ID, Disabled: true}); err != nil {
		t.Fatal(err)
	}
	// Only a config the device got is a use.
	got, _ := s.DeviceByToken(d.Token)
	if got.Name != "电脑" || !got.Disabled || got.Uses != 1 || got.LastUsed == 0 {
		t.Errorf("after update: %+v", got)
	}
	// The latest request for a config counts, failed or not.
	if got.LastVisit == nil || got.LastVisit.Agent != "FlClash" || got.LastVisit.Error == "" {
		t.Errorf("last visit: %+v", got.LastVisit)
	}
	if list, _ := s.Devices(p.ID); len(list) != 1 || list[0].LastVisit == nil || list[0].LastVisit.IP != "10.0.0.3" {
		t.Errorf("devices: %+v", list)
	}
	visits, err := s.Visits(d.ID)
	if err != nil || len(visits) != 3 || visits[0].Name != "geosite" || visits[1].Error == "" ||
		visits[2] != (Visit{At: visits[2].At, IP: "10.0.0.2", Agent: "clash-verge/v2", Kind: VisitConfig, Version: 3}) {
		t.Errorf("visits, the latest first: %+v %v", visits, err)
	}
	if _, err := s.Visits("missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("visits of a missing device: %v", err)
	}
	// As the panel says.
	const kept = 200
	for i := range kept + 5 {
		s.Visit(d.ID, Visit{Kind: VisitGeo, Name: strconv.Itoa(i)})
	}
	if visits, _ := s.Visits(d.ID); len(visits) != kept || visits[0].Name != strconv.Itoa(kept+4) {
		t.Errorf("kept %d visits, the latest %+v", len(visits), visits[0])
	}
	if err := s.RotateDevice(d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeviceByToken(d.Token); !errors.Is(err, ErrNotFound) {
		t.Error("the old token still works after rotation")
	}
	if got, _ := s.Device(d.ID); got.Token == d.Token || got.Uses != 0 || got.LastUsed != 0 || got.LastVisit != nil {
		t.Errorf("a rotated device kept its past: %+v", got)
	}
	if visits, _ := s.Visits(d.ID); len(visits) != 0 {
		t.Errorf("a rotated device kept %d visits", len(visits))
	}
	if err := s.RotateDevice("missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("rotate a missing device: %v", err)
	}
	if p, _ := s.Profile(p.ID); p.Devices != 1 {
		t.Errorf("device count %d", p.Devices)
	}
	if err := s.DeleteDevice(d.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteDevice(d.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete twice: %v", err)
	}
}

// A device keeps its address with another profile, and nothing else.
func TestMoveDevice(t *testing.T) {
	s := open(t)
	a, _ := s.CreateProfile("a", "", "")
	b, _ := s.CreateProfile("b", "", "")
	d, _ := s.CreateDevice(DeviceSpec{Name: "手机", Profile: a.ID})
	s.Visit(d.ID, Visit{Kind: VisitConfig, Version: 7})
	if err := s.UpdateDevice(d.ID, DeviceSpec{Name: "电视", Profile: "missing"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("moved to a missing profile: %v", err)
	}
	if got, _ := s.Device(d.ID); got.Name != "手机" || got.Profile != a.ID {
		t.Errorf("half of a refused change stayed: %+v", got)
	}
	if err := s.UpdateDevice(d.ID, DeviceSpec{Name: "手机", Profile: b.ID}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.DeviceByToken(d.Token); got.Profile != b.ID || got.Uses != 0 || got.LastVisit != nil {
		t.Errorf("moved: %+v", got)
	}
	if err := s.UpdateDevice("missing", DeviceSpec{Name: "x", Profile: b.ID}); !errors.Is(err, ErrNotFound) {
		t.Errorf("update of a missing device: %v", err)
	}
}

// Others have an address like a device, with the nodes of some sources there.
func TestShares(t *testing.T) {
	s := open(t)
	sources := Sources[thing](s)
	home, airport := must(sources.Add(thing{Name: "家"})), must(sources.Add(thing{Name: "机场"}))
	p := must(s.CreateProfile("p", "", ""))
	d := must(s.CreateDevice(DeviceSpec{Name: "手机", Profile: p.ID}))
	of := []SharedSource{{home.ID, []string{"客厅", "书房"}}, {ID: airport.ID}}
	one := must(s.CreateDevice(DeviceSpec{Name: "朋友", Sources: of}))
	if one.Profile != "" || !reflect.DeepEqual(one.Sources, of) || len(one.Token) < 20 || one.Disabled {
		t.Errorf("create: %+v", one)
	}
	if list := must(s.Devices("")); len(list) != 1 || !reflect.DeepEqual(list[0], *one) {
		t.Errorf("shares: %+v, want %+v", list, one)
	}
	if list := must(s.Devices(p.ID)); len(list) != 1 || list[0].ID != d.ID || list[0].Sources != nil {
		t.Errorf("devices: %+v", list)
	}
	s.Visit(one.ID, Visit{Agent: "v2rayN/7", Kind: VisitNodes, Name: "links"})
	s.Visit(one.ID, Visit{Agent: "v2rayN/7", Kind: VisitGeo, Name: "geosite"})
	if got := must(s.DeviceByToken(one.Token)); got.Uses != 1 || got.LastVisit == nil || got.LastVisit.Kind != VisitNodes || got.LastVisit.Name != "links" {
		t.Errorf("after a visit: %+v", got)
	}
	// With other nodes it is still the same one.
	if err := s.UpdateDevice(one.ID, DeviceSpec{Name: "同事", Sources: of[1:], Disabled: true}); err != nil {
		t.Fatal(err)
	}
	if got := must(s.Device(one.ID)); got.Name != "同事" || !got.Disabled || !reflect.DeepEqual(got.Sources, of[1:]) || got.Uses != 1 || got.LastVisit == nil {
		t.Errorf("after an update: %+v", got)
	}

	// Its sources are in use, and whoever deletes them hears by whom.
	unusedBut := func(id string, want InUse) {
		t.Helper()
		if err := sources.Delete(id, unused); !reflect.DeepEqual(err, want) {
			t.Errorf("deleted: %v, want %v", err, want)
		}
	}
	other := must(s.CreateDevice(DeviceSpec{Name: "家人", Sources: of}))
	unusedBut(home.ID, InUse{Shares: []string{"家人"}})
	unusedBut(airport.ID, InUse{Shares: []string{"同事", "家人"}})
	if got, want := (InUse{Profiles: []string{"手机"}, Shares: []string{"同事", "家人"}}).Error(),
		"“手机”正在使用，请先从中移除并发布；分享“同事”“家人”正在使用，请先从中移除"; got != want {
		t.Errorf("%s, want %s", got, want)
	}

	// What they do not get stays with its owner, whatever it is called.
	must(sources.Update(home.ID, home.Rev, thing{Name: "家"}, Follow{Names: map[string]string{"客厅": "电视", "没有": "书房"}}))
	must(sources.Update(airport.ID, airport.Rev, thing{Name: "机场"}, Follow{Names: map[string]string{"书房": "x"}}))
	if got := must(s.Device(other.ID)).Sources; !reflect.DeepEqual(got, []SharedSource{{home.ID, []string{"电视", "书房"}}, {ID: airport.ID}}) {
		t.Errorf("after nodes were renamed: %+v", got)
	}

	if err := s.DeleteDevice(other.ID); err != nil {
		t.Fatal(err)
	}
	if err := sources.Delete(home.ID, unused); err != nil {
		t.Errorf("a source that is shared no more: %v", err)
	}
	if got := must(s.Profile(p.ID)); got.Devices != 1 {
		t.Errorf("%d devices of the profile", got.Devices)
	}
}

func TestSnapshots(t *testing.T) {
	s := open(t)
	if _, err := s.SnapshotInfo("k"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing snapshot: %v", err)
	}
	if err := s.FailSnapshot("k", 10, "超时"); err != nil {
		t.Fatal(err)
	}
	if sn, _ := s.Snapshot("k"); sn.Fetched != 0 || sn.Error != "超时" || sn.Body != nil {
		t.Errorf("first failure: %+v", sn)
	}
	if err := s.PutSnapshot(&Snapshot{Key: "k", Info: "upload=1", Fetched: 20, Attempted: 20, Body: []byte("body")}); err != nil {
		t.Fatal(err)
	}
	s.FailSnapshot("k", 30, "HTTP 500")
	sn, _ := s.Snapshot("k")
	if string(sn.Body) != "body" || sn.Fetched != 20 || sn.Attempted != 30 || sn.Error != "HTTP 500" || sn.Info != "upload=1" {
		t.Errorf("failure kept the body? %+v", sn)
	}
	info, _ := s.SnapshotInfo("k")
	if info.Body != nil || info.Size != 4 || info.Hash != sn.Hash || len(info.Hash) != 64 {
		t.Errorf("info: %+v", info)
	}
	s.PutSnapshot(&Snapshot{Key: "k", Fetched: 40, Attempted: 40, Body: []byte("new")})
	if again, _ := s.SnapshotInfo("k"); again.Error != "" || again.Hash == info.Hash {
		t.Errorf("success did not clear the error or change the hash: %+v", again)
	}
}

// Someone who wants to know what is new is not told of a download that got the
// same.
func TestSnapshotChanges(t *testing.T) {
	s := open(t)
	for _, step := range []struct {
		at      int64
		body    string
		changed int64
	}{{10, "a", 10}, {20, "a", 10}, {30, "b", 30}, {40, "b", 30}, {50, "a", 50}} {
		sn := &Snapshot{Key: "k", Fetched: step.at, Attempted: step.at, Body: []byte(step.body)}
		if err := s.PutSnapshot(sn); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.SnapshotInfo("k"); got.Changed != step.changed || got.Fetched != step.at || sn.Changed != step.changed {
			t.Errorf("%s at %d: changed at %d, want %d", step.body, step.at, got.Changed, step.changed)
		}
		s.FailSnapshot("k", step.at+1, "超时")
	}
}

func TestPruneSnapshots(t *testing.T) {
	s := open(t)
	s.PutSnapshot(&Snapshot{Key: "used", Fetched: 10, Attempted: 10, Body: []byte("a")})
	s.PutSnapshot(&Snapshot{Key: "old", Fetched: 10, Attempted: 10, Body: []byte("b")})
	s.FailSnapshot("failed", 10, "超时")
	s.FailSnapshot("recent", 100, "超时")

	if n, err := s.PruneSnapshots([]string{"used"}, 50); n != 2 || err != nil {
		t.Errorf("pruned %d: %v", n, err)
	}
	for key, want := range map[string]bool{"used": true, "old": false, "failed": false, "recent": true} {
		if _, err := s.SnapshotInfo(key); (err == nil) != want {
			t.Errorf("%s kept = %v, want %v", key, err == nil, want)
		}
	}
	// Nothing to keep is not the same as keeping everything.
	if n, err := s.PruneSnapshots(nil, 200); n != 2 || err != nil {
		t.Errorf("pruned %d with nothing to keep: %v", n, err)
	}
}

// Devices send whatever they like, and nothing of it fills the database.
func TestVisitLimits(t *testing.T) {
	s := open(t)
	p, _ := s.CreateProfile("demo", "rules: []", "")
	d, err := s.CreateDevice(DeviceSpec{Name: "phone", Profile: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("测", 100_000)
	s.Visit(d.ID, Visit{Agent: "Mihomo/1.19.35 (internal-marker) " + long, Kind: VisitGeo, Name: "GEOSITE-" + long, Error: "没有" + long})
	history, err := s.Visits(d.ID)
	if err != nil || len(history) != 1 {
		t.Fatal("missing visit")
	}
	v := history[0]
	if !strings.Contains(v.Agent, "internal-marker") || !strings.HasPrefix(v.Name, "GEOSITE-") || !strings.HasPrefix(v.Error, "没有") {
		t.Errorf("stored %+v", v)
	}
	for _, text := range []string{v.Agent, v.Name, v.Error} {
		if len(text) > 500 || !utf8.ValidString(text) {
			t.Errorf("stored %d bytes", len(text))
		}
	}
}

// The log says why the database failed. That whoever asked has left, or that
// what something belongs to is gone by now, is no failure.
func TestFailures(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(before)

	s := open(t)
	if _, err := s.CreateDevice(DeviceSpec{Name: "手机", Profile: "missing"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a device of a missing profile: %v", err)
	}
	s.Visit("missing", Visit{Kind: VisitConfig})
	left, leave := context.WithCancel(t.Context())
	leave()
	if _, err := s.DB().ExecContext(left, `DELETE FROM profiles`); !errors.Is(Failed(err), context.Canceled) {
		t.Errorf("a request nobody waits for: %v", Failed(err))
	}
	if log.Len() > 0 {
		t.Errorf("logged: %s", &log)
	}

	long, err := s.CreateProfile("家里", strings.Repeat("x", 1<<20), "")
	if err != nil {
		t.Fatal(err)
	}
	backup := exported(t, s)
	s.DeleteProfile(long.ID)
	// A disk that takes no more than there is.
	if _, err := s.DB().Exec(`VACUUM; PRAGMA max_page_count = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateProfile("家里", long.Draft, ""); !errors.Is(err, ErrStorage) || !strings.Contains(err.Error(), "磁盘空间不足") {
		t.Errorf("a profile on a full disk: %v", err)
	}
	if _, err := s.Restore(t.Context(), bytes.NewReader(backup)); !errors.Is(err, ErrStorage) {
		t.Errorf("a restore on a full disk: %v", err)
	}
	if n := strings.Count(log.String(), "database or disk is full"); n != 2 {
		t.Errorf("logged %d times: %s", n, &log)
	}
}
