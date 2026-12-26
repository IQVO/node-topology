package repocontract

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/claudioed/node-topology/internal/application/ports"
	"github.com/claudioed/node-topology/internal/application/repository"
	"github.com/claudioed/node-topology/internal/domain/disruption"
	"github.com/claudioed/node-topology/internal/domain/lane"
	"github.com/claudioed/node-topology/internal/domain/node"
	"github.com/claudioed/node-topology/internal/domain/region"
)

const disruptionOne = disruption.ID("disruption-1")

var disruptionCases = []named{
	{saveGetRoundTrip, disruptionRoundTrip},
	{unknownIDMiss, disruptionGetMiss},
	{"a revision and an ending update the row", disruptionUpdates},
	{"a stale or duplicate save is ErrConcurrentUpdate", disruptionStale},
	{"list walks keyset pages by id, never nil", disruptionList},
}

// newDisruption declares a disruption whose scope fills all three lists. The
// ids need no rows: the use case, not the repository, checks them.
func newDisruption(t testing.TB, id disruption.ID) *disruption.Disruption {
	t.Helper()
	d, _, err := disruption.Declare(disruption.NewDisruption{
		ID: id, Kind: disruption.KindWeather, Note: "storm front",
		Forecast: disruption.Forecast{
			Scope: disruption.Scope{
				NodeIDs: []node.ID{nodeB, nodeA}, LaneIDs: []lane.ID{laneA}, RegionIDs: []region.ID{regionOne},
			},
			StartsAt: Now, EndsAt: Now.Add(48 * time.Hour), ExpectedDelayMinutes: 90,
		},
	}, Now)
	if err != nil {
		t.Fatalf("declare disruption %s: %v", id, err)
	}
	return d
}

func wantStored(t *testing.T, f Fixture, d *disruption.Disruption) {
	t.Helper()
	got, err := f.Disruptions.Get(context.Background(), d.ID())
	noErr(t, err)
	if !reflect.DeepEqual(got.Snapshot(), d.Snapshot()) {
		t.Fatalf("snapshot = %+v, want %+v", got.Snapshot(), d.Snapshot())
	}
}

func disruptionRoundTrip(t *testing.T, f Fixture) {
	d := newDisruption(t, disruptionOne)
	noErr(t, f.Disruptions.Save(context.Background(), d))
	wantStored(t, f, d)
}

func disruptionGetMiss(t *testing.T, f Fixture) {
	_, err := f.Disruptions.Get(context.Background(), "nope")
	wantErr(t, err, ports.ErrNotFound)
}

func disruptionUpdates(t *testing.T, f Fixture) {
	ctx := context.Background()
	d := newDisruption(t, disruptionOne)
	noErr(t, f.Disruptions.Save(ctx, d))

	// A revision that empties two of the lists and drops the note's peers.
	_, err := d.Revise(5, disruption.Forecast{
		Scope:    disruption.Scope{LaneIDs: []lane.ID{laneB}},
		StartsAt: Now.Add(time.Hour), EndsAt: Now.Add(2 * time.Hour), ExpectedDelayMinutes: 30,
	}, Now)
	noErr(t, err)
	noErr(t, f.Disruptions.Save(ctx, d))
	wantStored(t, f, d)

	_, err = d.End(Now.Add(time.Minute))
	noErr(t, err)
	noErr(t, f.Disruptions.Save(ctx, d))
	wantStored(t, f, d)
}

func disruptionStale(t *testing.T, f Fixture) {
	ctx := context.Background()
	d := newDisruption(t, disruptionOne)
	noErr(t, f.Disruptions.Save(ctx, d))
	wantErr(t, f.Disruptions.Save(ctx, newDisruption(t, disruptionOne)), ports.ErrConcurrentUpdate)

	first, err := f.Disruptions.Get(ctx, disruptionOne)
	noErr(t, err)
	second, err := f.Disruptions.Get(ctx, disruptionOne)
	noErr(t, err)
	_, err = first.End(Now)
	noErr(t, err)
	_, err = second.End(Now.Add(time.Hour))
	noErr(t, err)
	noErr(t, f.Disruptions.Save(ctx, first))
	wantErr(t, f.Disruptions.Save(ctx, second), ports.ErrConcurrentUpdate)
	wantStored(t, f, first)
}

func disruptionList(t *testing.T, f Fixture) {
	ctx := context.Background()
	empty, err := f.Disruptions.List(ctx, repository.DisruptionFilter{})
	noErr(t, err)
	if empty == nil || len(empty) != 0 {
		t.Fatalf("list = %#v, want a non-nil empty list", empty)
	}
	for _, id := range []disruption.ID{"disruption-b", "disruption-c", "disruption-a"} {
		noErr(t, f.Disruptions.Save(ctx, newDisruption(t, id)))
	}
	var seen []disruption.ID
	after := ""
	for pages := 0; pages < 5; pages++ {
		got, err := f.Disruptions.List(ctx, repository.DisruptionFilter{Window: repository.Window{AfterID: after, Limit: 2}})
		noErr(t, err)
		if len(got) == 0 {
			break
		}
		for _, d := range got {
			seen = append(seen, d.ID())
		}
		after = string(got[len(got)-1].ID())
	}
	if want := []disruption.ID{"disruption-a", "disruption-b", "disruption-c"}; !reflect.DeepEqual(seen, want) {
		t.Fatalf("walked ids = %v, want %v", seen, want)
	}
}
