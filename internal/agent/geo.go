package agent

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/auth"
	"github.com/imbytecat/mio/internal/geo"
)

// geoNames are what people call the Geo databases. Their own names take the
// place of a ref.
var geoNames = map[string]string{"geosite": "GeoSite", "mmdb": "GeoIP MMDB", "geoip": "GeoIP DAT", "asn": "ASN"}

type geoDatabase struct {
	Ref    string `json:"ref"`
	Name   string `json:"name"`
	Status string `json:"status"`
	// Refreshing and Error are as in an entry.
	Refreshing bool   `json:"refreshing,omitempty"`
	Error      string `json:"error,omitempty"`
	Size       int64  `json:"size_bytes,omitempty"`
	Updated    string `json:"updated_at,omitempty"`
	URL        string `json:"url"`
	// Default says that it comes from where it does unless someone picks
	// another address.
	Default bool `json:"default_url"`
	// Next is the address it moves to once there is a copy from there, and
	// NextError why there is none.
	Next      string `json:"next_url,omitempty"`
	NextError string `json:"next_error,omitempty"`
}

// entry is a database among the others that are in the library.
func (db geoDatabase) entry() entry {
	return entry{Ref: db.Ref, Name: db.Name, Kind: "geo", Status: db.Status, Refreshing: db.Refreshing, Error: db.Error, Updated: db.Updated}
}

func geoDatabaseOf(db *v1.GeoDatabase) geoDatabase {
	out := geoDatabase{Ref: db.Name, Name: geoNames[db.Name], Refreshing: db.Refreshing, Error: db.Error, Size: db.Size, Updated: moment(db.Fetched),
		URL: withoutSecrets(db.Url), Default: db.Url == db.DefaultUrl, Next: withoutSecrets(db.NextUrl), NextError: db.NextError}
	switch there := db.Fetched > 0; {
	case there && db.Error == "":
		out.Status = "ok"
	case there:
		out.Status = "stale"
	case db.Refreshing:
		out.Status = "pending"
	case db.Error != "":
		out.Status = "error"
	default:
		out.Status = "unused"
	}
	return out
}

// withoutSecrets is an address without who asks there, and for what: either may
// be as good as a password.
func withoutSecrets(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	return u.String()
}

func (t *tools) geoDatabases(ctx context.Context) ([]geoDatabase, error) {
	reply, err := t.geo.ListGeoDatabases(ctx, &v1.ListGeoDatabasesRequest{})
	return mapSlice(reply.GetDatabases(), geoDatabaseOf), err
}

// awaited is a Geo database after something that downloads it. When that takes
// too long, it goes on without the agent, who gets to know how things are.
func (t *tools) awaited(ctx context.Context, name string, do func(ctx context.Context) (*v1.GeoDatabase, error)) (geoDatabase, error) {
	short, cancel := context.WithTimeout(ctx, waiting)
	defer cancel()
	db, err := do(short)
	if err == nil {
		return geoDatabaseOf(db), nil
	}
	if short.Err() == nil || ctx.Err() != nil {
		return geoDatabase{}, err
	}
	list, err := t.geoDatabases(ctx)
	if i := slices.IndexFunc(list, func(db geoDatabase) bool { return db.Ref == name }); i >= 0 {
		return list[i], err
	}
	return geoDatabase{}, err
}

func (t *tools) refreshGeo(ctx context.Context, name string) (geoDatabase, error) {
	return t.awaited(ctx, name, func(ctx context.Context) (*v1.GeoDatabase, error) {
		reply, err := t.geo.RefreshGeoDatabase(ctx, &v1.RefreshGeoDatabaseRequest{Name: name})
		return reply.GetDatabase(), err
	})
}

// geoContent are the categories of GeoSite. Mio looks into no other database
// for someone.
func (t *tools) geoContent(ctx context.Context, ref, query string, limit int) (entryContent, error) {
	list, err := t.geoDatabases(ctx)
	if err != nil {
		return entryContent{}, err
	}
	var out entryContent
	for _, db := range list {
		if db.Ref == ref {
			out.entry = db.entry()
		}
	}
	if ref != "geosite" {
		return out, nil
	}
	reply, err := t.geo.ListGeoSiteCodes(ctx, &v1.ListGeoSiteCodesRequest{})
	if err != nil {
		return entryContent{}, err
	}
	if reply.Error != "" {
		return entryContent{}, errors.New(reply.Error)
	}
	out.Count, out.Matches = new(int32(len(reply.Codes))), new(0)
	for _, code := range reply.Codes {
		if strings.Contains(code, strings.ToLower(strings.TrimSpace(query))) {
			if *out.Matches++; *out.Matches <= limit {
				out.Categories = append(out.Categories, code)
			}
		}
	}
	return out, nil
}

type saveGeoArg struct {
	Database string        `json:"database" jsonschema:"要修改的数据库"`
	URL      given[string] `json:"url" jsonschema:"新的下载地址，仅支持公网地址，null 表示恢复默认地址"`
}

func (t *tools) saveGeo(ctx context.Context, _ auth.MCPKey, in saveGeoArg) (geoDatabase, error) {
	return t.awaited(ctx, in.Database, func(ctx context.Context) (*v1.GeoDatabase, error) {
		reply, err := t.geo.UpdateGeoDatabase(ctx, &v1.UpdateGeoDatabaseRequest{Name: in.Database, Url: in.URL.value})
		return reply.GetDatabase(), err
	})
}

func geoRefs() (refs []any) {
	for _, name := range geo.Names {
		refs = append(refs, name)
	}
	return refs
}
