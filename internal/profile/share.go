package profile

import (
	"cmp"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/ruleset"
	"github.com/imbytecat/mio/internal/source"
	"github.com/imbytecat/mio/internal/yaml/page"
	"github.com/imbytecat/mio/internal/yaml/tree"
)

// A profile goes to someone else's Mio without what is its owner's alone:
// nodes, where subscriptions come from, passwords and keys, those in anchors
// included. Its groups, rules and settings go as they are, comments included,
// less the nodes they name, and the rule sets of the library as what they hold,
// which the other Mio puts into its own library.

// Shared is a profile as it can go to others.
type Shared struct {
	Text []byte
	// Summary says what is in it and what was taken out, Checks what its owner
	// should look at before it goes out: what may still be private, or does not
	// work without the nodes.
	Summary, Checks []string
}

// Share makes a profile fit for others. nodes are the names devices know the
// nodes of its sources by, or would. Of what it uses of the library, by the
// addresses of that, sources are the names and sets the rule sets.
func Share(text []byte, nodes []string, sources map[string]string, sets map[string]ruleset.Spec) (*Shared, error) {
	d, err := openDraft(text)
	if err != nil {
		return nil, err
	}
	d.Config = d.Named(sources, nil)
	if d.now, err = tree.Plain(d.now); err != nil {
		return nil, err
	}
	s := &sharer{draft: d, values: map[page.Place]*yaml.Node{}, gone: map[page.Place]bool{}}
	s.find(d.written)
	locked := !blank(d.at("secret"))

	own := s.dropNodes()
	slots := s.leaveSlots(sources)
	// What only these had in common goes with them.
	left := d.folded()
	d.now = tree.Without(d.now, func(key string) bool { return tree.Index(left, key) < 0 })
	s.dropSecrets()
	named := s.dropNames(own, nodes)
	written := s.writeSets(sets)
	s.review(locked)
	out, err := d.write()
	if err != nil {
		return nil, err
	}
	s.reviewLines(string(out))

	var summary []string
	if len(slots) > 0 {
		summary = append(summary, "节点来源只保留名称："+quotedFew(slots, "个"))
	}
	if written > 0 {
		summary = append(summary, fmt.Sprintf("包含 %d 个规则集", written))
	}
	if n := len(d.Proxies); n > 0 {
		summary = append(summary, fmt.Sprintf("已移除直接写在配置里的 %d 个节点", n))
	}
	if named > 0 {
		summary = append(summary, fmt.Sprintf("已从策略组等设置中移除 %d 个节点", named))
	}
	if len(s.removed) > 0 {
		summary = append(summary, "已移除 "+strings.Join(s.removed, "、"))
	}
	return &Shared{out, append(summary, "包含策略组、规则、DNS 设置和注释"), s.checks}, nil
}

// sharer is a draft on its way to others, with its aliases written out.
type sharer struct {
	*draft
	// values are those of the text by where they are.
	values map[page.Place]*yaml.Node
	// gone are the places of what stays with the owner, so that whatever says the
	// same through an anchor goes, too. False are those of the lists and mappings
	// in it: a setting that has the same goes on having it.
	gone map[page.Place]bool
	// found says that there is more in gone than before.
	found bool

	removed, checks []string
}

// find goes through the values of the text.
func (s *sharer) find(n *yaml.Node) {
	s.values[page.PlaceOf(n, false)] = n
	for i, child := range n.Content {
		if n.Kind != yaml.MappingNode || i%2 == 1 {
			s.find(child)
		}
	}
}

// inText is what the text has for a value, nil for a new one.
func (s *sharer) inText(n *yaml.Node) *yaml.Node { return s.values[page.PlaceOf(n, false)] }

// home is where a value is written: what an alias stands for is so elsewhere.
func (s *sharer) home(n *yaml.Node) page.Place {
	return page.PlaceOf(cmp.Or(tree.Follow(s.inText(n)), n), false)
}

