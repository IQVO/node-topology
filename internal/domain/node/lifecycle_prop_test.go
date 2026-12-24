package node

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/claudioed/node-topology/internal/domain/shared"
)

// propZone is a non-UTC zone: every command runs with the caller's clock in it, so the model can require that the
// aggregate stores and publishes UTC instants.
var propZone = time.FixedZone("BRT", -3*60*60)

// propFault breaks one rule of a profile declaration. applies says whether the rule can be broken for a node of
// that type and operator; want is the sentinel the declaration must then be refused with (nil: no rule is broken,
// the fault only shapes the declaration). late marks the one rule DeclareProfile checks after the completeness rule
// of an ACTIVE fulfilment centre (sort dwell, the last check of checkProfileFits); every other rule comes before it.
type propFault struct {
	name    string
	applies func(Type, Operator) bool
	mutate  func(*ProfileDeclaration)
	want    error
	late    bool
}

func propAlways(Type, Operator) bool { return true }

var propFaults = []propFault{
	{"none", propAlways, func(*ProfileDeclaration) {}, nil, false},
	{"inbound-without-capability", func(t Type, _ Operator) bool { return t != FulfillmentCenter && t != InboundCrossDock },
		func(d *ProfileDeclaration) { v := 5; d.Inbound = &InboundLimits{MaxCartonWeightG: &v} }, ErrInboundLimitsNotAllowed, false},
	{"fast-assortment-outside-fc", func(t Type, _ Operator) bool { return t != FulfillmentCenter },
		func(d *ProfileDeclaration) { v := 5; d.FastAssortmentVolumeDm3 = &v }, shared.ErrValidation, false},
	{"sort-dwell-outside-sort-types", func(t Type, _ Operator) bool { return t != SortationCenter && t != AirHub },
		func(d *ProfileDeclaration) { v := 5; d.SortDwellMinutes = &v }, ErrSortDwellNotAllowed, true},
	{"vendor-declares-network-node", func(_ Type, o Operator) bool { return o == OperatorNetwork },
		func(d *ProfileDeclaration) { d.DeclaredBy = DeclaredByVendor }, shared.ErrValidation, false},
	{"timezone-shape", propAlways, func(d *ProfileDeclaration) { d.Timezone = "not a zone" }, shared.ErrValidation, false},
	{"cutoff-outside-hours", propAlways, func(d *ProfileDeclaration) {
		d.OperatingHours = OperatingHours{Monday: {Start: "08:00", End: "12:00"}}
		d.Cutoffs = []CutoffSlot{{LocalTime: "13:00", Days: []Weekday{Monday}}}
	}, ErrCutoffOutsideOperatingHours, false},
	{"no-cutoff", propAlways, func(d *ProfileDeclaration) { d.Cutoffs = nil }, nil, false},
	{"zero-handling", propAlways, func(d *ProfileDeclaration) { d.HandlingTimeMinutes = 0 }, nil, false},
}

// lifecycleModel is the oracle of one Node: the status, the lifecycle instants, the suspension, the current profile
// revision and the version the transition table and the profile rules say it must hold. It never reads the node
// back to decide what the node should do.
type lifecycleModel struct {
	n           *Node
	id          ID
	typ         Type
	op          Operator
	status      Status
	profile     *OperationalProfile
	activatedAt time.Time
	suspendedAt time.Time
	retiredAt   time.Time
	reason      string
	version     int64
	now         time.Time
	cov         *modelCoverage
}

func newLifecycleModel(n *Node, in Registration, cov *modelCoverage) *lifecycleModel {
	return &lifecycleModel{n: n, id: in.ID, typ: in.Type, op: in.Operator, status: StatusProposed, version: 1, now: propNow, cov: cov}
}

func (m *lifecycleModel) revision() int {
	if m.profile == nil {
		return 0
	}
	return m.profile.Revision
}

// complete is the model's own reading of the activation rule: at least one cutoff and a handling time above zero.
func (m *lifecycleModel) complete() bool {
	return m.profile != nil && len(m.profile.Cutoffs) > 0 && m.profile.HandlingTimeMinutes > 0
}

