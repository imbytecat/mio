package engine

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/metacubex/mihomo/constant"
	P "github.com/metacubex/mihomo/constant/provider"
	"github.com/metacubex/mihomo/rules"
	"github.com/metacubex/mihomo/rules/common"
	"github.com/metacubex/mihomo/rules/provider"
	"go.yaml.in/yaml/v3"
)

func TestProviderDomainBoundaries(t *testing.T) {
	hosts := []string{"example.com", "B.example.com", "a.b.example.com", "x.a.b.example.com", "c.b.example.com", "otherexample.com", "a.exampleXcom", "a.example.com.test"}
	for _, tc := range []struct {
		pattern string
		hits    []int
	}{
		{"example.com", []int{0}},
		{".example.com", []int{1, 2, 3, 4}},
		{"+.example.com", []int{0, 1, 2, 3, 4}},
		{"*.example.com", []int{1}},
		{"*.*.example.com", []int{2, 4}},
		{"a.*.example.com", []int{2}},
		{"+.a.*.example.com", []int{2, 3}},
	} {
		native := provider.NewInlineProvider("test", P.Domain, []string{tc.pattern}, nil)
		for format, body := range map[string]string{"domain": tc.pattern, "clash-domain": "payload: ['" + tc.pattern + "']"} {
			t.Run(format+"/"+tc.pattern, func(t *testing.T) {
				d := Document{
					RuleSets: []RuleSet{{Name: "domains", URL: "https://rules.example", Format: format}},
					Sections: []Section{{Name: "Test", Routes: []Route{{Set: "domains", Target: "Proxy"}}}},
				}
				index, err := BuildRules(&d, map[string]string{"domains": body}, 0)
				if err != nil {
					t.Fatal(err)
				}
				kind, value, target, params := common.ParseRulePayload(index.Lines()[0], true)
				rule, err := rules.ParseRule(kind, value, target, params, nil)
				if err != nil {
					t.Fatal(err)
				}
				for i, host := range hosts {
					m := &constant.Metadata{Host: host}
					want := slices.Contains(tc.hits, i)
					original := native.Match(m, constant.RuleMatchHelper{})
					device, _ := rule.Match(m, constant.RuleMatchHelper{})
					got := index.Resolve(host)
					if original != want || device != want || (got.Target == "Proxy") != want || got.Uncertain {
						t.Errorf("%s: provider=%t rendered=%t replay=%+v want=%t", host, original, device, got, want)
					}
				}
			})
		}
	}
}