// lose has something in the text stay with its owner, and what it is made of, as
// that says the same. Texts count when they are private themselves, unlike a
// cipher that nodes have in common.
func (s *sharer) lose(n *yaml.Node, private bool) {
	if n == nil {
		return
	}
	inside := n.Kind != yaml.AliasNode
	if n = tree.Follow(n); private || inside && n.Kind != yaml.ScalarNode {
		at := page.PlaceOf(n, false)
		if was, ok := s.gone[at]; ok && (was || !private) {
			return
		}
		s.gone[at], s.found = private, true
	}
	if n.Kind == yaml.SequenceNode {
		for _, item := range n.Content {
			s.lose(item, private)
		}
	}
	for key, value := range tree.Pairs(n) {
		if tree.IsMerge(key) {
			for _, from := range tree.Merged(value) {
				s.lose(from, false)
			}
			continue
		}
		name := plainKey(key.Value)
		s.lose(value, name == "server" || isCredentialKey(name))
	}
}

// layers are a mapping of the text and those it merges, itself first.
func layers(n *yaml.Node) []*yaml.Node {
	n = tree.Follow(n)
	out := []*yaml.Node{n}
	for key, value := range tree.Pairs(n) {
		if tree.IsMerge(key) {
			for _, from := range tree.Merged(value) {
				out = append(out, layers(from)...)
			}
		}
	}
	return out
}

// loseOrigin has where the nodes of a provider come from stay with its owner.
func (s *sharer) loseOrigin(provider *yaml.Node) {
	for _, m := range layers(s.inText(provider)) {
		if m.Kind != yaml.MappingNode {
			s.lose(m, true)
		}
		for key, value := range tree.Pairs(m) {
			if name := plainKey(key.Value); name == "header" || name == "payload" || name == "url" && textOf(tree.Follow(value)) != source.Slot {
				s.lose(value, true)
			}
		}
	}
}

// remove says that something was taken out, once.
func (s *sharer) remove(what string) { s.removed = withNew(s.removed, what) }

// check asks for a look at something, once.
func (s *sharer) check(what string) { s.checks = withNew(s.checks, what) }

func withNew(list []string, item string) []string {
	if slices.Contains(list, item) {
		return list
	}
	return append(list, item)
}

// sift changes the values of the draft, see sifted.
func (s *sharer) sift(change func(n *yaml.Node, path []string) *yaml.Node) {
	s.now = cmp.Or(sifted(s.now, nil, func(n *yaml.Node, path []string) *yaml.Node {
		if len(path) == 0 {
			return n
		}
		return change(n, path)
	}), tree.NewMapping())
}

// sifted is a tree with what change makes of every value in it, nil for nothing.
// What that leaves empty goes as well. The path of a value has the keys down to
// it: the items of a list are where that is.
func sifted(n *yaml.Node, path []string, change func(n *yaml.Node, path []string) *yaml.Node) *yaml.Node {
	if n = change(n, path); n == nil || len(n.Content) == 0 {
		return n
	}
	content := make([]*yaml.Node, 0, len(n.Content))
	if n.Kind == yaml.MappingNode {
		for key, value := range tree.Pairs(n) {
			if value = sifted(value, append(path, key.Value), change); value != nil {
				content = append(content, key, value)
			}
		}
	} else {
		for _, item := range n.Content {
			if item = sifted(item, path, change); item != nil {
				content = append(content, item)
			}
		}
	}
	switch {
	case len(content) == 0:
		return nil
	case slices.Equal(content, n.Content):
		return n
	}
	out := *n
	out.Content = content
	return &out
}

// retold is a text in the place of another, with its comments.
func retold(n *yaml.Node, text string) *yaml.Node {
	said := reworded(n, text)
	if said == n {
		return n
	}
	out := *n
	out.Tag, out.Style, out.Value = said.Tag, said.Style, said.Value
	return &out
}

// dropNodes takes out the nodes written into the profile, and gives their names.
func (s *sharer) dropNodes() map[string]bool {
	names := map[string]bool{}
	for _, p := range s.Proxies {
		names[p.Name] = true
	}
	s.sift(func(n *yaml.Node, path []string) *yaml.Node {
		if path[0] != "proxies" {
			return n
		}
		s.lose(s.inText(n), true)
		return nil
	})
	return names
}

