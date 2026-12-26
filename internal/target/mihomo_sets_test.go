package target

import (
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/yaml/tree"
)

// splitAt has Mihomo's sets taken apart from a number of rules on.
func splitAt(t *testing.T, n int) {
	was := fewRules
	fewRules = n
	t.Cleanup(func() { fewRules = was })
}

// writtenSets lists the sets of a file, each as "name kind: entries".
func writtenSets(root *yaml.Node) []string {
	var out []string
	sets := tree.Lookup(root, "rule-providers")
	for i := 0; sets != nil && i < len(sets.Content); i += 2 {
		set, entries := sets.Content[i+1], []string{}
		if payload := tree.Lookup(set, "payload"); payload != nil {
			entries = texts(payload)
		}
		out = append(out, sets.Content[i].Value+" "+tree.Lookup(set, "behavior").Value+": "+strings.Join(entries, " "))
	}
	return out
}

func texts(list *yaml.Node) []string {
	var out []string
	for _, item := range tree.Items(list) {
		out = append(out, item.Value)
	}
	return out
}

// Sets become what suits their rules, and those that name them name what is
// there.
func TestMihomoSets(t *testing.T) {
	for _, c := range []struct {
		name, payload string
		split         bool
		sets          []string
		// rules are what the rules below become.
		rules string
	}{
		{"names", `[a.test, "+.b.test", ".c.test", "*.d.test", "DOMAIN-WILDCARD,*.e.test"]`, true,
			[]string{"x domain: a.test +.b.test .c.test *.d.test .e.test"},
			"RULE-SET,x,DIRECT RULE-SET,x,DIRECT,no-resolve AND,((RULE-SET,x),(DST-PORT,80)),DIRECT RULE-SET,x,DIRECT,src"},
		{"addresses", `[10.0.0.0/8, "IP-CIDR6,2001:db8::/32"]`, true,
			[]string{"x ipcidr: 10.0.0.0/8 2001:db8::/32"},
			"RULE-SET,x,DIRECT RULE-SET,x,DIRECT,no-resolve AND,((RULE-SET,x),(DST-PORT,80)),DIRECT RULE-SET,x,DIRECT,src"},
		// What each entry says is said by whoever uses the set.
		{"known addresses", `["IP-CIDR,10.0.0.0/8,no-resolve", "IP-CIDR,192.168.0.0/16,no-resolve"]`, true,
			[]string{"x ipcidr: 10.0.0.0/8 192.168.0.0/16"},
			"RULE-SET,x,DIRECT,no-resolve RULE-SET,x,DIRECT,no-resolve AND,((RULE-SET,x,no-resolve),(DST-PORT,80)),DIRECT RULE-SET,x,DIRECT,src"},
		{"others", `["DOMAIN-KEYWORD,k", "PROCESS-NAME,p"]`, true,
			[]string{"x classical: DOMAIN-KEYWORD,k PROCESS-NAME,p"},
			"RULE-SET,x,DIRECT RULE-SET,x,DIRECT,no-resolve AND,((RULE-SET,x),(DST-PORT,80)),DIRECT RULE-SET,x,DIRECT,src"},
		{"a few of all", `[a.test, 10.0.0.0/8, "DOMAIN-KEYWORD,k"]`, false,
			[]string{"x classical: DOMAIN,a.test IP-CIDR,10.0.0.0/8 DOMAIN-KEYWORD,k"},
			"RULE-SET,x,DIRECT RULE-SET,x,DIRECT,no-resolve AND,((RULE-SET,x),(DST-PORT,80)),DIRECT RULE-SET,x,DIRECT,src"},
		{"many of all", `[a.test, 10.0.0.0/8, "DOMAIN-KEYWORD,k"]`, true,
			[]string{"x domain: a.test", "x · 其他 classical: DOMAIN-KEYWORD,k", "x · IP ipcidr: 10.0.0.0/8"},
			`OR,((RULE-SET,x),(RULE-SET,x · 其他),(RULE-SET,x · IP)),DIRECT
			OR,((RULE-SET,x,no-resolve),(RULE-SET,x · 其他,no-resolve),(RULE-SET,x · IP,no-resolve)),DIRECT
			AND,((OR,((RULE-SET,x),(RULE-SET,x · 其他),(RULE-SET,x · IP))),(DST-PORT,80)),DIRECT
			OR,((RULE-SET,x,src),(RULE-SET,x · 其他,src),(RULE-SET,x · IP,src)),DIRECT`},
		// The first part has the name of the set.
		{"many without names", `[10.0.0.0/8, "DOMAIN-KEYWORD,k"]`, true,
			[]string{"x classical: DOMAIN-KEYWORD,k", "x · IP ipcidr: 10.0.0.0/8"},
			`OR,((RULE-SET,x),(RULE-SET,x · IP)),DIRECT
			OR,((RULE-SET,x,no-resolve),(RULE-SET,x · IP,no-resolve)),DIRECT
			AND,((OR,((RULE-SET,x),(RULE-SET,x · IP))),(DST-PORT,80)),DIRECT
			OR,((RULE-SET,x,src),(RULE-SET,x · IP,src)),DIRECT`},
		// Some addresses are looked up and some are not: they stay apart.
		{"many addresses of both kinds", `[10.0.0.0/8, "IP-CIDR,192.168.0.0/16,no-resolve"]`, true,
			[]string{"x classical: IP-CIDR,192.168.0.0/16,no-resolve", "x · IP ipcidr: 10.0.0.0/8"},
			`OR,((RULE-SET,x),(RULE-SET,x · IP)),DIRECT
			OR,((RULE-SET,x,no-resolve),(RULE-SET,x · IP,no-resolve)),DIRECT
			AND,((OR,((RULE-SET,x),(RULE-SET,x · IP))),(DST-PORT,80)),DIRECT
			OR,((RULE-SET,x,src),(RULE-SET,x · IP,src)),DIRECT`},
		{"many with known addresses", `[a.test, "IP-CIDR,10.0.0.0/8,no-resolve"]`, true,
			[]string{"x domain: a.test", "x · IP ipcidr: 10.0.0.0/8"},
			`OR,((RULE-SET,x),(RULE-SET,x · IP,no-resolve)),DIRECT
			OR,((RULE-SET,x,no-resolve),(RULE-SET,x · IP,no-resolve)),DIRECT
			AND,((OR,((RULE-SET,x),(RULE-SET,x · IP,no-resolve))),(DST-PORT,80)),DIRECT
			OR,((RULE-SET,x,src),(RULE-SET,x · IP,src)),DIRECT`},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.split {
				splitAt(t, 1)
			}
			out, notes := render(t, Mihomo, completed(`
rule-providers: {x: {type: inline, payload: `+c.payload+`}}
rules: ["RULE-SET,x,DIRECT", "RULE-SET,x,DIRECT,no-resolve", "AND,((RULE-SET,x),(DST-PORT,80)),DIRECT", "RULE-SET,x,DIRECT,src"]
`))
			root := parsed(t, out)
			if got := writtenSets(root); !slices.Equal(got, c.sets) {
				t.Errorf("sets:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(c.sets, "\n"))
			}
			got := strings.Join(texts(tree.Lookup(root, "rules")), " ")
			if want := strings.Join(strings.Fields(c.rules), " "); got != want {
				t.Errorf("rules:\n%s\nwant\n%s", got, want)
			}
			if len(notes) > 0 {
				t.Errorf("notes: %s", listed(notes))
			}
		})
	}
}

