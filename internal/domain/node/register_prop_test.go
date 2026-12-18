package node

import (
	"errors"
	"reflect"
	"regexp"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/node-topology/internal/domain/region"
	"github.com/claudioed/node-topology/internal/domain/shared"
)

// TestRegisterAcceptedIsRestorableProp: any valid registration is accepted as PROPOSED at version 1 with the
// capabilities of its type, and its snapshot restores unchanged (a registered node can always be loaded back).
func TestRegisterAcceptedIsRestorableProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in, station := propRegistration(t)
		n, events, err := Register(in, propRegion(t), station, propNow)
		if err != nil {
			t.Fatalf("a valid registration was refused: %v", err)
		}
		if n.Status() != StatusProposed || n.Version() != 1 || len(events) != 1 || n.Capabilities() != in.Type.Capabilities() {
			t.Fatalf("registered %s v%d with %d events", n.Status(), n.Version(), len(events))
		}
		snap := n.Snapshot()
		back, err := Restore(snap)
		if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
			t.Fatalf("snapshot does not restore unchanged: %v", err)
		}
	})
}

// registrationBreak breaks exactly one rule of a valid registration; want is the sentinel it must be refused with.
type registrationBreak struct {
	name    string
	applies func(Registration) bool
	mutate  func(*Registration)
	want    error
}

var registrationBreaks = []registrationBreak{
	{"operator-not-allowed", func(r Registration) bool { return r.Type != PickupPoint },
		func(r *Registration) { r.Operator = OperatorPartner }, ErrOperatorNotAllowedForNodeType},
	{"serving-station-on-other-type", func(r Registration) bool { return r.Type != PickupPoint },
		func(r *Registration) { r.ServingStationNodeID = "station-prop" }, ErrServingStationNotAllowed},
	{"unknown-region", propAlways2, func(r *Registration) { r.RegionID = "region-elsewhere" }, region.ErrUnknownRegion},
	{"subtype-not-allowed", func(r Registration) bool { return r.Type != FulfillmentCenter },
		func(r *Registration) { r.Subtype = SubtypeSortable }, ErrSubtypeNotAllowed},
	{"lat-without-lon", propAlways2, func(r *Registration) { v := 1.0; r.Location.Lat, r.Location.Lon = &v, nil }, shared.ErrValidation},
	{"latitude-out-of-range", propAlways2, func(r *Registration) { a, b := 90.5, 0.0; r.Location.Lat, r.Location.Lon = &a, &b }, shared.ErrValidation},
	{"lowercase-country", propAlways2, func(r *Registration) { r.Location.CountryCode = "br" }, shared.ErrValidation},
	{"padded-postal-code", func(r Registration) bool { return r.Type != PickupPoint },
		func(r *Registration) { r.Location.PostalCode = " 01310" }, shared.ErrValidation},
	{"pickup-point-postal-code-not-labellable", func(r Registration) bool { return r.Type == PickupPoint },
		func(r *Registration) { r.Location.PostalCode = "07750-000" }, ErrPointPrefixNotLabellable},
	{"vendor-on-network-node", func(r Registration) bool { return r.Operator == OperatorNetwork },
		func(r *Registration) { r.Vendor = &VendorRef{VendorID: "v", VendorNodeCode: "c"} }, shared.ErrValidation},
	{"vendor-node-without-vendor-ref", func(r Registration) bool { return r.Operator != OperatorNetwork },
		func(r *Registration) { r.Vendor = nil }, shared.ErrValidation},
	{"id-with-space", propAlways2, func(r *Registration) { r.ID = "node 1" }, shared.ErrValidation},
	{"timezone-shape", propAlways2, func(r *Registration) { r.Timezone = "Sao Paulo" }, shared.ErrValidation},
}

func propAlways2(Registration) bool { return true }

// TestRegisterRefusesEachBrokenRuleProp: a valid registration with exactly one rule broken is refused with that
// rule's sentinel, returns no node and no events.
func TestRegisterRefusesEachBrokenRuleProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in, station := propRegistration(t)
		var breaks []registrationBreak
		for _, b := range registrationBreaks {
			if b.applies(in) {
				breaks = append(breaks, b)
			}
		}
		b := rapid.SampledFrom(breaks).Draw(t, "break")
		b.mutate(&in)
		n, events, err := Register(in, propRegion(t), station, propNow)
		if !errors.Is(err, b.want) || n != nil || events != nil {
			t.Fatalf("%s: got node %v, events %v, error %v; want %v", b.name, n, events, err, b.want)
		}
	})
}

var (
	idShape       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)
	timeShape     = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	timezoneShape = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+-]*(/[A-Za-z0-9_+-]+)*$`)
)

// TestValueParsersAgreeWithTheirShapesProp: the hand-written character loops of ID, HH:mm and timezone validation
// accept exactly the strings their documented shape (as a regular expression) names, for arbitrary input.
func TestValueParsersAgreeWithTheirShapesProp(t *testing.T) {
	alphabet := rapid.SampledFrom([]rune("abAZ09:/_-+. \x00é"))
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.OneOf(rapid.StringOfN(alphabet, 0, 70, -1), rapid.String(), rapid.StringMatching(`[A-Za-z0-9][A-Za-z0-9._:-]{58,68}`)).Draw(t, "s")
		if got, want := shared.ValidID(s), idShape.MatchString(s); got != want {
			t.Fatalf("ValidID(%q) = %v, shape says %v", s, got, want)
		}
		if got, want := TimeOfDay(s).Valid(), timeShape.MatchString(s); got != want {
			t.Fatalf("TimeOfDay(%q).Valid() = %v, shape says %v", s, got, want)
		}
		if got, want := validTimezone(s), len(s) <= MaxTimezone && timezoneShape.MatchString(s); got != want {
			t.Fatalf("validTimezone(%q) = %v, shape says %v", s, got, want)
		}
	})
}

// TestTimeOfDayMinutesRoundTripProp: every minute of the day renders as a valid HH:mm that reads back to the same
// minute, and times are ordered by their minutes.
func TestTimeOfDayMinutesRoundTripProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		a, b := rapid.IntRange(0, 24*60-1).Draw(t, "a"), rapid.IntRange(0, 24*60-1).Draw(t, "b")
		ta, tb := propClock(a), propClock(b)
		if !ta.Valid() || ta.Minutes() != a {
			t.Fatalf("%q does not read back as minute %d", ta, a)
		}
		if (a < b) != (string(ta) < string(tb)) {
			t.Fatalf("%q vs %q: lexical order disagrees with minutes %d vs %d", ta, tb, a, b)
		}
		if propClock(24*60 + a).Valid() {
			t.Fatalf("minute %d past midnight is accepted", 24*60+a)
		}
	})
}

// TestValidTextNProp: free text is accepted exactly when it is non-blank, trimmed, control-free and within the
// character limit (counted in characters, not bytes).
func TestValidTextNProp(t *testing.T) {
	word := rapid.StringMatching(`[A-Za-zÀ-ÿ0-9]{1,30}`)
	rapid.Check(t, func(t *rapid.T) {
		limit := rapid.IntRange(1, 40).Draw(t, "limit")
		s := word.Draw(t, "word")
		if got, want := shared.ValidTextN(s, limit), len([]rune(s)) <= limit; got != want {
			t.Fatalf("ValidTextN(%q, %d) = %v, want %v", s, limit, got, want)
		}
		for _, bad := range []string{" " + s, s + " ", s + "\x00", s + "\n", ""} {
			if shared.ValidTextN(bad, 1000) {
				t.Fatalf("ValidTextN accepted %q", bad)
			}
		}
	})
}
