package skills

import (
	"fmt"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Leaving a step of the plan in its middle, when what it was made for has changed. Nothing is stored for later: what the
// bot has got is in its bag, and the next plan begins from there.

const mostRestUntilAgain = 600 // ticks; what drives it off the same step later than that is another danger

// underway is the step that the bot does now.
type underway struct {
	job           *bot.Job
	isAtWork      bool // or it is a step of the night, in the middle of a need
	interruptions int  // of the job, when the bot has looked around to plan it
	unfinished    int  // things that must not stay as they are, see unfinished
	gives         []plan.Amount
	gain          float64 // ticks, when it goes for a find
	leadsToDanger bool

	// How the bot was then.
	danger int // what that costs it, see condition
	health float64
	isWeak bool // hurt, and without food to get well with
	heals  bool // with what is in its stomach or in its bag
}

// newUnderway is for the step that the bot chooses next.
func newUnderway(j *bot.Job) *underway {
	b := j.Bot
	return &underway{job: j, isAtWork: j.IsAtWork(), interruptions: j.Interruptions, danger: dangerFor(b), health: b.Status.Health,
		isWeak: needsFoodToHeal(b), heals: canHeal(b)}
}

// isWorseNow is whether the bot is so much weaker that another step may be better. How much health is too little depends on
// the place, so that alone is no reason: it would come back to the same step for nothing.
func (u *underway) isWorseNow(b *bot.Bot) bool {
	if needsFoodToHeal(b) && !u.isWeak && (b.Status.Health < u.health || u.heals) { // then only food counts
		return true
	}
	return dangerFor(b) > u.danger+muchWorse // its food is gone, or its armor or its weapon is broken
}

// unfinished until the returned function is called: the bot does not leave its step meanwhile, as when something that it has
// dug still lies there.
func unfinished(b *bot.Bot) (done func()) {
	step := livingOf(b).step
	if step == nil {
		return func() {}
	}
	step.unfinished++
	return func() { step.unfinished-- }
}

// mayLeave is called only where nothing is open: between two pieces, between two legs, and on a way with CanLeave. Everywhere
// else the bot goes on, so what places something, opens it or digs for it has not to know of this. It does not come back when
// the step has to be planned anew, see routine.Leave.
func mayLeave(j *bot.Job) {
	why, v := whyLeave(j)
	if why == "" {
		return
	}
	if v != nil {
		f := &livingOf(j.Bot).finds
		f.chosen, f.chosenAt = v, j.Bot.Ticks
	}
	routine.Leave(why)
}

// whyLeave is empty when the bot goes on with its step. The find is that for which it would leave, if it is for one.
func whyLeave(j *bot.Job) (why string, v *find) {
	step := livingOf(j.Bot).step
	// A need or an alarm in the middle of it has its own ways.
	if step == nil || step.unfinished > 0 || j != step.job || j.IsAtWork() != step.isAtWork {
		return "", nil
	}
	switch {
	case step.isWorseNow(j.Bot):
		why = "I am not as well as when I began"
	case !step.isAtWork: // what comes in the night is a part of it, and it goes for no find then
	case j.Interruptions > step.interruptions: // it is somewhere else, or has used up what it had
		why = "something has gone before it"
	default:
		if v = livingOf(j.Bot).finds.comes(j, step); v != nil {
			why = fmt.Sprintf("%v, %d ticks there and back, and worth %.0f", v, v.ticks, v.worth)
		}
	}
	if why == "" || !isOnFirmGround(j.Bot) {
		return "", nil
	}
	return why, v
}

// isOnFirmGround is whether it can go on from here to anywhere: not on a pillar or a bridge, with a deep fall on two sides.
func isOnFirmGround(b *bot.Bot) bool {
	here := standsOn(b)
	if !here.found || !b.Body.OnGround {
		return false
	}
	space, deep := path.NewSpaceFrom(&b.Grid.View, here.cell), 0
	for _, side := range sidesOfCell {
		if isDeep(space, here.cell.Add(side)) {
			deep++
		}
	}
	return deep < 2
}

// isDeep is whether somebody who walks into the cell falls too far, or into what hurts. Not when a wall is there.
func isDeep(space *path.Space, cell geom.Cell) bool {
	for down := range mostFall + 1 {
		place := space.At(cell.Offset(0, -down, 0))
		if place.Block.IsHarmful {
			return true
		}
		if place.IsReachable() || place.Block.IsWater || len(place.Block.Collision) > 0 {
			return false
		}
	}
	return true
}

// drivenFrom is how often a danger has driven the bot off the same step.
type drivenFrom struct {
	times, last int // the last one is a tick
	at          geom.Vec
}

// countDrivenOff returns whether it has happened too often near there. The same danger is still there then, as on a way, see
// Trip.countDrivenOff: the plan would be the same each time.
func (l *living) countDrivenOff(b *bot.Bot, key string) (isTooOften bool) {
	d := l.driven[key]
	if at := b.Body.Position; d.times == 0 || b.Ticks-d.last > mostRestUntilAgain || d.at.Distance(at) >= otherPlace {
		d = drivenFrom{at: at}
	}
	d.times, d.last = d.times+1, b.Ticks
	if d.times >= mostDrivenOff {
		delete(l.driven, key)
		return true
	}
	l.driven[key] = d
	return false
}
