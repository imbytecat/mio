package target

import (
	"fmt"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/rule"
)

func TestSlug(t *testing.T) {
	taken := map[string]bool{}
	for _, c := range []struct{ name, want string }{
		{"Proxy", "Proxy"},
		{"Proxy", "Proxy_2"},
		{"proxy", "proxy"},
		{"🇭🇰 Hong Kong (HK)", "Hong_Kong_HK"},
		{"香港", "group"},
		{"日本", "group_2"},
		{"", "group_3"},
		{"香港 01", "group_01"},
		{"-a.b-", "a.b"},
		{"a_b", "a_b"},
		{"direct", "direct_2"},
		{"block", "block_2"},
		{"asis", "asis_2"},
		{"must_direct", "group_must_direct"},
		{"must", "must"},
		{"a'b\"c{d}", "a_b_c_d"},
	} {
		if got := slug(c.name, "group", taken); got != c.want {
			t.Errorf("%q becomes %q, want %q", c.name, got, c.want)
		}
	}
	for name := range taken {
		if !daeName.MatchString(name) {
			t.Errorf("dae takes %q for no name", name)
		}
	}
}

func TestDaeQuoted(t *testing.T) {
	for in, want := range map[string]string{
		"a.b-c_1":           "a.b-c_1",
		"/usr/bin":          `'/usr/bin'`,
		"10.0.0.0/8":        "10.0.0.0/8",
		"":                  "''",
		"a b":               "'a b'",
		"a#b":               "'a#b'",
		"香港":                "'香港'",
		"fe80::1":           "'fe80::1'",
		"it's":              `"it's"`,
		`say "x"`:           `'say "x"'`,
		`C:\n`:              `'C:\n'`,
		`it's "x"`:          "",
		"two\nlines":        "",
		"http://a.b/?c=d,e": "'http://a.b/?c=d,e'",
	} {
		if got, err := daeQuoted(in); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %s %v, want %s", in, got, err, want)
		}
	}
	// Names are changed as little as it takes.
	for in, want := range map[string]string{"it's \"x\"": "it's ”x”", " a\tb\n": "a b", `"x"`: `"x"`} {
		if got := quotable(in); got != want {
			t.Errorf("%q becomes %q, want %q", in, got, want)
		}
	}
}

// Long lists take several lines, none of them too long and none empty.
func TestDaeCall(t *testing.T) {
	var params []param
	for i := range 40 {
		params = append(params, param{"suffix", fmt.Sprintf("name-%d.example.com", i)})
	}
	params = append(params, param{"full", strings.Repeat("x", 200) + ".test"}, param{value: "last"})
	text := term{fn: "domain", not: true, params: params}.call()
	lines := strings.Split(text, "\n")
	if lines[0] != "!domain(" || lines[len(lines)-1] != ")" || len(lines) < 10 {
		t.Fatalf("got\n%s", text)
	}
	for _, line := range lines[1 : len(lines)-1] {
		if !strings.HasPrefix(line, "    ") || strings.HasSuffix(line, " ") || len(line) > daeWidth+4 && strings.Contains(line, ", ") {
			t.Errorf("line %q", line)
		}
	}
	if got := strings.Join(strings.Fields(text), " "); strings.Count(got, ",") != len(params)-1 || !strings.HasSuffix(got, ".test, last )") {
		t.Errorf("values are missing in\n%s", text)
	}
	if got := (term{fn: "l4proto", params: []param{{value: "udp"}}}).call(); got != "l4proto(udp)" {
		t.Errorf("got %s", got)
	}
}

