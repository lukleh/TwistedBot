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
// It cuts through leaves, but not through those that a player has placed, or that hold something, and through the logs
// of trees that it knows. When it lives alone it also digs through earth and stone as they are in nature. And then it
// jumps down from where it gets hurt, when that is better than all other ways.
//
// A trip does this by itself when it has found no way.

var leavesLog = logbook.Log("LEAVES")

const (
	mostPocket      = 300 // cells; who can get to more is not caught
	mostWaysOut     = 5   // when something is in the way that it did not know
	ticksAround     = 8   // to turn to a block, to wait for the answer of the server and for the next one
	caughtAnewTicks = 200 // until it tries again to get out from the same cell
)

var fallingEnds = []string{"sand", "gravel", "_powder", "anvil"}

// isEarth is whether the block is as it is in nature, and nothing comes in or falls down when it is gone. Water below it
// does not rise.
func isEarth(view *grid.View, cell geom.Cell) bool {
	if !isEarthOrStone(view.At(cell).Name) || endsWithAny(view.At(cell.Offset(0, 1, 0)).Name, fallingEnds) {
		return false
	}
	return !slices.ContainsFunc(normals[:], func(side geom.Cell) bool {
		state := view.At(cell.Add(side))
		return state == blocks.Unknown || state.FluidAmount > 0 && (side.Y >= 0 || !state.IsWater)
	})
}

// digger knows through what the bot may get out, as values for other threads.
type digger struct {
	logs    grid.Places[int] // of trees
	hanging []hanging
	isAlone bool
	hurts   int // points of health that a fall may cost
}

func newDigger(b *bot.Bot) digger {
	d := digger{logs: knownLogs(b), hanging: hangingAround(b), isAlone: isAlone(b)}
	if d.isAlone {
		d.hurts = int(healthOf(b) / 2)
	}
	return d
}

func (d digger) canCut(view *grid.View, cell geom.Cell) bool {
	state := view.At(cell)
	log, isLog := d.logs[cell]
	return (isGrownLeaf(state) || isLog && log == state.ID || d.isAlone && (isEarth(view, cell) || state == blocks.Unseen)) &&
		!isHeldBy(view, d.hanging, cell)
}

// hands for a search, with the ticks for each kind of block.
func (d digger) hands(ticks map[int]float64) *path.Hands {
	rock := ticks[stone.BlockID]
	return &path.Hands{Rock: min(rock, mostDigTicks), Hurt: d.hurts, Dig: func(view *grid.View, cell geom.Cell) float64 {
		if !d.canCut(view, cell) {
			return math.Inf(1)
		}
		state := view.At(cell)
		if state == blocks.Unseen { // most of what is hidden is stone
			return rock
		}
		if price, ok := ticks[state.BlockID]; ok {
			return price
		}
		return math.Inf(1)
	}}
}

// ticksToCut each kind of block that a digger can cut, with the tools that the bot has now.
func ticksToCut(b *bot.Bot) map[int]float64 {
	out := map[int]float64{}
	for number := range gamedata.Blocks {
		kind := &gamedata.Blocks[number]
		if strings.HasSuffix(kind.Name, "_leaves") || isEarthOrStone(kind.Name) || b.IsInTag("block", "logs", number) {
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
	t, ticks := &Trip{}, ticksToCut(b)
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
			break
		}
		leavesLog.Msg("%s", failed.Detail)
		j.Tick() // whatever is wrong, the world can be another one then
	}
	if standsOn(b) == start {
		*last = caughtAt{start.cell, b.Ticks + caughtAnewTicks}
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
