package rule

import (
	"maps"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/yaml/tree"
)

// show writes a rule compactly: "TYPE value", children in parentheses.
func show(r Rule) string {
	if len(r.Rules) > 0 {
		parts := make([]string, len(r.Rules))
		for i, c := range r.Rules {
			parts[i] = show(c)
		}
		return r.Type + "(" + strings.Join(parts, "; ") + ")"
	}
	s := r.Type
	if r.Value != "" {
		s += " " + r.Value
	}
	if r.NoResolve {
		s += " no-resolve"
	}
	return s
}

func shown(l *List) (rules, skipped []string) {
	for _, r := range l.Rules {
		rules = append(rules, show(r))
	}
	for _, s := range l.Skipped {
		skipped = append(skipped, s.Kind+": "+s.Reason)
	}
	return rules, skipped
}

func TestParseFormats(t *testing.T) {
	cases := []struct {
		name, body, format string
		rules, skipped     []string
	}{{
		name: "surge",
		body: `# NAME: Netflix
DOMAIN,netflix.com
DOMAIN-SUFFIX,nflxvideo.net // video
DOMAIN-KEYWORD,NetflixDNSTest
IP-CIDR,23.246.0.0/18,no-resolve
IP-CIDR6,2a00:86c0::/32,no-resolve
USER-AGENT,Argo*
DEST-PORT,8443
SRC-IP,192.168.1.2
PROTOCOL,UDP
IP-ASN,2906,no-resolve
AND,((DOMAIN-SUFFIX,a.com),(DEST-PORT,443)),REJECT
FINAL,DIRECT`,
		format: "Surge",
		rules: []string{"DOMAIN netflix.com", "DOMAIN-SUFFIX nflxvideo.net", "DOMAIN-KEYWORD netflixdnstest",
			"IP-CIDR 23.246.0.0/18 no-resolve", "IP-CIDR 2a00:86c0::/32 no-resolve", "USER-AGENT Argo*",
			"DST-PORT 8443", "SRC-IP-CIDR 192.168.1.2/32", "NETWORK udp", "IP-ASN 2906 no-resolve",
			"AND(DOMAIN-SUFFIX a.com; DST-PORT 443)", "MATCH"},
	}, {
		name: "quantumult x",
		body: `host, www.example.com, proxy
host-suffix, example.org, direct
HOST-KEYWORD,tracker,reject
host-wildcard, *.cdn.example.net, proxy
ip6-cidr, 2001:db8::/32, proxy, no-resolve
ip-cidr, 10.0.0.0/8, direct
geoip, cn, direct`,
		format: "Quantumult X",
		rules: []string{"DOMAIN www.example.com", "DOMAIN-SUFFIX example.org", "DOMAIN-KEYWORD tracker",
			"DOMAIN-WILDCARD *.cdn.example.net", "IP-CIDR 2001:db8::/32 no-resolve", "IP-CIDR 10.0.0.0/8", "GEOIP cn"},
	}, {
		name:    "mihomo classical with src",
		body:    "IP-CIDR,192.168.0.0/16,src\nGEOIP,private,src\nDOMAIN-REGEX,^a{1,3}\\.example\\.com$\nfoo,bar\n",
		format:  "规则列表",
		rules:   []string{"SRC-IP-CIDR 192.168.0.0/16", "SRC-GEOIP private", `DOMAIN-REGEX ^a{1,3}\.example\.com$`},
		skipped: []string{"invalid: 未知规则类型 foo"},
	}, {
		name:    "surge domain set",
		body:    "# reject\n.example.com\nads.example.net\n.cdn.*.example.org\nbad domain\n",
		format:  "Surge",
		rules:   []string{"DOMAIN-SUFFIX example.com", "DOMAIN ads.example.net", "DOMAIN-PATTERN +.cdn.*.example.org"},
		skipped: []string{"invalid: 不是域名、IP 段或规则"},
	}, {
		name:   "mihomo domain text",
		body:   "+.google.com\n.sub.example.com\nExample.ORG.\n*.wild.test\n",
		format: "域名列表",
		rules:  []string{"DOMAIN-SUFFIX google.com", "DOMAIN-WILDCARD *.sub.example.com", "DOMAIN example.org", "DOMAIN-PATTERN *.wild.test"},
	}, {
		name:    "clash yaml",
		body:    "# header\npayload:\n  - '+.google.com'\n  - '.only-subs.com'\n  - DOMAIN-SUFFIX,x.com,Proxy\n  - {a: 1}\n",
		format:  "Mihomo",
		rules:   []string{"DOMAIN-SUFFIX google.com", "DOMAIN-WILDCARD *.only-subs.com", "DOMAIN-SUFFIX x.com"},
		skipped: []string{"invalid: 不是一行文本"},
	}, {
		name: "clash yaml with mistakes",
		body: "port: 7890\nproxies:\n- name: a\nrules:\r\n- '+.google.com' # comment\r\n\n#- off.com\n- *.wild.test\n\t- DOMAIN,tab.com\n" +
			"- 'half.com\n- {a: 1}\n- https://\xff\n-\ndns:\n- not.this\npayload:\n  - '.only-subs.com'",
		format:  "Mihomo",
		rules:   []string{"DOMAIN-SUFFIX google.com", "DOMAIN-PATTERN *.wild.test", "DOMAIN tab.com", "DOMAIN-WILDCARD *.only-subs.com"},
		skipped: []string{"invalid: 不是有效的域名", "unsupported: 不支持按网址匹配，请仅填写域名", "invalid: 不是一行文本", "invalid: 不是一行文本"},
	}, {
		name: "hosts",
		body: `# StevenBlack
127.0.0.1 localhost
::1 ip6-localhost ip6-loopback
fe80::1%lo0 localhost
0.0.0.0 0.0.0.0
0.0.0.0 ads.example.com # tracker
0.0.0.0	a.test b.test`,
		format: "hosts 文件",
		rules:  []string{"DOMAIN ads.example.com", "DOMAIN a.test", "DOMAIN b.test"},
		skipped: []string{"ignored: hosts 文件中的本地主机名", "ignored: hosts 文件中的本地主机名", "ignored: hosts 文件中的本地主机名",
			"ignored: hosts 文件中的本地主机名", "ignored: hosts 文件中的本地主机名"},
	}, {
		name: "adguard",
		body: `! Title: AdGuard DNS filter
[Adblock Plus 2.0]
||ads.example.com^
||192.0.2.1^
||[2001:db8::1]^
||tracker.example.org^$important
@@||allowed.example.com^
||ad-*.example.net^
||third.example^$third-party
||no-caret.example
||any-tld.
/^ad[0-9]+\./
example.com##.banner
|https://x.example/|
.elements.example^
x.example$badfilter`,
		format: "AdBlock",
		rules: []string{"DOMAIN-SUFFIX ads.example.com", "IP-CIDR 192.0.2.1/32", "IP-CIDR 2001:db8::1/128",
			"DOMAIN-SUFFIX tracker.example.org", "DOMAIN-SUFFIX no-caret.example"},
		skipped: []string{"unsupported: AdBlock 的例外规则（@@）无法转换", "unsupported: 带通配符的过滤规则无法转换",
			"unsupported: 带 $ 修饰的过滤规则无法转换", "unsupported: 匹配任意顶级域名的过滤规则无法转换",
			"unsupported: 正则表达式格式的过滤规则无法转换", "unsupported: 网页元素过滤规则无法转换",
			"unsupported: 仅支持转换 ||域名^ 格式的过滤规则", "unsupported: 仅支持转换 ||域名^ 格式的过滤规则",
			"unsupported: 仅支持转换 ||域名^ 格式的过滤规则"},
	}, {
		name: "v2fly",
		body: `# Netflix
netflix.com
full:www.example.com
keyword:nflx
regexp:^ad[0-9]+\.example\.com$
include:other
fast.com @cn`,
		format: "V2Fly",
		rules: []string{"DOMAIN-SUFFIX netflix.com", "DOMAIN www.example.com", "DOMAIN-KEYWORD nflx",
			`DOMAIN-REGEX ^ad[0-9]+\.example\.com$`, "DOMAIN-SUFFIX fast.com"},
		skipped: []string{"unsupported: 不支持嵌套规则列表"},
	}, {
		name:   "ip list",
		body:   "[IPv4]\n1.1.1.1\n10.0.0.0/8\n[IPv6]\n2001:db8::/32\n[2001:db8::1]\n",
		format: "IP 段列表",
		rules:  []string{"IP-CIDR 1.1.1.1/32", "IP-CIDR 10.0.0.0/8", "IP-CIDR 2001:db8::/32", "IP-CIDR 2001:db8::1/128"},
	}, {
		name: "surgio",
		body: `{% macro main(rule) %}
{# 这是注释
   跨行 #}
DOMAIN-SUFFIX,example.com,{{ rule }}
IP-CIDR,1.2.3.0/24,{{ rule }},no-resolve
DOMAIN-REGEX,^a\.example\.com$,{{ rule }}
AND,((DOMAIN,b.com),(NETWORK,UDP)),{{ proxy }}
{% endmacro %}`,
		format: "Surgio",
		rules: []string{"DOMAIN-SUFFIX example.com", "IP-CIDR 1.2.3.0/24 no-resolve", `DOMAIN-REGEX ^a\.example\.com$`,
			"AND(DOMAIN b.com; NETWORK udp)"},
	}, {
		name: "sing-box",
		body: `{"version": 2, "rules": [
  {"domain": ["a.com"], "domain_suffix": [".b.com", "c.com"], "ip_cidr": ["1.1.1.0/24"]},
  {"domain_keyword": ["x"], "port": [443]},
  {"type": "logical", "mode": "or", "rules": [{"network": "udp"}, {"port_range": ["1000:2000"]}], "invert": true},
  {"package_name": ["com.example.app"]},
  {"wifi_ssid": ["home"]}
]}`,
		format: "sing-box",
		rules: []string{"DOMAIN a.com", "DOMAIN-WILDCARD *.b.com", "DOMAIN-SUFFIX c.com", "IP-CIDR 1.1.1.0/24",
			"AND(DOMAIN-KEYWORD x; DST-PORT 443)", "NOT(OR(NETWORK udp; DST-PORT 1000-2000))", "PROCESS-NAME com.example.app"},
		skipped: []string{"unsupported: 不支持 sing-box 的 wifi_ssid"},
	}, {
		name:   "sing-box with escapes of JSON",
		body:   `{"rules": [{"process_path_regex": "^a\/\ud83d\ude00$"}, {"port": [443, 65535]}], "version": 1}`,
		format: "sing-box",
		rules:  []string{"PROCESS-PATH-REGEX ^a/😀$", "DST-PORT 443", "DST-PORT 65535"},
	}, {
		name:   "sing-box with comments",
		body:   "// ads\n{\n # the format\n \"version\": 2,\n \"rules\": [ {\"domain_suffix\": [\"a.com\", /* b.com */ ]}, ]\n}\n",
		format: "sing-box",
		rules:  []string{"DOMAIN-SUFFIX a.com"},
	}, {
		name:   "brackets in comments",
		body:   "# {HK}, 2026\n// [a]\nDOMAIN,a.com\n",
		format: "规则列表",
		rules:  []string{"DOMAIN a.com"},
	}, {
		name:   "a default rule without an outbound",
		body:   "DOMAIN,a.com\nMATCH\nfinal\n",
		format: "Quantumult X",
		rules:  []string{"DOMAIN a.com", "MATCH", "MATCH"},
	}, {
		name:   "comments behind tabs and spaces",
		body:   "DOMAIN,a.com\t# one\nDOMAIN,b.com\t// two # three\nDOMAIN,c.com　# four\nDOMAIN-REGEX,^a#b//c$\n",
		format: "规则列表",
		rules:  []string{"DOMAIN a.com", "DOMAIN b.com", "DOMAIN c.com", "DOMAIN-REGEX ^a#b//c$"},
	}, {
		name:   "broken lines",
		body:   "FOO,bar\nIP-CIDR,999.1.1.1/8\nDOMAIN,bad domain\nAND,((DOMAIN,a.com)\nNOT,((DOMAIN,a.com),(DOMAIN,b.com))\nOR,((DOMAIN,a.com),(BAR,b))\n",
		format: "规则列表",
		skipped: []string{"invalid: 未知规则类型 FOO", "invalid: 不是有效的 IP 段", "invalid: 不是有效的域名",
			"invalid: 括号不匹配，缺少 )", "invalid: NOT 只能包含一个条件", "invalid: 逻辑规则中的条件：未知规则类型 BAR"},
	}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			list, err := Parse([]byte(c.body))
			if err != nil {
				t.Fatal(err)
			}
			rules, skipped := shown(list)
			if list.Format != c.format {
				t.Errorf("format %q, want %q", list.Format, c.format)
			}
			if strings.Join(rules, "\n") != strings.Join(c.rules, "\n") {
				t.Errorf("rules:\n%s\nwant:\n%s", strings.Join(rules, "\n"), strings.Join(c.rules, "\n"))
			}
			if strings.Join(skipped, "\n") != strings.Join(c.skipped, "\n") {
				t.Errorf("skipped:\n%s\nwant:\n%s", strings.Join(skipped, "\n"), strings.Join(c.skipped, "\n"))
			}
		})
	}
}

