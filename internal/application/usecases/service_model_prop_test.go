package usecases_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/node-topology/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/node-topology/internal/adapters/outbound/kafka"
	"github.com/claudioed/node-topology/internal/adapters/outbound/memory"
	"github.com/claudioed/node-topology/internal/application/ports"
	"github.com/claudioed/node-topology/internal/application/usecases"
	"github.com/claudioed/node-topology/internal/application/views"
	"github.com/claudioed/node-topology/internal/domain/lane"
	"github.com/claudioed/node-topology/internal/domain/node"
	"github.com/claudioed/node-topology/internal/domain/region"
	"github.com/claudioed/node-topology/internal/domain/servicearea"
	"github.com/claudioed/node-topology/internal/domain/shared"
)

// svcType is the CloudEvents type of every event the service publishes, written out as the asyncapi names them.
var svcType = map[string]string{
	"RegionDefined":                  "com.retailnetwork.logistics.node-topology.region.RegionDefined",
	"NodeRegistered":                 "com.retailnetwork.logistics.node-topology.node.NodeRegistered",
	"NodeOperationalProfileDeclared": "com.retailnetwork.logistics.node-topology.node.NodeOperationalProfileDeclared",
	"NodeActivated":                  "com.retailnetwork.logistics.node-topology.node.NodeActivated",
	"NodeSuspended":                  "com.retailnetwork.logistics.node-topology.node.NodeSuspended",
	"NodeRetired":                    "com.retailnetwork.logistics.node-topology.node.NodeRetired",
	"LaneOpened":                     "com.retailnetwork.logistics.node-topology.lane.LaneOpened",
	"LaneClosed":                     "com.retailnetwork.logistics.node-topology.lane.LaneClosed",
	"LaneCostDeclared":               "com.retailnetwork.logistics.node-topology.lane.LaneCostDeclared",
	"ServiceAreaAssigned":            "com.retailnetwork.logistics.node-topology.servicearea.ServiceAreaAssigned",
}

// svcLaneRules is the part of the lane_rules table the model's three node types can use.
var svcLaneRules = map[[2]node.Type]bool{
	{node.FulfillmentCenter, node.SortationCenter}: true, {node.FulfillmentCenter, node.DeliveryStation}: true,
	{node.SortationCenter, node.SortationCenter}: true, {node.SortationCenter, node.DeliveryStation}: true,
}

const (
	svcGhostNode = node.ID("node-ghost")
	svcGhostLane = lane.ID("lane-ghost")
)

// svcNode, svcLane and svcArea are the model of one stored aggregate: what the repositories must hold.
type svcNode struct {
	typ       node.Type
	status    node.Status
	revisions int
	revision  int
	complete  bool
	version   int64
}

type svcLane struct {
	origin, dest node.ID
	mode         lane.Mode
	open         bool
	cost         int64
	version      int64
}

type svcArea struct {
	station    node.ID
	assignment int
	version    int64
}

// svcWant is one event the model expects on the wire.
type svcWant struct{ name, subject string }

type svcHarness struct {
	ctx     context.Context
	store   *memory.Store
	clock   *memory.Clock
	deps    usecases.Deps
	enc     *kafka.Encoder
	cov     *svcCoverage
	seen    int
	last    func(*rapid.T)
	retry   bool
	regions map[region.ID]string
	codes   map[string]bool
	vendors map[string]bool
	nodes   map[node.ID]*svcNode
	nodeIDs []node.ID
	lanes   map[lane.ID]*svcLane
	laneIDs []lane.ID
	areas   map[servicearea.PostalPrefix]*svcArea
}

func newSvcHarness(cov *svcCoverage) *svcHarness {
	s := memory.NewStore()
	h := &svcHarness{
		ctx: context.Background(), store: s, clock: memory.NewClock(time.Date(2026, 11, 2, 8, 0, 0, 0, time.FixedZone("BRT", -3*3600))),
		cov: cov, regions: map[region.ID]string{}, codes: map[string]bool{}, vendors: map[string]bool{},
		nodes: map[node.ID]*svcNode{}, lanes: map[lane.ID]*svcLane{}, areas: map[servicearea.PostalPrefix]*svcArea{},
	}
	ceIDs := 0
	h.enc = &kafka.Encoder{NewID: func() string { ceIDs++; return "ce-" + strconv.Itoa(ceIDs) }}
	h.deps = usecases.Deps{
		Nodes: s.Nodes(), Lanes: s.Lanes(), ServiceAreas: s.ServiceAreas(), Regions: s.Regions(), Outbox: s.Outbox(),
		UoW: s.UnitOfWork(), Clock: h.clock, IDs: &memory.SequentialIDs{},
	}
	return h
}