func (m *lifecycleModel) header() shared.Header { return shared.Header{Version: m.version, At: m.now} }

// step runs one command with the clock in propZone and compares it with the model. want is the one sentinel the
// command must be refused with (rule order decides which), nil means it must succeed; then expect advances the model
// and returns the single event the command must raise, compared field by field.
func (m *lifecycleModel) step(t *rapid.T, label string, run func(time.Time) ([]shared.Event, error), want error, expect func() shared.Event) {
	m.now = m.now.Add(time.Minute)
	before := m.n.Snapshot()
	events, err := run(m.now.In(propZone))
	if want != nil {
		if !errors.Is(err, want) {
			t.Fatalf("%s in %s: got %v, want %v", label, m.status, err, want)
		}
		if len(events) != 0 || !reflect.DeepEqual(before, m.n.Snapshot()) {
			t.Fatalf("%s: a refused command raised %d events or changed the node", label, len(events))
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

func (m *lifecycleModel) activate(t *rapid.T) {
	var want error
	switch {
	case m.status == StatusRetired:
		want = ErrNodeRetired
	case m.status == StatusActive:
		want = shared.ErrIllegalTransition
	case m.typ == FulfillmentCenter && !m.complete():
		want = ErrIncompleteOperationalProfile
	}
	label := "activate"
	if m.status == StatusSuspended {
		label = "reactivate"
	}
	m.step(t, label, m.n.Activate, want, func() shared.Event {
		m.status, m.activatedAt, m.suspendedAt, m.reason = StatusActive, m.now, time.Time{}, ""
		return NodeActivated{Header: m.header(), NodeID: m.id, ActivatedAt: m.now}
	})
}

// propReasonValid is the documented reason rule written out: non-blank, trimmed, at most MaxReason characters
// (not bytes), no C0 control character and no DEL.
func propReasonValid(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && utf8.RuneCountInString(s) <= MaxReason &&
		!strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

func (m *lifecycleModel) suspend(t *rapid.T) {
	reason := rapid.OneOf(
		rapid.StringMatching(`[A-Za-z][A-Za-z ]{0,40}[A-Za-z]`),
		rapid.SampledFrom([]string{
			"", " ", " lead", "trail ", "tab\there", "nul\x00", "del\x7f", "x",
			strings.Repeat("x", MaxReason), strings.Repeat("é", MaxReason), strings.Repeat("x", MaxReason+1),
		}),
	).Draw(t, "reason")
	var want error
	switch {
	case m.status == StatusRetired:
		want = ErrNodeRetired
	case m.status != StatusActive:
		want = shared.ErrIllegalTransition
	case !propReasonValid(reason):
		want = shared.ErrValidation
	}
	m.step(t, "suspend", func(now time.Time) ([]shared.Event, error) { return m.n.Suspend(reason, now) }, want, func() shared.Event {
		m.status, m.suspendedAt, m.reason = StatusSuspended, m.now, reason
		return NodeSuspended{Header: m.header(), NodeID: m.id, Reason: reason, SuspendedAt: m.now}
	})
}

func (m *lifecycleModel) retire(t *rapid.T) {
	var want error
	switch m.status {
	case StatusRetired:
		want = ErrNodeRetired
	case StatusProposed:
		want = shared.ErrIllegalTransition
	}
	m.step(t, "retire:"+string(m.status), m.n.Retire, want, func() shared.Event {
		m.status, m.retiredAt = StatusRetired, m.now
		return NodeRetired{Header: m.header(), NodeID: m.id, RetiredAt: m.now}
	})
}

// propNormalised is the documented normal form of an accepted declaration: holidays sorted, absent lists and hours
// held as empty ones.
func propNormalised(d ProfileDeclaration) ProfileDeclaration {
	d.Holidays = append([]string{}, d.Holidays...)
	slices.Sort(d.Holidays)
	d.Cutoffs = append([]CutoffSlot{}, d.Cutoffs...)
	if d.OperatingHours == nil {
		d.OperatingHours = OperatingHours{}
	}
	return d
}

func (m *lifecycleModel) declare(t *rapid.T) {
	var faults []propFault
	for _, f := range propFaults {
		if f.applies(m.typ, m.op) {
			faults = append(faults, f)
			if f.want != nil { // refusing faults count twice: each is rare once the type filter applies
				faults = append(faults, f)
			}
		}
	}
	fault := rapid.SampledFrom(faults).Draw(t, "fault")
	revision := m.revision() + rapid.IntRange(-2, 3).Draw(t, "revisionStep")
	d := propDecl(t, m.typ, m.op, max(revision, 0))
	fault.mutate(&d)
	m.declareWith(t, d, fault)
}

// declareWith runs DeclareProfile with d, which breaks at most the rule of fault, and predicts its outcome in the
// order DeclareProfile checks its rules: RETIRED, a stale revision, the fault's own rule (unless it is the late sort
// dwell rule), the completeness of an ACTIVE fulfilment centre, then the late rule.
func (m *lifecycleModel) declareWith(t *rapid.T, d ProfileDeclaration, fault propFault) {
	var want error
	switch {
	case m.status == StatusRetired:
		want = ErrNodeRetired
	case d.Revision <= m.revision():
		want = ErrStaleProfileRevision
	case fault.want != nil && !fault.late:
		want = fault.want
	case m.status == StatusActive && m.typ == FulfillmentCenter && !propComplete(d):
		want = ErrIncompleteOperationalProfile
	case fault.want != nil:
		want = fault.want
	}
	m.step(t, "declare", func(now time.Time) ([]shared.Event, error) { return m.n.DeclareProfile(d, now) }, want, func() shared.Event {
		e := propNormalised(d)
		m.profile = &OperationalProfile{ProfileDeclaration: e, DeclaredAt: m.now}
		return NodeOperationalProfileDeclared{
			Header: m.header(), NodeID: m.id, ProfileRevision: e.Revision, Timezone: e.Timezone,
			OperatingHoursByDay: e.OperatingHours, Holidays: e.Holidays, HandlingTimeMinutes: e.HandlingTimeMinutes,
			Cutoffs: e.Cutoffs, ThroughputCap: e.ThroughputCap, SortDwellMinutes: e.SortDwellMinutes, Inbound: e.Inbound,
			FastAssortmentVolumeDm3: e.FastAssortmentVolumeDm3, DeclaredBy: e.DeclaredBy,
		}
	})
}

// declareShaped declares the next revision, valid for the node, made complete (one cutoff inside Monday's hours and
// a handling time above zero) or incomplete (no cutoff) on purpose; withDwell also breaks the late sort dwell rule,
// so an ACTIVE fulfilment centre sees the completeness rule and the sort dwell rule in both combinations.
func (m *lifecycleModel) declareShaped(t *rapid.T, complete, withDwell bool) {
	d := propDecl(t, m.typ, m.op, m.revision()+1)
	d.OperatingHours = OperatingHours{Monday: {Start: "08:00", End: "18:00"}}
	d.Cutoffs = nil
	if complete {
		d.Cutoffs = []CutoffSlot{{LocalTime: "10:00"}}
		d.HandlingTimeMinutes = max(d.HandlingTimeMinutes, 1)
	}
	fault := propFaults[0]
	if withDwell {
		fault = propFaults[3]
		fault.mutate(&d)
	}
	m.declareWith(t, d, fault)
}

// advance runs the next legal command of the happy path for the current state, through the same checked helpers,
// so the deep states (a fulfilment centre suspended with an incomplete revision) are reached at 100 checks: a
// fulfilment centre first declares a complete profile, an ACTIVE node is suspended, a SUSPENDED fulfilment centre
// sometimes declares an incomplete revision before it is activated again.
func (m *lifecycleModel) advance(t *rapid.T) {
	fc := m.typ == FulfillmentCenter
	switch m.status {
	case StatusProposed:
		if fc && !m.complete() {
			m.declareShaped(t, true, false)
			return
		}
		m.activate(t)
	case StatusActive:
		if fc && rapid.IntRange(0, 2).Draw(t, "activeDeclare") == 0 {
			m.declareShaped(t, rapid.Bool().Draw(t, "activeComplete"), rapid.Bool().Draw(t, "activeDwell"))
			return
		}
		m.step(t, "suspend", func(now time.Time) ([]shared.Event, error) { return m.n.Suspend("strike", now) }, nil, func() shared.Event {
			m.status, m.suspendedAt, m.reason = StatusSuspended, m.now, "strike"
			return NodeSuspended{Header: m.header(), NodeID: m.id, Reason: "strike", SuspendedAt: m.now}
		})
	case StatusSuspended:
		if fc && m.complete() && rapid.Bool().Draw(t, "suspendedIncomplete") {
			m.declareShaped(t, false, false)
			return
		}
		m.activate(t)
	case StatusRetired:
	}
}

// propNodeView is everything the node exposes about its lifecycle, as one comparable value.
type propNodeView struct {
	Status                              Status
	Version                             int64
	Revision                            int
	ActivatedAt, SuspendedAt, RetiredAt time.Time
	Reason                              string
	Profile                             *OperationalProfile
	AcceptsDemand                       bool
}

func propViewOf(n *Node) propNodeView {
	v := propNodeView{
		Status: n.Status(), Version: n.Version(), Revision: n.ProfileRevision(), ActivatedAt: n.ActivatedAt(),
		SuspendedAt: n.SuspendedAt(), RetiredAt: n.RetiredAt(), Reason: n.SuspendReason(), AcceptsDemand: n.AcceptsDemand(),
	}
	if p, ok := n.Profile(); ok {
		v.Profile = &p
	}
	return v
}

func (m *lifecycleModel) view() propNodeView {
	return propNodeView{
		Status: m.status, Version: m.version, Revision: m.revision(), ActivatedAt: m.activatedAt, SuspendedAt: m.suspendedAt,
		RetiredAt: m.retiredAt, Reason: m.reason, Profile: m.profile,
		AcceptsDemand: m.status == StatusActive && m.typ == FulfillmentCenter, // only a fulfilment centre is OUTBOUND
	}
}

// check holds after every action: the node agrees with the model getter by getter, an ACTIVE fulfilment centre is
// complete, and the node restores from its own snapshot unchanged, also when the row comes back in another zone and
// when the caller scribbles on the snapshot it restored from.
func (m *lifecycleModel) check(t *rapid.T) {
	if got, want := propViewOf(m.n), m.view(); !reflect.DeepEqual(got, want) {
		t.Fatalf("node %+v, model %+v", got, want)
	}
	if m.status == StatusActive && m.typ == FulfillmentCenter && !m.complete() {
		t.Fatalf("an ACTIVE fulfilment centre holds an incomplete profile")
	}
	snap := m.n.Snapshot()
	back, err := Restore(snap)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("snapshot does not restore unchanged: %v", err)
	}
	m.checkRezonedRestore(t, snap)
}

func propRezone(at time.Time) time.Time {
	if at.IsZero() {
		return at
	}
	return at.In(propZone)
}

// checkRezonedRestore restores a copy of the row whose lifecycle instants are in another zone (as a driver may hand
// them back) and requires the UTC row back; then scribbles on that copy and requires the restored node unchanged.
func (m *lifecycleModel) checkRezonedRestore(t *rapid.T, want Snapshot) {
	z := m.n.Snapshot()
	z.ActivatedAt, z.SuspendedAt, z.RetiredAt = propRezone(z.ActivatedAt), propRezone(z.SuspendedAt), propRezone(z.RetiredAt)
	back, err := Restore(z)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), want) {
		t.Fatalf("a re-zoned row does not restore to the UTC row: %v", err)
	}
	if z.Location.Lat != nil {
		*z.Location.Lat, *z.Location.Lon = 99, 199
	}
	if z.Vendor != nil {
		z.Vendor.VendorID = "scribbled"
	}
	if z.Profile != nil {
		z.Profile.Revision = -1
		if len(z.Profile.Holidays) > 0 {
			z.Profile.Holidays[0] = "scribbled"
		}
		if len(z.Profile.Cutoffs) > 0 {
			z.Profile.Cutoffs[0].LocalTime = "99:99"
		}
	}
	if !reflect.DeepEqual(back.Snapshot(), want) {
		t.Fatalf("the restored node aliases the snapshot it was restored from")
	}
}

func (m *lifecycleModel) state() string { return string(m.status) }

// runNodeModel registers a node (a fulfilment centre in 8 of 20 runs: it is the type with the profile rules)
// and drives it through 5 to 80 activate / suspend / retire / declare-profile commands, legal and illegal for the
// current state, plus advance steps. An explicit weighted loop instead of t.Repeat: with four uniform commands the
// absorbing RETIRED state ends most runs before a fulfilment centre can be suspended with an incomplete revision.
func runNodeModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		types := append(append(Types(), Types()...), FulfillmentCenter, FulfillmentCenter, FulfillmentCenter, FulfillmentCenter, FulfillmentCenter, FulfillmentCenter)
		in, station := propRegistrationOf(t, rapid.SampledFrom(types).Draw(t, "type"))
		n, events, err := Register(in, propRegion(t), station, propNow.In(propZone))
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		want := NodeRegistered{
			Header: shared.Header{Version: 1, At: propNow}, NodeID: in.ID, NodeType: in.Type, Subtype: in.Subtype,
			Operator: in.Operator, ServingStationNodeID: in.ServingStationNodeID, RegionID: in.RegionID, Timezone: in.Timezone,
			PostalCode: in.Location.PostalCode, CountryCode: in.Location.CountryCode,
		}
		if in.Vendor != nil {
			want.VendorID, want.VendorNodeCode = in.Vendor.VendorID, in.Vendor.VendorNodeCode
		}
		if !reflect.DeepEqual(events, []shared.Event{want}) {
			t.Fatalf("registration raised %+v, want [%+v]", events, want)
		}
		m := newLifecycleModel(n, in, cov)
		cov.hit("type:" + string(in.Type))
		cov.loop(t, 5, 80, []modelAction{
			{"advance", 4, m.advance}, {"activate", 2, m.activate}, {"suspend", 2, m.suspend},
			{"retire", 1, m.retire}, {"declare", 3, m.declare},
		}, m.check, m.state)
	})
}

