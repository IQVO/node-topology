package disruption

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/node-topology/internal/domain/lane"
	"github.com/claudioed/node-topology/internal/domain/node"
	"github.com/claudioed/node-topology/internal/domain/region"
	"github.com/claudioed/node-topology/internal/domain/shared"
)

var (
	now   = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	start = now.Add(24 * time.Hour)
	end   = start.Add(48 * time.Hour)
)

func forecast() Forecast {
	return Forecast{
		Scope:    Scope{NodeIDs: []node.ID{"node-b", "node-a"}, LaneIDs: []lane.ID{"lane-1"}, RegionIDs: []region.ID{"region-1"}},
		StartsAt: start, EndsAt: end, ExpectedDelayMinutes: 1440,
	}
}

func input() NewDisruption {
	return NewDisruption{ID: "disruption-1", Kind: KindStrike, Forecast: forecast(), Note: "port strike"}
}

func declared(t *testing.T) *Disruption {
	t.Helper()
	d, _, err := Declare(input(), now)
	if err != nil {
		t.Fatalf("declare: %v", err)
	}
	return d
}

func TestDeclare(t *testing.T) {
	d, events, err := Declare(input(), now)
	if err != nil {
		t.Fatalf("declare: %v", err)
	}
	s := d.Snapshot()
	if s.State != StateDeclared || s.Revision != 1 || s.Version != 1 || !s.DeclaredAt.Equal(now) || !s.EndedAt.IsZero() || d.ID() != "disruption-1" || d.Version() != 1 {
		t.Fatalf("snapshot = %+v", s)
	}
	if want := []node.ID{"node-a", "node-b"}; !slices.Equal(s.Forecast.Scope.NodeIDs, want) {
		t.Fatalf("nodeIds = %v, want sorted %v", s.Forecast.Scope.NodeIDs, want)
	}
	if len(events) != 1 {
		t.Fatalf("events = %v", events)
	}
	checkDeclaredEvent(t, events[0], s.Forecast)
}

func checkDeclaredEvent(t *testing.T, event shared.Event, f Forecast) {
	t.Helper()
	ev, ok := event.(DisruptionDeclared)
	if !ok || ev.EventName() != "DisruptionDeclared" || ev.Entity() != "disruption" || ev.SubjectID() != "disruption-1" {
		t.Fatalf("event = %#v", event)
	}
	want := Facts{Header: shared.Header{Version: 1, At: now}, DisruptionID: "disruption-1", Revision: 1, Kind: KindStrike, Forecast: f}
	if !reflect.DeepEqual(ev.Facts, want) {
		t.Fatalf("facts = %+v, want %+v", ev.Facts, want)
	}
}

// Every accepted boundary is accepted and the value just past it refused.
func TestDeclareBounds(t *testing.T) {
	ids := func(n int) []node.ID {
		out := make([]node.ID, n)
		for i := range out {
			out[i] = node.ID(fmt.Sprintf("node-%d", i))
		}
		return out
	}
	cases := []struct {
		name string
		edit func(*NewDisruption)
		ok   bool
	}{
		{"kind weather", func(n *NewDisruption) { n.Kind = KindWeather }, true},
		{"kind closure", func(n *NewDisruption) { n.Kind = KindClosure }, true},
		{"kind other", func(n *NewDisruption) { n.Kind = KindOther }, true},
		{"kind unknown", func(n *NewDisruption) { n.Kind = "FLOOD" }, false},
		{"bad id", func(n *NewDisruption) { n.ID = "" }, false},
		{"no note", func(n *NewDisruption) { n.Note = "" }, true},
		{"longest note", func(n *NewDisruption) { n.Note = strings.Repeat("a", MaxNote) }, true},
		{"note too long", func(n *NewDisruption) { n.Note = strings.Repeat("a", MaxNote+1) }, false},
		{"multiline note", func(n *NewDisruption) { n.Note = "a\nb" }, false},
		{"empty scope", func(n *NewDisruption) { n.Forecast.Scope = Scope{} }, false},
		{"one lane", func(n *NewDisruption) { n.Forecast.Scope = Scope{LaneIDs: []lane.ID{"lane-1"}} }, true},
		{"200 ids", func(n *NewDisruption) { n.Forecast.Scope = Scope{NodeIDs: ids(MaxScopeEntries)} }, true},
		{"201 ids across lists", func(n *NewDisruption) {
			n.Forecast.Scope = Scope{NodeIDs: ids(MaxScopeEntries), RegionIDs: []region.ID{"region-1"}}
		}, false},
		{"duplicate node", func(n *NewDisruption) { n.Forecast.Scope.NodeIDs = []node.ID{"a", "a"} }, false},
		{"duplicate lane", func(n *NewDisruption) { n.Forecast.Scope.LaneIDs = []lane.ID{"a", "a"} }, false},
		{"bad region id", func(n *NewDisruption) { n.Forecast.Scope.RegionIDs = []region.ID{" "} }, false},
		{"no start", func(n *NewDisruption) { n.Forecast.StartsAt = time.Time{} }, false},
		{"no end", func(n *NewDisruption) { n.Forecast.EndsAt = time.Time{} }, false},
		{"first year", func(n *NewDisruption) { n.Forecast.StartsAt = time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC) }, true},
		{"before 1970", func(n *NewDisruption) { n.Forecast.StartsAt = time.Date(1969, 12, 31, 0, 0, 0, 0, time.UTC) }, false},
		{"last year", func(n *NewDisruption) { n.Forecast.EndsAt = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC) }, true},
		{"year 10000", func(n *NewDisruption) { n.Forecast.EndsAt = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) }, false},
		{"empty span", func(n *NewDisruption) { n.Forecast.EndsAt = start }, false},
		{"span under a microsecond", func(n *NewDisruption) { n.Forecast.EndsAt = start.Add(time.Nanosecond) }, false},
		{"one microsecond", func(n *NewDisruption) { n.Forecast.EndsAt = start.Add(time.Microsecond) }, true},
		{"span in the past", func(n *NewDisruption) {
			n.Forecast.StartsAt, n.Forecast.EndsAt = now.Add(-2*time.Hour), now.Add(-time.Hour)
		}, true},
		{"delay 0", func(n *NewDisruption) { n.Forecast.ExpectedDelayMinutes = 0 }, false},
		{"delay 1", func(n *NewDisruption) { n.Forecast.ExpectedDelayMinutes = 1 }, true},
		{"delay 20160", func(n *NewDisruption) { n.Forecast.ExpectedDelayMinutes = MaxDelayMinutes }, true},
		{"delay 20161", func(n *NewDisruption) { n.Forecast.ExpectedDelayMinutes = MaxDelayMinutes + 1 }, false},
	}
	for _, c := range cases {
		in := input()
		c.edit(&in)
		checkDeclare(t, c.name, in, c.ok)
	}
}

