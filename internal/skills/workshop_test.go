package skills

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// ---- room for a table or a furnace where there is none

// shaft is the bottom of a hole, one cell wide. The bot stands at 0 1 0, and there is only the block around it.
func shaft(block string) *grid.Grid {
	world := testworld.New(2, "stone")
	fill(world, -8, -8, -8, 8, 12, 8, block)
	fill(world, 0, 1, 0, 0, 12, 0, "air")
	return world
}

// windingStairs go up from 0 1 0 in a square of two by two cells, as the bot digs them down to ore.
func windingStairs() (world *grid.Grid, top geom.Cell) {
	world = shaft("stone")
	fill(world, 0, 1, 0, 0, 12, 0, "stone")
	steps := []geom.Cell{cellAt(0, 1, 0), cellAt(1, 2, 0), cellAt(1, 3, 1), cellAt(0, 4, 1), cellAt(0, 5, 0),
		cellAt(1, 6, 0)}
	for _, step := range steps {
		testworld.Fill(world, step, step.Offset(0, 2, 0), "air")
	}
	return world, steps[len(steps)-1]
}

func inTheHole(t *testing.T, world *grid.Grid, items ...string) *lot {
	has := map[string]int{plan.Table: 1}
	for _, item := range items {
		has[item] = 1
	}
	y := onLot(t, world, cellAt(0, 1, 0), has)
	tags := tagsOfGround()
	maps.Copy(tags["block"], map[string][]int{"small_flowers": y.Tags["block"]["small_flowers"]})
	y.Tags = tags
	return y
}

// placesOwn table, and says where.
func (y *lot) placesOwn() (cell geom.Cell, outcome bot.Outcome) {
	outcome = y.ends(bot.Order{Skill: "test", Title: "test", Run: func(j *bot.Job) { cell = placeOwn(j, plan.Table) }}, 600)
	return cell, outcome
}

func (y *lot) hasPlaced(name string, broken ...string) (cell geom.Cell) {
	y.t.Helper()
	cell, outcome := y.placesOwn()
	if outcome.Reason != "" || y.Grid.At(cell).Name != plan.Table || !slices.Equal(y.broken, broken) {
		y.t.Errorf("%s: %q %s, there is %s at %v, it has broken %v", name, outcome.Reason, outcome.Detail,
			y.Grid.At(cell).Name, cell, y.broken)
	}
	return cell
}

func (y *lot) findsNoRoom(name string) {
	y.t.Helper()
	cell, outcome := y.placesOwn()
	if outcome.Reason != routine.NotFound || !strings.Contains(outcome.Detail, "no room for my crafting_table") ||
		len(y.broken) > 0 {
		y.t.Errorf("%s: %q %s, at %v, it has broken %v", name, outcome.Reason, outcome.Detail, cell, y.broken)
	}
}

func TestDigsRoomOnWindingStairs(t *testing.T) {
	world, top := windingStairs()
	y := inTheHole(t, world, "wooden_pickaxe")
	y.hasPlaced("stairs", "stone")
	if outcome := y.ends(trip(top), 600); outcome.Reason != "" {
		t.Error("it does not come up past its table:", outcome)
	}
}

// The step behind the bot is of dirt, the quickest to dig of all, but the bot has to go back over it.
func TestDoesNotDigTheWayBackForRoom(t *testing.T) {
	world, top := windingStairs()
	testworld.Put(world, cellAt(1, 1, 0), "dirt")
	y := inTheHole(t, world, "wooden_pickaxe")
	y.hasPlaced("stairs", "stone")
	if outcome := y.ends(trip(top), 600); outcome.Reason != "" {
		t.Error("it does not come up any more:", outcome)
	}
}

func TestDigsRoomInAHole(t *testing.T) {
	inTheHole(t, shaft("dirt")).hasPlaced("dirt by hand", "dirt")
	if cell := inTheHole(t, shaft("stone"), "wooden_pickaxe").hasPlaced("stone", "stone"); cell.Y != 2 {
		t.Error("not the nearest to its eyes:", cell)
	}
	world := shaft("stone")
	fill(world, -1, 1, 0, -1, 2, 0, "dirt")
	inTheHole(t, world, "wooden_pickaxe").hasPlaced("dirt before stone", "dirt")
	fill(world, -1, 1, 0, -1, 2, 0, "dirt")
	inTheHole(t, world).hasPlaced("dirt without a pickaxe", "dirt")
}

