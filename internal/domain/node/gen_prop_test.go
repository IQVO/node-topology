package node

import (
	"fmt"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/node-topology/internal/domain/region"
)

// propFataler is what both *testing.T and *rapid.T offer, so one helper builds fixtures for either.
type propFataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

var propNow = time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)

const propRegionID = region.ID("region-prop")

func propRegion(tb propFataler) *region.Region {
	tb.Helper()
	r, _, err := region.Define(region.NewRegion{ID: propRegionID, Code: "PROP", Name: "Prop"}, propNow)
	if err != nil {
		tb.Fatalf("region: %v", err)
	}
	return r
}

// propClock renders minutes since midnight as HH:mm.
func propClock(m int) TimeOfDay { return TimeOfDay(fmt.Sprintf("%02d:%02d", m/60, m%60)) }

// propHours draws operating hours: each weekday is closed or opens strictly before it closes.
func propHours(t *rapid.T) OperatingHours {
	h := OperatingHours{}
	for _, d := range Weekdays() {
		if !rapid.Bool().Draw(t, "open") {
			continue
		}
		start := rapid.IntRange(0, 22*60).Draw(t, "start")
		end := rapid.IntRange(start+1, 23*60+59).Draw(t, "end")
		h[d] = DayHours{Start: propClock(start), End: propClock(end)}
	}
	return h
}

// propWindow is the time window every one of the days is open in (lo > hi when there is none).
func propWindow(h OperatingHours, days []Weekday) (lo, hi int) {
	lo, hi = 0, 24*60
	for _, d := range days {
		lo = max(lo, h[d].Start.Minutes())
		hi = min(hi, h[d].End.Minutes())
	}
	return lo, hi
}

// propCutoffs draws cutoffs that fall inside the operating hours of every day they apply to, at pairwise distinct
// local times (so no two schedule the same departure).
func propCutoffs(t *rapid.T, h OperatingHours) []CutoffSlot {
	open := h.operatingDays()
	if len(open) == 0 {
		return nil
	}
	var out []CutoffSlot
	used := map[TimeOfDay]bool{}
	for range rapid.IntRange(0, 4).Draw(t, "cutoffs") {
		var days []Weekday
		eff := open
		if rapid.Bool().Draw(t, "explicitDays") {
			days = rapid.SliceOfNDistinct(rapid.SampledFrom(open), 1, len(open), func(d Weekday) Weekday { return d }).Draw(t, "days")
			eff = days
		}
		lo, hi := propWindow(h, eff)
		if lo > hi {
			days = open[:1]
			lo, hi = propWindow(h, days)
		}
		at := propClock(rapid.IntRange(lo, hi).Draw(t, "at"))
		if used[at] {
			continue
		}
		used[at] = true
		out = append(out, CutoffSlot{LocalTime: at, Days: days, MaxOrders: rapid.IntRange(0, 5000).Draw(t, "maxOrders")})
	}
	return out
}

func propHolidays(t *rapid.T) []string {
	offsets := rapid.SliceOfNDistinct(rapid.IntRange(0, 400), 0, 5, func(i int) int { return i }).Draw(t, "holidays")
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	out := make([]string, len(offsets))
	for i, o := range offsets {
		out[i] = base.AddDate(0, 0, o).Format(isoDate)
	}
	return out
}

func propInbound(t *rapid.T) *InboundLimits {
	l := &InboundLimits{AcceptsPallets: new(bool)}
	*l.AcceptsPallets = rapid.Bool().Draw(t, "pallets")
	if rapid.Bool().Draw(t, "weight") {
		w := rapid.IntRange(1, MaxInboundLimit).Draw(t, "weightG")
		l.MaxCartonWeightG = &w
	}
	if rapid.Bool().Draw(t, "dims") {
		l.MaxCartonDimsMm = &CartonDims{
			L: rapid.IntRange(1, 5000).Draw(t, "l"), W: rapid.IntRange(1, 5000).Draw(t, "w"), H: rapid.IntRange(1, 5000).Draw(t, "h"),
		}
	}
	return l
}

