package skills

import (
	"context"
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

func trees2(places ...[2]int) *grid.Grid {
	world := testworld.Flat()
	for _, p := range places {
		growTree(world, p[0], p[1], 5, "oak")
	}
	return world
}

func TestBringsLogs(t *testing.T) {
	world := trees2([2]int{5, 5}, [2]int{-9, 7})
	growTree(world, 9, -7, 5, "birch")
	y := newYard(t, world, home0, boss0)
	y.wants(y.orders("bring 7 logs", 20000), "")
	if len(y.cut) != 7 || y.got != 7 || y.aborted > 0 {
		t.Error(y)
	}
}

func TestBringsOneKindAndAPartOfAStack(t *testing.T) {
	world := trees2([2]int{5, 5})
	growTree(world, -9, 7, 5, "birch")
	y := newYard(t, world, home0, boss0)
	y.has(20, "birch_log", 6)
	y.has(21, "oak_log", 9)
	y.wants(y.orders("bring 4 birch logs", 5000), "")
	if len(y.cut) != 0 || y.held("birch_log") != 2 || y.held("oak_log") != 9 {
		t.Error("from what it has", y)
	}
	y.wants(y.orders("bring 4 birch logs", 9000), "")
	if y.got != 8 || y.held("oak_log") != 9 || slices.Contains(y.broken, "oak_log") {
		t.Error("from the tree", y)
	}
}

func TestNotEnoughTrees(t *testing.T) {
	world := trees2([2]int{5, 5})
	box(world, -9, 1, -9, -9, 4, -9, "oak_log[axis=y]")
	y := newYard(t, world, home0, boss0)
	y.wants(y.orders("bring 30 logs", 20000), routine.NotFound, "I have 5 and see no more trees with logs")
	if count(world, "oak_log") != 4 {
		t.Error("the wall")
	}
}

// As in the protected area around the spawn.
func TestServerThatDoesNotAllowIt(t *testing.T) {
	y := newYard(t, trees2([2]int{5, 5}), home0, boss0)
	y.forbids = true
	y.wants(y.orders("bring 3 logs", 9000), routine.Refused, "did not let me break")
}

func TestStopsInTheMiddleOfDigging(t *testing.T) {
	y := newYard(t, trees2([2]int{2, 2}), home0, boss0)
	y.Obey("bring 3 logs")
	y.until(func() bool { return y.digging != nil }, 5000)
	y.Obey("stop")
	y.tick()
	if y.aborted != 1 || y.digging != nil {
		t.Error(y.aborted)
	}
}

func forest() *grid.Grid {
	world := testworld.Flat()
	for x := -24; x < 25; x += 8 {
		for z := -24; z < 25; z += 8 {
			if x != 0 || z != 0 {
				growTree(world, x, z, 5, "oak")
			}
		}
	}
	return world
}

// It never cuts the forest for nothing.
func TestStopsWhenLogsGiveNothing(t *testing.T) {
	for _, held := range []int{0, 20} {
		y := newYard(t, forest(), home0, boss0)
		y.dropsNot = true
		if held > 0 {
			y.has(20, "oak_log", held)
			y.tick()
		}
		y.wants(y.orders([]string{"bring 1 logs", "bring 21 logs"}[held/20], 30000), routine.Refused, "of the 9 logs that I have cut 9 are gone")
		if len(y.cut) != 9 {
			t.Error(y)
		}
	}
}

func TestStopsWhenItCannotPickUp(t *testing.T) {
	y := newYard(t, forest(), home0, boss0)
	y.takes = func(geom.Vec) bool { return false }
	y.wants(y.orders("bring 3 logs", 60000), routine.Refused)
	if len(y.cut) >= 15 {
		t.Error(y)
	}
}

func TestGoesOnWhenOnlySomeAreGone(t *testing.T) {
	y := newYard(t, forest(), home0, boss0)
	y.eachTick = func() { y.dropsNot = len(y.cut)%3 == 0 }
	y.wants(y.orders("bring 40 logs", 90000), "")
}

func TestPicksUpBeforeItGoesToADistantTree(t *testing.T) {
	for _, line := range []string{"bring 7 logs", "bring 10 logs"} {
		y := newYard(t, trees2([2]int{-14, 0}, [2]int{14, 0}), home0, boss0)
		y.wants(y.orders(line, 20000), "")
		if len(y.cut) != y.got {
			t.Error(y)
		}
	}
}

// ---- room

func TestCutsOnlyWhatItHasRoomFor(t *testing.T) {
	for _, c := range []struct {
		kind   string
		held   int
		line   string
		reason routine.Reason
		cut    int
	}{
		{"oak", 0, "bring 3 logs", routine.Refused, 0}, {"birch", 62, "bring 64 logs", routine.Refused, 0},
		{"oak", 62, "bring 64 logs", "", 2}, {"oak", 62, "bring 200 logs", routine.Refused, 2},
	} {
		world := testworld.Flat()
		growTree(world, 5, 5, 5, c.kind)
		y := newYard(t, world, home0, boss0)
		y.fills()
		if c.held > 0 {
			y.has(20, "oak_log", c.held)
		}
		y.tick()
		outcome := y.orders(c.line, 9000)
		y.wants(outcome, c.reason)
		if c.reason != "" {
			y.wants(outcome, c.reason, "no room")
		}
		if len(y.cut) != c.cut {
			t.Error(c, y)
		}
	}
}

func TestSlotThatFillsWhileItDigs(t *testing.T) {
	y := newYard(t, trees2([2]int{4, 0}), home0, boss0)
	y.fills()
	y.slots[20] = protocol.Stack{}
	y.tick()
	y.Obey("bring 1 logs")
	y.until(func() bool { return y.digging != nil }, 5000)
	y.has(20, "dirt", 1)
	y.wants(y.ends(0, "bring 1 logs", 9000), routine.Refused, "no room")
	if len(y.cut) > 0 || y.aborted == 0 {
		t.Error(y)
	}
}

// ---- what is not to be cut

func TestLeavesWhatHoldsLava(t *testing.T) {
	world := trees2([2]int{5, 0})
	box(world, 6, 2, 0, 6, 2, 0, "lava")
	y := newYard(t, world, home0, boss0)
	y.wants(y.orders("bring 5 logs", 20000), routine.NoPath)
	if len(y.cut) == 0 || slices.Contains(y.cut, geom.Cell{X: 5, Y: 2}) {
		t.Error(y.cut)
	}
}

func TestLavaThatComesWhileItDigs(t *testing.T) {
	y := newYard(t, trees2([2]int{5, 0}), home0, boss0)
	y.Obey("bring 1 logs")
	y.until(func() bool { return y.digging != nil }, 5000)
	cell := *y.digging
	testworld.Put(y.Grid, cell.Offset(1, 0, 0), "lava")
	y.ends(0, "bring 1 logs", 9000)
	if y.aborted == 0 || slices.Contains(y.cut, cell) {
		t.Error(y.cut)
	}
}

// Also when it is built so fast that the bot sees no gap between two decisions.
func TestWallOfTheSameLogsInsteadOfTheTree(t *testing.T) {
	for _, block := range []string{"stripped_birch_log", "oak_log[axis=z]", "oak_log[axis=y]"} {
		for _, whenItDigs := range []bool{false, true} {
			world := trees2([2]int{12, 0})
			y := newYard(t, world, home0, boss0)
			y.Obey("bring 1 oak logs")
			y.until(func() bool { return y.Body.Position.X > 3 && (!whenItDigs || y.digging != nil) }, 5000)
			box(world, 11, 1, -1, 13, 6, 1, "air")
			box(world, 12, 1, 0, 12, 5, 0, block)
			y.wants(y.ends(0, "bring 1 oak logs", 20000), routine.NotFound)
			if len(y.cut) > 0 {
				t.Error(block, y.cut)
			}
		}
	}
}

func TestDoesNotDigWhatItStandsOn(t *testing.T) {
	world := testworld.Flat()
	growTree(world, 4, 0, 2, "oak")
	y := newYard(t, world, home0, boss0)
	y.Obey("bring 1 logs")
	y.until(func() bool { return y.digging != nil }, 5000)
	cell := *y.digging
	box(world, 3, cell.Y+1, -1, 5, 5, 1, "air")
	y.Apply(protocol.PlayerPosition{Position: at(4.5, float64(cell.Y+1), 0.5)})
	for range 5 {
		y.tick()
	}
	if y.aborted != 1 || len(y.cut) > 0 {
		t.Error(y.aborted, y.cut)
	}
}

func TestDoesNotAimAtWhatItStandsOn(t *testing.T) {
	world := testworld.Flat()
	box(world, 0, 1, 0, 0, 3, 0, "oak_log[axis=y]")
	s, stands := saw{logs: map[geom.Cell]bool{{Y: 3}: true, {Y: 2}: true}}, geom.Cell{Y: 4}
	for _, log := range []geom.Cell{{Y: 3}, {Y: 2}} {
		if _, _, ok := s.aim(&world.View, at(0.5, 4+eyeLevel, 0.5), stands, log); ok {
			t.Error("it would fall:", log)
		}
	}
	if _, _, ok := s.aim(&world.View, at(1.5, 4+eyeLevel, 0.5), geom.Cell{X: 1, Y: 4}, geom.Cell{Y: 3}); !ok {
		t.Error("beside the trunk it can cut it")
	}
}

// Leaves go away when the trunk is cut, and the bot would fall deep.
func TestDoesNotCutFromHighLeaves(t *testing.T) {
	for _, c := range []struct {
		floor string
		want  bool
	}{{grownLeaves("oak"), false}, {"oak_leaves[persistent=true]", true}, {"stone", true}} {
		world := testworld.Flat()
		box(world, -2, 6, -2, 2, 6, 2, c.floor)
		if got := staysWithoutLeaves(&world.View, geom.Cell{Y: 7}); got != c.want {
			t.Error(c)
		}
		if !staysWithoutLeaves(&world.View, geom.Cell{X: 9, Y: 1}) {
			t.Error("on the ground")
		}
	}
	high := testworld.Flat()
	box(high, 0, 6, 0, 0, 12, 0, "oak_log[axis=y]")
	box(high, 1, 7, -1, 2, 7, 1, grownLeaves("oak"))
	log := geom.Cell{Y: 9}
	s := saw{logs: map[geom.Cell]bool{log: true}}
	if places, _ := s.places(context.Background(), &high.View, []geom.Cell{log}, nil); len(places) > 0 {
		t.Error("it would go on the leaves:", places)
	}
	box(high, 1, 7, -1, 2, 7, 1, "stone")
	if places, _ := s.places(context.Background(), &high.View, []geom.Cell{log}, nil); len(places) == 0 {
		t.Error("stone stays")
	}
	low := testworld.Flat()
	box(low, 0, 3, 0, 0, 3, 0, grownLeaves("oak"))
	if !staysWithoutLeaves(&low.View, geom.Cell{Y: 4}) {
		t.Error("three blocks do not hurt")
	}
}

// ---- where it cannot get

// column with a tree on it, too high for the bot.
func column(world *grid.Grid, x, z int) {
	box(world, x-1, 8, z-1, x+1, 12, z+1, grownLeaves("oak"))
	box(world, x, 1, z, x, 8, z, "stone")
	box(world, x, 9, z, x, 11, z, "oak_log[axis=y]")
}

func TestTreesWhereItCannotGet(t *testing.T) {
	world := trees2([2]int{-20, 20})
	for _, p := range [][2]int{{4, 4}, {4, -4}, {-4, 4}, {-4, -4}, {8, 0}} {
		column(world, p[0], p[1])
	}
	y := newYard(t, world, home0, boss0)
	y.wants(y.orders("bring 6 logs", 30000), routine.NoPath, "I have 5 and cannot get to the other logs that I see, or not back")
}

func TestDropsWhereItCannotGet(t *testing.T) {
	world := trees2([2]int{-6, -5})
	box(world, 3, 1, 3, 9, 4, 12, "stone")
	y := newYard(t, world, home0, boss0)
	for _, x := range []float64{4.5, 6.5, 8.5} {
		for _, z := range []float64{4.5, 7.5, 10.5} {
			y.dropLog("oak_log", at(x, 5, z))
		}
	}
	y.wants(y.orders("bring 3 logs", 30000), "")
	if len(y.cut) != 3 {
		t.Error(y)
	}
}

// Each step of a bot that lives alone asks again for the same thing.
func TestDoesNotTryTheSameAgainWhenItLivesAlone(t *testing.T) {
	world := testworld.Flat()
	column(world, 6, 6)
	box(world, -7, 1, 3, -7, 6, 3, "stone")
	y := newYard(t, world, home0, boss0)
	drop := y.dropLog("oak_log", at(-6.5, 7, 3.5))
	var until []int
	y.Jobs.Give(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) {
		for range 3 {
			w, from, _ := sourceOf(y.Bot, "logs")
			failed := routine.Try(func() { collect(j, w, 1, from) })
			if failed == nil || failed.Reason != routine.NoPath {
				t.Error(failed)
			}
			until = append(until, givenUpBy(y.Bot).drops[y.Entities.Get(drop.id)].until)
			is, noPath := isGivenUp(y.Bot, y.Entities.Get(drop.id))
			if !is || !noPath {
				t.Error("it has forgotten the drop")
			}
			if len(until) == 2 {
				drop.at = at(-4.5, 1, 3.5) // now it lies somewhere else
				y.Apply(protocol.EntityPositionSync{Entity: drop.id, Position: drop.at})
				if is, _ := isGivenUp(y.Bot, y.Entities.Get(drop.id)); is {
					t.Error("that is another matter")
				}
				w, from, _ := sourceOf(y.Bot, "logs")
				collect(j, w, 1, from)
				return
			}
		}
	}})
	y.until(func() bool { return len(until) == 2 && y.held() == 1 }, 20000)
	if until[0] != until[1] {
		t.Error("it has tried again:", until)
	}
}

