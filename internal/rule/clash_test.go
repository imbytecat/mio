package rule

import (
	"strings"
	"testing"
)

func TestSplit(t *testing.T) {
	for line, want := range map[string]string{
		"DOMAIN,a.com,Proxy":                       "DOMAIN|a.com|Proxy|",
		" domain-suffix , a.com , My Proxy , x ":   "DOMAIN-SUFFIX|a.com|My Proxy|x",
		"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve,src": "IP-CIDR|10.0.0.0/8|DIRECT|no-resolve;src",
		"MATCH,Proxy":                              "MATCH||Proxy|",
		"MATCH":                                    "MATCH|||",
		"":                                         "|||",
		"DOMAIN,a.com":                             "DOMAIN|a.com||",
		"AND,((DOMAIN,a.com),(DST-PORT,443)),Proxy":     "AND|((DOMAIN,a.com),(DST-PORT,443))|Proxy|",
		"DOMAIN-REGEX,^a{1,2}$,Proxy":                   "DOMAIN-REGEX|^a{1,2}$|Proxy|",
		"PROCESS-PATH-REGEX,^/a,b$,Proxy":               "PROCESS-PATH-REGEX|^/a,b$|Proxy|",
		"SUB-RULE,(DOMAIN,a.com),sub":                   "SUB-RULE|(DOMAIN,a.com)|sub|",
		"NOT,((AND,((DOMAIN,a.com),(NETWORK,udp)))),No": "NOT|((AND,((DOMAIN,a.com),(NETWORK,udp))))|No|",
	} {
		typ, value, to, options := Split(line, true)
		if got := strings.Join([]string{typ, value, to, strings.Join(options, ";")}, "|"); got != want {
			t.Errorf("%q: got %s, want %s", line, got, want)
		}
	}
	// Inside a condition, everything behind the value is an option.
	typ, value, to, options := Split("IP-CIDR,10.0.0.0/8,no-resolve", false)
	if typ != "IP-CIDR" || value != "10.0.0.0/8" || to != "" || strings.Join(options, ";") != "no-resolve" {
		t.Errorf("condition: %s %s %q %v", typ, value, to, options)
	}
}

func TestInASCII(t *testing.T) {
	for line, want := range map[string]string{
		"DOMAIN,a.com,节点选择":                                   "DOMAIN,a.com,节点选择",
		" Domain , a.com , 节点选择 ":                             " Domain , a.com , 节点选择 ",
		"DOMAIN-SUFFIX,例子.中国,节点选择":                            "DOMAIN-SUFFIX,xn--fsqu00a.xn--fiqs8s,节点选择",
		"DOMAIN-WILDCARD,*.例子.中国,P":                           "DOMAIN-WILDCARD,*.xn--fsqu00a.xn--fiqs8s,P",
		"DOMAIN-KEYWORD,例子,P":                                 "DOMAIN-KEYWORD,例子,P",
		"RULE-SET,广告,REJECT":                                  "RULE-SET,广告,REJECT",
		"AND,((DOMAIN-SUFFIX,例子.中国),(NETWORK,udp)),节点选择":      "AND,((DOMAIN-SUFFIX,xn--fsqu00a.xn--fiqs8s),(NETWORK,udp)),节点选择",
		"NOT,((OR,((DOMAIN,例子.中国),(GEOIP,CN,no-resolve)))),P": "NOT,((OR,((DOMAIN,xn--fsqu00a.xn--fiqs8s),(GEOIP,CN,no-resolve)))),P",
		"OR,(DOMAIN,a.com),(RULE-SET,广告),节点选择":                "OR,((DOMAIN,a.com),(RULE-SET,广告)),节点选择",
		"AND,((DOMAIN,a.com),(NETWORK,udp)),节点选择":             "AND,((DOMAIN,a.com),(NETWORK,udp)),节点选择",
	} {
		got := InASCII(line, true)
		if got != want {
			t.Errorf("%q: %s, want %s", line, got, want)
		}
		// It says the same as before.
		typ, value, to, options := Split(line, true)
		a, _ := Condition(typ, value, options)
		typ, value, to2, options := Split(got, true)
		if b, err := Condition(typ, value, options); err != nil || to != to2 || a.String() != b.String() {
			t.Errorf("%q: %v %s %s, was %s %s", line, err, b, to2, a, to)
		}
	}
}

// read reads a line of a config without its outbound.
func read(line string) (Rule, error) {
	typ, value, _, options := Split(line, false)
	return Condition(typ, value, options)
}