// Its pickaxe broke at the bottom of its shaft. To make another one it needs its table, and for that a hole.
func TestDigsRoomByHandWithoutATool(t *testing.T) {
	for _, block := range []string{"andesite", "stone", "deepslate"} {
		inTheHole(t, shaft(block), "stone_axe").hasPlaced(block, block)
	}
	for _, block := range []string{"obsidian", "iron_ore", "oak_planks", "gravel"} {
		inTheHole(t, shaft(block)).findsNoRoom(block)
	}

	world := shaft("deepslate")
	fill(world, -1, 1, 0, -1, 2, 0, "andesite")
	inTheHole(t, world).hasPlaced("the quickest by hand", "andesite")
	world = shaft("deepslate")
	fill(world, -1, 1, 0, -1, 2, 0, "andesite")
	inTheHole(t, world, "wooden_pickaxe").hasPlaced("the quickest with a pickaxe", "andesite")
}

// Around the walls of the hole there is something for which the bot must not open them. At the end not on one side.
func TestDigsNoRoomWhereItMustNot(t *testing.T) {
	for _, tool := range []string{"wooden_pickaxe", "stone_axe"} {
		digsNoRoomWhereItMustNot(t, tool)
	}
}

func digsNoRoomWhereItMustNot(t *testing.T, tool string) {
	t.Helper()
	for name, around := range map[string]string{"water": "water", "lava": "lava", "a player's wall": "oak_planks",
		"sand beside it": "sand"} {
		world := shaft("stone")
		for _, side := range sidesOfCell {
			for y := 1; y <= 2; y++ {
				testworld.Put(world, cellAt(2*side.X, y, 2*side.Z), around)
			}
		}
		inTheHole(t, world, tool).findsNoRoom(name)
		fill(world, 2, 1, 0, 2, 2, 0, "stone")
		if cell := inTheHole(t, world, tool).hasPlaced(name, "stone"); cell.X != 1 {
			t.Error(name, cell)
		}
	}
}

func TestDigsNoRoomBelowGravel(t *testing.T) {
	world := shaft("stone")
	for _, side := range sidesOfCell {
		testworld.Fill(world, side.Offset(0, 2, 0), side.Offset(0, 4, 0), "gravel")
	}
	inTheHole(t, world, "wooden_pickaxe").findsNoRoom("gravel")
	fill(world, 0, 2, 1, 0, 4, 1, "stone")
	if cell := inTheHole(t, world, "wooden_pickaxe").hasPlaced("gravel", "stone"); cell.Z != 1 {
		t.Error(cell)
	}
}

func TestDigsRoomOnlyAboveFirmGround(t *testing.T) {
	world := shaft("stone")
	for _, side := range sidesOfCell { // so many caves
		testworld.Fill(world, side.Offset(0, 1, 0), side.Offset(0, 1, 0), "air")
		testworld.Put(world, side, "air")
	}
	inTheHole(t, world, "wooden_pickaxe").findsNoRoom("nothing below")

	world = shaft("stone")
	for _, side := range sidesOfCell {
		for y := range 2 {
			world.Change(side.Offset(0, y, 0), blocks.UnseenID)
		}
	}
	inTheHole(t, world, "wooden_pickaxe").findsNoRoom("it does not know what is below")
}

func TestTakesNoHoleWithWater(t *testing.T) {
	world := shaft("obsidian") // of which it digs no other
	testworld.Put(world, cellAt(1, 2, 0), "water")
	y := inTheHole(t, world)
	if cell, ok := holeBeside(y.Bot, standsOn(y.Bot)); ok {
		t.Error(cell)
	}
}

// On the way there is a step up beside the bot. A table on it would close that.
func TestTakesNoStepForAHole(t *testing.T) {
	for _, block := range []string{"air", "short_grass"} {
		world := shaft("obsidian")
		fill(world, 1, 2, 0, 1, 3, 0, "air")
		testworld.Put(world, cellAt(1, 2, 0), block)
		y := inTheHole(t, world)
		if cell, ok := holeBeside(y.Bot, standsOn(y.Bot)); ok {
			t.Error(block, cell)
		}
	}
}