func TestParseLines(t *testing.T) {
	list, _ := Parse([]byte("DOMAIN-SUFFIX,a.com,Proxy\nDOMAIN-SUFFIX,a.com,no-resolve\n"))
	if list.Rules[0].Line != "DOMAIN-SUFFIX,a.com,Proxy" {
		t.Errorf("line: %q", list.Rules[0].Line)
	}
	// In a payload, what a line matches does not depend on the others.
	lines := map[string]string{
		"a.com": "DOMAIN a.com", ".b.com": "DOMAIN-WILDCARD *.b.com", "+.c.com": "DOMAIN-SUFFIX c.com", "DOMAIN,d.com": "DOMAIN d.com",
		"full:e.com": "DOMAIN e.com", "domain:f.com": "DOMAIN-SUFFIX f.com", "keyword:ads": "DOMAIN-KEYWORD ads", "# comment": "", "": "",
	}
	all := slices.Collect(maps.Keys(lines))
	rules, _ := shown(ParsePayload(all))
	for _, line := range all {
		alone, _ := shown(ParsePayload([]string{line}))
		if want := lines[line]; strings.Join(alone, "; ") != want || want != "" && !slices.Contains(rules, want) {
			t.Errorf("%q is %v, and among others %v", line, alone, rules)
		}
	}
	if list := ParsePayload(nil); list.Format != "" || len(list.Rules) != 0 {
		t.Errorf("empty payload: %+v", list)
	}
}

