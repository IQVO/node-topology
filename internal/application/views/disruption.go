package views

import (
	"time"

	"github.com/claudioed/node-topology/internal/domain/disruption"
)

// DisruptionScope is what a disruption touches; the lists are never null.
type DisruptionScope struct {
	NodeIDs   []string `json:"nodeIds"`
	LaneIDs   []string `json:"laneIds"`
	RegionIDs []string `json:"regionIds"`
}

// Disruption is the read model of one disruption.
type Disruption struct {
	DisruptionID         string          `json:"disruptionId"`
	Kind                 string          `json:"kind"`
	Scope                DisruptionScope `json:"scope"`
	StartsAt             time.Time       `json:"startsAt"`
	EndsAt               time.Time       `json:"endsAt"`
	ExpectedDelayMinutes int             `json:"expectedDelayMinutes"`
	Note                 string          `json:"note,omitempty"`
	State                string          `json:"state"`
	Revision             int             `json:"revision"`
	DeclaredAt           time.Time       `json:"declaredAt"`
	EndedAt              *time.Time      `json:"endedAt,omitempty"`
}

// DisruptionFrom builds the view of d.
func DisruptionFrom(d *disruption.Disruption) Disruption {
	s := d.Snapshot()
	return Disruption{
		DisruptionID: string(s.ID), Kind: string(s.Kind),
		Scope: DisruptionScope{
			NodeIDs: textIDs(s.Forecast.Scope.NodeIDs), LaneIDs: textIDs(s.Forecast.Scope.LaneIDs),
			RegionIDs: textIDs(s.Forecast.Scope.RegionIDs),
		},
		StartsAt: s.Forecast.StartsAt, EndsAt: s.Forecast.EndsAt,
		ExpectedDelayMinutes: s.Forecast.ExpectedDelayMinutes, Note: s.Note,
		State: string(s.State), Revision: s.Revision, DeclaredAt: s.DeclaredAt, EndedAt: optTime(s.EndedAt),
	}
}

// textIDs copies ids as strings, never nil.
func textIDs[T ~string](ids []T) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}
	return out
}
