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

// unusableHandoffs are handoff ids of a well-shaped option that the sort network cannot use: a delivery station that
// is not ACTIVE, a node nobody loaded.
var unusableHandoffs = []node.ID{"ds-proposed", "ds-suspended", "ghost"}

func (w areaWorld) delivery(t *rapid.T) CarrierDelivery {
	switch rapid.IntRange(0, 5).Draw(t, "lawful") {
	case 0, 1:
	case 2: // a lawful CARRIER_HANDOFF list with one handoff node that is not usable
		d := w.lawfulDelivery(t)
		if len(d.Carriers) > 0 {
			i := rapid.IntRange(0, len(d.Carriers)-1).Draw(t, "unusableAt")
			d.Carriers[i].HandoffNodeID = rapid.SampledFrom(unusableHandoffs).Draw(t, "unusable")
		}
		return d
	default:
		return w.lawfulDelivery(t)
	}
	mode := rapid.SampledFrom([]DeliveryMode{"", ModeNetworkRoute, ModeCarrierHandoff, ModeCarrierHandoff, "TELEPORT"}).Draw(t, "mode")
	d := CarrierDelivery{Mode: mode, Handoffs: w.handoffs}
	for range rapid.IntRange(0, 5).Draw(t, "carriers") {
		d.Carriers = append(d.Carriers, w.carrierOption(t))
	}
	return d
}

// propZone is a non-UTC zone: commands run with the caller's clock in it, so the model can require UTC instants.
var propZone = time.FixedZone("BRT", -3*60*60)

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

// carrierShapeBroken reports whether the carrier half breaks a shape rule (ADR 0016): an unknown mode, carriers on a
// NETWORK_ROUTE area, 0 or more than 4 carriers on a CARRIER_HANDOFF area, a malformed option or a carrier declared
// twice. The oracle of carriers.go written out from the documented rules, independently of the implementation.
func carrierShapeBroken(d CarrierDelivery) bool {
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
		if optionBroken(o) || seen[o.CarrierID] {
			return true
		}
		seen[o.CarrierID] = true
	}
	return false
}

// handoffBroken reports whether a well-shaped CARRIER_HANDOFF list names a handoff node that is not usable.
func handoffBroken(d CarrierDelivery, handoffs []*node.Node) bool {
	return slices.ContainsFunc(d.Carriers, func(o CarrierOption) bool { return !handoffUsable(o.HandoffNodeID, handoffs) })
}

// areaModel is the oracle of one ServiceArea: the assignment it must hold, advanced by the documented rules.
type areaModel struct {
	sa         *ServiceArea
	w          areaWorld
	prefix     PostalPrefix
	assignment int
	station    node.ID
	region     region.ID
	mode       DeliveryMode
	carriers   []CarrierOption
	assignedAt time.Time
	version    int64
	now        time.Time
	cov        *modelCoverage
}

// reassignment is one drawn AssignServiceArea command.
type reassignment struct {
	version int
	station *node.Node
	reg     *region.Region
	d       CarrierDelivery
}

func (m *areaModel) draw(t *rapid.T) reassignment {
	next := rapid.IntRange(m.assignment+1, m.assignment+3)
	version := rapid.OneOf(next, next, rapid.IntRange(m.assignment-1, m.assignment+3), rapid.SampledFrom([]int{-1, 0, 1, MaxAssignmentVersion, MaxAssignmentVersion + 1})).Draw(t, "assignmentVersion")
	station := rapid.SampledFrom(append([]*node.Node{m.w.stations[0], m.w.stations[0], m.w.stations[1]}, m.w.stations...)).Draw(t, "station")
	reg := rapid.SampledFrom(m.w.regions).Draw(t, "region")
	if station != nil && rapid.IntRange(0, 3).Draw(t, "matchingRegion") > 0 {
		reg = m.w.regions[slices.IndexFunc(m.w.regions, func(r *region.Region) bool { return r != nil && r.ID() == station.RegionID() })]
	}
	return reassignment{version: version, station: station, reg: reg, d: m.w.delivery(t)}
}

