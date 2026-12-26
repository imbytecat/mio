package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	v1 "github.com/imbytecat/mio/gen/mio/v1"
	"github.com/imbytecat/mio/internal/cache"
	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/logs"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/store"
	"github.com/imbytecat/mio/internal/target"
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
	store   *store.Store
	w       http.ResponseWriter
	r       *http.Request
	device  *store.Device
	profile *store.ProfileInfo
	visit   store.Visit
}

// receive finds out which device asks for something of a kind. Someone else
// gets an answer right away.
func (s *Server) receive(w http.ResponseWriter, r *http.Request, kind string) (*visitor, bool) {
	d, err := s.store.DeviceByToken(r.PathValue("token"))
	var p *store.ProfileInfo
	if err == nil {
		p, err = s.store.ProfileInfo(d.Profile)
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		// A device that still has a deleted or replaced link, or a stranger.
		s.strangers.Warn("配置链接无效", "ip", logs.ClientIP(r), "client", clientLabel(r))
		plainError(w, http.StatusNotFound, "配置链接无效：设备已被删除，或链接已重置")
	case err != nil:
		plainError(w, http.StatusInternalServerError, "无法读取数据库")
	default:
		return &visitor{s.store, w, r, d, p, store.Visit{Kind: kind, IP: logs.ClientIP(r), Agent: r.UserAgent()}}, true
	}
	return nil, false
}

// attrs say in the log who the visitor is, and more.
func (v *visitor) attrs(more ...any) []any {
	return append([]any{"device", v.device.Name, "device_id", v.device.ID, "profile", v.profile.Name,
		"ip", v.visit.IP, "client", clientLabel(v.r)}, more...)
}

// record keeps what the device asked for, and what came of it. Whoever asks
// with HEAD, such as a link checker, does not want the file itself.
func (v *visitor) record() {
	if v.r.Method != http.MethodHead {
		v.store.Visit(v.device.ID, v.visit)
	}
}

// refuse tells the device why it gets nothing.
func (v *visitor) refuse(status int, reason string) {
	v.visit.Error = reason
	v.record()
	plainError(v.w, status, reason)
}

// deviceConfig sends a device the published version of its profile, written
// for its target. Mio keeps its copies current in the background, so
// this only waits for a download Mio has never had.
func (s *Server) deviceConfig(w http.ResponseWriter, r *http.Request) {
	v, ok := s.receive(w, r, store.VisitConfig)
	if !ok {
		return
	}
	d, p := v.device, v.profile
	v.visit.Name = d.Target
	if p.Published == nil {
		slog.Warn("设备请求未发布的配置", v.attrs()...)
		v.refuse(http.StatusServiceUnavailable, "配置尚未发布")
		return
	}
	v.visit.Version = p.Published.Number
	attrs := v.attrs("version", p.Published.Number, "target", d.Target)
	c, err := s.published(p)
	if err != nil {
		// Not the error: it would quote the config, secrets included.
		slog.Error("已发布的配置无法读取", attrs...)
		v.refuse(http.StatusInternalServerError, "已发布的配置无法读取")
		return
	}
	t, ok := target.Lookup(d.Target)
	if !ok {
		v.refuse(http.StatusInternalServerError, "不支持客户端「"+d.Target+"」")
		return
	}
	f, err := s.deliver(r.Context(), t, c)
	if err != nil {
		slog.Error("无法为设备编译配置", append(attrs, "error", err)...)
		v.refuse(http.StatusBadGateway, err.Error())
		return
	}
	slog.Info("设备拉取配置", attrs...)

	hd := w.Header()
	hd.Set("Content-Type", t.ContentType)
	hd.Set("Cache-Control", "no-store")
	hd.Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(p.Name+t.Ext))
	hd.Set("Profile-Update-Interval", "12")
	hd.Set("Vary", "Accept-Encoding")
	if info := s.usageInfo(c, p.Usage); info != "" {
		hd.Set("Subscription-Userinfo", info)
	}
	v.record()
	// Only the device knows where it reaches Mio, and gets the Geo databases.
	text := f.at(origin(r), url.PathEscape(d.Token))
	if acceptsGzip(r) {
		hd.Set("Content-Encoding", "gzip")
		hd.Set("Content-Length", strconv.Itoa(text.Compressed))
		text.Gzip(w)
		return
	}
	hd.Set("Content-Length", strconv.Itoa(text.Length))
	io.Copy(w, text.Plain())
}

// usageInfo is the Subscription-Userinfo devices get, which clients show as
// traffic and expiry, by the choice of a profile, see store.ProfileInfo. A
// source the config does not have is no choice.
func (s *Server) usageInfo(c *profile.Config, choice string) string {
	var infos []string
	seen := map[string]bool{}
	for _, p := range c.ProxyProviders {
		src, err := s.library.SourceOf(p)
		if err != nil || seen[src.ID] {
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

// deviceGeo sends a device Mio's copy of a Geo database, or a category of one
// as a rule set.
func (s *Server) deviceGeo(w http.ResponseWriter, r *http.Request) {
	v, ok := s.receive(w, r, store.VisitGeo)
	if !ok {
		return
	}
	name := r.PathValue("name")
	v.visit.Name = name
	database := name
	kind, code, part := target.GeoSet(name)
	if part {
		database = strings.ToLower(kind)
	}
	if !slices.Contains(geo.Names, database) {
		v.refuse(http.StatusNotFound, "指定的 GEO 数据库不存在")
		return
	}
	attrs := v.attrs("name", name)
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	sn, err := s.library.GeoCopy(ctx, database)
	if err != nil {
		slog.Error("设备请求的 GEO 数据库没有可用缓存", append(attrs, "error", err)...)
		v.refuse(http.StatusBadGateway, "GEO 数据库"+err.Error())
		return
	}
	var body []byte
	if part {
		body, err = s.geoSet(database, kind, code)
	} else if sn, err = s.library.GeoFile(database); err == nil {
		body = sn.Body
	}
	switch {
	case errors.Is(err, errNoCategory):
		v.refuse(http.StatusNotFound, err.Error())
		return
	case err != nil:
		slog.Error("无法读取 GEO 数据库", append(attrs, "error", err)...)
		v.refuse(http.StatusBadGateway, err.Error())
		return
	case part:
		// A device downloads one for every category its rules name. That
		// says no more than the visit for the config that names them.
		slog.Debug("设备下载 GEO 分类", attrs...)
	default:
		slog.Info("设备下载 GEO 数据库", attrs...)
		v.record()
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", `"`+sn.Hash+`"`)
	http.ServeContent(w, r, name, time.Unix(sn.Fetched, 0), bytes.NewReader(body))
	// Others who download the database share the copy until then.
	runtime.KeepAlive(sn)
}

var errNoCategory = errors.New("GEO 数据库里没有这个分类")

// geoSet writes a category of a Geo database as a rule set, once for every
// copy of the database.
func (s *Server) geoSet(database, kind, code string) ([]byte, error) {
	version := func() string { return s.library.GeoHash(database) }
	return cache.Get(s.files, "geo "+kind+" "+code, version, func() ([]byte, int, error) {
		rules, err := s.library.GeoRules(kind, code)
		if err != nil {
			return nil, 0, err
		}
		if len(rules) == 0 {
			return nil, 0, errNoCategory
		}
		body, err := target.EncodeGeoSet(rules)
		return body, len(body), err
	})
}
