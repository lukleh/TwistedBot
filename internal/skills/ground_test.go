package skills

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// ---- what it takes, and from where

func TestDigsStairsAndComesUpAgain(t *testing.T) {
	t.Parallel()
	for _, count := range []int{1, 12, 40} {
		q := openQuarry(t, meadow(), cellAt(0, 1, 0), "wooden_pickaxe")
		q.wants(q.gets("cobblestone", count, 12000), "")
		if held := q.held("cobblestone"); held < count || held > count+3 {
			t.Error(count, held)
		}
		q.comesUp(cellAt(0, 1, 0))
	}
}

func TestDigsNoHoleAtItsHome(t *testing.T) {
	t.Parallel()
	for _, inwards := range []geom.Cell{{X: 1}, {X: -1}, {Z: 1}, {Z: -1}} {
		mine := home{Dimension: "overworld", Entrance: cellAt(0, 1, 0), Inwards: inwards}
		q := openQuarry(t, meadow(), mine.at(0, -2), "wooden_pickaxe")
		q.Dimension.Name = mine.Dimension
		placesOf(q.Bot).home = &mine
		q.wants(q.gets("cobblestone", 12, 12000), "")
		for _, cell := range q.cells() {
			if mine.standsOn(cell) {
				t.Error("it has dug", cell, "at the home that looks to", inwards)
			}
		}
		q.comesUp(mine.at(0, -2))
	}
}

func TestTakesTheStoneThatItSees(t *testing.T) {
	t.Parallel()
	world := meadow()
	fill(world, 5, 1, 3, 7, 3, 5, "stone")
	q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
	q.wants(q.gets("cobblestone", 5, 3000), "")
	for _, cell := range q.cells() {
		if cell.Y < 1 {
			t.Error("it has dug", cell)
		}
	}
}

func TestNeedsATool(t *testing.T) {
	t.Parallel()
	world := meadow()
	testworld.Put(world, cellAt(5, 1, 0), "diamond_ore")
	q := openQuarry(t, world, cellAt(0, 1, 0))
	q.wants(q.gets("cobblestone", 1, 100), routine.Missing)
	q = openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
	q.wants(q.gets("diamond", 1, 100), routine.Missing)
	q = openQuarry(t, world, cellAt(0, 1, 0))
	q.wants(q.gets("dirt", 6, 3000), "")
	q.comesUp(cellAt(0, 1, 0))
}

func TestStopsWhenThePickaxeBreaks(t *testing.T) {
	t.Parallel()
	world := meadow()
	testworld.Put(world, cellAt(3, 1, 0), "stone")
	q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
	q.EachTick(func() {
		if len(q.started) > 0 {
			q.Inventory.Slots[bot.FirstRowSlot] = protocol.Stack{}
		}
	})
	outcome := q.gets("cobblestone", 1, 3000)
	q.wants(outcome, routine.Missing)
	if !strings.Contains(outcome.Detail, "no tool") || len(q.broken) > 0 || len(q.aborted) == 0 {
		t.Error(outcome.Detail, q.broken, q.aborted)
	}
}

func TestFindsOreFarAwayAndNotWhatIsHidden(t *testing.T) {
	t.Parallel()
	world := meadow()
	fill(world, 20, 1, 20, 21, 1, 20, "coal_ore")
	fill(world, 4, -12, 4, 5, -11, 5, "coal_ore")
	q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
	q.wants(q.gets("coal", 2, 3000), "")
	if want := []brokenBlock{{"coal_ore", cellAt(20, 1, 20)}, {"coal_ore", cellAt(21, 1, 20)}}; !slices.Equal(q.broken, want) {
		t.Error(q.broken)
	}
}

// There is some of it on every side, a few blocks away.
func TestDoesNotOpenAWayForWhatFlows(t *testing.T) {
	t.Parallel()
	for _, fluid := range []string{"lava", "water"} {
		world, wet := meadow(), []geom.Cell{}
		for x := -9; x < 10; x++ {
			for y := -9; y < -3; y++ {
				for z := -9; z < 10; z++ {
					if (x+3*y+5*z)%11 == 0 {
						wet = append(wet, cellAt(x, y, z))
						testworld.Put(world, cellAt(x, y, z), fluid)
					}
				}
			}
		}
		q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
		q.gets("cobblestone", 12, 9000)
		if len(q.broken) == 0 {
			t.Error(fluid, "it has dug nothing")
		}
		for _, cell := range q.cells() {
			if slices.ContainsFunc(wet, func(c geom.Cell) bool { return isBeside(c, cell) }) {
				t.Error(fluid, cell)
			}
		}
	}
}

