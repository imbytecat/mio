package rule

import (
	"strings"
	"testing"
)

// Someone who writes a list by hand may start from a file.
func TestInLines(t *testing.T) {
	for _, c := range []struct{ name, text, want string }{
		{"lines", "# 内网\n  +.a.com\n\nDOMAIN,b.com # note\n", "# 内网\n  +.a.com\n\nDOMAIN,b.com # note\n"},
		{"a payload", `# NAME: Netflix
payload:
  # 视频
  - DOMAIN-SUFFIX,fast.com
  - '+.netflix.com' # 官网
  - "DOMAIN-REGEX,^a\\.com$"

  - 10.0.0.0/8
`, `# NAME: Netflix
# 视频
DOMAIN-SUFFIX,fast.com
+.netflix.com # 官网
DOMAIN-REGEX,^a\.com$

10.0.0.0/8
`},
		{"from its first entry on", "- DOMAIN,a.com\n    - DOMAIN,b.com", "DOMAIN,a.com\nDOMAIN,b.com"},
		{"a dash too many", "- - DOMAIN,a.com\n- '- DOMAIN,b.com'", "DOMAIN,a.com\nDOMAIN,b.com"},
		{"rules of a config", "rules: # mine\n- DOMAIN,a.com,Proxy", "DOMAIN,a.com,Proxy"},
		{"a source of sing-box", `{
  "version": 3,
  // mine
  "rules": [
    {"domain_suffix": ["a.com", "b.com"], "ip_cidr": "10.0.0.0/8"},
    {"port": 443, "network": "udp"},
    {"domain": ["c.com"], "wifi_ssid": ["home"]},
  ]
}`, `DOMAIN-SUFFIX,a.com
DOMAIN-SUFFIX,b.com
IP-CIDR,10.0.0.0/8
AND,((NETWORK,udp),(DST-PORT,443))
{"domain":["c.com"],"wifi_ssid":["home"]}`},
		{"one object", `{"domain": "a.com"}`, "DOMAIN,a.com"},
		{"some of them", `{"domain": "a.com"},
{"domain": "b.com", "outbound": "direct"},`, "DOMAIN,a.com\nDOMAIN,b.com"},
		{"texts", `["DOMAIN,a.com", "+.b.com"]`, "DOMAIN,a.com\n+.b.com"},
		// A line cannot have it.
		{"a comma in a value", `{"process_path": ["/a,b"]}`, `{"process_path":["/a,b"]}`},
		{"a value like two", `{"port": 1, "process_name": ["a),(DOMAIN,b"]}`, `{"port":1,"process_name":["a),(DOMAIN,b"]}`},
		{"cut off", "{\n  \"rules\": [", "{\n  \"rules\": ["},
		{"brackets in comments", "# {HK}\n// [\"a\"]\n", "# {HK}\n// [\"a\"]\n"},
		{"several on a line", "# a.com b.com\na.com, +.b.com # 公司\nDOMAIN,c.com DOMAIN-SUFFIX,d.com,Proxy\n0.0.0.0 e.com f.com\n",
			"# a.com b.com\na.com # 公司\n+.b.com # 公司\nDOMAIN,c.com\nDOMAIN-SUFFIX,d.com,Proxy\n0.0.0.0 e.com f.com\n"},
		{"by an input method", "a。com\nDOMAIN，b。com # 公司。\n１０。０。０。０／８\n", "a.com\nDOMAIN,b。com # 公司。\n10.0.0.0/8\n"},
		{"lines of a program", "  'a.com',\n  \"b.com\", // two\n  \"c.com\", \"d.com\",\n", "a.com\nb.com # two\nc.com\nd.com\n"},
	} {
		if got := InLines(c.text); got != c.want {
			t.Errorf("%s:\n%s\nwant:\n%s", c.name, got, c.want)
		} else if again := InLines(got); again != got {
			t.Errorf("%s changes again:\n%s", c.name, again)
		}
	}
}

