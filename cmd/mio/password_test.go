package main

import (
	"net"
	"os"
	"testing"
)

func TestPanelURL(t *testing.T) {
	for input, want := range map[string]string{
		"0.0.0.0":   "http://127.0.0.1:8787/",
		"::":        "http://127.0.0.1:8787/",
		"::1":       "http://[::1]:8787/",
		"192.0.2.1": "http://192.0.2.1:8787/",
	} {
		if got := panelURL(&net.TCPAddr{IP: net.ParseIP(input), Port: 8787}); got != want {
			t.Errorf("%s got %s, want %s", input, got, want)
		}
	}
}

func TestResetPasswordPipe(t *testing.T) {
	for _, input := range []string{"  fixture-only-pass  \r\n", "  fixture-only-pass  "} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.WriteString(input); err != nil {
			t.Fatal(err)
		}
		w.Close()
		got, err := readPassword(r)
		r.Close()
		if err != nil || got != "  fixture-only-pass  " {
			t.Error("piped password changed whitespace", err)
		}
	}
}
