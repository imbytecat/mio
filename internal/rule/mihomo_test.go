package rule

import (
	"maps"
	"slices"
	"testing"

	"github.com/imbytecat/mio/internal/mihomotest"
)

func TestTypesInMihomo(t *testing.T) {
	there := slices.Sorted(maps.Keys(mihomotest.Code(t).Cases("rules", "ParseRule")))
	if known := slices.Sorted(maps.Keys(clashTypes)); !slices.Equal(known, there) {
		t.Errorf("Mihomo has\n%v\nand Mio knows\n%v", there, known)
	}
}