// setUses has every setting of Mihomo that refers to rule sets.
const setUses = `
dns:
  enable: true
  nameserver: [223.5.5.5]
  fake-ip-filter: ["rule-set:all", "rule-set:nets", "+.lan", "rule-set:names,rest"]
  nameserver-policy: {"rule-set:all,nets,names": 1.1.1.1, "rule-set:nets": 8.8.8.8, "geosite:cn": 223.5.5.5, "rule-set:nets,rest": 8.8.4.4, "rule-set:rest": 1.0.0.1}
rule-providers:
  names: {type: inline, payload: [a.test]}
  nets: {type: inline, payload: [10.0.0.0/8]}
  rest: {type: inline, payload: ["DOMAIN-KEYWORD,k"]}
  all: {type: inline, payload: [b.test, 192.0.2.0/24, "DOMAIN-KEYWORD,l", "IP-CIDR,198.51.100.0/24,no-resolve"]}
rules: ["RULE-SET,names,G", "MATCH,G"]
mihomo:
  geodata-mode: true
  dns: {proxy-server-nameserver: [223.5.5.5], proxy-server-nameserver-policy: {"rule-set:all": 1.1.1.1}}
  sniffer:
    enable: true
    sniff: {TLS: {}}
    force-domain: ["rule-set:all", a.test]
    skip-domain: ["rule-set:nets"]
    skip-src-address: ["rule-set:all", 10.1.0.0/16]
    skip-dst-address: ["rule-set:names"]
  tun: {route-address-set: [all, nets], route-exclude-address-set: [names]}
  listeners: [{name: in, type: tun, stack: gvisor, route-address-set: [all, rest]}]
  sub-rules: {own: ["RULE-SET,all,G"]}
  rules+: ["RULE-SET,all,G"]
`

