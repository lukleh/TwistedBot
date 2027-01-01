package skills

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/sight"
)

// Getting any item that falls out of a block that the bot has seen: flowers, seeds of grass, flint of gravel, ripe crops,
// glowstone. What gives it and with which tool is in the data of the game, see drops.go, and what it leaves alone is in
// sparing.go. Logs, and what stairs and tunnels are dug for, have code of their own.

const (
	farthestDig = 128 // blocks
	nearHole    = 4   // blocks

	mostLookTicks = 10
)

// anyBlocks is the source of one item.
type anyBlocks struct {
	b       *bot.Bot
	item    string
	cells   []geom.Cell // to dig, as they were when the bot has looked
	found   blocksFound // the last time
	why     noDig       // of one that it must not dig
	holes   []geom.Cell // into which something has fallen that it does not get
	hasRoom bool
	noTool  bool // it sees some, and has nothing with which the item falls out of them
}

// isDugOut is whether the item falls out of any block.
func isDugOut(item string) bool {
	t, isItem := know.Named("item:" + item)
	return isItem && slices.ContainsFunc(know.To(t), func(w *know.Way) bool { return getsBy(w, item) })
}

// canDigFor is whether the bot can do the way when it sees such a block and has the tool.
func canDigFor(w *know.Way) bool {
	return slices.ContainsFunc(w.Gives, func(g know.Gift) bool { return getsBy(w, nameOf(g.Thing)) })
}

// getsBy is whether it does the way for that item. It asks as sourceOf does, because what has code of its own comes only
// out of the blocks that this code looks for: dirt not out of podzol, and wool not out of blocks at all.
func getsBy(w *know.Way, item string) bool {
	return fallsOut(w) && givesAny(w, "item:"+item) && slices.ContainsFunc(dugBlocks(w), func(block string) bool {
		name, _, _ := strings.Cut(block, "{")
		switch ripe, doesRipen := ripens()[name]; {
		case isCaught(item):
			return false
		case isMined(item):
			return slices.Contains(minedItems[item].from, name)
		case isPlainLog(item):
			return isPlainLog(name)
		case doesRipen:
			return block == ripe
		}
		return name == block || strings.Contains(block, "=") // of a pot nobody sees from which sherds it is
	})
}

func newAnyBlocks(b *bot.Bot, item string) (wanted, source) {
	isItem := func(stack protocol.Stack) bool { return stack.Name() == item }
	return wanted{name: item, where: "blocks", isItem: isItem}, &anyBlocks{b: b, item: item}
}

// tool for the block, when the item falls out of it with something that the bot has, and nothing bad comes with it.
func (a *anyBlocks) tool(cell geom.Cell) (inHand, bool) {
	state := a.b.Grid.At(cell)
	return fastest(a.b, state, func(stack protocol.Stack) bool {
		return gives(a.b, state, stack, a.item) && leavesBehind(a.b, cell, stack) == ""
	})
}

func (a *anyBlocks) isGivenUp(cell geom.Cell) bool { return a.b.Ticks < givenUpBy(a.b).cells[cell] }

func (a *anyBlocks) nearest(j *bot.Job, lying map[string]int) (at geom.Vec, ok bool) {
	b := a.b
	if a.hasRoom = hasRoomFor(b, protocol.ItemNamed(a.item), lying); !a.hasRoom {
		return at, false
	}
	a.cells = a.left(b.Grid.Freeze())
	if len(a.cells) == 0 {
		a.look(j)
	}
	if len(a.cells) == 0 {
		return at, false
	}
	return middleOf(a.cells[0]), true
}

// left are those that are still right, the nearest first. Each block that is gone can change what may be dug beside it.
func (a *anyBlocks) left(view *grid.View) []geom.Cell {
	eyes, spares := a.b.Body.Eyes(), sparingOf(a.b)
	out := slices.DeleteFunc(slices.Clone(a.cells), func(cell geom.Cell) bool {
		_, ok := a.tool(cell)
		return !ok || a.isGivenUp(cell) || spares.spares(view, cell) || !a.whyNot(view, cell).isAllowed()
	})
	slices.SortStableFunc(out, func(x, y geom.Cell) int {
		return cmp.Compare(middleOf(x).Distance(eyes), middleOf(y).Distance(eyes))
	})
	return out
}

