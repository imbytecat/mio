// Package source describes the node library every profile takes its nodes
// from: subscriptions Mio downloads and sets of nodes written by hand. A
// profile uses one through an http proxy-provider whose url is the source's
// address, mio://sources/<id>. Devices get the nodes themselves in their
// files, filtered and renamed as the source says, and never see the address.
package source

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/ident"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/script"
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

// Spec is everything about a source but its address.
type Spec struct {
	// Key is the ID configs have it under, see internal/ident.
	Key  string `json:"key"`
	Name string `json:"name"`
	Kind Kind   `json:"kind"`
	// Disabled is for a source nobody is to have the nodes of for now.
	Disabled bool `json:"disabled,omitempty"`
	// A subscription's download, every Interval seconds (0 means hourly),
	// through Proxy when set.
	URL      string              `json:"url,omitempty"`
	Header   map[string][]string `json:"header,omitempty"`
	Proxy    string              `json:"proxy,omitempty"`
	Interval int                 `json:"interval,omitempty"`
	// Outside says that the URL is from an agent, and leads into no private
	// network. ProxyOutside says the same of the proxy.
	Outside      bool `json:"outside,omitempty"`
	ProxyOutside bool `json:"proxyOutside,omitempty"`
	// Script finds the nodes in a download that is no subscription, see package
	// script. It knows the Variables by their names.
	Script    string              `json:"script,omitempty"`
	Variables map[string]Variable `json:"variables,omitempty"`
	// Nodes written by hand: a YAML list of proxy mappings, kept as written.
	Nodes string `json:"nodes,omitempty"`
	// What happens to them, but for a dialer: outbounds are a profile's.
	node.Processing
}

// Variable is a text for a script, such as a password.
type Variable struct {
	Value string `json:"value"`
	// Secret is for one that agents are not told.
	Secret bool `json:"secret,omitempty"`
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
	s.Key = strings.TrimSpace(s.Key)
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
	s.Rename = slices.DeleteFunc(s.Rename, func(r node.Rename) bool { return r.Pattern == "" })
	if s.Kind == Nodes {
		s.URL, s.Header, s.Proxy, s.Interval, s.Script = "", nil, "", 0, ""
	} else {
		s.Nodes = ""
	}
	// Errors count the lines of a script, so it stays as it is.
	if strings.TrimSpace(s.Script) == "" {
		s.Script, s.Variables = "", nil
	}
	maps.DeleteFunc(s.Variables, func(_ string, v Variable) bool { return v.Value == "" })
}

// Env has the variables as the script gets them.
func (s Spec) Env() map[string]string {
	env := make(map[string]string, len(s.Variables))
	for name, v := range s.Variables {
		env[name] = v.Value
	}
	return env
}

// Keyed is the spec with an ID, and which one that is. When it has none, it gets
// the wanted one if it can be, or one that is made up.
func (s Spec) Keyed(taken func(string) bool, wanted string) (Spec, string) {
	if s.Key == "" {
		// A set of nodes has no address, and its name is mostly 自建节点.
		usual := "nodes"
		if s.Kind == Subscription {
			usual = "sub"
		}
		s.Key = ident.New(taken, wanted, s.Name, ident.Site(s.URL), usual)
	}
	return s, s.Key
}

// Validate reports the first problem of a cleaned spec.
func (s Spec) Validate() error {
	if s.Name == "" {
		return errors.New("请填写名称")
	}
	if len([]rune(s.Name)) > 64 {
		return errors.New("名称不能超过 64 个字符")
	}
	if err := ident.Check(s.Key); err != nil {
		return err
	}
	switch s.Kind {
	case Subscription:
		if !download.ValidURL(s.URL) {
			return errors.New("请填写 http:// 或 https:// 开头的链接")
		}
		if s.Interval < 0 {
			return errors.New("更新间隔不能是负数")
		}
		if s.Proxy != "" {
			if _, err := download.ParseProxy(s.Proxy); err != nil {
				return err
			}
		}
		req, _ := s.Download()
		if err := req.Stays(); err != nil {
			return err
		}
		if s.Script != "" {
			if err := script.Check(s.Script); err != nil {
				return err
			}
		}
	case Nodes:
		r, err := s.Local()
		if err != nil {
			return err
		}
		if len(r.Skipped) > 0 {
			return &NodeError{r.Skipped[0]}
		}
		if len(r.Nodes) == 0 {
			return errors.New("至少添加一个节点")
		}
		seen := map[string]bool{}
		for _, n := range r.Nodes {
			name := node.Str(n["name"])
			if seen[name] {
				return fmt.Errorf("节点名称“%s”重复", name)
			}
			seen[name] = true
		}
		if err := s.Processing.Check(); err != nil {
			return err
		}
		_, err = s.Apply(r.Nodes)
		return err
	default:
		return errors.New("来源类型应为订阅或自建节点")
	}
	return s.Processing.Check()
}

// NodeError is what is wrong with a node written by hand.
type NodeError struct{ node.Skipped }

