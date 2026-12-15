package rule

import (
	"strings"
	"testing"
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
		format: "Surge / Loon 规则",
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
		format: "Quantumult X 规则",
		rules: []string{"DOMAIN www.example.com", "DOMAIN-SUFFIX example.org", "DOMAIN-KEYWORD tracker",
			"DOMAIN-WILDCARD *.cdn.example.net", "IP-CIDR 2001:db8::/32 no-resolve", "IP-CIDR 10.0.0.0/8", "GEOIP cn"},
	}, {
		name:    "mihomo classical with src",
		body:    "IP-CIDR,192.168.0.0/16,src\nGEOIP,private,src\nDOMAIN-REGEX,^a{1,3}\\.example\\.com$\nfoo,bar\n",
		format:  "规则列表",
		rules:   []string{"SRC-IP-CIDR 192.168.0.0/16", "SRC-GEOIP private", `DOMAIN-REGEX ^a{1,3}\.example\.com$`},
		skipped: []string{"invalid: 不认识的规则类型 foo"},
	}, {
		name:    "surge domain set",
		body:    "# reject\n.example.com\nads.example.net\n.cdn.*.example.org\nbad domain\n",
		format:  "Surge DOMAIN-SET",
		rules:   []string{"DOMAIN-SUFFIX example.com", "DOMAIN ads.example.net", "DOMAIN-PATTERN +.cdn.*.example.org"},
		skipped: []string{"invalid: 无法识别"},
	}, {
		name:   "mihomo domain text",
		body:   "+.google.com\n.sub.example.com\nExample.ORG.\n*.wild.test\n",
		format: "域名列表",
		rules:  []string{"DOMAIN-SUFFIX google.com", "DOMAIN-WILDCARD *.sub.example.com", "DOMAIN example.org", "DOMAIN-PATTERN *.wild.test"},
	}, {
		name:    "clash yaml",
		body:    "# header\npayload:\n  - '+.google.com'\n  - '.only-subs.com'\n  - DOMAIN-SUFFIX,x.com,Proxy\n  - {a: 1}\n",
		format:  "Clash YAML",
		rules:   []string{"DOMAIN-SUFFIX google.com", "DOMAIN-WILDCARD *.only-subs.com", "DOMAIN-SUFFIX x.com"},
		skipped: []string{"invalid: 不是一行文本"},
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
		skipped: []string{"ignored: hosts 文件里本机自己的名称", "ignored: hosts 文件里本机自己的名称", "ignored: hosts 文件里本机自己的名称",
			"ignored: hosts 文件里本机自己的名称", "ignored: hosts 文件里本机自己的名称"},
	}, {
		name: "adguard",
		body: `! Title: AdGuard DNS filter
[Adblock Plus 2.0]
||ads.example.com^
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
		format: "AdGuard / AdBlock 规则",
		rules:  []string{"DOMAIN-SUFFIX ads.example.com", "DOMAIN-SUFFIX tracker.example.org", "DOMAIN-SUFFIX no-caret.example"},
		skipped: []string{"unsupported: AdBlock 的例外规则（@@）没法转换", "unsupported: 带通配符的过滤规则没法转换",
			"unsupported: 带 $ 修饰的过滤规则没法转换", "unsupported: 匹配任意顶级域名的过滤规则没法转换",
			"unsupported: 正则写法的过滤规则没法转换", "unsupported: 网页元素过滤规则没法转换",
			"unsupported: 只能转换 ||域名^ 这种过滤规则", "unsupported: 只能转换 ||域名^ 这种过滤规则",
			"unsupported: 只能转换 ||域名^ 这种过滤规则"},
	}, {
		name: "v2fly",
		body: `# Netflix
netflix.com
full:www.example.com
keyword:nflx
regexp:^ad[0-9]+\.example\.com$
include:other
fast.com @cn`,
		format: "v2fly 域名列表",
		rules: []string{"DOMAIN-SUFFIX netflix.com", "DOMAIN www.example.com", "DOMAIN-KEYWORD nflx",
			`DOMAIN-REGEX ^ad[0-9]+\.example\.com$`, "DOMAIN-SUFFIX fast.com"},
		skipped: []string{"unsupported: 引用了别的列表，Mio 不会展开"},
	}, {
		name:   "ip list",
		body:   "1.1.1.1\n10.0.0.0/8\n2001:db8::/32\n",
		format: "IP 段列表",
		rules:  []string{"IP-CIDR 1.1.1.1/32", "IP-CIDR 10.0.0.0/8", "IP-CIDR 2001:db8::/32"},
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
		format: "Surgio 片段",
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
		format: "sing-box 规则集",
		rules: []string{"DOMAIN a.com", "DOMAIN-WILDCARD *.b.com", "DOMAIN-SUFFIX c.com", "IP-CIDR 1.1.1.0/24",
			"AND(DOMAIN-KEYWORD x; DST-PORT 443)", "NOT(OR(NETWORK udp; DST-PORT 1000-2000))", "PACKAGE-NAME com.example.app"},
		skipped: []string{"unsupported: sing-box 的 wifi_ssid 条件没有对应的规则"},
	}, {
		name:   "broken lines",
		body:   "FOO,bar\nIP-CIDR,999.1.1.1/8\nDOMAIN,bad domain\nAND,((DOMAIN,a.com)\nNOT,((DOMAIN,a.com),(DOMAIN,b.com))\nOR,((DOMAIN,a.com),(BAR,b))\n",
		format: "规则列表",
		skipped: []string{"invalid: 不认识的规则类型 FOO", "invalid: 不是有效的 IP 段", "invalid: 不是有效的域名",
			"invalid: 组合规则的括号不配对", "invalid: NOT 只能包含一个条件", "invalid: 组合规则里的条件：不认识的规则类型 BAR"},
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
	// A payload keeps Clash's meaning of ".example.com", the subdomains only.
	rules, _ := shown(ParsePayload([]string{".a.com", "# comment", "", "DOMAIN,c.com"}))
	if strings.Join(rules, "; ") != "DOMAIN-WILDCARD *.a.com; DOMAIN c.com" {
		t.Errorf("payload: %v", rules)
	}
	if list := ParsePayload(nil); list.Format != "" || len(list.Rules) != 0 {
		t.Errorf("empty payload: %+v", list)
	}
}

func TestParseErrors(t *testing.T) {
	for body, want := range map[string]string{
		"":                              "空的",
		"  \n\t":                        "空的",
		"<!DOCTYPE html><html>":         "网页",
		"\x00\x01binary":                "二进制",
		"SRS\x03x\x9c":                  ".srs",
		"# only\n// comments\n":         "只有注释",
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