func (a *anyBlocks) look(j *bot.Job) {
	isSource := map[string]bool{}
	for name := range digWays() {
		isSource[name] = slices.ContainsFunc(digWays()[name], func(w *know.Way) bool { return givesAny(w, "item:"+a.item) })
	}
	hands := []protocol.Stack{{}}
	for _, slot := range a.b.Inventory.Occupied() {
		hands = append(hands, a.b.Inventory.Slots[slot])
	}
	givenUp := map[geom.Cell]bool{}
	for cell := range givenUpBy(a.b).cells {
		givenUp[cell] = a.isGivenUp(cell)
	}
	want := blocksWanted{
		isRight: func(state *blocks.State) bool {
			return isSource[state.Name] && slices.ContainsFunc(hands, func(stack protocol.Stack) bool { return gives(a.b, state, stack, a.item) })
		},
		find:   func(_ *blocks.State, cell geom.Cell) finder { return onBlock(cell) },
		spares: sparingOf(a.b).spares,
		may: func(view *grid.View, cell geom.Cell) bool {
			why := a.whyNot(view, cell)
			if !why.isAllowed() {
				a.why = why
			}
			return !givenUp[cell] && why.isAllowed()
		},
	}
	for _, want.far = range []float64{farthestTarget, farthestDig} { // of stone, say, there are millions farther away
		a.why = noDig{}
		if a.found = nearestBlocks(j, want); len(a.found.near) > 0 {
			break
		}
	}
	if a.noTool = false; !a.found.isAny && !a.found.isSpared {
		a.noTool = nearestBlocks(j, blocksWanted{far: farthestDig, isRight: func(state *blocks.State) bool {
			return slices.ContainsFunc(waysFor(state), func(w *know.Way) bool { return givesAny(w, "item:"+a.item) })
		}}).isAny
	}
	a.cells = slices.DeleteFunc(a.found.near, func(cell geom.Cell) bool { _, ok := a.tool(cell); return !ok })
}

// whyNot is whyNotTake, and what this order has learned: where something has just fallen into a hole that nobody saw, it
// does not lose the next one in the same way.
func (a *anyBlocks) whyNot(view *grid.View, cell geom.Cell) noDig {
	isNear := func(hole geom.Cell) bool { return hole.Distance(cell) <= nearHole }
	if view.At(cell.Offset(0, -1, 0)) == blocks.Unseen && slices.ContainsFunc(a.holes, isNear) {
		return noDig{why: "there can be a hole below, as beside it", at: cell}
	}
	return whyNotTake(view, cell)
}

// whyNotTake is why the bot could not take the block out of its place without harm, or would not get what falls.
func whyNotTake(view *grid.View, cell geom.Cell) noDig {
	state := view.At(cell)
	switch {
	case state.Property("half") == "upper":
		return noDig{why: "it takes the lower half", at: cell}
	case isUnripe(state):
		return noDig{why: "it is not ripe yet", at: cell}
	case isRoot(view, cell):
		return noDig{why: "the lowest part stays, to grow again", at: cell}
	case state.FluidAmount == 0:
		if why := whyUnsafe(view, cell); !why.isAllowed() {
			return why
		}
		// It falls beside the rest of a cactus. What hurts there is gone then. Most of what lies under the ground nobody has
		// seen, and it is stone there as far as the bot knows.
		if below := view.At(cell.Offset(0, -1, 0)); below.Name != state.Name && below != blocks.Unseen {
			if after := view.With(map[geom.Cell]*blocks.State{cell: blocks.Air}); isLost(after, cell) {
				return noDig{why: "what falls out would be lost", at: cell}
			}
		}
	case !state.IsWater || slices.ContainsFunc(touching[:], func(side geom.Cell) bool { return view.At(cell.Add(side)).IsLava }):
		return noDig{why: "there is lava", at: cell}
	}
	if len(state.Collision) > 0 && closesAWay(view, []geom.Cell{cell}) {
		return noDig{why: "there would be no way any more", at: cell}
	}
	return noDig{}
}

// isLost is whether the bot would not get what falls from there, when the block is gone. What falls on water swims, and the
// bot gets it from a shore as high as that.
func isLost(view *grid.View, cell geom.Cell) bool {
	if view.At(cell.Offset(0, -1, 0)).IsSource() && view.At(cell.Offset(0, -1, 0)).IsWater {
		from := cellsToPickUpFrom(view, cell.Vec().Offset(0.5, -0.1, 0.5))
		return !slices.ContainsFunc(from, func(c geom.Cell) bool { return c.Y >= cell.Y })
	}
	_, ok := whereItLands(view, cell)
	return !ok
}

// ripens is how a plant is when it is ripe, such as "wheat{age=7}" for "wheat", of those that grow to that by themselves.
var ripens = sync.OnceValue(func() map[string]string {
	out := map[string]string{}
	for _, name := range know.Things() {
		ripe, isBlock := strings.CutPrefix(name, "block:")
		plain, _, hasState := strings.Cut(ripe, "{")
		if isBlock && hasState && slices.ContainsFunc(know.To(named(name)), func(w *know.Way) bool {
			return w.Action.String() == "wait" && len(w.Needs) == 1 && needsAny(w, "block:"+plain)
		}) {
			out[plain] = ripe
		}
	}
	return out
})

// isUnripe is whether the plant still grows, and gives more later.
func isUnripe(state *blocks.State) bool {
	ripe, ok := ripens()[state.Name]
	return ok && !isState(state, ripe)
}

// growsUp are the plants that get higher on their own root. The data says only that they grow, as it says of mushrooms,
// which come up beside each other. [the blocks with randomTick that set one above themselves]
var growsUp = []string{"sugar_cane", "cactus", "bamboo", "kelp", "twisting_vines"}

