package kafka

import (
	"fmt"

	"github.com/claudioed/node-topology/internal/domain/disruption"
	"github.com/claudioed/node-topology/internal/domain/shared"
)

// disruptionPayload is the data of DisruptionDeclared and DisruptionRevised
// (ADR 0024). The three scope arrays are always present; the free-text note is
// REST only and never published.
type disruptionPayload struct {
	DisruptionID         string   `json:"disruptionId"`
	Revision             int      `json:"revision"`
	Kind                 string   `json:"kind"`
	NodeIDs              []string `json:"nodeIds"`
	LaneIDs              []string `json:"laneIds"`
	RegionIDs            []string `json:"regionIds"`
	StartsAt             string   `json:"startsAt"`
	EndsAt               string   `json:"endsAt"`
	ExpectedDelayMinutes int      `json:"expectedDelayMinutes"`
}

type disruptionEndedPayload struct {
	DisruptionID string `json:"disruptionId"`
	Revision     int    `json:"revision"`
	EndedAt      string `json:"endedAt"`
}

// disruptionData maps the Disruption events; any other type is not published.
func disruptionData(ev shared.Event) (any, error) {
	switch e := ev.(type) {
	case disruption.DisruptionDeclared:
		return forecastData(e.Facts), nil
	case disruption.DisruptionRevised:
		return forecastData(e.Facts), nil
	case disruption.DisruptionEnded:
		return disruptionEndedPayload{DisruptionID: string(e.DisruptionID), Revision: e.Revision, EndedAt: instant(e.EndedAt)}, nil
	default:
		return nil, fmt.Errorf("kafka encoder: %T is not a published event", ev)
	}
}

func forecastData(f disruption.Facts) disruptionPayload {
	return disruptionPayload{
		DisruptionID: string(f.DisruptionID), Revision: f.Revision, Kind: string(f.Kind),
		NodeIDs: texts(f.Forecast.Scope.NodeIDs), LaneIDs: texts(f.Forecast.Scope.LaneIDs),
		RegionIDs: texts(f.Forecast.Scope.RegionIDs),
		StartsAt:  instant(f.Forecast.StartsAt), EndsAt: instant(f.Forecast.EndsAt),
		ExpectedDelayMinutes: f.Forecast.ExpectedDelayMinutes,
	}
}

// texts copies ids as strings, never nil, so an empty list is [] on the wire.
func texts[T ~string](ids []T) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}
	return out
}
