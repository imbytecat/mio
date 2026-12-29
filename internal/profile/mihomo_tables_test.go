package profile

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/mihomotest"
)

// differences between the tables of settings and what Mihomo reads. For each,
// there has to be a reason.
type differences struct {
	t       *testing.T
	reasons map[string]string
	seen    map[string]bool
}

func (d *differences) add(at, how string) {
	d.t.Helper()
	if d.seen[at] = true; d.reasons[at] == "" {
		d.t.Errorf("%s %s", at, how)
	}
}

// compare goes through the settings of a block, and those in them.
func (d *differences) compare(at string, ours block, theirs mihomotest.Fields) {
	d.t.Helper()
	for name, of := range ours {
		f, ok := theirs[name]
		if _, removed := of.(gone); removed {
			// Mihomo may still have the field, to say so.
			continue
		}
		if !ok {
			d.add(at+name, "is no setting of Mihomo")
			continue
		}
		d.fits(at+name, of, f)
	}
	for name := range theirs {
		if _, known := ours[name]; !known {
			d.add(at+name, "is not in the tables")
		}
	}
}

// most are the highest numbers of the Go types there are for them.
var most = map[string]int{"int": math.MaxInt, "int64": math.MaxInt64, "uint": math.MaxInt, "uint16": math.MaxUint16, "uint32": math.MaxUint32}

func (d *differences) fits(at string, of form, f mihomotest.Field) {
	d.t.Helper()
	fits := true
	switch of := of.(type) {
	case nil:
		// Nodes, groups and rules, which are read elsewhere.
		return
	case depends:
		d.fits(at, of(nil), f)
		return
	case block:
		if fits = f.Type == "struct"; fits {
			d.compare(at+".", of, f.Fields)
		}
	case entries:
		each, isMapping := strings.CutPrefix(f.Type, "map[string]")
		if fits = isMapping; fits && each != "any" {
			d.fits(at, of.of, mihomotest.Field{Type: each, Fields: f.Fields})
		}
	case list:
		each, isList := strings.CutPrefix(f.Type, "[]")
		if fits = isList; fits {
			d.fits(at, of.of, mihomotest.Field{Type: each, Fields: f.Fields})
		}
	case partly:
		fits = f.Type == "map[string]any"
	case either:
		if fits = f.Fields != nil; fits {
			d.compare(at+".", of.block, f.Fields)
		}
	case scalar:
		limit, isNumber := most[f.Type]
		switch of.kind {
		case aSwitch:
			fits = f.Type == "bool"
		case aNumber:
			fits = isNumber && of.most <= limit && (of.least >= 0 || !strings.HasPrefix(f.Type, "u"))
		default:
			fits = !isNumber && f.Type != "bool" && f.Type != "struct" && !strings.HasPrefix(f.Type, "[]") && !strings.HasPrefix(f.Type, "map[")
		}
	}
	if !fits {
		d.add(at, fmt.Sprintf("holds %s in Mihomo and %+v here", f.Type, of))
	}
}

