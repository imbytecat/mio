package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect/v2"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/target"
	"github.com/imbytecat/mio/internal/templates"
)

const maxDraftBytes = 8 << 20

func cleanName(name, what string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", badRequest(what + "不能为空")
	}
	if utf8.RuneCountInString(name) > 60 {
		return "", badRequest(what + "最多 60 个字符")
	}
	return name, nil
}

func versionMessage(v *store.VersionInfo) *v1.VersionInfo {
	if v == nil {
		return nil
	}
	return &v1.VersionInfo{Id: v.ID, Number: int32(v.Number), Note: v.Note, Created: v.Created, Size: int64(v.Size)}
}

func profileInfoMessage(p store.ProfileInfo) *v1.ProfileInfo {
	return &v1.ProfileInfo{
		Id: p.ID, Name: p.Name, DraftRev: p.DraftRev, Dirty: p.Dirty, Published: versionMessage(p.Published),
		Links: int32(p.Links), Usage: p.Usage, Created: p.Created, Updated: p.Updated,
	}
}

func profileMessage(p *store.Profile) *v1.Profile {
	return &v1.Profile{Info: profileInfoMessage(p.ProfileInfo), Draft: p.Draft, PublishedBody: p.PublishedBody}
}

func (s *Server) ListTemplates(context.Context, *v1.ListTemplatesRequest) (*v1.ListTemplatesResponse, error) {
	return &v1.ListTemplatesResponse{Templates: mapSlice(templates.All, func(t templates.Template) *v1.Template {
		return &v1.Template{Id: t.ID, Name: t.Name, Description: t.Description}
	})}, nil
}

func (s *Server) ListProfiles(context.Context, *v1.ListProfilesRequest) (*v1.ListProfilesResponse, error) {
	list, err := s.store.Profiles()
	if err != nil {
		return nil, err
	}
	return &v1.ListProfilesResponse{Profiles: mapSlice(list, profileInfoMessage)}, nil
}

func (s *Server) GetProfile(_ context.Context, req *v1.GetProfileRequest) (*v1.GetProfileResponse, error) {
	p, err := s.store.Profile(req.Id)
	if err != nil {
		return nil, err
	}
	return &v1.GetProfileResponse{Profile: profileMessage(p)}, nil
}

func (s *Server) CreateProfile(ctx context.Context, req *v1.CreateProfileRequest) (*v1.CreateProfileResponse, error) {
	name, err := cleanName(req.Name, "配置名称")
	if err != nil {
		return nil, err
	}
	var body string
	var from []any
	move := profile.Import
	switch input := req.Input.(type) {
	case *v1.CreateProfileRequest_CopyFrom:
		p, err := s.store.Profile(input.CopyFrom)
		if err != nil {
			return nil, err
		}
		body = p.Draft
		from = []any{"from", "copy", "source", p.Name}
	case *v1.CreateProfileRequest_Url:
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		data, err := s.fetcher.Get(ctx, input.Url)
		if err != nil {
			return nil, badRequest("无法下载配置：" + err.Error())
		}
		body = string(data)
		from = []any{"from", "url", "source", logs.Origin(input.Url)}
	case *v1.CreateProfileRequest_Yaml:
		if strings.TrimSpace(input.Yaml) == "" {
			return nil, badRequest("配置内容不能为空")
		}
		body = input.Yaml
		from = []any{"from", "yaml"}
	case *v1.CreateProfileRequest_Template:
		t, ok := templates.Find(input.Template.GetId())
		if !ok {
			return nil, badRequest("请选择一个模板")
		}
		body = t.Body
		move = profile.Adopt
		from = []any{"from", "template", "source", t.ID}
	default:
		return nil, badRequest("请选择配置来源")
	}
	if len(body) > maxDraftBytes {
		return nil, badRequest("配置文件过大")
	}
	if req.GetCopyFrom() == "" {
		a, err := s.adopt([]byte(body), name, move, req.GetTemplate())
		if err != nil {
			return nil, err
		}
		body = a.Text
	}
	p, err := s.store.CreateProfile(name, body)
	if err != nil {
		return nil, err
	}
	slog.Info("已创建配置", append([]any{"profile", p.Name, "profile_id", p.ID}, from...)...)
	return &v1.CreateProfileResponse{Profile: profileMessage(p)}, nil
}

func (s *Server) RenameProfile(_ context.Context, req *v1.RenameProfileRequest) (*v1.RenameProfileResponse, error) {
	name, err := cleanName(req.Name, "配置名称")
	if err != nil {
		return nil, err
	}
	if err := s.store.RenameProfile(req.Id, name); err != nil {
		return nil, err
	}
	slog.Info("已重命名配置", "profile", name, "profile_id", req.Id)
	return &v1.RenameProfileResponse{}, nil
}

func (s *Server) ReorderProfiles(_ context.Context, req *v1.ReorderProfilesRequest) (*v1.ReorderProfilesResponse, error) {
	return &v1.ReorderProfilesResponse{}, s.store.ReorderProfiles(req.Ids)
}

func (s *Server) SetProfileUsage(_ context.Context, req *v1.SetProfileUsageRequest) (*v1.SetProfileUsageResponse, error) {
	p, err := s.store.Profile(req.Id)
	if err != nil {
		return nil, err
	}
	usage := strings.TrimSpace(req.Usage)
	if utf8.RuneCountInString(usage) > 128 {
		return nil, badRequest("节点来源名称太长")
	}
	if err := s.store.SetUsage(p.ID, usage); err != nil {
		return nil, err
	}
	slog.Info("已修改设备显示的流量信息", "profile", p.Name, "profile_id", p.ID, "usage", cmp.Or(usage, "自动"))
	return &v1.SetProfileUsageResponse{}, nil
}

