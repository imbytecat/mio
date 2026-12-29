package profile

import (
	"cmp"
	"fmt"
	"strings"
	"testing"
)

// rulesIn writes what was read from a text someone copied, a line for each rule,
// group and line without a rule.
func rulesIn(text string) string {
	parts, skipped := ReadRules(text)
	var b strings.Builder
	about := func(note string, off bool) string {
		out := ""
		if note != "" {
			out = " # " + note
		}
		if off {
			out += " (off)"
		}
		return out + "\n"
	}
	for _, p := range parts {
		indent := ""
		if p.Group != "" {
			b.WriteString(p.Group + ":" + about(p.Note, p.Disabled))
			indent = "  "
		}
		for _, r := range p.Rules {
			b.WriteString(indent + strings.Join(append([]string{r.Type, r.Value}, r.Options...), ","))
			if r.Outbound != "" {
				b.WriteString(" -> " + r.Outbound)
			}
			if r.Builtin != "" && r.Builtin != r.Outbound {
				b.WriteString(" = " + r.Builtin)
			}
			b.WriteString(about(r.Note, r.Disabled))
		}
	}
	for _, sk := range skipped {
		fmt.Fprintf(&b, "%s: %s\n", cmp.Or(sk.Line, "?"), sk.Reason)
	}
	return b.String()
}

