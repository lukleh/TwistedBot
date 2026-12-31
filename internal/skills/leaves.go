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
}

func newDigger(b *bot.Bot) digger {
	d := digger{logs: knownLogs(b), hanging: hangingAround(b), gives: replaceableBlocks(b), soil: soilOf(b, nil, ""), isAlone: isAlone(b)}
	if d.isAlone {
		d.hurts = int(healthOf(b) / 2)
	}
	return d
}

func (d digger) canCut(view *grid.View, cell geom.Cell) bool {
	if isHeldBy(view, d.hanging, cell) {
		return false
	}
	state := view.At(cell)
	log, isLog := d.logs[cell]
	return isGrownLeaf(state) || isLog && log == state.ID ||
		d.gives[state.BlockID] && !isNothing(state) && !state.IsHarmful && state.FluidAmount == 0 || d.isAlone && d.isEarth(view, cell)
}

// isEarth is whether the block is as it is in nature, or the bot has not seen it. Nothing comes in or falls down when it
// is gone, and it is not under the home of the bot.
func (d digger) isEarth(view *grid.View, cell geom.Cell) bool {
	if state := view.At(cell); state != blocks.Unseen && !isEarthOrStone(state.Name) ||
		endsWithAny(view.At(cell.Offset(0, 1, 0)).Name, fallingEnds) || d.soil.home != nil && d.soil.home.isPartOf(cell) {
		return false
	}
	return !slices.ContainsFunc(normals[:], func(side geom.Cell) bool {
		state := view.At(cell.Add(side))
		return state == blocks.Unknown || state.FluidAmount > 0
	})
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
	rock := ticks[stone.BlockID]
	return &path.Hands{Rock: min(rock, mostDigTicks), Hurt: d.hurts, Dig: func(view *grid.View, cell geom.Cell) float64 {
		if !d.canCut(view, cell) {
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
func getOutOf(j *bot.Job, size int) bool {
	b, start := j.Bot, standsOn(j.Bot)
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
		d, view := newDigger(b), b.Grid.Freeze()
		d.logs = maps.Clone(d.logs)
		query := path.Query{Start: here.cell, Out: size, Avoid: t.avoid, Hands: d.hands(ticks)}
		found := routine.Compute(j.Routine, func(ctx context.Context) path.Result { return path.Find(ctx, view, query) }).Result()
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
			t.walkAndWork(j, func() *path.Hands { return newDigger(b).hands(ticks) }, found.Way, found.Work)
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
