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
// lives alone it also digs through earth and stone, and through the rubble that it has placed itself, and goes a long way
// around those beside which somebody has built. And then it jumps down from where it gets hurt, when that is better than
// all other ways, and places the earth and the rubble that it has: under its feet, or over a gap. See laying.go.
//
// A trip does this by itself when it has looked at everything that it can walk to, and what it looks for is not there.

var leavesLog = logbook.Log("LEAVES")

const (
	mostPocket  = 300 // cells. When it can walk to fewer, nobody has to ask whether it is caught
	mostWaysOut = 5   // when something is in the way that it did not know
	ticksAround = 8   // to turn to a block, to wait for the answer of the server and for the next one
	// Rather so much longer, for each block, than to dig where somebody has built. Not never: else it would stay for ever
	// in a place where they have built on all sides.
	ticksAroundBuilt = 600
	caughtAnewTicks  = 200 // until it tries again to get out from the same cell
	fullBreath       = 300 // ticks
	breathingTicks   = 100 // until it has its breath again
)

var fallingEnds = []string{"sand", "gravel", "_powder", "anvil"}

// isEarth is whether the block is as it is in nature, and nothing comes in or falls down when it is gone. Water below it
// does not rise.
func isEarth(view *grid.View, cell geom.Cell) bool { return whyNoEarth(view, cell).isAllowed() }

func whyNoEarth(view *grid.View, cell geom.Cell) noDig {
	if !isEarthOrStone(view.At(cell).Name) {
		return noDig{why: "the bot does not dig through this", at: cell}
	}
	return whyUnsafe(view, cell)
}

func whyUnsafe(view *grid.View, cell geom.Cell) noDig {
	if above := cell.Offset(0, 1, 0); endsWithAny(view.At(above).Name, fallingEnds) {
		return noDig{why: "this would fall down", at: above}
	}
	for _, side := range normals {
		if state := view.At(cell.Add(side)); state == blocks.Unknown {
			return noDig{why: "what is beside it has not come from the server", at: cell.Add(side)}
		} else if state.FluidAmount > 0 && (side.Y >= 0 || !state.IsWater) {
			return noDig{why: "this would flow in", at: cell.Add(side)}
		}
	}
	return noDig{}
}

// digger knows through what the bot may get out, as values for other threads. The rest of what its hands can do is in
// trade.
type digger struct {
	*layer                     // what is there by nature, and what the bot itself has placed
	logs    grid.Places[int]   // of trees
	held    []hanging          // what hangs on other blocks
	walls   map[geom.Cell]bool // of its home, in which a tree can be
	isAlone bool
	hurts   int // points of health that a fall may cost

	notes *digNotes // of a search, nil when there is no debug log
}

func newDigger(b *bot.Bot, t *trade) digger {
	d := digger{layer: layerOf(b, t), logs: knownLogs(b), held: hangingAround(b), walls: ownWalls(b), isAlone: isAlone(b)}
	if d.isAlone {
		d.hurts = int(healthOf(b) / 2)
	}
	return d
}

func (d digger) canCut(view *grid.View, cell geom.Cell) bool {
	return d.whyNotCut(view, cell).isAllowed()
}

func (d digger) whyNotCut(view *grid.View, cell geom.Cell) noDig {
	if isHeldBy(view, d.held, cell) {
		return noDig{why: "something hangs on it", at: cell}
	}
	if d.walls[cell] {
		return noDig{why: "it is a part of the home of the bot", at: cell}
	}
	state := view.At(cell)
	if log, isLog := d.logs[cell]; isGrownLeaf(state) || isLog && log == state.ID ||
		d.replaces[state.BlockID] && !isNothing(state) && !state.IsHarmful && state.FluidAmount == 0 {
		return noDig{}
	}
	if !d.isAlone {
		return noDig{why: "it cuts only plants, leaves and trees that it knows while it has an order", at: cell}
	}
	if d.home != nil && d.home.isPartOf(cell) {
		return noDig{why: "it is a part of the home of the bot, or right under it", at: cell}
	}
	if state == blocks.Unseen || d.hasLaid(view, cell) { // what it has not seen is mostly stone
		return whyUnsafe(view, cell)
	}
	return whyNoEarth(view, cell)
}

