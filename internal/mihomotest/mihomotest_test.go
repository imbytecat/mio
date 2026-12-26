package mihomotest

import (
	"slices"
	"testing"
)

// A program that takes anything proves nothing.
func TestCheckInMihomo(t *testing.T) {
	Accepts(t, "a small config", []byte("mixed-port: 7890\n"))
	if err := Check(t, t.TempDir(), []byte("mixed-port: {no: port}\n")); err == nil {
		t.Error("Mihomo takes one with a mistake as well")
	}
}

// Nor does a comparison with source code that nothing is found in.
func TestSourceOfMihomo(t *testing.T) {
	src := Code(t)
	config := src.Struct("config", "RawConfig", "yaml")
	for _, want := range []struct {
		of   Fields
		name string
		typ  string
	}{
		{config, "mixed-port", "int"},
		{config, "log-level", "LogLevel"},
		{config, "sub-rules", "map[string][]string"},
		{config, "tun", "struct"},
		{config["tun"].Fields, "exclude-src-port", "[]uint16"},
		{config["dns"].Fields, "nameserver-policy", "map[string]any"},
		{config["sniffer"].Fields["sniff"].Fields, "override-destination", "bool"},
		{src.Struct("adapter/outbound", "Socks5Option", "proxy"), "dialer-proxy", "string"},
	} {
		if got := want.of[want.name].Type; got != want.typ {
			t.Errorf("%s is %q, want %q", want.name, got, want.typ)
		}
	}
	if cases := src.Cases("adapter", "ParseProxy"); !slices.Equal(cases["socks5"], []string{"Socks5Option"}) {
		t.Errorf("nodes: %v", cases)
	}
	if plugins := src.Tagged("adapter/outbound", "obfs"); !slices.Contains(plugins, "v2rayObfsOption") {
		t.Errorf("plugins: %v", plugins)
	}
}
