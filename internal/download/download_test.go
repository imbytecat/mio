package download

import (
	"net/netip"
	"testing"
)

func TestRequestKey(t *testing.T) {
	base := Request{Kind: Nodes, URL: "https://example.com/sub"}
	withHeader := Request{Kind: Nodes, URL: base.URL, Header: map[string][]string{"Authorization": {"a"}}}
	for name, other := range map[string]Request{
		"header": withHeader,
		"kind":   {Kind: Rules, URL: base.URL},
		"proxy":  {Kind: Nodes, URL: base.URL, Proxy: "http://127.0.0.1:7890"},
		"URL":    {Kind: Nodes, URL: base.URL + "2"},
		"reach":  {Kind: Nodes, URL: base.URL, Outside: true},
	} {
		if base.Key() == other.Key() {
			t.Errorf("the %s does not tell downloads apart", name)
		}
		// Whoever has a copy keeps it wherever the next one comes from.
		mine, theirs := base, other
		mine.For, theirs.For = "me", "me"
		if name != "kind" && mine.Key() != theirs.Key() {
			t.Errorf("another %s takes the copy away", name)
		}
	}
	sameHeaderOtherCase := Request{Kind: Nodes, URL: base.URL, Header: map[string][]string{"authorization": {"a"}}}
	if withHeader.Key() != sameHeaderOtherCase.Key() {
		t.Error("header names should be case-insensitive")
	}
	mine, yours := base, base
	mine.For, yours.For = "me", "you"
	if mine.Key() == yours.Key() || mine.Key() == base.Key() {
		t.Error("two have the same copy")
	}
}

func TestParseProxy(t *testing.T) {
	for _, ok := range []string{"http://127.0.0.1:7890", "https://proxy.example", "socks5://u:p@10.0.0.1:1080", "socks5h://h:1"} {
		if _, err := ParseProxy(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"127.0.0.1:7890", "ftp://h:21", "http://", "socks5:/h"} {
		if _, err := ParseProxy(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestPrivate(t *testing.T) {
	for ip, want := range map[string]bool{
		"127.0.0.1": true, "::1": true, "0.0.0.0": true, "::": true, "10.1.2.3": true, "192.168.1.1": true, "169.254.169.254": true, "fe80::1": true,
		"fd00::1": true, "100.100.100.100": true, "::ffff:192.168.1.1": true,
		"1.1.1.1": false, "2606:4700::1111": false, "100.128.0.1": false,
		// What a proxy on the way has names resolve to.
		"198.18.0.5": false,
	} {
		if got := Private(netip.MustParseAddr(ip)); got != want {
			t.Errorf("%s: %v", ip, got)
		}
	}
}

func TestStays(t *testing.T) {
	for _, inside := range []string{"http://192.168.1.1/sub", "http://[::1]:8080/", "http://nas/list", "http://LocalHost./", "http://127.0.0.1../", "http://nas.example../", "http://nas..example/", "http://nas;.example/", "http://a\ufffd.example/", "http://router.home.arpa/", "http://metadata.google.internal/", "http://mio.local/",
		"http://127.1/", "http://0x7F.0.0.0x1:9/", "http://2130706433/", "http://１２７.０.０.１/", "http://127。0。0。1/"} {
		if (Request{URL: inside, Outside: true}).Stays() != ErrInside {
			t.Errorf("%s is let through", inside)
		}
	}
	for _, outside := range []string{"https://example.com/sub?token=192.168.1.1", "http://A_b-1.example.:81/", "http://[2606:4700::1111]/", "http://1.1.1.1/", "https://local.example/", "https://例子.中国/", "https://1.example/"} {
		if err := (Request{URL: outside, Outside: true}).Stays(); err != nil {
			t.Errorf("%s: %v", outside, err)
		}
	}
	// Who names the address and who names the proxy need not be the same.
	const inside, outside = "http://192.168.1.1:7890", "http://example.com:7890"
	for _, c := range []struct {
		req  Request
		want error
	}{
		{Request{URL: inside, Proxy: inside}, nil},
		{Request{URL: outside, Proxy: inside, Outside: true}, nil},
		{Request{URL: outside, Proxy: inside, ProxyOutside: true}, ErrInside},
		{Request{URL: inside, Proxy: outside, ProxyOutside: true}, nil},
	} {
		if err := c.req.Stays(); err != c.want {
			t.Errorf("%+v: %v", c.req, err)
		}
	}
}
