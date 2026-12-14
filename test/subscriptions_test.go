package test

import (
	"os"
	"reflect"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/internal/engine"
	"github.com/imbytecat/mio/internal/kernel"
	"github.com/imbytecat/mio/test/fixtures"
)

func loadFixture(t *testing.T) (*engine.Document, fixtures.Network) {
	t.Helper()
	raw, network, err := fixtures.Load()
	if err != nil {
		t.Fatal(err)
	}
	d, err := engine.ReadDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	return d, network
}

func readGolden(t *testing.T, name string, dst any) {
	t.Helper()
	raw, err := fixtures.Golden.ReadFile(name + ".golden.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, dst); err != nil {
		t.Fatal(err)
	}
}

func checkSubscription(t *testing.T, name string, body []byte) {
	t.Helper()
	var want, got map[string]any
	readGolden(t, name, &want)
	readGolden(t, "rules", &want)
	if err := yaml.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, got) {
		for k, value := range want {
			if !reflect.DeepEqual(value, got[k]) {
				t.Errorf("%s: different %s", name, k)
			}
		}
		t.Fatalf("%s: configuration differs from golden", name)
	}
}

func TestSubscriptionParity(t *testing.T) {
	d, network := loadFixture(t)
	batches := map[string][]engine.Node{}
	for _, s := range d.Sources {
		url, err := engine.SourceURL(s)
		if err != nil {
			t.Fatal(err)
		}
		nodes, skipped, err := engine.Nodes(s, network[url].Body)
		if err != nil || skipped != 0 {
			t.Fatalf("%s: %v skipped=%d", s.Name, err, skipped)
		}
		batches[s.Name] = nodes
	}
	rules := fixtureRules(t, d, network)
	k, err := kernel.Open(os.Getenv("MIO_TEST_KERNEL"), "../.cache")
	if err != nil {
		t.Fatal(err)
	}
	for _, sub := range d.Subscriptions {
		t.Run(sub.Name, func(t *testing.T) {
			body, err := engine.Compose(d, sub, batches, rules.Lines())
			if err != nil {
				t.Fatal(err)
			}
			checkSubscription(t, sub.Name, body)
			if k != nil {
				if err := k.Check(t.Context(), body); err != nil {
					t.Fatal(err)
				}
				t.Logf("Mihomo %s accepted %s", k.Version(), sub.Name)
			}
		})
	}
}