func TestNestedRules(t *testing.T) {
	nested := func(depth int) string {
		return strings.Repeat("AND,((DOMAIN,a.com),(", depth) + "DOMAIN,b.com" + strings.Repeat("))", depth)
	}
	logical := func(depth int) string {
		return `{"rules": [` + strings.Repeat(`{"type": "logical", "mode": "or", "rules": [{"port": 1}, `, depth) + `{"port": 2}` + strings.Repeat("]}", depth) + "]}"
	}
	for _, body := range []string{nested(maxDepth), logical(maxDepth)} {
		list, err := Parse([]byte(body))
		if err != nil || len(list.Rules) != 1 || len(list.Skipped) != 0 {
			t.Errorf("%.60s: %+v %v", body, list.Skipped, err)
		}
	}
	// The second one took half a minute when each level was read however deep.
	for body, want := range map[string]string{
		nested(maxDepth + 1):                       "逻辑规则中的条件：嵌套超过 32 层",
		nested(30000):                              "逻辑规则中的条件：嵌套超过 32 层",
		logical(maxDepth + 1):                      "逻辑规则嵌套超过 32 层",
		"NOT,((OR,((DOMAIN,a.com),(DOMAIN,a b))))": "逻辑规则中的条件：不是有效的域名",
	} {
		list, err := Parse([]byte(body))
		if err != nil || len(list.Rules) != 0 || len(list.Skipped) != 1 || list.Skipped[0].Reason != want {
			t.Errorf("%.60s: %v, want %s", body, err, want)
		}
	}
}

