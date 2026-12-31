package skills

import (
	"math"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Along a way for which the bot has to dig.

const (
	mostCuts      = 40 // for one block, with those before it
	mostFallTicks = 40
)

// walkAndWork goes along the way and does the work before each step that has some. The hands are those that the bot has
// now. Before it breaks anything it looks whether the rest of the way is still possible, because the world can have
// changed since the search, and behind each block that it digs it sees something new. When something is wrong the step is
// among those to avoid, and the bot fails where it is. From there it can search again.
func (t *Trip) walkAndWork(j *bot.Job, hands func() *path.Hands, way []geom.Cell, work []path.Work) {
	b, at := j.Bot, 0
	check := func(next int) {
		if k := path.Check(&b.Grid.View, hands(), way, work, next, t.Return); k < len(way) {
			t.avoid = append(t.avoid, path.Step{From: way[k-1], To: way[k]})
			routine.Fail(routine.Blocked, "the way from %v to %v is not possible any more", way[k-1], way[k])
		}
	}
	for _, w := range work {
		t.walk(j, way[at:w.At]) // to the middle of the cell before it
		at = w.At
		from, to := way[at-1], way[at]
		getDown(j)
		if here := standsOn(b); !here.found || here.cell != from {
			if at > 1 { // it does not stay there
				t.avoid = append(t.avoid, path.Step{From: way[at-2], To: from})
			}
			routine.Fail(routine.Moved, "I am not at %v any more", from)
		}
		check(at)
		for _, cell := range w.Dig {
			if failed := routine.Try(func() { digAway(j, hands, cell) }); failed != nil {
				t.stuck(j, from, to, "%s", failed.Detail)
			}
		}
		isDown := from.X == to.X && from.Z == to.Z && to.Y < from.Y // it falls as soon as the block has gone
		if !isDown {
			check(at)
		}
		if w.Hurt > 0 {
			jumpDown(j, to)
		} else if here := standsOn(b); !isDown || here.found && here.cell == from {
			t.step(j, stride{from: from, to: to, ahead: to})
		}
		land(j)
		if here := standsOn(b); here.cell != to {
			t.stuck(j, from, to, "I have come to %v and not to %v", here.cell, to)
		}
	}
	t.walk(j, way[at:])
}

func land(j *bot.Job) {
	j.Until(func() bool { return standsOn(j.Bot).found }, mostFallTicks, routine.Moved, "in the air")
}

// getDown to the floor of the cell and stand still, to dig from there. On a ladder or a vine the bot holds on when it does
// nothing, also right above the floor.
func getDown(j *bot.Job) {
	for i := 0; i < mostLandingTicks && !j.Bot.Body.OnGround; i++ {
		j.Bot.Press(physics.Keys{})
		j.Tick()
	}
	standStill(j)
}

// jumpDown to a cell beside or below that is farther down than the steps of a way.
func jumpDown(j *bot.Job, cell geom.Cell) {
	b := j.Bot
	leavesLog.Msg("jump down from %v to %v", b.Body.Position, cell)
	for range mostStepTicks {
		if here := standsOn(b); here.found && here.cell == cell {
			return
		}
		at := middle(cell)
		b.Press(physics.Keys{Direction: b.Body.SteerTo(&b.Grid.View, at.X, at.Z, false)})
		j.Tick()
	}
}

// digAway the block, with what is before it. It is all right when it has gone already, or when it does not stop anybody
// and the bot must not touch it.
func digAway(j *bot.Job, hands func() *path.Hands, cell geom.Cell) {
	b := j.Bot
	view := &b.Grid.View
	mayDig := func(cell geom.Cell) bool { return !math.IsInf(hands().Dig(view, cell), 1) }
	for range mostCuts {
		getDown(j)
		state := view.At(cell)
		stops := len(state.Passage) > 0 || state.IsHarmful
		if !stops && isNothing(state) {
			return
		}
		if !mayDig(cell) {
			if !stops {
				return
			}
			routine.Fail(routine.Blocked, "I must not dig at %v", cell)
		}
		hit, point, ok := aimAt(view, b.Body.Eyes(), cell, func(block grid.Block) bool { return mayDig(block.Cell) })
		if !ok {
			routine.Fail(routine.Blocked, "I cannot dig the block at %v", cell)
		}
		failed := routine.Try(func() { dig(j, hit.Cell, point, func() bool { return mayDig(hit.Cell) }) })
		switch {
		case failed == nil:
			if hit.Cell == cell {
				return
			}
		case failed.Reason != routine.Moved:
			routine.Fail(failed.Reason, "%s", failed.Detail)
		default:
			leavesLog.Msg("%s", failed.Detail) // leaves also go away on their own
			j.Tick()
		}
	}
	routine.Fail(routine.Stuck, "the block at %v does not go away", cell)
}