func (e *NodeError) Error() string {
	if e.Name == "" {
		return fmt.Sprintf("第 %d 行：%s", e.Line, e.Reason)
	}
	return fmt.Sprintf("节点“%s”：%s", e.Name, e.Reason)
}

// NoneLeft says that a source leaves out every node it has.
type NoneLeft struct {
	// Key is what a config has the filter under that leaves out the most.
	Key string
	// Nodes is how many there are, Example the first of those it leaves out.
	Nodes   int
	Example string
}

func (e *NoneLeft) Error() string {
	return fmt.Sprintf("%d 个节点均被筛选条件排除，例如“%s”", e.Nodes, e.Example)
}

// Apply processes nodes. When the filters leave none of them, there is an error
// that says why, besides what became of each.
func (s Spec) Apply(nodes []node.Node) ([]node.Outcome, error) {
	outcomes, err := node.Process(nodes, s.Processing)
	if err != nil || len(nodes) == 0 || len(node.Kept(outcomes)) > 0 {
		return outcomes, err
	}
	// Nothing but news is what comes when a subscription has run out.
	isNode := func(o node.Outcome) bool { return !node.IsNotice(o.Name) }
	if s.Kind == Subscription && !slices.ContainsFunc(outcomes, isNode) {
		return outcomes, fmt.Errorf("订阅中仅有提示信息，没有节点，例如“%s”", outcomes[0].Name)
	}
	by := map[string][]string{}
	for _, o := range outcomes {
		by[o.Dropped] = append(by[o.Dropped], o.Name)
	}
	none := &NoneLeft{Nodes: len(nodes) - len(by[node.Disabled])}
	for _, key := range []string{"filter", "exclude-filter", "exclude-type"} {
		if names := by[key]; len(names) > len(by[none.Key]) {
			none.Key, none.Example = key, names[0]
		}
	}
	if none.Key == "" {
		// Someone has switched off all there are.
		return outcomes, nil
	}
	return outcomes, none
}

// Same reports whether two specs give devices the same nodes: the same
// download or the same nodes written by hand, processed alike. Names, IDs,
// download settings and how the nodes are written down do not count.
func (s Spec) Same(o Spec) bool {
	if s.Kind != o.Kind || s.Disabled != o.Disabled {
		return false
	}
	switch s.Kind {
	case Subscription:
		if s.URL != o.URL || !maps.EqualFunc(s.Header, o.Header, slices.Equal) || s.Script != o.Script || !maps.Equal(s.Env(), o.Env()) {
			return false
		}
	case Nodes:
		a, errA := s.Local()
		b, errB := o.Local()
		if errA != nil || errB != nil || !reflect.DeepEqual(a.Nodes, b.Nodes) {
			return false
		}
	}
	return s.Processing.Same(o.Processing)
}

// Download is how a subscription comes; ok is false for nodes written by
// hand.
func (s Spec) Download() (req download.Request, ok bool) {
	return download.Request{Kind: download.Nodes, URL: s.URL, Header: s.Header, Proxy: s.Proxy, Outside: s.Outside, ProxyOutside: s.ProxyOutside,
		Off: s.Disabled}, s.Kind == Subscription
}

// Reading is what a source finds in a download.
type Reading struct {
	node.Result
	// Script is what its script said, besides the nodes.
	Script script.Output
}

// Read finds the nodes in a download. It fails when there is none: with a
// script.Error when that is up to the script, and otherwise with a
// download.Junk. A script stops when ctx ends.
func (s Spec) Read(ctx context.Context, body []byte) (r Reading, err error) {
	if s.Script == "" {
		if r.Result, err = node.Parse(body); err == nil && len(r.Nodes) == 0 {
			err = errors.New("订阅中没有节点")
			if refused := r.Refused(); len(refused) > 0 {
				err = errors.New("订阅中没有可用的节点：" + refused[0].Reason)
			}
		}
		if err != nil {
			err = &download.Junk{Err: err}
		}
		return r, err
	}
	if r.Script, err = script.Run(ctx, s.Script, body, s.Env()); err != nil {
		return r, err
	}
	r.Result, err = node.ParseScripted(r.Script.Body)
	r.Script.Body = nil
	switch {
	case err != nil:
		return r, &script.Error{Text: "解析脚本返回的内容无法识别"}
	case len(r.Nodes) > 0:
		return r, nil
	case len(r.Skipped) > 0:
		return r, &script.Error{Text: "解析脚本返回的节点均无法使用：" + r.Skipped[0].Reason}
	}
	return r, &script.Error{Text: "解析脚本未返回节点"}
}

// Check fails for a download that has no node for the source. Services answer
// with a note instead of nodes when a subscription is over, or call the nodes
// something the filters do not know. The nodes a source has from before are
// better than none.
func (s Spec) Check(body []byte) error {
	r, err := s.Read(context.Background(), body)
	if err != nil {
		return err
	}
	_, err = s.Apply(r.Nodes)
	return err
}

// Local returns the nodes of a set written by hand.
func (s Spec) Local() (node.Result, error) { return node.ParseList(s.Nodes) }
