package skills

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// Each new trip began with the step at which the last one had got stuck, because only the trip itself knew about it.
func TestLeavesOutAStepThatFailsAgainAndAgain(t *testing.T) {
	from, over, goal := geom.Cell{Y: 1}, geom.Cell{X: 1, Y: 1}, geom.Cell{X: 2, Y: 1}
	for _, c := range []struct {
		name            string
		failures, later int
		goesOver        bool
	}{{"once, which can be chance", 1, 0, true}, {"twice", 2, 0, false}, {"twice, long ago", 2, stepFailsFor, true}} {
		g := start(t, testworld.Flat(), from)
		g.ends(bot.Order{Skill: "go", Title: "go", Run: func(j *bot.Job) {
			for range c.failures {
				routine.Try(func() { (&Trip{}).failed(j, from, over, "stuck") })
			}
			for i := range bot.State[failedSteps](g.Bot).steps {
				bot.State[failedSteps](g.Bot).steps[i].last -= c.later
			}
			avoids := (&Trip{}).avoids(g.Bot)
			if goes := len(avoids) == 0; goes != c.goesOver {
				t.Errorf("%s: the next trip leaves out %v", c.name, avoids)
			}
			result := Search(j, path.Query{Start: from, Goals: []geom.Cell{goal}, Avoid: avoids})
			if goes := len(result.Way) > 1 && result.Way[1] == over; result.Outcome != path.Found || goes != c.goesOver {
				t.Errorf("%s: %v by %v", c.name, result.Outcome, result.Way)
			}
			(&Trip{Goals: []geom.Cell{goal}}).Go(j)
		}}, 400)
		if at := standsOn(g.Bot).cell; at != goal {
			t.Errorf("%s: it is at %v", c.name, at)
		}
	}
}
