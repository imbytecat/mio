package target

import "testing"

// One plan serves every format, in any order.
func TestPlanServesAll(t *testing.T) {
	for name, text := range profiles(t) {
		p := planned(t, text, geoBase)
		for range 2 {
			for _, target := range All {
				want, _ := render(t, target, text)
				got, _, err := target.Render(p)
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != want {
					t.Errorf("%s: %s is different after other formats", name, target.Name)
				}
			}
		}
	}
}
