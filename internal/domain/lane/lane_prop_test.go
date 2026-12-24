package lane

import (
	"errors"
	"reflect"
	"slices"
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

// propNode builds a node of the given type and subtype, driven to the given status through the public commands.
func propNode(tb propFataler, id string, typ node.Type, sub node.Subtype, status node.Status) *node.Node {
	tb.Helper()
	reg, _, err := region.Define(region.NewRegion{ID: "region-prop", Code: "PROP", Name: "Prop"}, propNow)
	if err != nil {
		tb.Fatalf("region: %v", err)
	}
	rule, _ := typ.Rule()
	in := node.Registration{
		ID: node.ID(id), Type: typ, Subtype: sub, Operator: rule.Operators[0], RegionID: reg.ID(), Timezone: "America/Sao_Paulo",
		Location: node.GeoLocation{PostalCode: "01550", CountryCode: "BR"},
	}
	if in.Operator != node.OperatorNetwork {
		in.Vendor = &node.VendorRef{VendorID: "vendor-1", VendorNodeCode: "code-" + id}
	}
	var station *node.Node
	if typ == node.PickupPoint {
		station = propNode(tb, "station-prop", node.DeliveryStation, "", node.StatusActive)
		in.ServingStationNodeID = station.ID()
	}
	n, _, err := node.Register(in, reg, station, propNow)
	if err != nil {
		tb.Fatalf("register %s: %v", typ, err)
	}
	if typ == node.FulfillmentCenter {
		d := node.ProfileDeclaration{
			Revision: 1, Timezone: "America/Sao_Paulo", OperatingHours: node.OperatingHours{node.Monday: {Start: "08:00", End: "18:00"}},
			HandlingTimeMinutes: 60, Cutoffs: []node.CutoffSlot{{LocalTime: "10:00"}},
			ThroughputCap: node.ThroughputCap{Value: 10, TimeUnit: node.TimeUnitHour, Unit: node.UnitOrder}, DeclaredBy: node.DeclaredByNetworkOps,
		}
		if in.Operator == node.OperatorVendor {
			d.DeclaredBy = node.DeclaredByVendor
		}
		if _, err := n.DeclareProfile(d, propNow); err != nil {
			tb.Fatalf("profile: %v", err)
		}
	}
	for _, step := range propPath[status] {
		if _, err := step(n); err != nil {
			tb.Fatalf("drive %s to %s: %v", typ, status, err)
		}
	}
	return n
}

var propPath = map[node.Status][]func(*node.Node) ([]shared.Event, error){
	node.StatusProposed:  {},
	node.StatusActive:    {func(n *node.Node) ([]shared.Event, error) { return n.Activate(propNow) }},
	node.StatusSuspended: {func(n *node.Node) ([]shared.Event, error) { return n.Activate(propNow) }, func(n *node.Node) ([]shared.Event, error) { return n.Suspend("strike", propNow) }},
	node.StatusRetired:   {func(n *node.Node) ([]shared.Event, error) { return n.Activate(propNow) }, func(n *node.Node) ([]shared.Event, error) { return n.Retire(propNow) }},
}

func propSubtype(t *rapid.T, typ node.Type, label string) node.Subtype {
	rule, _ := typ.Rule()
	if len(rule.Subtypes) == 0 {
		return ""
	}
	return rapid.SampledFrom(append([]node.Subtype{"", node.SubtypeReserve, node.SubtypeReserve}, rule.Subtypes...)).Draw(t, label)
}

// laneInput draws the shape of a lane: valid three times out of four, otherwise any mix of good and bad values.
func laneInput(t *rapid.T) NewLane {
	if rapid.IntRange(0, 3).Draw(t, "breakShape") > 0 {
		return NewLane{ID: "lane-1", Mode: ModeGround, NominalTransitMinutes: 90}
	}
	return NewLane{
		ID:   ID(rapid.SampledFrom([]string{"lane-1", "lane 1", ""}).Draw(t, "laneId")),
		Mode: Mode(rapid.SampledFrom([]string{"GROUND", "AIR", "RAIL", ""}).Draw(t, "mode")), NominalTransitMinutes: rapid.SampledFrom([]int{-1, 0, 1, 90, MaxTransitMinutes, MaxTransitMinutes + 1}).Draw(t, "transit"),
	}
}

// endpoint is one end of a drawn lane.
type endpoint struct {
	id     string
	typ    node.Type
	sub    node.Subtype
	status node.Status
	node   *node.Node
}

func drawEndpoint(t *rapid.T, id string, typ node.Type, label string) endpoint {
	statuses := []node.Status{node.StatusActive, node.StatusActive, node.StatusActive, node.StatusProposed, node.StatusSuspended, node.StatusRetired}
	e := endpoint{id: id, typ: typ, sub: propSubtype(t, typ, label+"Subtype"), status: rapid.SampledFrom(statuses).Draw(t, label+"Status")}
	e.node = propNode(t, id, typ, e.sub, e.status)
	return e
}

// laneBreaks lists the sentinels of the rules this input breaks, written out from the model's lane rules.
func laneBreaks(in NewLane, o, d endpoint) []error {
	var broken []error
	add := func(violated bool, sentinel error) {
		if violated {
			broken = append(broken, sentinel)
		}
	}
	allowed := slices.Contains(AllowedPairs(), Pair{o.typ, d.typ}) ||
		o.typ == node.FulfillmentCenter && d.typ == node.FulfillmentCenter && o.sub == node.SubtypeReserve && d.sub != node.SubtypeReserve
	add(!shared.ValidID(string(in.ID)) || !in.Mode.Valid() || in.NominalTransitMinutes < 1 || in.NominalTransitMinutes > MaxTransitMinutes, shared.ErrValidation)
	add(o.id == d.id, ErrLaneLoop)
	add(!allowed, ErrLaneTypePairNotAllowed)
	add(o.status != node.StatusActive || d.status != node.StatusActive, ErrLaneEndpointNotActive)
	return broken
}

// propZone is a non-UTC zone: commands run with the caller's clock in it, so the model can require UTC instants.
var propZone = time.FixedZone("BRT", -3*60*60)

// TestOpenAcceptsExactlyTheAllowedLanesProp: Open succeeds exactly when the id, mode and transit are valid, the two
// endpoints differ, the (origin type, destination type) pair is in the model's lane rules (or is a RESERVE
// fulfilment centre feeding a non-RESERVE one) and both endpoints are ACTIVE; a success is the OPEN lane at version
// 1 with exactly the LaneOpened the model predicts (UTC instant); a refusal is the sentinel of the FIRST rule the
// input breaks, in Open's documented order (values, loop, pair, endpoints), and returns no lane and no events.
func TestOpenAcceptsExactlyTheAllowedLanesProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		pair := rapid.OneOf(rapid.SampledFrom(AllowedPairs()), rapid.Just(Pair{node.FulfillmentCenter, node.FulfillmentCenter}), rapid.Custom(func(t *rapid.T) Pair {
			return Pair{rapid.SampledFrom(node.Types()).Draw(t, "o"), rapid.SampledFrom(node.Types()).Draw(t, "d")}
		})).Draw(t, "pair")
		o := drawEndpoint(t, "n1", pair.Origin, "origin")
		d := drawEndpoint(t, rapid.SampledFrom([]string{"n2", "n2", "n2", "n1"}).Draw(t, "destId"), pair.Destination, "dest")
		in := laneInput(t)
		broken := laneBreaks(in, o, d)

		l, events, err := Open(in, o.node, d.node, propNow.In(propZone))
		if len(broken) == 0 {
			want := LaneOpened{
				Header: shared.Header{Version: 1, At: propNow}, LaneID: in.ID, OriginNodeID: node.ID(o.id),
				DestinationNodeID: node.ID(d.id), Mode: in.Mode, NominalTransitMinutes: in.NominalTransitMinutes,
			}
			snap := Snapshot{
				ID: in.ID, OriginNodeID: node.ID(o.id), DestinationNodeID: node.ID(d.id), Mode: in.Mode,
				NominalTransitMinutes: in.NominalTransitMinutes, Status: StatusOpen, OpenedAt: propNow, Version: 1,
			}
			if err != nil || l == nil || !reflect.DeepEqual(events, []shared.Event{want}) || !reflect.DeepEqual(l.Snapshot(), snap) {
				t.Fatalf("a lawful lane was refused or malformed: %v, events %+v", err, events)
			}
			return
		}
		if l != nil || events != nil || !errors.Is(err, broken[0]) {
			t.Fatalf("lane %s/%s -> %s/%s got lane %v, error %v; first broken rule %v", o.typ, o.status, d.typ, d.status, l, err, broken[0])
		}
	})
}

