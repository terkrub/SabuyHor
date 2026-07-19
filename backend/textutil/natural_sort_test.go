package textutil

import (
	"sort"
	"testing"
)

// The reported bug: room lists rendered A1, A10, A11 … A2 because plain string
// ordering compares '1' < '2'. This is the regression guard.
func TestNaturalLess_RoomNumbersSortLikeAHuman(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{
			"letter+number (the reported case)",
			[]string{"A1", "A10", "A11", "A12", "A13", "A14", "A15", "A16", "A2", "A3", "A4", "A7"},
			[]string{"A1", "A2", "A3", "A4", "A7", "A10", "A11", "A12", "A13", "A14", "A15", "A16"},
		},
		{
			"pure numbers",
			[]string{"10", "9", "100", "1", "20", "2"},
			[]string{"1", "2", "9", "10", "20", "100"},
		},
		{
			"floor-style three digits",
			[]string{"310", "101", "205", "1010", "102"},
			[]string{"101", "102", "205", "310", "1010"},
		},
		{
			"multiple blocks",
			[]string{"B2", "A10", "B10", "A2", "C1"},
			[]string{"A2", "A10", "B2", "B10", "C1"},
		},
		{
			"trailing letters",
			[]string{"2B", "10A", "2A", "1A"},
			[]string{"1A", "2A", "2B", "10A"},
		},
		{
			"leading zeros are numerically equal, order stays deterministic",
			[]string{"A07", "A7", "A10"},
			[]string{"A07", "A7", "A10"},
		},
		{
			"prefix sorts before the longer string",
			[]string{"A1", "A", "A1B"},
			[]string{"A", "A1", "A1B"},
		},
		{
			"mixed case groups together",
			[]string{"a10", "A2", "a3"},
			[]string{"A2", "a3", "a10"},
		},
		{
			"thai labels",
			[]string{"ห้อง10", "ห้อง2", "ห้อง1"},
			[]string{"ห้อง1", "ห้อง2", "ห้อง10"},
		},
		{
			"empty string sorts first",
			[]string{"A1", "", "A2"},
			[]string{"", "A1", "A2"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := append([]string(nil), tc.in...)
			sort.SliceStable(got, func(i, j int) bool { return NaturalLess(got[i], got[j]) })
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
}

// A comparator must be a strict weak ordering or sort.Slice can misbehave:
// NaturalLess(a,b) and NaturalLess(b,a) must never BOTH be true.
func TestNaturalLess_IsAntisymmetric(t *testing.T) {
	vals := []string{
		"A1", "A2", "A10", "a1", "A", "", "1", "01", "007", "7",
		"2A", "2B", "10A", "ห้อง1", "ห้อง10", "B-2", "B-10", "A1B", "1A2",
	}
	for _, x := range vals {
		if NaturalLess(x, x) {
			t.Fatalf("NaturalLess(%q, %q) must be false — a value is not less than itself", x, x)
		}
		for _, y := range vals {
			if x == y {
				continue
			}
			if NaturalLess(x, y) && NaturalLess(y, x) {
				t.Fatalf("both NaturalLess(%q,%q) and NaturalLess(%q,%q) are true", x, y, y, x)
			}
		}
	}
}

// Transitivity spot-check on the ordering that matters most.
func TestNaturalLess_Transitive(t *testing.T) {
	if !(NaturalLess("A2", "A10") && NaturalLess("A10", "B1") && NaturalLess("A2", "B1")) {
		t.Fatal("expected A2 < A10 < B1 to be transitive")
	}
}
