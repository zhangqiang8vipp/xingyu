package doc

import "testing"

// docListLimit honors an explicit 1..50 limit (so the SQL LIMIT receives the caller's value)
// and only falls back to the legacy 50 for out-of-range values.
func TestDocListLimit(t *testing.T) {
	for _, tc := range []struct{ in, want int }{
		{1, 1},
		{2, 2},
		{25, 25},
		{50, 50},
		{0, 50},
		{-5, 50},
		{51, 50},
	} {
		if got := docListLimit(tc.in); got != tc.want {
			t.Errorf("docListLimit(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}