// run records cmd as the last command and runs it; retry runs the last command again, exactly as it was sent.
func (h *svcHarness) run(t *rapid.T, cmd func(*rapid.T)) {
	h.last = cmd
	cmd(t)
}

func (h *svcHarness) retryLast(t *rapid.T) {
	if h.last == nil {
		return
	}
	h.retry = true
	h.last(t)
	h.retry = false
}

func (h *svcHarness) outcome(label string) {
	if h.retry {
		label = "retry:" + label
	}
	h.cov.hit(label)
}

// expect compares one use-case call with the model: a predicted refusal (want) must be that sentinel and publish
// nothing; an accepted call publishes exactly the events accept returns (after advancing the model), checked on the
// wire through the real CloudEvents encoder and decoder.
func (h *svcHarness) expect(t *rapid.T, label string, err, want error, accept func() []svcWant) {
	all := h.store.Outbox().Events()
	fresh := all[h.seen:]
	if want != nil {
		if !errors.Is(err, want) || len(fresh) != 0 {
			t.Fatalf("%s: err %v, %d new events; want %v and nothing published", label, err, len(fresh), want)
		}
		h.outcome("refused:" + label + ":" + want.Error())
		return
	}
	if err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	h.seen = len(all)
	h.checkWire(t, label, fresh, accept())
	h.outcome("ok:" + label)
}

func (h *svcHarness) checkWire(t *rapid.T, label string, got []shared.Event, want []svcWant) {
	if len(got) != len(want) {
		t.Fatalf("%s published %d events, want %v", label, len(got), want)
	}
	at := h.clock.Now().UTC()
	for i, ev := range got {
		msg, err := h.enc.Encode(ev)
		if err != nil {
			t.Fatalf("%s: encode %s: %v", label, ev.EventName(), err)
		}
		ce, err := cloudevents.Decode(msg.Value)
		if err != nil {
			t.Fatalf("%s: decode %s: %v", label, ev.EventName(), err)
		}
		if ce.SpecVersion() != "1.0" || ce.Type() != svcType[want[i].name] || ce.Subject() != want[i].subject ||
			string(msg.Key) != want[i].subject || !ce.Time().Equal(at) {
			t.Fatalf("%s: event %d is %s/%s at %v (key %q), want %s/%s at %v", label, i, ce.Type(), ce.Subject(), ce.Time(), msg.Key,
				svcType[want[i].name], want[i].subject, at)
		}
	}
}

// ---- regions -----------------------------------------------------------------

func (h *svcHarness) defineRegion(t *rapid.T) {
	code := rapid.SampledFrom([]string{"R1", "R1", "R2", "R3", "r 1"}).Draw(t, "code")
	h.run(t, func(t *rapid.T) { h.doDefineRegion(t, code) })
}

func (h *svcHarness) doDefineRegion(t *rapid.T, code string) {
	h.clock.Advance(time.Minute)
	v, err := usecases.NewDefineRegion(h.deps).Execute(h.ctx, usecases.DefineRegionCommand{Code: code, Name: "Region " + code})
	var want error
	switch {
	case code == "r 1":
		want = shared.ErrValidation
	case h.codes[code]:
		want = region.ErrRegionCodeTaken
	}
	h.expect(t, "region", err, want, func() []svcWant {
		id := region.ID(v.RegionID)
		if _, taken := h.regions[id]; taken || v.Code != code {
			t.Fatalf("defined region %+v: id not fresh or code changed", v)
		}
		h.regions[id], h.codes[code] = code, true
		return []svcWant{{"RegionDefined", v.RegionID}}
	})
}

// ---- nodes -------------------------------------------------------------------

