package target

import (
	"cmp"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/kerneltest"
	"github.com/imbytecat/mio/internal/profile"
)

// The kernels have the last word on what the targets write.

// kernels are the programs that read what a target writes.
var kernels = map[*Target]kerneltest.Kernel{Mihomo: kerneltest.Mihomo, SingBox: kerneltest.SingBox, Dae: kerneltest.Dae}

// reader has the kernel of a target read profiles, with the Geo databases of
// the tests.
type reader struct {
	target *Target
	kernel kerneltest.Kernel
	// dir keeps what the kernel downloads.
	dir, geoBase string
}

func newReader(t *testing.T, target *Target) reader {
	t.Helper()
	k := kernels[target]
	k.Program(t)
	// What devices get their Geo databases from.
	mio := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch name := path.Base(r.URL.Path); name {
		case "geosite":
			w.Write(geoSite)
		case "geoip":
			w.Write(geoIP)
		default:
			w.Write(geoSet(t, name))
		}
	}))
	t.Cleanup(mio.Close)
	return reader{target, k, t.TempDir(), mio.URL}
}

// check renders a profile and returns what the kernel has against it.
func (r reader) check(t *testing.T, text string) error {
	t.Helper()
	out, _, err := r.target.Render(planned(t, text, r.geoBase))
	if err != nil {
		t.Fatal(err)
	}
	return r.kernel.Check(t, r.dir, out)
}

func TestProfilesInMihomo(t *testing.T)  { readProfiles(t, Mihomo) }
func TestProfilesInSingBox(t *testing.T) { readProfiles(t, SingBox) }
func TestProfilesInDae(t *testing.T)     { readProfiles(t, Dae) }

