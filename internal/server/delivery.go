package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/clientinfo"
	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/stencil"
	"github.com/imbytecat/mio/internal/store"
)

// What devices get over HTTP. A device shows who it is with the token in the
// address, and finds out in plain text why it gets nothing.

func plainError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	fmt.Fprintln(w, msg)
}

// visitor is a device asking for something.
type visitor struct {
	store  *store.Store
	w      http.ResponseWriter
	r      *http.Request
	device *store.Device
	// profile is nil for a share.
	profile *store.ProfileInfo
	visit   store.Visit
}

// receive finds out which device asks for something of a kind. Someone else
// gets an answer right away, and so does one that is switched off.
func (s *Server) receive(w http.ResponseWriter, r *http.Request, kind string) (*visitor, bool) {
	d, err := s.store.DeviceByToken(r.PathValue("token"))
	var p *store.ProfileInfo
	if err == nil && d.Profile != "" {
		p, err = s.store.ProfileInfo(d.Profile)
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		// A device that still has a deleted or replaced link, or a stranger.
		s.strangers.Warn("链接无效", "ip", clientinfo.IP(r), "client", clientLabel(r))
		plainError(w, http.StatusNotFound, "链接无效：可能已被重置或删除")
	case err != nil:
		plainError(w, http.StatusInternalServerError, "无法读取数据库")
	default:
		if kind == store.VisitConfig && p == nil {
			kind = store.VisitNodes
		}
		v := &visitor{s.store, w, r, d, p, store.Visit{Kind: kind, IP: clientinfo.IP(r), Agent: r.UserAgent()}}
		if d.Disabled {
			slog.Info(kindOf(d.DeviceSpec)+"已停用，请求被拒绝", v.attrs()...)
			v.refuse(http.StatusForbidden, "此"+kindOf(d.DeviceSpec)+"已停用")
			return nil, false
		}
		return v, true
	}
	return nil, false
}

// attrs say in the log who the visitor is, and more.
func (v *visitor) attrs(more ...any) []any {
	who := []any{"share", v.device.Name, "share_id", v.device.ID}
	if v.profile != nil {
		who = []any{"device", v.device.Name, "device_id", v.device.ID, "profile", v.profile.Name}
	}
	return slices.Concat(who, []any{"ip", v.visit.IP, "client", clientLabel(v.r)}, more)
}

// record keeps what the device asked for, and what came of it. Whoever asks
// with HEAD, such as a link checker, does not want the file itself.
func (v *visitor) record() {
	if v.r.Method != http.MethodHead {
		v.store.Visit(v.device.ID, v.visit)
	}
}

// refuse tells the device why it gets nothing.
func (v *visitor) refuse(status int, reason string) { v.excuse(status, reason, reason) }

// excuse tells the device something else than the reason, which only its owner
// may know.
func (v *visitor) excuse(status int, reason, instead string) {
	v.visit.Error = reason
	v.record()
	plainError(v.w, status, instead)
}

