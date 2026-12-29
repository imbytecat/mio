package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect/v2"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/agent"
	"github.com/imbytecat/mio/internal/cache"
	"github.com/imbytecat/mio/internal/library"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/templates"
)

const maxDraftBytes = 8 << 20

func cleanName(name, what string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", badRequest(what + "不能为空")
	}
	if utf8.RuneCountInString(name) > 64 {
		return "", badRequest(what + "不能超过 64 个字符")
	}
	return name, nil
}

func versionMessage(v *store.VersionInfo) *v1.VersionInfo {
	if v == nil {
		return nil
	}
	return &v1.VersionInfo{Number: int32(v.Number), Note: v.Note, Created: v.Created, Size: int64(v.Size)}
}

func profileInfoMessage(p store.ProfileInfo) *v1.ProfileInfo {
	return &v1.ProfileInfo{
		Id: p.ID, Name: p.Name, DraftRev: p.DraftRev, Dirty: p.Dirty, Published: versionMessage(p.Published),
		Devices: int32(p.Devices), Usage: usageMessage(p.Usage), Created: p.Created, Updated: p.Updated,
	}
}

func profileMessage(p *store.Profile) *v1.Profile {
	return &v1.Profile{Info: profileInfoMessage(p.ProfileInfo), Draft: p.Draft, PublishedBody: p.PublishedBody}
}

// problems are what is wrong with the version devices get, why they get
// nothing, and what goes out directly. There was nothing wrong when it was
// published, but its sources have changed since.
func (s *Server) problems(p store.ProfileInfo) []*v1.Diagnostic {
	if p.Published == nil {
		return nil
	}
	c, err := s.published(&p)
	if err != nil {
		return []*v1.Diagnostic{unreadable(err).Error}
	}
	version := func() string { return s.library.Fingerprint(c) }
	list, _ := cache.Get(s.files, "problems "+c.Sum, version, func() ([]*v1.Diagnostic, int, error) {
		found := s.assess(library.AtHand, s.library, c, using).found
		found = slices.DeleteFunc(found, func(d profile.Diagnostic) bool { return d.Level != "error" && d.Code != profile.GoesDirect })
		return mapSlice(found, diagnosticMessage), 0, nil
	})
	return list
}

func usageMessage(choice string) *v1.UsageChoice {
	switch choice {
	case "":
		return nil
	case store.UsageSum:
		return &v1.UsageChoice{Choice: &v1.UsageChoice_Sum{Sum: true}}
	}
	return &v1.UsageChoice{Choice: &v1.UsageChoice_SourceId{SourceId: choice}}
}

