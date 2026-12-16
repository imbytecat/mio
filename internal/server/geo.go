package server

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/profile"
)

func (s *Server) ListGeoDatabases(_ context.Context, _ *v1.ListGeoDatabasesRequest) (*v1.ListGeoDatabasesResponse, error) {
	dbs, err := s.geoDatabases()
	return &v1.ListGeoDatabasesResponse{Databases: dbs}, err
}

func (s *Server) ListGeoSiteCodes(_ context.Context, req *v1.ListGeoSiteCodesRequest) (*v1.ListGeoSiteCodesResponse, error) {
	g, err := s.geosite(req.Url)
	if err != nil {
		return &v1.ListGeoSiteCodesResponse{Error: err.Error(), Pending: errors.Is(err, errGeoPending)}, nil
	}
	return &v1.ListGeoSiteCodesResponse{Codes: g.Codes()}, nil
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
			out = append(out, &v1.GeoDatabase{Name: name, Url: url, IsDefault: url == profile.DefaultGeoURL(name), Profiles: []string{}})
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
			out[i].Fetched, out[i].Size = sn.Fetched, int64(sn.Size)
			if sn.Error != "" && sn.Attempted >= sn.Fetched {
				out[i].Error = sn.Error
			}
		}
		out[i].Refreshing = s.fetcher.Running(req)
	}
	return out, nil
}

// refreshGeo downloads a Geo database of the list now.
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
