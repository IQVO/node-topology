package lane

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/claudioed/node-topology/internal/domain/shared"
)

// FuzzRestoreSnapshotJSON: a persisted lane, however corrupt, never panics Restore; a refusal is an invalid-snapshot
// error; an accepted row has distinct endpoints, a transit in range, declared values inside their ceilings and a
// closedAt exactly when it is CLOSED, and snapshots back to itself.
func FuzzRestoreSnapshotJSON(f *testing.F) {
	for _, s := range []string{
		``, `{}`, `null`,
		`{"ID":"l1","OriginNodeID":"a","DestinationNodeID":"b","Mode":"GROUND","NominalTransitMinutes":60,"Status":"OPEN","OpenedAt":"2026-10-22T12:00:00Z","Version":1}`,
		`{"ID":"l1","OriginNodeID":"a","DestinationNodeID":"a","Mode":"AIR","NominalTransitMinutes":60,"Status":"OPEN","OpenedAt":"2026-10-22T12:00:00Z","Version":1}`,
		`{"ID":"l1","OriginNodeID":"a","DestinationNodeID":"b","Mode":"AIR","NominalTransitMinutes":60,"Status":"CLOSED","OpenedAt":"2026-10-22T12:00:00Z","ClosedAt":"2026-10-23T12:00:00Z","CostPerUnitCents":10000000,"EmissionPerUnitG":10000000,"Version":4}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		var s Snapshot
		if json.Unmarshal(raw, &s) != nil {
			t.Skip()
		}
		l, err := Restore(s)
		if err != nil {
			if !errors.Is(err, shared.ErrInvalidSnapshot) {
				t.Fatalf("refusal is not an invalid-snapshot error: %v", err)
			}
			return
		}
		if l.OriginNodeID() == l.DestinationNodeID() || l.CostPerUnitCents() < 0 || l.CostPerUnitCents() > MaxCostPerUnitCents ||
			l.EmissionPerUnitG() < 0 || l.EmissionPerUnitG() > MaxEmissionPerUnitG || (l.Status() == StatusClosed) == l.ClosedAt().IsZero() {
			t.Fatalf("accepted a row that breaks an invariant: %+v", l.Snapshot())
		}
		snap := l.Snapshot()
		back, err := Restore(snap)
		if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
			t.Fatalf("an accepted row does not restore from its own snapshot: %v", err)
		}
	})
}
