package clientinfo

import (
	"net/http/httptest"
	"testing"
)

func TestIP(t *testing.T) {
	cases := []struct {
		remote, forwarded, want string
	}{
		{"198.51.100.7:5000", "", "198.51.100.7"},
		// A client on the internet cannot choose what is logged.
		{"198.51.100.7:5000", "203.0.113.9", "198.51.100.7"},
		{"127.0.0.1:5000", "", "127.0.0.1"},
		{"127.0.0.1:5000", "203.0.113.9", "203.0.113.9"},
		{"172.17.0.1:5000", "1.2.3.4, 203.0.113.9, 10.0.0.2", "203.0.113.9"},
		{"[::1]:5000", "192.168.1.20", "192.168.1.20"},
		{"10.0.0.2:5000", "203.0.113.9:4711", "203.0.113.9"},
		{"10.0.0.2:5000", "garbage, 203.0.113.9", "203.0.113.9"},
		{"10.0.0.2:5000", "203.0.113.9, garbage", "10.0.0.2"},
		{"[::ffff:10.0.0.2]:5000", "", "10.0.0.2"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		// Proxies pass this one on as the client made it up.
		r.Header.Set("X-Real-IP", "1.2.3.4")
		if got := IP(From(r, "")); got != c.want {
			t.Errorf("%+v: got %s", c, got)
		}
		// Unless whoever runs Mio says that it can be trusted.
		if got := IP(From(r, "x-real-ip")); got != "1.2.3.4" {
			t.Errorf("%+v: got %s from the header", c, got)
		}
		if got := IP(From(r, "CF-Connecting-IP")); got != c.want {
			t.Errorf("%+v: got %s without the header", c, got)
		}
	}
}
