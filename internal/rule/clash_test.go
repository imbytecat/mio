package rule

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/docs"
)

// The panel has a kind for every type, and the guide tells of each.
func TestTypesAreKnown(t *testing.T) {
	src, err := os.ReadFile("../../web/src/lib/rules.ts")
	if err != nil {
		t.Fatal(err)
	}
	_, table, _ := strings.Cut(string(src), "\nconst TYPES")
	table, _, _ = strings.Cut(table, "\n}")
	var sorted []string
	for _, m := range regexp.MustCompile(`'([A-Z0-9-]+)'`).FindAllStringSubmatch(table, -1) {
		sorted = append(sorted, m[1])
	}
	slices.Sort(sorted)
	if known := slices.Sorted(maps.Keys(clashTypes)); !slices.Equal(sorted, known) {
		t.Errorf("the panel knows\n%v\nand there are\n%v", sorted, known)
	}
	for typ := range clashTypes {
		// Those with a pattern are the same with an ending.
		base := strings.TrimSuffix(strings.TrimSuffix(typ, "-REGEX"), "-WILDCARD")
		if !strings.Contains(docs.Config, "`"+typ+"`") && !strings.Contains(docs.Config, "`"+base+"`") && !strings.Contains(docs.Config, "`"+typ+",") {
			t.Errorf("the guide does not tell of %s", typ)
		}
	}
}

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
		"OR,(DOMAIN,a.com),(RULE-SET,广告),节点选择":                "OR,(DOMAIN,a.com),(RULE-SET,广告),节点选择",
		"OR,(DOMAIN,例子.中国),(RULE-SET,广告),节点选择":                "OR,((DOMAIN,xn--fsqu00a.xn--fiqs8s),(RULE-SET,广告)),节点选择",
		"AND,((DOMAIN,a.com),(NETWORK,udp)),节点选择":             "AND,((DOMAIN,a.com),(NETWORK,udp)),节点选择",
		"SUB-RULE,(DOMAIN,例子.中国),办公":                          "SUB-RULE,(DOMAIN,xn--fsqu00a.xn--fiqs8s),办公",
		"SUB-RULE,(OR,((DOMAIN,例子.中国),(NETWORK,udp))),办公":     "SUB-RULE,(OR,((DOMAIN,xn--fsqu00a.xn--fiqs8s),(NETWORK,udp))),办公",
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

