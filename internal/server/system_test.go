package server

import (
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	rpc "github.com/imbytecat/mio/gen/mio/v1/miov1connect"
)

func TestSystemRPC(t *testing.T) {
	f := newFixture(t)
	install := &v1.InstallUpdateRequest{Version: "6.0.0", AssetId: 42}
	fail(f, f.GetSystemInfo, &v1.GetSystemInfoRequest{}, connect.CodeUnauthenticated)
	fail(f, f.CheckUpdate, &v1.CheckUpdateRequest{}, connect.CodeUnauthenticated)
	fail(f, f.InstallUpdate, install, connect.CodeUnauthenticated)
	f.login()
	info := call(f, f.GetSystemInfo, &v1.GetSystemInfoRequest{})
	if info.Channel != v1.ReleaseChannel_RELEASE_CHANNEL_DEVELOPMENT || info.Version != "dev" || info.CanInstall ||
		info.Os != runtime.GOOS || info.Arch != runtime.GOARCH || info.Cpus < 1 || info.GoVersion == "" || info.Sqlite == "" ||
		info.Started <= 0 || info.Started > time.Now().Unix() || info.UptimeSeconds < 0 || info.HeapBytes == 0 ||
		info.DbBytes <= 0 || info.Goroutines < 1 {
		t.Errorf("invalid system info: %v", info)
	}
	fail(f, f.InstallUpdate, install, connect.CodePermissionDenied)
	fail(f, f.InstallUpdate, &v1.InstallUpdateRequest{}, connect.CodeInvalidArgument)
	if install.ProtoReflect().Descriptor().Fields().ByName("url") != nil {
		t.Fatal("update source must not be configurable")
	}
}

func TestManagementTransport(t *testing.T) {
	f := newFixture(t)
	for _, path := range []string{"/api/session", "/api/system", "/api/targets", "/api/profiles", "/api/logs"} {
		if resp, _ := f.get(path); resp.StatusCode != http.StatusNotFound {
			t.Errorf("retired endpoint %s returned %d", path, resp.StatusCode)
		}
	}
	fail(f, f.Login, &v1.LoginRequest{Password: strings.Repeat("x", maxAuthBytes+1)}, connect.CodeResourceExhausted)
	req := f.jsonRequest(rpc.SessionServiceGetSessionProcedure, "{}")
	req.Header.Del("Connect-Protocol-Version")
	resp, err := f.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Error("expected a Connect protocol header")
	}
}