func makeMRS(t *testing.T, behavior P.RuleBehavior, text string) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := provider.ConvertToMrs([]byte(text), behavior, P.TextRule, &b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestMRSSnapshotSharing(t *testing.T) {
	d := Document{
		RuleSets: []RuleSet{
			{Name: "domains", Format: "mrs-domain", URL: "https://rules.example/private"},
			{Name: "nets", Format: "mrs-ipcidr", URL: "https://rules.example/private"},
		},
		Sections: []Section{{Name: "Test", Routes: []Route{{Set: "domains", Target: "Proxy"}, {Set: "nets", Target: "DIRECT"}}}},
	}
	bodies := map[string]string{}
	for i, tc := range []struct {
		behavior P.RuleBehavior
		text     string
		want     []string
	}{
		{P.Domain, "example.com\n.example.com\n.only.test\n*.one.test\n*.*.two.test\n例子.example\nEXACT.example\n+.suffix.example",
			[]string{"+.example.com", ".only.test", "*.one.test", "*.*.two.test", "例子.example", "exact.example", "+.suffix.example"}},
		{P.IPCIDR, "192.0.2.0/25\n192.0.2.128/26\n2001:db8::/33\n2001:db8:8000::/33",
			[]string{"192.0.2.0/25", "192.0.2.128/26", "2001:db8::/32"}},
	} {
		set := d.RuleSets[i]
		body, err := DecodeRuleBody(set.Format, makeMRS(t, tc.behavior, tc.text))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
		slices.Sort(lines)
		slices.Sort(tc.want)
		if !slices.Equal(lines, tc.want) {
			t.Fatalf("%s snapshot %q, want %q", set.Format, lines, tc.want)
		}
		if n, err := RuleCount(set, body); err != nil || n != len(tc.want) {
			t.Fatalf("%s count %d: %v", set.Format, n, err)
		}
		bodies[set.Name] = body
		shared, err := RuleProvider(set, body)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct{ Payload []string }
		if err := yaml.Unmarshal(shared, &doc); err != nil {
			t.Fatal(err)
		}
		kernel := provider.NewInlineProvider(set.Name, P.Classical, doc.Payload, rules.ParseRule)
		if tc.behavior == P.Domain {
			for host, want := range map[string]bool{"example.com": true, "sub.example.com": true, "only.test": false, "sub.only.test": true, "a.one.test": true, "a.b.one.test": false, "a.b.two.test": true} {
				if kernel.Match(&constant.Metadata{Host: host}, constant.RuleMatchHelper{}) != want {
					t.Errorf("shared provider mismatched %s", host)
				}
			}
		} else {
			want := []string{"IP-CIDR,192.0.2.0/25,no-resolve", "IP-CIDR,192.0.2.128/26,no-resolve", "IP-CIDR6,2001:db8::/32,no-resolve"}
			if !slices.Equal(doc.Payload, want) || !kernel.Match(&constant.Metadata{DstIP: netip.MustParseAddr("2001:db8::1")}, constant.RuleMatchHelper{}) {
				t.Errorf("shared prefixes %q", doc.Payload)
			}
		}
	}
	index, err := BuildRules(&d, bodies, 0)
	if err != nil {
		t.Fatal(err)
	}
	data, err := Template(&d, bodies)
	if err != nil || bytes.Contains(data, []byte("private")) {
		t.Fatalf("template contains upstream address or failed: %v", err)
	}
	var local Document
	if err := ApplyTemplate(&local, data); err != nil {
		t.Fatal(err)
	}
	replay, err := BuildRules(&local, nil, 0)
	if err != nil || !slices.Equal(replay.Lines(), index.Lines()) {
		t.Fatalf("template changed rendered rules: %v", err)
	}
	for host, want := range map[string]string{"a.b.two.test": "Proxy", "a.two.test": "", "only.test": "", "a.b.only.test": "Proxy"} {
		if got := replay.Resolve(host); got.Target != want || got.Uncertain || got.Rule != index.Resolve(host).Rule {
			t.Errorf("template replay for %s: %+v", host, got)
		}
	}
}

func TestRejectMalformedMRS(t *testing.T) {
	bad := func(format string, raw []byte) {
		t.Helper()
		if body, err := DecodeRuleBody(format, raw); err == nil || body != "" || strings.Contains(err.Error(), "private") {
			t.Errorf("%s accepted malformed data or exposed its contents: %v", format, err)
		}
	}
	domain := makeMRS(t, P.Domain, "a.example")
	bad("mrs-domain", []byte("https://private.example"))
	bad("mrs-domain", domain[:len(domain)-1])
	bad("mrs-ipcidr", domain)
	decoder, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	defer decoder.Close()
	encoder, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	defer encoder.Close()
	for format, raw := range map[string][]byte{"mrs-domain": domain, "mrs-ipcidr": makeMRS(t, P.IPCIDR, "192.0.2.0/24")} {
		data, err := decoder.DecodeAll(raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		bad(format, encoder.EncodeAll(data[:len(data)-1], nil))
		bad(format, encoder.EncodeAll(append(slices.Clone(data), 0), nil))
		// Header count, extension length and first vector length. Both
		// bitmaps in this small domain fixture occupy one 64-bit word.
		offsets := []int{5, 13, 22}
		if format == "mrs-domain" {
			offsets = append(offsets, 38, 54)
		}
		for _, offset := range offsets {
			corrupt := slices.Clone(data)
			binary.BigEndian.PutUint64(corrupt[offset:], 1<<62)
			bad(format, encoder.EncodeAll(corrupt, nil))
		}
		if format == "mrs-domain" {
			corrupt := slices.Clone(data)
			clear(corrupt[46:54]) // missing child delimiters
			bad(format, encoder.EncodeAll(corrupt, nil))
			data[len(data)-1] = '\n'
		} else {
			data[len(data)-17], data[len(data)-1] = 255, 0 // reversed range
		}
		bad(format, encoder.EncodeAll(data, nil))
	}
}