func (s *Server) DeleteProfile(_ context.Context, req *v1.DeleteProfileRequest) (*v1.DeleteProfileResponse, error) {
	p, err := s.store.Profile(req.Id)
	if err != nil {
		return nil, err
	}
	if err := s.store.DeleteProfile(req.Id); err != nil {
		return nil, err
	}
	slog.Info("已删除配置", "profile", p.Name, "profile_id", p.ID, "links", p.Links)
	return &v1.DeleteProfileResponse{}, nil
}

func (s *Server) ListVersions(_ context.Context, req *v1.ListVersionsRequest) (*v1.ListVersionsResponse, error) {
	list, err := s.store.Versions(req.ProfileId)
	if err != nil {
		return nil, err
	}
	return &v1.ListVersionsResponse{Versions: mapSlice(list, func(v store.VersionInfo) *v1.VersionInfo { return versionMessage(&v) })}, nil
}

func (s *Server) GetVersion(_ context.Context, req *v1.GetVersionRequest) (*v1.GetVersionResponse, error) {
	v, err := s.store.Version(req.Id)
	if err != nil {
		return nil, err
	}
	return &v1.GetVersionResponse{Info: versionMessage(&v.VersionInfo), Profile: v.Profile, Body: v.Body}, nil
}

// A failed optimistic write needs both the latest revision and its text.
func (s *Server) draftError(id string, err error) error {
	if !errors.Is(err, store.ErrConflict) {
		return err
	}
	p, err := s.store.Profile(id)
	if err != nil {
		return err
	}
	return withDetail(connect.CodeAborted, store.ErrConflict.Error(), &v1.DraftConflict{Rev: p.DraftRev, Text: p.Draft})
}

func (s *Server) SaveDraft(_ context.Context, req *v1.SaveDraftRequest) (*v1.SaveDraftResponse, error) {
	if len(req.Text) > maxDraftBytes {
		return nil, badRequest("配置文件过大")
	}
	rev, err := s.store.SaveDraft(req.Id, req.Text, req.Rev)
	if err != nil {
		return nil, s.draftError(req.Id, err)
	}
	return &v1.SaveDraftResponse{Rev: rev, Inspection: s.inspect([]byte(req.Text), "")}, nil
}

func (s *Server) Publish(ctx context.Context, req *v1.PublishRequest) (*v1.PublishResponse, error) {
	id := req.Id
	p, err := s.store.Profile(id)
	if err != nil {
		return nil, err
	}
	if p.DraftRev != req.Rev {
		return nil, s.draftError(id, store.ErrConflict)
	}
	c, err := profile.Parse([]byte(p.Draft))
	if err != nil {
		return nil, badRequest(err.Error())
	}
	// Names of nodes are only certain once Mio has every source, and those of
	// Geo categories once it has the databases.
	fetchCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	s.ensure(fetchCtx, s.downloads(c))
	src := s.copies(fetchCtx, c, "")
	_, placed, _ := s.placeProviders(c, "")
	if diags := s.diagnose(c, placed, src); profile.Errors(diags) > 0 {
		return nil, withDetail(connect.CodeFailedPrecondition, fmt.Sprintf("配置有 %d 个错误，修正后才能发布", profile.Errors(diags)), &v1.PublishDiagnostics{Diagnostics: mapSlice(diags, diagnosticMessage)})
	}
	// Devices would get an error instead of this version.
	plan, err := c.Plan(src)
	if err != nil {
		slog.Warn("发布失败：无法编译", "profile", p.Name, "profile_id", id, "error", err)
		return nil, connect.Errorf(connect.CodeFailedPrecondition, "无法生成配置：%s", err)
	}
	for _, t := range target.All {
		// Someone who writes settings for a format uses it too.
		if t != target.Default() && !c.Mentions(t.ID) {
			continue
		}
		_, _, err := t.Render(plan)
		// A Geo database Mio cannot get now is no fault of the profile.
		if _, missing := errors.AsType[errGeo](err); err != nil && !missing {
			slog.Warn("发布失败：无法编译", "profile", p.Name, "profile_id", id, "format", t.ID, "error", err)
			return nil, connect.Errorf(connect.CodeFailedPrecondition, "无法生成 %s 配置：%s", t.Name, err)
		}
	}
	note := strings.TrimSpace(req.Note)
	if utf8.RuneCountInString(note) > 200 {
		return nil, badRequest("版本说明最多 200 个字符")
	}
	// The panel rolls back by restoring an old version to the draft.
	restored := 0
	if p.Published != nil && p.Dirty {
		restored = s.store.VersionWithBody(id, p.Draft)
	}
	v, err := s.store.Publish(id, req.Rev, note)
	if err != nil {
		return nil, s.draftError(id, err)
	}
	attrs := []any{"profile", p.Name, "profile_id", id, "version", v.Number}
	if note != "" {
		attrs = append(attrs, "note", note)
	}
	if restored > 0 {
		slog.Info("已回滚配置", append(attrs, "restored", restored)...)
	} else {
		slog.Info("已发布配置", attrs...)
	}
	return &v1.PublishResponse{Version: versionMessage(v)}, nil
}
