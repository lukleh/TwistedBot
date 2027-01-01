package skills

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

func (q *quarry) has(item string, count int) {
	slot := bot.FirstRowSlot
	for !q.Inventory.Slots[slot].IsEmpty() {
		slot++
	}
	q.Inventory.Slots[slot] = protocol.Stack{Item: protocol.ItemNamed(item), Count: count}
}

// ringOf open cells around the hole in which the bot begins, from so many blocks away on.
func ringOf(world *grid.Grid, from, wide, low, high int, block string) {
	to := from + wide - 1
	fill(world, from, low, -to, to, high, to, block)
	fill(world, -to, low, -to, -from, high, to, block)
	fill(world, -to, low, from, to, high, to, block)
	fill(world, -to, low, -to, to, high, -from, block)
}

// hideAll of the rock with its caves. When one is opened, all of it shows itself.
func (q *quarry) hideAll(low, high geom.Cell) {
	hidden := map[geom.Cell]int{}
	for x := low.X; x <= high.X; x++ {
		for y := low.Y; y <= high.Y; y++ {
			for z := low.Z; z <= high.Z; z++ {
				hidden[cellAt(x, y, z)] = q.Grid.At(cellAt(x, y, z)).ID
			}
		}
	}
	shows := func(from ...geom.Cell) {
		for len(from) > 0 {
			cell := from[0]
			from = from[1:]
			for _, side := range touching {
				beside := cell.Add(side)
				if state, ok := hidden[beside]; ok {
					delete(hidden, beside)
					if q.Grid.Change(beside, state); !q.Grid.At(beside).IsFull {
						from = append(from, beside)
					}
				}
			}
		}
	}
	shows(q.Body.Position.Cell())
	for cell := range hidden {
		q.Grid.Change(cell, blocks.UnseenID)
	}
	known := 0
	q.EachTick(func() {
		for ; known < len(q.broken); known++ {
			shows(q.broken[known].cell)
		}
	})
}

// Its tunnel comes to a hole. A player lays some of his stone over a narrow one and goes on, and not over lava or through a big
// cave.
func TestLaysAFloorOverAHole(t *testing.T) {
	t.Parallel()
	const from, bottom = 10, minesAt - 20
	for _, c := range []struct {
		name    string
		wide    int
		bottom  string
		crosses bool
	}{
		{"one block", 1, "", true}, {"as wide as it may be", mostFloors, "", true}, {"wider", mostFloors + 1, "", false},
		{"lava below", 2, "lava", false},
	} {
		q := inRockAt(t, minesAt, func(world *grid.Grid) {
			ringOf(world, from, c.wide, bottom, minesAt+1, "air")
			if c.bottom != "" {
				ringOf(world, from, c.wide, bottom+6, bottom+6, c.bottom)
			}
		}, "stone_pickaxe", "stone_pickaxe", "stone_pickaxe")
		q.hideAll(cellAt(-40, bottom-1, -40), cellAt(40, minesAt+7, 40))
		q.has("dirt", 9)
		lowest, laid := q.Body.Position.Y, 0
		q.EachTick(func() { lowest = min(lowest, q.Body.Position.Y) })
		q.looksFor("raw_iron", 3, 20000)
		for _, cell := range placesOf(q.Bot).laid[overworld] {
			if laid++; cell.Y != minesAt-1 || !q.Grid.At(cell).IsFull {
				t.Error(c.name, "it has laid", cell)
			}
		}
		far := 0
		for _, l := range q.levels() {
			far = max(far, abs(l.to.X), abs(l.to.Z))
		}
		if c.crosses && (laid < c.wide || far < from+c.wide+5) || !c.crosses && (laid > 0 || far >= from+c.wide) {
			t.Errorf("%s: %d blocks laid, %d blocks far, %v", c.name, laid, far, q.levels())
		}
		if c.crosses && lowest < minesAt-0.1 {
			t.Error(c.name, "it fell to", lowest)
		}
		q.comesUp(cellAt(0, minesAt, 0))
	}
}

