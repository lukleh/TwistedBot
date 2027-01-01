package skills

import (
	"context"
	"fmt"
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

// The bot knows nothing of the rock around its cave, and the land only when it has been there before. On the straight way
// up is lava, and behind a wall another cave without a floor.
func TestGetsOutOfACaveInRockThatItHasNotSeen(t *testing.T) {
	for _, knowsLand := range []bool{true, false} {
		t.Run(fmt.Sprint("knows the land ", knowsLand), func(t *testing.T) { getsOutOfTheRock(t, knowsLand) })
	}
}

func getsOutOfTheRock(t *testing.T, knowsLand bool) {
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
	if knowsLand {
		stay(at(0.5, 16, 0.5))
	}
	stay(at(1.5, 4, 1.5))
	if y.Grid.At(geom.Cell{X: 1, Y: 10, Z: 1}).IsKnown() || y.Grid.At(geom.Cell{X: 1, Y: 15, Z: 1}).IsKnown() != knowsLand {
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

// out lets the bot get out as often as it wants to, until it is.
func (y *yard) out(isOut func() bool, ticks int) {
	y.t.Helper()
	y.Status.IsKnown, y.Status.Health = true, 20
	y.has(bot.FirstRowSlot, "iron_pickaxe", 1)
	y.tick()
	y.alone(func(j *bot.Job) {
		for {
			getOut(j)
			j.Tick()
		}
	})
	y.until(isOut, ticks)
}

// The search knows what the hand hits before the wall, whichever wall is bare, or none.
func TestGetsOutOfACaveWithPlantsOnTheWalls(t *testing.T) {
	sides := []string{"west", "east", "north", "south", "none"}
	for _, plant := range []string{"glow_lichen", "vine"} {
		for _, bare := range sides {
			world := testworld.Flat()
			box(world, -9, 1, -9, 9, 6, 9, "stone")
			box(world, 0, 1, 0, 0, 3, 0, "air")
			wall := map[string]geom.Cell{"west": {X: -1}, "east": {X: 1}, "north": {Z: -1}, "south": {Z: 1}}
			for _, side := range sides[:4] {
				c := wall[side]
				if side != bare {
					box(world, c.X, 1, c.Z, c.X, 3, c.Z, plant+"["+side+"=true]")
				} else {
					box(world, c.X, 1, c.Z, c.X, 3, c.Z, "air")
				}
			}
			y := newYard(t, world, home0, at(25.5, 1, 0.5))
			y.out(func() bool {
				return y.Body.OnGround && max(math.Abs(y.Body.Position.X), math.Abs(y.Body.Position.Z)) > 9.6
			}, 4000)
		}
	}
}

// On a pillar the grass or the snow is before the edge that it wants to cut.
func TestGetsDownFromAPillarWithPlantsOnIt(t *testing.T) {
	for _, plant := range []string{"short_grass", "snow[layers=1]", "snow[layers=3]"} {
		world := testworld.Flat()
		box(world, -1, 1, -1, 1, 6, 1, "dirt")
		box(world, -1, 7, -1, 1, 7, 1, plant)
		y := newYard(t, world, at(0.5, 7.5, 0.5), at(25.5, 1, 0.5))
		y.out(func() bool { return y.Body.Position.Y == 1 && y.Status.Health == 20 }, 1000)
	}
}

// Feet in the cell of the ground, or in something to hold on to with a floor below.
func TestGetsOutOfPitsWithAnyFloor(t *testing.T) {
	for floor, height := range map[string]float64{"mud": 1.875, "ladder[facing=north]": 1, "vine[north=true]": 1, "soul_sand": 1.875,
		"stone_slab[type=bottom]": 1.5, "snow[layers=3]": 1.25} {
		world := testworld.Flat()
		box(world, -9, 1, -9, 9, 5, 9, map[bool]string{true: "mud", false: "dirt"}[floor == "mud"])
		box(world, 0, 1, 0, 0, 5, 0, "air")
		box(world, 0, 1, 0, 0, 1, 0, floor)
		y := newYard(t, world, at(0.5, height, 0.5), at(25.5, 1, 0.5))
		y.out(func() bool { return y.Body.Position.Y > 5.8 && y.Body.OnGround }, 3000)
	}
}

// The next call does not try again what was not possible in the last one, as long as the bot is caught.
func TestRemembersWhatItCouldNotTake(t *testing.T) {
	world := aTunnel()
	y := newYard(t, world, home0, at(20.5, 1, 0.5))
	y.forbids = true // the server lets nobody dig here, and the bot cannot know it
	calls, tried := 0, map[string]bool{}
	y.alone(func(j *bot.Job) {
		for {
			getOut(j)
			calls++
			for _, step := range bot.State[caughtAt](j.Bot).avoid {
				tried[step.From.String()+step.To.String()] = true
			}
			j.Wait(caughtAnewTicks + 1)
		}
	})
	y.until(func() bool { return calls == 1 }, 6000)
	if len(tried) == 0 {
		t.Fatal("it does not remember anything")
	}
	y.forbids = false // and it does not take it for certain for ever
	y.until(func() bool { return y.Body.Position.X > 7 }, 6000)
	if last := bot.State[caughtAt](y.Bot); len(last.avoid) > 0 {
		t.Error("it is out and still avoids", last.avoid)
	}
}

// A house stands on the rock, and its floor is only stone with planks on it. The bot comes up beside it, although the way
// under it is shorter, and never under its own home. When somebody has built on all sides, it does get out.
func TestGoesAroundWhatSomebodyHasBuilt(t *testing.T) {
	stand := func(under func(x, z int) bool, builds func(world *grid.Grid), mine *home) (dug int) {
		world := testworld.Flat()
		box(world, -31, 1, -31, 30, 6, 30, "stone")
		box(world, 0, 1, 0, 1, 2, 1, "air")
		builds(world)
		y := newYard(t, world, home0, at(25.5, 7, 0.5))
		placesOf(y.Bot).home = mine
		planks := count(world, "oak_planks")
		y.out(func() bool { return y.Body.Position.Y >= 7 && y.Body.OnGround }, 20000)
		if left := count(world, "oak_planks"); left != planks {
			t.Errorf("%d of %d planks are left", left, planks)
		}
		for x := -31; x <= 30; x++ {
			for z := -31; z <= 30; z++ {
				if under(x, z) && world.At(geom.Cell{X: x, Y: 6, Z: z}).IsAir {
					dug++
				}
			}
		}
		return dug
	}
	isHouse := func(x, z int) bool { return max(x, -x, z, -z) <= 5 }
	if dug := stand(isHouse, func(world *grid.Grid) {
		box(world, -5, 7, -5, 5, 9, 5, "oak_planks")
		box(world, -4, 7, -4, 4, 8, 4, "white_carpet") // the floor is of stone
		box(world, -4, 8, -4, 4, 8, 4, "air")
		box(world, 5, 7, 0, 5, 8, 0, "air")
	}, nil); dug > 0 {
		t.Errorf("%d blocks under the house are gone", dug)
	}
	mine := &home{Dimension: "overworld", Entrance: geom.Cell{Y: 7}, Inwards: geom.Cell{Z: 1}}
	isMine := func(x, z int) bool { return mine.isPartOf(geom.Cell{X: x, Y: 6, Z: z}) }
	if dug := stand(isMine, func(*grid.Grid) {}, mine); dug > 0 {
		t.Errorf("%d blocks under its home are gone", dug)
	}
	stand(isHouse, func(world *grid.Grid) { // whatever it digs in this layer touches them
		for z := -31; z <= 30; z += 2 {
			box(world, -31, 4, z, 30, 4, z, "oak_planks")
		}
	}, nil)
}
