package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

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

// conflictError carries the current draft so the panel can recover.
type conflictError struct {
	rev  int64
	text string
}

func (e conflictError) Error() string { return store.ErrConflict.Error() }
func (e conflictError) Unwrap() error { return store.ErrConflict }
func (e conflictError) Details() map[string]any {
	return map[string]any{"rev": e.rev, "text": e.text}
}

type publishError struct{ diagnostics []profile.Diagnostic }

func (e publishError) Error() string {
	return fmt.Sprintf("配置有 %d 个错误，修正后才能发布", profile.Errors(e.diagnostics))
}
func (e publishError) Details() map[string]any { return map[string]any{"diagnostics": e.diagnostics} }

func (s *Server) profileRoutes(api *http.ServeMux) {
	api.HandleFunc("GET /api/templates", s.admin(func(http.ResponseWriter, *http.Request) (any, error) {
		return templates.All, nil
	}))
	api.HandleFunc("GET /api/targets", s.admin(func(http.ResponseWriter, *http.Request) (any, error) {
		return target.All, nil
	}))
	api.HandleFunc("GET /api/profiles", s.admin(func(http.ResponseWriter, *http.Request) (any, error) {
		return s.store.Profiles()
	}))
	api.HandleFunc("POST /api/profiles", s.admin(withBody(s.createProfile)))
	api.HandleFunc("POST /api/profiles/order", s.admin(withBody(func(_ *http.Request, b struct{ IDs []string }) (any, error) {
		return nil, s.store.ReorderProfiles(b.IDs)
	})))
	api.HandleFunc("GET /api/profiles/{id}", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.store.Profile(r.PathValue("id"))
	}))
	api.HandleFunc("PATCH /api/profiles/{id}", s.admin(withBody(func(r *http.Request, b struct{ Name string }) (any, error) {
		name, err := cleanName(b.Name, "配置名称")
		if err != nil {
			return nil, err
		}
		if err := s.store.RenameProfile(r.PathValue("id"), name); err != nil {
			return nil, err
		}
		slog.Info("已重命名配置", "profile", name, "profile_id", r.PathValue("id"))
		return nil, nil
	})))
	api.HandleFunc("PUT /api/profiles/{id}/usage", s.admin(withBody(func(r *http.Request, b struct{ Usage string }) (any, error) {
		p, err := s.store.Profile(r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		usage := strings.TrimSpace(b.Usage)
		if len([]rune(usage)) > 128 {
			return nil, badRequest("节点来源名称太长")
		}
		if err := s.store.SetUsage(p.ID, usage); err != nil {
			return nil, err
		}
		slog.Info("已修改设备显示的流量信息", "profile", p.Name, "profile_id", p.ID, "usage", usage)
		return nil, nil
	})))
	api.HandleFunc("DELETE /api/profiles/{id}", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		p, err := s.store.Profile(r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if err := s.store.DeleteProfile(p.ID); err != nil {
			return nil, err
		}
		slog.Info("已删除配置", "profile", p.Name, "profile_id", p.ID, "links", p.Links)
		return nil, nil
	}))
	api.HandleFunc("PUT /api/profiles/{id}/draft", s.admin(withBody(s.saveDraft)))
	api.HandleFunc("POST /api/profiles/{id}/publish", s.admin(withBody(s.publish)))
	api.HandleFunc("GET /api/profiles/{id}/versions", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.store.Versions(r.PathValue("id"))
	}))
	api.HandleFunc("GET /api/versions/{id}", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			return nil, store.ErrNotFound
		}
		return s.store.Version(id)
	}))
	api.HandleFunc("GET /api/profiles/{id}/links", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.store.Links(r.PathValue("id"))
	}))
	api.HandleFunc("POST /api/profiles/{id}/links", s.admin(withBody(func(r *http.Request, b struct{ Label string }) (any, error) {
		label, err := cleanName(b.Label, "链接名称")
		if err != nil {
			return nil, err
		}
		link, err := s.store.CreateLink(r.PathValue("id"), label)
		if err != nil {
			return nil, err
		}
		slog.Info("已创建订阅链接", "link", link.Label, "link_id", link.ID, "profile_id", link.Profile)
		return link, nil
	})))
	api.HandleFunc("PATCH /api/links/{id}", s.admin(withBody(func(r *http.Request, b struct{ Label string }) (any, error) {
		label, err := cleanName(b.Label, "链接名称")
		if err != nil {
			return nil, err
		}
		if err := s.store.UpdateLink(r.PathValue("id"), label); err != nil {
			return nil, err
		}
		slog.Info("已重命名订阅链接", "link", label, "link_id", r.PathValue("id"))
		return s.store.Link(r.PathValue("id"))
	})))
	api.HandleFunc("POST /api/links/{id}/rotate", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if err := s.store.RotateLink(r.PathValue("id")); err != nil {
			return nil, err
		}
		link, err := s.store.Link(r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		slog.Info("已更换订阅链接地址，旧地址失效", "link", link.Label, "link_id", link.ID, "profile_id", link.Profile)
		return link, nil
	}))
	api.HandleFunc("GET /api/links/{id}/visits", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.store.Visits(r.PathValue("id"))
	}))
	api.HandleFunc("DELETE /api/links/{id}", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		link, err := s.store.Link(r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if err := s.store.DeleteLink(link.ID); err != nil {
			return nil, err
		}
		slog.Info("已删除订阅链接", "link", link.Label, "link_id", link.ID, "profile_id", link.Profile)
		return nil, nil
	}))
}

