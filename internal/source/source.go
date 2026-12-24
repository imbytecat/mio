// Package source describes the node library every profile takes its nodes
// from: subscriptions Mio downloads and sets of nodes written by hand. A
// profile uses one through an http proxy-provider whose url is the source's
// address, mio://sources/<id>; Mio builds its nodes in when compiling, so
// devices never see the address.
//
// Sources process their nodes on Mio, before any target renders them, so
// what they can do does not depend on what a client supports.
package source

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/upstream"
)

// Scheme starts the address of a source.
const Scheme = "mio://sources/"

// Ref is the address profiles use for the source with this ID.
func Ref(id string) string { return Scheme + id }

// Slot is the address of a provider still waiting for a source. Shared
// profiles leave one for every source, as sources stay with their owner;
// whoever imports the profile picks one of their own.
const Slot = Scheme

// IsSlot reports whether a provider url waits for a source.
func IsSlot(url string) bool { return url == Slot }

// IDOf reads the source ID out of a provider url; false for other urls.
func IDOf(url string) (string, bool) {
	id, ok := strings.CutPrefix(url, Scheme)
	return id, ok && id != "" && !strings.ContainsAny(id, "/?#")
}

type Kind string

const (
	// Subscription nodes are downloaded from a URL.
	Subscription Kind = "subscription"
	// Nodes are written by hand.
	Nodes Kind = "nodes"
)

// Settable lists the node settings a source can force on all its nodes.
var Settable = []string{"udp", "tfo", "mptcp", "skip-cert-verify"}

// Rename replaces what Pattern matches in node names by Target, which can
// refer to groups as $1.
type Rename struct {
	Pattern string `json:"pattern"`
	Target  string `json:"target"`
}

// Spec is everything about a source but its identity.
type Spec struct {
	Name string `json:"name"`
	Kind Kind   `json:"kind"`
	// A subscription's download, every Interval seconds (0 means hourly),
	// through Proxy when set.
	URL      string              `json:"url,omitempty"`
	Header   map[string][]string `json:"header,omitempty"`
	Proxy    string              `json:"proxy,omitempty"`
	Interval int                 `json:"interval,omitempty"`
	// Nodes written by hand: a YAML list of proxy mappings, kept as written.
	Nodes string `json:"nodes,omitempty"`

	// What happens to the nodes, in this order: filters, renames, flags
	// (node.FlagAdd or node.FlagRemove), affixes and forced settings.
	Filter        string          `json:"filter,omitempty"`
	ExcludeFilter string          `json:"excludeFilter,omitempty"`
	ExcludeType   string          `json:"excludeType,omitempty"`
	Rename        []Rename        `json:"rename,omitempty"`
	Flag          string          `json:"flag,omitempty"`
	Prefix        string          `json:"prefix,omitempty"`
	Suffix        string          `json:"suffix,omitempty"`
	Set           map[string]bool `json:"set,omitempty"`
}

// DefaultInterval is how often a subscription is downloaded when its spec
// does not say.
const DefaultInterval = time.Hour

// MaxAge is how long a download of the subscription stays current.
func (s Spec) MaxAge() time.Duration {
	if s.Interval > 0 {
		return time.Duration(s.Interval) * time.Second
	}
	return DefaultInterval
}

// Clean trims what people type around values.
func (s *Spec) Clean() {
	s.Name = strings.TrimSpace(s.Name)
	s.URL = strings.TrimSpace(s.URL)
	s.Proxy = strings.TrimSpace(s.Proxy)
	// 127.0.0.1:7890 is how proxy ports are usually given.
	if s.Proxy != "" && !strings.Contains(s.Proxy, "://") {
		s.Proxy = "http://" + s.Proxy
	}
	s.Filter = strings.TrimSpace(s.Filter)
	s.ExcludeFilter = strings.TrimSpace(s.ExcludeFilter)
	s.ExcludeType = strings.TrimSpace(s.ExcludeType)
	s.Rename = slices.DeleteFunc(s.Rename, func(r Rename) bool { return r.Pattern == "" })
	if s.Kind == Nodes {
		s.URL, s.Header, s.Proxy, s.Interval = "", nil, "", 0
	} else {
		s.Nodes = ""
	}
}

