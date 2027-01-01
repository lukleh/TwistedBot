package skills

import (
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Leaving a step of the plan in its middle, when what it was made for has changed. Nothing is stored for later: what the
// bot has got is in its bag, and the next plan begins from there.

const mostRestUntilAgain = 600 // ticks; what drives it off the same step later than that is another danger

// underway is the step that the bot does now.
type underway struct {
	interruptions int  // of the job, when the bot has looked around to plan it
	unfinished    int  // things that must not stay as they are, see unfinished
	danger        int  // what danger cost the bot in the state in which it was then, see condition
	isWeak        bool // it was hurt without food to get well already
}

// unfinished until the returned function is called: the bot does not leave its step meanwhile. For a house with half of its
// walls, a way over blocks that it is laying, or water that it has poured out.
func unfinished(b *bot.Bot) (done func()) {
	step := livingOf(b).step
	if step == nil {
		return func() {}
	}
	step.unfinished++
	return func() { step.unfinished-- }
}

// mayLeave is called where the bot can stop: between two pieces and between two cells of a way. It does not come back when
// the step has to be planned anew, see routine.Leave.
func mayLeave(j *bot.Job) {
	step := livingOf(j.Bot).step
	if step == nil || step.unfinished > 0 || !j.IsAtWork() {
		return
	}
	// After an alarm the bot is somewhere else, hurt, or has used up what it had.
	why := ""
	switch {
	case j.Interruptions > step.interruptions:
		why = "something has gone before it"
	case needsFoodToHeal(j.Bot) && !step.isWeak, // then only food counts
		dangerFor(j.Bot) > step.danger+muchWorse: // its food is gone, or its armor or its weapon is broken
		why = "I am not as well as when I began"
	}
	if why != "" && isOnFirmGround(j.Bot) {
		routine.Leave(why)
	}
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