// Every setting only names sets it can use, so that Mihomo takes the file.
func TestMihomoSetUses(t *testing.T) {
	splitAt(t, 1)
	out, notes := render(t, Mihomo, completed(setUses))
	root := parsed(t, out)
	keys := func(m *yaml.Node) (out []string) {
		for i := 0; i < len(m.Content); i += 2 {
			out = append(out, m.Content[i].Value)
		}
		return out
	}
	dns, sniffer, tun := tree.Lookup(root, "dns"), tree.Lookup(root, "sniffer"), tree.Lookup(root, "tun")
	for _, c := range []struct {
		name      string
		got, want []string
	}{
		{"sets", writtenSets(root), []string{"names domain: a.test", "nets ipcidr: 10.0.0.0/8", "rest classical: DOMAIN-KEYWORD,k",
			"all domain: b.test", "all · 其他 classical: DOMAIN-KEYWORD,l IP-CIDR,198.51.100.0/24,no-resolve", "all · IP ipcidr: 192.0.2.0/24",
			"all · IP (2) ipcidr: 192.0.2.0/24 198.51.100.0/24"}},
		{"policy", keys(tree.Lookup(dns, "nameserver-policy")), []string{"rule-set:all,all · 其他,names", "geosite:cn", "rule-set:rest"}},
		{"policy for nodes", keys(tree.Lookup(dns, "proxy-server-nameserver-policy")), []string{"rule-set:all,all · 其他"}},
		{"fake addresses", texts(tree.Lookup(dns, "fake-ip-filter")), []string{"rule-set:all,all · 其他", "+.lan", "rule-set:names,rest"}},
		{"force-domain", texts(tree.Lookup(sniffer, "force-domain")), []string{"rule-set:all,all · 其他", "a.test"}},
		{"skip-domain", texts(tree.Lookup(sniffer, "skip-domain")), nil},
		{"skip-src-address", texts(tree.Lookup(sniffer, "skip-src-address")), []string{"rule-set:all · IP (2)", "10.1.0.0/16"}},
		{"skip-dst-address", texts(tree.Lookup(sniffer, "skip-dst-address")), nil},
		{"route-address-set", texts(tree.Lookup(tun, "route-address-set")), []string{"all · IP (2)", "nets"}},
		{"route-exclude-address-set", texts(tree.Lookup(tun, "route-exclude-address-set")), nil},
		{"listener", texts(tree.Lookup(tree.Lookup(root, "listeners").Content[0], "route-address-set")), []string{"all · IP (2)"}},
		{"sub-rules", texts(tree.Lookup(tree.Lookup(root, "sub-rules"), "own")), []string{"OR,((RULE-SET,all),(RULE-SET,all · 其他),(RULE-SET,all · IP)),G"}},
		{"rules", texts(tree.Lookup(root, "rules")), []string{"RULE-SET,names,G", "OR,((RULE-SET,all),(RULE-SET,all · 其他),(RULE-SET,all · IP)),G", "MATCH,G"}},
		{"notes", strings.Split(strings.TrimSpace(listed(notes)), "\n"), []string{
			"lost [dns nameserver-policy] nameserver-policy 中的「rule-set:nets」没有域名，已去掉",
			"lost [dns fake-ip-filter] fake-ip-filter 中的「rule-set:nets」没有域名，已去掉",
			"lost [mihomo sniffer skip-domain] skip-domain 中的「rule-set:nets」没有域名，已去掉",
			"lost [mihomo sniffer skip-dst-address] skip-dst-address 中的「rule-set:names」没有 IP 段，已去掉",
			"lost [mihomo tun route-exclude-address-set] route-exclude-address-set 中的「names」没有 IP 段，已去掉",
			"lost [mihomo listeners route-address-set] route-address-set 中的「rest」没有 IP 段，已去掉",
		}},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s:\n%s\nwant\n%s", c.name, strings.Join(c.got, "\n"), strings.Join(c.want, "\n"))
		}
	}

	// As rules, entries cannot be put together, so there is one for each set.
	out, _ = render(t, Mihomo, completed(`
dns: {enable: true, nameserver: [1.1.1.1], fake-ip-filter-mode: rule, fake-ip-filter: ["RULE-SET,all,real-ip", "RULE-SET,nets,real-ip", "MATCH,fake-ip"]}
rule-providers:
  nets: {type: inline, payload: [10.0.0.0/8]}
  all: {type: inline, payload: [b.test, 192.0.2.0/24, "DOMAIN-KEYWORD,l"]}
`))
	want := []string{"RULE-SET,all,real-ip", "RULE-SET,all · 其他,real-ip", "MATCH,fake-ip"}
	if got := texts(tree.Lookup(tree.Lookup(parsed(t, out), "dns"), "fake-ip-filter")); !slices.Equal(got, want) {
		t.Errorf("filter %v", got)
	}
}

