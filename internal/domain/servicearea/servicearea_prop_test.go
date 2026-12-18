package servicearea

import (
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/node-topology/internal/domain/node"
	"github.com/claudioed/node-topology/internal/domain/region"
	"github.com/claudioed/node-topology/internal/domain/shared"
)

var propNow = time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)

type propFataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

func propRegion(tb propFataler, id string) *region.Region {
	tb.Helper()
	r, _, err := region.Define(region.NewRegion{ID: region.ID(id), Code: strings.ToUpper(id), Name: id}, propNow)
	if err != nil {
		tb.Fatalf("region %s: %v", id, err)
	}
	return r
}

// propNode builds a network-run node of the given type in the given region and status (no fulfilment centres: they
// would need a profile and none of this package's rules look at them).
func propNode(tb propFataler, id string, typ node.Type, regionID string, status node.Status) *node.Node {
	tb.Helper()
	in := node.Registration{
		ID: node.ID(id), Type: typ, Operator: node.OperatorNetwork, RegionID: region.ID(regionID), Timezone: "America/Sao_Paulo",
		Location: node.GeoLocation{PostalCode: "01550", CountryCode: "BR"},
	}
	n, _, err := node.Register(in, propRegion(tb, regionID), nil, propNow)
	if err != nil {
		tb.Fatalf("register %s: %v", id, err)
	}
	steps := map[node.Status][]func() error{
		node.StatusProposed:  {},
		node.StatusActive:    {func() error { _, err := n.Activate(propNow); return err }},
		node.StatusSuspended: {func() error { _, err := n.Activate(propNow); return err }, func() error { _, err := n.Suspend("strike", propNow); return err }},
	}[status]
	for _, step := range steps {
		if err := step(); err != nil {
			tb.Fatalf("drive %s to %s: %v", id, status, err)
		}
	}
	return n
}

// areaWorld is the fixed cast every reassignment draws from: stations of two regions, one that is not active, a
// sortation centre (a legal handoff, never a station) and the regions themselves.
type areaWorld struct {
	stations []*node.Node
	handoffs []*node.Node
	regions  []*region.Region
}

func newAreaWorld(tb propFataler) areaWorld {
	ds1 := propNode(tb, "ds-1", node.DeliveryStation, "r1", node.StatusActive)
	ds2 := propNode(tb, "ds-2", node.DeliveryStation, "r2", node.StatusActive)
	proposed := propNode(tb, "ds-proposed", node.DeliveryStation, "r1", node.StatusProposed)
	suspended := propNode(tb, "ds-suspended", node.DeliveryStation, "r1", node.StatusSuspended)
	sc := propNode(tb, "sc-1", node.SortationCenter, "r1", node.StatusActive)
	return areaWorld{
		stations: []*node.Node{ds1, ds2, proposed, suspended, sc, nil},
		handoffs: []*node.Node{ds1, ds2, proposed, suspended, sc},
		regions:  []*region.Region{propRegion(tb, "r1"), propRegion(tb, "r2"), nil},
	}
}

func (w areaWorld) carrierOption(t *rapid.T) CarrierOption {
	ids := []node.ID{"ds-1", "ds-2", "sc-1", "ds-proposed", "ds-suspended", "ghost", "bad id"}
	return CarrierOption{
		CarrierID:           rapid.SampledFrom([]string{"c1", "c2", "c3", " c4", ""}).Draw(t, "carrierId"),
		HandoffNodeID:       rapid.SampledFrom(ids).Draw(t, "handoff"),
		CostPerPackageCents: rapid.SampledFrom([]int64{-1, 0, 250, MaxCarrierCostCents, MaxCarrierCostCents + 1}).Draw(t, "cost"),
		TransitMinutes:      rapid.SampledFrom([]int{0, 1, 90, shared.MaxInt32, shared.MaxInt32 + 1}).Draw(t, "transit"),
	}
}