func (h *svcHarness) regionIDs() []region.ID {
	ids := make([]region.ID, 0, len(h.regions))
	for id := range h.regions {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func (h *svcHarness) registerNode(t *rapid.T) {
	typ := rapid.SampledFrom([]node.Type{node.DeliveryStation, node.SortationCenter, node.FulfillmentCenter}).Draw(t, "type")
	reg := region.ID("region-ghost")
	if ids := h.regionIDs(); len(ids) > 0 && rapid.IntRange(0, 5).Draw(t, "ghostRegion") > 0 {
		reg = rapid.SampledFrom(ids).Draw(t, "region")
	}
	cmd := usecases.RegisterNodeCommand{
		Type: typ, Operator: node.OperatorNetwork, RegionID: reg, Timezone: "America/Sao_Paulo",
		Location: node.GeoLocation{PostalCode: "01310", CountryCode: "BR"},
	}
	if typ == node.FulfillmentCenter {
		cmd.Operator = node.OperatorVendor
		cmd.Vendor = &node.VendorRef{VendorID: "vendor-1", VendorNodeCode: rapid.SampledFrom([]string{"V-1", "V-2", "V-3", "V-4"}).Draw(t, "code")}
	}
	h.run(t, func(t *rapid.T) { h.doRegister(t, cmd) })
}

func (h *svcHarness) doRegister(t *rapid.T, cmd usecases.RegisterNodeCommand) {
	h.clock.Advance(time.Minute)
	v, err := usecases.NewRegisterNode(h.deps).Execute(h.ctx, cmd)
	var want error
	_, known := h.regions[cmd.RegionID]
	switch {
	case !known:
		want = region.ErrUnknownRegion
	case cmd.Vendor != nil && h.vendors[cmd.Vendor.VendorNodeCode]:
		want = node.ErrVendorNodeCodeTaken
	}
	h.expect(t, "register", err, want, func() []svcWant {
		id := node.ID(v.NodeID)
		if _, taken := h.nodes[id]; taken || id == svcGhostNode || v.Status != string(node.StatusProposed) || v.NodeType != string(cmd.Type) {
			t.Fatalf("registered node %+v: id not fresh or not a PROPOSED %s", v, cmd.Type)
		}
		h.nodes[id] = &svcNode{typ: cmd.Type, status: node.StatusProposed, version: 1}
		h.nodeIDs = append(h.nodeIDs, id)
		if cmd.Vendor != nil {
			h.vendors[cmd.Vendor.VendorNodeCode] = true
		}
		return []svcWant{{"NodeRegistered", v.NodeID}}
	})
}

// drawNode draws a registered node, and one time in eight (or when there is none) an id nobody registered.
func (h *svcHarness) drawNode(t *rapid.T, label string) node.ID {
	if len(h.nodeIDs) == 0 || rapid.IntRange(0, 7).Draw(t, label+"Ghost") == 0 {
		return svcGhostNode
	}
	return rapid.SampledFrom(h.nodeIDs).Draw(t, label)
}

// lifecycle predicts a lifecycle command on a stored node: unknown id, RETIRED, then the transition table, then
// the completeness of a fulfilment centre that is to become ACTIVE.
func (h *svcHarness) lifecycle(id node.ID, to node.Status) error {
	n, ok := h.nodes[id]
	if !ok {
		return ports.ErrNotFound
	}
	from := n.status
	legal := map[node.Status][]node.Status{
		node.StatusActive: {node.StatusProposed, node.StatusSuspended}, node.StatusSuspended: {node.StatusActive},
		node.StatusRetired: {node.StatusActive, node.StatusSuspended},
	}[to]
	switch {
	case from == node.StatusRetired:
		return node.ErrNodeRetired
	case !slices.Contains(legal, from):
		return shared.ErrIllegalTransition
	case to == node.StatusActive && n.typ == node.FulfillmentCenter && !n.complete:
		return node.ErrIncompleteOperationalProfile
	}
	return nil
}

func (h *svcHarness) moveNode(t *rapid.T) {
	id := h.drawNode(t, "node")
	to := rapid.SampledFrom([]node.Status{node.StatusActive, node.StatusActive, node.StatusActive, node.StatusSuspended, node.StatusRetired}).Draw(t, "to")
	h.run(t, func(t *rapid.T) { h.doMove(t, id, to) })
}

func (h *svcHarness) doMove(t *rapid.T, id node.ID, to node.Status) {
	h.clock.Advance(time.Minute)
	var (
		v    views.Node
		err  error
		name string
	)
	switch to {
	case node.StatusActive:
		v, err = usecases.NewActivateNode(h.deps).Execute(h.ctx, id)
		name = "NodeActivated"
	case node.StatusSuspended:
		v, err = usecases.NewSuspendNode(h.deps).Execute(h.ctx, id, "maintenance")
		name = "NodeSuspended"
	default:
		v, err = usecases.NewRetireNode(h.deps).Execute(h.ctx, id)
		name = "NodeRetired"
	}
	h.expect(t, "move:"+string(to), err, h.lifecycle(id, to), func() []svcWant {
		n := h.nodes[id]
		n.status, n.version = to, n.version+1
		if v.Status != string(to) || v.NodeID != string(id) {
			t.Fatalf("moved node view %+v, want %s %s", v, id, to)
		}
		return []svcWant{{name, string(id)}}
	})
}

// svcDeclaration is a valid profile declaration at the revision, complete (a cutoff and a handling time) or not.
func svcDeclaration(revision int, complete bool) node.ProfileDeclaration {
	d := node.ProfileDeclaration{
		Revision: revision, Timezone: "America/Sao_Paulo",
		OperatingHours:      node.OperatingHours{node.Monday: {Start: "08:00", End: "18:00"}},
		HandlingTimeMinutes: 60, ThroughputCap: node.ThroughputCap{Value: 100, TimeUnit: node.TimeUnitHour, Unit: node.UnitOrder},
		DeclaredBy: node.DeclaredByNetworkOps,
	}
	if complete {
		d.Cutoffs = []node.CutoffSlot{{LocalTime: "10:00"}}
	}
	return d
}

func (h *svcHarness) declareProfile(t *rapid.T) {
	id := h.drawNode(t, "node")
	if fc, n := h.firstNode(node.FulfillmentCenter); n != nil && rapid.Bool().Draw(t, "theFC") {
		id = fc
	}
	cur := 0
	if n, ok := h.nodes[id]; ok {
		cur = n.revision
	}
	d := svcDeclaration(cur+rapid.SampledFrom([]int{1, 1, 1, 0}).Draw(t, "revisionStep"), rapid.IntRange(0, 2).Draw(t, "complete") > 0)
	h.run(t, func(t *rapid.T) { h.doDeclare(t, id, d) })
}

func (h *svcHarness) doDeclare(t *rapid.T, id node.ID, d node.ProfileDeclaration) {
	h.clock.Advance(time.Minute)
	v, err := usecases.NewDeclareOperationalProfile(h.deps).Execute(h.ctx, usecases.DeclareOperationalProfileCommand{NodeID: id, Declaration: d})
	n, ok := h.nodes[id]
	complete := len(d.Cutoffs) > 0
	var want error
	switch {
	case !ok:
		want = ports.ErrNotFound
	case n.status == node.StatusRetired:
		want = node.ErrNodeRetired
	case d.Revision <= n.revision:
		want = node.ErrStaleProfileRevision
	case n.status == node.StatusActive && n.typ == node.FulfillmentCenter && !complete:
		want = node.ErrIncompleteOperationalProfile
	}
	h.expect(t, "declare", err, want, func() []svcWant {
		n.revision, n.complete, n.revisions, n.version = d.Revision, complete, n.revisions+1, n.version+1
		if v.OperationalProfile == nil || v.OperationalProfile.ProfileRevision != d.Revision {
			t.Fatalf("declared revision %d, view %+v", d.Revision, v.OperationalProfile)
		}
		return []svcWant{{"NodeOperationalProfileDeclared", string(id)}}
	})
}

// ---- lanes -------------------------------------------------------------------

func (h *svcHarness) openLane(t *rapid.T) {
	cmd := usecases.OpenLaneCommand{
		OriginNodeID: h.drawNode(t, "origin"), DestinationNodeID: h.drawNode(t, "destination"),
		Mode: rapid.SampledFrom([]lane.Mode{lane.ModeGround, lane.ModeGround, lane.ModeAir}).Draw(t, "mode"), NominalTransitMinutes: 120,
	}
	h.run(t, func(t *rapid.T) { h.doOpen(t, cmd) })
}

func (h *svcHarness) openTriple(o, d node.ID, m lane.Mode) bool {
	for _, l := range h.lanes {
		if l.open && l.origin == o && l.dest == d && l.mode == m {
			return true
		}
	}
	return false
}

func (h *svcHarness) predictOpen(cmd usecases.OpenLaneCommand) error {
	o, okO := h.nodes[cmd.OriginNodeID]
	d, okD := h.nodes[cmd.DestinationNodeID]
	switch {
	case !okO || !okD:
		return ports.ErrNotFound
	case cmd.OriginNodeID == cmd.DestinationNodeID:
		return lane.ErrLaneLoop
	case !svcLaneRules[[2]node.Type{o.typ, d.typ}]:
		return lane.ErrLaneTypePairNotAllowed
	case o.status != node.StatusActive || d.status != node.StatusActive:
		return lane.ErrLaneEndpointNotActive
	case h.openTriple(cmd.OriginNodeID, cmd.DestinationNodeID, cmd.Mode):
		return lane.ErrDuplicateLane
	}
	return nil
}

func (h *svcHarness) doOpen(t *rapid.T, cmd usecases.OpenLaneCommand) {
	h.clock.Advance(time.Minute)
	v, err := usecases.NewOpenLane(h.deps).Execute(h.ctx, cmd)
	h.expect(t, "open", err, h.predictOpen(cmd), func() []svcWant {
		id := lane.ID(v.LaneID)
		if _, taken := h.lanes[id]; taken || id == svcGhostLane || v.Status != string(lane.StatusOpen) {
			t.Fatalf("opened lane %+v: id not fresh or not OPEN", v)
		}
		h.lanes[id] = &svcLane{origin: cmd.OriginNodeID, dest: cmd.DestinationNodeID, mode: cmd.Mode, open: true, version: 1}
		h.laneIDs = append(h.laneIDs, id)
		return []svcWant{{"LaneOpened", v.LaneID}}
	})
}

func (h *svcHarness) drawLane(t *rapid.T) lane.ID {
	if len(h.laneIDs) == 0 || rapid.IntRange(0, 7).Draw(t, "laneGhost") == 0 {
		return svcGhostLane
	}
	return rapid.SampledFrom(h.laneIDs).Draw(t, "lane")
}

func (h *svcHarness) closeLane(t *rapid.T) {
	id := h.drawLane(t)
	h.run(t, func(t *rapid.T) { h.doClose(t, id) })
}

func (h *svcHarness) doClose(t *rapid.T, id lane.ID) {
	h.clock.Advance(time.Minute)
	v, err := usecases.NewCloseLane(h.deps).Execute(h.ctx, id)
	l, ok := h.lanes[id]
	var want error
	switch {
	case !ok:
		want = ports.ErrNotFound
	case !l.open:
		want = shared.ErrIllegalTransition
	}
	h.expect(t, "close", err, want, func() []svcWant {
		l.open, l.version = false, l.version+1
		if v.Status != string(lane.StatusClosed) || v.ClosedAt == nil {
			t.Fatalf("closed lane view %+v", v)
		}
		return []svcWant{{"LaneClosed", string(id)}}
	})
}

func (h *svcHarness) declareCost(t *rapid.T) {
	id := h.drawLane(t)
	cost := rapid.SampledFrom([]int64{0, 1, 250, lane.MaxCostPerUnitCents, lane.MaxCostPerUnitCents + 1, -1}).Draw(t, "cost")
	h.run(t, func(t *rapid.T) { h.doCost(t, id, cost) })
}

func (h *svcHarness) doCost(t *rapid.T, id lane.ID, cost int64) {
	h.clock.Advance(time.Minute)
	v, err := usecases.NewDeclareLaneCost(h.deps).Execute(h.ctx, usecases.DeclareLaneCostCommand{LaneID: id, CostPerUnitCents: cost})
	l, ok := h.lanes[id]
	var want error
	switch {
	case !ok:
		want = ports.ErrNotFound
	case cost < 0 || cost > lane.MaxCostPerUnitCents:
		want = shared.ErrValidation
	case !l.open:
		want = shared.ErrIllegalTransition
	}
	h.expect(t, "cost", err, want, func() []svcWant {
		l.cost, l.version = cost, l.version+1
		if v.CostPerUnitCents != cost {
			t.Fatalf("declared cost %d, view %+v", cost, v)
		}
		return []svcWant{{"LaneCostDeclared", string(id)}}
	})
}

// ---- service areas -------------------------------------------------------------

func (h *svcHarness) assignArea(t *rapid.T) {
	prefix := servicearea.PostalPrefix(rapid.SampledFrom([]string{"01000", "02000"}).Draw(t, "prefix"))
	cur := 0
	if a, ok := h.areas[prefix]; ok {
		cur = a.assignment
	}
	station := h.drawNode(t, "station")
	if ds, n := h.firstNode(node.DeliveryStation); n != nil && rapid.Bool().Draw(t, "theStation") {
		station = ds
	}
	cmd := usecases.AssignServiceAreaCommand{
		PostalPrefix: prefix, DeliveryStationNodeID: station,
		AssignmentVersion: rapid.SampledFrom([]int{cur + 1, cur + 1, cur + 2, cur, 0}).Draw(t, "version"),
	}
	h.run(t, func(t *rapid.T) { h.doAssign(t, cmd) })
}

func (h *svcHarness) predictAssign(cmd usecases.AssignServiceAreaCommand) error {
	st, ok := h.nodes[cmd.DeliveryStationNodeID]
	cur := 0
	if a, assigned := h.areas[cmd.PostalPrefix]; assigned {
		cur = a.assignment
	}
	switch {
	case !ok:
		return ports.ErrNotFound
	case cmd.AssignmentVersion < 1:
		return shared.ErrValidation
	case st.typ != node.DeliveryStation || st.status != node.StatusActive:
		return servicearea.ErrNotADeliveryStation
	case cmd.AssignmentVersion <= cur:
		return servicearea.ErrStaleAssignmentVersion
	}
	return nil
}

func (h *svcHarness) doAssign(t *rapid.T, cmd usecases.AssignServiceAreaCommand) {
	h.clock.Advance(time.Minute)
	v, err := usecases.NewAssignServiceArea(h.deps).Execute(h.ctx, cmd)
	h.expect(t, "assign", err, h.predictAssign(cmd), func() []svcWant {
		a, ok := h.areas[cmd.PostalPrefix]
		if !ok {
			a = &svcArea{}
			h.areas[cmd.PostalPrefix] = a
		}
		a.station, a.assignment, a.version = cmd.DeliveryStationNodeID, cmd.AssignmentVersion, a.version+1
		if v.AssignmentVersion != cmd.AssignmentVersion || v.DeliveryStationNodeID != string(cmd.DeliveryStationNodeID) {
			t.Fatalf("assignment %+v, view %+v", cmd, v)
		}
		return []svcWant{{"ServiceAreaAssigned", string(cmd.PostalPrefix)}}
	})
}

// ---- advance -------------------------------------------------------------------

// firstNode returns the first registered node of the type that is not RETIRED (in registration order).
func (h *svcHarness) firstNode(typ node.Type) (node.ID, *svcNode) {
	for _, id := range h.nodeIDs {
		if n := h.nodes[id]; n.typ == typ && n.status != node.StatusRetired {
			return id, n
		}
	}
	return "", nil
}

// advance runs the next legal command of the network's happy path through the same checked do* helpers, so lanes,
// declared costs and assignments (which need two ACTIVE nodes of the right types) are reached at 100 checks:
// register and activate a sortation centre and a delivery station, open the lane between them, then declare a cost,
// assign a prefix to the station or close the lane.
func (h *svcHarness) advance(t *rapid.T) {
	reg := h.regionIDs()[0]
	if h.advanceNetwork(t, reg) {
		return
	}
	sc, _ := h.firstNode(node.SortationCenter)
	ds, _ := h.firstNode(node.DeliveryStation)
	if !h.openTriple(sc, ds, lane.ModeGround) {
		cmd := usecases.OpenLaneCommand{OriginNodeID: sc, DestinationNodeID: ds, Mode: lane.ModeGround, NominalTransitMinutes: 120}
		h.run(t, func(t *rapid.T) { h.doOpen(t, cmd) })
		return
	}
	if h.advanceFC(t, reg) {
		return
	}
	h.advanceLane(t, sc, ds)
}

// advanceNetwork registers and activates the first sortation centre and delivery station; it reports whether it ran
// a command.
func (h *svcHarness) advanceNetwork(t *rapid.T, reg region.ID) bool {
	for _, typ := range []node.Type{node.SortationCenter, node.DeliveryStation} {
		id, n := h.firstNode(typ)
		if n == nil {
			cmd := usecases.RegisterNodeCommand{
				Type: typ, Operator: node.OperatorNetwork, RegionID: reg, Timezone: "America/Sao_Paulo",
				Location: node.GeoLocation{PostalCode: "01310", CountryCode: "BR"},
			}
			h.run(t, func(t *rapid.T) { h.doRegister(t, cmd) })
			return true
		}
		if n.status != node.StatusActive {
			h.run(t, func(t *rapid.T) { h.doMove(t, id, node.StatusActive) })
			return true
		}
	}
	return false
}

// advanceLane works on the OPEN lane from sc to ds: declare a cost, assign a prefix to ds under the next version,
// open the same lane again (a duplicate), or close it.
func (h *svcHarness) advanceLane(t *rapid.T, sc, ds node.ID) {
	var open lane.ID
	for _, id := range h.laneIDs {
		if l := h.lanes[id]; l.open && l.origin == sc && l.dest == ds && l.mode == lane.ModeGround {
			open = id
		}
	}
	switch rapid.IntRange(0, 5).Draw(t, "advanceStep") {
	case 0, 1:
		cost := rapid.SampledFrom([]int64{0, 1, 250, lane.MaxCostPerUnitCents}).Draw(t, "advanceCost")
		h.run(t, func(t *rapid.T) { h.doCost(t, open, cost) })
		if rapid.IntRange(0, 2).Draw(t, "advanceResend") == 0 { // a client re-sending the declaration at once
			h.retryLast(t)
		}
	case 2, 3:
		prefix := servicearea.PostalPrefix(rapid.SampledFrom([]string{"01000", "02000"}).Draw(t, "advancePrefix"))
		next := 1
		if a, ok := h.areas[prefix]; ok {
			next = a.assignment + 1
		}
		cmd := usecases.AssignServiceAreaCommand{PostalPrefix: prefix, DeliveryStationNodeID: ds, AssignmentVersion: next}
		h.run(t, func(t *rapid.T) { h.doAssign(t, cmd) })
	case 4: // the same lane again: a duplicate of the OPEN triple
		cmd := usecases.OpenLaneCommand{OriginNodeID: sc, DestinationNodeID: ds, Mode: lane.ModeGround, NominalTransitMinutes: 90}
		h.run(t, func(t *rapid.T) { h.doOpen(t, cmd) })
	default:
		h.run(t, func(t *rapid.T) { h.doClose(t, open) })
	}
}

// advanceFC brings one fulfilment centre to ACTIVE, one time in three: register it, declare a complete profile,
// activate it. It reports whether it ran a command.
func (h *svcHarness) advanceFC(t *rapid.T, reg region.ID) bool {
	if rapid.IntRange(0, 2).Draw(t, "advanceFC") > 0 {
		return false
	}
	id, n := h.firstNode(node.FulfillmentCenter)
	switch {
	case n == nil:
		cmd := usecases.RegisterNodeCommand{
			Type: node.FulfillmentCenter, Operator: node.OperatorVendor, RegionID: reg, Timezone: "America/Sao_Paulo",
			Location: node.GeoLocation{PostalCode: "01310", CountryCode: "BR"},
			Vendor:   &node.VendorRef{VendorID: "vendor-1", VendorNodeCode: "V-" + strconv.Itoa(len(h.nodeIDs)+10)},
		}
		h.run(t, func(t *rapid.T) { h.doRegister(t, cmd) })
	case !n.complete:
		d := svcDeclaration(n.revision+1, true)
		h.run(t, func(t *rapid.T) { h.doDeclare(t, id, d) })
	case n.status != node.StatusActive:
		h.run(t, func(t *rapid.T) { h.doMove(t, id, node.StatusActive) })
	default:
		return false
	}
	return true
}

// ---- invariant ---------------------------------------------------------------

// check holds after every action: the repositories hold exactly the modelled aggregates (count, status, version,
// declared values) and the outbox holds exactly the events checked so far.
func (h *svcHarness) check(t *rapid.T) {
	want := memory.Counts{Nodes: len(h.nodes), Lanes: len(h.lanes), ServiceAreas: len(h.areas), Regions: len(h.regions), OutboxEvents: h.seen}
	want.VersionSum = int64(len(h.regions)) + h.checkNodes(t, &want) + h.checkLanes(t) + h.checkAreas(t)
	for id, code := range h.regions {
		if r, err := h.deps.Regions.Get(h.ctx, id); err != nil || r.Code() != code {
			t.Fatalf("stored region %s: %v; model code %s", id, err, code)
		}
	}
	if got := h.store.Counts(); got != want {
		t.Fatalf("store counts %+v, model %+v", got, want)
	}
}

// checkNodes compares every stored node with the model, adds the profile revision rows the model expects to want,
// and returns the sum of the node versions.
func (h *svcHarness) checkNodes(t *rapid.T, want *memory.Counts) int64 {
	var versions int64
	for id, m := range h.nodes {
		n, err := h.deps.Nodes.Get(h.ctx, id)
		if err != nil || n.Status() != m.status || n.Version() != m.version || n.ProfileRevision() != m.revision {
			t.Fatalf("stored node %s: %v; model %+v", id, err, *m)
		}
		want.ProfileRevisions += m.revisions
		versions += m.version
	}
	return versions
}

func (h *svcHarness) checkLanes(t *rapid.T) int64 {
	var versions int64
	for id, m := range h.lanes {
		l, err := h.deps.Lanes.Get(h.ctx, id)
		if err != nil || (l.Status() == lane.StatusOpen) != m.open || l.CostPerUnitCents() != m.cost || l.Version() != m.version {
			t.Fatalf("stored lane %s: %v; model %+v", id, err, *m)
		}
		versions += m.version
	}
	return versions
}

func (h *svcHarness) checkAreas(t *rapid.T) int64 {
	var versions int64
	for p, m := range h.areas {
		a, err := h.deps.ServiceAreas.Get(h.ctx, p)
		if err != nil || a.DeliveryStationNodeID() != m.station || a.AssignmentVersion() != m.assignment || a.Version() != m.version {
			t.Fatalf("stored area %s: %v; model %+v", p, err, *m)
		}
		versions += m.version
	}
	return versions
}

// runServiceModel drives the command use cases over the in-memory adapters (one atomic store, so a refused command
// provably changes nothing) through 5 to 80 weighted commands, legal and illegal, plus exact re-sends of the last
// command, starting from one defined region.
func runServiceModel(t *testing.T, cov *svcCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		h := newSvcHarness(cov)
		h.doDefineRegion(t, "R1")
		cov.loop(t, 5, 80, []svcAction{
			{"defineRegion", 1, h.defineRegion}, {"registerNode", 2, h.registerNode}, {"declareProfile", 2, h.declareProfile},
			{"moveNode", 4, h.moveNode}, {"openLane", 3, h.openLane}, {"closeLane", 1, h.closeLane},
			{"declareCost", 2, h.declareCost}, {"assignArea", 3, h.assignArea}, {"retry", 3, h.retryLast},
			{"advance", 6, h.advance},
		}, h.check)
	})
}

