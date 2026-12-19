package usecases_test

import (
	"sort"
	"testing"

	"pgregory.net/rapid"
)

// svcCoverage counts, across one or more rapid.Check runs, which actions of the service
// model ran and which command outcomes were reached ("test your generators", Hughes
// section 4). A nil *svcCoverage counts nothing, so the plain property and its coverage
// twin share one harness.
type svcCoverage struct {
	declared map[string]bool
	actions  map[string]int
	states   map[string]int
}

func newSvcCoverage() *svcCoverage {
	return &svcCoverage{declared: map[string]bool{}, actions: map[string]int{}, states: map[string]int{}}
}

// svcAction is one entry of a weighted action menu.
type svcAction struct {
	name   string
	weight int
	act    func(*rapid.T)
}

// loop runs minSteps to maxSteps actions drawn from a weighted menu, with check run first
// and after every action.
func (c *svcCoverage) loop(t *rapid.T, minSteps, maxSteps int, menu []svcAction, check func(*rapid.T)) {
	var picks []int
	for i, a := range menu {
		if c != nil {
			c.declared[a.name] = true
		}
		for range a.weight {
			picks = append(picks, i)
		}
	}
	check(t)
	for range rapid.IntRange(minSteps, maxSteps).Draw(t, "steps") {
		a := menu[rapid.SampledFrom(picks).Draw(t, "action")]
		a.act(t)
		check(t)
		if c != nil {
			c.actions[a.name]++
		}
	}
}

// hit records an outcome (an accepted or refused command kind).
func (c *svcCoverage) hit(outcome string) {
	if c != nil {
		c.states[outcome]++
	}
}

// require fails unless every declared action ran and every outcome in states happened.
func (c *svcCoverage) require(t *testing.T, states ...string) {
	t.Helper()
	var missing []string
	for name := range c.declared {
		if c.actions[name] == 0 {
			missing = append(missing, "action "+name)
		}
	}
	for _, s := range states {
		if c.states[s] == 0 {
			missing = append(missing, "outcome "+s)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("generator never reached %v (actions %v, outcomes %v)", missing, c.actions, c.states)
	}
}
