package profile

import (
	"cmp"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/node"
)

// Settings are the common part of a config besides nodes, groups and rules:
// what the user wants, in terms no client owns. The keys are Clash's, which
// anyone who has written such a config knows.
//
// They are also the line between what is common and what is one client's
// own. A key belongs here when it says what should happen, whichever client
// does it; how a client goes about it goes into that client's section, see
// Sections. The common part holds nothing else.
//
// The tags say what a value may be: oneOf lists the words there are, is
// names the syntax of a text and keys that of the names in a mapping, see
// syntaxes, and max is the largest number.
type Settings struct {
	Mode          string `yaml:"mode" oneOf:"rule global direct"`
	LogLevel      string `yaml:"log-level" oneOf:"debug info warning error silent"`
	IPv6          *bool  `yaml:"ipv6"`
	InterfaceName string `yaml:"interface-name"`
	RoutingMark   int    `yaml:"routing-mark"`

	MixedPort      int      `yaml:"mixed-port" max:"65535"`
	Port           int      `yaml:"port" max:"65535"`
	SocksPort      int      `yaml:"socks-port" max:"65535"`
	RedirPort      int      `yaml:"redir-port" max:"65535"`
	TProxyPort     int      `yaml:"tproxy-port" max:"65535"`
	AllowLAN       bool     `yaml:"allow-lan"`
	BindAddress    string   `yaml:"bind-address" is:"bind"`
	Authentication []string `yaml:"authentication" is:"user"`

	Controller string `yaml:"external-controller" is:"listen"`
	Secret     string `yaml:"secret"`
	UI         string `yaml:"external-ui"`
	UIURL      string `yaml:"external-ui-url" is:"url"`
	CORS       CORS   `yaml:"external-controller-cors"`

	Cache Cache `yaml:"profile"`
	// Hosts has the closest names first, as the first match wins.
	Hosts   []Entry `yaml:"hosts" keys:"domain" is:"host"`
	Tun     Tun     `yaml:"tun"`
	Sniffer Sniffer `yaml:"sniffer"`
	DNS     DNS     `yaml:"dns"`
	// Geo is where the Geo databases come from. Read it with Config.GeoURL,
	// which knows the defaults.
	Geo Geo `yaml:"geox-url"`
}

// Geo says where to download the Geo databases.
type Geo struct {
	GeoIP   string `yaml:"geoip" is:"url"`
	GeoSite string `yaml:"geosite" is:"url"`
	MMDB    string `yaml:"mmdb" is:"url"`
	ASN     string `yaml:"asn" is:"url"`
}

// CORS says which web pages may use the controller.
type CORS struct {
	Origins        []string `yaml:"allow-origins" is:"origin"`
	PrivateNetwork *bool    `yaml:"allow-private-network"`
}

// Cache is what a device keeps across restarts.
type Cache struct {
	Selected *bool `yaml:"store-selected"`
	FakeIP   bool  `yaml:"store-fake-ip"`
}

// Tun is the virtual network card that takes over a device's traffic.
type Tun struct {
	// Enable is nil when the config does not say.
	Enable              *bool    `yaml:"enable"`
	Stack               string   `yaml:"stack" oneOf:"system gvisor mixed"`
	Device              string   `yaml:"device"`
	MTU                 int      `yaml:"mtu" max:"65535"`
	AutoRoute           *bool    `yaml:"auto-route"`
	AutoRedirect        bool     `yaml:"auto-redirect"`
	AutoDetectInterface *bool    `yaml:"auto-detect-interface"`
	StrictRoute         bool     `yaml:"strict-route"`
	DNSHijack           []string `yaml:"dns-hijack" is:"hijack"`
	Inet4Address        []string `yaml:"inet4-address" is:"tun4"`
	Inet6Address        []string `yaml:"inet6-address" is:"tun6"`
	RouteAddress        []string `yaml:"route-address" is:"prefix"`
	RouteExclude        []string `yaml:"route-exclude-address" is:"prefix"`
	IncludeInterface    []string `yaml:"include-interface"`
	ExcludeInterface    []string `yaml:"exclude-interface"`
	IncludeUID          []int    `yaml:"include-uid" max:"4294967294"`
	ExcludeUID          []int    `yaml:"exclude-uid" max:"4294967294"`
	IncludeAndroidUser  []int    `yaml:"include-android-user"`
	IncludePackage      []string `yaml:"include-package"`
	ExcludePackage      []string `yaml:"exclude-package"`
}

// Sniffer reads domain names out of connections that only have an address.
type Sniffer struct {
	Enable bool `yaml:"enable"`
	// Sniff names the protocols: HTTP, TLS and QUIC.
	Sniff []Entry `yaml:"sniff" keys:"sniffer"`
}