// TestNodeLifecycleProp drives a node through random activate / suspend / retire / declare-profile commands, legal
// and illegal, and checks every outcome against the transition table and the profile rules: a refused command is
// refused with the sentinel of the first rule it breaks and changes nothing, an accepted one raises exactly the
// event the model predicts (payload, version+1, UTC instant), RETIRED is terminal, and the node always restores from
// its own snapshot (also re-zoned) without aliasing it.
func TestNodeLifecycleProp(t *testing.T) { runNodeModel(t, nil) }

// TestNodeLifecyclePropCoverage is the generator check of TestNodeLifecycleProp at the default 100 checks: every
// command ran, every state was reached and every accepted and refused outcome happened at least once. It pools two
// runs: the rarest outcome (inbound limits on a type without INBOUND, which needs a live node and a fresh revision)
// averages about 15 per run and still missed about 1 run in 500 alone.
func TestNodeLifecyclePropCoverage(t *testing.T) {
	cov := newModelCoverage()
	for range 2 {
		runNodeModel(t, cov)
	}
	t.Logf("outcomes %v", cov.states)
	cov.require(t,
		string(StatusActive), string(StatusSuspended), string(StatusRetired),
		"ok:activate", "ok:reactivate", "ok:suspend", "ok:retire:ACTIVE", "ok:retire:SUSPENDED", "ok:declare",
		"refused:activate:node retired", "refused:activate:illegal transition", "refused:activate:incomplete operational profile",
		"refused:reactivate:incomplete operational profile",
		"refused:suspend:node retired", "refused:suspend:illegal transition", "refused:suspend:validation failed",
		"refused:retire:RETIRED:node retired", "refused:retire:PROPOSED:illegal transition",
		"refused:declare:node retired", "refused:declare:stale profile revision", "refused:declare:validation failed",
		"refused:declare:inbound limits not allowed", "refused:declare:sort dwell not allowed",
		"refused:declare:cutoff outside operating hours", "refused:declare:incomplete operational profile",
	)
}