// laneModel is the oracle of one Lane: status, the two declared values, the instants and the version, advanced by
// the documented rules (a value outside its ceiling is a validation error whatever the state, declarations only on
// an OPEN lane, CLOSED is terminal and keeps what was declared). The identity fields are literals of the setup.
type laneModel struct {
	l        *Lane
	status   Status
	cost     int64
	emit     int64
	version  int64
	openedAt time.Time
	closedAt time.Time
	now      time.Time
	cov      *modelCoverage
}

// laneView is everything a lane exposes, as one comparable value.
type laneView struct {
	ID                  ID
	Origin, Destination node.ID
	Mode                Mode
	Transit             int
	Status              Status
	Cost, Emission      int64
	OpenedAt, ClosedAt  time.Time
	Version             int64
}

func laneViewOf(l *Lane) laneView {
	return laneView{
		ID: l.ID(), Origin: l.OriginNodeID(), Destination: l.DestinationNodeID(), Mode: l.Mode(), Transit: l.NominalTransitMinutes(),
		Status: l.Status(), Cost: l.CostPerUnitCents(), Emission: l.EmissionPerUnitG(), OpenedAt: l.OpenedAt(), ClosedAt: l.ClosedAt(), Version: l.Version(),
	}
}

func (m *laneModel) view() laneView {
	return laneView{
		ID: "lane-1", Origin: "n1", Destination: "n2", Mode: ModeGround, Transit: 60, Status: m.status, Cost: m.cost,
		Emission: m.emit, OpenedAt: m.openedAt, ClosedAt: m.closedAt, Version: m.version,
	}
}