// logProfile are the fields of the log that say which profile an ID is of.
func (s *Server) logProfile(id string) []any {
	attrs := []any{"profile_id", id}
	if p, err := s.store.ProfileInfo(id); err == nil {
		attrs = append(attrs, "profile", p.Name)
	}
	return attrs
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

func (s *Server) ListProblems(_ context.Context, req *v1.ListProblemsRequest) (*v1.ListProblemsResponse, error) {
	list, err := s.store.Profiles()
	if req.ProfileId != "" {
		var p *store.ProfileInfo
		if p, err = s.store.ProfileInfo(req.ProfileId); err == nil {
			list = []store.ProfileInfo{*p}
		}
	}
	if err != nil {
		return nil, err
	}
	return &v1.ListProblemsResponse{Profiles: mapSlice(list, func(p store.ProfileInfo) *v1.ProfileProblems {
		return &v1.ProfileProblems{ProfileId: p.ID, Problems: s.problems(p)}
	})}, nil
}

func (s *Server) CreateProfile(ctx context.Context, req *v1.CreateProfileRequest) (*v1.CreateProfileResponse, error) {
	name, err := cleanName(req.Name, "配置名称")
	if err != nil {
		return nil, err
	}
	// Creating it would fail for that too, but only after the download.
	if err := s.store.ProfileNameFree(name); err != nil {
		return nil, err
	}
	var body, usage string
	var from []any
	move := profile.Import
	switch input := req.Input.(type) {
	case *v1.CreateProfileRequest_CopyFrom:
		p, err := s.store.Profile(input.CopyFrom)
		if err != nil {
			return nil, err
		}
		body, usage = p.Draft, p.Usage
		from = []any{"from", "copy", "source", p.Name}
	case *v1.CreateProfileRequest_Url:
		ctx, cancel := context.WithTimeout(ctx, s.patience)
		defer cancel()
		data, err := s.library.Import(ctx, input.Url, agent.Asks(ctx))
		if err != nil {
			return nil, badRequest("无法下载配置：" + err.Error())
		}
		body = string(data)
		from = []any{"from", "url", "source", logs.Origin(input.Url)}
	case *v1.CreateProfileRequest_Yaml:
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
	if req.GetTemplate() == nil && req.GetCopyFrom() == "" {
		if err := checkConfig(body); err != nil {
			return nil, err
		}
	}
	var p *store.Profile
	create := func(text string) (err error) {
		p, err = s.store.CreateProfile(name, text, usage)
		return err
	}
	if req.GetCopyFrom() != "" {
		err = create(body)
	} else {
		_, err = s.adopt(ctx, adoption{body, name, move, req.GetTemplate(), create})
	}
	if err != nil {
		return nil, err
	}
	slog.Info("已创建配置", append([]any{"profile", p.Name, "profile_id", p.ID}, from...)...)
	return &v1.CreateProfileResponse{Profile: profileMessage(p)}, nil
}

// checkConfig refuses what is no config. Subscriptions of other clients and the
// answers of a server that has none may be YAML too, which would make a config of
// settings nobody knows.
func checkConfig(text string) error {
	start := []rune(strings.Join(strings.Fields(strings.TrimPrefix(text, "\ufeff")), " "))
	if len(start) == 0 {
		return badRequest("配置内容不能为空")
	}
	c, err := profile.Parse([]byte(text))
	if err == nil && len(c.ProxyProviders)+len(c.Groups)+len(c.RuleProviders)+len(c.Rules) > 0 {
		return nil
	}
	if found, err := node.ParsePasted(text); err == nil {
		n := len(found.Nodes)
		return withDetail(connect.CodeInvalidArgument, fmt.Sprintf("内容是节点订阅（%s，%d 个节点），不是配置文件", found.Format.Label(), n), &v1.OnlyNodes{Count: int32(n)})
	}
	// Scripts in a page may look like settings.
	if err != nil && start[0] == '<' {
		return badRequest("内容是网页，不是配置文件")
	}
	if !profile.IsConfig([]byte(text)) {
		if len(start) > 100 {
			start = append(start[:100], '…')
		}
		return badRequest("内容不是配置文件：" + string(start))
	}
	return nil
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
	p, err := s.store.ProfileInfo(req.Id)
	if err != nil {
		return nil, err
	}
	choice, label := "", "自动"
	if req.Usage.GetSum() {
		choice, label = store.UsageSum, "合计"
	} else if id := req.Usage.GetSourceId(); id != "" {
		src, err := s.library.Sources.Get(id)
		if err != nil {
			return nil, err
		}
		choice, label = src.ID, src.Spec.Name
	}
	if err := s.store.SetUsage(p.ID, choice); err != nil {
		return nil, err
	}
	slog.Info("已修改设备显示的流量信息", "profile", p.Name, "profile_id", p.ID, "usage", label)
	return &v1.SetProfileUsageResponse{}, nil
}

func (s *Server) DeleteProfile(_ context.Context, req *v1.DeleteProfileRequest) (*v1.DeleteProfileResponse, error) {
	p, err := s.store.ProfileInfo(req.Id)
	if err != nil {
		return nil, err
	}
	if err := s.store.DeleteProfile(req.Id); err != nil {
		return nil, err
	}
	slog.Info("已删除配置", "profile", p.Name, "profile_id", p.ID, "devices", p.Devices)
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
	v, err := s.store.Version(req.ProfileId, int(req.Number))
	if err != nil {
		return nil, err
	}
	return &v1.GetVersionResponse{Info: versionMessage(&v.VersionInfo), Body: v.Body}, nil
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

func (s *Server) SaveDraft(ctx context.Context, req *v1.SaveDraftRequest) (*v1.SaveDraftResponse, error) {
	if len(req.Text) > maxDraftBytes {
		return nil, badRequest("配置文件过大")
	}
	out, text := &v1.SaveDraftResponse{}, profile.UnixLines(req.Text)
	save := func(text string) (err error) {
		out.Rev, err = s.store.SaveDraft(req.Id, text, req.Rev)
		return err
	}
	var err error
	if !req.Adopt {
		err = save(text)
	} else if p, e := s.store.ProfileInfo(req.Id); e != nil {
		err = e
	} else if p.DraftRev != req.Rev {
		// The library has no use for what is not saved.
		err = store.ErrConflict
	} else if out.Adopted, err = s.adopt(ctx, adoption{text: text, name: p.Name, move: profile.Adopt, keep: save}); err == nil {
		text = out.Adopted.Text
	}
	if err != nil {
		return nil, s.draftError(req.Id, err)
	}
	found, err := s.Inspect(ctx, &v1.InspectRequest{Text: text})
	out.Inspection = found.GetInspection()
	return out, err
}

func (s *Server) Publish(ctx context.Context, req *v1.PublishRequest) (*v1.PublishResponse, error) {
	p, err := s.store.Profile(req.Id)
	if err != nil {
		return nil, err
	}
	if p.DraftRev != req.Rev {
		return nil, s.draftError(p.ID, store.ErrConflict)
	}
	v, err := s.publish(ctx, p, strings.TrimSpace(req.Note))
	if err != nil {
		return nil, err
	}
	return &v1.PublishResponse{Version: versionMessage(v)}, nil
}

// publish makes the draft of a profile what devices get.
func (s *Server) publish(ctx context.Context, p *store.Profile, note string) (*store.VersionInfo, error) {
	if utf8.RuneCountInString(note) > 200 {
		return nil, badRequest("版本说明不能超过 200 个字符")
	}
	c, err := profile.Parse([]byte(p.Draft))
	if err != nil {
		return nil, badRequest(err.Error())
	}
	// Names of nodes are only certain once Mio has every source, and those of
	// Geo categories once it has the databases.
	ctx, cancel := s.patiently(ctx)
	defer cancel()
	found := s.assess(ctx, s.library, c, publishing).found
	if n := profile.Errors(found); n > 0 {
		return nil, withDetail(connect.CodeFailedPrecondition, fmt.Sprintf("“%s”有 %d 个错误，修正后才能发布", p.Name, n), &v1.PublishDiagnostics{Diagnostics: mapSlice(found, diagnosticMessage)})
	}
	// The draft may be an old version that was restored.
	restored := 0
	if p.Published != nil && p.Dirty {
		restored = s.store.VersionWithBody(p.ID, p.Draft)
	}
	v, err := s.store.Publish(p.ID, p.DraftRev, note, c.Uses()...)
	if err != nil {
		return nil, s.draftError(p.ID, err)
	}
	attrs := []any{"profile", p.Name, "profile_id", p.ID, "version", v.Number}
	if note != "" {
		attrs = append(attrs, "note", note)
	}
	if restored > 0 {
		attrs = append(attrs, "restored", restored)
	}
	slog.Info("已发布配置", attrs...)
	return v, nil
}