func TestConditionsForDae(t *testing.T) {
	a, b, c := on("domain", param{"full", "a"}), among("dip", "10.0.0.0/8"), among("dport", "80")
	either3 := either(a, b, c)
	if got := lineList(either3); got != "domain(full: a) | dip(10.0.0.0/8) | dport(80)" {
		t.Errorf("either: %s", got)
	}
	// What is put together must not change its parts, which are used again.
	more := either(a, on("domain", param{"suffix", "b"}), on("domain", param{"full", "a"}))
	if got := lineList(more); got != "domain(full: a, suffix: b)" || lineList(a) != "domain(full: a)" {
		t.Errorf("either: %s, and its first part is now %s", got, lineList(a))
	}
	negated, err := either3.not()
	if got := lineList(negated); err != nil || got != "!domain(full: a) && !dip(10.0.0.0/8) && !dport(80)" {
		t.Errorf("not: %s %v", got, err)
	}
	if again, err := negated.not(); err != nil || lineList(again) != lineList(either3) {
		t.Errorf("not not: %s %v", lineList(again), err)
	}
	both, err := either(a, b).and(either(b, c))
	if got := lineList(both); err != nil || got != "domain(full: a) && dip(10.0.0.0/8) | domain(full: a) && dport(80) | dip(10.0.0.0/8) && dip(10.0.0.0/8) | dip(10.0.0.0/8) && dport(80)" {
		t.Errorf("and: %s %v", got, err)
	}
	if got := lineList(either(a, b, c).seen("dip", "sip")); got != "sip(10.0.0.0/8)" {
		t.Errorf("seen: %s", got)
	}
	// Every alternative takes a line, so there is an end to it.
	var many condition
	for i := range 9 {
		many = append(many, []term{{fn: fmt.Sprintf("f%d", i)}})
	}
	if _, err := many.and(many); err == nil {
		t.Error("81 lines for one rule")
	}
}

// lineList is a condition on one line.
func lineList(c condition) string {
	var lines []string
	for _, terms := range c {
		text, _ := strings.CutSuffix(line(terms, ""), " -> ")
		lines = append(lines, text)
	}
	return strings.Join(lines, " | ")
}

// What a node may be called is up to the profile, but not all of it can be a
// part of dae's syntax.
func TestDaeRefuses(t *testing.T) {
	base := completed("")
	for section, want := range map[string]string{
		`{group: {香港: {policy: min}}}`:            "「香港」不是配置里的策略组",
		`{group: {"1st": {policy: min}}}`:         "「1st」不是配置里的策略组",
		`{global: {香港: 1}}`:                       "「香港」这个名称",
		`{global: {lan_interface: "a\nb"}}`:       "不能换行",
		`{global: {tcp_check_url: "it's \"x\""}}`: "单引号和双引号",
		`{global: {lan_interface: [{a: 1}]}}`:     "只能是文本",
		`{node+: ["a\nb"]}`:                       "不能换行",
	} {
		_, _, err := Dae.Render(unchecked(t, base+"dae: "+section+"\n", geoBase))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", section, err, want)
		}
	}
}

// crowded is a profile with rules of every kind and as many more as it says.
func crowded(ports int) string {
	var b strings.Builder
	b.WriteString(completed("") + "rules:\n")
	for _, r := range []string{
		"GEOSITE,cn,DIRECT", "DOMAIN,a.test,DIRECT", "DOMAIN-SUFFIX,b.test,DIRECT", "DOMAIN-SUFFIX,c.test,G", // some of them together
		"NOT,((DOMAIN,d.test)),G", "NOT,((DOMAIN,e.test)),G", "GEOIP,cn,DIRECT", "IP-CIDR,192.0.2.0/24,DIRECT", "GEOIP,telegram,G",
		"AND,((GEOSITE,cn),(NETWORK,UDP),(DST-PORT,1/2/3-4)),G", "AND,((GEOSITE,cn),(NETWORK,TCP),(DST-PORT,1/2/3-4)),G",
		"NETWORK,UDP,G", "PROCESS-NAME,a,G", "PROCESS-NAME,b,G", "DSCP,1,G", "SRC-PORT,7/8,G", "SRC-IP-CIDR,10.0.0.0/8,G", "SRC-IP-CIDR,11.0.0.0/8,G",
	} {
		fmt.Fprintf(&b, "  - %s\n", r)
	}
	for i := range ports {
		fmt.Fprintf(&b, "  - DST-PORT,%d,G\n", 10000+i)
	}
	b.WriteString("  - MATCH,G\n")
	return strings.Replace(b.String(), "rules: [\"MATCH,G\"]\n", "", 1)
}

const tooMany = "规则太多"

// fits reports whether Mio finds room for a profile in dae.
func fits(t *testing.T, text string) bool {
	t.Helper()
	_, _, err := Dae.Render(planned(t, text, geoBase))
	if err != nil && !strings.HasPrefix(err.Error(), tooMany) {
		t.Fatal(err)
	}
	return err == nil
}