// snapshotCorruption breaks one invariant of a persisted node row.
type snapshotCorruption struct {
	name    string
	applies func(Snapshot) bool
	mutate  func(*Snapshot)
}

var snapshotCorruptions = []snapshotCorruption{
	{"version-zero", func(Snapshot) bool { return true }, func(s *Snapshot) { s.Version = 0 }},
	{"unknown-status", func(Snapshot) bool { return true }, func(s *Snapshot) { s.Status = "LOST" }},
	{"unknown-type", func(Snapshot) bool { return true }, func(s *Snapshot) { s.Type = "WAREHOUSE" }},
	{"bad-timezone", func(Snapshot) bool { return true }, func(s *Snapshot) { s.Timezone = "Sao Paulo" }},
	{"bad-id", func(Snapshot) bool { return true }, func(s *Snapshot) { s.ID = "has space" }},
	{"lowercase-country", func(Snapshot) bool { return true }, func(s *Snapshot) { s.Location.CountryCode = "br" }},
	{"proposed-with-activation", func(s Snapshot) bool { return s.Status == StatusProposed }, func(s *Snapshot) { s.ActivatedAt = propNow }},
	{"active-without-activation", func(s Snapshot) bool { return s.Status != StatusProposed }, func(s *Snapshot) { s.ActivatedAt = time.Time{} }},
	{"retired-without-retirement", func(s Snapshot) bool { return s.Status == StatusRetired }, func(s *Snapshot) { s.RetiredAt = time.Time{} }},
	{"active-with-retirement", func(s Snapshot) bool { return s.Status != StatusRetired }, func(s *Snapshot) { s.RetiredAt = propNow }},
	{"suspended-without-reason", func(s Snapshot) bool { return s.Status == StatusSuspended }, func(s *Snapshot) { s.SuspendReason = "" }},
	{"active-with-suspension", func(s Snapshot) bool { return s.Status == StatusActive }, func(s *Snapshot) { s.SuspendReason = "left over" }},
	{"fulfilment-centre-active-without-profile", func(s Snapshot) bool { return s.Status == StatusActive && s.Type == FulfillmentCenter },
		func(s *Snapshot) { s.Profile = nil }},
	{"profile-revision-zero", func(s Snapshot) bool { return s.Profile != nil }, func(s *Snapshot) { s.Profile.Revision = 0 }},
}

