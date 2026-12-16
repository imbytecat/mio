package server

import (
	"net/http"
	"runtime"
	"testing"
	"time"
)

func TestSystemRoutesRequireAdmin(t *testing.T) {
	f := newFixture(t)
	body := map[string]any{"version": "6.0.0", "assetId": 42}
	for _, req := range []struct{ method, path string }{
		{"GET", "/api/system"}, {"GET", "/api/system/update"}, {"POST", "/api/system/update"},
	} {
		if code := f.call(req.method, req.path, body, nil); code != http.StatusUnauthorized {
			t.Errorf("%s %s returned %d", req.method, req.path, code)
		}
	}
	f.login()
	var info systemInfo
	if code := f.call("GET", "/api/system", nil, &info); code != 200 {
		t.Fatalf("system info: %d", code)
	}
	if info.Channel != "development" || info.Version != "dev" || info.CanInstall ||
		info.OS != runtime.GOOS || info.Arch != runtime.GOARCH || info.CPUs < 1 ||
		info.GoVersion == "" || info.SQLite == "" || info.Started <= 0 || info.Started > time.Now().Unix() ||
		info.Uptime < 0 || info.HeapBytes == 0 || info.DBBytes <= 0 || info.Goroutines < 1 {
		t.Errorf("invalid system info: %+v", info)
	}
	if code := f.call("POST", "/api/system/update", body, nil); code != http.StatusForbidden {
		t.Errorf("development install: %d", code)
	}
	body["url"] = "https://example.org/"
	if code := f.call("POST", "/api/system/update", body, nil); code != http.StatusBadRequest {
		t.Errorf("accepted an unexpected source: %d", code)
	}
	if code := f.call("POST", "/api/system/update", map[string]any{}, nil); code != http.StatusBadRequest {
		t.Errorf("accepted an empty update: %d", code)
	}
}
