// Package node is Mio's format-neutral layer for proxy nodes. Whatever a
// subscription or a paste is written in, its nodes become proxy mappings in
// one canonical schema: Mihomo's, which covers the most protocols. Processing
// (filters, renames) works on that schema, and each output target renders it
// in its own format.
package node

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/metacubex/mihomo/log"
)

// Converter warnings can include whole share URLs with credentials.
func init() { log.SetLevel(log.SILENT) }

// Node is one proxy in the canonical schema: a Mihomo proxy mapping.
type Node = map[string]any

// Summary is what the panel shows about a node.
type Summary struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Server string `json:"server,omitempty"`
	Port   int    `json:"port,omitempty"`
	Dialer string `json:"dialer,omitempty"`
	UDP    bool   `json:"udp,omitempty"`
	// Source names where the node comes from: a proxy-provider of the
	// config, empty for nodes written in `proxies`.
	Source string `json:"source"`
}

// Describe summarizes a node coming from source.
func Describe(n Node, source string) Summary {
	return Summary{Name: Str(n["name"]), Type: Str(n["type"]), Server: Str(n["server"]), Port: Int(n["port"]),
		Dialer: Str(n["dialer-proxy"]), UDP: Bool(n["udp"]), Source: source}
}

// Str, Int and Bool convert loosely, like Mihomo, which decodes with weakly
// typed input.
func Str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int, int64, uint64, float64, bool:
		return fmt.Sprint(x)
	}
	return ""
}

func Int(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case uint64:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	}
	return 0
}

func Bool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		b, _ := strconv.ParseBool(x)
		return b
	case int:
		return x != 0
	}
	return false
}
