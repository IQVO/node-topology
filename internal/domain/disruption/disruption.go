// Package disruption is the Disruption aggregate: a declared fact that part of
// the network is expected to run late for a span of time (ADR 0024).
//
// State: DECLARED (initial) -> ENDED (terminal). A revision replaces the
// scope, the span and the expected delay; the kind and the note never change.
// A span that elapses raises no event and changes no state: consumers honour
// startsAt and endsAt themselves. A disruption changes no node or lane.
//
// The aggregate cannot see the other aggregates, so ErrUnknownScopeNode and
// ErrUnknownScopeLane are declared here and raised by the use case that looks
// the scope up (region.ErrUnknownRegion is reused for a region).
package disruption

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/claudioed/node-topology/internal/domain/lane"
	"github.com/claudioed/node-topology/internal/domain/node"
	"github.com/claudioed/node-topology/internal/domain/region"
	"github.com/claudioed/node-topology/internal/domain/shared"
)

var (
	// ErrUnknownScopeNode: the scope names a node that does not exist (422).
	ErrUnknownScopeNode = errors.New("unknown scope node")
	// ErrUnknownScopeLane: the scope names a lane that does not exist (422).
	ErrUnknownScopeLane = errors.New("unknown scope lane")
	// ErrDisruptionEnded: an ENDED disruption is never revised or ended
	// again (409).
	ErrDisruptionEnded = errors.New("disruption ended")
	// ErrStaleDisruptionRevision: a revision number must strictly increase
	// (409).
	ErrStaleDisruptionRevision = errors.New("stale disruption revision")
)

const (
	// MaxScopeEntries bounds the nodes, lanes and regions of one scope, in
	// total.
	MaxScopeEntries = 200
	// MaxDelayMinutes is the longest expected delay: 14 days.
	MaxDelayMinutes = 20160
	// MaxNote is the longest note, in characters.
	MaxNote = 500
	// MaxRevision is the highest revision number. A client revision stops one
	// below it, so ending always has a next number.
	MaxRevision = shared.MaxInt32
)

// ID identifies a disruption (disruptionId).
type ID string

// Kind is why the network is expected to run late.
type Kind string

// The kinds of disruption.
const (
	KindWeather Kind = "WEATHER"
	KindStrike  Kind = "STRIKE"
	KindClosure Kind = "CLOSURE"
	KindOther   Kind = "OTHER"
)

// State is the lifecycle of a disruption.
type State string

// The states of a disruption.
const (
	StateDeclared State = "DECLARED"
	StateEnded    State = "ENDED"
)

// Scope is what a disruption touches. It names at least one element.
type Scope struct {
	NodeIDs   []node.ID
	LaneIDs   []lane.ID
	RegionIDs []region.ID
}

// Forecast is what a revision replaces: the scope, the span [StartsAt, EndsAt]
// and the delay expected inside it.
type Forecast struct {
	Scope                Scope
	StartsAt             time.Time
	EndsAt               time.Time
	ExpectedDelayMinutes int
}

// Snapshot is the persisted form of a disruption. Restore validates it.
type Snapshot struct {
	ID         ID
	Kind       Kind
	Forecast   Forecast
	Note       string
	State      State
	Revision   int
	DeclaredAt time.Time
	// EndedAt is zero until the disruption is ENDED.
	EndedAt time.Time
	Version int64
}

// Disruption is the aggregate root.
type Disruption struct {
	s Snapshot
}

// NewDisruption is the input of Declare.
type NewDisruption struct {
	ID       ID
	Kind     Kind
	Forecast Forecast
	Note     string
}

// Declare creates a DECLARED disruption at revision 1 and raises
// DisruptionDeclared.
func Declare(in NewDisruption, now time.Time) (*Disruption, []shared.Event, error) {
	d, err := build(Snapshot{
		ID: in.ID, Kind: in.Kind, Forecast: in.Forecast, Note: in.Note,
		State: StateDeclared, Revision: 1, DeclaredAt: now, Version: 1,
	})
	if err != nil {
		return nil, nil, shared.Invalid("%v", err)
	}
	return d, []shared.Event{DisruptionDeclared{d.facts(d.s.DeclaredAt)}}, nil
}

// Revise replaces the forecast under a revision number higher than the current
// one and raises DisruptionRevised.
func (d *Disruption) Revise(revision int, f Forecast, now time.Time) ([]shared.Event, error) {
	if d.s.State == StateEnded {
		return nil, ErrDisruptionEnded
	}
	if revision <= d.s.Revision {
		return nil, fmt.Errorf("%w: revision %d, current %d", ErrStaleDisruptionRevision, revision, d.s.Revision)
	}
	if revision >= MaxRevision {
		return nil, shared.Invalid("revision must be below %d", MaxRevision)
	}
	forecast, err := checkForecast(f)
	if err != nil {
		return nil, shared.Invalid("%v", err)
	}
	d.s.Forecast, d.s.Revision = forecast, revision
	d.s.Version++
	return []shared.Event{DisruptionRevised{d.facts(instant(now))}}, nil
}