func readProfiles(t *testing.T, target *Target) {
	r := newReader(t, target)
	for name, text := range profiles(t) {
		if err := r.check(t, withDatFiles(text)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// withDatFiles has Mihomo read the Geo databases in the one form geotest
// builds.
func withDatFiles(text string) string {
	if strings.Contains(text, "\nmihomo:\n") {
		return strings.Replace(text, "\nmihomo:\n", "\nmihomo:\n  geodata-mode: true\n", 1)
	}
	return text + "\nmihomo: {geodata-mode: true}\n"
}

func TestSettingsInMihomo(t *testing.T)  { readSettings(t, Mihomo) }
func TestSettingsInSingBox(t *testing.T) { readSettings(t, SingBox) }
func TestSettingsInDae(t *testing.T)     { readSettings(t, Dae) }

// settingValues are values for the settings whose examples are none.
var settingValues = map[string]string{
	"external-ui-name":               "ui",
	"global.check_interval":          "30s",
	"global.check_tolerance":         "50ms",
	"keep-alive-interval":            "30",
	"keep-alive-idle":                "600",
	"inbounds.tun-in.interface_name": "utun9",
	"route.default_mark":             "255",
	"dns.client_subnet":              "1.2.3.0/24",
	"icon":                           "https://example.com/icon.png",
	"experimental.clash_api.external_ui_download_detour": "Select",
}

// triedValues go into every setting. Most settings take a few of them.
var triedValues = []string{"true", `"true"`, "yes", "5", `"5"`, "-1", "1.5", "0x10", "abc", `""`, "30s", "1.5h", "1d", "-30s",
	"192.168.0.1", "192.168.0.0/16", "[192.168.0.0/16]", "[192.168.0.1]", "[443, 8000-9000]", "[80/90]", "[70000]",
	`["+.a.com", .a.com, a.*.com, Mijia Cloud]`, `["a*b.com"]`, "[+.]", "200/204", `"200,204"`, "200-299", `"*"`, `"8.8.8.8:53"`, `"8.8.8.8:0"`,
	`"http://a.com,1.1.1.1"`, "../x", "chrome", "{no: {such: value}}"}

// stricterThan has what kernels take although it cannot work, or only works by
// chance, and Mio does not. An entry without values is for all of them.
var stricterThan = map[*Target]map[string][]string{
	Mihomo: {
		// It takes the lowest 16 bits, and passes over what is empty.
		"sniffer.sniff.HTTP.ports": {"[70000]", `""`}, "sniffer.sniff.TLS.ports": {"[70000]", `""`}, "sniffer.sniff.QUIC.ports": {"[70000]", `""`},
		// Neither is a network, so nobody is let in or kept out by it.
		"lan-allowed-ips": {`""`, "{no: {such: value}}"}, "lan-disallowed-ips": {`""`, "{no: {such: value}}"},
		"skip-auth-prefixes": {`""`, "{no: {such: value}}"},
	},
	SingBox: {
		"inbounds.tun-in.udp_timeout": {"-1", "-30s"}, "idle_timeout": {"-30s"},
	},
	Dae: {
		"global.sniffing_timeout": {"-30s"}, "global.check_tolerance": {"-30s"},
		// These are only looked at when dae is at work.
		"global.tcp_check_url": nil, "global.udp_check_dns": nil, "tcp_check_url": nil, "global.bootstrap_resolver": {`"8.8.8.8:0"`},
		"dns.ipversion_prefer": {"-1", "0x10"},
		// Mio finds another name for the group.
		"name": nil,
	},
}

// readSettings compares what Mio says about the settings there is a form for
// with what a kernel does: the kernel has to take what Mio takes, and the other
// way round.
func readSettings(t *testing.T, target *Target) {
	r := newReader(t, target)
	const text = `
mixed-port: 7890
external-controller: 127.0.0.1:9090
tun: {enable: true}
dns: {enable: true, nameserver: [223.5.5.5]}
sniffer: {enable: true, sniff: {HTTP: {}, TLS: {}, QUIC: {}}}
proxies:
  - {name: A, type: ss, server: 192.0.2.1, port: 1, cipher: aes-128-gcm, password: p}
  - {name: B, type: ss, server: 192.0.2.2, port: 1, cipher: aes-128-gcm, password: p}
proxy-groups:
  - {name: Select, type: select, proxies: [A, B]%[1]s}
  - {name: Fastest, type: url-test, proxies: [A, B]%[2]s}
  - {name: First, type: fallback, proxies: [A, B]%[2]s}
  - {name: Steady, type: load-balance, strategy: consistent-hashing, proxies: [A, B]%[2]s}
  - {name: Sticky, type: load-balance, strategy: sticky-sessions, proxies: [A, B]%[2]s}
  - {name: Turns, type: load-balance, strategy: round-robin, proxies: [A, B]%[2]s}
rules:
  - DOMAIN,a.example.com,Fastest
  - DOMAIN,b.example.com,First
  - DOMAIN,c.example.com,Steady
  - DOMAIN,d.example.com,Sticky
  - DOMAIN,e.example.com,Turns
  - MATCH,Select
%[3]s
`
	try := func(group bool, s Setting) {
		name := strings.Join(s.Path, ".")
		// A section with one setting, as deep as it is.
		config := func(value string) string {
			section := target.ID + ": {" + strings.Join(s.Path, ": {") + ": " + value + strings.Repeat("}", len(s.Path))
			switch {
			case !group:
				return fmt.Sprintf(text, "", "", section)
			case name == "name":
				// Each group has another.
				return fmt.Sprintf(text, ", "+section, "", "")
			}
			// Groups of any type have it, and only those it is for keep it.
			return fmt.Sprintf(text, ", "+section, ", "+section, "")
		}
		var good []string
		switch example := cmp.Or(settingValues[name], s.Default); s.Kind {
		case Switch:
			good = []string{"true", "false"}
		case Choice:
			for _, o := range s.Options {
				if o.Value != "" {
					good = append(good, strconv.Quote(o.Value))
				}
			}
		case List:
			good = []string{"[" + example + "]"}
		case Text:
			good = []string{strconv.Quote(example)}
		default:
			good = []string{example}
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := r
			r.dir = t.TempDir()
			for i, value := range slices.Concat(good, triedValues) {
				c, err := profile.Parse([]byte(config(value)))
				if err != nil {
					t.Fatal(err)
				}
				says := target.Check(c)
				mistaken := slices.ContainsFunc(says, func(d profile.Diagnostic) bool { return d.Level == "error" })
				out, _, err := target.Render(unchecked(t, config(value), r.geoBase))
				if err != nil {
					// So Mio does not take it either.
					if i < len(good) {
						t.Errorf("%s: %v", value, err)
					}
					continue
				}
				refuses := r.kernel.Check(t, r.dir, out)
				if refuses != nil && strings.Contains(refuses.Error(), "only supported on") {
					// It got as far as the system it is on.
					refuses = nil
				}
				strict, any := stricterThan[target][name]
				switch {
				case i < len(good) && (says != nil || refuses != nil):
					t.Errorf("%s: %v, %v", value, says, refuses)
				case refuses != nil && says == nil:
					t.Errorf("%s: Mio takes it, but %v", value, refuses)
				case refuses == nil && mistaken && !(any && strict == nil) && !slices.Contains(strict, value):
					t.Errorf("%s: %v, but %s takes it", value, says, target.Name)
				}
			}
		})
	}
	for _, g := range target.Settings {
		for _, s := range g.Settings {
			try(false, s)
		}
	}
	for _, s := range target.GroupSettings {
		try(true, s)
	}
}

// geoSet is the file Mio has for a category under a name.
func geoSet(t *testing.T, name string) []byte {
	t.Helper()
	kind, code, ok := GeoSet(name)
	if !ok {
		t.Errorf("a kernel asks for %s", name)
		return nil
	}
	out, err := EncodeGeoSet(geoRules(t, kind, code))
	if err != nil {
		t.Error(err)
	}
	return out
}