// lawfulDelivery draws a carrier half that breaks no rule: the network's own route, or 1 to 4 distinct carriers
// handing over at an ACTIVE delivery station or sortation centre.
func (w areaWorld) lawfulDelivery(t *rapid.T) CarrierDelivery {
	if rapid.Bool().Draw(t, "network") {
		return CarrierDelivery{Mode: rapid.SampledFrom([]DeliveryMode{"", ModeNetworkRoute}).Draw(t, "networkMode"), Handoffs: w.handoffs}
	}
	d := CarrierDelivery{Mode: ModeCarrierHandoff, Handoffs: w.handoffs}
	for i := range rapid.IntRange(1, MaxCarriersPerArea).Draw(t, "n") {
		d.Carriers = append(d.Carriers, CarrierOption{
			CarrierID: "carrier-" + string(rune('a'+i)), HandoffNodeID: rapid.SampledFrom([]node.ID{"ds-1", "ds-2", "sc-1"}).Draw(t, "handoff"),
			CostPerPackageCents: rapid.Int64Range(0, MaxCarrierCostCents).Draw(t, "cost"), TransitMinutes: rapid.IntRange(1, shared.MaxInt32).Draw(t, "transit"),
		})
	}
	return d
}

func (w areaWorld) delivery(t *rapid.T) CarrierDelivery {
	if rapid.IntRange(0, 2).Draw(t, "lawful") > 0 {
		return w.lawfulDelivery(t)
	}
	mode := rapid.SampledFrom([]DeliveryMode{"", ModeNetworkRoute, ModeCarrierHandoff, ModeCarrierHandoff, "TELEPORT"}).Draw(t, "mode")
	d := CarrierDelivery{Mode: mode, Handoffs: w.handoffs}
	for range rapid.IntRange(0, 5).Draw(t, "carriers") {
		d.Carriers = append(d.Carriers, w.carrierOption(t))
	}
	return d
}

// handoffUsable reports whether a handoff node is among the loaded ones and is an ACTIVE delivery station or
// sortation centre.
func handoffUsable(id node.ID, handoffs []*node.Node) bool {
	return slices.ContainsFunc(handoffs, func(h *node.Node) bool {
		return h.ID() == id && h.Status() == node.StatusActive && (h.Type() == node.DeliveryStation || h.Type() == node.SortationCenter)
	})
}

// optionBroken reports whether one carrier option breaks a value rule (ADR 0016).
func optionBroken(o CarrierOption) bool {
	return !shared.ValidText(o.CarrierID) || !shared.ValidID(string(o.HandoffNodeID)) ||
		o.CostPerPackageCents < 0 || o.CostPerPackageCents > MaxCarrierCostCents || o.TransitMinutes < 1 || o.TransitMinutes > shared.MaxInt32
}

// carrierBroken reports whether the carrier half of an assignment breaks a rule: the oracle of carriers.go written
// out from the documented rules (ADR 0016), independently of the implementation.
func carrierBroken(d CarrierDelivery, handoffs []*node.Node) bool {
	switch d.Mode {
	case "", ModeNetworkRoute:
		return len(d.Carriers) > 0
	case ModeCarrierHandoff:
	default:
		return true
	}
	if len(d.Carriers) < 1 || len(d.Carriers) > MaxCarriersPerArea {
		return true
	}
	seen := map[string]bool{}
	for _, o := range d.Carriers {
		if optionBroken(o) || seen[o.CarrierID] || !handoffUsable(o.HandoffNodeID, handoffs) {
			return true
		}
		seen[o.CarrierID] = true
	}
	return false
}

// areaModel is the oracle of one ServiceArea: the assignment it must hold, advanced by the documented rules.
type areaModel struct {
	sa         *ServiceArea
	w          areaWorld
	assignment int
	station    node.ID
	region     region.ID
	mode       DeliveryMode
	carriers   []CarrierOption
	version    int64
	now        time.Time
}

// reassignment is one drawn AssignServiceArea command.
type reassignment struct {
	version int
	station *node.Node
	reg     *region.Region
	d       CarrierDelivery
}