// Its stairs break into a low cave, and lead down to the ground of it.
func TestStairsGoOnInACave(t *testing.T) {
	t.Parallel()
	const top = 30
	q := inRockAt(t, top, func(world *grid.Grid) { fill(world, -25, 21, -25, 25, 23, 25, "air") },
		"stone_pickaxe", "stone_pickaxe", "stone_pickaxe")
	q.hideAll(cellAt(-40, 0, -40), cellAt(40, 40, 40))
	q.has("dirt", 9)
	lowest := 99.0
	q.EachTick(func() { lowest = min(lowest, q.Body.Position.Y) })
	q.looksFor("raw_iron", 3, 20000)
	if laid := placesOf(q.Bot).laid[overworld]; len(laid) == 0 || lowest > 21 {
		t.Error("it has laid", laid, "and been down to", lowest, placesOf(q.Bot).mines)
	}
	q.comesUp(cellAt(0, top, 0))
}

// With an order of a player it places nothing in his world.
func TestWhereItLaysAFloor(t *testing.T) {
	step := digStep{cellAt(2, minesAt, 0), cellAt(3, minesAt, 0)}
	under := step.to.Offset(0, -1, 0)
	for _, c := range []struct {
		name   string
		wide   int
		blocks int
		alone  bool
		change func(world *grid.Grid)
		want   bool
	}{
		{"a hole", 2, 9, true, asItIs, true},
		{"with an order", 2, 9, false, asItIs, false},
		{"without blocks", 2, 0, true, asItIs, false},
		{"with too few", 2, 1, true, asItIs, false},
		{"too wide", mostFloors + 1, 9, true, asItIs, false},
		{"the end of a bridge that is too long", 2, 9, true, func(world *grid.Grid) { fill(world, 0, minesAt-4, 0, 2, minesAt-2, 0, "air") }, false},
		{"lava below", 2, 9, true, func(world *grid.Grid) { testworld.Put(world, cellAt(3, minesAt-5, 0), "lava") }, false},
		{"water beside it", 2, 9, true, func(world *grid.Grid) { testworld.Put(world, under.Offset(0, 0, 1), "water") }, false},
		{"a way below it", 2, 9, true, func(world *grid.Grid) {
			fill(world, 3, minesAt-2, -9, 3, minesAt-1, 9, "air")
			fill(world, 3, minesAt-5, 0, 4, minesAt-3, 0, "stone")
		}, false},
		{"a dip that it can step over", 1, 9, true, func(world *grid.Grid) { fill(world, 3, minesAt-5, 0, 3, minesAt-2, 0, "stone") }, true},
		{"under the open sky", 2, 9, true, func(world *grid.Grid) { fill(world, -9, minesAt, -9, 9, 47, 9, "air") }, false},
	} {
		q := inRockAt(t, minesAt, func(world *grid.Grid) {
			fill(world, 1, minesAt, 0, 2, minesAt+1, 0, "air")
			fill(world, 3, minesAt-5, 0, 2+c.wide, minesAt+1, 0, "air")
			c.change(world)
		}, "stone_pickaxe")
		if c.blocks > 0 {
			q.has("cobblestone", c.blocks)
		}
		if c.alone {
			q.Jobs.Give(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) { j.Wait(99) }})
			q.tick()
		}
		_, from := newGround(q.Bot, "raw_iron")
		if _, no := from.(*groundSource).soilToDig(&q.Grid.View).toDig(step); no.isAllowed() != c.want {
			t.Errorf("%s: %v at %v", c.name, no, no.at)
		}
		if !c.want {
			continue
		}
		soil := from.(*groundSource).soilToDig(&q.Grid.View)
		if soil.lowest = step.to.Y; soil.whyNotLay(step).isAllowed() {
			t.Error(c.name, "it lays one where it must not dig because of the bottom of the world")
		}
		testworld.Put(q.Grid, under.Offset(-1, 0, 0), "furnace")
		placesOf(q.Bot).hasPlaced(q.Bot, under.Offset(-1, 0, 0))
		if from.(*groundSource).soilToDig(&q.Grid.View).whyNotLay(step).isAllowed() {
			t.Error(c.name, "it lays one over the place beside its furnace")
		}
	}
}
