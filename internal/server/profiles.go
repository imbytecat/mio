package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/imbytecat/mio/internal/mihomo"
	"github.com/imbytecat/mio/internal/store"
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

type publishError struct{ diagnostics []mihomo.Diagnostic }

func (e publishError) Error() string {
	return fmt.Sprintf("配置有 %d 个错误，修正后才能发布", mihomo.Errors(e.diagnostics))
}
func (e publishError) Details() map[string]any { return map[string]any{"diagnostics": e.diagnostics} }

func (s *Server) profileRoutes(api *http.ServeMux) {
	api.HandleFunc("GET /api/templates", s.admin(func(http.ResponseWriter, *http.Request) (any, error) {
		return templates.All, nil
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
		return nil, s.store.RenameProfile(r.PathValue("id"), name)
	})))
	api.HandleFunc("DELETE /api/profiles/{id}", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.store.DeleteProfile(r.PathValue("id"))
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
		return s.store.CreateLink(r.PathValue("id"), label)
	})))
	api.HandleFunc("PATCH /api/links/{id}", s.admin(withBody(func(r *http.Request, b struct{ Label string }) (any, error) {
		label, err := cleanName(b.Label, "链接名称")
		if err != nil {
			return nil, err
		}
		if err := s.store.UpdateLink(r.PathValue("id"), label); err != nil {
			return nil, err
		}
		return s.store.Link(r.PathValue("id"))
	})))
	api.HandleFunc("POST /api/links/{id}/rotate", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if err := s.store.RotateLink(r.PathValue("id")); err != nil {
			return nil, err
		}
		return s.store.Link(r.PathValue("id"))
	}))
	api.HandleFunc("DELETE /api/links/{id}", s.admin(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.store.DeleteLink(r.PathValue("id"))
	}))
}

type createRequest struct {
	Name     string `json:"name"`
	Template string `json:"template"`
	YAML     string `json:"yaml"`
	URL      string `json:"url"`
	From     string `json:"from"`
}

func (s *Server) createProfile(r *http.Request, b createRequest) (any, error) {
	name, err := cleanName(b.Name, "配置名称")
	if err != nil {
		return nil, err
	}
	var body string
	switch {
	case b.From != "":
		p, err := s.store.Profile(b.From)
		if err != nil {
			return nil, err
		}
		body = p.Draft
	case b.URL != "":
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		data, err := s.fetcher.Get(ctx, b.URL)
		if err != nil {
			return nil, badRequest("无法下载配置：" + err.Error())
		}
		body = string(data)
	case b.YAML != "":
		body = b.YAML
	default:
		t, ok := templates.Find(b.Template)
		if !ok {
			return nil, badRequest("请选择一个模板")
		}
		body = t.Body
	}
	if len(body) > maxDraftBytes {
		return nil, badRequest("配置文件过大")
	}
	if b.From == "" && b.Template == "" {
		if _, err := mihomo.Parse([]byte(body)); err != nil {
			return nil, badRequest("这不是有效的 Mihomo 配置：" + err.Error())
		}
	}
	return s.store.CreateProfile(name, body)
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
	c, err := mihomo.Parse([]byte(p.Draft))
	if err != nil {
		return nil, badRequest(err.Error())
	}
	if diags := c.Check(); mihomo.Errors(diags) > 0 {
		return nil, apiErrorWith{apiError{http.StatusUnprocessableEntity, publishError{diags}.Error()}, publishError{diags}}
	}
	// Devices would get an error instead of this version.
	if _, err := s.compile(r.Context(), c, ""); err != nil {
		return nil, apiError{http.StatusUnprocessableEntity, "无法编译：" + err.Error()}
	}
	note := strings.TrimSpace(b.Note)
	if utf8.RuneCountInString(note) > 200 {
		return nil, badRequest("版本说明最多 200 个字符")
	}
	return s.store.Publish(id, b.Rev, note)
}

// apiErrorWith pairs a status with extra response fields.
type apiErrorWith struct {
	apiError
	details interface{ Details() map[string]any }
}

func (e apiErrorWith) Details() map[string]any { return e.details.Details() }
func (e apiErrorWith) Unwrap() error           { return e.apiError }