// Reading line by line is a shortcut, for the lists where it makes no
// difference.
func TestEntriesAsYAML(t *testing.T) {
	pieces := []string{"a.com", "+.a.com", ".a.com", "*.a.com", "'+.a.com'", `"a.com"`, "'a''b.com'", `"a\x2ecom"`, "DOMAIN,a.com", "DOMAIN-REGEX,^a[0-9]{2}$",
		"2001:db8::/32", "fe80::", "null", "~", "12", "1.50", "0x1F", "2024-01-01", "True", "no", "y", "cn", "FALSE", "-", "- ", "a.com:", "a.com: b", "a.com :b", " #", " # c", "#c", "'", `"`, "[", "]", "{a: 1}", "[a.com]",
		"&a ", "*a", "!!str ", "|", ">", "%", "@a", "`a", ",", "", " ", "\t", "\r", "\\", "中.com", "\u0085", "\u00a0", "\u2028", "\ufeff", "<<", "---"}
	random := rand.New(rand.NewPCG(3, 4))
	pick := func(list ...string) string { return list[random.IntN(len(list))] }
	same, plain := 0, 0
	for range 60_000 {
		var b strings.Builder
		if random.IntN(8) == 0 {
			b.WriteString(pick("# c\n", "\n", "---\n", "a: 1\n"))
		}
		b.WriteString(pick("payload:", "payload:", "payload:", "payload:", "rules:", "payload :", "payload: # c", "payload: [", "payload:x") + "\n")
		dash := pick("- ", "  - ", "  - ", "    - ")
		for range 1 + random.IntN(3) {
			if random.IntN(8) == 0 {
				dash = pick("- ", "   - ", "  ", "\t- ", "", "-", "  -  ")
			}
			b.WriteString(dash)
			for range 1 + random.IntN(3)*random.IntN(2) {
				b.WriteString(pick(pieces...))
			}
			b.WriteString(pick("\n", "\n", "\n", "\n\n", "\n# c\n", "\n  # c\n", "\r\n", " \n"))
		}
		if random.IntN(8) == 0 {
			b.WriteString(pick("b: 2\n", "rules:\n", "..."))
		}
		text := b.String()
		got, all := readEntries(text)
		if !all {
			continue
		}
		same++
		doc, err := readYAML([]byte(text))
		if err != nil {
			t.Fatalf("%q is no YAML: %v", text, err)
		}
		var want payload
		for _, v := range append(doc.Payload, doc.Rules...) {
			want.add(v)
		}
		for i, line := range want.lines {
			// Nobody cares how a number is written.
			if _, err := strconv.ParseFloat(line, 64); err == nil && i < len(got.lines) {
				got.lines[i] = line
			}
		}
		if len(want.odd) > 0 || !slices.Equal(got.lines, want.lines) {
			t.Fatalf("%q\nby line: %q\nas YAML: %q %v", text, got.lines, want.lines, want.odd)
		}
		if len(want.lines) > 1 {
			plain++
		}
	}
	if same < 5_000 || plain < 1_000 {
		t.Errorf("only %d lists were read by line, %d of them with several entries", same, plain)
	}
}

