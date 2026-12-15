package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/imbytecat/mio/internal/mihomo"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/upstream"
)

// Providers without an interval are refreshed at most this often.
const (
	defaultProxyAge = time.Hour
	defaultRuleAge  = 24 * time.Hour
)

func maxAge(interval int, fallback time.Duration) time.Duration {
	if interval > 0 {
		return time.Duration(interval) * time.Second
	}
	return fallback
}

func plainError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	fmt.Fprintln(w, msg)
}

// published loads the link and the config devices should receive.
func (s *Server) published(w http.ResponseWriter, r *http.Request) (*store.Link, *store.Profile, *mihomo.Config, bool) {
	link, err := s.store.LinkByToken(r.PathValue("token"))
	if err != nil {
		plainError(w, http.StatusNotFound, "订阅链接无效或已被删除")
		return nil, nil, nil, false
	}
	p, err := s.store.Profile(link.Profile)
	if err != nil {
		plainError(w, http.StatusNotFound, "订阅链接无效或已被删除")
		return nil, nil, nil, false
	}
	if p.Published == nil {
		plainError(w, http.StatusServiceUnavailable, "这份配置还没有发布")
		return nil, nil, nil, false
	}
	c, err := mihomo.Parse([]byte(p.PublishedBody))
	if err != nil {
		plainError(w, http.StatusInternalServerError, "已发布的配置无法读取")
		return nil, nil, nil, false
	}
	return link, p, c, true
}

func (s *Server) deviceConfig(w http.ResponseWriter, r *http.Request) {
	link, p, c, ok := s.published(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	opt := mihomo.RenderOptions{
		Mode:   link.Mode,
		Base:   origin(r) + "/sub/" + url.PathEscape(link.Token),
		Header: fmt.Sprintf(" %s · 第 %d 版 · 由 Mio 生成于 %s", p.Name, p.Published.Number, time.Now().Format("2006-01-02 15:04")),
	}
	if link.Mode == store.ModeInline {
		opt.ProxyBody = func(pp mihomo.ProxyProvider) []byte {
			return s.freshBody(ctx, proxyRequest(pp), maxAge(pp.Interval, defaultProxyAge))
		}
		opt.RuleBody = func(rp mihomo.RuleProvider) []byte {
			return s.freshBody(ctx, ruleRequest(rp), maxAge(rp.Interval, defaultRuleAge))
		}
	}
	out, err := c.Render(opt)
	if err != nil {
		plainError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/yaml; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(p.Name+".yaml"))
	h.Set("Profile-Update-Interval", "12")
	if info := s.usageInfo(c); info != "" {
		h.Set("Subscription-Userinfo", info)
	}
	s.store.TouchLink(link.ID, r.UserAgent())
	w.Write(out)
}

func (s *Server) freshBody(ctx context.Context, req upstream.Request, age time.Duration) []byte {
	sn, err := s.fetcher.Fresh(ctx, req, age)
	if err != nil || sn == nil || sn.Fetched == 0 {
		return nil
	}
	return sn.Body
}

// usageInfo passes on the traffic header of the first subscription that
// has one, so clients can show remaining traffic and expiry.
func (s *Server) usageInfo(c *mihomo.Config) string {
	for _, p := range c.ProxyProviders {
		if p.Type != "http" {
			continue
		}
		if sn := s.fetcher.State(proxyRequest(p)); sn != nil && sn.Info != "" {
			return sn.Info
		}
	}
	return ""
}

func (s *Server) deviceProvider(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, _, c, ok := s.published(w, r)
		if !ok {
			return
		}
		name := r.PathValue("name")
		var req upstream.Request
		var age time.Duration
		binary := false
		switch kind {
		case upstream.KindProxy:
			p := c.ProxyProvider(name)
			if p == nil || p.Type != "http" {
				plainError(w, http.StatusNotFound, "没有这个代理集合")
				return
			}
			req, age = proxyRequest(*p), maxAge(p.Interval, defaultProxyAge)
		default:
			p := c.RuleProvider(name)
			if p == nil || p.Type != "http" {
				plainError(w, http.StatusNotFound, "没有这个规则集合")
				return
			}
			req, age = ruleRequest(*p), maxAge(p.Interval, defaultRuleAge)
			binary = p.Format == "mrs"
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		sn, err := s.fetcher.Fresh(ctx, req, age)
		if err != nil || sn == nil || sn.Fetched == 0 {
			plainError(w, http.StatusBadGateway, "上游暂时无法访问，且没有可用的缓存")
			return
		}
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		if kind == upstream.KindProxy && sn.Info != "" {
			h.Set("Subscription-Userinfo", sn.Info)
		}
		if binary {
			h.Set("Content-Type", "application/octet-stream")
		} else {
			h.Set("Content-Type", "text/plain; charset=utf-8")
		}
		w.Write(sn.Body)
	}
}