// ticksAround what somebody has built, which stands on the ground beside it. From below, the floor of a house is only earth
// with planks on it, and the ground before its door is only earth.
func (d digger) ticksAround(view *grid.View, cell geom.Cell) float64 {
	if state := view.At(cell); (state == blocks.Unseen || isRubble(state.Name)) && d.isBesideBuilt(view, cell, false) {
		return ticksAroundBuilt
	}
	return 0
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
func handsOf(b *bot.Bot, t *trade) *path.Hands { return newDigger(b, t).hands(b, t) }

func (d digger) hands(b *bot.Bot, t *trade) *path.Hands {
	d.logs = maps.Clone(d.logs)
	noted := map[geom.Cell]bool{}
	h := &path.Hands{Rock: min(t.ticksToDig(stone.BlockID, path.Stance{}), mostDigTicks), Hurt: d.hurts, Breath: breathOf(b),
		Dig: func(view *grid.View, cell geom.Cell, how path.Stance) float64 {
			if no := d.whyNotCut(view, cell); !no.isAllowed() {
				if d.notes != nil && !noted[cell] { // the search asks more than once
					noted[cell] = true
					d.notes.add(view, cell, cell, no)
				}
				return math.Inf(1)
			}
			state := view.At(cell)
			if state == blocks.Unseen {
				state = stone
			}
			return t.ticksToDig(state.BlockID, how) + d.ticksAround(view, cell)
		}}
	if _, count := toLay(b); count > 0 && d.isAlone {
		h.Put, h.PutFor, h.Blocks, h.MayPut = laidState, ticksToLay+ticksToGetAgain, count, d.mayLay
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
		if strings.HasSuffix(kind.Name, "_leaves") || isRubble(kind.Name) || b.IsInTag("block", "logs", number) ||
			b.IsInTag("block", "replaceable", number) {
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
	avoid []path.Step // that it could not take, as long as it is caught; else each call would try the same ones again
}

// priceRule is a price for the bot as it is now, with why it is infinite.
type priceRule func(*bot.Bot, *grid.View) (price func(from, to *path.Place) float64, forbids func(from, to *path.Place) string)

// getOut when the bot is caught in a small place. It returns whether it is somewhere else now.
func getOut(j *bot.Job) bool { return getOutOf(j, mostPocket, priceOfDangers) }

// getOutOf a place with fewer cells than that, to where there are at least as many.
func getOutOf(j *bot.Job, size int, price priceRule) bool {
	return getOutBy(j, path.Query{Out: size}, price, false, math.Inf(1))
}

// getOutBy a way that the query describes, with its Goals or Out. The price is that with which the bot walks: what it does
// not walk to for that does not count. Who lives alone digs through earth and stone, others only where the bot has dug
// itself in. A way that costs more than so many blocks it does not take.
func getOutBy(j *bot.Job, query path.Query, price priceRule, isItsHole bool, most float64) bool {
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
	t, trade := &Trip{avoid: last.avoid}, tradeOf(b)
	last.avoid = nil // when they leave no way, the next call tries them again: the world can have changed
	digger := func() digger {
		d := newDigger(b, trade)
		d.isAlone = d.isAlone || isItsHole
		return d
	}
	for range mostWaysOut {
		for waited := 0; waited < breathingTicks && !isUnderWater(b) && b.Status.Air() < fullBreath; waited++ {
			j.Tick()
		}
		here := standsOn(b)
		if !here.found {
			break
		}
		view := b.Grid.Freeze()
		d := digger()
		d.notes = newDigNotes()
		query.Start, query.Avoid, query.Hands, query.For = here.cell, t.avoids(b), d.hands(b, trade), "to get out"
		query.WalkPrice, _ = price(b, view)
		t.price = query.WalkPrice
		found := routine.Compute(j.Routine, func(ctx context.Context) path.Result { return d.wayOut(ctx, view, query) }).Result()
		if found.Outcome == path.Found && len(found.Way) == 1 { // it is not caught
			return here != start
		}
		if found.Outcome != path.Found {
			leavesLog.Msg("I cannot get out of here: %v after %d cells", found.Outcome, found.Reached.Len())
			break
		}
		if found.Cost-perilsOf(b, view).priceOf(found.Way) > most { // it is no longer because the bot has died there
			break
		}
		if !isAt(b, here.cell) {
			j.Tick()
			continue
		}
		if j.IsAtWork() && leavesTheGroundAtNight(b, found.Way) { // it begins nothing that it must not finish
			leavesLog.Msg("the way out leads over the open ground, and it is night")
			break
		}
		leavesLog.Msg("get out from %v to %v, through %s, with %d blocks of mine", here.cell, found.Way[len(found.Way)-1],
			whatIsCut(view, found.Work), blocksToPut(found.Work))
		failed := routine.Try(func() {
			t.walkAndWork(j, func() *path.Hands { return digger().hands(b, trade) }, found.Way, found.Work)
		})
		if failed == nil {
			last.avoid = nil
			break
		}
		leavesLog.Msg("%s", failed.Detail)
		last.avoid = t.avoid
		j.Tick() // whatever is wrong, the world can be another one then
	}
	if isAt(b, start.cell) {
		if !math.IsInf(most, 1) { // there can be a dearer one, or one to somewhere else
			return false
		}
		last.cell, last.until = start.cell, b.Ticks+caughtAnewTicks
		return false
	}
	return true
}

// wayOut also writes to the debug log what it must not dig.
func (d digger) wayOut(ctx context.Context, view *grid.View, query path.Query) path.Result {
	found := path.Find(ctx, view, query)
	if d.notes != nil {
		var steps []dugStep
		for _, w := range found.Work {
			steps = append(steps, dugStep{found.Way[w.At], w.Dig})
		}
		d.notes.writeWayOut("a way out of the pit or the tree", query.Start, found.Reached.Len(), found.Pocket, steps)
	}
	return found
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
