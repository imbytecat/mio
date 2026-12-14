package test

import (
	"slices"
	"testing"

	"github.com/imbytecat/mio/internal/engine"
	"github.com/imbytecat/mio/test/fixtures"
)

func fixtureRules(t *testing.T, d *engine.Document, network fixtures.Network) *engine.Rules {
	t.Helper()
	bodies := map[string]string{}
	for _, set := range d.RuleSets {
		if set.URL != "" {
			bodies[set.Name] = network[set.URL].Body
		}
	}
	rules, err := engine.BuildRules(d, bodies, 100)
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

func TestRenderedRuleParity(t *testing.T) {
	d, network := loadFixture(t)
	rules := fixtureRules(t, d, network)
	var expected struct{ Rules []string }
	readGolden(t, "rules", &expected)
	if !slices.Equal(expected.Rules, rules.Lines()) {
		for i, line := range rules.Lines() {
			if i >= len(expected.Rules) || line != expected.Rules[i] {
				t.Fatalf("first mismatch at rule %d: %s", i+1, line)
			}
		}
		t.Fatalf("rendered %d rules, expected %d", len(rules.Lines()), len(expected.Rules))
	}
	offline, err := engine.BuildRules(d, nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, want := range d.Expectations {
		if want.Upstream {
			continue
		}
		count++
		target := ""
		if want.Target != nil {
			target = *want.Target
		}
		actual := offline.Resolve(want.Host)
		if actual.Target != target || actual.Uncertain {
			t.Errorf("%s got %q (uncertain %t), want %q", want.Host, actual.Target, actual.Uncertain, target)
		}
	}
	if count == 0 || len(expected.Rules) == 0 {
		t.Fatal("missing expectations")
	}
	t.Logf("matched %d golden lines and %d local expectations", len(expected.Rules), count)
}