// The names of parts are those of nothing else, and can be put into rules.
func TestMihomoSetNames(t *testing.T) {
	splitAt(t, 1)
	const mixed = `{type: inline, payload: [a.test, 10.0.0.0/8]}`
	out, _ := render(t, Mihomo, completed(`
rule-providers: {x: `+mixed+`, "x · IP": `+mixed+`, "smile :)": `+mixed+`, own: `+mixed+`, "own · IP": {type: inline, payload: [b.test]}}
rules: ["RULE-SET,x,G", "RULE-SET,x · IP,G", "RULE-SET,smile :),G", "RULE-SET,own,G", "RULE-SET,mine,G", "MATCH,G"]
mihomo:
  rule-providers: {own: {payload: [c.test]}, mine: {type: http, behavior: domain, url: "https://example.com/mine.yaml"}}
`))
	root := parsed(t, out)
	if got, want := texts(tree.Lookup(root, "rules")), []string{
		"OR,((RULE-SET,x),(RULE-SET,x · IP (2))),G",
		"OR,((RULE-SET,x · IP),(RULE-SET,x · IP · IP)),G",
		"OR,((RULE-SET,smile :）),(RULE-SET,smile :） · IP)),G",
		// The section's word on a set is about all of it.
		"RULE-SET,own,G", "RULE-SET,mine,G", "MATCH,G",
	}; !slices.Equal(got, want) {
		t.Errorf("rules:\n%s", strings.Join(got, "\n"))
	}
	if got, want := writtenSets(root), []string{"x domain: a.test", "x · IP (2) ipcidr: 10.0.0.0/8", "x · IP domain: a.test",
		"x · IP · IP ipcidr: 10.0.0.0/8", "smile :） domain: a.test", "smile :） · IP ipcidr: 10.0.0.0/8", "own classical: c.test",
		"own · IP domain: b.test", "mine domain: "}; !slices.Equal(got, want) {
		t.Errorf("sets:\n%s", strings.Join(got, "\n"))
	}
}

// Mihomo takes the sets in one piece and in several, wherever they are used.
func TestSetsInMihomo(t *testing.T) {
	r := newReader(t, Mihomo)
	rules := strings.Replace(setUses, `fake-ip-filter: ["rule-set:all", "rule-set:nets", "+.lan", "rule-set:names,rest"]`,
		`fake-ip-filter-mode: rule
  fake-ip-filter: ["RULE-SET,all,real-ip", "RULE-SET,nets,real-ip", "MATCH,fake-ip"]`, 1)
	for _, n := range []int{1, 1000} {
		splitAt(t, n)
		for name, text := range map[string]string{"settings": setUses, "rules": rules, "names": `
rule-providers: {"smile :)": {type: inline, payload: [a.test, 10.0.0.0/8]}}
rules: ["RULE-SET,smile :),G", "MATCH,G"]
`} {
			if err := r.check(t, completed(text)); err != nil {
				t.Errorf("%s, sets of %d apart: %v", name, n, err)
			}
		}
	}
	// Even one without rules, as long as something names it.
	p := planned(t, completed(`
rule-providers: {x: {type: inline, payload: [a.test]}}
rules: ["RULE-SET,x,G", "MATCH,G"]
dns: {enable: true, nameserver: [223.5.5.5], nameserver-policy: {"rule-set:x": 1.1.1.1}}
`), r.geoBase)
	p.Sets[0].Rules = nil
	out, _, err := Mihomo.Render(p)
	if err == nil {
		err = r.kernel.Check(t, r.dir, out)
	}
	if err != nil {
		t.Errorf("without rules: %v", err)
	}
}