func (m *areaModel) draw(t *rapid.T) reassignment {
	version := rapid.OneOf(rapid.IntRange(m.assignment+1, m.assignment+3), rapid.IntRange(m.assignment-1, m.assignment+3), rapid.SampledFrom([]int{-1, 0, 1, MaxAssignmentVersion, MaxAssignmentVersion + 1})).Draw(t, "assignmentVersion")
	station := rapid.SampledFrom(append([]*node.Node{m.w.stations[0], m.w.stations[0], m.w.stations[1]}, m.w.stations...)).Draw(t, "station")
	reg := rapid.SampledFrom(m.w.regions).Draw(t, "region")
	if station != nil && rapid.IntRange(0, 3).Draw(t, "matchingRegion") > 0 {
		reg = m.w.regions[slices.IndexFunc(m.w.regions, func(r *region.Region) bool { return r != nil && r.ID() == station.RegionID() })]
	}
	return reassignment{version: version, station: station, reg: reg, d: m.w.delivery(t)}
}

// breaks lists the sentinels of the rules the command breaks against the current assignment.
func (m *areaModel) breaks(c reassignment) []error {
	var broken []error
	add := func(violated bool, sentinel error) {
		if violated {
			broken = append(broken, sentinel)
		}
	}
	add(c.version < 1 || c.version > MaxAssignmentVersion, shared.ErrValidation)
	add(c.station == nil || c.station.Type() != node.DeliveryStation || c.station.Status() != node.StatusActive, ErrNotADeliveryStation)
	add(c.version <= m.assignment, ErrStaleAssignmentVersion)
	add(c.station != nil && (c.reg == nil || c.reg.ID() != c.station.RegionID()), region.ErrUnknownRegion)
	carriers := carrierBroken(c.d, m.w.handoffs)
	add(carriers, ErrCarrierOptionsInvalid)
	add(carriers, ErrHandoffNodeNotUsable)
	return broken
}

func (m *areaModel) reassign(t *rapid.T) {
	m.now = m.now.Add(time.Minute)
	c := m.draw(t)
	broken := m.breaks(c)

	before := m.sa.Snapshot()
	events, err := m.sa.Reassign(c.version, c.station, c.reg, c.d, m.now)
	if len(broken) > 0 {
		if err == nil || !slices.ContainsFunc(broken, func(b error) bool { return errors.Is(err, b) }) || len(events) != 0 || !reflect.DeepEqual(before, m.sa.Snapshot()) {
			t.Fatalf("reassign v%d (current %d): err %v, events %d; broken %v", c.version, m.assignment, err, len(events), broken)
		}
		return
	}
	m.version++
	if err != nil || len(events) != 1 || events[0].AggregateVersion() != m.version || m.sa.Version() != m.version || !events[0].OccurredAt().Equal(m.now) {
		t.Fatalf("a lawful reassignment failed: %v (events %+v)", err, events)
	}
	m.assignment, m.station, m.region = c.version, c.station.ID(), c.reg.ID()
	m.mode, m.carriers = c.d.Mode, slices.Clone(c.d.Carriers)
	if m.mode == "" {
		m.mode = ModeNetworkRoute
	}
}

func (m *areaModel) check(t *rapid.T) {
	s := m.sa
	if s.AssignmentVersion() != m.assignment || s.DeliveryStationNodeID() != m.station || s.RegionID() != m.region || s.Version() != m.version {
		t.Fatalf("area serves %s/%s at assignment %d v%d, model %s/%s %d v%d",
			s.DeliveryStationNodeID(), s.RegionID(), s.AssignmentVersion(), s.Version(), m.station, m.region, m.assignment, m.version)
	}
	if m.assignment > 0 && (s.DeliveryMode() != m.mode || !slices.Equal(s.Carriers(), m.carriers)) {
		t.Fatalf("mode %s carriers %v, model %s %v", s.DeliveryMode(), s.Carriers(), m.mode, m.carriers)
	}
	if m.assignment > 0 {
		snap := s.Snapshot()
		back, err := Restore(snap)
		if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
			t.Fatalf("snapshot does not restore unchanged: %v", err)
		}
		if got := s.Carriers(); len(got) > 0 {
			got[0].CarrierID = "mutated"
			if s.Carriers()[0].CarrierID == "mutated" {
				t.Fatalf("Carriers() hands out the aggregate's own list")
			}
		}
	}
}