func checkDeclare(t *testing.T, name string, in NewDisruption, ok bool) {
	t.Helper()
	d, events, err := Declare(in, now)
	if !ok {
		wantRefused(t, name, d, events, err)
		return
	}
	if err != nil || d == nil || len(events) != 1 {
		t.Errorf("%s: %v, want accepted", name, err)
	}
}

func wantRefused(t *testing.T, name string, d *Disruption, events []shared.Event, err error) {
	t.Helper()
	if !errors.Is(err, shared.ErrValidation) || d != nil || events != nil {
		t.Errorf("%s: %v, want a validation error", name, err)
	}
}

func TestRevise(t *testing.T) {
	d := declared(t)
	next := forecast()
	next.Scope, next.ExpectedDelayMinutes = Scope{LaneIDs: []lane.ID{"lane-2"}}, 60
	at := now.Add(time.Hour)
	events, err := d.Revise(4, next, at)
	if err != nil {
		t.Fatalf("revise: %v", err)
	}
	s := d.Snapshot()
	if s.Revision != 4 || s.Version != 2 || s.Kind != KindStrike || s.Note != "port strike" || s.Forecast.ExpectedDelayMinutes != 60 || len(s.Forecast.Scope.NodeIDs) != 0 {
		t.Fatalf("snapshot = %+v", s)
	}
	ev, ok := events[0].(DisruptionRevised)
	if !ok || ev.EventName() != "DisruptionRevised" || ev.Revision != 4 || ev.AggregateVersion() != 2 || !ev.OccurredAt().Equal(at) {
		t.Fatalf("event = %#v", events[0])
	}
}

func TestReviseRefusals(t *testing.T) {
	bad := forecast()
	bad.ExpectedDelayMinutes = 0
	cases := []struct {
		name     string
		revision int
		f        Forecast
		want     error
	}{
		{"same revision", 1, forecast(), ErrStaleDisruptionRevision},
		{"older revision", 0, forecast(), ErrStaleDisruptionRevision},
		{"the last revision is kept for the ending", MaxRevision, forecast(), shared.ErrValidation},
		{"invalid forecast", 2, bad, shared.ErrValidation},
	}
	for _, c := range cases {
		d := declared(t)
		events, err := d.Revise(c.revision, c.f, now)
		if !errors.Is(err, c.want) || events != nil {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
		if d.Snapshot().Revision != 1 || d.Version() != 1 {
			t.Errorf("%s: a refusal changed the disruption", c.name)
		}
	}
	d := declared(t)
	if _, err := d.Revise(MaxRevision-1, forecast(), now); err != nil {
		t.Fatalf("the highest client revision: %v", err)
	}
	if _, err := d.End(now); err != nil || d.Snapshot().Revision != MaxRevision {
		t.Fatalf("ending after it: %v", err)
	}
}

func TestEndIsTerminal(t *testing.T) {
	d := declared(t)
	at := now.Add(time.Hour + time.Nanosecond)
	events, err := d.End(at)
	if err != nil {
		t.Fatalf("end: %v", err)
	}
	want := DisruptionEnded{
		Header: shared.Header{Version: 2, At: now.Add(time.Hour)}, DisruptionID: "disruption-1", Revision: 2, EndedAt: now.Add(time.Hour),
	}
	if len(events) != 1 || events[0] != shared.Event(want) || want.Entity() != "disruption" || want.SubjectID() != "disruption-1" || want.EventName() != "DisruptionEnded" {
		t.Fatalf("events = %#v", events)
	}
	if s := d.Snapshot(); s.State != StateEnded || !s.EndedAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("snapshot = %+v", s)
	}
	if _, err := d.End(at); !errors.Is(err, ErrDisruptionEnded) {
		t.Fatalf("second ending: %v", err)
	}
	// Ended wins over every other refusal of a revision.
	if _, err := d.Revise(1, Forecast{}, at); !errors.Is(err, ErrDisruptionEnded) {
		t.Fatalf("revising an ended disruption: %v", err)
	}
}