func stepDown(world *grid.Grid, x, depth int) { box(world, -32, 1, -32, x-1, depth, 31, "stone") }

func TestGoesForLogsOnlyWhereItCanGetBack(t *testing.T) {
	for _, c := range []struct {
		depth      int
		stairs     bool
		isPossible bool
	}{{1, false, true}, {2, false, false}, {3, false, false}, {2, true, true}} {
		world := testworld.Flat()
		stepDown(world, 4, c.depth)
		if c.stairs {
			box(world, 4, 1, 9, 4, 1, 9, "stone")
		}
		growTree(world, 10, 0, 5, "oak")
		y := newYard(t, world, home0.Offset(0, float64(c.depth), 0), boss0.Offset(0, float64(c.depth), 0))
		outcome := y.orders("bring 2 logs", 20000)
		if c.isPossible {
			y.wants(outcome, "")
			continue
		}
		y.wants(outcome, routine.NoPath, "I have 0 and cannot get to the other logs that I see, or not back")
		if len(y.cut) > 0 || y.Body.Position.Y != float64(c.depth+1) {
			t.Error(y)
		}
	}
}

func TestComesDownFromALedge(t *testing.T) {
	for _, hasTree := range []bool{true, false} {
		world := testworld.Flat()
		box(world, -1, 1, -1, 1, 3, 1, "stone")
		if hasTree {
			growTree(world, 10, 0, 5, "oak")
		}
		y := newYard(t, world, at(0.5, 4, 0.5), at(-12.5, 1, 0.5))
		if !hasTree {
			y.dropLog("oak_log", at(6.5, 1, 0.5))
		}
		y.wants(y.orders("bring 1 logs", 20000), "")
	}
}