func TestLavaThatComesWhileItDigsInTheGround(t *testing.T) {
	t.Parallel()
	q := openQuarry(t, meadow(), cellAt(0, 1, 0), "wooden_pickaxe")
	q.Jobs.Give(fromTheGround("cobblestone", 5))
	for n := 0; len(q.started) == 0; n++ {
		q.Tick()
		time.Sleep(100 * time.Microsecond)
		if n == 5000 {
			t.Fatal("it does not dig")
		}
	}
	testworld.Put(q.Grid, q.started[0].Offset(0, 1, 0), "lava")
	q.Tick()
	q.Tick()
	if !slices.Equal(q.aborted, q.started[:1]) {
		t.Error(q.aborted, q.started)
	}
}

func TestDoesNotDigUnderWhatFalls(t *testing.T) {
	t.Parallel()
	world := meadow()
	fill(world, -32, -6, -32, 31, -5, 31, "gravel")
	q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
	outcome := q.gets("cobblestone", 5, 9000)
	if outcome.Reason == "" {
		t.Error(outcome)
	}
	for _, cell := range q.cells() {
		if q.Grid.At(cell.Offset(0, 1, 0)).Name == "gravel" {
			t.Error(cell)
		}
	}
	world = meadow() // it sees it from the side, and takes the one that is farther
	testworld.Put(world, cellAt(3, 1, 0), "stone")
	testworld.Put(world, cellAt(3, 2, 0), "gravel")
	testworld.Put(world, cellAt(0, 1, 6), "stone")
	q = openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
	q.wants(q.gets("cobblestone", 1, 3000), "")
	if !slices.Equal(q.cells(), []geom.Cell{cellAt(0, 1, 6)}) {
		t.Error(q.broken)
	}
}

// What only players make holds the block below it, and all that it touches.
func TestLeavesWhatSomebodyHasBuilt(t *testing.T) {
	t.Parallel()
	near, far := cellAt(3, 1, 0), cellAt(0, 1, 6)
	for block, isNatural := range map[string]bool{"stripped_oak_log": false, "oak_wood": false, "chest": false, "torch": false,
		"oak_planks": false, "poppy": true, "short_grass": true} {
		world := meadow()
		testworld.Put(world, near, "stone")
		testworld.Put(world, near.Offset(0, 1, 0), block)
		testworld.Put(world, far, "stone")
		q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
		q.wants(q.gets("cobblestone", 1, 3000), "")
		if want := map[bool]geom.Cell{true: near, false: far}[isNatural]; q.broken[len(q.broken)-1].cell != want {
			t.Error(block, q.broken)
		}
	}
	world := meadow() // a floor from one end to the other
	fill(world, -32, 0, -32, 31, 0, 31, "stone_bricks")
	q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
	q.wants(q.gets("cobblestone", 5, 3000), routine.NotFound)
	if len(q.broken) > 0 {
		t.Error(q.broken)
	}
}

func TestLeavesTheBlockBehindAFrame(t *testing.T) {
	t.Parallel()
	near, far := cellAt(3, 1, 0), cellAt(0, 1, 6)
	world := meadow()
	testworld.Put(world, near, "stone")
	testworld.Put(world, far, "stone")
	q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
	q.Apply(protocol.AddEntity{Entity: 7, Type: gamedata.EntityIDs["item_frame"], Position: middle(cellAt(2, 1, 0)),
		Extra: int(protocol.West)})
	q.wants(q.gets("cobblestone", 1, 3000), "")
	if !slices.Equal(q.cells(), []geom.Cell{far}) {
		t.Error(q.broken)
	}
}

func TestDoesNotWasteOreThatItCannotGet(t *testing.T) {
	t.Parallel()
	world := meadow()
	for _, side := range sidesOfCell {
		testworld.Put(world, cellAt(side.X, 0, side.Z), "diamond_ore")
	}
	q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
	q.wants(q.gets("cobblestone", 1, 5000), "")
	for _, b := range q.broken {
		if b.name == "diamond_ore" {
			t.Error(q.broken)
		}
	}
}

// ---- the way back

func TestSecondOrderDoesNotBreakTheStairsOfTheFirst(t *testing.T) {
	t.Parallel()
	q := openQuarry(t, meadow(), cellAt(0, 1, 0), "wooden_pickaxe")
	for range 3 {
		q.wants(q.gets("cobblestone", q.held("cobblestone")+9, 9000), "")
	}
	if q.Body.Position.Y > -3 {
		t.Error("it is not in its stairs:", q.Body.Position)
	}
	q.comesUp(cellAt(0, 1, 0))
}

