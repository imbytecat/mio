package agent

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	rpc "github.com/imbytecat/mio/gen/mio/v1/miov1connect"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/geo"
)

// These need no server, or one that does what it would only do on a bad day.

type slowGeo struct{ rpc.GeoServiceClient }

func (slowGeo) UpdateGeoDatabase(ctx context.Context, _ *v1.UpdateGeoDatabaseRequest) (*v1.UpdateGeoDatabaseResponse, error) {
	<-ctx.Done()
	return nil, connect.NewError(connect.CodeDeadlineExceeded, "slow")
}

func (slowGeo) ListGeoDatabases(context.Context, *v1.ListGeoDatabasesRequest) (*v1.ListGeoDatabasesResponse, error) {
	list := mapSlice(geo.Names, func(name string) *v1.GeoDatabase {
		return &v1.GeoDatabase{Name: name, Url: "https://me:secret@geo.example/" + name + "?token=secret#secret", DefaultUrl: "https://geo.example/" + name}
	})
	i := slices.IndexFunc(list, func(db *v1.GeoDatabase) bool { return db.Name == "asn" })
	list[i].NextUrl, list[i].Refreshing, list[i].Fetched, list[i].Error = "https://new.example/asn", true, 1, "服务器返回 HTTP 404，链接可能已失效"
	return &v1.ListGeoDatabasesResponse{Databases: list}, nil
}

