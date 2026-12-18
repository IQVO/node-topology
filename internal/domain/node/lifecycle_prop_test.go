package node

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/node-topology/internal/domain/shared"
)

// propFault breaks one rule of a profile declaration. applies says whether the rule can be broken for a node of
// that type and operator; want is the sentinel the declaration must then be refused with (nil: no rule is broken,
// the fault only shapes the declaration).
type propFault struct {
	name    string
	applies func(Type, Operator) bool
	mutate  func(*ProfileDeclaration)
	want    error
}

func propAlways(Type, Operator) bool { return true }

var propFaults = []propFault{
	{"none", propAlways, func(*ProfileDeclaration) {}, nil},
	{"inbound-without-capability", func(t Type, _ Operator) bool { return !t.Capabilities().Inbound },
		func(d *ProfileDeclaration) { v := 5; d.Inbound = &InboundLimits{MaxCartonWeightG: &v} }, ErrInboundLimitsNotAllowed},
	{"fast-assortment-outside-fc", func(t Type, _ Operator) bool { return t != FulfillmentCenter },
		func(d *ProfileDeclaration) { v := 5; d.FastAssortmentVolumeDm3 = &v }, shared.ErrValidation},
	{"sort-dwell-outside-sort-types", func(t Type, _ Operator) bool { return t != SortationCenter && t != AirHub },
		func(d *ProfileDeclaration) { v := 5; d.SortDwellMinutes = &v }, ErrSortDwellNotAllowed},
	{"vendor-declares-network-node", func(_ Type, o Operator) bool { return o == OperatorNetwork },
		func(d *ProfileDeclaration) { d.DeclaredBy = DeclaredByVendor }, shared.ErrValidation},
	{"timezone-shape", propAlways, func(d *ProfileDeclaration) { d.Timezone = "not a zone" }, shared.ErrValidation},
	{"cutoff-outside-hours", propAlways, func(d *ProfileDeclaration) {
		d.OperatingHours = OperatingHours{Monday: {Start: "08:00", End: "12:00"}}
		d.Cutoffs = []CutoffSlot{{LocalTime: "13:00", Days: []Weekday{Monday}}}
	}, ErrCutoffOutsideOperatingHours},
	{"no-cutoff", propAlways, func(d *ProfileDeclaration) { d.Cutoffs = nil }, nil},
	{"zero-handling", propAlways, func(d *ProfileDeclaration) { d.HandlingTimeMinutes = 0 }, nil},
}

// lifecycleModel is the oracle of one Node: the status, profile revision and completeness the transition table and
// the profile rules say it must hold, advanced by the same rules the aggregate documents.
type lifecycleModel struct {
	n        *Node
	typ      Type
	op       Operator
	status   Status
	revision int
	complete bool
	version  int64
	now      time.Time
}

func propIsAny(err error, want []error) bool {
	return err != nil && slices.ContainsFunc(want, func(w error) bool { return errors.Is(err, w) })
}

// step runs one command and compares it with the model: want lists the sentinels the command breaks (any one of them
// is an acceptable refusal); empty means it must succeed with exactly one event of the given name, version+1.
func (m *lifecycleModel) step(t *rapid.T, event string, run func(time.Time) ([]shared.Event, error), want []error, accept func()) {
	m.now = m.now.Add(time.Minute)
	before := m.n.Snapshot()
	events, err := run(m.now)
	if len(want) > 0 {
		if !propIsAny(err, want) {
			t.Fatalf("%s: got %v, want one of %v", event, err, want)
		}
		if len(events) != 0 || !reflect.DeepEqual(before, m.n.Snapshot()) {
			t.Fatalf("%s: a refused command raised %d events or changed the node", event, len(events))
		}
		return
	}
	if err != nil {
		t.Fatalf("%s: %v", event, err)
	}
	m.version++
	if len(events) != 1 || events[0].EventName() != event || events[0].AggregateVersion() != m.version || m.n.Version() != m.version ||
		!events[0].OccurredAt().Equal(m.now) {
		t.Fatalf("%s: events %+v, node version %d, model %d", event, events, m.n.Version(), m.version)
	}
	accept()
}

func (m *lifecycleModel) activate(t *rapid.T) {
	var want []error
	switch {
	case m.status == StatusRetired:
		want = append(want, ErrNodeRetired)
	case m.status == StatusActive:
		want = append(want, shared.ErrIllegalTransition)
	case m.typ == FulfillmentCenter && !m.complete:
		want = append(want, ErrIncompleteOperationalProfile)
	}
	m.step(t, "NodeActivated", m.n.Activate, want, func() {
		m.status = StatusActive
		if !m.n.ActivatedAt().Equal(m.now) || m.n.SuspendReason() != "" || !m.n.SuspendedAt().IsZero() {
			t.Fatalf("activation left activatedAt %v, suspension %q", m.n.ActivatedAt(), m.n.SuspendReason())
		}
	})
}