// most is how many ports there is room for next to the rules of crowded.
func most(t *testing.T) int {
	t.Helper()
	low, high := 0, daeEntries
	if !fits(t, crowded(low)) || fits(t, crowded(high)) {
		t.Fatal("the limit is somewhere else")
	}
	for high-low > 1 {
		if mid := (low + high) / 2; fits(t, crowded(mid)) {
			low = mid
		} else {
			high = mid
		}
	}
	return low
}

func TestDaeWeight(t *testing.T) {
	// Counted by hand, as dae puts them together: 2 for what Mio adds, 4 for
	// each of the three times the names of cn are there, 20 for the others,
	// and the one for all the rest.
	if got, want := most(t), daeEntries-2-3*4-20-1; got != want {
		t.Errorf("room for %d ports, want %d", got, want)
	}
	if !fits(t, crowded(daeEntries)+"dae: {routing: {rules!: ['dport(1) -> direct']}}\n") {
		t.Error("no room for other rules")
	}
	var w weight
	add := func(want int, outbound string, terms ...term) {
		t.Helper()
		before := w.total
		if w.add(terms, outbound); w.total-before != want {
			t.Errorf("%s takes %d, want %d", line(terms, outbound), w.total-before, want)
		}
	}
	names := term{fn: "domain", params: []param{{"suffix", "a"}, {"full", "b"}, {"suffix", "c"}}}
	add(2, "g", names)
	add(0, "g", names)
	add(1, "g", term{fn: "domain", params: []param{{"suffix", "d"}, {"regex", "e"}}})
	add(2, "h", names)
	add(3, "h", names, term{fn: "dip", params: []param{{value: "10.0.0.0/8"}, {value: "11.0.0.0/8"}}})
	add(2, "h", names)
	inverted := names
	inverted.not = true
	add(2, "h", inverted)
	add(2, "h", inverted)
	add(3, "h", term{fn: "dport", params: []param{{value: "1"}, {value: "2"}, {value: "3-4"}}})
	add(1, "h", term{fn: "dport", params: []param{{value: "5"}}})
}

// The list of a category is only made once, so what a rule makes of it must
// leave it as it is.
func TestDaeGeoOnce(t *testing.T) {
	d := newDae(Dae, planned(t, completed(""), geoBase), nil)
	first, err := d.condition(rule.Rule{Type: "GEOIP", Value: "CN"}, false)
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]string{"SRC-GEOIP": "sip(", "GEOIP": "dip("} {
		c, err := d.condition(rule.Rule{Type: text, Value: "cn"}, false)
		if err != nil || !strings.HasPrefix(lineList(c), want) {
			t.Errorf("%s: %s %v", text, lineList(c), err)
		}
	}
	if got := lineList(first); !strings.HasPrefix(got, "dip(") {
		t.Errorf("the list is now %s", got)
	}
	inverted, err := d.condition(rule.Rule{Type: "GEOIP", Value: "!cn"}, false)
	if got := lineList(inverted); err != nil || got != "!"+lineList(first) {
		t.Errorf("!cn: %s %v", got, err)
	}
}

// Reading long lists takes dae a lot of memory, which its user should know.
func TestDaeLarge(t *testing.T) {
	list := func(names int) string {
		var b strings.Builder
		b.WriteString("rule-providers:\n  names:\n    type: inline\n    payload:\n")
		for i := range names {
			fmt.Fprintf(&b, "      - +.name-%06d.example.com\n", i)
		}
		return b.String() + "rules:\n  - RULE-SET,names,DIRECT\n  - MATCH,DIRECT\n"
	}
	const note = "changed [rules] Geo 分类和规则集逐条写进了文件，约 2 MB，dae 读取时需要约 190 MB 内存"
	if _, notes := render(t, Dae, list(60000)); !strings.Contains(listed(notes), note) {
		t.Errorf("no word of the memory:\n%s", listed(notes))
	}
	if _, notes := render(t, Dae, list(20000)); strings.Contains(listed(notes), "MB") {
		t.Errorf("a warning for little:\n%s", listed(notes))
	}
}
