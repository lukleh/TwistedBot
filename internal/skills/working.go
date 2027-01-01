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

// Along a way for which the bot has to dig or to place blocks.

const (
	mostCuts      = 40 // for one block, with those before it
	mostFallTicks = 40
)

// walkAndWork goes along the way and does the work before each step that has some. The hands are those that the bot has
// now. Before it breaks or places anything it looks whether the rest of the way is still possible, because the world can have
// changed since the search, and behind each block that it digs it sees something new. When something is wrong the step is
// among those to avoid, and the bot fails where it is. From there it can search again.
func (t *Trip) walkAndWork(j *bot.Job, hands func() *path.Hands, way []geom.Cell, work []path.Work) {
	defer unfinished(j.Bot)() // it can stand on what it has laid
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
		settle(j, from)
		if !isAt(b, from) {
			if at > 1 { // it does not stay there
				t.avoid = append(t.avoid, path.Step{From: way[at-2], To: from})
			}
			routine.Fail(routine.Moved, "I am not at %v any more", from)
		}
		check(at)
		for _, cell := range w.Dig {
			if failed := routine.Try(func() { digAway(j, hands, from, cell) }); failed != nil {
				t.stuck(j, from, to, "%s", failed.Detail)
			}
		}
		isDown := from.X == to.X && from.Z == to.Z && to.Y < from.Y // it falls as soon as the block has gone
		if !isDown {
			check(at)
		}
		for _, cell := range w.Put {
			if failed := routine.Try(func() { lay(j, hands, from, to, cell) }); failed != nil {
				t.stuck(j, from, to, "%s", failed.Detail)
			}
		}
		switch {
		case w.Hurt > 0:
			jumpDown(j, to)
		case len(w.Put) > 0 && path.IsRise(from, to): // it stands on the block
			j.Until(func() bool { return isAt(b, to) && b.Body.OnGround }, mostFallTicks, routine.Moved, "I am not on my block at %v", to)
		case !isDown || isAt(b, from):
			t.step(j, stride{from: from, to: to, ahead: to})
		}
		land(j)
		if !isAt(b, to) {
			t.stuck(j, from, to, "I have come to %v and not to %v", standsOn(b).cell, to)
		}
	}
	t.walk(j, way[at:])
}

func land(j *bot.Job) {
	j.Until(func() bool { return standsOn(j.Bot).found }, mostFallTicks, routine.Moved, "in the air")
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

// digAway the block, with what is before it, from the cell. It is all right when it has gone already, or when it does not
// stop anybody and the bot must not touch it.
func digAway(j *bot.Job, hands func() *path.Hands, from, cell geom.Cell) {
	b := j.Bot
	view := &b.Grid.View
	how, _ := path.NewSpaceFrom(view, from).At(from).Stance(view)
	mayDig := func(cell geom.Cell) bool { return !math.IsInf(hands().Dig(view, cell, how), 1) }
	var stay func() physics.Keys
	if view.At(from).IsWater {
		stay = func() physics.Keys { return keysToStay(b, from) }
	}
	for range mostCuts {
		settle(j, from)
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
		if tool := bestTool(b, hit.State); stay != nil && tool != "" && b.Inventory.Held().Name() != tool {
			hold(j, tool) // it does not keep its place in the water meanwhile
			continue
		}
		failed := routine.Try(func() {
			if may := func() bool { return mayDig(hit.Cell) }; stay == nil {
				dig(j, hit.Cell, point, may)
			} else {
				digFrom(j, hit.Cell, point, may, stay)
			}
		})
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
