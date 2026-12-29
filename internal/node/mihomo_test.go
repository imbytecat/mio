package node

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/mihomotest"
)

// holds reports whether Mihomo reads what a setting of a kind holds into a
// type of Go.
func holds(kind, typ string) bool {
	switch kind {
	case "", "secret", "name", "host", "lines":
		return typ == "string" || typ == "DNSPrefer"
	case "int", "port":
		return strings.HasPrefix(strings.TrimPrefix(typ, "u"), "int")
	case "float":
		return typ == "float64"
	case "bytes":
		return typ == "[]uint8"
	case "list", "[]":
		return typ == "[]string"
	case "headers", "{}":
		return typ == "map[string]string"
	case "headers[]":
		return typ == "map[string][]string"
	case "object":
		return typ == "map[string]any"
	}
	if of, ok := strings.CutPrefix(kind, "[]"); ok {
		each, isList := strings.CutPrefix(typ, "[]")
		return isList && holds(of, each)
	}
	if blocks[kind] != nil {
		return typ == "struct"
	}
	return kind == typ // bool
}

// The tables have every type of node of Mihomo with every setting, and what
// that holds. Where they differ, there is a reason.
func TestTablesInMihomo(t *testing.T) {
	reasons := map[string]string{
		"naive.quic": "Stash has it, which becomes a protocol",
	}
	seen := map[string]bool{}
	differs := func(at, how string) {
		if seen[at] = true; reasons[at] == "" {
			t.Errorf("%s %s", at, how)
		}
	}
	var compare func(at string, ours table, theirs mihomotest.Fields)
	compare = func(at string, ours table, theirs mihomotest.Fields) {
		known := map[string]bool{}
		for _, s := range ours {
			known[s.key] = true
			f, ok := theirs[s.key]
			switch {
			case !ok:
				differs(at+s.key, "is no setting of Mihomo")
			case !holds(s.kind, f.Type):
				differs(at+s.key, "holds "+f.Type+" in Mihomo and "+s.kind+" here")
			case f.Fields != nil:
				compare(at+s.key+".", blocks[strings.TrimPrefix(s.kind, "[]")], f.Fields)
			}
		}
		for name := range theirs {
			if !known[name] {
				differs(at+name, "is not in the tables")
			}
		}
	}

	src := mihomotest.Code(t)
	options := func(name, tag string) mihomotest.Fields { return src.Struct("adapter/outbound", name, tag) }
	there := src.Cases("adapter", "ParseProxy")
	if ours, theirs := slices.Sorted(maps.Keys(types)), slices.Sorted(maps.Keys(there)); !slices.Equal(ours, theirs) {
		t.Errorf("types of nodes: Mihomo has\n%v\nand the tables\n%v", theirs, ours)
	}
	for typ, structs := range there {
		theirs := options(structs[0], "proxy")
		// These are for nodes of any type, wherever they are read.
		theirs["smux"] = mihomotest.Field{Type: "struct", Fields: options("SingMuxOption", "proxy")}
		delete(theirs, "type")
		// Mio leaves out what is switched off, so Mihomo never gets to see the setting.
		ours := slices.DeleteFunc(slices.Concat(common, types[typ].settings), func(s setting) bool { return s.key == Disabled })
		compare(typ+".", ours, theirs)
	}
	plugins := map[string]string{"obfs": "simpleObfsOption", "v2ray-plugin": "v2rayObfsOption", "gost-plugin": "gostObfsOption",
		"shadow-tls": "shadowTLSOption", "restls": "restlsOption", "jls": "jlsOption", "kcptun": "kcpTunOption"}
	// ECHOptions are a part of others.
	if ours, theirs := slices.Sorted(maps.Values(plugins)), src.Tagged("adapter/outbound", "obfs"); !slices.Equal(append([]string{"ECHOptions"}, ours...), theirs) {
		t.Errorf("plugins: Mihomo has\n%v\nand the tables\n%v", theirs, ours)
	}
	for name, of := range plugins {
		compare(name+" plugin.", blocks[name+" plugin"], options(of, "obfs"))
	}
	for at := range reasons {
		if !seen[at] {
			t.Errorf("%s does not differ any more", at)
		}
	}
}
