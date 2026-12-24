package rule

import (
	"net/netip"
	"slices"
	"testing"
)

func TestMatches(t *testing.T) {
	for _, c := range []struct {
		typ, value string
		yes, not   []string
	}{
		{Domain, "a.com", []string{"a.com"}, []string{"www.a.com", "b.com", ""}},
		{DomainSuffix, "a.com", []string{"a.com", "www.a.com"}, []string{"ba.com", "com", ""}},
		{DomainKeyword, "goo", []string{"goo", "www.google.com"}, []string{"go.com", ""}},
		{DomainWildcard, "*.a.com", []string{"x.a.com", "x.y.a.com", ".a.com"}, []string{"a.com", "x.a.com.cn"}},
		{DomainWildcard, "a*b*c", []string{"abc", "axbxbxc", "abcbc"}, []string{"ab", "abcd", "xabc"}},
		{DomainWildcard, "cdn?.a.com", []string{"cdn1.a.com"}, []string{"cdn.a.com", "cdn12.a.com"}},
		{DomainWildcard, "*", []string{"a", ""}, nil},
		{DomainPattern, "*.a.com", []string{"x.a.com"}, []string{"x.y.a.com", "a.com", ".a.com"}},
		{DomainPattern, "+.*.a.com", []string{"x.a.com", "y.x.a.com"}, []string{"a.com"}},
		{DomainPattern, ".a.com", []string{"x.a.com", "y.x.a.com"}, []string{"a.com", "ba.com"}},
		{DomainPattern, "a.*.com", []string{"a.b.com"}, []string{"a.com", "a.b.c.com", "b.b.com", "x.a.b.com"}},
		{DomainRegex, `^ad\d+\.(?!good)`, []string{"AD1.bad.com", "ad22.x"}, []string{"ad1.good.com", "ad.com"}},
		{DomainRegex, `(`, nil, []string{"a.com", ""}},
	} {
		r := Rule{Type: c.typ, Value: c.value}
		for _, host := range c.yes {
			if !r.Matches(Query{Host: host}) {
				t.Errorf("%s does not match %q", r, host)
			}
		}
		for _, host := range c.not {
			if r.Matches(Query{Host: host}) {
				t.Errorf("%s matches %q", r, host)
			}
		}
	}
	for _, c := range []struct {
		typ, value string
		yes, not   []string
	}{
		{IPCIDR, "10.0.0.0/8", []string{"10.1.2.3", "::ffff:10.1.2.3"}, []string{"11.0.0.1", "2001:db8::1"}},
		{IPCIDR, "2001:db8::/32", []string{"2001:db8::1"}, []string{"2001:db9::1", "10.0.0.1"}},
		{"IP-SUFFIX", "0.0.0.1/8", []string{"10.2.3.1"}, []string{"10.2.3.2", "::1"}},
		{"IP-SUFFIX", "0.0.1.1/12", []string{"10.2.241.1", "10.2.1.1"}, []string{"10.2.2.1"}},
		{"IP-SUFFIX", "::1:1/20", []string{"2001:db8::51:1"}, []string{"2001:db8::52:1"}},
	} {
		r := Rule{Type: c.typ, Value: c.value}
		for _, ip := range c.yes {
			if !r.Matches(Query{IP: netip.MustParseAddr(ip)}) {
				t.Errorf("%s does not match %s", r, ip)
			}
		}
		for _, ip := range c.not {
			if r.Matches(Query{IP: netip.MustParseAddr(ip)}) {
				t.Errorf("%s matches %s", r, ip)
			}
		}
		if r.Matches(Query{Host: "a.com"}) {
			t.Errorf("%s matches without an address", r)
		}
	}
	ports := Rule{Type: DstPort, Value: "80/443,9000-8000"}
	for port, want := range map[uint16]bool{80: true, 443: true, 8000: true, 8500: true, 9000: true, 81: false, 9001: false, 0: false} {
		if ports.Matches(Query{Port: port}) != want {
			t.Errorf("%s: port %d", ports, port)
		}
	}
	if r := (Rule{Type: Network, Value: "UDP"}); !r.Matches(Query{Network: "udp"}) || r.Matches(Query{Network: "tcp"}) {
		t.Error(r)
	}
	// What a query does not say never matches.
	for _, r := range []Rule{{Type: ProcessName, Value: "curl"}, {Type: "GEOIP", Value: "cn"}, {Type: And}, {Type: SrcPort, Value: "0"}} {
		if r.Matches(Query{Host: "curl"}) {
			t.Errorf("%s matches", r)
		}
	}
}

func TestRanges(t *testing.T) {
	for value, want := range map[string][]Range{
		"80":                 {{80, 80}},
		"80/443":             {{80, 80}, {443, 443}},
		"80, 443 , 1-3":      {{80, 80}, {443, 443}, {1, 3}},
		"9000-8000":          {{8000, 9000}},
		"[80]/[90-100]":      {{80, 80}, {90, 100}},
		"":                   nil,
		"/":                  nil,
		"a":                  nil,
		"80/a":               nil,
		"80-":                nil,
		"-80":                nil,
		"1-2-3":              nil,
		"4294967295":         {{4294967295, 4294967295}},
		"4294967296":         nil,
		"99999999999999-100": nil,
	} {
		if got, ok := Ranges(value); !slices.Equal(got, want) || ok != (want != nil) {
			t.Errorf("%q: %v %v, want %v", value, got, ok, want)
		}
	}
}
