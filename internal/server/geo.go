package server

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/agent"
	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/library"
	"github.com/imbytecat/mio/internal/store"
)

// The Geo databases every profile shares.

func databaseMessage(d library.Database) *v1.GeoDatabase {
	return &v1.GeoDatabase{
		Name: d.Name, Url: d.URL, DefaultUrl: d.Default, Fetched: d.Fetched, Size: int64(d.Size), Error: d.Error, Refreshing: d.Refreshing,
		NextUrl: d.Next, NextError: d.NextError,
	}
}

func (s *Server) ListGeoDatabases(context.Context, *v1.ListGeoDatabasesRequest) (*v1.ListGeoDatabasesResponse, error) {
	list, err := s.library.Databases()
	return &v1.ListGeoDatabasesResponse{Databases: mapSlice(list, databaseMessage)}, err
}

func (s *Server) database(name string) (*v1.GeoDatabase, error) {
	list, err := s.library.Databases()
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(d library.Database) bool { return d.Name == name })
	if i < 0 {
		return nil, badRequest("没有这个 GEO 数据库")
	}
	return databaseMessage(list[i]), nil
}

// The databases are large and some mirrors slow.
const geoTimeout = 5 * time.Minute

func (s *Server) UpdateGeoDatabase(ctx context.Context, req *v1.UpdateGeoDatabaseRequest) (*v1.UpdateGeoDatabaseResponse, error) {
	if _, err := s.database(req.Name); err != nil {
		return nil, err
	}
	url := strings.TrimSpace(req.Url)
	if url != "" && !download.ValidURL(url) {
		return nil, badRequest("请填写 http:// 或 https:// 开头的地址")
	}
	ctx, cancel := context.WithTimeout(ctx, geoTimeout)
	defer cancel()
	if err := s.library.MoveDatabase(ctx, req.Name, url, agent.Asks(ctx)); err != nil {
		if ctx.Err() != nil || errors.Is(err, store.ErrStorage) {
			return nil, err
		}
		return nil, badRequest("无法使用这个地址：" + err.Error())
	}
	db, err := s.database(req.Name)
	return &v1.UpdateGeoDatabaseResponse{Database: db}, err
}

// RefreshGeoDatabase downloads a Geo database now.
func (s *Server) RefreshGeoDatabase(ctx context.Context, req *v1.RefreshGeoDatabaseRequest) (*v1.RefreshGeoDatabaseResponse, error) {
	if _, err := s.database(req.Name); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, geoTimeout)
	defer cancel()
	if err := s.library.RefreshDatabase(ctx, req.Name); err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		return nil, badRequest("下载失败：" + err.Error())
	}
	db, err := s.database(req.Name)
	return &v1.RefreshGeoDatabaseResponse{Database: db}, err
}

func (s *Server) ListGeoSiteCodes(context.Context, *v1.ListGeoSiteCodesRequest) (*v1.ListGeoSiteCodesResponse, error) {
	codes, err := s.library.SiteCodes()
	if missing, ok := errors.AsType[library.NoDatabase](err); ok {
		return &v1.ListGeoSiteCodesResponse{Error: missing.Error(), Pending: missing.Underway()}, nil
	}
	return &v1.ListGeoSiteCodesResponse{Codes: codes}, err
}