func TestReadRules(t *testing.T) {
	const list = `  - rule: DOMAIN,a.com,代理
    note: 说明
  - name: 停用的
    note: 组
    disabled: true
    rules:
      - GEOIP,CN,DIRECT
      - DOMAIN,x.com,代理 # 里面
  - rule: DOMAIN,b.com,代理
    disabled: true
  - DOMAIN,c.com,代理 # 公司
  # - DOMAIN,d.com,代理
`
	const read = `DOMAIN,a.com -> 代理 # 说明
停用的: # 组 (off)
  GEOIP,CN -> DIRECT
  DOMAIN,x.com -> 代理 # 里面
DOMAIN,b.com -> 代理 (off)
DOMAIN,c.com -> 代理 # 公司
`
	for _, tc := range []struct{ name, text, want string }{
		{"entries of a list", list, read},
		{"from the first dash on", strings.TrimLeft(list, " "), read},
		{"with the key", "rules:\n" + list, read},
		{"a whole config", "mode: rule\nrules:\n" + list + "dns:\n  enable: true\n", read},
		{"Windows line ends", strings.ReplaceAll(list, "\n", "\r\n"), read},
		{"two rules are not one that goes on in the next line", "- DOMAIN,a.com,代理\n  - DOMAIN,b.com,代理\n", "DOMAIN,a.com -> 代理\nDOMAIN,b.com -> 代理\n"},
		{"the first line without its dash", "DOMAIN,a.com,代理\n  - DOMAIN,b.com,代理\n", "DOMAIN,a.com -> 代理\nDOMAIN,b.com -> 代理\n"},
		{"a group from its dash on", "- name: 工作\n    note: x\n    disabled: true\n    rules:\n      - DOMAIN,a.com,P\n", "工作: # x (off)\n  DOMAIN,a.com -> P\n"},
		{"a rule from its dash on", "- rule: DOMAIN,a.com,P\n        note: x\n        disabled: true\n", "DOMAIN,a.com -> P # x (off)\n"},
		{"a rule without its dash", "rule: DOMAIN,a.com,P\n    note: x\n    disabled: true", "DOMAIN,a.com -> P # x (off)\n"},
		{"a group without its dash", "name: 工作\nrules:\n  - DOMAIN,a.com,P\n", "工作:\n  DOMAIN,a.com -> P\n"},
		{"an entry in brackets", `- {rule: "GEOIP,CN,DIRECT,no-resolve", note: 国内, disabled: true}`, "GEOIP,CN,no-resolve -> DIRECT # 国内 (off)\n"},
		{"anchors", "- &a DOMAIN,a.com,P\n- *a\n", "DOMAIN,a.com -> P\nDOMAIN,a.com -> P\n"},
		{"broken as a whole, but not in every line", "\t- DOMAIN,a.com,代理\n- [\n- DOMAIN,b.com,代理", "DOMAIN,a.com -> 代理\nDOMAIN,b.com -> 代理\n[: 不是一条规则\n"},
		{"into the next section", "DOMAIN-SUFFIX,apple.com,DIRECT\nDOMAIN,a.com,Proxy\nproxy-groups:\n  - name: x\n  - {name: y}",
			"DOMAIN-SUFFIX,apple.com -> DIRECT\nDOMAIN,a.com -> Proxy\nname: x: 不是一条规则\n{name: y}: 不是一条规则\n"},
		{"entries that are none", "- DOMAIN,a.com,HK: 1\n- [a, b]\n-\n- DOMAIN,b.com,P\n", "DOMAIN,b.com -> P\nDOMAIN,a.com,HK: 1: 不是一条规则\n[a, b]: 不是一条规则\n"},
		{"JSON", `{"rules": ["DOMAIN-REGEX,^a{1,2}$,P", "DOMAIN,b.com,P"]}`, "DOMAIN-REGEX,^a{1,2}$ -> P\nDOMAIN,b.com -> P\n"},
		{"a source of sing-box", `{"version": 3, "rules": [{"domain_suffix": ["a.com"], "domain": "b.com"}, {"ip_cidr": "10.0.0.0/8"}]}`,
			"DOMAIN,b.com\nDOMAIN-SUFFIX,a.com\nIP-CIDR,10.0.0.0/8\n"},
		{"a route of sing-box", `{
  "log": {"level": "info"},
  "route": {
    "rules": [
      {"action": "sniff"},
      {"domain_suffix": ["a.com", ".b.com"], "outbound": "代理"}, // mine
      {"rule_set": "ads", "action": "reject", "method": "drop"},
      {"ip_is_private": true, "source_ip_is_private": false, "outbound": "direct"},
      {"type": "logical", "mode": "and", "rules": [{"network": "udp"}, {"port": 443}], "outbound": "block"},
      {"domain": "c.com", "clash_mode": "Global", "outbound": "代理"},
    ],
    "final": "代理",
  },
}`, "DOMAIN-SUFFIX,a.com -> 代理\nDOMAIN-WILDCARD,*.b.com -> 代理\nRULE-SET,ads -> REJECT-DROP\nGEOIP,LAN -> direct = DIRECT\n" +
			"AND,((NETWORK,udp),(DST-PORT,443)) -> block = REJECT\n" +
			`"final": "代理": MATCH 在列表的末尾，请直接修改它的出口` + "\n" +
			`{"action":"sniff"}: 分流规则只能指定出口，不支持 sing-box 的动作 sniff` + "\n" +
			`{"clash_mode":"Global","domain":"c.com"}: 不支持 sing-box 的 clash_mode` + "\n"},
		{"a rule of sing-box", `{"geosite": ["google"], "port": [80, 443], "outbound": "代理"}`, "AND,((GEOSITE,google),(OR,((DST-PORT,80),(DST-PORT,443)))) -> 代理\n"},
		{"signs of a line in a rule of sing-box", `{"process_name": ["a,b.exe", "c (x86).exe"], "outbound": "P"}`,
			"PROCESS-NAME,c (x86).exe -> P\nprocess_name: a,b.exe: 匹配内容中的英文逗号、括号或首尾空格无法写进规则\n"},
		{"some of them", "      {\"domain\": \"a.com\", \"outbound\": \"P\"},\n      {\"geoip\": \"cn\", \"outbound\": \"direct\"},\n", "DOMAIN,a.com -> P\nGEOIP,cn -> direct = DIRECT\n"},
		{"with their key", "\"rules\": [\n  {\"domain\": \"a.com\", \"outbound\": \"P\"}\n],", "DOMAIN,a.com -> P\n"},
		{"a part of them", "\"rules\": [\n  {\"domain\": \"a.com\", \"outbound\": \"P\"},\n", `"rules": [: 不是完整的 JSON，请连同两端的括号一起复制` + "\n"},
		{"lines in JSON", `["DOMAIN,a.com,P", "DOMAIN,b.com,P"]`, "DOMAIN,a.com -> P\nDOMAIN,b.com -> P\n"},

		// In a payload, a domain is only itself.
		{"a payload", "payload:\n  - 'a.com'\n  - '+.b.com'\n  - '*.c.com'\n  - .d.com\n  - 10.0.0.0/8\n",
			"DOMAIN,a.com\nDOMAIN-SUFFIX,b.com\nDOMAIN-REGEX,^[^.]+\\.c\\.com$\nDOMAIN-WILDCARD,*.d.com\nIP-CIDR,10.0.0.0/8\n"},
		{"a classical payload", "payload:\n  - DOMAIN-REGEX,^ads{1,3}\\.com$\n  - IP-CIDR,10.0.0.0/8,no-resolve\n", "DOMAIN-REGEX,^ads{1,3}\\.com$\nIP-CIDR,10.0.0.0/8,no-resolve\n"},

		{"hardly anything", "payload:\n  - \"' ' #\"\n  - ', DOMAIN,a.com'\n", "DOMAIN,a.com\n"},

		// Lines on their own, of any app.
		{"comments", "# 公司\nDOMAIN-SUFFIX,one.test,DIRECT // 公司\nIP-CIDR,10.0.0.0/8,DIRECT,no-resolve # 内网\n; x\n", "DOMAIN-SUFFIX,one.test -> DIRECT # 公司\nIP-CIDR,10.0.0.0/8,no-resolve -> DIRECT # 内网\n"},
		{"brackets in a comment", "# 分组 {HK}\nDOMAIN,a.com,P\n", "DOMAIN,a.com -> P\n"},
		{"a comment YAML does not know", "- DOMAIN,a.com,P // 公司\n", "DOMAIN,a.com -> P # 公司\n"},
		{"Surge", "[Rule]\nDOMAIN-SET,https://a.test/x.txt,Proxy,extended-matching\nRULE-SET,https://a.test/x.list,REJECT-TINYGIF\nDEST-PORT,8000-9000,Proxy\nAND,((DEST-PORT,443),(PROTOCOL,UDP)),REJECT-NO-DROP\nUSER-AGENT,curl*,Proxy\nFINAL,Proxy,dns-failed\n",
			"RULE-SET,https://a.test/x.txt -> Proxy\nRULE-SET,https://a.test/x.list -> REJECT-TINYGIF = REJECT\nDST-PORT,8000-9000 -> Proxy\nAND,((DST-PORT,443),(NETWORK,udp)) -> REJECT-NO-DROP = REJECT\n" +
				"USER-AGENT,curl*,Proxy: 不支持按 User-Agent 匹配\nFINAL,Proxy,dns-failed: MATCH 在列表的末尾，请直接修改它的出口\n"},
		{"Quantumult X", "host-suffix, a.com, direct\nhost, b.com, reject-200\nip6-cidr, 2001:db8::/32, proxy\nip-cidr, 1.2.3.4, proxy\n",
			"DOMAIN-SUFFIX,a.com -> direct = DIRECT\nDOMAIN,b.com -> reject-200 = REJECT\nIP-CIDR6,2001:db8::/32 -> proxy\nIP-CIDR,1.2.3.4/32 -> proxy\n"},
		{"without a type", "a.com\n*.b.com\nhttps://c.com:8443/x?y\nd.com:443\n10.0.0.0/8\n[2001:db8::1]\nfoo.exe\n||e.com^\nfull:f.com\n0.0.0.0 g.com\nhello world\nhello\n",
			"DOMAIN-SUFFIX,a.com\nDOMAIN-SUFFIX,b.com\nDOMAIN-SUFFIX,c.com\nDOMAIN-SUFFIX,d.com\nIP-CIDR,10.0.0.0/8\nIP-CIDR6,2001:db8::1/128\nPROCESS-NAME,foo.exe\nDOMAIN-SUFFIX,e.com\nDOMAIN,f.com\nDOMAIN,g.com\n" +
				"hello world: 不是域名、IP 段或规则\nhello: 不是域名、IP 段或规则\n"},
		{"quotes", "'DOMAIN,a.com,P',\n\"DOMAIN,b.com,P\"\n", "DOMAIN,a.com -> P\nDOMAIN,b.com -> P\n"},
		{"full-width commas", "DOMAIN，a.com，代理", "DOMAIN,a.com -> 代理\n"},
		{"the dots of an input method", "a。com\n１。１。１。１\n10。0。0。0／8 # 公司。\nhttps：／／b。com／x\nc。com、d。com\nDOMAIN，e。com，代理\nDOMAIN,例子。中国,HK｜BGP\nDOMAIN-SUFFIX,f。com,HK｜BGP\nRULE-SET,A｜B,P\n国内直接连接。其他的走代理。\n",
			"DOMAIN-SUFFIX,a.com\nIP-CIDR,1.1.1.1/32\nIP-CIDR,10.0.0.0/8 # 公司。\nDOMAIN-SUFFIX,b.com\nDOMAIN-SUFFIX,c.com\nDOMAIN-SUFFIX,d.com\nDOMAIN,e.com -> 代理\nDOMAIN,例子。中国 -> HK｜BGP\nDOMAIN-SUFFIX,f.com -> HK｜BGP\nRULE-SET,A｜B -> P\n国内直接连接。其他的走代理。: 不是域名、IP 段或规则\n"},

		// What Mihomo takes stays as it is written.
		{"as written", "domain-suffix,Example.COM,P\nDOMAIN,例子.测试,P\nIP-CIDR,2001:db8::/32,P,src\nPROCESS-NAME,a b.exe,P\nRULE-SET,ads,P\n",
			"DOMAIN-SUFFIX,Example.COM -> P\nDOMAIN,例子.测试 -> P\nIP-CIDR,2001:db8::/32,src -> P\nPROCESS-NAME,a b.exe -> P\nRULE-SET,ads -> P\n"},
		{"but not what never matches", "DOMAIN-SUFFIX,.a.com,P\nDOMAIN,a b,P\nIP-CIDR,10.0.,P\nDOMAIN,,P\nFOO,a,P\n",
			"DOMAIN-SUFFIX,a.com -> P\nDOMAIN,a b,P: 不是有效的域名\nIP-CIDR,10.0.,P: 不是有效的 IP 段\nDOMAIN,,P: 缺少匹配内容\nFOO,a,P: 未知规则类型 FOO\n"},
		{"several on a line", "a.com b.com # 公司\nDOMAIN,c.com,DIRECT DOMAIN,d.com,P FOO\n- GEOIP,CN,DIRECT - DOMAIN,e.com,P\nDOMAIN,f.com,P DOMAIN,g h,P\n",
			"DOMAIN-SUFFIX,a.com # 公司\nDOMAIN-SUFFIX,b.com # 公司\nDOMAIN,c.com -> DIRECT\nDOMAIN,d.com -> P FOO\nGEOIP,CN -> DIRECT\nDOMAIN,e.com -> P\nDOMAIN,f.com,P DOMAIN,g h,P: 无法识别规则末尾的 g h\n"},
		{"more than a rule has", "DOMAIN,a.com,P,no-resolve,extended-matching,x=y\nDOMAIN,b.com,P,c.com\nAND,((DOMAIN,a.com),(NETWORK,udp)),P,pre-matching\nNOT,((GEOIP,CN)),P,x\na.com,P\n1.1.1.1-1.1.1.9\n",
			"DOMAIN,a.com,no-resolve -> P\nAND,((DOMAIN,a.com),(NETWORK,udp)) -> P\nDOMAIN,b.com,P,c.com: 无法识别规则末尾的 c.com\nNOT,((GEOIP,CN)),P,x: 无法识别规则末尾的 x\na.com,P: a.com 前面缺少规则类型，如 DOMAIN-SUFFIX\n1.1.1.1-1.1.1.9: 不支持 IP 范围，请写成 IP 段，如 192.0.2.0/24\n"},
		{"V2Ray", "geosite:cn\ngeoip:cn\ndomain:a.com\nfull:b.com\n", "GEOSITE,cn\nGEOIP,cn\nDOMAIN-SUFFIX,a.com\nDOMAIN,b.com\n"},
		{"where the outbound is", "AND,((DOMAIN,a.com),(NETWORK,udp)),香港 (IPLC)\nNOT,((GEOIP,CN)),(HK) 1\nAND,(DOMAIN,a.com),(NETWORK,udp),P\nDOMAIN-REGEX,^ad{1,2}\\.,HK (1)\nDOMAIN-REGEX,^ad{1,2}\nOR,((DOMAIN,a.com),(DOMAIN,b.com))\n",
			"AND,((DOMAIN,a.com),(NETWORK,udp)) -> 香港 (IPLC)\nNOT,((GEOIP,CN)) -> (HK) 1\nAND,(DOMAIN,a.com),(NETWORK,udp) -> P\nDOMAIN-REGEX,^ad{1,2}\\. -> HK (1)\nDOMAIN-REGEX,^ad{1,2}\nOR,((DOMAIN,a.com),(DOMAIN,b.com))\n"},
		{"nothing", "\n \n# x\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) { diff(t, rulesIn(tc.text), tc.want) })
	}
}