func TestRewrite(t *testing.T) {
	// A set becomes two, wherever it is.
	split := func(typ, value string, options []string) (string, string, []string) {
		if typ != "RULE-SET" || value != "x" {
			return typ, value, options
		}
		rest := strings.Join(append([]string{""}, options...), ",")
		return Or, "((RULE-SET,x" + rest + "),(RULE-SET,y" + rest + "))", nil
	}
	for line, want := range map[string]string{
		"RULE-SET,x,P":                        "OR,((RULE-SET,x),(RULE-SET,y)),P",
		"RULE-SET,x,P,no-resolve":             "OR,((RULE-SET,x,no-resolve),(RULE-SET,y,no-resolve)),P",
		" RULE-SET , z , P ":                  " RULE-SET , z , P ",
		"MATCH,P":                             "MATCH,P",
		"AND,((RULE-SET,x),(DST-PORT,443)),P": "AND,((OR,((RULE-SET,x),(RULE-SET,y))),(DST-PORT,443)),P",
		"NOT,((AND,((RULE-SET,z),(RULE-SET,x,src)))),P": "NOT,((AND,((RULE-SET,z),(OR,((RULE-SET,x,src),(RULE-SET,y,src)))))),P",
		"AND,((RULE-SET,x),(DST-PORT,443),P":            "AND,((RULE-SET,x),(DST-PORT,443),P",
		"SUB-RULE,(RULE-SET,x),list":                    "SUB-RULE,(OR,((RULE-SET,x),(RULE-SET,y))),list",
		"SUB-RULE,(NOT,((RULE-SET,x))),list":            "SUB-RULE,(NOT,((OR,((RULE-SET,x),(RULE-SET,y))))),list",
		"SUB-RULE,RULE-SET,x,list":                      "SUB-RULE,RULE-SET,x,list",
	} {
		got := Rewrite(line, true, split)
		if got != want {
			t.Errorf("%s:\n%s, want\n%s", line, got, want)
		}
		typ, value, _, options := Split(got, true)
		if _, err := Condition(typ, value, options); err != nil && got != line {
			t.Errorf("%s: %v", got, err)
		}
	}
	// One without an outbound gets no comma for it.
	other := func(typ, _ string, options []string) (string, string, []string) { return typ, "z", options }
	for line, want := range map[string]string{"RULE-SET,x": "RULE-SET,z", "RULE-SET,x,,src": "RULE-SET,z,,src"} {
		if got := Rewrite(line, true, other); got != want {
			t.Errorf("%s: %s, want %s", line, got, want)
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
		"SUB-RULE,(NETWORK,UDP)":                 "NETWORK udp",
		"SUB-RULE,(AND,((UID,0),(DSCP,4)))":      "AND(UID 0; DSCP 4)",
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
		"":                                      "缺少规则类型",
		"DOMAIN":                                "缺少匹配内容",
		"DOMAIN,":                               "缺少匹配内容",
		"FOO,bar":                               "未知规则类型 FOO",
		"DEST-PORT,443":                         "未知规则类型 DEST-PORT，应为 DST-PORT",
		"FINAL":                                 "未知规则类型 FINAL，应为 MATCH",
		"USER-AGENT,curl*":                      "不支持按 User-Agent 匹配",
		"SUB-RULE,":                             "缺少匹配内容",
		"SUB-RULE,DOMAIN,a.com":                 "SUB-RULE 需要一个用括号包裹的条件",
		"SUB-RULE,(DOMAIN,a.com),(UID,0)":       "SUB-RULE 需要一个用括号包裹的条件",
		"SUB-RULE,((DOMAIN,a.com))":             "未知规则类型 (DOMAIN",
		"SUB-RULE,(MATCH)":                      "逻辑规则不支持 MATCH",
		"IP-CIDR,10.0.0.1":                      "不是有效的 IP 段",
		"IP-CIDR,10.0.0.0/33":                   "不是有效的 IP 段",
		"IP-SUFFIX,x":                           "不是有效的 IP 后缀",
		"IP-ASN,cn":                             "ASN 应为数字",
		"DST-PORT,http":                         "端口应为数字或范围，多个用 / 分隔",
		"DST-PORT,65536":                        "端口不能大于 65535",
		"DST-PORT,1" + strings.Repeat("/1", 28): "端口最多填写 28 个",
		"DSCP,64":                               "DSCP 不能大于 63",
		"NETWORK,icmp":                          "网络应为 TCP 或 UDP",
		"DOMAIN-REGEX,(":                        "正则表达式“(”有误：括号未闭合",
		"IN-TYPE,HTTP/FOO":                      "未知入站类型 FOO",
		"IN-USER,a//b":                          "斜杠之间缺少内容",
		"AND,DOMAIN,a.com":                      "逻辑规则的条件格式应为 ((条件1),(条件2))",
		"AND,((DOMAIN,a.com)":                   "括号不匹配，缺少 )",
		"AND,(DOMAIN,a.com))":                   "括号不匹配，多余 )",
		"AND,()":                                "逻辑规则至少需要一个条件",
		"AND,(())":                              "条件“”的格式有误",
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

// Clients take these and never find a connection for them.
func TestIdle(t *testing.T) {
	for line, want := range map[string]string{
		"DOMAIN,a.com":                     "",
		"DOMAIN,Example.COM":               "",
		"DOMAIN,localhost":                 "",
		"DOMAIN,_dmarc.a-1.com":            "",
		"DOMAIN,例子.中国":                     "",
		"DOMAIN-SUFFIX,cn":                 "",
		"DOMAIN-SUFFIX,163.com":            "",
		"DOMAIN-KEYWORD,.google":           "",
		"DOMAIN-KEYWORD,Google-1_":         "",
		"DOMAIN-WILDCARD,*.a?.com":         "",
		"DOMAIN-REGEX,(谷歌|google)":         "",
		"PROCESS-NAME,a b (x86).exe":       "",
		"PROCESS-PATH,/usr/bin/curl":       "",
		"RULE-SET,a/b":                     "",
		"DOMAIN,https://a.com/x":           "https://a.com/x: 不是有效的域名",
		"DOMAIN,a.com:443":                 "a.com:443: 不是有效的域名",
		"DOMAIN,a.com.":                    "a.com.: 不是有效的域名",
		"DOMAIN,*.a.com":                   "*.a.com: 不是有效的域名，匹配子域名请使用 DOMAIN-SUFFIX",
		"DOMAIN-SUFFIX,+.a.com":            "+.a.com: 无需以 +. 开头，请仅填写域名",
		"DOMAIN-SUFFIX,.a.com":             ".a.com: 无需以 . 开头，请仅填写域名",
		"DOMAIN,1.1.1.1":                   "1.1.1.1: 这是 IP 地址，请使用 IP-CIDR",
		"DOMAIN-SUFFIX,2001:db8::/32":      "2001:db8::/32: 这是 IP 地址，请使用 IP-CIDR",
		"DOMAIN-SUFFIX,1.1.1.1-1.1.1.5":    "1.1.1.1-1.1.1.5: 不是有效的域名",
		"DOMAIN-WILDCARD,*.a.com/x":        "*.a.com/x: 不是有效的域名通配符",
		"DOMAIN-KEYWORD,*google*":          "*google*: 包含通配符，请使用 DOMAIN-WILDCARD",
		"DOMAIN-KEYWORD,a/b":               "a/b: 包含域名中不会出现的字符",
		"DOMAIN-REGEX,^谷歌":                 "^谷歌: 包含中文等字符",
		"PROCESS-NAME,/usr/bin/curl":       "/usr/bin/curl: 这是路径，请使用 PROCESS-PATH",
		"OR,((DOMAIN,a.com),(DOMAIN,a b))": "a b: 不是有效的域名",
	} {
		r, err := read(line)
		if err != nil {
			t.Errorf("%s: %v", line, err)
			continue
		}
		value, why := r.Idle()
		if got := value + ": " + why; want == "" && why != "" || want != "" && !strings.HasPrefix(got, want) {
			t.Errorf("%s: got %q, want %q", line, got, want)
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