// End ends the disruption for good, under the next revision, and raises
// DisruptionEnded.
func (d *Disruption) End(now time.Time) ([]shared.Event, error) {
	if d.s.State == StateEnded {
		return nil, ErrDisruptionEnded
	}
	at := instant(now)
	if at.IsZero() {
		return nil, shared.Invalid("endedAt is required")
	}
	d.s.State, d.s.EndedAt = StateEnded, at
	d.s.Revision++
	d.s.Version++
	return []shared.Event{DisruptionEnded{
		Header:       shared.Header{Version: d.s.Version, At: at},
		DisruptionID: d.s.ID, Revision: d.s.Revision, EndedAt: at,
	}}, nil
}

// Restore rebuilds a persisted disruption, validating every invariant.
func Restore(s Snapshot) (*Disruption, error) {
	d, err := build(s)
	if err != nil {
		return nil, shared.Corrupt("disruption %q: %v", s.ID, err)
	}
	return d, nil
}

func build(s Snapshot) (*Disruption, error) {
	forecast, err := checkForecast(s.Forecast)
	if err != nil {
		return nil, err
	}
	if err := checkIdentity(s); err != nil {
		return nil, err
	}
	if err := checkLifecycle(s); err != nil {
		return nil, err
	}
	s.Forecast = forecast
	s.DeclaredAt, s.EndedAt = instant(s.DeclaredAt), instant(s.EndedAt)
	return &Disruption{s: s}, nil
}

func checkIdentity(s Snapshot) error {
	if !shared.ValidID(string(s.ID)) {
		return errors.New("disruptionId is not a valid id")
	}
	switch s.Kind {
	case KindWeather, KindStrike, KindClosure, KindOther:
	default:
		return errors.New("kind must be WEATHER, STRIKE, CLOSURE or OTHER")
	}
	if s.Note != "" && !shared.ValidTextN(s.Note, MaxNote) {
		return errors.New("note must be trimmed, without control characters and at most 500 characters")
	}
	return nil
}

func checkLifecycle(s Snapshot) error {
	if s.State != StateDeclared && s.State != StateEnded {
		return errors.New("state must be DECLARED or ENDED")
	}
	if (s.State == StateEnded) == s.EndedAt.IsZero() {
		return errors.New("endedAt is set exactly when the state is ENDED")
	}
	if s.Revision < 1 || s.Revision > MaxRevision || s.Version < 1 || s.DeclaredAt.IsZero() {
		return errors.New("revision, version and declaredAt are required")
	}
	return nil
}

// checkForecast validates f and returns its canonical copy: instants in UTC at
// microsecond precision (what the database keeps) and the ids of each list
// sorted, never nil.
func checkForecast(f Forecast) (Forecast, error) {
	scope, err := checkScope(f.Scope)
	if err != nil {
		return Forecast{}, err
	}
	out := Forecast{
		Scope: scope, StartsAt: instant(f.StartsAt), EndsAt: instant(f.EndsAt),
		ExpectedDelayMinutes: f.ExpectedDelayMinutes,
	}
	if !inRange(out.StartsAt) || !inRange(out.EndsAt) {
		return Forecast{}, errors.New("startsAt and endsAt are required, between the years 1970 and 9999")
	}
	if !out.StartsAt.Before(out.EndsAt) {
		return Forecast{}, errors.New("startsAt must be before endsAt")
	}
	if out.ExpectedDelayMinutes < 1 || out.ExpectedDelayMinutes > MaxDelayMinutes {
		return Forecast{}, errors.New("expectedDelayMinutes must be between 1 and 20160")
	}
	return out, nil
}

func checkScope(s Scope) (Scope, error) {
	total := len(s.NodeIDs) + len(s.LaneIDs) + len(s.RegionIDs)
	if total < 1 || total > MaxScopeEntries {
		return Scope{}, errors.New("scope must name between 1 and 200 nodes, lanes and regions")
	}
	nodes, nodesOK := canonical(s.NodeIDs)
	lanes, lanesOK := canonical(s.LaneIDs)
	regions, regionsOK := canonical(s.RegionIDs)
	if !nodesOK || !lanesOK || !regionsOK {
		return Scope{}, errors.New("scope ids must be valid ids, each named once")
	}
	return Scope{NodeIDs: nodes, LaneIDs: lanes, RegionIDs: regions}, nil
}

// canonical returns a sorted copy of ids, never nil, and whether every id is
// valid and named once.
func canonical[T ~string](ids []T) ([]T, bool) {
	out := append([]T{}, ids...)
	slices.Sort(out)
	for i, id := range out {
		if !shared.ValidID(string(id)) || (i > 0 && out[i-1] == id) {
			return nil, false
		}
	}
	return out, true
}

func instant(t time.Time) time.Time { return shared.UTC(t).Truncate(time.Microsecond) }

func inRange(t time.Time) bool { return t.Year() >= 1970 && t.Year() <= 9999 }

// ID returns the disruption id.
func (d *Disruption) ID() ID { return d.s.ID }

// Version returns the aggregate version (one per saved change).
func (d *Disruption) Version() int64 { return d.s.Version }

// Snapshot returns a copy of the persisted form.
func (d *Disruption) Snapshot() Snapshot {
	s := d.s
	s.Forecast.Scope = Scope{
		NodeIDs:   append([]node.ID{}, s.Forecast.Scope.NodeIDs...),
		LaneIDs:   append([]lane.ID{}, s.Forecast.Scope.LaneIDs...),
		RegionIDs: append([]region.ID{}, s.Forecast.Scope.RegionIDs...),
	}
	return s
}
