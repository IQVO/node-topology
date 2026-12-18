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

// TestOpenAcceptsExactlyTheAllowedLanesProp: Open succeeds exactly when the id, mode and transit are valid, the two
// endpoints differ, the (origin type, destination type) pair is in the model's lane rules (or is a RESERVE
// fulfilment centre feeding a non-RESERVE one) and both endpoints are ACTIVE; a refusal is always one of the
// sentinels of a rule the input actually breaks, and returns no lane and no events.
func TestOpenAcceptsExactlyTheAllowedLanesProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		pair := rapid.OneOf(rapid.SampledFrom(AllowedPairs()), rapid.Just(Pair{node.FulfillmentCenter, node.FulfillmentCenter}), rapid.Custom(func(t *rapid.T) Pair {
			return Pair{rapid.SampledFrom(node.Types()).Draw(t, "o"), rapid.SampledFrom(node.Types()).Draw(t, "d")}
		})).Draw(t, "pair")
		o := drawEndpoint(t, "n1", pair.Origin, "origin")
		d := drawEndpoint(t, rapid.SampledFrom([]string{"n2", "n2", "n2", "n1"}).Draw(t, "destId"), pair.Destination, "dest")
		in := laneInput(t)
		broken := laneBreaks(in, o, d)

		l, events, err := Open(in, o.node, d.node, propNow)
		if len(broken) == 0 {
			if err != nil || l == nil || len(events) != 1 || l.Status() != StatusOpen || l.Version() != 1 || l.OriginNodeID() != o.node.ID() || l.DestinationNodeID() != d.node.ID() {
				t.Fatalf("a lawful lane was refused or malformed: %v", err)
			}
			return
		}
		if l != nil || events != nil || !slices.ContainsFunc(broken, func(b error) bool { return errors.Is(err, b) }) {
			t.Fatalf("lane %s/%s -> %s/%s got lane %v, error %v; broken rules %v", o.typ, o.status, d.typ, d.status, l, err, broken)
		}
	})
}

// laneModel is the oracle of one Lane: status and the two declared values, advanced by the documented rules
// (declarations only on an OPEN lane and only inside their ceilings, CLOSED is terminal and keeps what was declared).
type laneModel struct {
	l       *Lane
	status  Status
	cost    int64
	emit    int64
	version int64
	now     time.Time
}

func (m *laneModel) refuse(t *rapid.T, what string, run func(time.Time) ([]shared.Event, error), wantAny ...error) {
	before := m.l.Snapshot()
	events, err := run(m.now)
	if err == nil || !slices.ContainsFunc(wantAny, func(w error) bool { return errors.Is(err, w) }) || len(events) != 0 || !reflect.DeepEqual(before, m.l.Snapshot()) {
		t.Fatalf("%s: err %v, events %d; want one of %v and no change", what, err, len(events), wantAny)
	}
}

func (m *laneModel) accept(t *rapid.T, event string, run func(time.Time) ([]shared.Event, error)) {
	events, err := run(m.now)
	m.version++
	if err != nil || len(events) != 1 || events[0].EventName() != event || events[0].AggregateVersion() != m.version || m.l.Version() != m.version {
		t.Fatalf("%s: err %v, events %+v, version %d, model %d", event, err, events, m.l.Version(), m.version)
	}
}

func (m *laneModel) declareCost(t *rapid.T) {
	m.now = m.now.Add(time.Minute)
	v := rapid.OneOf(rapid.Int64Range(0, MaxCostPerUnitCents), rapid.SampledFrom([]int64{-1, MaxCostPerUnitCents + 1})).Draw(t, "cost")
	run := func(now time.Time) ([]shared.Event, error) { return m.l.DeclareCost(v, now) }
	if v < 0 || v > MaxCostPerUnitCents {
		m.refuse(t, "DeclareCost out of range", run, shared.ErrValidation, shared.ErrIllegalTransition)
		return
	}
	if m.status != StatusOpen {
		m.refuse(t, "DeclareCost on a CLOSED lane", run, shared.ErrIllegalTransition)
		return
	}
	m.accept(t, "LaneCostDeclared", run)
	m.cost = v
}

func (m *laneModel) declareEmission(t *rapid.T) {
	m.now = m.now.Add(time.Minute)
	v := rapid.OneOf(rapid.Int64Range(0, MaxEmissionPerUnitG), rapid.SampledFrom([]int64{-1, MaxEmissionPerUnitG + 1})).Draw(t, "emission")
	run := func(now time.Time) ([]shared.Event, error) { return m.l.DeclareEmission(v, now) }
	if v < 0 || v > MaxEmissionPerUnitG {
		m.refuse(t, "DeclareEmission out of range", run, shared.ErrValidation, shared.ErrIllegalTransition)
		return
	}
	if m.status != StatusOpen {
		m.refuse(t, "DeclareEmission on a CLOSED lane", run, shared.ErrIllegalTransition)
		return
	}
	m.accept(t, "LaneEmissionDeclared", run)
	m.emit = v
}

func (m *laneModel) closeLane(t *rapid.T) {
	m.now = m.now.Add(time.Minute)
	if m.status != StatusOpen {
		m.refuse(t, "Close on a CLOSED lane", m.l.Close, shared.ErrIllegalTransition)
		return
	}
	m.accept(t, "LaneClosed", m.l.Close)
	m.status = StatusClosed
}

func (m *laneModel) check(t *rapid.T) {
	if m.l.Status() != m.status || m.l.CostPerUnitCents() != m.cost || m.l.EmissionPerUnitG() != m.emit || m.l.Version() != m.version {
		t.Fatalf("lane %s cost %d emission %d v%d, model %s %d %d v%d",
			m.l.Status(), m.l.CostPerUnitCents(), m.l.EmissionPerUnitG(), m.l.Version(), m.status, m.cost, m.emit, m.version)
	}
	if (m.status == StatusClosed) == m.l.ClosedAt().IsZero() {
		t.Fatalf("closedAt %v in status %s", m.l.ClosedAt(), m.status)
	}
	snap := m.l.Snapshot()
	back, err := Restore(snap)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("snapshot does not restore unchanged: %v", err)
	}
}

// TestLaneLifecycleProp drives an OPEN lane through random declare-cost / declare-emission / close commands, in and
// out of range: declarations only on an OPEN lane, CLOSED is terminal and keeps the declared values, a refused command
// changes nothing, every accepted one raises one event at version+1, and the lane always restores from its snapshot.
func TestLaneLifecycleProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		origin := propNode(t, "n1", node.SortationCenter, "", node.StatusActive)
		dest := propNode(t, "n2", node.DeliveryStation, "", node.StatusActive)
		l, _, err := Open(NewLane{ID: "lane-1", Mode: ModeGround, NominalTransitMinutes: 60}, origin, dest, propNow)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		m := &laneModel{l: l, status: StatusOpen, version: 1, now: propNow}
		t.Repeat(map[string]func(*rapid.T){"cost": m.declareCost, "emission": m.declareEmission, "close": m.closeLane, "": m.check})
	})
}
