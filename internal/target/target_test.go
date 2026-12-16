package target

import (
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

func TestFormatMetadata(t *testing.T) {
	for _, target := range All {
		if target.Name == "" || target.ID == "" || target.Render == nil {
			t.Fatalf("incomplete format metadata for %s", target.ID)
		}
	}
}