// step runs one command with the clock in propZone. want is the one sentinel it must be refused with (nil: it must
// succeed); then expect advances the model and returns the single event it must raise.
func (m *laneModel) step(t *rapid.T, label string, run func(time.Time) ([]shared.Event, error), want error, expect func() shared.Event) {
	m.now = m.now.Add(time.Minute)
	before := m.l.Snapshot()
	events, err := run(m.now.In(propZone))
	if want != nil {
		if !errors.Is(err, want) || len(events) != 0 || !reflect.DeepEqual(before, m.l.Snapshot()) {
			t.Fatalf("%s in %s: err %v, events %d; want %v and no change", label, m.status, err, len(events), want)
		}
		m.cov.hit("refused:" + label + ":" + want.Error())
		return
	}
	if err != nil {
		t.Fatalf("%s in %s: %v", label, m.status, err)
	}
	m.version++
	if want := expect(); !reflect.DeepEqual(events, []shared.Event{want}) {
		t.Fatalf("%s: events %+v, want [%+v]", label, events, want)
	}
	m.cov.hit("ok:" + label)
}

// declareWant predicts a declaration: out of 0..ceiling is a validation error first, then a CLOSED lane refuses.
func (m *laneModel) declareWant(v, ceiling int64) error {
	switch {
	case v < 0 || v > ceiling:
		return shared.ErrValidation
	case m.status != StatusOpen:
		return shared.ErrIllegalTransition
	}
	return nil
}

func (m *laneModel) declareCost(t *rapid.T) {
	v := rapid.OneOf(rapid.Int64Range(0, MaxCostPerUnitCents), rapid.SampledFrom([]int64{-1, 0, 1, MaxCostPerUnitCents, MaxCostPerUnitCents + 1})).Draw(t, "cost")
	m.step(t, "cost", func(now time.Time) ([]shared.Event, error) { return m.l.DeclareCost(v, now) }, m.declareWant(v, MaxCostPerUnitCents), func() shared.Event {
		m.cost = v
		return LaneCostDeclared{Header: shared.Header{Version: m.version, At: m.now}, LaneID: "lane-1", CostPerUnitCents: v, DeclaredAt: m.now}
	})
}

