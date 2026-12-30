// Package source describes the node library every profile takes its nodes
// from: subscriptions Mio downloads, scripts that find nodes elsewhere, and sets
// of nodes written by hand. A profile uses one through an http proxy-provider
// whose url is the source's address, mio://sources/<id>. Devices get the nodes
// themselves in their files, filtered and renamed as the source says, and never
// see where they are from.
package source

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/ident"
	"github.com/imbytecat/mio/internal/node"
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
	// Script nodes are found by a script, see package script.
	Script Kind = "script"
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
	// Where a subscription is.
	URL    string              `json:"url,omitempty"`
	Header map[string][]string `json:"header,omitempty"`
	// A script knows the Variables by their names.
	Script    string              `json:"script,omitempty"`
	Variables map[string]Variable `json:"variables,omitempty"`
	// Either is asked for nodes every Interval seconds (0 means hourly), through
	// Proxy when set.
	Proxy    string `json:"proxy,omitempty"`
	Interval int    `json:"interval,omitempty"`
	// Outside says that the URL or the script is from an agent, and leads into no
	// private network. ProxyOutside says the same of the proxy.
	Outside      bool `json:"outside,omitempty"`
	ProxyOutside bool `json:"proxyOutside,omitempty"`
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

// DefaultInterval is how often a source is asked for nodes when its spec does
// not say.
const DefaultInterval = time.Hour

// MaxAge is how long what it gave stays current.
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
	if s.Kind != Subscription {
		s.URL, s.Header = "", nil
	}
	// Errors count the lines of a script, so it stays as it is.
	if s.Kind != Script {
		s.Script, s.Variables = "", nil
	} else if strings.TrimSpace(s.Script) == "" {
		s.Script = ""
	}
	maps.DeleteFunc(s.Variables, func(_ string, v Variable) bool { return v.Value == "" })
	if s.Kind == Nodes {
		s.Proxy, s.Interval = "", 0
	} else {
		s.Nodes = ""
	}
}

// Env has the variables as the script gets them.
func (s Spec) Env() map[string]string {
	env := make(map[string]string, len(s.Variables))
	for name, v := range s.Variables {
		env[name] = v.Value
	}
	return env
}

// address is one in a script.
var address = regexp.MustCompile("https?://[^\\s'\"`]+")

// usual are the IDs of sources that have no name or address to make one of.
var usual = map[Kind]string{Subscription: "sub", Script: "script", Nodes: "nodes"}

// Keyed is the spec with an ID, and which one that is. When it has none, it gets
// the wanted one if it can be, or one that is made up.
func (s Spec) Keyed(taken func(string) bool, wanted string) (Spec, string) {
	if s.Key == "" {
		from := s.URL
		if s.Kind == Script {
			from = address.FindString(s.Script)
		}
		s.Key = ident.New(taken, wanted, s.Name, ident.Site(from), usual[s.Kind])
	}
	return s, s.Key
}

