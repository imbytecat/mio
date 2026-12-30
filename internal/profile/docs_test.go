package profile

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/imbytecat/mio/docs"
	"github.com/imbytecat/mio/internal/node"
)

// The guide shows configs that work.
func TestGuideExamples(t *testing.T) {
	blocks := regexp.MustCompile("(?s)```yaml\n(.*?)```").FindAllStringSubmatch(docs.Config, -1)
	if len(blocks) < 3 {
		t.Fatalf("%d examples", len(blocks))
	}
	for i, block := range blocks {
		text := block[1]
		if strings.Contains(text, "节点选择") && !strings.Contains(text, "proxy-groups:") {
			// It goes on with the groups of the first one.
			text += "proxy-groups: [{name: 节点选择, type: select, proxies: [DIRECT]}]\n"
		}
		for _, d := range mustParse(t, text).Place(nil).Check(nothingYet) {
			// Only the first one is a whole config. Others may have to be tidied.
			if d.Level == "error" && d.Fix != FixAdopt || i == 0 {
				t.Errorf("example %d, line %d: %s", i+1, d.Line, d.Message)
			}
		}
	}
}

// It names every setting, and none there is not. Of those for TUN and the many
// kinds of listeners it only has the usual ones.
func TestGuideSettings(t *testing.T) {
	named := map[string]bool{}
	for _, span := range regexp.MustCompile("`([^`\n]+)`").FindAllStringSubmatch(docs.Config, -1) {
		named[span[1]] = true
	}
	var missing []string
	for where, table := range map[string]block{"": settings, "dns.": dnsSettings, "sniffer.": snifferSettings, "proxy-groups.": groupSettings,
		"proxy-providers.": processing, "override.": processing["override"].(block), "fallback-filter.": dnsSettings["fallback-filter"].(block)} {
		for key, of := range table {
			if _, none := of.(gone); !none && !named[key] {
				missing = append(missing, where+key)
			}
		}
	}
	slices.Sort(missing)
	if want := []string{
		// Others say the same.
		"proxy-groups.include-all-providers", "proxy-groups.include-all-proxies", "sniffer.port-whitelist", "sniffer.sniffing",
	}; !slices.Equal(missing, want) {
		t.Errorf("not in the guide: %v", missing)
	}

	known := map[string]bool{"note": true, "disabled": true, "no-resolve": true, "src": true, "lan": true, "tidy": true, interfaceParam: true,
		// Nodes have these.
		"target-sub-rule": true, "reality-opts": true, node.MLKEM: true, "client-fingerprint": true, "chrome": true,
		// And these are about scripts.
		"script": true, "main": true, "env": true, "fetch": true, "undefined": true, "variables": true, "secrets": true}
	for _, name := range groupTypes {
		known[name] = true
	}
	learn(settings, known)
	learn(groupSettings, known)
	learn(processing, known)
	plain := regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	for name := range named {
		if plain.MatchString(name) && !known[name] && !dnsParam.MatchString(name) && node.TypeName(name) == name {
			t.Errorf("the guide names %s, which is no setting", name)
		}
	}
}

// learn collects the names of settings, and the words these can be.
func learn(f form, known map[string]bool) {
	switch f := f.(type) {
	case block:
		for key, of := range f {
			known[key] = true
			learn(of, known)
		}
	case entries:
		learn(f.of, known)
	case list:
		learn(f.of, known)
	case either:
		learn(f.block, known)
	case partly:
		learn(f.block, known)
	case depends:
		learn(f(&yaml.Node{Kind: yaml.MappingNode}), known)
	case scalar:
		if f.is != nil {
			for word := range strings.SplitSeq(strings.ReplaceAll(f.is.name, " 或 ", "、"), "、") {
				known[word] = true
			}
		}
	}
}