func TestCondition(t *testing.T) {
	for line, want := range map[string]string{
		"DOMAIN,Example.COM":                     "DOMAIN example.com",
		"DOMAIN-SUFFIX,例子.中国":                    "DOMAIN-SUFFIX xn--fsqu00a.xn--fiqs8s",
		"DOMAIN-KEYWORD,GooGle":                  "DOMAIN-KEYWORD google",
		"DOMAIN-WILDCARD,*.A?.com":               "DOMAIN-WILDCARD *.a?.com",
		"DOMAIN-REGEX,^A{1,2}$":                  "DOMAIN-REGEX ^A{1,2}$",
		"IP-CIDR6,2001:db8::/32,no-resolve":      "IP-CIDR 2001:db8::/32 no-resolve",
		"IP-CIDR,10.0.0.0/8,src":                 "SRC-IP-CIDR 10.0.0.0/8",
		"GEOIP,CN,src":                           "SRC-GEOIP CN",
		"RULE-SET,lan,src":                       "SRC-RULE-SET lan",
		"RULE-SET,lan,no-resolve":                "RULE-SET lan no-resolve",
		"NETWORK,UDP":                            "NETWORK udp",
		"DST-PORT,80/443/8000-9000":              "DST-PORT 80/443/8000-9000",
		"IN-TYPE,HTTP/SOCKS":                     "IN-TYPE HTTP/SOCKS",
		"DSCP,46":                                "DSCP 46",
		"MATCH":                                  "MATCH",
		"AND,((DOMAIN,a.com),(NETWORK,UDP))":     "AND(DOMAIN a.com; NETWORK udp)",
		"OR,(DOMAIN,a.com),(DOMAIN,b.com)":       "OR(DOMAIN a.com; DOMAIN b.com)",
		"NOT,((GEOIP,CN,no-resolve))":            "NOT(GEOIP CN no-resolve)",
		"AND,((OR,((UID,0),(UID,1))),(DSCP,4))":  "AND(OR(UID 0; UID 1); DSCP 4)",
		"NOT,((DOMAIN-REGEX,^(a|b)\\.com$))":     "NOT(DOMAIN-REGEX ^(a|b)\\.com$)",
		"AND,((PROCESS-NAME,a b),(SRC-PORT,1))":  "AND(PROCESS-NAME a b; SRC-PORT 1)",
		"IP-SUFFIX,8.8.8.8/24":                   "IP-SUFFIX 8.8.8.8/24",
		"PROCESS-PATH-WILDCARD,/usr/*/curl":      "PROCESS-PATH-WILDCARD /usr/*/curl",
		"AND,((RULE-SET,a),(NOT,((MATCHX,b))))x": "!",
	} {
		r, err := read(line)
		if want == "!" {
			if err == nil {
				t.Errorf("%s: read as %s", line, show(r))
			}
			continue
		}
		if err != nil || show(r) != want {
			t.Errorf("%s: got %s %v, want %s", line, show(r), err, want)
		}
	}
}

func TestConditionErrors(t *testing.T) {
	for line, want := range map[string]string{
		"":                                      "缺少匹配内容",
		"DOMAIN":                                "缺少匹配内容",
		"DOMAIN,":                               "缺少匹配内容",
		"FOO,bar":                               "未知规则类型 FOO",
		"SUB-RULE,(DOMAIN,a.com)":               "当前不支持子规则（SUB-RULE）",
		"IP-CIDR,10.0.0.1":                      "不是有效的 IP 段",
		"IP-CIDR,10.0.0.0/33":                   "不是有效的 IP 段",
		"IP-SUFFIX,x":                           "不是有效的 IP 后缀",
		"IP-ASN,cn":                             "ASN 需要是数字",
		"DST-PORT,http":                         "端口需要是数字或范围，多个用 / 分隔",
		"DST-PORT,65536":                        "端口不能大于 65535",
		"DST-PORT,1" + strings.Repeat("/1", 28): "端口最多填写 28 个",
		"DSCP,64":                               "DSCP 不能大于 63",
		"NETWORK,icmp":                          "网络只能是 TCP 或 UDP",
		"DOMAIN-REGEX,(":                        "正则表达式有误：",
		"IN-TYPE,HTTP/FOO":                      "未知入站类型 FOO",
		"IN-USER,a//b":                          "斜杠之间缺少内容",
		"AND,DOMAIN,a.com":                      "逻辑规则的条件格式应为 ((条件1),(条件2))",
		"AND,((DOMAIN,a.com)":                   "括号不配对：缺少 )",
		"AND,(DOMAIN,a.com))":                   "括号不配对：多了 )",
		"AND,()":                                "逻辑规则至少需要一个条件",
		"AND,(())":                              "条件 \"\" 格式有误",
		"NOT,((DOMAIN,a.com),(DOMAIN,b.com))":   "NOT 只能包含一个条件",
		"AND,((MATCH),(DOMAIN,a.com))":          "逻辑规则不支持 MATCH",
		"OR,((SUB-RULE,x))":                     "逻辑规则不支持 SUB-RULE",
		"OR,((DOMAIN,a.com),(IP-CIDR,x))":       "不是有效的 IP 段",
	} {
		if r, err := read(line); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%.80s: got %s %v, want %s", line, show(r), err, want)
		}
	}
}

func TestConditionDepth(t *testing.T) {
	nested := func(depth int) string {
		return strings.Repeat("AND,((DOMAIN,a.com),(", depth) + "DOMAIN,b.com" + strings.Repeat("))", depth)
	}
	if _, err := read(nested(maxDepth)); err != nil {
		t.Error(err)
	}
	for _, depth := range []int{maxDepth + 1, 30000} {
		if _, err := read(nested(depth)); err == nil || err.Error() != "逻辑规则嵌套超过 32 层" {
			t.Errorf("%d levels: %v", depth, err)
		}
	}
}