// leaveSlots leaves of every provider its name, which the library may have, and
// how the profile uses it. It gives the names.
func (s *sharer) leaveSlots(sources map[string]string) []string {
	var names []string
	// made are the mappings that providers are made of, by where they are: true
	// for the providers themselves, false for what these merge.
	made := map[page.Place]bool{}
	s.sift(func(n *yaml.Node, path []string) *yaml.Node {
		switch {
		case path[0] != "proxy-providers" || len(path) > 1 || tree.IsNull(n):
			return n
		case n.Kind != yaml.MappingNode:
			// Whatever that is, it has no names.
			s.lose(s.inText(n), true)
			return nil
		}
		for key, value := range tree.Pairs(n) {
			names = append(names, s.nameOf(path[0], key.Value))
			s.loseOrigin(value)
			for i, m := range layers(s.inText(value)) {
				at := page.PlaceOf(m, false)
				made[at] = made[at] || i == 0
			}
		}
		return n
	})
	s.sift(func(n *yaml.Node, path []string) *yaml.Node {
		whole, ok := made[s.home(n)]
		switch {
		case !ok:
			return n
		case path[0] == "proxy-providers" && len(path) == 2:
			n = slot(n, whole)
			if p := s.ProxyProvider(path[1]); p != nil && sources[p.URL] != "" && sources[p.URL] != p.Key {
				n = withName(n, sources[p.URL])
			}
		case !known(path[0]):
			n = slot(n, whole)
		}
		return n
	})
	return names
}

// nameOf is what people call a provider, which a section has under a key.
func (s *sharer) nameOf(section, key string) string {
	if p := s.ProxyProvider(key); p != nil && section == "proxy-providers" {
		return p.Name
	}
	if p := s.RuleProvider(key); p != nil && section == "rule-providers" {
		return p.Name
	}
	return key
}

// origin are the settings of a provider that say where its nodes come from,
// besides its address.
var origin = []string{"path", "interval", "header", "proxy", "size-limit", "format", "payload"}

// slot is a provider without where its nodes come from, or what providers merge.
func slot(n *yaml.Node, whole bool) *yaml.Node {
	if whole && n.Kind != yaml.MappingNode {
		return reference(n, source.Slot)
	}
	out := *n
	out.Content = nil
	for key, value := range tree.Pairs(n) {
		switch name := plainKey(key.Value); {
		case slices.Contains(origin, name):
			continue
		case name == "type":
			value = retold(value, "http")
		case name == "url" && textOf(value) != source.Slot:
			// What is written about it is about the address there was.
			key, value = tree.Text("url"), tree.Text(source.Slot)
		}
		out.Content = append(out.Content, key, value)
	}
	if whole && tree.Index(&out, "type") < 0 {
		out.Content = slices.Insert(out.Content, 0, tree.Text("type"), tree.Text("http"))
	}
	if whole && tree.Index(&out, "url") < 0 {
		out.Content = slices.Insert(out.Content, tree.Index(&out, "type")+2, tree.Text("url"), tree.Text(source.Slot))
	}
	if slices.Equal(out.Content, n.Content) {
		return n
	}
	return &out
}

// secrets are the settings that are their owner's alone, and what they hold.
var secrets = map[string]string{
	"secret":         "外部控制器的密钥",
	"authentication": "代理的用户名和密码",
	"tls":            "证书和私钥",
	"listeners":      "入站配置及密码",
	"ss-config":      "入站密码",
	"vmess-config":   "入站密码",
	"tuic-server":    "入站密码",
}

var (
	// chosenKeys are the mappings whose keys can be anything.
	chosenKeys = regexp.MustCompile(`^(hosts|(proxy-server-)?nameserver-policy|sub-rules|(proxy|rule)-providers)$`)
	// chosenValue is a setting with a name for a value.
	chosenValue = regexp.MustCompile(`^(name|use|proxies|dialer-proxy|proxy|default-selected|empty-fallback)$`)
	// plainHeader is a request header that says nothing about who sends it.
	plainHeader = regexp.MustCompile(`^(user-agent|accept(-.+)?|host|referer)$`)
)