// DNS says who resolves which names. Servers are written as in Clash:
// "223.5.5.5", "tls://…", "https://…", "system", with "#出口" for the
// outbound to reach them through; see ParseDNSServer.
type DNS struct {
	Enable bool   `yaml:"enable"`
	Listen string `yaml:"listen" is:"listen"`
	IPv6   bool   `yaml:"ipv6"`

	EnhancedMode string `yaml:"enhanced-mode" oneOf:"fake-ip redir-host normal"`
	FakeIPRange  string `yaml:"fake-ip-range" is:"pool4"`
	FakeIPRange6 string `yaml:"fake-ip-range6" is:"pool6"`
	// FakeIPFilter has names, or rules when the mode says so.
	FakeIPFilter     []string `yaml:"fake-ip-filter" is:"filter"`
	FakeIPFilterMode string   `yaml:"fake-ip-filter-mode" oneOf:"blacklist whitelist rule"`

	UseHosts       *bool `yaml:"use-hosts"`
	UseSystemHosts *bool `yaml:"use-system-hosts"`
	PreferH3       bool  `yaml:"prefer-h3"`
	RespectRules   bool  `yaml:"respect-rules"`

	Default     []string       `yaml:"default-nameserver" is:"bootstrap"`
	Nameserver  []string       `yaml:"nameserver" is:"server"`
	Policy      []Entry        `yaml:"nameserver-policy" keys:"names" is:"server"`
	ProxyServer []string       `yaml:"proxy-server-nameserver" is:"server"`
	Direct      []string       `yaml:"direct-nameserver" is:"server"`
	Fallback    []string       `yaml:"fallback" is:"server"`
	Filter      FallbackFilter `yaml:"fallback-filter"`
}

// FallbackFilter says which answers are not to be trusted.
type FallbackFilter struct {
	GeoIP     *bool    `yaml:"geoip"`
	GeoIPCode string   `yaml:"geoip-code"`
	IPCIDR    []string `yaml:"ipcidr" is:"prefix"`
	Domain    []string `yaml:"domain" is:"domain"`
	GeoSite   []string `yaml:"geosite"`
}

// GroupOptions are the common settings of a group besides its members.
type GroupOptions struct {
	// Selected is the member of a select group that is used until another
	// one is chosen; the first when it is not a member.
	Selected  string `yaml:"default-selected"`
	URL       string `yaml:"url" is:"url"`
	Interval  int    `yaml:"interval"`
	Tolerance int    `yaml:"tolerance" max:"65535"`
	Strategy  string `yaml:"strategy" oneOf:"consistent-hashing round-robin sticky-sessions"`
}

// Entry is one entry of a mapping whose order matters.
type Entry struct {
	Key string
	// Values are the entry's value, or the items of a list. A value that is
	// a mapping has none.
	Values []string
}

// readSettings reads the common settings of a config. Where a target could
// not do without a value, it gets Mihomo's default.
func readSettings(root *yaml.Node) Settings {
	var s Settings
	readInto(root, &s)
	s.DNS.FakeIPRange = cmp.Or(s.DNS.FakeIPRange, "198.18.0.1/16")
	s.DNS.Filter.GeoIPCode = cmp.Or(s.DNS.Filter.GeoIPCode, "CN")
	slices.SortStableFunc(s.Hosts, func(a, b Entry) int {
		return closeness(domainRule(b.Key)) - closeness(domainRule(a.Key))
	})
	return s
}

// On reads a switch that has a default.
func On(v *bool, def bool) bool {
	if v == nil {
		return def
	}
	return *v
}

// readInto fills a struct from a mapping by its yaml tags. It is as loose
// as Mihomo: numbers may be quoted, a single value stands for a list of
// one, and values of another kind count as unset.
func readInto(m *yaml.Node, out any) {
	v := reflect.ValueOf(out).Elem()
	t := v.Type()
	for i := range t.NumField() {
		if n := lookup(m, t.Field(i).Tag.Get("yaml")); n != nil {
			readValue(n, v.Field(i))
		}
	}
}

func readValue(n *yaml.Node, v reflect.Value) {
	switch v.Kind() {
	case reflect.String:
		v.SetString(textOf(n))
	case reflect.Int:
		v.SetInt(int64(numberOf(n)))
	case reflect.Bool:
		v.SetBool(isOn(n))
	case reflect.Pointer:
		if !isNull(n) && n.Kind == yaml.ScalarNode {
			v.Set(reflect.ValueOf(new(isOn(n))))
		}
	case reflect.Struct:
		if n.Kind == yaml.MappingNode {
			readInto(n, v.Addr().Interface())
		}
	case reflect.Slice:
		switch out := v.Addr().Interface().(type) {
		case *[]string:
			*out = texts(n)
		case *[]int:
			for _, s := range texts(n) {
				*out = append(*out, node.Int(s))
			}
		case *[]Entry:
			for key, value := range pairs(n) {
				*out = append(*out, Entry{Key: key.Value, Values: texts(value)})
			}
		}
	}
}

// texts reads a list of values, or a single one. A list without any is not
// nil: it says that there are none, instead of saying nothing.
func texts(n *yaml.Node) []string {
	switch {
	case isNull(n):
		return nil
	case n.Kind == yaml.ScalarNode:
		return []string{n.Value}
	case n.Kind != yaml.SequenceNode:
		return nil
	}
	out := []string{}
	for _, item := range n.Content {
		if item.Kind == yaml.ScalarNode {
			out = append(out, item.Value)
		}
	}
	return out
}