// TestServiceModelProp is the model-based test of the command use cases: every command's result and error match the
// model (refusals are the sentinel of the first rule broken: unknown id, then the domain's rules in order, then the
// uniqueness checks), a refused command publishes nothing and stores nothing, an accepted one publishes exactly
// one CloudEvents 1.0 event whose type, subject, key and time the model predicts, minted ids are fresh, and the
// store holds exactly the modelled aggregates. Re-sending the last command is predicted from the state it left:
// a register, define-region, open-lane, assignment or lifecycle re-send is refused (vendor code / region code
// taken, duplicate lane, stale version, illegal transition) with no second event; the use cases have no idempotency
// key of their own (the HTTP Idempotency-Key middleware replays those, see PBT.md), so a re-sent NETWORK node
// registration or cost declaration is a second, accepted command.
func TestServiceModelProp(t *testing.T) { runServiceModel(t, nil) }

// TestServiceModelPropCoverage is the generator check of TestServiceModelProp at the default 100 checks. It pools
// two runs: with ~40 required outcomes, the rarest (re-sends of a specific accepted command) average under 10 per run.
func TestServiceModelPropCoverage(t *testing.T) {
	cov := newSvcCoverage()
	for range 2 {
		runServiceModel(t, cov)
	}
	t.Logf("outcomes %v", cov.states)
	cov.require(t,
		"ok:region", "refused:region:validation failed", "refused:region:region code taken",
		"ok:register", "refused:register:unknown region", "refused:register:vendor node code taken",
		"ok:declare", "refused:declare:not found", "refused:declare:stale profile revision", "refused:declare:node retired",
		"refused:declare:incomplete operational profile",
		"ok:move:ACTIVE", "ok:move:SUSPENDED", "ok:move:RETIRED", "refused:move:ACTIVE:incomplete operational profile",
		"refused:move:ACTIVE:illegal transition", "refused:move:ACTIVE:node retired", "refused:move:ACTIVE:not found",
		"ok:open", "refused:open:not found", "refused:open:lane loop", "refused:open:lane type pair not allowed",
		"refused:open:lane endpoint not active", "refused:open:duplicate lane",
		"ok:close", "refused:close:illegal transition", "refused:close:not found",
		"ok:cost", "refused:cost:validation failed", "refused:cost:illegal transition",
		"ok:assign", "refused:assign:not found", "refused:assign:validation failed", "refused:assign:not a delivery station",
		"refused:assign:stale assignment version",
		"retry:ok:register", "retry:ok:cost", "retry:refused:register:vendor node code taken", "retry:refused:open:duplicate lane",
		"retry:refused:assign:stale assignment version", "retry:refused:region:region code taken",
	)
}
