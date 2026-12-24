package target

import (
	"cmp"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/imbytecat/mio/internal/kerneltest"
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
	"global.utls_imitate":            "chrome_auto",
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

// readSettings has a kernel read every setting there is a form for: with
// each value to choose, or a sensible one.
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
  - {name: Auto, type: url-test, proxies: [A, B]%[2]s}
  - {name: Balance, type: load-balance, strategy: consistent-hashing, proxies: [A, B]%[2]s}
rules: ["DOMAIN,a.example.com,Auto", "DOMAIN,b.example.com,Balance", "MATCH,Select"]
%[3]s
`
	// A section with one setting, as deep as it is.
	section := func(path []string, value string) string {
		return target.ID + ": {" + strings.Join(path, ": {") + ": " + value + strings.Repeat("}", len(path))
	}
	read := func(name string, group bool, path []string, value string) error {
		own := section(path, value)
		if !group {
			return r.check(t, fmt.Sprintf(text, "", "", own))
		}
		// Only groups that test their nodes have most of the settings.
		choosing := ""
		if slices.Contains([]string{"name", "policy", "interrupt_exist_connections", "hidden", "icon", "disable-udp"}, name) {
			choosing = ", " + own
		}
		if name == "name" {
			return r.check(t, fmt.Sprintf(text, choosing, "", ""))
		}
		return r.check(t, fmt.Sprintf(text, choosing, ", "+own, ""))
	}
	each := func(group bool, settings []Setting) {
		for _, s := range settings {
			name := strings.Join(s.Path, ".")
			var values []string
			switch s.Kind {
			case Switch:
				values = []string{"true", "false"}
			case Choice:
				for _, o := range s.Options {
					values = append(values, `"`+o.Value+`"`)
				}
			case List:
				values = []string{"[" + s.Default + "]"}
			case Text:
				values = []string{strconv.Quote(cmp.Or(settingValues[name], s.Default))}
			default:
				values = []string{cmp.Or(settingValues[name], s.Default)}
			}
			if name == "ntp.enabled" {
				values = []string{"true, server: time.apple.com"}
			}
			for _, value := range values {
				if value == `""` {
					// The panel takes the setting out.
					continue
				}
				err := read(name, group, s.Path, value)
				switch {
				case err == nil:
				case name == "route.override_android_vpn" && strings.Contains(err.Error(), "only supported on Android"):
				case runtime.GOOS != "linux" && strings.Contains(err.Error(), "only supported on"):
				default:
					t.Errorf("%s: %s: %v", name, value, err)
				}
			}
			// That says nothing unless the kernel looks at the setting at
			// all, so give it a value it cannot take either.
			if err := read(name, group, s.Path, "{no: {such: value}}"); err == nil && (target != Dae || name != "name") {
				t.Errorf("%s: anything goes", name)
			}
		}
	}
	for _, g := range target.Settings {
		each(false, g.Settings)
	}
	each(true, target.GroupSettings)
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
