package kerneltest

import "testing"

// A kernel that takes anything proves nothing.

func TestChecksInMihomo(t *testing.T) {
	checks(t, Mihomo, "mixed-port: 7890\n", "mixed-port: {no: port}\n")
}
func TestChecksInSingBox(t *testing.T) {
	checks(t, SingBox, `{"outbounds": [{"type": "direct", "tag": "out"}]}`, `{"outbounds": [{"type": "direct", "tog": "out"}]}`)
}
func TestChecksInDae(t *testing.T) {
	checks(t, Dae, "global {\n    wan_interface: auto\n}\nrouting {\n    fallback: direct\n}\n", "global {\n    wan_interface: auto\n}\nrouting {\n    fallback: nowhere\n}\n")
}

func checks(t *testing.T, k Kernel, good, bad string) {
	k.Accepts(t, "a small config", []byte(good))
	if err := k.Check(t, t.TempDir(), []byte(bad)); err == nil {
		t.Errorf("%s takes one with a mistake as well", k.Name)
	}
}