// The trees stand below an edge, and the bot cuts them from above.
func TestSaysThatLogsLieWhereItDoesNotGo(t *testing.T) {
	world := testworld.Flat()
	stepDown(world, 6, 2)
	growTree(world, 7, 0, 7, "oak")
	growTree(world, 7, 5, 7, "oak")
	y := newYard(t, world, at(0.5, 3, 0.5), at(-3.5, 3, 0.5))
	outcome := y.orders("bring 3 logs", 40000)
	y.wants(outcome, routine.Refused, "9 logs lie where I cannot get to, or not back")
	if len(y.lying) != 9 || len(y.cut) != 9 || y.Body.Position.Y != 3 {
		t.Error(y, outcome.Detail)
	}
}

// ---- picking up

func TestCellsToPickUpFrom(t *testing.T) {
	view := &testworld.Flat().View
	for _, c := range []struct {
		x, y, z float64
		cell    geom.Cell
		want    bool
	}{
		{5.5, 1, 5.5, geom.Cell{X: 5, Y: 1, Z: 5}, true}, {5.9, 2.9, 5.5, geom.Cell{X: 5, Y: 1, Z: 5}, true},
		{5.5, 3.9, 5.5, geom.Cell{X: 5, Y: 1, Z: 5}, false}, {5.5, 1, 5.5, geom.Cell{X: 8, Y: 1, Z: 5}, false},
		{5.1, 1, 5.5, geom.Cell{X: 4, Y: 1, Z: 5}, true}, {5.1, 1, 5.5, geom.Cell{X: 6, Y: 1, Z: 5}, false},
	} {
		if got := slices.Contains(cellsToPickUpFrom(view, at(c.x, c.y, c.z)), c.cell); got != c.want {
			t.Error(c)
		}
	}
}