// dropSecrets takes out what is private for certain, wherever it is and whatever
// the block around it is called.
func (s *sharer) dropSecrets() {
	// Anchors come before what is made of them, so finding more takes another look.
	for s.found = true; s.found; {
		s.found = false
		s.sift(s.withoutSecret)
	}
}

func (s *sharer) withoutSecret(n *yaml.Node, path []string) *yaml.Node {
	where, name, parent := path[0], "", ""
	if key := path[len(path)-1]; len(path) > 1 {
		where, parent = where+" 中的 "+key, plainKey(path[len(path)-2])
	}
	if !chosenKeys.MatchString(parent) {
		name = plainKey(path[len(path)-1])
	}
	lost := func(why string) *yaml.Node {
		s.lose(s.inText(n), true)
		s.remove(where + why)
		return nil
	}
	holds, foreign := secrets[name], !known(path[0])
	private, gone := s.gone[s.home(n)]
	switch {
	case holds != "" && len(path) == 1:
		if blank(n) {
			return nil
		}
		return lost("（" + holds + "）")
	case isCredential(name, n):
		return lost("")
	case foreign && isNode(n):
		return lost("（节点）")
	case foreign && isSubscription(n):
		s.loseOrigin(n)
		return lost("（订阅地址）")
	case gone && (private || foreign):
		return lost("")
	case n.Kind != yaml.ScalarNode:
		return n
	}
	text := textOf(n)
	if without := withoutLogin(text); without != text {
		s.remove(where + "（账号和密码）")
		return retold(n, without)
	}
	inHeader := parent == "header" || parent == "headers"
	if inHeader && !plainHeader.MatchString(name) || !inHeader && !chosenValue.MatchString(name) && looksRandom(text) {
		s.check(where + " 可能是令牌或密钥")
	}
	return n
}

// blank reports whether a setting has nothing in it.
func blank(n *yaml.Node) bool { return n == nil || len(n.Content) == 0 && textOf(n) == "" }

// naming is a text that names an outbound: a group has it as a member, or
// something goes through it.
type naming struct {
	text *yaml.Node
	name string
	// rest is the text without the name, "" for nothing.
	rest string
	// what says what goes through it, and is "" for a member.
	what string
}

// eachNaming goes through all that names an outbound but the rules.
func (s *sharer) eachNaming(fn func(naming)) {
	for key, value := range tree.Pairs(s.now) {
		switch key.Value {
		case "proxy-groups":
			for _, g := range tree.Items(value) {
				for _, key := range []string{"proxies", "default-selected", "empty-fallback"} {
					for _, item := range tree.Items(tree.Lookup(g, key)) {
						fn(naming{text: item, name: textOf(item)})
					}
				}
			}
		case "proxy-providers", "rule-providers":
			for k, p := range tree.Pairs(value) {
				way := func(n *yaml.Node, what string) {
					fn(naming{text: n, name: textOf(n), what: fmt.Sprintf("“%s”的%s“%s”", s.nameOf(key.Value, k.Value), what, textOf(n))})
				}
				way(tree.Lookup(p, "dialer-proxy"), "前置代理")
				way(tree.Lookup(tree.Lookup(p, "override"), "dialer-proxy"), "前置代理")
				way(tree.Lookup(p, "proxy"), "下载出口")
			}
		default:
			eachText(settings[key.Value], value, []any{key.Value}, func(path []any, n *yaml.Node, is *syntax) {
				if is.outbound == nil {
					return
				}
				to := naming{text: n, name: is.outbound(n.Value), rest: strings.Join(is.without(n.Value), "")}
				server, _ := parseDNSServer(n.Value)
				i, listed := path[1].(int)
				switch {
				case path[0] == "dns" && server.ofNode():
					to.what = fmt.Sprintf("节点“%s”所在网络的 DNS“%s”", to.name, n.Value)
				case path[0] == "dns":
					to.rest, to.what = withoutWay(n.Value), fmt.Sprintf("DNS“%s”的出口“%s”", n.Value, to.name)
				case listed:
					to.what = fmt.Sprintf("%s 第 %d 项的出口“%s”", key.Value, i+1, to.name)
				default:
					to.what = fmt.Sprintf("%s 的前置代理“%s”", key.Value, to.name)
				}
				fn(to)
			})
		}
	}
}

