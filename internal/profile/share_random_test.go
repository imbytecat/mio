package profile

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// However a profile is put together, with anchors, merge keys and comments
// anywhere, nothing of its owner's goes out, and what is anyone's stays.
func TestShareRandomConfigs(t *testing.T) {
	for seed := range uint64(4000) {
		text, stays := privateConfig(seed)
		out, err := Share([]byte(text), nil, nil, nil)
		if err != nil {
			t.Fatalf("seed %d: %v\n%s", seed, err, text)
		}
		got := string(out.Text)
		fail := func(format string, args ...any) {
			t.Helper()
			t.Fatalf("seed %d: %s\n%s\n-----\n%s", seed, fmt.Sprintf(format, args...), text, got)
		}
		if at := strings.Index(got, "hush"); at >= 0 {
			fail("there is %q", got[at:min(len(got), at+10)])
		}
		for _, word := range stays {
			if !strings.Contains(got, word) {
				fail("%s is gone", word)
			}
		}
		if again, err := Share(out.Text, nil, nil, nil); err != nil || string(again.Text) != got {
			fail("not stable: %v\n-----\n%s", err, again.Text)
		}
	}
}

// privateConfig makes up a config where all that is its owner's has hush in it.
// It gives the words that others get as well.
func privateConfig(seed uint64) (text string, stays []string) {
	r := random{rand.New(rand.NewPCG(seed, 11))}
	chance := func(n int) bool { return r.IntN(n) == 0 }
	count := 0
	word := func(kind string) string {
		count++
		return fmt.Sprintf("%s%d", kind, count)
	}
	hush := func() string { return word("hush") }
	open := func() string {
		stays = append(stays, word("open")+".test")
		return stays[len(stays)-1]
	}

	// anchors are those above by what they name, fresh those of the line at hand.
	anchors, fresh := map[string][]string{}, map[string][]string{}
	var b strings.Builder
	line := func(parts ...string) {
		b.WriteString(strings.Join(parts, "") + "\n")
		for kind, names := range fresh {
			anchors[kind] = append(anchors[kind], names...)
		}
		clear(fresh)
	}
	alias := func(kinds ...string) string {
		var names []string
		for _, kind := range kinds {
			names = append(names, anchors[kind]...)
		}
		if len(names) == 0 {
			return ""
		}
		return "*" + r.one(names...)
	}
	// after is a value behind its key or anchor: one on several lines begins on
	// the next.
	after := func(value string) string {
		if strings.HasPrefix(value, "\n") {
			return value
		}
		return " " + value
	}
	anchored := func(kind, value string) string {
		name := word("a")
		fresh[kind] = append(fresh[kind], name)
		return "&" + name + after(value)
	}
	// either is a value of some kind, or an alias of another.
	either := func(kind string, value func() string) string {
		if name := alias(kind); name != "" && chance(2) {
			return name
		}
		if chance(4) {
			return anchored(kind, value())
		}
		return value()
	}
	maybe := func(key string, value func() string) string {
		if chance(2) {
			return ""
		}
		return key + ": " + value()
	}
	merge := func(kinds ...string) string {
		from := alias(kinds...)
		if from != "" && chance(4) {
			from = "[" + from + ", " + alias(kinds...) + "]"
		}
		if from == "" || chance(2) {
			return ""
		}
		return "<<: " + from
	}
	inline := func(parts ...string) string {
		return "{" + strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), ", ") + "}"
	}
	// mapping may be on several lines, with comments on what goes: all there is
	// of a node.
	mapping := func(node bool, parts ...string) string {
		if chance(2) {
			return inline(parts...)
		}
		out := ""
		for _, p := range parts {
			goes := node || strings.Contains(p, "hush") || strings.HasPrefix(p, "interval")
			if p == "" {
				continue
			}
			if goes && chance(9) {
				out += "\n    # " + hush()
			}
			if out += "\n    " + p; goes && chance(6) {
				out += " # " + hush()
			}
		}
		return out
	}

	host := func() string { return either("host", func() string { return hush() + ".test" }) }
	url := func() string { return either("url", func() string { return "https://" + hush() + ".test/x" }) }
	secret := func() string { return either("secret", hush) }
	cipher := func() string { return either("cipher", func() string { return "aes-128-gcm" }) }
	header := func() string {
		return either("header", func() string { return "{Authorization: [" + secret() + "], X-Token: " + secret() + "}" })
	}
	health := func() string { return either("common", func() string { return "{enable: true, interval: 300}" }) }
	node := func(write func(node bool, parts ...string) string) string {
		return write(true, merge("node", "secrets", "common"), "name: "+word("node"), "type: ss", "server: "+host(), "port: 443", "password: "+secret(),
			maybe("cipher", cipher))
	}
	short := func(_ bool, parts ...string) string { return inline(parts...) }
	subscription := func(more ...string) string {
		return mapping(false, append([]string{merge("subscription", "common"), "type: http", "url: " + url(), maybe("interval", func() string { return "3600" }),
			maybe("header", header)}, more...)...)
	}
	holder := func(kind, value string) { line(word("x-"), ": ", anchored(kind, value)) }
	// section may be written somewhere else.
	section := func(key string, entries func()) {
		if !chance(5) {
			line(key, ":")
			entries()
			return
		}
		name := word("a")
		line(word("x-"), ": &", name)
		entries()
		line(key, ": *", name)
	}

	blocks := []func(){
		func() { holder("node", node(mapping)) },
		func() { holder("secrets", mapping(false, "password: "+secret(), "udp: true")) },
		func() { holder("subscription", subscription()) },
		func() { holder("header", mapping(false, "Authorization: ["+secret()+"]")) },
		func() { holder("common", "{lazy: true, timeout: 2000}") },
		func() { line("secret: ", secret(), " # ", hush()) },
		func() { line("hosts: {", open(), ": 1.1.1.1, router: ", r.one(alias("host"), "")+"}") },
		func() { line("experimental: {password: ", secret(), ", name: ", open(), "}") },
		func() { line("dns: {enable: true, nameserver: [\"https://", open(), "/dns-query\"]}") },
		func() { line("external-ui-url: ", alias("url")) },
		func() { line("geox-url: {geoip: https://", open(), "/geoip.dat}") },
		func() {
			section("proxies", func() {
				for range 1 + r.IntN(3) {
					if chance(4) {
						line("  # ", hush())
					}
					if from := alias("node"); from != "" && chance(3) {
						line("  - ", from)
					} else {
						line("  - ", strings.TrimLeft(node(mapping), "\n "))
					}
				}
				if chance(4) {
					line("  # ", hush())
				}
			})
		},
		func() {
			section("proxy-providers", func() {
				for range 1 + r.IntN(3) {
					if chance(4) {
						line("  # ", open())
					}
					value := alias("subscription")
					switch {
					case chance(4):
						value = inline("type: inline", "payload: ["+either("node", func() string { return node(short) })+"]", maybe("filter", open))
					case value == "" || !chance(4):
						value = subscription(maybe("health-check", health), "exclude-filter: "+open())
					}
					line("  ", word("p"), ":", after(value))
				}
			})
		},
		func() {
			section("rule-providers", func() {
				for range 1 + r.IntN(3) {
					line("  ", word("r"), ": ", inline("type: http", "behavior: domain", "url: https://"+open()+"/a.txt", maybe("header", header)))
				}
			})
		},
	}
	for _, i := range r.Perm(len(blocks)) {
		if chance(4) {
			continue
		}
		if blocks[i](); i < 5 && chance(3) {
			blocks[i]()
		}
		if chance(4) {
			line("\n# ", open(), "\n")
		}
	}
	line("rules:\n  - MATCH,DIRECT")
	return b.String(), stays
}
