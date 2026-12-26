package rule

import (
	"bytes"
	"encoding/binary"
	"math"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/imbytecat/mio/internal/succinct"
)

// Both files were made with "mihomo convert-ruleset".
func TestMRS(t *testing.T) {
	for file, want := range map[string][]string{
		"domain.mrs": {"DOMAIN-PATTERN *.wild.test", "DOMAIN-SUFFIX google.com", "DOMAIN-SUFFIX xn--fsqu00a.xn--fiqs8s",
			"DOMAIN-WILDCARD *.sub.test", "DOMAIN example.org"},
		"ipcidr.mrs": {"IP-CIDR 1.1.1.1/32", "IP-CIDR 10.0.0.0/8", "IP-CIDR 2001:db8::/32"},
	} {
		body, err := os.ReadFile("testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		list, err := Parse(body)
		if err != nil {
			t.Fatal(err)
		}
		rules, skipped := shown(list)
		slices.Sort(rules)
		slices.Sort(want)
		if !slices.Equal(rules, want) || len(skipped) > 0 || list.Format != "MRS" {
			t.Errorf("%s: %s\n%s\n%s", file, list.Format, strings.Join(rules, "\n"), strings.Join(skipped, "\n"))
		}
	}
}

// mrsFile puts a file together. It has the count and the payload as given,
// whatever they say.
func mrsFile(t *testing.T, kind byte, count uint64, payload []byte) []byte {
	t.Helper()
	body := append([]byte("MRS\x01"), kind)
	body = binary.BigEndian.AppendUint64(body, count)
	body = binary.BigEndian.AppendUint64(body, 0) // no extension
	body = append(body, payload...)
	w, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	return w.EncodeAll(body, nil)
}

func vector(items int, data []byte) []byte {
	return append(binary.BigEndian.AppendUint64(nil, uint64(items)), data...)
}

func mrsNames(s succinct.Set) []byte {
	words := func(list []uint64) []byte {
		var out []byte
		for _, w := range list {
			out = binary.BigEndian.AppendUint64(out, w)
		}
		return vector(len(list), out)
	}
	return slices.Concat([]byte{1}, words(s.Ends), words(s.Branches), vector(len(s.Labels), s.Labels))
}

func mrsRanges(ends ...string) []byte {
	var out []byte
	for _, e := range ends {
		ip := netip.MustParseAddr(e).As16()
		out = append(out, ip[:]...)
	}
	return append([]byte{1}, vector(len(ends)/2, out)...)
}

func TestMRSContent(t *testing.T) {
	list, err := Parse(mrsFile(t, 0, 3, mrsNames(succinct.New([]string{"a.com", "+.a.com", "b.com", "+.c.com"}))))
	if err != nil {
		t.Fatal(err)
	}
	rules, _ := shown(list)
	slices.Sort(rules)
	if got, want := strings.Join(rules, "; "), "DOMAIN b.com; DOMAIN-SUFFIX a.com; DOMAIN-WILDCARD *.c.com"; got != want {
		t.Errorf("names: %s, want %s", got, want)
	}
	// What nobody can be called is of no use, and no reason to refuse the rest.
	list, err = Parse(mrsFile(t, 0, 3, mrsNames(succinct.New([]string{"a.com", "mijia cloud", "http://b.com", "\xff"}))))
	if err != nil {
		t.Fatal(err)
	}
	rules, _ = shown(list)
	for _, s := range list.Skipped {
		rules = append(rules, s.Line)
	}
	slices.Sort(rules)
	if got, want := strings.Join(rules, "; "), "DOMAIN a.com; http://b.com; mijia cloud; \ufffd"; got != want {
		t.Errorf("odd names: %s, want %s", got, want)
	}
	for _, ranges := range [][]string{
		{"10.0.0.0", "10.0.0.255", "10.0.1.3", "10.0.1.4", "2001:db8::", "2001:db8::1"},
		// In any order, and over one another.
		{"2001:db8::", "2001:db8::1", "10.0.1.3", "10.0.1.4", "10.0.0.0", "10.0.0.200", "10.0.0.100", "10.0.0.255"},
	} {
		list, err = Parse(mrsFile(t, 1, 0, mrsRanges(ranges...)))
		if err != nil {
			t.Fatal(err)
		}
		rules, _ = shown(list)
		if got, want := strings.Join(rules, "; "), "IP-CIDR 10.0.0.0/24; IP-CIDR 10.0.1.3/32; IP-CIDR 10.0.1.4/32; IP-CIDR 2001:db8::/127"; got != want {
			t.Errorf("ranges: %s, want %s", got, want)
		}
	}
}

func TestBrokenMRS(t *testing.T) {
	names := mrsNames(succinct.New([]string{"a.com", "b.com"}))
	ranges := mrsRanges("10.0.0.0", "10.0.0.255")
	good := mrsFile(t, 0, 2, names)
	// The names a, aa, aaa and so on: a small file with a lot of text.
	const most = 1 << 16
	chain := succinct.Set{Ends: slices.Repeat([]uint64{math.MaxUint64}, most/64), Branches: slices.Repeat([]uint64{0xAAAAAAAAAAAAAAAA}, most/32),
		Labels: bytes.Repeat([]byte("a"), most-1)}
	chain.Branches[most/32-1] = 0x6AAAAAAAAAAAAAAA // no edge from the last one
	if _, err := chain.Names(); err != nil {
		t.Fatal(err)
	}
	for what, body := range map[string][]byte{
		"cut":                 good[:len(good)-4],
		"not a set":           mrsFile(t, 2, 2, names),
		"other version":       mrsFile(t, 0, 2, append([]byte{2}, names[1:]...)),
		"names cut":           mrsFile(t, 0, 2, names[:len(names)-1]),
		"something behind":    mrsFile(t, 0, 2, append(bytes.Clone(names), 0)),
		"empty":               mrsFile(t, 0, 2, nil),
		"a length too long":   mrsFile(t, 0, 2, append([]byte{1}, bytes.Repeat([]byte{0xff}, 8)...)),
		"a lot of text":       mrsFile(t, 0, maxMRSRules, mrsNames(chain)),
		"no range":            mrsFile(t, 1, 1, mrsRanges()),
		"ranges cut":          mrsFile(t, 1, 1, ranges[:len(ranges)-1]),
		"range backwards":     mrsFile(t, 1, 1, mrsRanges("10.0.0.255", "10.0.0.0")),
		"range of both kinds": mrsFile(t, 1, 1, mrsRanges("10.0.0.0", "2001:db8::")),
	} {
		if list, err := Parse(body); err == nil {
			rules, _ := shown(list)
			t.Errorf("%s: read as %.200s", what, strings.Join(rules, "; "))
		}
	}
	if _, err := Parse(good); err != nil {
		t.Errorf("the good one: %v", err)
	}
}