// The tables have every setting of Mihomo, and what it holds. What they have on
// purpose in another way is listed here.
func TestTablesInMihomo(t *testing.T) {
	const (
		library = "the library has it"
		device  = "it is about a file of the device"
		mio     = "Mio downloads it"
		v2ray   = "it names an outbound of the V2Ray at the other end"
		off     = "Mio leaves out what is switched off"
	)
	d := &differences{t, map[string]string{
		"proxy-providers.type": library, "proxy-providers.url": library, "proxy-providers.payload": library,
		"proxy-providers.interval": library, "proxy-providers.header": library, "proxy-providers.path": device,
		"proxy-providers.proxy": mio, "proxy-providers.size-limit": mio, "proxy-providers.disabled": off, "proxy-groups.disabled": off,
		"proxy-providers.health-check":           "groups test their members",
		"proxy-providers.age-secret-key":         "it is for files of Mihomo's own",
		"proxy-providers.override.override-expr": "it is a language of its own, for what the library can do as well",

		"rule-providers.type": library, "rule-providers.url": library, "rule-providers.payload": library,
		"rule-providers.interval": library, "rule-providers.path": device, "rule-providers.path-in-bundle": device,
		"rule-providers.proxy": mio, "rule-providers.size-limit": mio, "rule-providers.header": "lists are for everybody",
		"rule-providers.behavior": "Mio finds out", "rule-providers.format": "Mio finds out",

		"listeners.tlsmirror-config.connection-enrolment.primary-ingress-outbound": v2ray,
		"listeners.tlsmirror-config.connection-enrolment.primary-egress-outbound":  v2ray,
	}, map[string]bool{}}
	src := mihomotest.Code(t)
	d.compare("", settings, src.Struct("config", "RawConfig", "yaml"))

	groups := src.Cases("adapter/outboundgroup", "ParseProxyGroup")
	options := src.Struct("adapter/outboundgroup", "GroupCommonOption", "group")
	for _, of := range groups {
		for _, name := range of {
			maps.Copy(options, src.Struct("adapter/outboundgroup", name, "group"))
		}
	}
	// Mihomo only knows relay to say that it is gone.
	delete(groups, "relay")
	if known, there := slices.Sorted(slices.Values(groupTypes)), slices.Sorted(maps.Keys(groups)); !slices.Equal(known, there) {
		t.Errorf("types of groups: Mihomo has %v, and Mio knows %v", there, known)
	}
	d.compare("proxy-groups.", groupSettings, options)

	d.compare("proxy-providers.", processing, src.Struct("adapter/provider", "proxyProviderSchema", "provider"))
	d.compare("rule-providers.", block{}, src.Struct("rules/provider", "ruleProviderSchema", "provider"))

	types := src.Cases("listener", "ParseListener")
	if known, there := slices.Sorted(slices.Values(listenerTypes)), slices.Sorted(maps.Keys(types)); !slices.Equal(known, there) {
		t.Errorf("types of listeners: Mihomo has %v, and Mio knows %v", there, known)
	}
	// Listeners have hundreds of settings. The tables have those that say
	// something about the rest of the config.
	all := mihomotest.Fields{"type": {Type: "string"}}
	about := regexp.MustCompile(`(proxy|rule|outbound|-set)$`)
	var look func(at string, fields mihomotest.Fields)
	look = func(at string, fields mihomotest.Fields) {
		for name, f := range fields {
			if at == "" {
				all[name] = f
			}
			if about.MatchString(name) && (at != "" || listener.block[name] == nil) && listener.inside[name] == nil {
				d.add("listeners."+at+name, "is not in the tables")
			}
			look(at+name+".", f.Fields)
		}
	}
	for _, name := range src.Tagged("listener/inbound", "inbound") {
		// Some are only a part of a listener.
		if fields := src.Struct("listener/inbound", name, "inbound"); fields["listen"].Type != "" {
			look("", fields)
		}
	}
	for name, of := range listener.block {
		d.fits("listeners."+name, of, all[name])
	}
	for at := range d.reasons {
		if !d.seen[at] {
			t.Errorf("%s does not differ any more", at)
		}
	}
}

// The panel shows what applies while a setting is not in a config, which has to
// be what Mihomo goes by.
func TestDefaultsInMihomo(t *testing.T) {
	const file = "../../web/src/lib/defaults.json"
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var ours map[string]any
	if err := json.Unmarshal(data, &ours); err != nil {
		t.Fatal(err)
	}
	// What Mihomo makes of nothing, where its defaults leave it at that.
	unset := map[string]any{
		"geodata-mode": false, "geosite-matcher": "succinct", "tun.mtu": 9000., "dns.cache-algorithm": "lru",
	}
	// The words for what has a name in its code.
	words := map[string]string{
		"T.Rule": "rule", "log.INFO": "info", "process.FindProcessStrict": "strict", "C.TunMips": "mips",
		"C.DNSMapping": "redir-host", "C.FilterBlackList": "blacklist",
	}
	var compare func(at string, ours, theirs map[string]any, known mihomotest.Fields)
	compare = func(at string, ours, theirs map[string]any, known mihomotest.Fields) {
		for name, value := range ours {
			their := theirs[name]
			if inner, ok := value.(map[string]any); ok {
				of, _ := their.(map[string]any)
				compare(at+name+".", inner, of, known[name].Fields)
				continue
			}
			if text, ok := their.(string); ok {
				their = cmp.Or(words[text], text)
			}
			if their == nil {
				their = unset[at+name]
			}
			if their == nil && known[name].Type == "bool" {
				their = false
			}
			if !reflect.DeepEqual(value, their) {
				t.Errorf("%s: %s%s is %v, and in Mihomo %v", file, at, name, value, their)
			}
		}
	}
	src := mihomotest.Code(t)
	compare("", ours, src.Values("config", "DefaultRawConfig", "yaml"), src.Struct("config", "RawConfig", "yaml"))
}