// setting says what a common setting holds.
type setting struct {
	// typ is what the value is read as; nil when others look at it.
	typ reflect.Type
	// is is how its texts are written; nil for any text.
	is *syntax
	// max is the largest number.
	max int
	// keys are the settings inside; nil for a plain value.
	keys map[string]*setting
	// named is set for mappings whose keys are names, such as hosts, and
	// names is how these are written. The entries hold texts, or nothing
	// when is does not say of what kind, so a mapping in there is one
	// client's own.
	named bool
	names *syntax
	// entry is set for what is under such a name.
	entry bool
}

func (s *setting) at(key string) *setting {
	if s.named {
		return &setting{entry: true, is: s.is, keys: map[string]*setting{}}
	}
	return s.keys[key]
}

// settingsOf are the settings a struct reads.
func settingsOf(t reflect.Type) map[string]*setting {
	out := map[string]*setting{}
	known := func(name string) *syntax {
		if name != "" && syntaxes[name] == nil {
			panic("no syntax " + name)
		}
		return syntaxes[name]
	}
	for f := range t.Fields() {
		in := &setting{typ: f.Type, is: known(f.Tag.Get("is")), names: known(f.Tag.Get("keys")), max: math.MaxUint32}
		switch {
		case f.Type.Kind() == reflect.Struct:
			in.keys = settingsOf(f.Type)
		case f.Type == reflect.TypeFor[[]Entry]():
			in.keys, in.named = map[string]*setting{}, true
		}
		if words := f.Tag.Get("oneOf"); words != "" {
			in.is = oneOf(strings.ToLower, strings.Fields(words)...)
		}
		if most := f.Tag.Get("max"); most != "" {
			in.max, _ = strconv.Atoi(most)
		}
		out[f.Tag.Get("yaml")] = in
	}
	return out
}

// EntryKeys hold the nodes, groups and rules of a config.
var EntryKeys = []string{"proxies", "proxy-providers", "proxy-groups", "rule-providers", "rules", "sub-rules"}

// What a config may hold at the top and in its groups. Entries and sections
// are looked at elsewhere.
var (
	configSettings = with(settingsOf(reflect.TypeFor[Settings]()), EntryKeys, Sections)
	groupSettings  = with(settingsOf(reflect.TypeFor[GroupOptions]()), []string{"name", "type"}, drawKeys, Sections)
)

func with(settings map[string]*setting, others ...[]string) *setting {
	for _, key := range slices.Concat(others...) {
		settings[key] = &setting{}
	}
	return &setting{keys: settings}
}

// of is the setting under a key of a mapping. What the fake-ip filter lists
// depends on its mode.
func (s *setting) of(m *yaml.Node, key string) *setting {
	in := s.at(key)
	if in == nil || in.is != syntaxes["filter"] {
		return in
	}
	if strings.EqualFold(textOf(lookup(m, "fake-ip-filter-mode")), "rule") {
		rules := *in
		rules.is = syntaxes["fake rule"]
		return &rules
	}
	return in
}

// eachSetting calls fn for the settings of a mapping and those inside them,
// with what each is as a common one: nil for a key that is none.
func eachSetting(m *yaml.Node, s *setting, path []any, fn func(path []any, key, value *yaml.Node, s *setting)) {
	for key, value := range pairs(m) {
		in, at := s.of(m, key.Value), append(slices.Clone(path), key.Value)
		fn(at, key, value, in)
		if in != nil && in.keys != nil {
			eachSetting(value, in, at, fn)
		}
	}
}

// tidy writes the settings of a mapping the one way all clients read them.
// An empty one says nothing and is left out.
func tidy(m *yaml.Node, s *setting) {
	var content []*yaml.Node
	seen := map[string]bool{}
	for key, value := range pairs(m) {
		in := s.of(m, key.Value)
		if in != nil && in.typ != nil && empty(value) {
			continue
		}
		if write(key, s.names); seen[key.Value] {
			continue
		}
		seen[key.Value] = true
		content = append(content, key, value)
		if in == nil {
			continue
		}
		if in.keys != nil && value.Kind == yaml.MappingNode {
			tidy(value, in)
			continue
		}
		for _, text := range items(value) {
			write(text, in.is)
		}
	}
	m.Content = content
}

// write puts a text into the words of its syntax, if it has one.
func write(n *yaml.Node, s *syntax) {
	if s == nil || n.Kind != yaml.ScalarNode {
		return
	}
	if text, ok := s.read(n.Value); ok {
		n.Value, n.Tag = text, "!!str"
	}
}

// empty reports whether a value says nothing.
func empty(n *yaml.Node) bool {
	return isNull(n) || n.Kind == yaml.ScalarNode && n.Value == ""
}

// setting finds a setting of the config; nil when it says nothing about it.
func (c *Config) setting(path ...string) *yaml.Node {
	n := c.root
	for _, key := range path {
		n = lookup(n, key)
	}
	return n
}
