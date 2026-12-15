package server

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/imbytecat/mio/internal/profile"
)

func (s *Server) geoRoutes(api *http.ServeMux) {
	api.HandleFunc("GET /api/geo", s.admin(func(http.ResponseWriter, *http.Request) (any, error) {
		return s.geoDatabases()
	}))
	api.HandleFunc("POST /api/geo/refresh", s.admin(withBody(s.refreshGeo)))
}

// geoDatabase is a Geo database devices download through Mio: one of the
// names of geox-url, from one address.
type geoDatabase struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	// Default is whether it is where Mihomo gets the database when a
	// profile does not say.
	Default bool `json:"default"`
	// Profiles name the profiles that point devices at it.
	Profiles []string `json:"profiles"`
	// Fetched is when Mio last downloaded it; 0 when it has no copy.
	Fetched    int64  `json:"fetched,omitempty"`
	Size       int    `json:"size,omitempty"`
	Error      string `json:"error,omitempty"`
	Refreshing bool   `json:"refreshing,omitempty"`
}

// geoDatabases lists every Geo database a profile, its draft or what
// devices get, points at, with Mio's copy of each. Without profiles, it
// lists the defaults.
func (s *Server) geoDatabases() ([]geoDatabase, error) {
	list, err := s.store.Profiles()
	if err != nil {
		return nil, err
	}
	var out []geoDatabase
	add := func(name, url, user string) {
		i := slices.IndexFunc(out, func(d geoDatabase) bool { return d.Name == name && d.URL == url })
		if i < 0 {
			out = append(out, geoDatabase{Name: name, URL: url, Default: url == profile.DefaultGeoURL(name), Profiles: []string{}})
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
		out = slices.DeleteFunc(out, func(d geoDatabase) bool { return len(d.Profiles) == 0 })
	}
	// Names in geox-url's order, the defaults first.
	slices.SortStableFunc(out, func(a, b geoDatabase) int {
		if d := slices.Index(profile.GeoNames, a.Name) - slices.Index(profile.GeoNames, b.Name); d != 0 {
			return d
		}
		switch {
		case a.Default == b.Default:
			return strings.Compare(a.URL, b.URL)
		case a.Default:
			return -1
		}
		return 1
	})
	for i := range out {
		req := geoRequest(out[i].URL)
		if sn := s.fetcher.State(req); sn != nil {
			out[i].Fetched, out[i].Size = sn.Fetched, sn.Size
			if sn.Error != "" && sn.Attempted >= sn.Fetched {
				out[i].Error = sn.Error
			}
		}
		out[i].Refreshing = s.fetcher.Running(req)
	}
	return out, nil
}

// refreshGeo downloads a Geo database of the list now.
func (s *Server) refreshGeo(r *http.Request, b struct{ URL string }) (any, error) {
	list, err := s.geoDatabases()
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(list, func(d geoDatabase) bool { return d.URL == b.URL }) {
		return nil, badRequest("没有配置用这个地址的 Geo 数据库")
	}
	// The databases are large and some mirrors slow.
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	if _, err := s.fetcher.Fetch(ctx, geoRequest(b.URL)); err != nil {
		return nil, badRequest("下载失败：" + err.Error())
	}
	return s.geoDatabases()
}