// TestRestoreRefusesCorruptRowsProp: a snapshot a node produced always restores; the same row with exactly one
// invariant broken never does, and the refusal is ErrInvalidSnapshot (a corrupt row cannot become a live aggregate).
func TestRestoreRefusesCorruptRowsProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in, station := propRegistration(t)
		n, _, err := Register(in, propRegion(t), station, propNow)
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		m := newLifecycleModel(n, in, nil)
		for range rapid.IntRange(0, 12).Draw(t, "commands") {
			rapid.SampledFrom([]func(*rapid.T){m.activate, m.suspend, m.retire, m.declare}).Draw(t, "command")(t)
		}
		snap := n.Snapshot()
		if _, err := Restore(snap); err != nil {
			t.Fatalf("a node's own snapshot is refused: %v", err)
		}
		var options []snapshotCorruption
		for _, c := range snapshotCorruptions {
			if c.applies(snap) {
				options = append(options, c)
			}
		}
		c := rapid.SampledFrom(options).Draw(t, "corruption")
		if snap.Profile != nil {
			p := snap.Profile.clone()
			snap.Profile = &p
		}
		c.mutate(&snap)
		if got, err := Restore(snap); err == nil || !errors.Is(err, shared.ErrInvalidSnapshot) {
			t.Fatalf("%s: restored %+v (error %v)", c.name, got, err)
		}
	})
}