// It is not where it seemed to be, by a little and by much.
func TestPicksUpWhatHasMoved(t *testing.T) {
	for _, c := range []struct{ from, to geom.Vec }{
		{at(1.68, 1, 0.5), at(1.86, 1, 0.5)}, {at(4.5, 1, 0.5), at(8.5, 1, 3.5)},
	} {
		y := newYard(t, testworld.Flat(), at(0.31, 1, 0.5), at(-8.5, 1, 0.5))
		drop := y.dropLog("oak_log", c.from)
		drop.ready, drop.at = 0, c.to
		start := y.now
		y.eachTick = func() {
			if y.now == start+12 {
				y.Apply(protocol.EntityPositionSync{Entity: drop.id, Position: c.to})
			}
		}
		y.wants(y.orders("bring 1 logs", 5000), "")
	}
}

// A diamond fell behind the ore that it had dug, where it saw nothing, or over the rock only the air, and it went away without
// it. From the top of the rock it sees that place. When it cannot get up there it gives it up, until it has seen more.
func TestPicksUpWhatFellWhereItDoesNotSee(t *testing.T) {
	for _, c := range []struct {
		height, unseen int // the blocks of rock, and up to where the bot sees nothing behind it
		want           routine.Reason
	}{{1, 4, ""}, {1, 0, ""}, {3, 4, routine.NoPath}} {
		world := testworld.Flat()
		fill(world, 3, 1, -20, 3, c.height, 20, "stone")
		q := openQuarry(t, world, cellAt(0, 1, 0))
		real := map[geom.Cell]int{}
		for x := 4; x <= 7; x++ {
			for y := 0; y <= c.unseen; y++ {
				for z := -20; z <= 20; z++ {
					real[cellAt(x, y, z)] = q.Grid.At(cellAt(x, y, z)).ID
					q.Grid.Change(cellAt(x, y, z), blocks.UnseenID)
				}
			}
		}
		sees := func() {
			for cell, state := range real {
				q.Grid.Change(cell, state)
			}
			clear(real)
		}
		q.EachTick(func() {
			if q.Body.Position.Y > 1.9 && q.Body.Position.X > 2.5 {
				sees()
			}
		})
		drop := q.drop("diamond", at(4.9, 1, 0.5))
		q.wants(q.ends(bot.Order{Skill: "pick up", Title: "pick up", Run: func(j *bot.Job) {
			if failed := routine.Try(func() { pickUp(j, drop, nil) }); failed != nil {
				giveUpDrop(j.Bot, drop, failed)
				panic(failed)
			}
		}}, 600), c.want)
		if got := q.held("diamond") == 1; got != (c.want == "") {
			t.Errorf("%+v: has it %v", c, got)
		}
		if c.want != "" {
			before, _ := isGivenUp(q.Bot, drop)
			sees()
			if after, _ := isGivenUp(q.Bot, drop); !before || after {
				t.Errorf("given up %v, and after it has seen the place %v", before, after)
			}
		}
	}
}