type createRequest struct {
	// nil retains the all-sources template behavior for older clients.
	Sources    []string `json:"sources"`
	LocalRules bool     `json:"localRules"`
	Name       string   `json:"name"`
	Template   string   `json:"template"`
	YAML       string   `json:"yaml"`
	URL        string   `json:"url"`
	From       string   `json:"from"`
}

func (s *Server) createProfile(r *http.Request, b createRequest) (any, error) {
	name, err := cleanName(b.Name, "配置名称")
	if err != nil {
		return nil, err
	}
	var body string
	// Where the config came from, for the log.
	var from []any
	template := false
	switch {
	case b.From != "":
		p, err := s.store.Profile(b.From)
		if err != nil {
			return nil, err
		}
		body = p.Draft
		from = []any{"from", "copy", "source", p.Name}
	case b.URL != "":
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		data, err := s.fetcher.Get(ctx, b.URL)
		if err != nil {
			return nil, badRequest("无法下载配置：" + err.Error())
		}
		body = string(data)
		from = []any{"from", "url", "source", logs.Origin(b.URL)}
	case b.YAML != "":
		body = b.YAML
		from = []any{"from", "yaml"}
	default:
		t, ok := templates.Find(b.Template)
		if !ok {
			return nil, badRequest("请选择一个模板")
		}
		body = t.Body
		from = []any{"from", "template", "source", t.ID}
		template = true
	}
	if len(body) > maxDraftBytes {
		return nil, badRequest("配置文件过大")
	}
	if b.From == "" {
		if _, err := profile.Parse([]byte(body)); err != nil {
			return nil, badRequest("这不是有效的 Mihomo 配置：" + err.Error())
		}
		// Profiles only use the libraries: what the config writes itself
		// moves there.
		a, err := s.adopt([]byte(body), name, template, b.LocalRules && !template, b.Sources)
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
	return p, nil
}

type draftRequest struct {
	Text string `json:"text"`
	Rev  int64  `json:"rev"`
}

type draftResponse struct {
	Rev        int64       `json:"rev"`
	Inspection *Inspection `json:"inspection"`
}

func (s *Server) saveDraft(r *http.Request, b draftRequest) (any, error) {
	if len(b.Text) > maxDraftBytes {
		return nil, badRequest("配置文件过大")
	}
	id := r.PathValue("id")
	rev, err := s.store.SaveDraft(id, b.Text, b.Rev)
	if errors.Is(err, store.ErrConflict) {
		p, perr := s.store.Profile(id)
		if perr != nil {
			return nil, perr
		}
		return nil, conflictError{rev: p.DraftRev, text: p.Draft}
	}
	if err != nil {
		return nil, err
	}
	return draftResponse{Rev: rev, Inspection: s.inspect([]byte(b.Text))}, nil
}

type publishRequest struct {
	Rev  int64  `json:"rev"`
	Note string `json:"note"`
}

func (s *Server) publish(r *http.Request, b publishRequest) (any, error) {
	id := r.PathValue("id")
	p, err := s.store.Profile(id)
	if err != nil {
		return nil, err
	}
	if p.DraftRev != b.Rev {
		return nil, conflictError{rev: p.DraftRev, text: p.Draft}
	}
	c, err := profile.Parse([]byte(p.Draft))
	if err != nil {
		return nil, badRequest(err.Error())
	}
	// Names of nodes are only certain once Mio has every source.
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	s.ensure(ctx, s.downloads(c))
	cancel()
	_, placed, _ := s.placeProviders(c, "")
	if diags := append(c.Check(placed), s.libraryDiagnostics(c)...); profile.Errors(diags) > 0 {
		return nil, apiErrorWith{apiError{http.StatusUnprocessableEntity, publishError{diags}.Error()}, publishError{diags}}
	}
	// Devices would get an error instead of this version.
	if _, err := s.compile(r.Context(), target.Default(), c, "", false); err != nil {
		slog.Warn("发布失败：无法编译", "profile", p.Name, "profile_id", id, "error", err)
		return nil, apiError{http.StatusUnprocessableEntity, "无法编译：" + err.Error()}
	}
	note := strings.TrimSpace(b.Note)
	if utf8.RuneCountInString(note) > 200 {
		return nil, badRequest("版本说明最多 200 个字符")
	}
	// The panel rolls back by restoring an old version to the draft.
	restored := 0
	if p.Published != nil && p.Dirty {
		restored = s.store.VersionWithBody(id, p.Draft)
	}
	v, err := s.store.Publish(id, b.Rev, note)
	if err != nil {
		return nil, err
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
	return v, nil
}

// apiErrorWith pairs a status with extra response fields.
type apiErrorWith struct {
	apiError
	details interface{ Details() map[string]any }
}

func (e apiErrorWith) Details() map[string]any { return e.details.Details() }
func (e apiErrorWith) Unwrap() error           { return e.apiError }
