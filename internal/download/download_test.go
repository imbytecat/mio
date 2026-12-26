package download

import "testing"

func TestRequestKey(t *testing.T) {
	base := Request{Kind: Nodes, URL: "https://example.com/sub"}
	withHeader := Request{Kind: Nodes, URL: base.URL, Header: map[string][]string{"Authorization": {"a"}}}
	for name, other := range map[string]Request{
		"header": withHeader,
		"kind":   {Kind: Rules, URL: base.URL},
		"proxy":  {Kind: Nodes, URL: base.URL, Proxy: "http://127.0.0.1:7890"},
		"URL":    {Kind: Nodes, URL: base.URL + "2"},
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
