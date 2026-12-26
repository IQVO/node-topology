package kafka

import (
	"testing"

	"github.com/claudioed/node-topology/internal/domain/disruption"
	"github.com/claudioed/node-topology/internal/domain/lane"
	"github.com/claudioed/node-topology/internal/domain/region"
)

// disruptionCases are the golden rows of the Disruption events (ADR 0024):
// empty scope lists are [] on the wire, and the note never appears.
func disruptionCases() []goldenCase {
	facts := disruption.Facts{
		Header: header, DisruptionID: "disruption-1", Revision: 2, Kind: disruption.KindStrike,
		Forecast: disruption.Forecast{
			Scope:    disruption.Scope{LaneIDs: []lane.ID{"lane-1"}, RegionIDs: []region.ID{"region-1"}},
			StartsAt: at, EndsAt: later, ExpectedDelayMinutes: 1440,
		},
	}
	want := `{"disruptionId":"disruption-1","revision":2,"kind":"STRIKE","nodeIds":[],"laneIds":["lane-1"],"regionIds":["region-1"],` +
		`"startsAt":"2026-10-08T12:00:00Z","endsAt":"2026-10-08T12:30:15.123456Z","expectedDelayMinutes":1440}`
	return []goldenCase{
		{"DisruptionDeclared", disruption.DisruptionDeclared{Facts: facts}, "disruption", "disruption-1", want},
		{"DisruptionRevised", disruption.DisruptionRevised{Facts: facts}, "disruption", "disruption-1", want},
		{
			"DisruptionEnded", disruption.DisruptionEnded{Header: header, DisruptionID: "disruption-1", Revision: 3, EndedAt: at},
			"disruption", "disruption-1", `{"disruptionId":"disruption-1","revision":3,"endedAt":"2026-10-08T12:00:00Z"}`,
		},
	}
}

func TestEncoderGoldenDisruptionEvents(t *testing.T) {
	enc := &Encoder{NewID: fixedID}
	for _, tc := range disruptionCases() {
		t.Run(tc.name, func(t *testing.T) {
			msg, err := enc.Encode(tc.event)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			if want := envelope(tc.entity, tc.event.EventName(), tc.subject, "2026-10-08T12:00:00Z", tc.want); string(msg.Value) != want {
				t.Fatalf("value\n got: %s\nwant: %s", msg.Value, want)
			}
			assertRow(t, msg, tc)
		})
	}
}
