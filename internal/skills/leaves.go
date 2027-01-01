package skills

import (
	"context"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Getting out of where no way leads out: the leaves of a tree, the rest of its trunk, a pit, a closed cave. The search for
// a way does that, with what the bot may dig (see path.Hands). Here is only the rule for that, and the call.
//
// It cuts through leaves, but not through those that a player has placed, or that hold something, through the logs of
// trees that it knows, and through what gives way to any other block, such as grass, vines and a layer of snow. When it
// lives alone it also digs through earth and stone, and goes a long way around those beside which somebody has built. And
// then it jumps down from where it gets hurt, when that is better than all other ways.
//
// A trip does this by itself when it has found no way.

var leavesLog = logbook.Log("LEAVES")

const (
	mostPocket  = 300 // cells; who can get to more is not caught
	mostWaysOut = 5   // when something is in the way that it did not know
	ticksAround = 8   // to turn to a block, to wait for the answer of the server and for the next one
	// Rather so much longer, for each block, than to dig where somebody has built. Not never: else it would stay for ever
	// in a place where they have built on all sides.
	ticksAroundBuilt = 600

	caughtAnewTicks = 200 // until it tries again to get out from the same cell
)

var fallingEnds = []string{"sand", "gravel", "_powder", "anvil"}

// digger knows through what the bot may get out, as values for other threads.
type digger struct {
	logs    grid.Places[int] // of trees
	hanging []hanging
	soil    *soil // what is there by nature, and where its home is
	gives   replaceable
	isAlone bool
	hurts   int // points of health that a fall may cost

	notes *digNotes // of one search, nil when there is no debug log
}

func newDigger(b *bot.Bot) digger {
	d := digger{logs: knownLogs(b), hanging: hangingAround(b), gives: replaceableBlocks(b), soil: soilOf(b, nil, ""), isAlone: isAlone(b)}
	if d.isAlone {
		d.hurts = int(healthOf(b) / 2)
	}
	return d
}

func (d digger) canCut(view *grid.View, cell geom.Cell) bool {
	return d.whyNotCut(view, cell).isAllowed()
}

func (d digger) whyNotCut(view *grid.View, cell geom.Cell) noDig {
	if isHeldBy(view, d.hanging, cell) {
		return noDig{why: "something hangs on it", at: cell}
	}
	state := view.At(cell)
	log, isLog := d.logs[cell]
	if isGrownLeaf(state) || isLog && log == state.ID ||
		d.gives[state.BlockID] && !isNothing(state) && !state.IsHarmful && state.FluidAmount == 0 {
		return noDig{}
	}
	if !d.isAlone {
		return noDig{why: "it cuts only plants, leaves and trees that it knows while it has an order", at: cell}
	}
	return d.whyNoEarth(view, cell)
}

// whyNoEarth is empty when the block is as it is in nature, or the bot has not seen it. Nothing comes in or falls down
// when it is gone, and it is not under the home of the bot.
func (d digger) whyNoEarth(view *grid.View, cell geom.Cell) noDig {
	if state := view.At(cell); state != blocks.Unseen && !isEarthOrStone(state.Name) {
		return noDig{why: "the bot does not dig through this", at: cell}
	}
	if above := cell.Offset(0, 1, 0); endsWithAny(view.At(above).Name, fallingEnds) {
		return noDig{why: "this would fall down", at: above}
	}
	if d.soil.home != nil && d.soil.home.isPartOf(cell) {
		return noDig{why: "it is a part of the home of the bot, or right under it", at: cell}
	}
	for _, side := range normals {
		if state := view.At(cell.Add(side)); state == blocks.Unknown {
			return noDig{why: "what is beside it has not come from the server", at: cell.Add(side)}
		} else if state.FluidAmount > 0 {
			return noDig{why: "this would flow in", at: cell.Add(side)}
		}
	}
	return noDig{}
}

// isBuiltOn is whether something is right beside the block, also at a corner, that is not there by nature. From below, the
// floor of a house is only earth with planks on it, and the ground before its door is only earth.
func (d digger) isBuiltOn(view *grid.View, cell geom.Cell) bool {
	for x := cell.X - 1; x <= cell.X+1; x++ {
		for z := cell.Z - 1; z <= cell.Z+1; z++ {
			for y := cell.Y - 1; y <= cell.Y+1; y++ {
				if state := view.State(x, y, z); !state.IsAir && !d.soil.isByNature(state) && !isEarthOrStone(state.Name) {
					return true
				}
			}
		}
	}
	return false
}

// hands for a search, with the ticks for each kind of block.
func (d digger) hands(ticks map[int]float64) *path.Hands {
	rock, noted := ticks[stone.BlockID], map[geom.Cell]bool{}
	return &path.Hands{Rock: min(rock, mostDigTicks), Hurt: d.hurts, Dig: func(view *grid.View, cell geom.Cell) float64 {
		if no := d.whyNotCut(view, cell); !no.isAllowed() {
			if d.notes != nil && !noted[cell] { // the search asks more than once
				noted[cell] = true
				d.notes.add(view, cell, cell, no)
			}
			return math.Inf(1)
		}
		state, price := view.At(cell), rock // most of what is hidden is stone
		if state != blocks.Unseen {
			known, ok := ticks[state.BlockID]
			if !ok {
				return math.Inf(1)
			}
			price = known
		}
		if (state == blocks.Unseen || isEarthOrStone(state.Name)) && d.isBuiltOn(view, cell) {
			price += ticksAroundBuilt
		}
		return price
	}}
}

// ticksToCut each kind of block that a digger can cut, with the tools that the bot has now.
func ticksToCut(b *bot.Bot) map[int]float64 {
	out := map[int]float64{}
	for number := range gamedata.Blocks {
		kind := &gamedata.Blocks[number]
		if strings.HasSuffix(kind.Name, "_leaves") || isEarthOrStone(kind.Name) || b.IsInTag("block", "logs", number) ||
			b.IsInTag("block", "replaceable", number) {
			out[number] = ticksOnGround(b, blocks.Of(kind.FirstState)) + ticksAround
		}
	}
	return out
}

// wayOut to where the query wants to be, such as where there are at least so many cells. The way has only the start when
// the bot is there already.
func (d digger) wayOut(ctx context.Context, view *grid.View, q path.Query, ticks map[int]float64) path.Result {
	const what = "a way out of the pit or the tree"
	d.notes = newDigNotes()
	q.Hands, q.For = d.hands(ticks), what
	found := path.Find(ctx, view, q)
	if found.Outcome == path.Found && len(found.Way) == 1 {
		return found
	}
	var steps []dugStep
	for _, w := range found.Work {
		steps = append(steps, dugStep{found.Way[w.At], w.Dig})
	}
	d.notes.writeWayOut(what, q.Start, found.Reached.Len(), 0, steps) // the search says itself how large the place is
	return found
}

// ---- doing it

// caughtAt is where the bot has not got out, so that it does not look for a way out before each trip.
type caughtAt struct {
	cell  geom.Cell
	until int
	avoid []path.Step // that it could not take, as long as it is caught; else each call would try the same ones again
}

// getOut when the bot is caught in a small place. It returns whether it is somewhere else now.
func getOut(j *bot.Job) bool { return getOutOf(j, mostPocket) }

// getOutOf a place with fewer cells than that, to where there are at least as many.
func getOutOf(j *bot.Job, size int) bool { return getOutBy(j, path.Query{Out: size}, false) }

// getOutBy a way that the query describes, with its Goals or Out. Who lives alone digs through earth and stone, others only
// where the bot has dug itself in.
func getOutBy(j *bot.Job, q path.Query, isItsHole bool) bool {
	b, start := j.Bot, standsOn(j.Bot)
	digger := func() digger {
		d := newDigger(b)
		d.isAlone = d.isAlone || isItsHole
		return d
	}
	last := bot.State[caughtAt](b)
	if !start.found || last.cell == start.cell && b.Ticks < last.until {
		return false
	}
	defer j.Doing("get out of %v", start.cell)()
	t, ticks := &Trip{avoid: last.avoid}, ticksToCut(b)
	last.avoid = nil // when they leave no way, the next call tries them again: the world can have changed
	for range mostWaysOut {
		here := standsOn(b)
		if !here.found {
			break
		}
		d, view := digger(), b.Grid.Freeze()
		d.logs = maps.Clone(d.logs)
		found := routine.Compute(j.Routine, func(ctx context.Context) path.Result {
			q.Start, q.Avoid = here.cell, t.avoid
			return d.wayOut(ctx, view, q, ticks)
		}).Result()
		if found.Outcome == path.Found && len(found.Way) == 1 { // it is not caught
			return here != start
		}
		if found.Outcome != path.Found {
			leavesLog.Msg("I cannot get out of here: %v after %d cells", found.Outcome, found.Reached.Len())
			break
		}
		if standsOn(b) != here {
			continue
		}
		leavesLog.Msg("get out from %v to %v, through %s", here.cell, found.Way[len(found.Way)-1], whatIsCut(view, found.Work))
		failed := routine.Try(func() {
			t.walkAndWork(j, func() *path.Hands { return digger().hands(ticks) }, found.Way, found.Work)
		})
		if failed == nil {
			last.avoid = nil
			break
		}
		leavesLog.Msg("%s", failed.Detail)
		last.avoid = t.avoid
		j.Tick() // whatever is wrong, the world can be another one then
	}
	if standsOn(b) == start {
		last.cell, last.until = start.cell, b.Ticks+caughtAnewTicks
		return false
	}
	return true
}

func whatIsCut(view *grid.View, work []path.Work) string {
	var kinds []string
	for _, w := range work {
		for _, cell := range w.Dig {
			kinds = append(kinds, view.At(cell).Name)
		}
	}
	if len(kinds) == 0 {
		return "nothing"
	}
	slices.Sort(kinds)
	return strings.Join(slices.Compact(kinds), " and ")
}
