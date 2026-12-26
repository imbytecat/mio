// Package spell finds what a misspelled word was meant to be.
package spell

// Nearest is the word most like the given one, "" when none is much like it.
func Nearest(word string, words []string) string {
	best, least := "", len(word)/3+1
	for _, other := range words {
		if d := distance(word, other); d < least {
			best, least = other, d
		}
	}
	return best
}

// distance counts the letters to add, drop or change to turn a into b.
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		diagonal := row[0]
		row[0] = i + 1
		for j := range len(b) {
			change := diagonal
			if a[i] != b[j] {
				change++
			}
			diagonal = row[j+1]
			row[j+1] = min(change, row[j]+1, diagonal+1)
		}
	}
	return row[len(b)]
}
