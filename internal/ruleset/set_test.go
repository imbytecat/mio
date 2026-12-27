package ruleset

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/rule"
)

// texts are the rules of a set as Clash writes them.
func texts(s *Set) []string {
	out := make([]string, len(s.Rules))
	for i, r := range s.Rules {
		out[i] = r.String()
	}
	return out
}

func reasons(s *Set) []string {
	out := make([]string, len(s.Skipped))
	for i, sk := range s.Skipped {
		out[i] = sk.Kind + ": " + sk.Reason
	}
	return out
}

func TestRead(t *testing.T) {
	for _, c := range []struct {
		name, body, format  string
		want, skipped       []string
		resolves, has, only bool
	}{
		{"Surge", `# NAME: Netflix
DOMAIN,netflix.com
DOMAIN-SUFFIX,nflxvideo.net
DOMAIN-KEYWORD,netflixdnstest
IP-CIDR,23.246.0.0/18,no-resolve
IP-CIDR6,2a00:86c0::/32,no-resolve
USER-AGENT,Argo*
PROCESS-NAME,Netflix
DEST-PORT,8443
SRC-IP,192.168.1.2
PROTOCOL,UDP
PROTOCOL,QUIC
AND,((DOMAIN-SUFFIX,a.com),(DEST-PORT,443)),REJECT
OR,((DOMAIN,b.com),(URL-REGEX,^http://b)),REJECT
RULE-SET,https://example.com/x.list,Proxy
DOMAIN,netflix.com,Proxy
FINAL,DIRECT
`, "Surge", []string{
			"DOMAIN,netflix.com", "DOMAIN-SUFFIX,nflxvideo.net", "DOMAIN-KEYWORD,netflixdnstest",
			"IP-CIDR,23.246.0.0/18,no-resolve", "IP-CIDR6,2a00:86c0::/32,no-resolve", "PROCESS-NAME,Netflix",
			"DST-PORT,8443", "SRC-IP-CIDR,192.168.1.2/32", "NETWORK,udp", "AND,((DOMAIN-SUFFIX,a.com),(DST-PORT,443))",
		}, []string{
			"unsupported: 不支持按 User-Agent 匹配",
			"unsupported: 规则只能区分 TCP 和 UDP，不支持按其他协议匹配",
			"unsupported: 逻辑规则中的条件：不支持按网址匹配",
			"unsupported: 规则集中不能使用其他规则集",
			"ignored: 和前面的条目重复",
			"unsupported: 规则集中不能有默认规则（MATCH、FINAL）",
		}, false, true, false},
		// ".example.com" of Surge includes example.com, and that of Clash
		// does not.
		{"names of Surge", "# list\n.google.com\nexample.org.\n.cdn.*.example.net\nbad domain\n", "Surge",
			[]string{"DOMAIN-SUFFIX,google.com", "DOMAIN,example.org", `DOMAIN-REGEX,^(?:.+\.)?cdn\.[^.]+\.example\.net$`},
			[]string{"invalid: 不是域名、IP 段或规则"}, false, false, false},
		{"names of Clash", "payload:\n  - '.sub.test'\n  - '+.both.test'\n", "Mihomo",
			[]string{"DOMAIN-WILDCARD,*.sub.test", "DOMAIN-SUFFIX,both.test"}, nil, false, false, false},
		{"addresses", "1.1.1.1\n10.0.0.0/8\n2001:db8::1\n", "IP 段列表",
			[]string{"IP-CIDR,1.1.1.1/32", "IP-CIDR,10.0.0.0/8", "IP-CIDR6,2001:db8::1/128"}, nil, true, true, true},
		{"both", "10.0.0.0/8\nexample.com\n", "域名列表",
			[]string{"IP-CIDR,10.0.0.0/8", "DOMAIN,example.com"}, nil, true, true, false},
		// What tells the parts of a rule apart cannot be inside of one.
		{"signs", `{"rules": [{"process_name": ["a,b", "a(b)", " a"]}, {"process_name": "c(d", "port": 1}, {"process_name": "c(d)", "port": 1}, {"domain_regex": "^a{1,2}(b|c)$", "port": 1}]}`, "sing-box",
			[]string{"PROCESS-NAME,a(b)", "AND,((DST-PORT,1),(PROCESS-NAME,c(d)))", "AND,((DOMAIN-REGEX,^a{1,2}(b|c)$),(DST-PORT,1))"},
			[]string{
				"invalid: 匹配内容中的英文逗号、括号或首尾空格无法写进规则",
				"invalid: 匹配内容中的英文逗号、括号或首尾空格无法写进规则",
				"invalid: 匹配内容中的英文逗号、括号或首尾空格无法写进规则",
			}, false, false, false},
	} {
		set, err := Read([]byte(c.body))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := texts(set); !slices.Equal(got, c.want) || set.Format != c.format {
			t.Errorf("%s: %s\n%s\nwant %s\n%s", c.name, set.Format, strings.Join(got, "\n"), c.format, strings.Join(c.want, "\n"))
		}
		if got := reasons(set); !slices.Equal(got, c.skipped) {
			t.Errorf("%s: skipped\n%s\nwant\n%s", c.name, strings.Join(got, "\n"), strings.Join(c.skipped, "\n"))
		}
		if set.Resolves() != c.resolves || set.HasAddresses() != c.has || set.OnlyAddresses() != c.only {
			t.Errorf("%s: resolves %v, addresses %v, nothing else %v", c.name, set.Resolves(), set.HasAddresses(), set.OnlyAddresses())
		}
	}
	if _, err := Read([]byte("<html><body>login</body></html>")); err == nil || !strings.Contains(err.Error(), "网页") {
		t.Errorf("html body: %v", err)
	}
}

func TestReadLines(t *testing.T) {
	set := ReadLines([]string{"# 注释", "*.wild.test", "+.*.both.test", ".sub.test", "DOMAIN,a.test", "DOMAIN,a.test // 又一次", ""})
	if got, want := texts(set), []string{`DOMAIN-REGEX,^[^.]+\.wild\.test$`, `DOMAIN-REGEX,^(?:.+\.)?[^.]+\.both\.test$`, "DOMAIN-WILDCARD,*.sub.test", "DOMAIN,a.test"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if len(set.Skipped) != 1 || set.Skipped[0].Kind != rule.Ignored {
		t.Errorf("skipped: %+v", set.Skipped)
	}
	if empty := ReadLines([]string{"# 只有注释"}); len(empty.Rules)+len(empty.Skipped) != 0 || empty.OnlyAddresses() || empty.Resolves() {
		t.Errorf("only comments: %+v", empty)
	}
}

// Made by mihomo convert-ruleset, see package rule.
func TestReadMRS(t *testing.T) {
	for name, want := range map[string]struct {
		count int
		only  bool
	}{"domain.mrs": {5, false}, "ipcidr.mrs": {3, true}} {
		body, err := os.ReadFile("../rule/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		set, err := Read(body)
		if err != nil || set.Format != "MRS" || len(set.Rules) != want.count || len(set.Skipped) != 0 || set.OnlyAddresses() != want.only {
			t.Errorf("%s: %+v %v", name, set, err)
		}
	}
	if _, err := Read(append([]byte{0x28, 0xb5, 0x2f, 0xfd}, "garbage"...)); err == nil {
		t.Error("corrupt mrs accepted")
	}
}