// In the user's world it had the iron in the bag already, and still walked on to where it had lain: into lava. The first is over
// open ground, the second through a narrow way with a corner, the third down steps.
func TestEndsTheWalkWhenTheThingIsGone(t *testing.T) {
	for name, build := range map[string]func(*grid.Grid){
		"open": func(*grid.Grid) {},
		"narrow": func(world *grid.Grid) {
			fill(world, -1, 1, -2, 16, 3, 2, "stone")
			fill(world, 0, 1, 0, 15, 3, 0, "air")
			fill(world, 6, 1, 1, 9, 3, 1, "air")
			fill(world, 7, 1, 0, 8, 3, 0, "stone")
		},
		"steps": func(world *grid.Grid) {
			for x := range 13 {
				fill(world, x-1, 1, -2, x-1, 13-x, 2, "stone")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			world := testworld.New(3, "stone")
			build(world)
			home := at(0.5, 1, 0.5)
			for len(world.At(home.Cell()).Collision) > 0 {
				home.Y++
			}
			y := newYard(t, world, home, at(-8.5, 1, 0.5))
			y.takes = func(geom.Vec) bool { return false }
			drop := y.dropLog("oak_log", at(14.5, 1, 0.5))
			goneAt, ended := 0.0, false
			y.eachTick = func() {
				if x := y.Body.Position.X; goneAt == 0 && x > 4 {
					goneAt, y.lying = x, nil
					y.Apply(protocol.RemoveEntities{Entities: []int{drop.id}})
				}
			}
			y.Jobs.Give(bot.Order{Skill: "run", Title: "run", Run: func(j *bot.Job) {
				pickUp(j, y.Entities.Get(drop.id), nil)
				ended = true
			}})
			y.until(func() bool { return ended }, 400)
			if went := y.Body.Position.X - goneAt; goneAt == 0 || went > 2 {
				t.Errorf("it has gone on from %.1f for %.1f blocks", goneAt, went)
			}
		})
	}
}

