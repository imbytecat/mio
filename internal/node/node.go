// Package node is Mio's format-neutral layer for proxy nodes. Whatever a
// subscription or a paste is written in, its nodes become proxy mappings in
// one canonical schema: the one of Clash as Mihomo has extended it, which
// covers the most protocols. Processing (filters, renames) works on that
// schema, and each output target writes it in its own format.
package node

import (
	"fmt"
	"strconv"
	"strings"
)

// Node is one proxy in the canonical schema.
type Node = map[string]any

// Summary is what the panel shows about a node.
type Summary struct {
	Name   string
	Type   string
	Server string
	Port   int
	Dialer string
	// UDP says that connections over it can go through the node, as far as Mio
	// knows its type.
	UDP bool
}

// Describe summarizes a node.
func Describe(n Node) Summary {
	typ := Str(n["type"])
	return Summary{Name: Str(n["name"]), Type: typ, Server: Str(n["server"]), Port: Int(n["port"]),
		Dialer: Str(n["dialer-proxy"]), UDP: types[typ].title != "" && TakesUDP(n)}
}

// Str, Int and Bool convert loosely, as clients of the schema do: a port in
// quotes is as good as a number.
func Str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int, int64, uint64, bool:
		return fmt.Sprint(x)
	case float64:
		// Never with an exponent, which no client reads.
		return strconv.FormatFloat(x, 'f', -1, 64)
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

func Bool(v any) bool { b, _ := truth(v); return b }
