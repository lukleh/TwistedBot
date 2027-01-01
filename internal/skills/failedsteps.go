package skills

import (
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/path"
)

// What the bot has learned about the ways. A trip knows which steps did not work, but the next one begins anew: with the same
// wrong step, when the search is mistaken about it. So it climbed up and fell down again for two minutes on 2027-01-01.

const (
	stepFailures = 2    // of the same step, until all trips leave it out. One can be chance, such as a sheep in the way
	stepFailsFor = 6000 // ticks, as the world changes
	mostSteps    = 200  // that it remembers
)

type failedStep struct {
	step  path.Step
	times int
	last  int // tick
}

// failedSteps of the last time, the newest at the end.
type failedSteps struct{ steps []failedStep }

func (f *failedSteps) add(step path.Step, now int) {
	failed := failedStep{step: step}
	f.steps = slices.DeleteFunc(f.steps, func(old failedStep) bool {
		if old.step == step && now-old.last < stepFailsFor {
			failed.times = old.times
		}
		return old.step == step || now-old.last >= stepFailsFor
	})
	failed.times, failed.last = failed.times+1, now
	f.steps = append(f.steps, failed)
	f.steps = f.steps[max(0, len(f.steps)-mostSteps):]
}

// avoids are the steps that the search leaves out: those of this trip, and those that have failed again and again.
func (t *Trip) avoids(b *bot.Bot) []path.Step {
	out := slices.Clone(t.avoid)
	for _, failed := range bot.State[failedSteps](b).steps {
		if failed.times >= stepFailures && b.Ticks-failed.last < stepFailsFor {
			out = append(out, failed.step)
		}
	}
	return out
}
