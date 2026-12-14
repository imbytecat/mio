package engine

import (
	"slices"
	"strings"
	"testing"
)

func TestParseRules(t *testing.T) {
	domains := []string{"DOMAIN,exact.example", "DOMAIN-SUFFIX,suffix.example"}
	prefixes := []string{"IP-CIDR,192.0.2.0/24,no-resolve", "IP-CIDR6,2001:db8::/32,no-resolve"}
	for _, test := range []struct {
		format, body string
		want         []string
	}{
		{"surge", "USER-AGENT,ignored\r\ndomain,exact.example // remark\nDOMAIN-SUFFIX,suffix.example", domains},
		{"clash-classical", "payload: ['DOMAIN,exact.example','DOMAIN-SUFFIX,suffix.example']", domains},
		{"clash-domain", "payload:\n  - exact.example\n  - '+.suffix.example'", domains},
		{"domain", "# note\nexact.example\n+.suffix.example", domains},
		{"clash-ipcidr", "payload: ['192.0.2.0/24','2001:db8::/32']", prefixes},
		{"ipcidr", "192.0.2.0/24\n2001:db8::/32", prefixes},
		{"surge", "ip-cidr, 192.0.2.0/24,NO-RESOLVE\nIP-CIDR6,2001:db8::/32", prefixes},
	} {
		t.Run(test.format, func(t *testing.T) {
			items, err := readPredicates(RuleSet{Format: test.format}, test.body)
			got := make([]string, len(items))
			for i, item := range items {
				got[i] = item.line("")
			}
			if err != nil || !slices.Equal(got, test.want) {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}

func TestNestedRulesPreserveTargetAndOptions(t *testing.T) {
	set := RuleSet{Rules: "AND,((NETWORK,TCP),(OR,((DOMAIN,a.example),(IP-CIDR,192.0.2.0/24))))\nNOT,((GEOIP,US))\nIP-ASN,12345\nDOMAIN-REGEX,^a{1,2}$"}
	items, err := readPredicates(set, "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"AND,((NETWORK,TCP),(OR,((DOMAIN,a.example),(IP-CIDR,192.0.2.0/24,no-resolve)))),Proxy", "NOT,((GEOIP,US,no-resolve)),Proxy", "IP-ASN,12345,Proxy,no-resolve", "DOMAIN-REGEX,^a{1,2}$,Proxy"}
	for i, item := range items {
		if got := item.line("Proxy"); got != want[i] {
			t.Fatalf("got %q", got)
		}
	}
}

func TestMalformedRules(t *testing.T) {
	for _, tc := range [][2]string{
		{"", "URL-REGEX,x"}, {"", "AND,((DOMAIN,a.example))"}, {"", "NOT,((DOMAIN,a.example),(NETWORK,TCP))"},
		{"", "IP-ASN,123,DIRECT"}, {"", "NETWORK,invalid"}, {"", "DOMAIN,b.example,DIRECT"}, {"", "DOMAIN-SUFFIX,+.a.example"},
		{"surge", "MATCH,REJECT"}, {"surge", "URL-REGEX,ignored"}, {"surge", "DOMAIN,foo\n<html>error"},
		{"surge", "IP-CIDR,192.0.2.0/24,no-resolve,DIRECT"}, {"surge", "IP-CIDR,192.0.2.0/24,src"},
		{"surge", "AND,((DOMAIN,a),(NETWORK,TCP)),DIRECT"}, {"ipcidr", "2001:db8::/129"},
		{"", "DOMAIN,*.example"}, {"surge", "DOMAIN-SUFFIX,.example"}, {"clash-classical", "payload: ['DOMAIN,*.example']"},
		{"domain", "a*.example"}, {"domain", "a.+.example"}, {"domain", "+..example"}, {"domain", ".a..example"},
		{"domain", "*.example,DIRECT"}, {"clash-domain", "payload: ['*.example$']"}, {"mrs-classical", "DOMAIN,a.example"},
		{"surge", "IP-CIDR,::1/128"}, {"clash-domain", "payload: [false]"}, {"clash-domain", "payload: []"},
		{"clash-classical", "rules: [x]"}, {"clash-ipcidr", "payload: [192.0.2.0/33]"}, {"other", "example"},
	} {
		if _, err := RuleCount(RuleSet{Rules: tc[1], Format: tc[0]}, tc[1]); err == nil {
			t.Errorf("accepted %q", tc)
		}
	}
	_, err := RuleCount(RuleSet{Rules: "# header\nINVALID,private.example"}, "")
	if err == nil || !strings.Contains(err.Error(), "第 2 行") || strings.Contains(err.Error(), "private.example") {
		t.Fatalf("unexpected diagnostic: %v", err)
	}
}
