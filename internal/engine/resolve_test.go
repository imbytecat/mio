package engine

import (
	"slices"
	"testing"
)

func TestOverrideScopeAndExpiry(t *testing.T) {
	d := Document{
		Sections: []Section{
			{Name: "Protected", BeforeOverrides: true, Routes: []Route{{Set: "local", Target: "DIRECT"}}},
			{Name: "Block", BeforeOverrides: true, Routes: []Route{{Set: "block", Target: "REJECT"}}},
			{Name: "Services", Routes: []Route{{Set: "remote", Target: "Games"}}},
		},
		RuleSets: []RuleSet{
			{Name: "local", Rules: "DOMAIN,home.demo.example"},
			{Name: "block", Rules: "DOMAIN,ads.demo.example"},
			{Name: "remote", URL: "https://rules.example", Format: "domain"},
		},
		Overrides: []Override{
			{Host: "demo.example", Target: "Proxy", IncludeSubdomains: true},
			{Host: "dl.demo.example", Target: "DIRECT", ExpiresAt: 101},
		},
		Fallback: Fallback{China: "CN", Other: "Proxy"},
	}
	r, err := BuildRules(&d, map[string]string{"remote": "+.demo.example\n+.game.example"}, 100)
	if err != nil {
		t.Fatal(err)
	}
	for host, target := range map[string]string{"home.demo.example": "DIRECT", "ads.demo.example": "REJECT", "DL.DEMO.EXAMPLE": "DIRECT", "other.dl.demo.example": "Proxy", "demo.example": "Proxy", "notdemo.example": "", "game.example": "Games"} {
		if got := r.Resolve(host); got.Target != target || len(got.Missing) != 0 {
			t.Errorf("%s got %+v, want %q", host, got, target)
		}
	}
	if r.Resolve("ads.demo.example").Override != nil || r.Resolve("dl.demo.example").Override == nil {
		t.Fatal("wrong exception source")
	}
	expired, err := BuildRules(&d, nil, 101)
	if err != nil {
		t.Fatal(err)
	}
	if result := expired.Resolve("dl.demo.example"); result.Target != "Proxy" || !slices.Equal(result.Missing, []string{"remote"}) || result.Fallback != d.Fallback {
		t.Fatalf("expired: %+v", result)
	}
	if slices.Contains(expired.Lines(), "DOMAIN,dl.demo.example,DIRECT") || d.Overrides[0].Host != "demo.example" {
		t.Fatal("expired rule rendered or input mutated")
	}
}

func TestOrderedHostReplay(t *testing.T) {
	for _, tc := range []struct {
		text, target string
		uncertain    bool
	}{
		{"DOMAIN-SUFFIX,example", "A", false},
		{"DOMAIN-KEYWORD,host", "A", false},
		{"DOMAIN-REGEX,^host[.]example$", "A", false},
		{"AND,((NETWORK,UDP),(GEOSITE,CN))", "B", false},
		{"OR,((GEOSITE,CN),(DOMAIN-SUFFIX,Example))", "A", false},
		{"AND,((DST-PORT,443),(NETWORK,TCP))", "B", true},
		{"NOT,((GEOSITE,CN))", "B", true},
		{"IP-CIDR,203.0.113.0/24", "B", false},
	} {
		d := Document{Sections: []Section{{Name: "Test", Routes: []Route{{Set: "a", Target: "A"}, {Set: "b", Target: "B"}}}}, RuleSets: []RuleSet{{Name: "a", Rules: tc.text}, {Name: "b", Rules: "DOMAIN,host.example"}}}
		r, err := BuildRules(&d, nil, 10)
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Resolve("host.example"); got.Target != tc.target || got.Uncertain != tc.uncertain {
			t.Errorf("%s: %+v", tc.text, got)
		}
	}
}

func TestPassResumesMatching(t *testing.T) {
	d := Document{Sections: []Section{{Routes: []Route{
		{Rule: "DOMAIN,office.example", Target: "PASS"},
		{Rule: "DOMAIN-SUFFIX,example", Target: "PASS"},
		{Rule: "DOMAIN-KEYWORD,office", Target: "PASS"},
		{Rule: "DOMAIN,office.example", Target: "DIRECT"},
	}}}, Fallback: Fallback{China: "DIRECT", Other: "REJECT"}}
	r, err := BuildRules(&d, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Resolve("office.example"); got.Target != "DIRECT" || got.Rule != "DOMAIN,office.example,DIRECT" || got.Uncertain {
		t.Fatal(got)
	}
	if got := r.Resolve("else.example"); got.Target != "" || got.Fallback.Other != "REJECT" {
		t.Fatal(got)
	}
	if r.Lines()[0] != "DOMAIN,office.example,PASS" {
		t.Fatal("PASS lost in generated rules")
	}
}

func TestNormalizeHost(t *testing.T) {
	for raw, want := range map[string]string{" https://NEWS.example/one?test=abc ": "news.example", "host.example:443": "host.example", "localhost": "localhost", "trailing.example.": "trailing.example", "例子.example": "xn--fsqu00a.example"} {
		if got, err := NormalizeHost(raw); err != nil || got != want {
			t.Errorf("got %q %v, want %q", got, err, want)
		}
	}
	for _, bad := range []string{"", "   ", "https://", "203.0.113.3", "[::1]", "a b.example", "exa$mple.com", "x..example"} {
		if _, err := NormalizeHost(bad); err == nil {
			t.Errorf("accepted invalid domain %q", bad)
		}
	}
}
