package repository

import (
	"fmt"
	"slices"
	"testing"

	"pgregory.net/rapid"
)

// TestApplyWindowProp: Apply cuts an id-ordered list to its keyset window exactly as the naive reference does
// (keep the rows whose id sorts after AfterID, then the first Limit of them; an empty AfterID and a zero Limit do
// not cut), with AfterID drawn on, between, before and after the stored ids, and Limit around the list length.
func TestApplyWindowProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		nums := rapid.SliceOfNDistinct(rapid.IntRange(0, 40), 0, 12, func(i int) int { return i }).Draw(t, "ids")
		slices.Sort(nums)
		rows := make([]string, len(nums))
		for i, n := range nums {
			rows[i] = fmt.Sprintf("id-%02d", n)
		}
		after := rapid.OneOf(rapid.Just(""), rapid.Custom(func(t *rapid.T) string {
			return fmt.Sprintf("id-%02d", rapid.IntRange(-1, 41).Draw(t, "afterN"))
		})).Draw(t, "after")
		limit := rapid.IntRange(-1, len(rows)+1).Draw(t, "limit")

		var want []string
		for _, r := range rows {
			if after == "" || r > after {
				want = append(want, r)
			}
		}
		if limit > 0 && len(want) > limit {
			want = want[:limit]
		}
		got := Apply(Window{AfterID: after, Limit: limit}, slices.Clone(rows), func(s string) string { return s })
		if len(got) != len(want) || (len(want) > 0 && !slices.Equal(got, want)) {
			t.Fatalf("Apply(after %q, limit %d) over %v = %v, want %v", after, limit, rows, got, want)
		}
	})
}
