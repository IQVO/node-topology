package shared

import (
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"pgregory.net/rapid"
)

var propIDShape = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)

// propIDRunes mixes the id alphabet (with the ends of each range) and characters just outside it, three in four
// from the valid set, so both accepted and refused ids are common at 100 checks.
var propIDRunes = rapid.OneOf(
	rapid.SampledFrom([]rune("azAZ09mQ5._:-")), rapid.SampledFrom([]rune("azAZ09mQ5._:-")), rapid.SampledFrom([]rune("azAZ09mQ5._:-")),
	rapid.SampledFrom([]rune("`{@[/;  \x00é~")),
)

// TestValidIDProp: an id is valid exactly when it is 1 to MaxID characters of A-Z a-z 0-9 . _ : -, starting with a
// letter or a digit (the documented shape, as a regular expression oracle), including the length boundaries.
func TestValidIDProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.OneOf(
			rapid.StringOfN(propIDRunes, 0, MaxID+2, -1),
			rapid.Custom(func(t *rapid.T) string { // exactly MaxID-1, MaxID or MaxID+1 valid characters
				return "a" + strings.Repeat(rapid.SampledFrom([]string{"b", "9", "-"}).Draw(t, "fill"), rapid.IntRange(MaxID-2, MaxID).Draw(t, "n"))
			}),
		).Draw(t, "id")
		if got, want := ValidID(s), propIDShape.MatchString(s); got != want {
			t.Fatalf("ValidID(%q) = %v, the shape says %v", s, got, want)
		}
	})
}

// propTextValid is the documented free-text rule written out: non-blank, trimmed, at most limit characters (not
// bytes), no C0 control character and no DEL.
func propTextValid(s string, limit int) bool {
	if s == "" || strings.TrimSpace(s) != s || utf8.RuneCountInString(s) > limit {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// TestValidTextNProp: free text is accepted exactly when the written-out rule accepts it, for limits drawn around
// the text's own length (limit-1, limit, limit+1 in characters, multi-byte characters included).
func TestValidTextNProp(t *testing.T) {
	runes := rapid.OneOf(
		rapid.SampledFrom([]rune("abcXYZ09é€ ")), rapid.SampledFrom([]rune("abcXYZ09é€ ")),
		rapid.SampledFrom([]rune("\x00\x1f\x7f\t\n ~!")),
	)
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.StringOfN(runes, 0, 12, -1).Draw(t, "text")
		limit := max(utf8.RuneCountInString(s)+rapid.IntRange(-1, 1).Draw(t, "slack"), 0)
		if got, want := ValidTextN(s, limit), propTextValid(s, limit); got != want {
			t.Fatalf("ValidTextN(%q, %d) = %v, the rule says %v", s, limit, got, want)
		}
		if got, want := ValidText(s), propTextValid(s, MaxText); got != want {
			t.Fatalf("ValidText(%q) = %v, the rule says %v", s, got, want)
		}
	})
}

// TestUTCProp: UTC keeps the zero time zero and turns any other instant into the same instant in UTC; applying it
// twice is applying it once.
func TestUTCProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		if !UTC(time.Time{}).IsZero() || UTC(time.Time{}) != (time.Time{}) {
			t.Fatalf("UTC(zero) = %v", UTC(time.Time{}))
		}
		zone := time.FixedZone("Z", rapid.IntRange(-12, 14).Draw(t, "offsetH")*3600)
		at := time.Unix(rapid.Int64Range(-1, 4_000_000_000).Draw(t, "unix"), rapid.Int64Range(0, 999_999_999).Draw(t, "nanos")).In(zone)
		got := UTC(at)
		if !got.Equal(at) || got.Location() != time.UTC || UTC(got) != got {
			t.Fatalf("UTC(%v) = %v (%v)", at, got, got.Location())
		}
	})
}
