package features_test

import (
	"fmt"
	"time"

	"github.com/cucumber/godog"

	"github.com/claudioed/node-topology/internal/application/usecases"
	"github.com/claudioed/node-topology/internal/domain/disruption"
	"github.com/claudioed/node-topology/internal/domain/lane"
	"github.com/claudioed/node-topology/internal/domain/node"
	"github.com/claudioed/node-topology/internal/domain/region"
)

func registerDisruptionSteps(sc *godog.ScenarioContext, w *world) {
	sc.Step(`^I declare a "([A-Z]+)" disruption over the region "([^"]*)" and the node "([^"]*)" delaying (\d+) minutes$`, w.declareOverRegionAndNode)
	sc.Step(`^a "([A-Z]+)" disruption over the region "([^"]*)" is declared$`, w.givenDisruption)
	sc.Step(`^I declare a disruption over the unknown (node|lane|region) "([^"]*)"$`, w.declareOverUnknown)
	sc.Step(`^I revise the disruption to revision (\d+) delaying (\d+) minutes$`, w.reviseDisruption)
	sc.Step(`^I end the disruption$`, w.endDisruption)
	sc.Step(`^the disruption has ended$`, w.givenEnded)
	sc.Step(`^the disruption is "(DECLARED|ENDED)" at revision (\d+)$`, w.disruptionAt)
}

func forecastOver(scope disruption.Scope, delay int) disruption.Forecast {
	start := bddNow.Add(24 * time.Hour)
	return disruption.Forecast{Scope: scope, StartsAt: start, EndsAt: start.Add(48 * time.Hour), ExpectedDelayMinutes: delay}
}

func (w *world) declareDisruption(kind string, scope disruption.Scope, delay int) error {
	v, err := usecases.NewDeclareDisruption(w.deps).Execute(w.ctx(), usecases.DeclareDisruptionCommand{
		Kind: disruption.Kind(kind), Forecast: forecastOver(scope, delay),
	})
	if err == nil {
		w.disruption = disruption.ID(v.DisruptionID)
	}
	return err
}

func (w *world) declareOverRegionAndNode(kind, regionCode, alias string, delay int) error {
	regionID, err := w.regionID(regionCode)
	if err != nil {
		return err
	}
	nodeID, err := w.nodeID(alias)
	if err != nil {
		return err
	}
	w.run(func() error {
		return w.declareDisruption(kind, disruption.Scope{RegionIDs: []region.ID{regionID}, NodeIDs: []node.ID{nodeID}}, delay)
	})
	return nil
}

func (w *world) givenDisruption(kind, regionCode string) error {
	regionID, err := w.regionID(regionCode)
	if err != nil {
		return err
	}
	return w.given("declare a disruption", func() error {
		return w.declareDisruption(kind, disruption.Scope{RegionIDs: []region.ID{regionID}}, 30)
	})
}

func (w *world) declareOverUnknown(what, id string) error {
	scopes := map[string]disruption.Scope{
		"node":   {NodeIDs: []node.ID{node.ID(id)}},
		"lane":   {LaneIDs: []lane.ID{lane.ID(id)}},
		"region": {RegionIDs: []region.ID{region.ID(id)}},
	}
	w.run(func() error { return w.declareDisruption("OTHER", scopes[what], 30) })
	return nil
}

func (w *world) reviseDisruption(revision, delay int) error {
	current, err := w.deps.Disruptions.Get(w.ctx(), w.disruption)
	if err != nil {
		return err
	}
	w.run(func() error {
		_, err := usecases.NewReviseDisruption(w.deps).Execute(w.ctx(), usecases.ReviseDisruptionCommand{
			DisruptionID: w.disruption, Revision: revision,
			Forecast: forecastOver(current.Snapshot().Forecast.Scope, delay),
		})
		return err
	})
	return nil
}

func (w *world) end() error {
	_, err := usecases.NewEndDisruption(w.deps).Execute(w.ctx(), w.disruption)
	return err
}

func (w *world) endDisruption() error {
	w.run(w.end)
	return nil
}

func (w *world) givenEnded() error { return w.given("end the disruption", w.end) }

func (w *world) disruptionAt(state string, revision int) error {
	v, err := usecases.NewGetDisruption(w.deps.Disruptions).Execute(w.ctx(), w.disruption)
	if err != nil {
		return err
	}
	if got := fmt.Sprintf("%s %d", v.State, v.Revision); got != fmt.Sprintf("%s %d", state, revision) {
		return fmt.Errorf("disruption is %s, want %s %d", got, state, revision)
	}
	return nil
}