// withoutWay is a DNS server less the outbound it is reached through.
func withoutWay(server string) string {
	address, more, _ := strings.Cut(server, "#")
	params := slices.DeleteFunc(strings.Split(more, "&"), func(part string) bool { return !strings.Contains(part, "=") })
	if len(params) == 0 {
		return address
	}
	return address + "#" + strings.Join(params, "&")
}

// dropNames takes the names of nodes out of all that chooses from them or goes
// through them. It tells how many nodes of sources there were.
func (s *sharer) dropNames(own map[string]bool, nodes []string) int {
	gone, named := map[string]bool{}, map[string]bool{}
	for name := range own {
		gone[name] = true
	}
	for _, name := range nodes {
		gone[name] = true
	}
	// left is what is left of the texts that name one. For what entries share,
	// homes has the same by where it is written.
	left, homes := map[*yaml.Node]string{}, map[page.Place]string{}
	var ways []string
	s.eachNaming(func(n naming) {
		if !gone[n.name] {
			return
		}
		if left[n.text] = n.rest; n.text.Line > 0 {
			homes[s.home(n.text)] = n.rest
		}
		if !own[n.name] {
			named[n.name] = true
		}
		if n.what != "" {
			ways = withNew(ways, n.what+"不会分享")
		}
	})
	// Groups first: what is left of them matters most.
	for _, g := range tree.Items(s.at("proxy-groups")) {
		on := func(key string) bool { return isOn(tree.Lookup(g, key)) }
		members := tree.Items(tree.Lookup(g, "proxies"))
		if len(members) > 0 && len(tree.Items(tree.Lookup(g, "use"))) == 0 && !on("include-all") && !on(allProxies) && !on(allProviders) &&
			!slices.ContainsFunc(members, func(n *yaml.Node) bool { return !gone[textOf(n)] }) {
			s.check("策略组“" + textOf(tree.Lookup(g, "name")) + "”分享后没有成员")
		}
	}
	for _, way := range ways {
		s.check(way)
	}
	// Rules stay, for others to choose where these connections go.
	rules, seen, order := map[string][]string{}, map[string]bool{}, []string(nil)
	s.eachRule(func(r Rule) {
		if gone[r.Outbound] && !seen[r.Raw] {
			seen[r.Raw] = true
			rules[r.Outbound], order = append(rules[r.Outbound], r.Raw), withNew(order, r.Outbound)
		}
	})
	for _, name := range order {
		s.check("规则使用的节点“" + name + "”不会分享：" + quotedFew(rules[name], "条"))
	}
	s.sift(func(n *yaml.Node, path []string) *yaml.Node {
		rest, ok := left[n]
		if !ok && !known(path[0]) && n.Kind == yaml.ScalarNode {
			rest, ok = homes[s.home(n)]
		}
		switch {
		case !ok:
			return n
		case rest == "":
			return nil
		}
		return retold(n, rest)
	})
	return len(named)
}

// lookFor is what to look for in what goes out as it was written.
const lookFor = "请确认没有内网或私人服务器的地址"

