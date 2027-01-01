package skills

import (
	"context"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Ore in the floor, or under a step of the way back. A player digs it from the edge, where he sees what is below it, jumps in
// for what has fallen, and comes up with a stone under his feet. So a hole closes nothing for good when the bot can lay a
// block where the ore was. It never stands on what it digs: below that there can be lava or an abyss, and nobody has seen it.

const (
	cellsInHole  = 300 // to look at for a way into the hole and out again
	mostFromHole = 12  // more ore that it takes before it fills the hole: then nobody sees that any more
	dropsInHole  = 2.5 // blocks from where something has to have landed
	aLittleOver  = 1.25
)

// worthOfOre one more of the ore, in ticks: in so many it gets one elsewhere, by what the planner reckons. Who would dig for it
// without having seen any counts with a tunnel at the best height. Who has asked for it wants it in any case, and so does a
// bot that does not know where there is more.
func worthOfOre(b *bot.Bot, item string, digsForIt bool) float64 {
	if !isAlone(b) || b.Dimension.Name != overworld {
		return math.Inf(1)
	}
	if n := slices.IndexFunc(miningTimes, func(m miningTime) bool { return m.item == item }); n >= 0 && !digsForIt {
		return float64(miningTimes[n].ticks)
	}
	elsewhere, _, ok := lookBelow(item, feetOf(b), b.Dimension.MinY+aboveTheBottom+1, highestLevel(b), rockWorkOf(b), placesOf(b).levelsHere(b))
	if !ok {
		return math.Inf(1)
	}
	return float64(elsewhere.each)
}

// isWorth is whether the ore at the place is worth so many blocks of a way, with the other ore that lies right there.
func (l *look) isWorth(cost float64, at geom.Cell, wanted []geom.Cell) bool {
	count := 0
	for _, cell := range wanted {
		if cell.Distance(at) <= dropsInHole {
			count++
		}
	}
	return cost*path.TicksPerBlock <= aLittleOver*l.worth*float64(max(1, count))
}

// laying are the hands that only place blocks.
func (s *soil) laying() *path.Hands {
	return &path.Hands{Put: laidState, PutFor: ticksToLay + ticksToGetAgain, Blocks: s.blocks, MayPut: s.mayLay,
		Dig: func(*grid.View, geom.Cell, path.Stance) float64 { return math.Inf(1) }}
}

// opened is the world without the block, where it is stone below what the bot does not see: once it is open, it looks again.
func (s *soil) opened(cell geom.Cell) *grid.View {
	view, below := s.without(cell), cell.Offset(0, -1, 0)
	if view.At(below) == blocks.Unseen {
		view = view.With(map[geom.Cell]*blocks.State{below: stone})
	}
	return view
}

// fetches is whether the bot gets to one of the cells in this world, and from there to the cell out with the blocks that it
// has. The cost is for both ways.
func (s *soil) fetches(ctx context.Context, from geom.Cell, cells []geom.Cell, out geom.Cell) (to geom.Cell, cost float64, ok bool) {
	if s.mayLay == nil || len(cells) == 0 {
		return to, 0, false
	}
	down := path.Find(ctx, s.View, path.Query{Start: from, Goals: cells, MaxCells: cellsInHole, For: "into the hole of the ore"})
	if down.Outcome != path.Found {
		return to, 0, false
	}
	to = down.Way[len(down.Way)-1]
	up := path.Find(ctx, s.View, path.Query{Start: to, Goals: []geom.Cell{out}, MaxCells: cellsInHole, Hands: s.laying(),
		For: "out of the hole of the ore"})
	return to, down.Cost + up.Cost, up.Outcome == path.Found
}

// outOf the hole of a block that the bot digs from the stand, when it needs its own blocks for that: to the cell over it, which
// has a floor again then, when somebody goes there. Otherwise back to the stand.
func (l *look) outOf(ctx context.Context, block, stand geom.Cell) (out geom.Cell, cost float64, ok bool) {
	if l.hole != nil {
		out = l.hole.out
	} else if out = stand; closesAWay(l.soil.View, []geom.Cell{block}) {
		out = block.Offset(0, 1, 0)
	}
	s := l.soil.in(l.soil.opened(block))
	if l.hole != nil {
		s.blocks-- // down there it needs one against what may flow in
	}
	at, lands := whereItLands(s.View, block)
	if !l.isOre() || !lands {
		return out, 0, false
	}
	_, cost, ok = s.fetches(ctx, stand, cellsToTakeFrom(path.NewSpace(s.View), at), out)
	return out, cost, ok
}

// hole that the bot has dug and not left yet.
type hole struct {
	dug []geom.Cell
	out geom.Cell
}

// left is the world once the bot has come out, with a floor under the cell out. A block that carries a way then is not for
// this hole: it is for the next one, which gets a floor of its own.
func (h *hole) left(view *grid.View) *grid.View {
	if h == nil {
		return view
	}
	return view.With(map[geom.Cell]*blocks.State{h.out.Offset(0, -1, 0): stone})
}

func (h *hole) touches(cell geom.Cell) bool {
	return slices.ContainsFunc(touching[:], func(side geom.Cell) bool { return slices.Contains(h.dug, cell.Add(side)) })
}

// empty the ore out of the floor, with all that shows itself in the hole, get what has fallen, and come out.
func (g *groundSource) empty(j *bot.Job, now *groundPlan) (falls int) {
	falls = g.reachAndDig(j, now)
	defer unfinished(j.Bot)() // from in there it gets nowhere, and where a way was there is none
	h := &hole{[]geom.Cell{now.block}, *now.out}
	for len(h.dug) < mostFromHole {
		next := g.moreIn(j, h)
		if next == nil {
			break
		}
		failed := routine.Try(func() { falls += g.reachAndDig(j, next) })
		if failed != nil && failed.Reason == routine.Danger {
			panic(failed)
		} else if failed != nil {
			miningLog.Msg("I leave the rest of the hole: %s", failed.Detail)
			break
		}
		h.dug = append(h.dug, next.block)
	}
	for _, cell := range h.dug {
		g.fetch(j, cell, h.out)
	}
	g.comeOut(j, h.out)
	return falls
}

// leanOver the edge until the bot sees the block down there. Who sneaks does not fall.
func leanOver(j *bot.Job, cell geom.Cell, mayDig func(geom.Cell) bool) {
	b, at := j.Bot, middle(cell)
	for range mostLeanTicks {
		if _, _, ok := aimAt(&b.Grid.View, b.Body.Eyes(), cell, func(before grid.Block) bool { return mayDig(before.Cell) }); ok {
			break
		}
		b.Press(physics.Keys{Sneak: true, Direction: b.Body.SteerTo(&b.Grid.View, at.X, at.Z, false)})
		j.Tick()
	}
	standStill(j)
}

// moreIn the walls and the ground of the hole, which nobody sees any more when it is filled.
func (g *groundSource) moreIn(j *bot.Job, h *hole) *groundPlan {
	if !g.hasRoom(nil) {
		return nil
	}
	standStill(j)
	l := look{soil: g.soilToDig(j.Bot.Grid.Freeze()), mined: g.mined, start: lands(j), refused: g.refused(), useless: g.useless,
		hole: h, worth: worthOfOre(j.Bot, g.item, true)}
	return routine.Compute(j.Routine, func(ctx context.Context) *groundPlan {
		wanted, _ := l.candidates(&found{})
		wanted = slices.DeleteFunc(wanted, func(c geom.Cell) bool { return !h.touches(c) })
		if len(wanted) == 0 {
			return nil
		}
		return l.block(ctx, wanted, standsIn(path.Flood(ctx, l.soil.View, path.Query{Start: l.start, Return: path.ByEachStep,
			MaxCells: cellsNear, For: "more ore in the hole"})))
	}).Result()
}

// fetch what has fallen from the cell, when that is where the bot gets and comes out from. It sees that only now.
func (g *groundSource) fetch(j *bot.Job, dug, out geom.Cell) {
	b := j.Bot
	s := g.soilToDig(b.Grid.Freeze())
	at, ok := whereItLands(s.View, dug)
	if !ok {
		miningLog.Msg("what was at %v has fallen where I do not get it", dug)
		return
	}
	lying := func() []*bot.Entity {
		return slices.DeleteFunc(b.Entities.Near(at, dropsInHole), func(e *bot.Entity) bool {
			stack, isItem := e.Item()
			return e.Name != "item" || !isItem || !slices.Contains(itemsOf(g.item), stack.Name())
		})
	}
	if len(lying()) == 0 {
		return
	}
	start, cells := lands(j), cellsToTakeFrom(path.NewSpace(s.View), at)
	var to geom.Cell
	routine.Compute(j.Routine, func(ctx context.Context) bool { to, _, ok = s.fetches(ctx, start, cells, out); return true }).Result()
	if !ok {
		miningLog.Msg("I do not get out from where something has fallen, at %v", at)
		return
	}
	failed := routine.Try(func() {
		(&Trip{Goals: []geom.Cell{to}}).Go(j)
		for _, drop := range lying() {
			pickUp(j, drop, func(cells []geom.Cell) []geom.Cell {
				return slices.DeleteFunc(slices.Clone(cells), func(c geom.Cell) bool { return c != to })
			})
		}
	})
	if failed != nil && failed.Reason == routine.Danger {
		panic(failed)
	} else if failed != nil {
		miningLog.Msg("%s", failed.Detail)
	}
}

// comeOut to the cell, with a floor under it again when there was a way over the hole.
func (g *groundSource) comeOut(j *bot.Job, out geom.Cell) {
	b := j.Bot
	here := lands(j)
	if here == out {
		return
	}
	s := g.soilToDig(b.Grid.Freeze())
	found := routine.Compute(j.Routine, func(ctx context.Context) path.Result {
		return path.Find(ctx, s.View, path.Query{Start: here, Goals: []geom.Cell{out}, MaxCells: cellsInHole, Hands: s.laying(),
			For: "out of the hole of the ore"})
	}).Result()
	if s.mayLay == nil || found.Outcome != path.Found { // a trip looks for a way out as of any pit
		miningLog.Msg("I do not see how to get back to %v", out)
		return
	}
	(&Trip{}).walkAndWork(j, func() *path.Hands { return g.soilToDig(&b.Grid.View).laying() }, found.Way, found.Work)
}
