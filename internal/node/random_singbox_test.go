package node_test

import (
	"encoding/json"
	"testing"

	"github.com/imbytecat/mio/internal/kerneltest"
	"github.com/imbytecat/mio/internal/node"
	"github.com/imbytecat/mio/internal/profile"
	"github.com/imbytecat/mio/internal/target"
)

func TestRandomNodesInSingBox(t *testing.T) {
	kerneltest.SingBox.Program(t)
	nodes := node.RandomNodes(t, 1, 300)
	names := make([]string, len(nodes))
	for i, n := range nodes {
		names[i] = n["name"].(string)
	}
	text, err := json.Marshal(map[string]any{"proxies": nodes, "rules": []string{"MATCH,G"},
		"proxy-groups": []any{map[string]any{"name": "G", "type": "select", "proxies": names}}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := profile.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := c.Place(nil).Plan(profile.Sources{})
	if err != nil {
		t.Fatal(err)
	}
	config, _, err := target.SingBox.Render(plan)
	if err != nil {
		t.Fatal(err)
	}
	kerneltest.SingBox.Accepts(t, "random nodes", config)
}
