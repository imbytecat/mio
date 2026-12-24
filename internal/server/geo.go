package server

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/target"
	"github.com/imbytecat/mio/internal/upstream"
)

func (s *Server) ListGeoDatabases(_ context.Context, _ *v1.ListGeoDatabasesRequest) (*v1.ListGeoDatabasesResponse, error) {
	dbs, err := s.geoDatabases()
	return &v1.ListGeoDatabasesResponse{Databases: dbs}, err
}

func (s *Server) ListGeoSiteCodes(_ context.Context, req *v1.ListGeoSiteCodesRequest) (*v1.ListGeoSiteCodesResponse, error) {
	db, err := loadGeo(s, cmp.Or(req.Url, profile.DefaultGeoURL("geosite")), profile.LoadGeoSite)
	if err != nil {
		missing, _ := errors.AsType[errGeo](err)
		return &v1.ListGeoSiteCodesResponse{Error: err.Error(), Pending: missing.pending}, nil
	}
	return &v1.ListGeoSiteCodesResponse{Codes: db.Codes()}, nil
}

func geoRequest(url string) upstream.Request {
	return upstream.Request{Kind: upstream.KindGeo, URL: url, Check: profile.CheckGeo}
}

// errGeo says why there is no Geo database to look into.
type errGeo struct {
	reason  string
	pending bool
}

func (e errGeo) Error() string { return e.reason }

// loadGeo reads Mio's copy of a Geo database. Without one, it starts to
// download it.
func loadGeo[T any](s *Server, url string, read func([]byte) (T, error)) (T, error) {
	var none T
	req := geoRequest(url)
	sn := s.fetcher.State(req)
	switch {
	case sn != nil && sn.Fetched > 0:
	case s.fetcher.Prefetch(req):
		return none, errGeo{"GEO 数据库正在下载，请稍后再试", true}
	case sn != nil && sn.Error != "":
		return none, errGeo{"GEO 数据库下载失败：" + sn.Error, false}
	default:
		return none, errGeo{"GEO 数据库的地址无效", false}
	}
	v, err := s.parsed("g", req, sn, func(body []byte) (any, error) { return read(body) })
	if err != nil {
		return none, errGeo{err.Error(), false}
	}
	return v.(T), nil
}

// geoSet writes a category of a Geo database as a rule set, once for every
// copy of the database. There is none when the database lacks the category.
func (s *Server) geoSet(src profile.Sources, sn *store.Snapshot, kind, code string) ([]byte, error) {
	v, err := s.cache.get("s:"+kind+":"+code+":"+sn.Key, sn.Hash, func() (any, int, error) {
		rules, err := src.GeoRules(kind, code)
		if err != nil || len(rules) == 0 {
			return nil, 0, err
		}
		body, err := target.EncodeGeoSet(rules)
		return body, len(body), err
	})
	body, _ := v.([]byte)
	return body, err
}

// geoDatabases lists every Geo database a profile, its draft or what
// devices get, points at, with Mio's copy of each. Without profiles, it
// lists the defaults.
func (s *Server) geoDatabases() ([]*v1.GeoDatabase, error) {
	list, err := s.store.Profiles()
	if err != nil {
		return nil, err
	}
	var out []*v1.GeoDatabase
	add := func(name, url, user string) {
		i := slices.IndexFunc(out, func(d *v1.GeoDatabase) bool { return d.Name == name && d.Url == url })
		if i < 0 {
			out = append(out, &v1.GeoDatabase{Name: name, Url: url, IsDefault: url == profile.DefaultGeoURL(name)})
			i = len(out) - 1
		}
		if user != "" && !slices.Contains(out[i].Profiles, user) {
			out[i].Profiles = append(out[i].Profiles, user)
		}
	}
	for _, name := range profile.GeoNames {
		add(name, profile.DefaultGeoURL(name), "")
	}
	for _, info := range list {
		p, err := s.store.Profile(info.ID)
		if err != nil {
			return nil, err
		}
		texts := []string{p.Draft}
		if p.Published != nil {
			texts = append(texts, p.PublishedBody)
		}
		for _, text := range texts {
			c, err := profile.Parse([]byte(text))
			if err != nil {
				continue
			}
			for _, name := range profile.GeoNames {
				add(name, c.GeoURL(name), p.Name)
			}
		}
	}
	// The defaults stand for what profiles will use until there are some.
	if len(list) > 0 {
		out = slices.DeleteFunc(out, func(d *v1.GeoDatabase) bool { return len(d.Profiles) == 0 })
	}
	// Names in geox-url's order, the defaults first.
	slices.SortStableFunc(out, func(a, b *v1.GeoDatabase) int {
		if d := slices.Index(profile.GeoNames, a.Name) - slices.Index(profile.GeoNames, b.Name); d != 0 {
			return d
		}
		switch {
		case a.IsDefault == b.IsDefault:
			return strings.Compare(a.Url, b.Url)
		case a.IsDefault:
			return -1
		}
		return 1
	})
	for i := range out {
		req := geoRequest(out[i].Url)
		if sn := s.fetcher.State(req); sn != nil {
			out[i].Fetched, out[i].Size, out[i].Error = sn.Fetched, int64(sn.Size), sn.Error
		}
		out[i].Refreshing = s.fetcher.Running(req)
	}
	return out, nil
}

// RefreshGeoDatabase downloads a Geo database of the list now.
func (s *Server) RefreshGeoDatabase(ctx context.Context, req *v1.RefreshGeoDatabaseRequest) (*v1.RefreshGeoDatabaseResponse, error) {
	list, err := s.geoDatabases()
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(list, func(d *v1.GeoDatabase) bool { return d.Url == req.Url }) {
		return nil, badRequest("没有配置引用此 GEO 数据库地址")
	}
	// The databases are large and some mirrors slow.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if _, err := s.fetcher.Fetch(ctx, geoRequest(req.Url)); err != nil {
		return nil, badRequest("下载失败：" + err.Error())
	}
	dbs, err := s.geoDatabases()
	return &v1.RefreshGeoDatabaseResponse{Databases: dbs}, err
}