func TestDigsNoRoomAtItsHome(t *testing.T) {
	y := inTheHole(t, shaft("stone"), "wooden_pickaxe")
	placesOf(y.Bot).home = &home{Dimension: "overworld", Entrance: cellAt(4, 1, 0), Inwards: geom.Cell{X: 1}}
	y.findsNoRoom("home")
	placesOf(y.Bot).home.Entrance = cellAt(24, 1, 0)
	y.hasPlaced("far from home", "stone")
}

// A hole in its wall would let the mobs in.
func TestDigsNoRoomInItsHut(t *testing.T) {
	world := shaft("dirt")
	testworld.Put(world, cellAt(0, 3, 0), "dirt")
	y := inTheHole(t, world)
	housingOf(y.Bot).hut = newBuilding(y.Bot, hutPlan(cellAt(0, 1, 0), geom.Cell{}))
	if _, ok := holeBeside(y.Bot, standsOn(y.Bot)); ok {
		t.Error("it opens its hut")
	}
	housingOf(y.Bot).hut = nil
	if _, ok := holeBeside(y.Bot, standsOn(y.Bot)); !ok {
		t.Error("it does not dig there without a hut either")
	}
}

func TestTakesFreeRoomFirst(t *testing.T) {
	world := shaft("dirt")
	fill(world, 1, 1, 0, 3, 2, 0, "air")
	if cell := inTheHole(t, world).hasPlaced("free"); cell.Distance(cellAt(0, 1, 0)) < 2 {
		t.Error("it stands in the way at", cell)
	}
}

// After the table comes the furnace, and one hole is enough for both.
func TestUsesItsHoleAgain(t *testing.T) {
	y := inTheHole(t, shaft("stone"), "wooden_pickaxe")
	first := y.hasPlaced("first", "stone")
	y.ends(bot.Order{Skill: "test", Title: "test", Run: func(j *bot.Job) { takeAway(j, first, isNamed(plan.Table)) }}, 600)
	if again := y.hasPlaced("again", "stone", plan.Table); again != first {
		t.Error(first, again)
	}
}

// The bot breaks its furnace in a hole over the bottom of its stairs, and that rolls out and down. From the step from
// where it reaches into the hole, near enough to get what lies in it, it does not see that. Only down there it does.
func TestTakesWhatItDoesNotSeeFall(t *testing.T) {
	world := testworld.New(2, "stone")
	fill(world, -8, 1, -8, 8, 4, 8, "stone")
	fill(world, 0, 1, 0, 0, 8, 0, "air")
	fill(world, 0, 2, -1, 0, 8, -1, "air")
	hole := cellAt(-1, 2, 0) // it rolls out of it
	fill(world, -1, 2, 0, -1, 2, 0, "furnace")
	q := openQuarry(t, world, cellAt(0, 2, -1), "stone_pickaxe")
	isThere := false
	q.EachTick(func() {
		if !isThere && q.Grid.At(hole).IsAir && standsOn(q.Bot).cell == cellAt(0, 1, 0) {
			isThere = true
			q.drop("furnace", geom.Vec{X: 0.2, Y: 1, Z: 0.5})
		}
	})
	outcome := q.ends(bot.Order{Skill: "test", Title: "test", Run: func(j *bot.Job) {
		takeAway(j, hole, isNamed("furnace"))
	}}, 600)
	if q.held("furnace") != 1 {
		t.Error("it has left its furnace there", outcome, standsOn(q.Bot).cell)
	}
}

// Without a pickaxe nothing falls from a furnace, and what falls somebody else can take.
func TestDoesNotLookLongForWhatIsNotThere(t *testing.T) {
	for tool, most := range map[string]int{"stick": 0, "stone_pickaxe": mostTableLooks} {
		world := meadow()
		fill(world, 2, 1, 0, 2, 1, 0, "furnace")
		q := openQuarry(t, world, cellAt(0, 1, 0), tool)
		cells := map[geom.Cell]bool{}
		q.EachTick(func() {
			if q.Grid.At(cellAt(2, 1, 0)).IsAir {
				cells[standsOn(q.Bot).cell] = true
			}
		})
		q.ends(bot.Order{Skill: "test", Title: "test", Run: func(j *bot.Job) {
			takeAway(j, cellAt(2, 1, 0), isNamed("furnace"))
		}}, 900)
		if len(q.broken) != 1 || len(cells) > 1+2*most || most == 0 && len(cells) != 1 {
			t.Error(tool, q.broken, cells)
		}
	}
}
