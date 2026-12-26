package disruption

import (
	"time"

	"github.com/claudioed/node-topology/internal/domain/shared"
)

// Facts is what a declaration and a revision announce: the whole current
// forecast. The note is deliberately not part of it (REST only).
type Facts struct {
	shared.Header
	DisruptionID ID
	Revision     int
	Kind         Kind
	Forecast     Forecast
}

// Entity returns "disruption".
func (Facts) Entity() string { return "disruption" }

// SubjectID returns the disruptionId.
func (f Facts) SubjectID() string { return string(f.DisruptionID) }

func (d *Disruption) facts(at time.Time) Facts {
	s := d.Snapshot()
	return Facts{
		Header:       shared.Header{Version: s.Version, At: at},
		DisruptionID: s.ID, Revision: s.Revision, Kind: s.Kind, Forecast: s.Forecast,
	}
}

// DisruptionDeclared is raised by Declare.
type DisruptionDeclared struct{ Facts }

// EventName returns "DisruptionDeclared".
func (DisruptionDeclared) EventName() string { return "DisruptionDeclared" }

// DisruptionRevised is raised by Revise.
type DisruptionRevised struct{ Facts }

// EventName returns "DisruptionRevised".
func (DisruptionRevised) EventName() string { return "DisruptionRevised" }

// DisruptionEnded is raised by End.
type DisruptionEnded struct {
	shared.Header
	DisruptionID ID
	Revision     int
	EndedAt      time.Time
}

// EventName returns "DisruptionEnded".
func (DisruptionEnded) EventName() string { return "DisruptionEnded" }

// Entity returns "disruption".
func (DisruptionEnded) Entity() string { return "disruption" }

// SubjectID returns the disruptionId.
func (e DisruptionEnded) SubjectID() string { return string(e.DisruptionID) }

var (
	_ shared.Event = DisruptionDeclared{}
	_ shared.Event = DisruptionRevised{}
	_ shared.Event = DisruptionEnded{}
)
