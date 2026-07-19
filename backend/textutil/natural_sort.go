package textutil

import (
	"strings"
	"unicode"
)

// NaturalLess compares two strings the way a human orders room numbers:
// embedded digit runs compare NUMERICALLY, everything else lexically.
//
// Plain string ordering (what Mongo and Go's `<` do) puts "A10" before "A2",
// because it compares '1' < '2' character by character. Room numbers are the
// canonical case — an apartment listing A1, A10, A11 … A2 looks broken to the
// owner, and this ordering leaks into every room dropdown, bill list and LINE
// message that shows rooms in sequence.
//
// Comparison walks both strings in parallel, chunk by chunk:
//   - two digit runs   → compare as numbers (leading zeros ignored; on a tie the
//     longer raw run sorts first so "007" and "7" are stable rather than equal)
//   - anything else    → compare rune by rune, case-insensitively first so "a2"
//     and "A10" order sensibly, falling back to the raw
//     comparison so distinct strings never compare equal
//
// Examples: A1 < A2 < A10 < B1 · 1 < 2 < 10 · 2A < 2B < 10A
func NaturalLess(a, b string) bool {
	ar, br := []rune(a), []rune(b)
	i, j := 0, 0
	for i < len(ar) && j < len(br) {
		ad, bd := unicode.IsDigit(ar[i]), unicode.IsDigit(br[j])

		if ad && bd {
			// Consume both digit runs whole, then compare numerically.
			si, sj := i, j
			for i < len(ar) && unicode.IsDigit(ar[i]) {
				i++
			}
			for j < len(br) && unicode.IsDigit(br[j]) {
				j++
			}
			na := strings.TrimLeft(string(ar[si:i]), "0")
			nb := strings.TrimLeft(string(br[sj:j]), "0")
			// Compared as numbers: fewer digits = smaller value. Same length
			// falls through to a plain lexical compare of the digits.
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			// Numerically equal ("07" vs "7") — keep it deterministic.
			if ra, rb := string(ar[si:i]), string(br[sj:j]); ra != rb {
				return ra < rb
			}
			continue
		}

		if ar[i] != br[j] {
			// Case-insensitive first so "a2" sorts next to "A2", not after "Z1".
			la, lb := unicode.ToLower(ar[i]), unicode.ToLower(br[j])
			if la != lb {
				return la < lb
			}
			return ar[i] < br[j]
		}
		i++
		j++
	}
	// One is a prefix of the other — the shorter sorts first ("A" < "A1").
	return len(ar)-i < len(br)-j
}