// TestServiceAreaAssignmentProp drives one postal prefix through random assignments and reassignments (stations that
// are or are not ACTIVE delivery stations, regions that do or do not match, carrier lists lawful or not, versions
// stale, in range or past the ceiling) against a model: the assignment version only ever increases, a refused
// command changes nothing and raises nothing, an accepted one raises one event at version+1 and replaces station,
// region, mode and carriers together, the carrier list is private to the aggregate, and it restores from its snapshot.
func TestServiceAreaAssignmentProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		w := newAreaWorld(t)
		prefix := PostalPrefix(rapid.StringMatching(`[A-Z0-9-]{1,16}`).Draw(t, "prefix"))
		first, events, err := Assign(prefix, 1, w.stations[0], w.regions[0], CarrierDelivery{}, propNow)
		if err != nil || len(events) != 1 {
			t.Fatalf("first assignment: %v", err)
		}
		m := &areaModel{
			sa: first, w: w, assignment: 1, station: "ds-1", region: "r1", mode: ModeNetworkRoute, version: 1, now: propNow,
		}
		t.Repeat(map[string]func(*rapid.T){"reassign": m.reassign, "": m.check})
	})
}

var prefixShape = regexp.MustCompile(`^[A-Z0-9-]{1,16}$`)

// TestPostalPrefixShapeProp: a postal prefix is valid exactly when it is 1 to 16 characters of A-Z 0-9 and hyphen,
// matched as written (lowercase and padded forms are not normalised into validity).
func TestPostalPrefixShapeProp(t *testing.T) {
	alphabet := rapid.SampledFrom([]rune("AZ09-az:@[` \x00é/"))
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.OneOf(rapid.StringOfN(alphabet, 0, 20, -1), rapid.String()).Draw(t, "prefix")
		if got, want := PostalPrefix(s).Valid(), prefixShape.MatchString(s); got != want {
			t.Fatalf("PostalPrefix(%q).Valid() = %v, shape says %v", s, got, want)
		}
	})
}

// FuzzPostalPrefixShape: Valid never panics on any string and agrees with the documented shape.
func FuzzPostalPrefixShape(f *testing.F) {
	for _, s := range []string{"", "013", "A-1", "a", "0123456789ABCDEF", "0123456789ABCDEFG", ":", "@", "[", "Z", "é", "\x00"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if got, want := PostalPrefix(s).Valid(), prefixShape.MatchString(s); got != want {
			t.Fatalf("PostalPrefix(%q).Valid() = %v, shape says %v", s, got, want)
		}
	})
}

// FuzzRestoreSnapshotJSON: a persisted service area, however corrupt, never panics Restore; an accepted row
// snapshots back to itself and restores again, and has a known delivery mode with a carrier list that fits it.
func FuzzRestoreSnapshotJSON(f *testing.F) {
	for _, s := range []string{
		``, `{}`, `null`,
		`{"PostalPrefix":"013","DeliveryStationNodeID":"ds-1","RegionID":"r1","AssignmentVersion":1,"AssignedAt":"2026-10-22T12:00:00Z","Version":1}`,
		`{"PostalPrefix":"013","DeliveryStationNodeID":"ds-1","RegionID":"r1","AssignmentVersion":2,"AssignedAt":"2026-10-22T12:00:00Z","Version":2,"DeliveryMode":"CARRIER_HANDOFF","Carriers":[{"CarrierID":"c1","HandoffNodeID":"ds-2","CostPerPackageCents":100,"TransitMinutes":60}]}`,
		`{"PostalPrefix":"013","DeliveryStationNodeID":"ds-1","RegionID":"r1","AssignmentVersion":2,"AssignedAt":"2026-10-22T12:00:00Z","Version":2,"DeliveryMode":"NETWORK_ROUTE","Carriers":[{"CarrierID":"c1"}]}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		var s Snapshot
		if json.Unmarshal(raw, &s) != nil {
			t.Skip()
		}
		sa, err := Restore(s)
		if err != nil {
			return
		}
		snap := sa.Snapshot()
		back, err := Restore(snap)
		if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
			t.Fatalf("an accepted row does not restore from its own snapshot: %v", err)
		}
		if (sa.DeliveryMode() == ModeNetworkRoute) != (len(sa.Carriers()) == 0) {
			t.Fatalf("mode %s with %d carriers", sa.DeliveryMode(), len(sa.Carriers()))
		}
	})
}