func TestEndNeedsAnInstant(t *testing.T) {
	d := declared(t)
	if _, err := d.End(time.Time{}); !errors.Is(err, shared.ErrValidation) || d.Snapshot().State != StateDeclared {
		t.Fatalf("end without an instant: %v", err)
	}
}

func TestRestore(t *testing.T) {
	good := declared(t).Snapshot()
	got, err := Restore(good)
	if err != nil || !reflect.DeepEqual(got.Snapshot(), good) {
		t.Fatalf("restore = %v, %v", got, err)
	}
	for name, edit := range map[string]func(*Snapshot){
		"state":             func(s *Snapshot) { s.State = "OPEN" },
		"ended without at":  func(s *Snapshot) { s.State = StateEnded },
		"declared with end": func(s *Snapshot) { s.EndedAt = now },
		"revision 0":        func(s *Snapshot) { s.Revision = 0 },
		"version 0":         func(s *Snapshot) { s.Version = 0 },
		"no declaredAt":     func(s *Snapshot) { s.DeclaredAt = time.Time{} },
		"forecast":          func(s *Snapshot) { s.Forecast.ExpectedDelayMinutes = 0 },
		"kind":              func(s *Snapshot) { s.Kind = "" },
	} {
		s := good
		edit(&s)
		if _, err := Restore(s); !errors.Is(err, shared.ErrInvalidSnapshot) {
			t.Errorf("%s: %v, want an invalid snapshot", name, err)
		}
	}
	edge := good
	edge.Revision, edge.State, edge.EndedAt = MaxRevision, StateEnded, now
	if _, err := Restore(edge); err != nil {
		t.Errorf("the highest revision: %v", err)
	}
}

// A snapshot never aliases the aggregate, and neither does the input.
func TestSnapshotAndInputAreCopies(t *testing.T) {
	in := input()
	d, _, err := Declare(in, now)
	if err != nil {
		t.Fatal(err)
	}
	in.Forecast.Scope.LaneIDs[0] = "changed"
	s := d.Snapshot()
	s.Forecast.Scope.NodeIDs[0], s.Forecast.Scope.RegionIDs[0] = "changed", "changed"
	got := d.Snapshot().Forecast.Scope
	if got.LaneIDs[0] != "lane-1" || got.NodeIDs[0] != "node-a" || got.RegionIDs[0] != "region-1" {
		t.Fatalf("scope was aliased: %+v", got)
	}
}

// disruptionModel is the reference model of the property test below.
type disruptionModel struct {
	d        *Disruption
	accepted int64
}

func (m *disruptionModel) revise(rt *rapid.T) {
	before := m.d.Snapshot()
	next := rapid.IntRange(-1, 50).Draw(rt, "revision")
	_, err := m.d.Revise(next, forecast(), now)
	if (err == nil) != (before.State == StateDeclared && next > before.Revision) {
		rt.Fatalf("revise %d from %+v: %v", next, before, err)
	}
	if err == nil {
		m.accepted++
	}
}

func (m *disruptionModel) end(rt *rapid.T) {
	before := m.d.Snapshot()
	_, err := m.d.End(now)
	if (err == nil) != (before.State == StateDeclared) {
		rt.Fatalf("end from %+v: %v", before, err)
	}
	if err != nil {
		return
	}
	m.accepted++
	if m.d.Snapshot().Revision != before.Revision+1 {
		rt.Fatalf("ending took revision %d after %d", m.d.Snapshot().Revision, before.Revision)
	}
}

func (m *disruptionModel) check(rt *rapid.T) {
	if m.d.Version() != m.accepted {
		rt.Fatalf("version %d after %d accepted commands", m.d.Version(), m.accepted)
	}
	if _, err := Restore(m.d.Snapshot()); err != nil {
		rt.Fatal(err)
	}
}

// TestRevisionsAndVersionsProp: whatever the sequence of commands, the revision
// strictly increases on every accepted command, the version counts them, ENDED
// is terminal and the state always restores.
func TestRevisionsAndVersionsProp(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		d, _, err := Declare(input(), now)
		if err != nil {
			rt.Fatal(err)
		}
		m := &disruptionModel{d: d, accepted: 1}
		rt.Repeat(map[string]func(*rapid.T){"revise": m.revise, "end": m.end, "": m.check})
	})
}