func TestLeavesTheOnlyWayOutOfAPit(t *testing.T) {
	t.Parallel()
	world := meadow()
	fill(world, 0, -1, 0, 0, 0, 0, "air")
	testworld.Put(world, cellAt(1, 0, 0), "air")
	q := openQuarry(t, world, cellAt(0, -1, 0), "wooden_pickaxe")
	q.wants(q.gets("cobblestone", 1, 5000), "")
	q.comesUp(cellAt(2, 1, 0))
}

func TestClosesAWay(t *testing.T) {
	t.Parallel()
	world := meadow()
	fill(world, -4, -1, 0, -4, 0, 0, "air") // a pit with a step
	testworld.Put(world, cellAt(-5, 0, 0), "air")
	fill(world, 12, -10, -32, 12, 0, 31, "air") // a bridge over a gorge
	testworld.Put(world, cellAt(12, 0, 0), "stone")
	fill(world, -9, -1, 8, -9, 0, 8, "air") // the step of mud out of a pit
	testworld.Put(world, cellAt(-8, 0, 8), "air")
	testworld.Put(world, cellAt(-8, -1, 8), "mud")
	for _, c := range []struct {
		what     string
		gone     []geom.Cell
		isClosed bool
	}{
		{"open ground", []geom.Cell{cellAt(3, 0, 3)}, false}, {"inside of the ground", []geom.Cell{cellAt(3, -5, 3)}, false},
		{"stairs", []geom.Cell{cellAt(1, 2, 0), cellAt(1, 1, 0), cellAt(1, 0, 0)}, false},
		{"the step out of a pit", []geom.Cell{cellAt(-5, -1, 0)}, true}, {"its bottom", []geom.Cell{cellAt(-4, -2, 0)}, false},
		{"a bridge", []geom.Cell{cellAt(12, 0, 0)}, true}, {"far below the bridge", []geom.Cell{cellAt(12, -12, 5)}, false},
		{"mud", []geom.Cell{cellAt(-8, -1, 8)}, true},
	} {
		if closesAWay(&world.View, c.gone) != c.isClosed {
			t.Error(c.what)
		}
	}
}

func TestComesUpWhenItStartsOnALowBlock(t *testing.T) {
	t.Parallel()
	for _, block := range []string{"mud", "snow[layers=2]", "snow[layers=5]", "snow[layers=8]"} {
		world := meadow()
		testworld.Put(world, cellAt(0, 0, 0), block)
		q := openQuarry(t, world, cellAt(0, 0, 0), "wooden_pickaxe")
		q.Body.Position.Y = path.NewSpace(&world.View).At(cellAt(0, 0, 0)).FloorY
		for range 5 {
			q.Tick()
		}
		q.wants(q.gets("cobblestone", 1, 5000), "")
		q.comesUp(cellAt(0, 0, 0))
	}
}

// A jump is 1.25 blocks high. From five layers of snow it would be one and a half down, and the same up again.
func TestDigsNoStepThatItCannotGoBack(t *testing.T) {
	for block, isStep := range map[string]bool{"snow[layers=5]": false, "snow[layers=2]": true, "air": true} {
		world := meadow()
		testworld.Put(world, cellAt(0, 1, 0), block)
		q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
		_, no := soilOf(q.Bot, &world.View, "cobblestone").toDig(digStep{cellAt(0, 1, 0), cellAt(1, 0, 0)})
		if no.isAllowed() != isStep {
			t.Error(block, no)
		}
	}
}

func TestDoesNotDigIntoACave(t *testing.T) {
	t.Parallel()
	world := meadow()
	fill(world, -32, -12, -32, 31, -7, 31, "cave_air")
	q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
	q.gets("cobblestone", 15, 20000)
	if q.Body.Position.Y < -6 {
		t.Error(q.Body.Position)
	}
	q.comesUp(cellAt(0, 1, 0))
}

func TestStopsAboveTheBottomOfTheWorld(t *testing.T) {
	t.Parallel()
	q := openQuarry(t, meadow(), cellAt(0, 1, 0), "iron_pickaxe")
	q.Dimension.MinY = -16
	q.wants(q.gets("diamond", 1, 20000), routine.NotFound)
	for _, cell := range q.cells() {
		if cell.Y < -16+6 {
			t.Error(cell)
		}
	}
	if q.Body.Position.Y != -9 {
		t.Error("it could get to -9, and is at", q.Body.Position)
	}
	if mines := placesOf(q.Bot).mines["overworld"]; len(mines) > 0 {
		t.Error("it would come back to where it cannot go on:", mines)
	}
	q.comesUp(cellAt(0, 1, 0))
}

