package target

import "testing"

func TestLookup(t *testing.T) {
	for _, id := range []string{"", "mihomo", "Mihomo"} {
		if got, ok := Lookup(id); !ok || got != Mihomo {
			t.Errorf("Lookup(%q) = %v, %v", id, got, ok)
		}
	}
	if _, ok := Lookup("surge"); ok {
		t.Error("found a target Mio does not have")
	}
}
