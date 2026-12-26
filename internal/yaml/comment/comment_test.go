package comment

import (
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestLines(t *testing.T) {
	const banner, own = "# ---- 广告 ----\n\n", "  # 常见的\n"
	if alone, right := Apart(banner + own); alone != banner || right != own {
		t.Errorf("%q and %q", alone, right)
	}
	if alone, right := Apart(own); alone != "" || right != own {
		t.Errorf("%q and %q", alone, right)
	}
	if IsParted(own) || !IsParted("\n"+own) || !IsParted("  \n") || IsParted("") {
		t.Error("only a blank line parts")
	}
	for _, tt := range []struct{ name, got, want string }{
		{"without the gap above", WithoutGap("\n  \n" + own + "\n"), own + "\n"},
		{"without the end below", WithoutEnd("\n" + own + " \n\n"), "\n" + own},
		{"nothing but a gap", WithoutEnd("\n\n"), ""},
		{"gaps that meet are one", Stacked(banner, "\n"+own), banner + own},
		{"a comment keeps the gap below it", Stacked(own, "\n"+own), own + "\n" + own},
		{"aligned", Aligned("    # a\n\n      # b\n"), "# a\n\n  # b\n"},
		{"only comments", Only("\n  # a\n \n# b\n"), "# a\n# b\n"},
		{"those behind something", Lines("# a", "", "# b"), "# a\n# b\n"},
	} {
		if tt.got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, tt.got, tt.want)
		}
	}
}

func TestOf(t *testing.T) {
	value := &yaml.Node{Kind: yaml.ScalarNode, Value: "1", LineComment: "# behind"}
	key := &yaml.Node{Kind: yaml.ScalarNode, Value: "a", HeadComment: "\n  # above\n"}
	m := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{key, value}, LineComment: "# of all", FootComment: "# below\n"}
	if got := Of(m); got != "# of all\n# above\n# behind\n# below\n" {
		t.Errorf("%q", got)
	}
	if got := In(m); got != "# above\n# behind\n# below\n" {
		t.Errorf("%q", got)
	}
	Drop(m)
	if got := Of(m); got != "" {
		t.Errorf("%q", got)
	}
}
