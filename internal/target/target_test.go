package target

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestLookup(t *testing.T) {
	for _, id := range []string{"", "mihomo", "Mihomo"} {
		if got, ok := Lookup(id); !ok || got != Mihomo {
			t.Errorf("Lookup(%q) = %v, %v", id, got, ok)
		}
	}
	if _, ok := Lookup("surge"); ok {
		t.Error("found a target Mio does not have")
	}
}

func TestNativeSettings(t *testing.T) {
	if Default() != Mihomo {
		t.Fatal("unexpected default output")
	}
	for _, k := range []string{"dns.enhanced-mode", "dns.nameserver-policy", "dns.fake-ip-filter-mode", "tun.stack"} {
		if !slices.Contains(Mihomo.NativeSettings, k) {
			t.Errorf("missing format-specific field %q", k)
		}
	}
	for _, k := range []string{"dns.fallback-filter.geosite", "global-client-fingerprint", "proxy-groups.routing-mark", "proxy-groups.interface-name"} {
		if slices.Contains(Mihomo.NativeSettings, k) {
			t.Errorf("deprecated field advertised: %s", k)
		}
	}
}

func TestPublicFormatMetadata(t *testing.T) {
	for _, target := range All {
		b, err := json.Marshal(target)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(b, &fields); err != nil {
			t.Fatal(err)
		}
		if _, listed := fields["clients"]; listed {
			t.Fatalf("unexpected application list for %s", target.ID)
		}
		if fields["name"] != target.Name || target.Name == "" {
			t.Fatalf("invalid format name for %s", target.ID)
		}
	}
}