// ---- what falls

// The ore is over a shaft. What it drops falls to where the bot does not come up from. By stairs it gets there.
func TestOreOverAShaft(t *testing.T) {
	t.Parallel()
	world := meadow()
	fill(world, 1, -2, 0, 1, -1, 0, "air")
	testworld.Put(world, cellAt(1, 0, 0), "coal_ore")
	q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
	q.wants(q.gets("coal", 1, 5000), "")
	q.comesUp(cellAt(0, 1, 0))
}

// Iron at the foot of a wall falls one lower than the bot stands, and there is stone over it.
func TestGetsWhatFallsIntoTheHoleOfTheOre(t *testing.T) {
	t.Parallel()
	world := meadow()
	fill(world, 3, 1, -5, 9, 6, 5, "stone")
	testworld.Put(world, cellAt(3, 0, 0), "iron_ore")
	testworld.Put(world, cellAt(2, 0, 0), "air") // from here it sees it
	testworld.Put(world, cellAt(2, -1, 0), "bedrock")
	testworld.Put(world, cellAt(3, 4, 3), "iron_ore") // too high, what falls would stay in the wall
	q := openQuarry(t, world, cellAt(0, 1, 0), "stone_pickaxe")
	q.wants(q.gets("raw_iron", 2, 9000), "")
	for _, e := range q.Entities.All() {
		if stack, _ := e.Item(); stack.Name() == "raw_iron" {
			t.Error("some still lies there", e.Position())
		}
	}
	q.comesUp(cellAt(0, 1, 0))
}

// It is in a pit from which the bot does not come up. It does not jump there.
func TestDoesNotJumpToOreThatItDoesNotComeBackFrom(t *testing.T) {
	t.Parallel()
	world := meadow()
	fill(world, 4, -3, -2, 8, 0, 2, "air")
	testworld.Put(world, cellAt(8, -3, 0), "coal_ore")
	q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
	q.wants(q.gets("coal", 1, 9000), "")
	q.comesUp(cellAt(0, 1, 0))
}

// ---- what it remembers

// Ore high over the ground, where no way leads and none can be dug.
func TestRefusedOreIsNotTriedAgain(t *testing.T) {
	t.Parallel()
	world := meadow()
	fill(world, -32, 0, -32, 31, 0, 31, "stone_bricks")
	for x := range 10 {
		testworld.Put(world, cellAt(x, 9, 10), "iron_ore")
	}
	q := openQuarry(t, world, cellAt(0, 1, 0), "stone_pickaxe")
	q.wants(q.gets("raw_iron", 1, 5000), routine.NoPath)
	if refused := refusalsOf(q.Bot); len(refused) != 10 {
		t.Error(refused)
	}
	_, from := newGround(q.Bot, "raw_iron")
	g := from.(*groundSource)
	g.moved() // only a few blocks
	if len(g.refused()) != 10 {
		t.Error("the next order has forgotten it")
	}
	q.Body.Position.X += 40 // from elsewhere there may be a way
	if len(g.refused()) != 0 {
		t.Error(g.refused())
	}
	q.Body.Position.X -= 40
	q.Ticks += refusedFor + 1
	if len(g.refused()) != 0 {
		t.Error("it is remembered for ever")
	}
}

// In the deep there is only deepslate. It dug 40 blocks of it for 8 cobblestone, and did not count what fell.
func TestTakesTheStoneThatIsThere(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		ground, want string
		order        bot.Order
		reason       routine.Reason
	}{
		{"deepslate", "cobbled_deepslate", getMore("cobblestone", 3), ""},
		{"stone", "cobblestone", getMore("cobblestone", 3), ""},
		{"stone", "cobblestone", Get("cobblestone", 3), ""},
		{"deepslate", "cobblestone", Get("cobblestone", 3), routine.NotFound}, // somebody wants just that
	} {
		world := testworld.New(2, "grass_block")
		fill(world, -32, -16, -32, 31, -4, 31, c.ground)
		fill(world, -32, -3, -32, 31, -1, 31, "dirt")
		q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
		outcome := q.ends(c.order, 6000)
		q.wants(outcome, c.reason)
		if got := q.Inventory.CountShared(c.want); got < 3 && c.reason == "" {
			t.Errorf("%s in %s: it got %d %s", c.order.Title, c.ground, got, c.want)
		}
	}
}