func (m *lifecycleModel) suspend(t *rapid.T) {
	reason := rapid.OneOf(
		rapid.StringMatching(`[A-Za-z][A-Za-z ]{0,40}[A-Za-z]`),
		rapid.SampledFrom([]string{"", " ", " lead", "trail ", "tab\there", "nul\x00", strings.Repeat("x", MaxReason+1)}),
	).Draw(t, "reason")
	var want []error
	switch {
	case m.status == StatusRetired:
		want = append(want, ErrNodeRetired)
	case m.status != StatusActive:
		want = append(want, shared.ErrIllegalTransition)
	}
	if !shared.ValidTextN(reason, MaxReason) {
		want = append(want, shared.ErrValidation)
	}
	m.step(t, "NodeSuspended", func(now time.Time) ([]shared.Event, error) { return m.n.Suspend(reason, now) }, want, func() {
		m.status = StatusSuspended
		if m.n.SuspendReason() != reason || !m.n.SuspendedAt().Equal(m.now) {
			t.Fatalf("suspension recorded %q at %v", m.n.SuspendReason(), m.n.SuspendedAt())
		}
	})
}

func (m *lifecycleModel) retire(t *rapid.T) {
	var want []error
	switch m.status {
	case StatusRetired:
		want = append(want, ErrNodeRetired)
	case StatusProposed:
		want = append(want, shared.ErrIllegalTransition)
	}
	m.step(t, "NodeRetired", m.n.Retire, want, func() {
		m.status = StatusRetired
		if !m.n.RetiredAt().Equal(m.now) {
			t.Fatalf("retiredAt %v, want %v", m.n.RetiredAt(), m.now)
		}
	})
}

func (m *lifecycleModel) declare(t *rapid.T) {
	var faults []propFault
	for _, f := range propFaults {
		if f.applies(m.typ, m.op) {
			faults = append(faults, f)
		}
	}
	fault := rapid.SampledFrom(faults).Draw(t, "fault")
	revision := m.revision + rapid.IntRange(-2, 3).Draw(t, "revisionStep")
	d := propDecl(t, m.typ, m.op, max(revision, 0))
	fault.mutate(&d)

	var want []error
	if m.status == StatusRetired {
		want = append(want, ErrNodeRetired)
	}
	if d.Revision <= m.revision {
		want = append(want, ErrStaleProfileRevision)
	}
	if fault.want != nil {
		want = append(want, fault.want)
	}
	if m.status == StatusActive && m.typ == FulfillmentCenter && !propComplete(d) {
		want = append(want, ErrIncompleteOperationalProfile)
	}
	m.step(t, "NodeOperationalProfileDeclared", func(now time.Time) ([]shared.Event, error) { return m.n.DeclareProfile(d, now) }, want, func() {
		m.revision, m.complete = d.Revision, propComplete(d)
		p, ok := m.n.Profile()
		if !ok || p.Revision != d.Revision || !p.DeclaredAt.Equal(m.now) || p.Complete() != m.complete {
			t.Fatalf("declared revision %d, node holds %+v (ok=%v)", d.Revision, p, ok)
		}
	})
}

// check holds after every action: the node agrees with the model, restores from its own snapshot unchanged, and the
// two documented cross-field invariants hold.
func (m *lifecycleModel) check(t *rapid.T) {
	if m.n.Status() != m.status || m.n.Version() != m.version || m.n.ProfileRevision() != m.revision {
		t.Fatalf("node %s v%d rev %d, model %s v%d rev %d", m.n.Status(), m.n.Version(), m.n.ProfileRevision(), m.status, m.version, m.revision)
	}
	snap := m.n.Snapshot()
	back, err := Restore(snap)
	if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("snapshot does not restore unchanged: %v", err)
	}
	if got, want := m.n.AcceptsDemand(), m.status == StatusActive && m.typ.Capabilities().Outbound; got != want {
		t.Fatalf("AcceptsDemand = %v in %s for %s", got, m.status, m.typ)
	}
	if m.status == StatusActive && m.typ == FulfillmentCenter && !m.complete {
		t.Fatalf("an ACTIVE fulfilment centre holds an incomplete profile")
	}
	if m.n.Capabilities() != m.typ.Capabilities() {
		t.Fatalf("capabilities drifted from the type")
	}
}

// TestNodeLifecycleProp drives a node through random activate / suspend / retire / declare-profile commands, valid
// and invalid, and checks every outcome against the transition table and the profile rules: refused commands change
// nothing and raise nothing, accepted ones raise exactly one event at version+1, RETIRED is terminal, and the node
// always restores from its own snapshot.
func TestNodeLifecycleProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in, station := propRegistration(t)
		n, events, err := Register(in, propRegion(t), station, propNow)
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		if len(events) != 1 || events[0].EventName() != "NodeRegistered" || events[0].AggregateVersion() != 1 || n.Status() != StatusProposed {
			t.Fatalf("registration: %+v in %s", events, n.Status())
		}
		m := &lifecycleModel{n: n, typ: in.Type, op: in.Operator, status: StatusProposed, version: 1, now: propNow}
		t.Repeat(map[string]func(*rapid.T){
			"activate": m.activate, "suspend": m.suspend, "retire": m.retire, "declare": m.declare, "": m.check,
		})
	})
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
		m := &lifecycleModel{n: n, typ: in.Type, op: in.Operator, status: StatusProposed, version: 1, now: propNow}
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
