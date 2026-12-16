package server

import (
	"context"
	"log/slog"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/clientinfo"
	"github.com/imbytecat/mio/internal/store"
)

func visitMessage(v store.Visit) *v1.Visit {
	kind := v1.VisitKind_VISIT_KIND_CONFIG
	if v.Kind == store.VisitGeo {
		kind = v1.VisitKind_VISIT_KIND_GEO
	}
	return &v1.Visit{
		At: v.At, Ip: v.IP, Client: clientMessage(clientinfo.Parse(v.Agent)), Kind: kind,
		Name: v.Name, Version: int32(v.Version), Error: v.Error,
	}
}

func linkMessage(l store.Link) *v1.SubscriptionLink {
	link := &v1.SubscriptionLink{
		Id: l.ID, Profile: l.Profile, Token: l.Token, Label: l.Label, Created: l.Created, LastUsed: l.LastUsed, Uses: l.Uses,
	}
	if l.LastVisit != nil {
		link.LastVisit = visitMessage(*l.LastVisit)
	}
	return link
}

func (s *Server) ListLinks(_ context.Context, req *v1.ListLinksRequest) (*v1.ListLinksResponse, error) {
	links, err := s.store.Links(req.ProfileId)
	if err != nil {
		return nil, err
	}
	return &v1.ListLinksResponse{Links: mapSlice(links, linkMessage)}, nil
}

func (s *Server) CreateLink(_ context.Context, req *v1.CreateLinkRequest) (*v1.CreateLinkResponse, error) {
	label, err := cleanName(req.Label, "链接名称")
	if err != nil {
		return nil, err
	}
	l, err := s.store.CreateLink(req.ProfileId, label)
	if err != nil {
		return nil, err
	}
	slog.Info("已创建订阅链接", "link", l.Label, "link_id", l.ID, "profile_id", l.Profile)
	return &v1.CreateLinkResponse{Link: linkMessage(*l)}, nil
}

func (s *Server) RenameLink(_ context.Context, req *v1.RenameLinkRequest) (*v1.RenameLinkResponse, error) {
	label, err := cleanName(req.Label, "链接名称")
	if err != nil {
		return nil, err
	}
	if err := s.store.UpdateLink(req.Id, label); err != nil {
		return nil, err
	}
	l, err := s.store.Link(req.Id)
	if err != nil {
		return nil, err
	}
	slog.Info("已重命名订阅链接", "link", label, "link_id", l.ID)
	return &v1.RenameLinkResponse{Link: linkMessage(*l)}, nil
}

func (s *Server) RotateLink(_ context.Context, req *v1.RotateLinkRequest) (*v1.RotateLinkResponse, error) {
	if err := s.store.RotateLink(req.Id); err != nil {
		return nil, err
	}
	l, err := s.store.Link(req.Id)
	if err != nil {
		return nil, err
	}
	slog.Info("已更换订阅链接地址，旧地址失效", "link", l.Label, "link_id", l.ID, "profile_id", l.Profile)
	return &v1.RotateLinkResponse{Link: linkMessage(*l)}, nil
}

func (s *Server) DeleteLink(_ context.Context, req *v1.DeleteLinkRequest) (*v1.DeleteLinkResponse, error) {
	l, err := s.store.Link(req.Id)
	if err != nil {
		return nil, err
	}
	if err := s.store.DeleteLink(l.ID); err != nil {
		return nil, err
	}
	slog.Info("已删除订阅链接", "link", l.Label, "link_id", l.ID, "profile_id", l.Profile)
	return &v1.DeleteLinkResponse{}, nil
}

func (s *Server) ListVisits(_ context.Context, req *v1.ListVisitsRequest) (*v1.ListVisitsResponse, error) {
	list, err := s.store.Visits(req.LinkId)
	if err != nil {
		return nil, err
	}
	return &v1.ListVisitsResponse{Visits: mapSlice(list, visitMessage)}, nil
}