// propDecl draws a declaration that is valid for a node of this type and operator, at the given revision.
func propDecl(t *rapid.T, typ Type, op Operator, revision int) ProfileDeclaration {
	h := propHours(t)
	d := ProfileDeclaration{
		Revision: revision, Timezone: rapid.StringMatching(`[A-Z][a-z]{2,8}/[A-Z][a-z_]{2,10}`).Draw(t, "tz"),
		OperatingHours: h, Holidays: propHolidays(t), HandlingTimeMinutes: rapid.IntRange(0, 2000).Draw(t, "handling"),
		Cutoffs:       propCutoffs(t, h),
		ThroughputCap: ThroughputCap{Value: rapid.IntRange(1, 100000).Draw(t, "cap"), TimeUnit: rapid.SampledFrom([]TimeUnit{TimeUnitHour, TimeUnitDay}).Draw(t, "unit"), Unit: UnitOrder},
		DeclaredBy:    DeclaredByNetworkOps,
	}
	if op != OperatorNetwork && rapid.Bool().Draw(t, "byVendor") {
		d.DeclaredBy = DeclaredByVendor
	}
	if (typ == SortationCenter || typ == AirHub) && rapid.Bool().Draw(t, "dwell") {
		v := rapid.IntRange(0, 600).Draw(t, "dwellMin")
		d.SortDwellMinutes = &v
	}
	if typ.Capabilities().Inbound && rapid.Bool().Draw(t, "inbound") {
		d.Inbound = propInbound(t)
	}
	if typ == FulfillmentCenter && rapid.Bool().Draw(t, "fast") {
		v := rapid.IntRange(1, 100000).Draw(t, "fastDm3")
		d.FastAssortmentVolumeDm3 = &v
	}
	return d
}

func propComplete(d ProfileDeclaration) bool { return len(d.Cutoffs) > 0 && d.HandlingTimeMinutes > 0 }

// propRegistration draws a valid registration of a node of a random type, with the station a PICKUP_POINT needs.
func propRegistration(t *rapid.T) (Registration, *Node) {
	return propRegistrationOf(t, rapid.SampledFrom(Types()).Draw(t, "type"))
}

// propRegistrationOf draws a valid registration of a node of type typ, with the station a PICKUP_POINT needs.
func propRegistrationOf(t *rapid.T, typ Type) (Registration, *Node) {
	rule, _ := typ.Rule()
	in := Registration{
		ID: ID(rapid.StringMatching(`[A-Za-z0-9][A-Za-z0-9._:-]{0,15}`).Draw(t, "id")), Type: typ,
		Operator: rapid.SampledFrom(rule.Operators).Draw(t, "operator"), RegionID: propRegionID,
		Timezone: rapid.StringMatching(`[A-Z][a-z]{2,8}/[A-Z][a-z_]{2,10}`).Draw(t, "nodeTz"),
		Location: GeoLocation{PostalCode: rapid.StringMatching(`[A-Z0-9]{1,10}`).Draw(t, "postal"), CountryCode: rapid.StringMatching(`[A-Z]{2}`).Draw(t, "country")},
	}
	if len(rule.Subtypes) > 0 && rapid.Bool().Draw(t, "hasSubtype") {
		in.Subtype = rapid.SampledFrom(rule.Subtypes).Draw(t, "subtype")
	}
	if in.Operator != OperatorNetwork {
		in.Vendor = &VendorRef{VendorID: rapid.StringMatching(`[a-z0-9-]{1,12}`).Draw(t, "vendor"), VendorNodeCode: rapid.StringMatching(`[A-Z0-9-]{1,12}`).Draw(t, "code")}
	}
	if rapid.Bool().Draw(t, "latlon") {
		lat, lon := rapid.Float64Range(-90, 90).Draw(t, "lat"), rapid.Float64Range(-180, 180).Draw(t, "lon")
		in.Location.Lat, in.Location.Lon = &lat, &lon
	}
	if typ != PickupPoint {
		return in, nil
	}
	station, _, err := Register(Registration{
		ID: "station-prop", Type: DeliveryStation, Operator: OperatorNetwork, RegionID: propRegionID,
		Timezone: "America/Sao_Paulo", Location: GeoLocation{PostalCode: "01550", CountryCode: "BR"},
	}, propRegion(t), nil, propNow)
	if err != nil {
		t.Fatalf("station: %v", err)
	}
	if _, err := station.Activate(propNow); err != nil {
		t.Fatalf("station activate: %v", err)
	}
	in.ServingStationNodeID = station.ID()
	return in, station
}