func TestSourceHasNoRoom(t *testing.T) {
	t.Parallel()
	q := openQuarry(t, meadow(), cellAt(0, 1, 0), "wooden_pickaxe")
	for slot := bot.MainSlot; slot < bot.OffhandSlot; slot++ {
		if q.Inventory.Slots[slot].IsEmpty() {
			q.Inventory.Slots[slot] = protocol.Stack{Item: protocol.ItemNamed("dirt"), Count: 64}
		}
	}
	q.wants(q.gets("cobblestone", 1, 100), routine.Refused)
	_, from := newGround(q.Bot, "cobblestone")
	g := from.(*groundSource)
	q.Inventory.Slots[20] = protocol.Stack{Item: protocol.ItemNamed("cobblestone"), Count: 60}
	for lying, want := range map[int]bool{0: true, 3: true, 4: false} {
		if g.hasRoom(map[string]int{"cobblestone": lying}) != want {
			t.Error(lying)
		}
	}
	q.Inventory.Slots[21] = protocol.Stack{}
	if !g.hasRoom(map[string]int{"cobblestone": 4}) || g.hasRoom(map[string]int{"cobblestone": 4, "coal": 1}) {
		t.Error("one free slot")
	}
}

// When it lives on its own it goes to the end of its stairs and digs on there. For a player it digs where it is.
func TestGoesBackToItsMine(t *testing.T) {
	t.Parallel()
	for _, isAlone := range []bool{true, false} {
		q := openQuarry(t, meadow(), cellAt(0, 1, 0), "wooden_pickaxe")
		order := func(count int) bot.Order {
			o := fromTheGround("cobblestone", count)
			if isAlone {
				o.Skill = liveAlone
			}
			return o
		}
		q.wants(q.ends(order(3), 5000), "")
		mines := placesOf(q.Bot).mines["overworld"]
		if len(mines) != 1 || mines[0].Y > -3 {
			t.Fatal(mines)
		}
		mine, away := mines[0], cellAt(20, 1, 12)
		q.comesUp(cellAt(0, 1, 0))
		q.comesUp(away)
		q.broken = nil
		q.wants(q.ends(order(6), 6000), "")
		near := map[bool]geom.Cell{true: mine, false: away}[isAlone]
		for _, cell := range q.cells() {
			if cell.Distance(near) > 12 {
				t.Error(isAlone, cell)
			}
		}
	}
}

// hide all of the ground that nobody could see from above. A block shows itself when one beside it is broken.
func (q *quarry) hide() { q.hideFrom(cellAt(-20, -15, -20), cellAt(19, -1, 19)) }

func (q *quarry) hideFrom(low, high geom.Cell) {
	hidden, soil := map[geom.Cell]int{}, soilOf(q.Bot, &q.Grid.View, "coal")
	for x := low.X; x <= high.X; x++ {
		for z := low.Z; z <= high.Z; z++ {
			for y := low.Y; y <= high.Y; y++ {
				if cell := cellAt(x, y, z); !soil.isOpen(cell) && len(q.Grid.At(cell).Collision) > 0 || q.Grid.At(cell).FluidAmount > 0 {
					hidden[cell] = q.Grid.At(cell).ID
				}
			}
		}
	}
	for cell := range hidden {
		q.Grid.Change(cell, blocks.UnseenID)
	}
	known := 0
	q.EachTick(func() {
		for ; known < len(q.broken); known++ {
			for _, side := range touching {
				cell := q.broken[known].cell.Add(side)
				if state, ok := hidden[cell]; ok {
					q.Grid.Change(cell, state)
					delete(hidden, cell)
				}
			}
		}
	})
}

func TestDigsDownToStoneThatItHasNotSeen(t *testing.T) {
	q := openQuarry(t, meadow(), cellAt(0, 1, 0), "wooden_pickaxe")
	q.hide()
	q.wants(q.gets("cobblestone", 8, 6000), "")
	if q.held("cobblestone") < 8 {
		t.Error(q.held("cobblestone"))
	}
	q.comesUp(cellAt(0, 1, 0))
}

// It comes upon a house, lava and a cave that it did not expect.
func TestLeavesWhatItFindsInTheGround(t *testing.T) {
	for _, block := range []string{"oak_planks", "lava"} {
		world := meadow()
		fill(world, -20, -6, -20, 19, -6, 19, block)
		q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
		q.hide()
		q.gets("cobblestone", 8, 4000)
		for _, b := range q.broken {
			if b.name == block || b.cell.Y <= -6 {
				t.Error(block, b)
			}
		}
	}
}

