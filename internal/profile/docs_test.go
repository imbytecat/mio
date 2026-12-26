package profile

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/docs"
)

// The guide shows configs that work and names every common setting.
func TestConfigGuide(t *testing.T) {
	blocks := regexp.MustCompile("(?s)```yaml\n(.*?)```").FindAllStringSubmatch(docs.Config, -1)
	if len(blocks) < 2 {
		t.Fatalf("%d examples", len(blocks))
	}
	for i, block := range blocks {
		c := mustParse(t, block[1])
		for _, d := range c.Place(nil).Check() {
			// Only the first one is a whole config.
			if d.Level == "error" || i == 0 {
				t.Errorf("example %d, line %d: %s", i+1, d.Line, d.Message)
			}
		}
	}
	_, types, _ := strings.Cut(docs.Config, "可以直接使用的规则类型：")
	types, _, _ = strings.Cut(types, "\n## ")
	names := regexp.MustCompile("`([A-Z][A-Z0-9-]+)`").FindAllStringSubmatch(types, -1)
	if len(names) < 20 {
		t.Errorf("%d rule types", len(names))
	}
	for _, name := range names {
		if r := ParseRule(name[1] + ",x,Proxy"); strings.HasPrefix(r.Err, "未知规则类型") {
			t.Errorf("the guide names %s: %s", name[1], r.Err)
		}
	}
	var missing []string
	var look func(s *setting, at string)
	look = func(s *setting, at string) {
		for key, in := range s.keys {
			if !strings.Contains(docs.Config, "`"+key+"`") && !strings.Contains(docs.Config, "`"+key+"：") {
				missing = append(missing, at+key)
			}
			if !in.named {
				look(in, at+key+".")
			}
		}
	}
	look(configSettings, "")
	look(groupSettings, "proxy-groups.")
	// Read for the configs people bring along; include-all says the same,
	// and sub-rules are refused.
	missing = slices.DeleteFunc(missing, func(key string) bool {
		return key == "proxy-groups.include-all-proxies" || key == "proxy-groups.include-all-providers" || key == "sub-rules"
	})
	slices.Sort(missing)
	if len(missing) > 0 {
		t.Errorf("not in the guide: %v", missing)
	}
}