// send gives the device its file, which has a name.
func (v *visitor) send(file *stencil.Text, as *format, name string) {
	v.record()
	h := v.w.Header()
	h.Set("Content-Type", as.mime+"; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name+as.extension))
	h.Set("Profile-Update-Interval", "12")
	h.Set("Vary", "Accept-Encoding")
	// Only the device knows where it reaches Mio, and gets the Geo databases.
	text := fileFor(file, link(v.r.Context(), devicePath(url.PathEscape(v.device.Token))))
	if acceptsGzip(v.r) {
		h.Set("Content-Encoding", "gzip")
		h.Set("Content-Length", strconv.Itoa(text.Compressed))
		text.Gzip(v.w)
		return
	}
	h.Set("Content-Length", strconv.Itoa(text.Length))
	io.Copy(v.w, text.Plain())
}

// deviceConfig sends a device the published version of its profile, or the nodes
// that are shared with it. Mio keeps its copies current in the background, so
// this only waits for a download Mio has never had.
func (s *Server) deviceConfig(w http.ResponseWriter, r *http.Request) {
	v, ok := s.receive(w, r, store.VisitConfig)
	if !ok {
		return
	}
	p := v.profile
	if p == nil {
		s.sharedNodes(v)
		return
	}
	if p.Published == nil {
		slog.Warn("设备请求未发布的配置", v.attrs()...)
		v.refuse(http.StatusServiceUnavailable, "配置尚未发布")
		return
	}
	v.visit.Version = p.Published.Number
	attrs := v.attrs("version", p.Published.Number)
	c, err := s.published(p)
	if err != nil {
		// Not the error: it would quote the config, secrets included.
		slog.Error("已发布的配置无法读取", attrs...)
		v.refuse(http.StatusInternalServerError, "已发布的配置无法读取")
		return
	}
	file, err := s.deliver(r.Context(), c, asConfig)
	if err != nil {
		slog.Error("无法为设备生成配置", append(attrs, "error", err)...)
		v.refuse(http.StatusBadGateway, err.Error())
		return
	}
	slog.Info("设备获取配置", attrs...)
	if info := s.usageInfo(c, p.Usage); info != "" {
		w.Header().Set("Subscription-Userinfo", info)
	}
	v.send(file, asConfig, p.Name)
}

// readsConfigs tells the clients that read a config of Mihomo by what they say
// they are. The others read links.
var readsConfigs = regexp.MustCompile(`(?i)clash|mihomo|stash`)

// formatFor is what a client gets nodes in: what the address asks for, or what
// it is known to read.
func formatFor(r *http.Request) *format {
	switch wanted := r.URL.Query().Get("format"); {
	case wanted == asLinks.name:
		return asLinks
	case wanted == asConfig.name, readsConfigs.MatchString(r.UserAgent()):
		return asConfig
	}
	return asLinks
}

// sharedNodes sends someone else the nodes that are shared with them. How much
// traffic there is left is nothing they have to know, nor what the sources are
// called.
func (s *Server) sharedNodes(v *visitor) {
	as := formatFor(v.r)
	v.visit.Name = as.name
	attrs := v.attrs("format", as.name)
	file, err := s.deliver(v.r.Context(), shared(v.device.Sources), as)
	switch {
	case errors.Is(err, errNoLinks):
		slog.Warn("分享的节点不适用于该客户端", attrs...)
		v.refuse(http.StatusNotAcceptable, err.Error())
	case err != nil:
		slog.Error("无法提供分享的节点", append(attrs, "error", err)...)
		v.excuse(http.StatusBadGateway, err.Error(), "节点暂不可用，请稍后重试")
	default:
		slog.Info("已提供分享的节点", attrs...)
		v.w.Header().Set("Profile-Title", "base64:"+base64.StdEncoding.EncodeToString([]byte(v.device.Name)))
		v.send(file, as, v.device.Name)
	}
}

// usageInfo is the Subscription-Userinfo devices get, which clients show as
// traffic and expiry, by the choice of a profile, see store.ProfileInfo. A
// source the config does not have, or that is switched off, is no choice.
func (s *Server) usageInfo(c *profile.Config, choice string) string {
	var infos []string
	seen := map[string]bool{}
	for _, p := range c.ProxyProviders {
		src, err := s.library.SourceOf(p)
		if err != nil || p.Disabled || src.Spec.Disabled || seen[src.ID] {
			continue
		}
		seen[src.ID] = true
		info := s.library.Info(src)
		if src.ID == choice {
			return info
		}
		if info != "" {
			infos = append(infos, info)
		}
	}
	switch {
	case len(infos) == 0:
		return ""
	case choice == store.UsageSum && len(infos) > 1:
		return sumUsage(infos)
	}
	return infos[0]
}

// sumUsage adds up traffic; the expiry is the earliest, the one to renew
// first.
func sumUsage(infos []string) string {
	var sum v1.Usage
	for _, info := range infos {
		u := parseUsage(info)
		sum.Upload += u.Upload
		sum.Download += u.Download
		sum.Total += u.Total
		if u.Expire > 0 && (sum.Expire == 0 || u.Expire < sum.Expire) {
			sum.Expire = u.Expire
		}
	}
	out := fmt.Sprintf("upload=%d; download=%d; total=%d", sum.Upload, sum.Download, sum.Total)
	if sum.Expire > 0 {
		out += fmt.Sprintf("; expire=%d", sum.Expire)
	}
	return out
}

func acceptsGzip(r *http.Request) bool {
	for part := range strings.SplitSeq(r.Header.Get("Accept-Encoding"), ",") {
		name, params, _ := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		q, ok := strings.CutPrefix(strings.TrimSpace(params), "q=")
		if !ok {
			return true
		}
		v, err := strconv.ParseFloat(q, 64)
		return err == nil && v > 0
	}
	return false
}

// deviceGeo sends a device Mio's copy of a Geo database.
func (s *Server) deviceGeo(w http.ResponseWriter, r *http.Request) {
	v, ok := s.receive(w, r, store.VisitGeo)
	if !ok {
		return
	}
	name := r.PathValue("name")
	v.visit.Name = name
	if !slices.Contains(geo.Names, name) {
		v.refuse(http.StatusNotFound, "该 GEO 数据库不存在")
		return
	}
	attrs := v.attrs("name", name)
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	if _, err := s.library.GeoCopy(ctx, name); err != nil {
		slog.Error("设备请求的 GEO 数据库没有可用缓存", append(attrs, "error", err)...)
		v.refuse(http.StatusBadGateway, "GEO 数据库"+err.Error())
		return
	}
	sn, err := s.library.GeoFile(name)
	if err != nil {
		slog.Error("无法读取 GEO 数据库", append(attrs, "error", err)...)
		v.refuse(http.StatusBadGateway, err.Error())
		return
	}
	slog.Info("设备下载 GEO 数据库", attrs...)
	v.record()
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", `"`+sn.Hash+`"`)
	http.ServeContent(w, r, name, time.Unix(sn.Fetched, 0), bytes.NewReader(sn.Body))
	// Others who download the database share the copy until then.
	runtime.KeepAlive(sn)
}
