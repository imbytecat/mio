package target

import "testing"

// Conditions are put together with as few rules as say the same: fields of a
// rule about the same thing are alternatives, the others all have to match.
func TestClauses(t *testing.T) {
	name := func(names ...string) clause { return has(seesName, "domain", names...) }
	suffix, set, sources := has(seesName, "domain_suffix", "s"), has(seesName, "rule_set", "x"), has(seesOther, sourceSet, "y")
	ip, udp := has(seesAddress, "ip_cidr", "10.0.0.0/8"), has(seesOther, "network", "udp")
	port := clause{fields: []field{{key: "port", numbers: []int{80}}}, sees: seesOther}
	first := name("a")
	for _, c := range []struct {
		what string
		got  clause
		want string
	}{
		{"alternatives about one thing", anyOf(first, suffix, name("b", "a")), `{"domain": ["a", "b"], "domain_suffix": ["s"]}`},
		{"which leave their parts alone", first, `{"domain": ["a"]}`},
		{"alternatives about several", anyOf(name("a"), port, name("b")),
			`{"type": "logical", "mode": "or", "rules": [{"domain": ["a", "b"]}, {"port": [80]}]}`},
		{"alternatives of alternatives", anyOf(anyOf(name("a"), port), anyOf(name("b"), udp)),
			`{"type": "logical", "mode": "or", "rules": [{"domain": ["a", "b"]}, {"port": [80]}, {"network": ["udp"]}]}`},
		{"what is not one of them", anyOf(name("a"), not(name("b"))),
			`{"type": "logical", "mode": "or", "rules": [{"domain": ["a"]}, {"domain": ["b"], "invert": true}]}`},
		{"only one", anyOf(udp), `{"network": ["udp"]}`},

		{"several things", allOf(name("a"), port, udp), `{"domain": ["a"], "port": [80], "network": ["udp"]}`},
		{"one thing twice", allOf(name("a"), suffix),
			`{"type": "logical", "mode": "and", "rules": [{"domain": ["a"]}, {"domain_suffix": ["s"]}]}`},
		// sing-box takes what is in a rule set for more of the same rule.
		{"a set and names", allOf(set, name("a")),
			`{"type": "logical", "mode": "and", "rules": [{"rule_set": ["x"]}, {"domain": ["a"]}]}`},
		{"a set and a port", allOf(port, set),
			`{"type": "logical", "mode": "and", "rules": [{"port": [80]}, {"rule_set": ["x"]}]}`},
		{"a set and what is not in one", allOf(set, udp), `{"rule_set": ["x"], "network": ["udp"]}`},
		{"sets for both sides", allOf(set, sources),
			`{"type": "logical", "mode": "and", "rules": [{"rule_set": ["x"]}, {"rule_set": ["y"], "rule_set_ip_cidr_match_source": true}]}`},
		{"what must not match", allOf(name("a"), not(port)),
			`{"type": "logical", "mode": "and", "rules": [{"domain": ["a"]}, {"port": [80], "invert": true}]}`},
		{"alternatives of one", allOf(allOf(name("a"), udp), anyOf(port, set)),
			`{"type": "logical", "mode": "and", "rules": [{"domain": ["a"], "network": ["udp"]}, {"type": "logical", "mode": "or", "rules": [{"port": [80]}, {"rule_set": ["x"]}]}]}`},
		{"nothing to match", allOf(clause{}, clause{}), `{}`},
		{"twice not", not(not(name("a"))), `{"domain": ["a"]}`},

		// What the address of a name may have to do with a condition.
		{"some addresses", ip.wide(), `{"ip_cidr": ["10.0.0.0/8"]}`},
		{"all but some addresses", not(ip).wide(), `{}`},
		{"names without some addresses", allOf(name("a"), not(ip)).wide(), `{"domain": ["a"]}`},
		{"names or not some addresses", anyOf(name("a"), not(ip)).wide(), `{}`},
		{"not both", not(allOf(name("a"), ip)).wide(), `{}`},
		{"other names", not(name("a")).wide(), `{"domain": ["a"], "invert": true}`},
	} {
		if got := compact(t, c.got.node()); got != c.want {
			t.Errorf("%s: %s, want %s", c.what, got, c.want)
		}
	}
}

func TestCovers(t *testing.T) {
	name := func(names ...string) clause { return has(seesName, "domain", names...) }
	set := has(seesName, "rule_set", "x")
	for _, c := range []struct {
		what string
		list []clause
		c    clause
		want bool
	}{
		{"one of them", []clause{set, name("a", "b")}, name("b"), true},
		{"several of them", []clause{set, name("a", "b")}, anyOf(name("a"), set), true},
		{"one more", []clause{set, name("a")}, name("a", "b"), false},
		{"another set", []clause{set}, has(seesName, "rule_set", "z"), false},
		{"all others", []clause{name("a")}, not(name("a")), false},
		{"what is excluded", []clause{not(name("a"))}, name("a"), false},
		{"a part of a condition", []clause{allOf(name("a"), set)}, name("a"), false},
		{"nothing", nil, name("a"), false},
	} {
		if got := covers(c.list, c.c); got != c.want {
			t.Errorf("%s: %v", c.what, got)
		}
	}
}