// ErrNoScript is for a source that is to have one.
var ErrNoScript = &download.ScriptError{Text: "请填写脚本"}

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
	case Script:
		if s.Script == "" {
			return ErrNoScript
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
		return errors.New("来源类型应为订阅、脚本或自建节点")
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
	if s.Kind != Nodes && !slices.ContainsFunc(outcomes, isNode) {
		return outcomes, fmt.Errorf("仅有提示信息，没有节点，例如“%s”", outcomes[0].Name)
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

// Same reports whether two specs give devices the same nodes: from the same
// address or script, or the same ones written by hand, processed alike. Names,
// IDs, download settings and how the nodes are written down do not count.
func (s Spec) Same(o Spec) bool {
	if s.Kind != o.Kind || s.Disabled != o.Disabled {
		return false
	}
	switch s.Kind {
	case Subscription:
		if s.URL != o.URL || !maps.EqualFunc(s.Header, o.Header, slices.Equal) {
			return false
		}
	case Script:
		if s.Script != o.Script || !maps.Equal(s.Env(), o.Env()) {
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

// Download is how the nodes come; ok is false for those written by hand. What a
// script gives is only worth something with nodes in it.
func (s Spec) Download() (req download.Request, ok bool) {
	req = download.Request{Kind: download.Nodes, URL: s.URL, Header: s.Header, Proxy: s.Proxy, Outside: s.Outside, ProxyOutside: s.ProxyOutside, Off: s.Disabled}
	if s.Kind == Script {
		req.Script, req.Env = s.Script, s.Env()
		req.Check = func(body []byte) error {
			_, err := s.Read(body)
			return err
		}
	}
	return req, s.Kind != Nodes
}

// Read finds the nodes in a download. It fails when there is none: with a
// download.ScriptError when that is up to a script, and otherwise with a
// download.Junk.
func (s Spec) Read(body []byte) (node.Result, error) {
	r, err := node.Parse(body)
	if err == nil && len(r.Nodes) > 0 {
		return r, nil
	}
	refused := r.Refused()
	if s.Kind == Script {
		text := "脚本未返回节点"
		switch {
		case err != nil && len(bytes.TrimSpace(body)) > 0:
			text = "脚本返回的内容无法识别"
		case len(refused) > 0:
			text = "脚本返回的节点均无法使用：" + refused[0].Reason
		case len(r.Skipped) > 0:
			text = "脚本返回的内容均不是节点"
		}
		return r, &download.ScriptError{Text: text}
	}
	if err == nil {
		err = errors.New("订阅中没有节点")
		if len(refused) > 0 {
			err = errors.New("订阅中没有可用的节点：" + refused[0].Reason)
		}
	}
	return r, &download.Junk{Err: err}
}

// Check fails for a download that has no node for the source. Services answer
// with a note instead of nodes when a subscription is over, or call the nodes
// something the filters do not know. The nodes a source has from before are
// better than none.
func (s Spec) Check(body []byte) error {
	r, err := s.Read(body)
	if err != nil {
		return err
	}
	_, err = s.Apply(r.Nodes)
	return err
}

// Renames tells the new names of nodes written by hand, by those they had: what is
// said of a node by its name goes on to be about it.
func (s Spec) Renames(was Spec) map[string]string {
	if s.Kind != Nodes || was.Kind != Nodes || s.Nodes == was.Nodes {
		return nil
	}
	before, now := was.named(), s.named()
	gone, added := without(before, now), without(now, before)
	out := map[string]string{}
	pair := func(fits func(old, n named) bool) {
		gone = slices.DeleteFunc(gone, func(old named) bool {
			i := slices.IndexFunc(added, func(n named) bool { return fits(old, n) })
			if i < 0 {
				return false
			}
			if added[i].name != old.name {
				out[old.name] = added[i].name
			}
			added = slices.Delete(added, i, i+1)
			return true
		})
	}
	pair(func(old, n named) bool { return old.rest == n.rest })
	pair(func(old, n named) bool { return old.name == n.name })
	if len(gone) == 1 && len(added) == 1 {
		// Someone changed more than the name.
		pair(func(_, _ named) bool { return true })
	}
	return out
}

// named is a node as its name and the rest of it.
type named struct{ name, rest string }

func (s Spec) named() []named {
	list, err := s.Local()
	if err != nil {
		return nil
	}
	out := make([]named, len(list.Nodes))
	for i, n := range list.Nodes {
		rest := maps.Clone(n)
		delete(rest, "name")
		text, _ := json.Marshal(rest)
		out[i] = named{node.Str(n["name"]), string(text)}
	}
	return out
}

// without is a list less what is in another one.
func without(list, of []named) []named {
	there := map[named]bool{}
	for _, n := range of {
		there[n] = true
	}
	return slices.DeleteFunc(slices.Clone(list), func(n named) bool { return there[n] })
}

// Local returns the nodes of a set written by hand.
func (s Spec) Local() (node.Result, error) { return node.ParseList(s.Nodes) }