func TestParseErrors(t *testing.T) {
	for body, want := range map[string]string{
		"":                              "内容为空",
		"  \n\t":                        "内容为空",
		"<!DOCTYPE html><html>":         "网页",
		"\x00\x01binary":                "二进制",
		"SRS\x03x\x9c":                  ".srs",
		"# only\n// comments\n":         "内容仅包含注释",
		"payload:\n":                    "payload",
		"payload: [a\n":                 "YAML 格式有误",
		"\x28\xb5\x2f\xfdnot zstd data": "MRS",
		"{":                             "YAML 格式有误",
	} {
		if _, err := Parse([]byte(body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %s", body, err, want)
		}
	}
}

// A small file could take all the memory of a server.
func TestTooMuch(t *testing.T) {
	t.Parallel()
	hosts := "0.0.0.0" + strings.Repeat(" a.b", maxLine/4-10) + "\n"
	for what, body := range map[string]string{
		"lines":     strings.Repeat("a\n", MaxRules+2),
		"names":     strings.Repeat(hosts, MaxRules/(maxLine/4-10)+1),
		"JSON":      `{"rules":[` + strings.Repeat("0,", MaxRules) + "0]}",
		"flow YAML": "payload: [" + strings.Repeat("a,", tree.MaxValues) + "a]",
	} {
		if list, err := Parse([]byte(body)); err != tree.ErrTooMuch {
			t.Errorf("%s: %v %v", what, list != nil, err)
		}
	}
	long := "a.com\nAND,((DOMAIN,中" + strings.Repeat("a", maxLine) + "),(DOMAIN,b))\n"
	list, err := Parse([]byte(long))
	if err != nil || len(list.Rules) != 1 || len(list.Skipped) != 1 || list.Skipped[0].Reason != "内容过多" || len(list.Skipped[0].Line) > 100 {
		t.Errorf("long line: %v", err)
	}
	// There are lists that would be too much as YAML.
	many := "payload:\n" + strings.Repeat("- '+.a.com'\n", tree.MaxValues+1)
	if list, err := Parse([]byte(many)); err != nil || len(list.Rules) != tree.MaxValues+1 {
		t.Errorf("many entries: %v", err)
	}
}

func TestIsDomain(t *testing.T) {
	for s, want := range map[string]bool{
		"example.com": true, "a-b_c.example": true, "例子.中国": true, "xn--fiqs8s": true, "com": true,
		"": false, ".example.com": false, "a..b": false, "a.": false, "a b": false, "a/b": false,
		"*.a.com": false, "Example.com": false, "a:b": false,
	} {
		if IsDomain(s) != want {
			t.Errorf("IsDomain(%q) = %v", s, !want)
		}
	}
}

func TestPatternRegex(t *testing.T) {
	for _, c := range []struct {
		pattern  string
		yes, not []string
	}{
		{"*.wild.test", []string{"a.wild.test"}, []string{"a.b.wild.test", "wild.test", "a.wildxtest"}},
		{"+.*.both.test", []string{"a.both.test", "x.a.both.test"}, []string{"both.test"}},
		{".cdn.test", []string{"a.cdn.test", "a.b.cdn.test"}, []string{"cdn.test"}},
	} {
		re := regexp.MustCompile(patternRegex(c.pattern))
		for _, host := range c.yes {
			if !re.MatchString(host) {
				t.Errorf("%s: %s does not match %s", c.pattern, re, host)
			}
		}
		for _, host := range c.not {
			if re.MatchString(host) {
				t.Errorf("%s: %s matches %s", c.pattern, re, host)
			}
		}
	}
}

func TestMirrored(t *testing.T) {
	for line, want := range map[string]string{
		"IP-CIDR,10.0.0.0/8": "SRC-IP-CIDR,10.0.0.0/8",
		"SRC-GEOIP,CN":       "GEOIP,CN,no-resolve",
		"DOMAIN,a.test":      "DOMAIN,a.test",
		"AND,((DST-PORT,80),(NOT,((IP-CIDR6,2001:db8::/32))))": "AND,((SRC-PORT,80),(NOT,((SRC-IP-CIDR,2001:db8::/32))))",
	} {
		r := ParsePayload([]string{line}).Rules[0]
		if got := r.Mirrored().String(); got != want {
			t.Errorf("%s: %s, want %s", line, got, want)
		}
		if r.String() != line {
			t.Errorf("%s is %s now", line, r)
		}
	}
}

func TestString(t *testing.T) {
	r := Rule{Type: And, Rules: []Rule{{Type: Network, Value: "udp"}, {Type: Not, Rules: []Rule{{Type: DstPort, Value: "443"}}}}}
	if got, want := r.String(), "AND,((NETWORK,udp),(NOT,((DST-PORT,443))))"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got := (Rule{Type: Match}).String(); got != "MATCH" {
		t.Error(got)
	}
}
