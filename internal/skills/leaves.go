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
// jumps down from where it gets hurt, when that is better than all other ways, and places the earth and the rubble that it
// has: under its feet, or over a gap. See laying.go.
//
// A trip does this by itself when it has looked at everything that it can walk to, and what it looks for is not there.

var leavesLog = logbook.Log("LEAVES")

const (
	mostPocket      = 300 // cells. When it can walk to fewer, nobody has to ask whether it is caught
	mostWaysOut     = 5   // when something is in the way that it did not know
	ticksAround     = 8   // to turn to a block, to wait for the answer of the server and for the next one
	caughtAnewTicks = 200 // until it tries again to get out from the same cell
	fullBreath      = 300 // ticks
	breathingTicks  = 100 // until it has its breath again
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

// digger knows through what the bot may get out, as values for other threads. The rest of what its hands can do is in
// trade.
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

// trade is what the hands of the bot can do, with what it has. It does not change while the bot gets out of one place,
// apart from the blocks that it uses up.
type trade struct {
	ticks     map[int]float64 // to dig each kind of block that it may dig, on dry ground
	submerged float64         // the part of its speed that is left under water
	soil      *soil
	replaces  replaceable
}

func tradeOf(b *bot.Bot) *trade {
	return &trade{ticksToCut(b), b.Body.Attributes.SubmergedMiningSpeed, soilOf(b, nil, ""), replaceableBlocks(b)}
}

// ticksToDig a block of the kind, with looking at it and waiting for the server. Infinite when it is not worth it.
func (t *trade) ticksToDig(number int, how path.Stance) float64 {
	ticks, ok := t.ticks[number]
	if !ok {
		return math.Inf(1)
	}
	if how.UnderWater {
		ticks /= t.submerged
	}
	if how.Afloat {
		ticks *= slowerAfloat
	}
	switch {
	case !(ticks <= mostDigTicks):
		return math.Inf(1)
	case ticks <= 1: // the first click is enough
		return ticksAround
	}
	return math.Ceil(ticks) + ticksAround
}

// handsOf the bot as it is now, for a search or to look again before a block.
func handsOf(b *bot.Bot, t *trade) *path.Hands { return newDigger(b).hands(b, t) }

func (d digger) hands(b *bot.Bot, t *trade) *path.Hands {
	d.logs = maps.Clone(d.logs)
	h := &path.Hands{Rock: min(t.ticksToDig(stone.BlockID, path.Stance{}), mostDigTicks), Hurt: d.hurts, Breath: breathOf(b),
		Dig: func(view *grid.View, cell geom.Cell, how path.Stance) float64 {
			if !d.canCut(view, cell) {
				return math.Inf(1)
			}
			state := view.At(cell)
			if state == blocks.Unseen { // most of what is hidden is stone
				state = stone
			}
			return t.ticksToDig(state.BlockID, how)
		}}
	if _, count := toLay(b); count > 0 && d.isAlone {
		l := &layer{t.soil, t.replaces, placesOf(b).laidIn(b.Dimension.Name)}
		h.Put, h.PutFor, h.Blocks, h.MayPut = laidState, ticksToLay+ticksToGetAgain, count, l.mayLay
	}
	return h
}

// breathOf the bot, nil when it needs none.
func breathOf(b *bot.Bot) *path.Breath {
	for _, effect := range effectsForWater {
		if _, ok := b.Status.Effects[effect]; ok {
			return nil
		}
	}
	return &path.Breath{Now: b.Status.Air(), Full: fullBreath}
}

// ticksToCut each kind of block that a digger can cut, with the tools that the bot has now.
func ticksToCut(b *bot.Bot) map[int]float64 {
	out := map[int]float64{}
	for number := range gamedata.Blocks {
		kind := &gamedata.Blocks[number]
		if strings.HasSuffix(kind.Name, "_leaves") || isEarthOrStone(kind.Name) || b.IsInTag("block", "logs", number) {
			out[number] = ticksOnGround(b, blocks.Of(kind.FirstState))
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
func getOut(j *bot.Job) bool { return getOutOf(j, mostPocket, priceOfDangers) }

// getOutOf a place with fewer cells than that, to where there are at least as many. The price is that with which the bot
// walks: what it does not walk to for that does not count.
func getOutOf(j *bot.Job, size int, price func(*bot.Bot, *grid.View) func(from, to *path.Place) float64) bool {
	b := j.Bot
	last := bot.State[caughtAt](b)
	for waited := 0; !standsOn(b).found && waited < mostLandingTicks; waited++ { // the head of a swimmer goes up and down
		j.Tick()
	}
	start := standsOn(b)
	if !start.found || last.cell == start.cell && b.Ticks < last.until {
		return false
	}
	defer j.Doing("get out of %v", start.cell)()
	t, trade := &Trip{}, tradeOf(b)
	hands := func() *path.Hands { return handsOf(b, trade) }
	for range mostWaysOut {
		for waited := 0; waited < breathingTicks && !isUnderWater(b) && b.Status.Air() < fullBreath; waited++ {
			j.Tick()
		}
		here := standsOn(b)
		if !here.found {
			break
		}
		view := b.Grid.Freeze()
		query := path.Query{Start: here.cell, Out: size, Avoid: t.avoid, Hands: hands(), WalkPrice: price(b, view)}
		found := routine.Compute(j.Routine, func(ctx context.Context) path.Result { return path.Find(ctx, view, query) }).Result()
		if found.Outcome == path.Found && len(found.Way) == 1 { // it is not caught
			return here != start
		}
		if found.Outcome != path.Found {
			leavesLog.Msg("I cannot get out of here: %v after %d cells", found.Outcome, found.Reached.Len())
			break
		}
		if !isAt(b, here.cell) {
			j.Tick()
			continue
		}
		leavesLog.Msg("get out from %v to %v, through %s, with %d blocks of mine", here.cell, found.Way[len(found.Way)-1],
			whatIsCut(view, found.Work), blocksToPut(found.Work))
		failed := routine.Try(func() { t.walkAndWork(j, hands, found.Way, found.Work) })
		if failed == nil {
			break
		}
		leavesLog.Msg("%s", failed.Detail)
		j.Tick() // whatever is wrong, the world can be another one then
	}
	if isAt(b, start.cell) {
		*last = caughtAt{start.cell, b.Ticks + caughtAnewTicks}
		return false
	}
	return true
}

func blocksToPut(work []path.Work) (count int) {
	for _, w := range work {
		count += len(w.Put)
	}
	return count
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
