package store

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/imbytecat/mio/internal/ruleset"
)

// Sets written by hand match what they did before, now that each line of them
// is read by itself.
func TestConvertRules(t *testing.T) {
	const others = "a.test\n+.b.test\n.c.test\n10.0.0.0/8\nDOMAIN,d.test"
	for _, c := range []struct {
		what, text, want string
		rules            []string
	}{
		{"nothing of V2Fly", others, others, []string{"DOMAIN,a.test", "DOMAIN-SUFFIX,b.test", "DOMAIN-WILDCARD,*.c.test", "IP-CIDR,10.0.0.0/8", "DOMAIN,d.test"}},
		{"a word in a comment", "# full: of ads\na.test", "# full: of ads\na.test", []string{"DOMAIN,a.test"}},
		{
			"a line of V2Fly", others + "\nkeyword:ads", "+.a.test\n+.b.test\n.c.test\n10.0.0.0/8\nDOMAIN,d.test\nkeyword:ads",
			[]string{"DOMAIN-SUFFIX,a.test", "DOMAIN-SUFFIX,b.test", "DOMAIN-WILDCARD,*.c.test", "IP-CIDR,10.0.0.0/8", "DOMAIN,d.test", "DOMAIN-KEYWORD,ads"},
		},
		{
			"a list of V2Fly", "# 影音\nfull:www.a.test\n\n  B.test. @cn # b.test\n例子.test // c\nregexp:^d\\.test$\n1.1.1.1\n2001:db8::1\nlocal", "# 影音\nfull:www.a.test\n\n  +.B.test. @cn # b.test\n+.例子.test // c\nregexp:^d\\.test$\n1.1.1.1\n2001:db8::1\n+.local",
			[]string{"DOMAIN,www.a.test", "DOMAIN-SUFFIX,b.test", "DOMAIN-SUFFIX,xn--fsqu00a.test", `DOMAIN-REGEX,^d\.test$`, "IP-CIDR,1.1.1.1/32", "IP-CIDR6,2001:db8::1/128", "DOMAIN-SUFFIX,local"},
		},
		{
			"signs that nobody sees", "\u00a0full:a.test\n\u3000b.test\u00a0# c\n\ufeffd.test @", "\u00a0full:a.test\n\u3000+.b.test\u00a0# c\n+.\ufeffd.test @",
			[]string{"DOMAIN,a.test", "DOMAIN-SUFFIX,b.test", "DOMAIN-SUFFIX,d.test"},
		},
		{"what is no rule", "Full:a.test\nb.test c.test\nhttps://d.test\n*.e.test\nmatch\n||f.test^", "Full:a.test\nb.test c.test\nhttps://d.test\n*.e.test\nmatch\n||f.test^", []string{"DOMAIN,a.test", `DOMAIN-REGEX,^[^.]+\.e\.test$`, "DOMAIN-SUFFIX,f.test"}},
	} {
		dir := sample(t, 10, "database")
		raw, err := sql.Open("sqlite", dataSource(filepath.Join(dir, dbFile), nil))
		if err != nil {
			t.Fatal(err)
		}
		was := ruleset.Spec{Key: "own", Name: "自定义", Note: "备注", Kind: ruleset.Manual, Text: c.text}
		spec, _ := json.Marshal(was)
		_, err = raw.Exec(`INSERT INTO rulesets(id, spec, created, updated, position) VALUES('own', ?, 1, 2, 99)`, string(spec))
		if err != nil {
			t.Fatal(err)
		}
		raw.Close()
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		entry := must(RuleSets[ruleset.Spec](s).Get("own"))
		var rules []string
		for _, r := range entry.Spec.Local().Rules {
			rules = append(rules, r.String())
		}
		if entry.Spec.Text != c.want || !slices.Equal(rules, c.rules) {
			t.Errorf("%s: %q has %q", c.what, entry.Spec.Text, rules)
		}
		entry.Spec.Text = was.Text
		if entry.Spec != was {
			t.Errorf("%s: %+v", c.what, entry.Spec)
		}
		s.Close()
	}
}