func (m *laneModel) declareEmission(t *rapid.T) {
	v := rapid.OneOf(rapid.Int64Range(0, MaxEmissionPerUnitG), rapid.SampledFrom([]int64{-1, 0, 1, MaxEmissionPerUnitG, MaxEmissionPerUnitG + 1})).Draw(t, "emission")
	m.step(t, "emission", func(now time.Time) ([]shared.Event, error) { return m.l.DeclareEmission(v, now) }, m.declareWant(v, MaxEmissionPerUnitG), func() shared.Event {
		m.emit = v
		return LaneEmissionDeclared{Header: shared.Header{Version: m.version, At: m.now}, LaneID: "lane-1", GCo2ePerUnit: v, DeclaredAt: m.now}
	})
}

func (m *laneModel) closeLane(t *rapid.T) {
	// Closing is absorbing: drawn one time in three, so the declarations get exercised on the OPEN lane first.
	if m.status == StatusOpen && rapid.IntRange(0, 2).Draw(t, "closeNow") > 0 {
		return
	}
	var want error
	if m.status != StatusOpen {
		want = shared.ErrIllegalTransition
	}
	m.step(t, "close", m.l.Close, want, func() shared.Event {
		m.status, m.closedAt = StatusClosed, m.now
		return LaneClosed{Header: shared.Header{Version: m.version, At: m.now}, LaneID: "lane-1", ClosedAt: m.now}
	})
}

// check holds after every action: the lane agrees with the model getter by getter and restores from its own
// snapshot unchanged, also when the row comes back with its instants in another zone.
func (m *laneModel) check(t *rapid.T) {
	if got, want := laneViewOf(m.l), m.view(); got != want {
		t.Fatalf("lane %+v, model %+v", got, want)
	}
	snap := m.l.Snapshot()
	back, err := Restore(snap)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("snapshot does not restore unchanged: %v", err)
	}
	z := snap
	z.OpenedAt = z.OpenedAt.In(propZone)
	if !z.ClosedAt.IsZero() {
		z.ClosedAt = z.ClosedAt.In(propZone)
	}
	if back, err := Restore(z); err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("a re-zoned row does not restore to the UTC row: %v", err)
	}
}

func (m *laneModel) state() string { return string(m.status) }

func runLaneModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		origin := propNode(t, "n1", node.SortationCenter, "", node.StatusActive)
		dest := propNode(t, "n2", node.DeliveryStation, "", node.StatusActive)
		l, _, err := Open(NewLane{ID: "lane-1", Mode: ModeGround, NominalTransitMinutes: 60}, origin, dest, propNow)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		m := &laneModel{l: l, status: StatusOpen, version: 1, openedAt: propNow, now: propNow, cov: cov}
		cov.repeat(t, map[string]func(*rapid.T){"cost": m.declareCost, "emission": m.declareEmission, "close": m.closeLane}, m.check, m.state)
	})
}

// TestLaneLifecycleProp drives an OPEN lane through random declare-cost / declare-emission / close commands, in and
// out of range: a value outside its ceiling is a validation error in any state, declarations only on an OPEN lane,
// CLOSED is terminal and keeps the declared values, a refused command changes nothing, every accepted one raises
// exactly the event the model predicts (payload, version+1, UTC instant), and the lane always restores from its
// snapshot (also re-zoned).
func TestLaneLifecycleProp(t *testing.T) { runLaneModel(t, nil) }

// TestLaneLifecyclePropCoverage is the generator check of TestLaneLifecycleProp at the default 100 checks.
func TestLaneLifecyclePropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runLaneModel(t, cov)
	t.Logf("outcomes %v", cov.states)
	cov.require(t, string(StatusOpen), string(StatusClosed), "ok:cost", "ok:emission", "ok:close",
		"refused:cost:validation failed", "refused:cost:illegal transition", "refused:emission:validation failed",
		"refused:emission:illegal transition", "refused:close:illegal transition")
}