// isRoot is whether it is the lowest part of such a plant, also when nothing else is left of it: that stays, and grows.
func isRoot(view *grid.View, cell geom.Cell) bool {
	plant := func(cell geom.Cell) string { return strings.TrimSuffix(view.At(cell).Name, "_plant") } // "kelp_plant" is below "kelp"
	return slices.Contains(growsUp, plant(cell)) && plant(cell.Offset(0, -1, 0)) != plant(cell)
}

func (a *anyBlocks) get(j *bot.Job) (falls int, ok bool) {
	b, cell := a.b, a.cells[0]
	state, find, hold := b.Grid.At(cell), onBlock(cell), protocol.Stack{}
	failed := routine.Try(func() {
		again(j, func() {
			if b.Grid.At(cell).BlockID != state.BlockID {
				routine.Fail(routine.NotFound, "%s at %v is not there any more", state.Name, cell)
			}
			keepOut := []geom.Cell{}
			if len(state.Collision) > 0 { // what it stands on
				keepOut = append(keepOut, cell.Offset(0, 1, 0))
			}
			reach(j, cell, find, keepOut...)
			chosen, ok := find(&b.Grid.View, b.Body.Eyes())
			if !ok {
				routine.Fail(routine.Moved, "it cannot be reached from here any more")
			}
			tool, ok := a.tool(cell)
			if !ok {
				routine.Fail(routine.NotFound, "%s does not fall out of %s any more", a.item, state.Name)
			}
			digWith(j, &tool, cell, chosen.point, always)
			hold = b.Inventory.Held()
		})
	})
	if failed != nil {
		switch failed.Reason {
		case routine.NoPath, routine.NotFound, routine.Blocked, routine.Moved, routine.Refused:
			diggingLog.Msg("I leave %s at %v: %s", state.Name, cell, failed.Detail)
			givenUpBy(b).cells[cell] = b.Ticks + givenUpTicks
			return 0, false
		}
		panic(failed)
	}
	for _, w := range dropsOf(b, state, hold) {
		for _, g := range w.Gives {
			if g.Thing.String() == "item:"+a.item && g.Chance == 1 {
				falls = int(math.Floor(g.Mean))
			}
		}
	}
	lookInto(j, cell, falls > 0)
	below := b.Grid.At(cell.Offset(0, -1, 0)) // the rest of a cactus is no hole
	if state.FluidAmount == 0 && below != blocks.Unseen && below.Name != state.Name && isLost(&b.Grid.View, cell) {
		diggingLog.Msg("there is a hole below %v, and what has fallen is lost", cell)
		a.holes = append(a.holes, cell)
	}
	return falls, true
}

// lookInto the hole where the block was, when the edge hides its ground: the bot would not know that something lies there.
// What is there it picks up in the same way. When something has fallen for sure and it sees none, that lies in a corner.
func lookInto(j *bot.Job, cell geom.Cell, isSure bool) {
	view, below := &j.Bot.Grid.View, cell.Offset(0, -1, 0)
	defer j.Doing("look where %v was", cell)()
	goTo := func(at geom.Vec) { (&Trip{Goals: cellsToPickUpFrom(view, at), Return: path.ByAnyWay}).Go(j) }
	failed := routine.Try(func() {
		if view.At(below) == blocks.Unseen { // from the edge it sees the ground
			goTo(cell.Vec().Offset(0.5, 1, 0.5))
			j.Until(func() bool { return view.At(below) != blocks.Unseen }, mostLookTicks, routine.NotFound, "I do not see the ground there")
		}
		at, ok := whereItLands(view, cell)
		isItem := func(e *bot.Entity) bool { return e.Name == "item" }
		if ok && (!sight.IsInSight(view, j.Bot.Body.Eyes(), at.Offset(0, 0.2, 0)) ||
			isSure && !slices.ContainsFunc(j.Bot.Entities.Near(at, 1.5), isItem)) {
			goTo(at)
		}
	})
	if failed != nil {
		if failed.Reason == routine.Danger {
			panic(failed)
		}
		diggingLog.Msg("I do not see what has fallen at %v: %s", cell, failed.Detail)
	}
}

func (a *anyBlocks) pickUp(j *bot.Job, drop *bot.Entity) { pickUp(j, drop, nil) }

func (a *anyBlocks) moved() {
	clear(givenUpBy(a.b).cells)
	a.cells = nil
}

func (a *anyBlocks) whyNoMore() (routine.Reason, string) {
	switch {
	case !a.hasRoom:
		return routine.Refused, "no room for more " + inWords(a.item)
	case a.noTool:
		return routine.Missing, "no tool with which " + inWords(a.item) + " falls out of the blocks that I see"
	case a.found.isAny && !a.why.isAllowed():
		return routine.NoPath, fmt.Sprintf("must not dig the other blocks with %s: %s at %v", inWords(a.item), a.why.why, a.why.at)
	case a.found.isAny:
		return routine.NoPath, "cannot get to the other blocks with " + inWords(a.item)
	case a.found.isSpared:
		return routine.NotFound, "see blocks with " + inWords(a.item) + " only where somebody has built"
	}
	why := "see no more blocks with " + inWords(a.item)
	if len(a.holes) > 0 {
		why += fmt.Sprintf(". Something fell into a hole at %v", a.holes[0])
	}
	return routine.NotFound, why
}