func TestDoesNotFollowForEverWhatMoves(t *testing.T) {
	y := newYard(t, testworld.Flat(), home0, boss0)
	y.takes = func(geom.Vec) bool { return false }
	drop := y.dropLog("oak_log", at(8.5, 1, 0.5))
	y.eachTick = func() {
		corner := y.now / 20 % 4
		y.Apply(protocol.EntityPositionSync{Entity: drop.id, Position: at([]float64{8.5, 0.5, -7.5, 0.5}[corner], 1, []float64{0.5, 8.5, 0.5, -7.5}[corner])})
	}
	outcome := y.orders("bring 1 logs", 20000)
	if outcome.Reason == "" || outcome.Ticks > 6*mostChaseTicks {
		t.Error(outcome)
	}
}

func TestItemsInFramesAreNoDrops(t *testing.T) {
	y := newYard(t, trees2([2]int{5, 5}), home0, boss0)
	frame := entityNumber("item_frame")
	field := slices.Index(gamedata.EntityFields[frame], "item")
	for i := range 6 {
		y.Apply(protocol.AddEntity{Entity: 900 + i, Type: frame, Position: at(-3.5+float64(i), 2.5, -3.97), Extra: 3},
			protocol.SetEntityData{Entity: 900 + i, Fields: []protocol.Field{{Index: field, Value: protocol.Stack{Item: protocol.ItemNamed("oak_log"), Count: 1}}}})
	}
	y.wants(y.orders("bring 3 logs", 20000), "")
}
