package profile

import (
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/metacubex/mihomo/component/geodata/router"
	"google.golang.org/protobuf/proto"
)

// GeoSite answers GEOSITE conditions from a geosite.dat file, the same data
// Mihomo downloads from geox-url.
type GeoSite struct {
	lists    map[string][]*router.Domain
	mu       sync.Mutex
	matchers map[string]router.DomainMatcher
}

func LoadGeoSite(data []byte) (*GeoSite, error) {
	var list router.GeoSiteList
	if err := proto.Unmarshal(data, &list); err != nil {
		return nil, errors.New("GeoSite 数据损坏或格式不符")
	}
	g := &GeoSite{lists: map[string][]*router.Domain{}, matchers: map[string]router.DomainMatcher{}}
	for _, entry := range list.GetEntry() {
		g.lists[strings.ToLower(entry.GetCountryCode())] = entry.GetDomain()
	}
	if len(g.lists) == 0 {
		return nil, errors.New("GeoSite 数据为空")
	}
	return g, nil
}

func (g *GeoSite) Codes() []string {
	codes := make([]string, 0, len(g.lists))
	for code := range g.lists {
		codes = append(codes, code)
	}
	slices.Sort(codes)
	return codes
}

func hasAttrs(d *router.Domain, attrs []string) bool {
	for _, want := range attrs {
		found := false
		for _, a := range d.GetAttribute() {
			if strings.EqualFold(a.GetKey(), want) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func (g *GeoSite) matcher(code string) (router.DomainMatcher, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if m, ok := g.matchers[code]; ok {
		return m, nil
	}
	parts := strings.Split(code, "@")
	domains, ok := g.lists[strings.TrimSpace(parts[0])]
	if !ok {
		return nil, errors.New("未找到 GEOSITE 分类 " + parts[0])
	}
	if attrs := parts[1:]; len(attrs) > 0 {
		var filtered []*router.Domain
		for _, d := range domains {
			if hasAttrs(d, attrs) {
				filtered = append(filtered, d)
			}
		}
		domains = filtered
	}
	m, err := router.NewSuccinctMatcherGroup(domains)
	if err != nil {
		return nil, errors.New("无法读取 GeoSite 分类 " + code)
	}
	g.matchers[code] = m
	return m, nil
}

func (g *GeoSite) Match(code, host string) (bool, error) {
	code = strings.ToLower(strings.TrimSpace(code))
	not := strings.HasPrefix(code, "!")
	code = strings.TrimPrefix(code, "!")
	if code == "" {
		return false, errors.New("GEOSITE 分类为空")
	}
	m, err := g.matcher(code)
	if err != nil {
		return false, err
	}
	return m.ApplyDomain(host) != not, nil
}
