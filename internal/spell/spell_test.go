package spell

import "testing"

func TestNearest(t *testing.T) {
	words := []string{"dns", "ipv6", "mixed-port", "socks-port"}
	for word, want := range map[string]string{
		"mixd-port": "mixed-port", "socksport": "socks-port", "ipv4": "ipv6", "nothing-like-it": "", "x": "", "": "",
	} {
		if got := Nearest(word, words); got != want {
			t.Errorf("%s: %q, want %q", word, got, want)
		}
	}
}

func TestDistance(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{{"", "", 0}, {"", "abc", 3}, {"opanai", "openai", 1}, {"kitten", "sitting", 3}, {"cn", "cnn", 1}, {"abc", "cba", 2}} {
		if got := distance(tc.a, tc.b); got != tc.want {
			t.Errorf("%q to %q: %d", tc.a, tc.b, got)
		}
		if got := distance(tc.b, tc.a); got != tc.want {
			t.Errorf("%q to %q: %d", tc.b, tc.a, got)
		}
	}
}