func TestEach(t *testing.T) {
	for line, want := range map[string]string{
		// A text that lost its line breaks.
		"DOMAIN-SUFFIX,a.com,DIRECT DOMAIN-SUFFIX,b.com,Proxy":  "DOMAIN-SUFFIX,a.com,DIRECT|DOMAIN-SUFFIX,b.com,Proxy",
		"DOMAIN,a.com,P - GEOIP,CN,DIRECT,no-resolve - MATCH,P": "DOMAIN,a.com,P|GEOIP,CN,DIRECT,no-resolve|MATCH,P",
		"DOMAIN,a.com; DOMAIN,b.com;":                           "DOMAIN,a.com|DOMAIN,b.com",
		"AND,((DOMAIN,a.com), (NETWORK,udp)),P DOMAIN,b.com,P":  "AND,((DOMAIN,a.com), (NETWORK,udp)),P|DOMAIN,b.com,P",
		"OR,(( DOMAIN,a.com),(NOT,(( DOMAIN,b.com)))),P":        "OR,(( DOMAIN,a.com),(NOT,(( DOMAIN,b.com)))),P",
		"规则： DOMAIN,a.com,P":                                    "规则：|DOMAIN,a.com,P",
		"'a.com' DOMAIN,b.com,P":                                "a.com|DOMAIN,b.com,P",
		"、 DOMAIN,a.com,P":                                      "DOMAIN,a.com,P",
		"a.com, b.com DOMAIN,c.com,P":                           "a.com|b.com|DOMAIN,c.com,P",
		"DOMAIN,a.com,香港 01 USER-AGENT,curl*,P":                 "DOMAIN,a.com,香港 01|USER-AGENT,curl*,P",
		// What stands behind the space is no rule.
		"IP-CIDR,10.0.0.0/8,US NETWORK,no-resolve": "IP-CIDR,10.0.0.0/8,US NETWORK,no-resolve",
		"PROCESS-NAME,My Host,P":                   "PROCESS-NAME,My Host,P",
		"DOMAIN,a.com,P FOO,b.com,P":               "DOMAIN,a.com,P FOO,b.com,P",
		// Names next to each other.
		"a.com b.com":                     "a.com|b.com",
		"a.com, +.b.com,10.0.0.0/8、::1 ;": "a.com|+.b.com|10.0.0.0/8|::1",
		"1.1.1.1, 8.8.8.8":                "1.1.1.1|8.8.8.8",
		"例子.中国，*.b.com":                   "例子.中国|*.b.com",
		// As an input method writes them.
		"a。com　b．com、１。１。１。１": "a.com|b.com|1.1.1.1",
		"DOMAIN，a。com，HK｜BGP": "DOMAIN,a。com,HK｜BGP",
		"直接连接。其他的走代理。":        "直接连接。其他的走代理。",
		// Neither a line of a hosts file, nor a rule, nor a name with a space.
		"0.0.0.0 a.com b.com":   "0.0.0.0 a.com b.com",
		"a.com,DIRECT":          "a.com,DIRECT",
		"a.com @cn":             "a.com @cn",
		"Sync 1.2.exe":          "Sync 1.2.exe",
		"node.js helper.v2.exe": "node.js helper.v2.exe",
		"see a.com":             "see a.com",
		"a.com":                 "a.com",
	} {
		if got := strings.Join(each(line), "|"); got != want {
			t.Errorf("%s:\n%s\nwant:\n%s", line, got, want)
		}
	}
}

// What an object has that no list can say is told as it is of a whole file.
func TestObjectsInLines(t *testing.T) {
	list := ParsePayload([]string{
		`{"domain": ["a.com"], "wifi_ssid": ["home"]}`,
		`{"domain": ["b.com"], "action": "sniff"}`,
		`{"domain": ["c.com"], "outbound": "direct"}`,
		`{"domain": [`,
	})
	rules, skipped := shown(list)
	if got := strings.Join(rules, "\n"); got != "DOMAIN c.com" {
		t.Errorf("rules:\n%s", got)
	}
	want := `unsupported: 不支持 sing-box 的 wifi_ssid
unsupported: 分流规则只能指定出口，不支持 sing-box 的动作 sniff
invalid: 不是完整的 JSON`
	if got := strings.Join(skipped, "\n"); got != want {
		t.Errorf("skipped:\n%s\nwant:\n%s", got, want)
	}
}
