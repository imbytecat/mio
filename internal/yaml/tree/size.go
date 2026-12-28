package tree

import "errors"

// MaxValues is how much a text may have in it to be read as a tree. Every value
// takes hundreds of bytes then, and in a text someone made to do harm there is
// one for every other byte.
const MaxValues = 1 << 20

// ErrTooMuch is for a text with more in it than Mio reads.
var ErrTooMuch = errors.New("内容过多")

// Values is how many values a text of YAML or JSON has at most, going by the
// characters that come in front of one. A key counts together with what it has,
// and a comment as two, as it takes that much. Telling so takes no memory.
func Values[T string | []byte](text T) int {
	n := 1
	for i := range len(text) {
		switch text[i] {
		case ',', ':', '[', '{', '?':
			n++
		case '#':
			n += 2
		case '-':
			// In front of anything one can see, it is part of a text.
			if i+1 == len(text) || text[i+1] <= ' ' || text[i+1] > '~' {
				n++
			}
		}
	}
	return n
}