// writeSets writes the sets of the rule library out: where a list is, or the
// rules written by hand, with the name and the note that the library has. It
// tells how many there were.
func (s *sharer) writeSets(sets map[string]ruleset.Spec) (count int) {
	var manual []string
	s.sift(func(n *yaml.Node, path []string) *yaml.Node {
		if path[0] != "rule-providers" || len(path) != 2 || textOf(tree.Lookup(n, "type")) != "http" {
			return n
		}
		url := textOf(tree.Lookup(n, "url"))
		if _, ok := ruleset.IDOf(url); !ok {
			return n
		}
		set, ok := sets[url]
		if !ok {
			s.check("规则集“" + path[1] + "”不存在，对方需要自己添加")
			return n
		}
		count++
		out := tree.NewMapping()
		out.LineComment = n.LineComment
		if set.Name != path[1] {
			tree.Set(out, "name", tree.Text(set.Name))
		}
		if set.Note != "" {
			tree.Set(out, "note", tree.Text(set.Note))
		}
		if set.Kind == ruleset.Manual {
			manual = append(manual, set.Name)
			tree.Set(out, "type", tree.Text("inline"))
			tree.Set(out, "payload", tree.Texts(set.Lines()))
			return out
		}
		if url = withoutLogin(set.URL); url != set.URL {
			s.remove("规则集“" + set.Name + "”的地址（账号和密码）")
		}
		out.Style = yaml.FlowStyle
		tree.Set(out, "type", tree.Text("http"))
		tree.Set(out, "url", tree.Text(url))
		if set.Interval > 0 {
			tree.Set(out, "interval", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(set.Interval)})
		}
		return out
	})
	if len(manual) > 0 {
		s.check("自定义规则集的内容会全部分享，" + lookFor + "：" + quotedFew(manual, "个"))
	}
	return count
}

// review finds what is worth a look: a control interface that is open now, DNS
// servers of the owner's, and hosts.
func (s *sharer) review(locked bool) {
	if at := textOf(s.at("external-controller")); locked && at != "" {
		host := at
		if i := strings.LastIndex(at, ":"); i >= 0 {
			host = strings.Trim(at[:i], "[]")
		}
		if !isLoopback(host) {
			s.check("外部控制器 " + at + " 对外开放，密钥已移除，对方需要重新设置")
		}
	}
	eachText(settings["dns"], s.at("dns"), nil, func(_ []any, n *yaml.Node, _ *syntax) {
		if why := aboutServer(n.Value); why != "" {
			s.check("DNS“" + n.Value + "”" + why)
		}
	})
	// Templates point localhost at this device, anything else is the owner's.
	var hosts []string
	for key, value := range tree.Pairs(s.at("hosts")) {
		if to := tree.Items(value); len(to) == 0 || slices.ContainsFunc(to, func(n *yaml.Node) bool { return !isLoopback(textOf(n)) }) {
			hosts = append(hosts, key.Value)
		}
	}
	if len(hosts) > 0 {
		s.check("Hosts 中有 " + firstFew(hosts, "个域名") + "，" + lookFor)
	}
}

// isLoopback reports whether an address is that of a device for itself.
func isLoopback(host string) bool {
	ip, _ := netip.ParseAddr(host)
	return host == "localhost" || ip.IsLoopback()
}

// reviewLines finds links and comments that may still tell. Lines with the same
// trouble share a check.
func (s *sharer) reviewLines(text string) {
	lines, order, number := map[string][]string{}, []string(nil), ""
	add := func(why string) {
		if at := lines[why]; why != "" && (len(at) == 0 || at[len(at)-1] != number) {
			lines[why], order = append(at, number), withNew(order, why)
		}
	}
	i := 0
	for line := range strings.Lines(text) {
		i++
		number = strconv.Itoa(i)
		for _, link := range link.FindAllString(line, -1) {
			add(aboutLink(link))
		}
		if notesSecret(line) {
			add("的注释中可能有密码或密钥")
		}
	}
	for _, why := range order {
		s.check("第 " + strings.Join(lines[why], "、") + " 行" + why)
	}
}

// few is how many things are named where there may be many.
const few = 3

// firstFew are the first of some things, and how many they are: A、B、C 等 12 处.
func firstFew(things []string, unit string) string {
	if len(things) <= few {
		return strings.Join(things, "、")
	}
	return fmt.Sprintf("%s 等 %d %s", strings.Join(things[:few], "、"), len(things), unit)
}

// quotedFew is the same in quotes: “A”“B”“C”等 12 个.
func quotedFew(names []string, unit string) string {
	out := "“" + strings.Join(names[:min(len(names), few)], "”“") + "”"
	if len(names) > few {
		out += fmt.Sprintf("等 %d %s", len(names), unit)
	}
	return out
}