// ---- more than it has to get

// vein of coal in a wall beside the bot, and one more farther away.
func vein() *grid.Grid {
	world := meadow()
	fill(world, 3, 1, -3, 5, 3, 3, "stone")
	fill(world, 3, 1, -1, 3, 2, 1, "coal_ore")
	testworld.Put(world, cellAt(-20, 1, 0), "coal_ore")
	return world
}

// The number is the least for a bot that gets something for itself, and exact for somebody who has asked for it.
func TestTakesOreAlongThatIsRightBeside(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		order bot.Order
		held  int
		want  int
	}{{getMore("coal", 2), 0, 6}, {Get("coal", 2), 0, 2}, {getMore("coal", 2), 30, 36}} {
		q := openQuarry(t, vein(), cellAt(0, 1, 0), "wooden_pickaxe")
		if c.held > 0 { // it never has enough of it, also with a stack of charcoal
			q.Inventory.Slots[21] = protocol.Stack{Item: protocol.ItemNamed("charcoal"), Count: 64}
			q.Inventory.Slots[20] = protocol.Stack{Item: protocol.ItemNamed("coal"), Count: c.held}
		}
		if c.order.Skill == "get more" {
			c.order.Skill = liveAlone
		}
		q.wants(q.ends(c.order, 5000), "")
		if q.held("coal") != c.want || q.Body.Position.X < -5 {
			t.Errorf("%s with %d: it has %d, at %v", c.order.Title, c.held, q.held("coal"), q.Body.Position)
		}
	}
}

// What waits for the ore does not wait for all of a long vein.
func TestTakesNotAllOfALongVein(t *testing.T) {
	t.Parallel()
	world := meadow()
	fill(world, 3, 1, -20, 7, 3, 20, "stone")
	fill(world, 3, 1, -20, 4, 2, 20, "coal_ore")
	q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
	order := getMore("coal", 2)
	order.Skill = liveAlone
	q.wants(q.ends(order, 5000), "")
	if got := q.held("coal"); got <= 2 || q.Ticks > 2*mostTicksAlong {
		t.Errorf("%d in %d ticks", got, q.Ticks)
	}
}

// Of what there is enough everywhere it takes no more than it needs.
func TestTakesNoStoneAlong(t *testing.T) {
	t.Parallel()
	q := openQuarry(t, vein(), cellAt(0, 1, 0), "wooden_pickaxe")
	order := getMore("cobblestone", 2)
	order.Skill = liveAlone
	q.wants(q.ends(order, 5000), "")
	if q.held("cobblestone") != 2 {
		t.Error(q.held("cobblestone"))
	}
}

// It is near, but a wall is before it and the way round is long; or there is no room for it.
func TestLeavesOreThatIsNotCheap(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		change  func(*grid.Grid)
		isFull  bool
		hasMore bool
	}{{"beside", func(*grid.Grid) {}, false, true}, {"no room", func(*grid.Grid) {}, true, false},
		{"the way round is long", func(w *grid.Grid) { fill(w, 1, 1, -20, 1, 4, 20, "stone_bricks") }, false, false},
		{"no way", func(w *grid.Grid) {
			fill(w, -2, 0, -2, 1, 4, 2, "stone_bricks")
			fill(w, -1, 1, -1, 0, 3, 1, "air")
		}, false, false}} {
		world := vein()
		c.change(world)
		q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
		if c.isFull {
			q.Inventory.Slots[20] = protocol.Stack{Item: protocol.ItemNamed("coal"), Count: 64}
			for slot := bot.MainSlot; slot < bot.OffhandSlot; slot++ {
				if q.Inventory.Slots[slot].IsEmpty() {
					q.Inventory.Slots[slot] = protocol.Stack{Item: protocol.ItemNamed("dirt"), Count: 64}
				}
			}
		}
		_, from := newGround(q.Bot, "coal")
		q.wants(q.ends(bot.Order{Skill: "look", Title: "look", Run: func(j *bot.Job) {
			if has := from.(deposit).hasMoreHere(j); has != c.hasMore {
				t.Errorf("%s: %v", c.name, has)
			}
		}}, 500), "")
		if len(refusalsOf(q.Bot)) > 0 {
			t.Errorf("%s: it has refused ore after a short look", c.name)
		}
	}
}
