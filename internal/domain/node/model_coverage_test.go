package node

import (
	"sort"
	"testing"

	"pgregory.net/rapid"
)

// modelCoverage counts, across one rapid.Check run, which actions of a model-based test
// ran and which model states and command outcomes were reached ("test your generators",
// Hughes section 4). A model test that never reaches the interesting states passes without
// testing anything. A nil *modelCoverage counts nothing, so the plain property and its
// coverage twin share one harness.
type modelCoverage struct {
	declared map[string]bool
	actions  map[string]int
	states   map[string]int
}

func newModelCoverage() *modelCoverage {
	return &modelCoverage{declared: map[string]bool{}, actions: map[string]int{}, states: map[string]int{}}
}

// modelAction is one entry of a weighted action menu.
type modelAction struct {
	name   string
	weight int
	act    func(*rapid.T)
}

// loop is the explicit-loop twin of repeat: minSteps to maxSteps actions drawn from a weighted menu, with check run
// first and after every action. It is used where a uniform t.Repeat over the commands drowns the deep states (an
// absorbing state such as RETIRED is reached long before a state four commands deep).
func (c *modelCoverage) loop(t *rapid.T, minSteps, maxSteps int, menu []modelAction, check func(*rapid.T), state func() string) {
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
			c.states[state()]++
		}
	}
}

// hit records an outcome (an accepted or refused command kind) as a reached state.
func (c *modelCoverage) hit(outcome string) {
	if c != nil {
		c.states[outcome]++
	}
}

// require fails unless every declared action ran and every state in states was reached.
func (c *modelCoverage) require(t *testing.T, states ...string) {
	t.Helper()
	var missing []string
	for name := range c.declared {
		if c.actions[name] == 0 {
			missing = append(missing, "action "+name)
		}
	}
	for _, s := range states {
		if c.states[s] == 0 {
			missing = append(missing, "state "+s)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("generator never reached %v (actions %v, states %v)", missing, c.actions, c.states)
	}
}
