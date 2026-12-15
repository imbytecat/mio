package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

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

	var p struct{ ID string }
	if code := f.call("POST", "/api/profiles", map[string]string{"name": "家里", "template": "minimal"}, &p); code != 200 {
		t.Fatalf("create: %d", code)
	}
	if code := f.call("POST", "/api/profiles/"+p.ID+"/publish", map[string]any{"rev": 1}, nil); code != 200 {
		t.Fatalf("publish: %d", code)
	}
	var link store.Link
	f.call("POST", "/api/profiles/"+p.ID+"/links", map[string]string{"label": "手机"}, &link)
	if resp, _ := f.get("/sub/" + link.Token); resp.StatusCode != 200 {
		t.Fatalf("device link before backup: %d", resp.StatusCode)
	}

	resp, data := f.raw("GET", "/api/backup", nil)
	disposition := resp.Header.Get("Content-Disposition")
	if resp.StatusCode != 200 || !regexp.MustCompile(`^attachment; filename="mio-backup-\d{8}-\d{4}\.sqlite"$`).MatchString(disposition) {
		t.Fatalf("export: %d %q", resp.StatusCode, disposition)
	}
	if !bytes.HasPrefix(data, []byte("SQLite format 3\x00")) || int(resp.ContentLength) != len(data) {
		t.Fatalf("export body: %d bytes, length %d", len(data), resp.ContentLength)
	}

	// Replace everything: the old link stops working.
	f.call("DELETE", "/api/profiles/"+p.ID, nil, nil)
	var other struct{ ID string }
	f.call("POST", "/api/profiles", map[string]string{"name": "别的", "template": "minimal"}, &other)
	var newer store.Link
	f.call("POST", "/api/profiles/"+other.ID+"/links", map[string]string{"label": "平板"}, &newer)
	if resp, _ := f.get("/sub/" + link.Token); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("deleted link: %d", resp.StatusCode)
	}

	resp, body := f.raw("POST", "/api/backup", []byte("not a database"))
	var failure struct{ Error string }
	json.Unmarshal(body, &failure)
	if resp.StatusCode != http.StatusBadRequest || failure.Error != "这不是 Mio 的备份文件" {
		t.Fatalf("bad restore: %d %s", resp.StatusCode, body)
	}

	resp, body = f.raw("POST", "/api/backup", data)
	var counts store.Counts
	json.Unmarshal(body, &counts)
	if resp.StatusCode != 200 || counts != (store.Counts{Profiles: 1, Links: 1}) {
		t.Fatalf("restore: %d %s", resp.StatusCode, body)
	}
	if resp, body := f.get("/sub/" + link.Token); resp.StatusCode != 200 || !strings.Contains(body, "mixed-port") {
		t.Errorf("restored link: %d", resp.StatusCode)
	}
	if resp, _ := f.get("/sub/" + newer.Token); resp.StatusCode != http.StatusNotFound {
		t.Errorf("link not in the backup: %d", resp.StatusCode)
	}
	// Still signed in.
	var list []struct{ Name string }
	if code := f.call("GET", "/api/profiles", nil, &list); code != 200 || len(list) != 1 || list[0].Name != "家里" {
		t.Errorf("profiles after restore: %d %+v", code, list)
	}
}

// A handler that streamed its response is left alone.
func TestServeLeavesStreamedResponses(t *testing.T) {
	f := newFixture(t)
	rec := httptest.NewRecorder()
	f.server.serve(func(w http.ResponseWriter, _ *http.Request) (any, error) {
		w.Write([]byte("file"))
		return nil, errHandled
	})(rec, httptest.NewRequest("GET", "/api/backup", nil))
	if rec.Code != 200 || rec.Body.String() != "file" {
		t.Errorf("streamed response: %d %q", rec.Code, rec.Body.String())
	}
}

// Backups may be larger than other requests.
func TestRestoreTakesLargeFiles(t *testing.T) {
	f := newFixture(t)
	f.login()
	resp, body := f.raw("POST", "/api/backup", bytes.Repeat([]byte("x"), 20<<20))
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "这不是 Mio 的备份文件") {
		t.Errorf("20 MB upload: %d %s", resp.StatusCode, body)
	}
}
