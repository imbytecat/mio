package stencil

import (
	"bytes"
	"io"
	"math/rand/v2"
	"os/exec"
	"strings"
	"testing"
)

const gap = "GAP"

// plain is the text out of a gzip file, which also checks its sums.
func plain(t *testing.T, f *Filled) string {
	t.Helper()
	text, err := io.ReadAll(f.Plain())
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestFill(t *testing.T) {
	words := []string{gap, gap, "a", "rules:\n", "  - DOMAIN-SUFFIX,example.com,Proxy\n", strings.Repeat("x", 70_000)}
	r := rand.New(rand.NewPCG(1, 2))
	for range 300 {
		var b strings.Builder
		for range r.IntN(12) {
			b.WriteString(words[r.IntN(len(words))])
		}
		text := New([]byte(b.String()), gap)
		for _, with := range []string{"", "https://mio.example.com/sub/TOKEN/geo", strings.Repeat("long", 40_000)} {
			f, want := text.Fill(with), strings.ReplaceAll(b.String(), gap, with)
			if got := plain(t, f); got != want || f.Length != len(want) {
				t.Fatalf("%.80q with %.20q is %.80q, %d long", b.String(), with, got, f.Length)
			}
			var file bytes.Buffer
			if err := f.Gzip(&file); err != nil || file.Len() != f.Compressed {
				t.Fatalf("%d bytes instead of %d: %v", file.Len(), f.Compressed, err)
			}
		}
	}
}

// Other programs read the files as well.
func TestGzip(t *testing.T) {
	bin, err := exec.LookPath("gzip")
	if err != nil {
		t.Skip("no gzip")
	}
	text := strings.Repeat("a: "+gap+"/geosite\n", 100)
	cmd := exec.Command(bin, "-dc")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer stdin.Close()
		New([]byte(text), gap).Fill("https://mio.example.com").Gzip(stdin)
	}()
	out, err := cmd.Output()
	if want := strings.ReplaceAll(text, gap, "https://mio.example.com"); err != nil || string(out) != want {
		t.Errorf("%v: %.80q", err, out)
	}
}

// Long lists take a tenth of their size, and whoever stops reading is noticed.
func TestSize(t *testing.T) {
	text := New([]byte(strings.Repeat("  - DOMAIN-SUFFIX,example.com,Proxy\n", 10_000)+gap), gap)
	if size := text.Size(); size > 36_000 {
		t.Errorf("%d bytes", size)
	}
	r, w := io.Pipe()
	r.Close()
	if err := text.Fill("x").Gzip(w); err == nil {
		t.Error("nobody reads it")
	}
}