// A database can take longer than an agent waits. It gets to know that it is on
// its way.
func TestSlowGeoDatabases(t *testing.T) {
	defer func(was time.Duration) { waiting = was }(waiting)
	waiting = time.Millisecond
	tools := &tools{geo: slowGeo{}}
	db, err := tools.saveGeo(t.Context(), auth.MCPKey{}, saveGeoArg{Database: "asn", URL: some("https://new.example/asn")})
	if err != nil || db.Next != "https://new.example/asn" || !db.Refreshing || db.Status != "stale" || db.URL != "https://geo.example/asn" || db.Default {
		t.Errorf("got %+v, %v", db, err)
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := tools.saveGeo(gone, auth.MCPKey{}, saveGeoArg{Database: "asn"}); err == nil {
		t.Error("nobody waits anymore, and there still is an answer")
	}
	if all, _ := tools.geoDatabases(t.Context()); len(all) != len(geoNames) || slices.ContainsFunc(all, func(db geoDatabase) bool { return db.Name == "" }) {
		t.Errorf("some have no name: %+v", all)
	}
}

type fakeSystem struct {
	rpc.SystemServiceClient
	offline bool
}

func (fakeSystem) GetSystemInfo(context.Context, *v1.GetSystemInfoRequest) (*v1.GetSystemInfoResponse, error) {
	return &v1.GetSystemInfoResponse{Version: "7.3.0", Channel: v1.ReleaseChannel_RELEASE_CHANNEL_STABLE, Deployment: v1.Deployment_DEPLOYMENT_DOCKER,
		UptimeSeconds: 60, MemoryBytes: 1, DbBytes: 2, InstallError: "安装失败"}, nil
}

func (s fakeSystem) CheckUpdate(context.Context, *v1.CheckUpdateRequest) (*v1.CheckUpdateResponse, error) {
	if s.offline {
		return nil, connect.NewError(connect.CodeUnavailable, "无法获取更新")
	}
	return &v1.CheckUpdateResponse{Version: "7.4.0", Available: true}, nil
}

func (fakeSystem) ListLogs(context.Context, *v1.ListLogsRequest) (*v1.ListLogsResponse, error) {
	entry := func(level v1.LogLevel, msg string, attrs ...*v1.LogField) *v1.LogEntry {
		return &v1.LogEntry{Time: 1000, Level: level, Msg: msg, Attrs: attrs}
	}
	return &v1.ListLogsResponse{Level: v1.LogLevel_LOG_LEVEL_INFO, Entries: []*v1.LogEntry{
		entry(v1.LogLevel_LOG_LEVEL_INFO, "一", &v1.LogField{Key: "name", Value: "家里 二"}, &v1.LogField{Key: "empty"}, &v1.LogField{Key: "n", Value: "1"}),
		entry(v1.LogLevel_LOG_LEVEL_WARN, "二"), entry(v1.LogLevel_LOG_LEVEL_ERROR, "三"),
	}}, nil
}

func TestSystem(t *testing.T) {
	for offline, want := range map[bool]systemState{
		false: {Latest: "7.4.0", Available: true},
		true:  {CheckError: "无法获取更新"},
	} {
		got, err := (&tools{system: fakeSystem{offline: offline}}).getSystem(t.Context(), auth.MCPKey{}, struct{}{})
		if started, e := time.Parse(time.RFC3339, got.Started); e != nil || time.Since(started) < time.Minute || time.Since(started) > 2*time.Minute {
			t.Errorf("started at %q", got.Started)
		}
		want.Version, want.Channel, want.Deployment, want.Started = "7.3.0", "stable", "docker", got.Started
		want.Memory, want.Database, want.InstallError = 1, 2, "安装失败"
		if err != nil || got != want {
			t.Errorf("got %+v, want %+v, %v", got, want, err)
		}
	}
}

func TestLogs(t *testing.T) {
	tools := &tools{system: fakeSystem{}}
	at := time.Unix(1, 0).Format(time.RFC3339)
	for want, in := range map[string]logsArg{
		at + ` info 一 name="家里 二" empty="" n=1` + "\n" + at + " warn 二\n" + at + " error 三": {},
		at + " warn 二\n" + at + " error 三": {Level: "warn"},
		at + " error 三":                    {Limit: 1},
		at + " warn 二":                     {Search: " WARN 二"},
		"":                                 {Search: "四"},
	} {
		got, err := tools.listLogs(t.Context(), auth.MCPKey{}, in)
		if err != nil || len(got) != 2 || got[1] != want || !strings.HasPrefix(got[0], `{"recorded_level":"info",`) {
			t.Errorf("%+v: %q, %v, want %q", in, got, err, want)
		}
	}
	if _, err := tools.listLogs(t.Context(), auth.MCPKey{}, logsArg{Limit: 2000}); err == nil || err.Error() != "limit 应为 1 到 1000" {
		t.Errorf("too many: %v", err)
	}
	broken := errors.New("broken")
	if _, err := settled(t.Context(), false, func(context.Context) (*v1.PreviewSourceResponse, error) { return nil, broken }); err != broken {
		t.Errorf("got %v", err)
	}
}

// What is on its way is waited for, but not for good.
func TestSettled(t *testing.T) {
	defer func(was time.Duration) { waiting = was }(waiting)
	pending := &v1.PreviewSourceResponse{State: &v1.SourceState{Status: v1.SourceStatus_SOURCE_STATUS_PENDING}}
	old := &v1.PreviewSourceResponse{State: &v1.SourceState{Status: v1.SourceStatus_SOURCE_STATUS_OK, Refreshing: true}}
	there := &v1.PreviewSourceResponse{State: &v1.SourceState{Status: v1.SourceStatus_SOURCE_STATUS_OK}}
	for fresh, want := range map[bool]*v1.PreviewSourceResponse{false: old, true: there} {
		replies := []*v1.PreviewSourceResponse{pending, old, there}
		got, err := settled(t.Context(), fresh, func(context.Context) (*v1.PreviewSourceResponse, error) {
			next := replies[0]
			replies = replies[1:]
			return next, nil
		})
		if got != want || err != nil {
			t.Errorf("fresh %v: got %v, %v", fresh, got, err)
		}
	}
	waiting = time.Millisecond
	if got, err := settled(t.Context(), false, func(context.Context) (*v1.PreviewSourceResponse, error) { return pending, nil }); got != pending || err != nil {
		t.Errorf("got %v, %v", got, err)
	}
}
