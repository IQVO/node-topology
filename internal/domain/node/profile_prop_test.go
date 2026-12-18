package node

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"pgregory.net/rapid"
)

// TestProfileAcceptedIsNormalisedAndIsolatedProp: a valid declaration is accepted; the profile holds sorted unique
// holidays, reports Complete exactly when it has a cutoff and a handling time, re-validates to itself, and shares no
// memory with the declaration it came from nor with the copies the node hands out.
func TestProfileAcceptedIsNormalisedAndIsolatedProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		typ := rapid.SampledFrom(Types()).Draw(t, "type")
		rule, _ := typ.Rule()
		d := propDecl(t, typ, rapid.SampledFrom(rule.Operators).Draw(t, "op"), rapid.IntRange(1, MaxProfileRevision).Draw(t, "rev"))
		p, err := NewOperationalProfile(d, propNow)
		if err != nil {
			t.Fatalf("a valid declaration was refused: %v", err)
		}
		if !slices.IsSorted(p.Holidays) || len(slices.Compact(slices.Clone(p.Holidays))) != len(p.Holidays) {
			t.Fatalf("holidays %v are not sorted and unique", p.Holidays)
		}
		if p.Complete() != propComplete(d) {
			t.Fatalf("Complete() = %v for %d cutoffs and handling %d", p.Complete(), len(d.Cutoffs), d.HandlingTimeMinutes)
		}
		again, err := NewOperationalProfile(p.ProfileDeclaration, p.DeclaredAt)
		if err != nil || !reflect.DeepEqual(again, p) {
			t.Fatalf("re-validating an accepted profile changed it or failed: %v", err)
		}
		want := p.clone()
		for day := range d.OperatingHours {
			d.OperatingHours[day] = DayHours{}
		}
		for i := range d.Holidays {
			d.Holidays[i] = "mutated"
		}
		for i := range d.Cutoffs {
			d.Cutoffs[i].LocalTime = "99:99"
		}
		if !reflect.DeepEqual(p, want) {
			t.Fatalf("mutating the declaration changed the profile")
		}
	})
}

// TestProfileCopiesAreIsolatedProp: Profile() hands out a deep copy: scribbling on it never reaches the node.
func TestProfileCopiesAreIsolatedProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		d := propDecl(t, SortationCenter, OperatorNetwork, 1)
		n, _, err := Register(Registration{
			ID: "sc-1", Type: SortationCenter, Operator: OperatorNetwork, RegionID: propRegionID, Timezone: "America/Sao_Paulo",
			Location: GeoLocation{PostalCode: "01420", CountryCode: "BR"},
		}, propRegion(t), nil, propNow)
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		if _, err := n.DeclareProfile(d, propNow); err != nil {
			t.Fatalf("declare: %v", err)
		}
		before := n.Snapshot()
		p, _ := n.Profile()
		maps.DeleteFunc(p.OperatingHours, func(Weekday, DayHours) bool { return true })
		for i := range p.Holidays {
			p.Holidays[i] = "mutated"
		}
		for i := range p.Cutoffs {
			p.Cutoffs[i].LocalTime = "99:99"
		}
		if p.SortDwellMinutes != nil {
			*p.SortDwellMinutes = -1
		}
		if !reflect.DeepEqual(before, n.Snapshot()) {
			t.Fatalf("a copy handed out by Profile() reached the node")
		}
	})
}
