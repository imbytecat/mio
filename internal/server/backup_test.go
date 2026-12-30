package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/store"
)

func (f *fixture) raw(method, path string, body []byte) (*http.Response, []byte) {
	f.t.Helper()
	req, _ := http.NewRequest(method, f.srv.URL+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := f.client.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func TestBackupNeedsLogin(t *testing.T) {
	f := newFixture(t)
	if resp, _ := f.get("/api/backup"); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("export without login: %d", resp.StatusCode)
	}
	resp, err := http.Post(f.srv.URL+"/api/backup", "application/octet-stream", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("restore without login: %d", resp.StatusCode)
	}
}

func TestBackupAndRestore(t *testing.T) {
	f := newFixture(t)
	f.login()

	p := f.template("家里", "minimal").Info
	f.publish(p.Id, p.DraftRev)
	device := f.device(p.Id, "手机")
	if resp, _ := f.get(f.path(device)); resp.StatusCode != 200 {
		t.Fatalf("device before backup: %d", resp.StatusCode)
	}
	own := f.source(&v1.SourceSpec{Name: "自建", Kind: nodes, Nodes: "- {name: 回家, type: socks5, server: home.example.net, port: 1080}"})
	share := f.share("家人", &v1.SharedSource{Id: own.Id})

	resp, data := f.raw("GET", "/api/backup", nil)
	disposition := resp.Header.Get("Content-Disposition")
	if resp.StatusCode != 200 || !regexp.MustCompile(`^attachment; filename="mio-backup-\d{8}-\d{4}\.sqlite"$`).MatchString(disposition) {
		t.Fatalf("export: %d %q", resp.StatusCode, disposition)
	}
	if !bytes.HasPrefix(data, []byte("SQLite format 3\x00")) || int(resp.ContentLength) != len(data) {
		t.Fatalf("export body: %d bytes, length %d", len(data), resp.ContentLength)
	}

	// Replace everything: the old device gets nothing anymore.
	call(f, f.DeleteProfile, &v1.DeleteProfileRequest{Id: p.Id})
	other := f.template("别的", "minimal")
	newer := f.device(other.Info.Id, "平板")
	if resp, _ := f.get(f.path(device)); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("deleted device: %d", resp.StatusCode)
	}

	resp, body := f.raw("POST", "/api/backup", []byte("not a database"))
	var failure struct{ Message string }
	json.Unmarshal(body, &failure)
	if resp.StatusCode != http.StatusBadRequest || failure.Message != "该文件不是 Mio 的备份" {
		t.Fatalf("bad restore: %d %s", resp.StatusCode, body)
	}

	resp, body = f.raw("POST", "/api/backup", data)
	var counts store.Counts
	json.Unmarshal(body, &counts)
	if resp.StatusCode != 200 || counts != (store.Counts{Profiles: 1, Sources: 1, Devices: 1, Shares: 1}) {
		t.Fatalf("restore: %d %s", resp.StatusCode, body)
	}
	if resp, body := f.get(f.path(device)); resp.StatusCode != 200 || !strings.Contains(body, "mixed-port") {
		t.Errorf("restored device: %d", resp.StatusCode)
	}
	if resp, body := f.get(f.path(share) + "?format=mihomo"); resp.StatusCode != 200 || !strings.Contains(body, "home.example.net") {
		t.Errorf("restored share: %d", resp.StatusCode)
	}
	if resp, _ := f.get(f.path(newer)); resp.StatusCode != http.StatusNotFound {
		t.Errorf("device not in the backup: %d", resp.StatusCode)
	}
	// Still signed in.
	list := call(f, f.ListProfiles, &v1.ListProfilesRequest{}).Profiles
	if len(list) != 1 || list[0].Name != "家里" {
		t.Errorf("profiles after restore: %v", list)
	}
}

// Backups may be larger than other requests.
func TestRestoreTakesLargeFiles(t *testing.T) {
	f := newFixture(t)
	f.login()
	resp, body := f.raw("POST", "/api/backup", bytes.Repeat([]byte("x"), 20<<20))
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "该文件不是 Mio 的备份") {
		t.Errorf("20 MB upload: %d %s", resp.StatusCode, body)
	}
}