// predict names the first rule the command breaks against the current assignment, in the order AssignServiceArea
// documents them (version range, station, stale version, region, carrier shape, handoff nodes), with its sentinel;
// ("", nil) when it breaks none.
func (m *areaModel) predict(c reassignment) (string, error) {
	switch {
	case c.version < 1 || c.version > MaxAssignmentVersion:
		return "version", shared.ErrValidation
	case c.station == nil || c.station.Type() != node.DeliveryStation || c.station.Status() != node.StatusActive:
		return "station", ErrNotADeliveryStation
	case c.version <= m.assignment:
		return "stale", ErrStaleAssignmentVersion
	case c.reg == nil || c.reg.ID() != c.station.RegionID():
		return "region", region.ErrUnknownRegion
	case carrierShapeBroken(c.d):
		return "carriers", ErrCarrierOptionsInvalid
	case c.d.Mode == ModeCarrierHandoff && handoffBroken(c.d, c.d.Handoffs):
		return "handoff", ErrHandoffNodeNotUsable
	}
	return "", nil
}

// accept advances the model by an accepted command and checks the one event it raised, then that neither the
// caller's carrier list nor the event's can reach the aggregate.
func (m *areaModel) accept(t *rapid.T, c reassignment, events []shared.Event) {
	m.version++
	m.assignment, m.station, m.region, m.assignedAt = c.version, c.station.ID(), c.reg.ID(), m.now
	m.mode, m.carriers = c.d.Mode, slices.Clone(c.d.Carriers)
	if m.mode == "" {
		m.mode = ModeNetworkRoute
	}
	want := ServiceAreaAssigned{
		Header: shared.Header{Version: m.version, At: m.now}, PostalPrefix: m.prefix, DeliveryStationNodeID: m.station,
		RegionID: m.region, AssignmentVersion: m.assignment, DeliveryMode: m.mode, Carriers: slices.Clone(m.carriers),
	}
	if !reflect.DeepEqual(events, []shared.Event{want}) {
		t.Fatalf("assignment raised %+v, want [%+v]", events, want)
	}
	if len(c.d.Carriers) > 0 {
		c.d.Carriers[0].CarrierID = "scribbled"
		events[0].(ServiceAreaAssigned).Carriers[0].CarrierID = "scribbled"
	}
	m.cov.hit("ok:" + string(m.mode))
}

func (m *areaModel) refuse(t *rapid.T, label string, want, err error, events []shared.Event, before Snapshot) {
	if !errors.Is(err, want) || len(events) != 0 || !reflect.DeepEqual(before, m.sa.Snapshot()) {
		t.Fatalf("%s (current %d): err %v, events %d; want %v and no change", label, m.assignment, err, len(events), want)
	}
	m.cov.hit("refused:" + label)
}

func (m *areaModel) reassign(t *rapid.T) {
	m.now = m.now.Add(time.Minute)
	c := m.draw(t)
	label, want := m.predict(c)
	before := m.sa.Snapshot()
	events, err := m.sa.Reassign(c.version, c.station, c.reg, c.d, m.now.In(propZone))
	if want != nil {
		m.refuse(t, label, want, err, events, before)
		return
	}
	if err != nil {
		t.Fatalf("a lawful reassignment failed: %v", err)
	}
	m.accept(t, c, events)
}

// areaView is everything a service area exposes, as one comparable value.
type areaView struct {
	Prefix     PostalPrefix
	Station    node.ID
	Region     region.ID
	Assignment int
	AssignedAt time.Time
	Version    int64
	Mode       DeliveryMode
	Carriers   []CarrierOption
}

func areaViewOf(s *ServiceArea) areaView {
	return areaView{
		Prefix: s.PostalPrefix(), Station: s.DeliveryStationNodeID(), Region: s.RegionID(), Assignment: s.AssignmentVersion(),
		AssignedAt: s.AssignedAt(), Version: s.Version(), Mode: s.DeliveryMode(), Carriers: s.Carriers(),
	}
}

func (m *areaModel) check(t *rapid.T) {
	s := m.sa
	want := areaView{
		Prefix: m.prefix, Station: m.station, Region: m.region, Assignment: m.assignment, AssignedAt: m.assignedAt,
		Version: m.version, Mode: m.mode, Carriers: m.carriers,
	}
	if got := areaViewOf(s); !reflect.DeepEqual(got, want) {
		t.Fatalf("area %+v, model %+v", got, want)
	}
	snap := s.Snapshot()
	back, err := Restore(snap)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("snapshot does not restore unchanged: %v", err)
	}
	z := s.Snapshot()
	z.AssignedAt = z.AssignedAt.In(propZone)
	back, err = Restore(z)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("a re-zoned row does not restore to the UTC row: %v", err)
	}
	if len(z.Carriers) > 0 {
		z.Carriers[0].CarrierID = "scribbled"
		if !reflect.DeepEqual(back.Snapshot(), snap) {
			t.Fatalf("the restored area aliases the snapshot it was restored from")
		}
	}
	if got := s.Carriers(); len(got) > 0 {
		got[0].CarrierID = "mutated"
		if s.Carriers()[0].CarrierID == "mutated" {
			t.Fatalf("Carriers() hands out the aggregate's own list")
		}
	}
}

