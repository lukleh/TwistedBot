package skills

import (
	"context"
	"math"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// aTunnel leads through earth from x 0 to the open land at x 7, with rock around that nobody can dig.
func aTunnel() *grid.Grid {
	world := testworld.Flat()
	box(world, -2, 0, -2, 6, 5, 2, "obsidian")
	box(world, 0, 1, 0, 6, 2, 0, "dirt")
	box(world, 0, 1, 0, 1, 2, 0, "air")
	return world
}

// alone runs it as a part of living alone.
func (y *yard) alone(run func(j *bot.Job)) {
	y.Jobs.Give(bot.Order{Skill: liveAlone, Title: liveAlone, Run: run})
}

func earthIn(world *grid.Grid) (count int) {
	for x := 0; x <= 6; x++ {
		for up := 1; up <= 2; up++ {
			if world.At(geom.Cell{X: x, Y: up}).Name == "dirt" {
				count++
			}
		}
	}
	return count
}

// Something is in the way at the far end when the search has ended. The bot has not touched the first block then.
func TestBreaksNothingWhenTheWorldHasChanged(t *testing.T) {
	for name, change := range map[string]func(*grid.Grid){
		"nothing": func(*grid.Grid) {},
		"a wall":  func(world *grid.Grid) { box(world, 6, 2, 0, 6, 2, 0, "obsidian") },
		"water":   func(world *grid.Grid) { box(world, 6, 3, 0, 6, 3, 0, "water") },
	} {
		world := aTunnel()
		y := newYard(t, world, home0, at(20.5, 1, 0.5))
		trip, isDone := &Trip{}, false
		var failed *routine.Failed
		y.alone(func(j *bot.Job) {
			hands := func() *path.Hands { return handsOf(j.Bot, tradeOf(j.Bot)) }
			q := path.Query{Start: standsOn(j.Bot).cell, Out: mostPocket, Hands: hands()}
			found := path.Find(context.Background(), j.Bot.Grid.Freeze(), q)
			change(world)
			failed = routine.Try(func() { trip.walkAndWork(j, hands, found.Way, found.Work) })
			isDone = true
			j.Wait(1000)
		})
		y.until(func() bool { return isDone }, 3000)
		if name == "nothing" {
			if failed != nil || earthIn(world) != 0 || y.Body.Position.X < 7 {
				t.Error(failed, earthIn(world), y.Body.Position)
			}
			continue
		}
		if failed == nil || failed.Reason != routine.Blocked || earthIn(world) < 9 || len(trip.avoid) != 1 {
			t.Errorf("%s: %v, %d blocks are left, it avoids %v", name, failed, earthIn(world), trip.avoid)
		}
	}
}

// Water comes over a block while the bot digs that one, or the one before it. It leaves the block and goes out at the
// other side.
func TestFindsAnotherWayOutWhenThisOneIsNotSafe(t *testing.T) {
	for wet := 2; wet <= 3; wet++ {
		world := aTunnel()
		box(world, -6, 0, -2, -3, 5, 2, "obsidian")
		box(world, -6, 1, 0, -1, 2, 0, "dirt") // the longer one
		y := newYard(t, world, home0, at(20.5, 1, 0.5))
		block := geom.Cell{X: wet, Y: 2}
		y.eachTick = func() {
			if y.digging != nil && y.digging.X == 2 {
				box(world, wet, 3, 0, wet, 3, 0, "water")
			}
		}
		y.alone(func(j *bot.Job) { getOut(j); j.Wait(5000) })
		y.until(func() bool { return y.Body.Position.X < -6.5 }, 6000)
		if !world.At(block.Offset(0, 1, 0)).IsWater || world.At(block).IsAir {
			t.Error("it has let the water in at", block)
		}
	}
}

// It digs through the wall at the edge of a cliff, five blocks high. When that is open, there is lava below.
func TestDoesNotJumpBeforeItHasLookedAgain(t *testing.T) {
	for _, isLava := range []bool{false, true} {
		world := testworld.New(2, "obsidian")
		box(world, -3, 1, -3, 0, 9, 3, "obsidian")
		box(world, 0, 6, 0, 0, 7, 0, "dirt")
		box(world, -1, 6, 0, -1, 7, 0, "air")
		box(world, 0, 1, 0, 0, 5, 0, "air")
		y := newYard(t, world, at(-0.5, 6, 0.5), at(20.5, 1, 0.5))
		y.eachTick = func() {
			if isLava && world.At(geom.Cell{Y: 6}).IsAir {
				box(world, 0, 1, 0, 0, 1, 0, "lava")
			}
		}
		isDone, isOut := false, false
		y.alone(func(j *bot.Job) { isOut = getOut(j); isDone = true; j.Wait(1000) })
		y.until(func() bool { return isDone }, 3000)
		if isOut == isLava || y.Body.Position.Y > 1 != isLava || !world.At(geom.Cell{Y: 7}).IsAir {
			t.Errorf("lava %v: out %v at %v", isLava, isOut, y.Body.Position)
		}
	}
}

// The bot knows the land from before, and nothing of the rock around its cave. On the straight way up is lava, and behind
// a wall another cave without a floor.
func TestGetsOutOfACaveInRockThatItHasNotSeen(t *testing.T) {
	world := testworld.New(2, "stone")
	box(world, -30, 1, -30, 30, 15, 30, "stone")
	box(world, 0, 4, 0, 3, 6, 3, "air")
	box(world, 5, 1, -1, 7, 9, 4, "air")
	box(world, -4, 8, -3, 2, 9, 6, "lava")
	y := newYard(t, testworld.Flat(), home0, at(9.5, 1, 0.5))
	y.Apply(protocol.Login{Entity: 1, Dimension: protocol.Dimension{Name: "overworld", MinY: -64}})
	for _, column := range world.Columns() {
		y.Apply(protocol.LevelChunk{Chunk: world.Chunk(column)})
	}
	stay := func(feet geom.Vec) {
		y.Apply(protocol.PlayerPosition{Position: feet})
		for before := y.Looks(); y.Looks() < before+4; {
			y.tick()
		}
	}
	stay(at(0.5, 16, 0.5))
	stay(at(1.5, 4, 1.5))
	if y.Grid.At(geom.Cell{X: 1, Y: 10, Z: 1}).IsKnown() || !y.Grid.At(geom.Cell{X: 1, Y: 15, Z: 1}).IsKnown() {
		t.Fatal("this is not what it should know")
	}
	y.alone(func(j *bot.Job) {
		for { // each time it knows more
			getOut(j)
			j.Tick()
		}
	})
	y.until(func() bool {
		if y.Grid.At(y.Body.Eyes().Cell()).IsLava {
			t.Fatal("in the lava at", y.Body.Position)
		}
		return y.Body.Position.Y >= 16 && y.Body.OnGround
	}, 40000)
}

// The table for the search says what the digging in the tick needs.
func TestTicksToCut(t *testing.T) {
	y := newYard(t, testworld.Flat(), home0, at(9.5, 1, 0.5))
	for _, tool := range []string{"", "wooden_axe", "iron_axe"} {
		if tool != "" {
			y.has(bot.FirstRowSlot, tool, 1)
			y.tick()
			y.tick()
		}
		trade := tradeOf(y.Bot)
		for block, isThere := range map[string]bool{"stone": true, "dirt": true, "oak_leaves": true, "oak_log": true, "obsidian": false, "sand": false} {
			state := blocks.Of(testworld.State(block))
			got := trade.ticksToDig(state.BlockID, path.Stance{})
			ok := !math.IsInf(got, 1)
			if ok != isThere {
				t.Error(tool, block, ok)
			}
			best := digProgress(y.Bot, state, protocol.Stack{})
			for _, slot := range y.Inventory.Occupied() {
				best = max(best, digProgress(y.Bot, state, y.Inventory.Slots[slot]))
			}
			if want := math.Ceil(1/best) + ticksAround; ok && got != want {
				t.Errorf("%s with %q: %v ticks and not %v", block, tool, got, want)
			}
		}
	}
}

// The ground beside water it leaves, and what is over the water it digs.
func TestWaterDoesNotRise(t *testing.T) {
	cell := geom.Cell{Y: 1}
	for side, want := range map[geom.Cell]bool{{Y: -1}: true, {Y: 1}: false, {X: 1}: false, {Z: -1}: false} {
		world := testworld.New(2, "dirt")
		testworld.Put(world, cell, "dirt")
		testworld.Put(world, cell.Add(side), "water")
		if isEarth(&world.View, cell) != want {
			t.Error("water at", side)
		}
		testworld.Put(world, cell.Add(side), "lava")
		if isEarth(&world.View, cell) {
			t.Error("lava at", side)
		}
	}
}

// By the recordings: earth by hand takes 15 ticks on the ground, 75 under water or afloat, 375 with both.
func TestDigsSlowerInWater(t *testing.T) {
	d := onLot(t, testworld.Flat(), geom.Cell{Y: 1}, nil)
	trade, dirt, stone := tradeOf(d.Bot), blocks.Of(testworld.State("dirt")).BlockID, blocks.Of(testworld.State("stone")).BlockID
	for how, want := range map[path.Stance]float64{{}: 15, {UnderWater: true}: 75, {Afloat: true}: 75, {UnderWater: true, Afloat: true}: 375} {
		if got := trade.ticksToDig(dirt, how) - ticksAround; got != want {
			t.Errorf("%+v: %v and not %v", how, got, want)
		}
	}
	if got := trade.ticksToDig(stone, path.Stance{UnderWater: true, Afloat: true}); !math.IsInf(got, 1) {
		t.Error("not worth it:", got)
	}
}