// Validate reports the first problem of a cleaned spec.
func (s Spec) Validate() error {
	if s.Name == "" {
		return errors.New("请填写名称")
	}
	if len([]rune(s.Name)) > 64 {
		return errors.New("名称不能超过 64 个字符")
	}
	switch s.Kind {
	case Subscription:
		u, err := url.Parse(s.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("请输入有效的 HTTP 或 HTTPS 订阅链接")
		}
		if s.Interval < 0 {
			return errors.New("更新间隔不能是负数")
		}
		if s.Proxy != "" {
			if _, err := upstream.ParseProxy(s.Proxy); err != nil {
				return err
			}
		}
	case Nodes:
		r, err := s.Local()
		if err != nil {
			return err
		}
		if len(r.Skipped) > 0 {
			sk, name := r.Skipped[0], ""
			if sk.Text != "" {
				name = "「" + sk.Text + "」"
			}
			return fmt.Errorf("第 %d 行%s：%s", sk.Line, name, sk.Reason)
		}
		if len(r.Nodes) == 0 {
			return errors.New("至少添加一个节点")
		}
		seen := map[string]bool{}
		for _, n := range r.Nodes {
			name := node.Str(n["name"])
			if seen[name] {
				return fmt.Errorf("节点名称重复：%s", name)
			}
			seen[name] = true
		}
	default:
		return errors.New("节点来源类型仅支持订阅和自建节点")
	}
	for k := range s.Set {
		if !slices.Contains(Settable, k) {
			return fmt.Errorf("不能统一设置 %s", k)
		}
	}
	if s.Flag != "" && s.Flag != node.FlagAdd && s.Flag != node.FlagRemove {
		return fmt.Errorf("无效的地区标识设置：%s", s.Flag)
	}
	_, err := node.Process(nil, s.Rules())
	return err
}

// Same reports whether two specs give devices the same nodes: the same
// download or the same nodes written by hand, processed alike. Names,
// download settings and how the nodes are written down do not count.
func (s Spec) Same(o Spec) bool {
	if s.Kind != o.Kind {
		return false
	}
	switch s.Kind {
	case Subscription:
		if s.URL != o.URL || !maps.EqualFunc(s.Header, o.Header, slices.Equal) {
			return false
		}
	case Nodes:
		a, errA := s.Local()
		b, errB := o.Local()
		if errA != nil || errB != nil || !reflect.DeepEqual(a.Nodes, b.Nodes) {
			return false
		}
	}
	return s.Filter == o.Filter && s.ExcludeFilter == o.ExcludeFilter && s.ExcludeType == o.ExcludeType &&
		slices.Equal(s.Rename, o.Rename) && s.Flag == o.Flag && s.Prefix == o.Prefix && s.Suffix == o.Suffix &&
		maps.Equal(s.Set, o.Set)
}

// Request is the download of a subscription.
func (s Spec) Request() upstream.Request {
	return upstream.Request{Kind: upstream.KindProxy, URL: s.URL, Header: s.Header, Proxy: s.Proxy, Check: check}
}

// check fails for a download without a node anyone could use. The nodes from
// before are better than none: groups without any let everything through.
func check(body []byte) error {
	r, err := node.Parse(body)
	if err != nil || len(r.Nodes) > 0 {
		return err
	}
	if refused := r.Refused(); len(refused) > 0 {
		return errors.New("订阅中没有可用的节点：" + refused[0].Reason)
	}
	return errors.New("订阅中没有节点")
}

// Local returns the nodes of a set written by hand.
func (s Spec) Local() (node.Result, error) { return node.ParseList(s.Nodes) }

// Rules is the processing of the spec in node terms.
func (s Spec) Rules() node.Rules {
	override := map[string]any{}
	for k, v := range s.Set {
		override[k] = v
	}
	if len(s.Rename) > 0 {
		list := make([]any, len(s.Rename))
		for i, r := range s.Rename {
			list[i] = map[string]any{"pattern": r.Pattern, "target": r.Target}
		}
		override["proxy-name"] = list
	}
	if s.Prefix != "" {
		override["additional-prefix"] = s.Prefix
	}
	if s.Suffix != "" {
		override["additional-suffix"] = s.Suffix
	}
	return node.Rules{Filter: s.Filter, ExcludeFilter: s.ExcludeFilter, ExcludeType: s.ExcludeType, Override: override, Flag: s.Flag}
}