func (m *areaModel) state() string { return string(m.mode) }

// start runs the first AssignServiceArea of the prefix (the factory) from a drawn command against the model of an
// unassigned prefix, after, one time in four, a first attempt under a malformed prefix. A refused first command is
// followed by the plain first assignment the rest of the run builds on.
func (m *areaModel) start(t *rapid.T) {
	if rapid.IntRange(0, 3).Draw(t, "badPrefixFirst") == 0 {
		bad := PostalPrefix(rapid.SampledFrom([]string{"", "abc", "A B", "01-", "0123456789ABCDEFG", "Ç1"}).Draw(t, "badPrefix"))
		if !strings.HasSuffix(string(bad), "-") {
			sa, events, err := Assign(bad, 1, m.w.stations[0], m.w.regions[0], CarrierDelivery{}, propNow)
			if sa != nil || events != nil || !errors.Is(err, shared.ErrValidation) {
				t.Fatalf("Assign(%q) = %v, %v, %v; want a validation error", bad, sa, events, err)
			}
			m.cov.hit("refused:assign:prefix")
		}
	}
	m.now = m.now.Add(time.Minute)
	c := m.draw(t)
	label, want := m.predict(c)
	sa, events, err := Assign(m.prefix, c.version, c.station, c.reg, c.d, m.now.In(propZone))
	if want == nil {
		if err != nil {
			t.Fatalf("a lawful first assignment failed: %v", err)
		}
		m.sa = sa
		m.accept(t, c, events)
		return
	}
	if sa != nil || events != nil || !errors.Is(err, want) {
		t.Fatalf("first assignment %s: %v, %v, %v; want %v", label, sa, events, err, want)
	}
	m.cov.hit("refused:assign:" + label)
	m.now = m.now.Add(time.Minute)
	first := reassignment{version: 1, station: m.w.stations[0], reg: m.w.regions[0]}
	sa, events, err = Assign(m.prefix, 1, first.station, first.reg, first.d, m.now.In(propZone))
	if err != nil {
		t.Fatalf("first assignment: %v", err)
	}
	m.sa = sa
	m.accept(t, first, events)
}

func runAreaModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		w := newAreaWorld(t)
		m := &areaModel{w: w, prefix: PostalPrefix(rapid.StringMatching(`[A-Z0-9-]{1,16}`).Draw(t, "prefix")), now: propNow, cov: cov}
		m.start(t)
		cov.repeat(t, map[string]func(*rapid.T){"reassign": m.reassign}, m.check, m.state)
	})
}

// TestServiceAreaAssignmentProp drives one postal prefix through a drawn first assignment and random reassignments
// (stations that are or are not ACTIVE delivery stations, regions that do or do not match, carrier lists lawful or
// not, versions stale, in range or past the ceiling) against a model: a refused command is refused with the sentinel
// of the first rule it breaks and changes nothing, an accepted one raises exactly the event the model predicts
// (payload, version+1, UTC instant) and replaces station, region, mode and carriers together, the assignment version
// only ever increases, neither the caller's carrier list nor the event's aliases the aggregate's, and the area
// restores from its snapshot (also re-zoned).
func TestServiceAreaAssignmentProp(t *testing.T) { runAreaModel(t, nil) }

// TestServiceAreaAssignmentPropCoverage is the generator check of TestServiceAreaAssignmentProp at the default 100
// checks: both modes were held and every accepted and refused outcome happened at least once.
func TestServiceAreaAssignmentPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runAreaModel(t, cov)
	t.Logf("outcomes %v", cov.states)
	cov.require(t, string(ModeNetworkRoute), string(ModeCarrierHandoff), "ok:"+string(ModeNetworkRoute), "ok:"+string(ModeCarrierHandoff),
		"refused:version", "refused:station", "refused:stale", "refused:region", "refused:carriers", "refused:handoff",
		"refused:assign:prefix", "refused:assign:station", "refused:assign:region", "refused:assign:carriers")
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
