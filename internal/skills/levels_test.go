package skills

import (
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// What a tunnel showed in natural rock of the official server, in blocks of ore for each step: 38920 steps at each height.
func TestHowCommonOreIs(t *testing.T) {
	for _, test := range []struct {
		item string
		y    int
		want float64
	}{{"raw_iron", 14, 0.088}, {"raw_iron", 40, 0.044}, {"coal", 40, 0.196}, {"coal", 14, 0.073}, {"diamond", -58, 0.036},
		{"diamond", -20, 0.020}, {"redstone", -58, 0.074}, {"lapis_lazuli", 0, 0.020}, {"raw_gold", -20, 0.030}} {
		if got := oreInStep(test.item, test.y); got < test.want/1.6 || got > test.want*1.6 {
			t.Errorf("%s at %d: %.3f and not about %.3f", test.item, test.y, got, test.want)
		}
	}
	for item, heights := range map[string][2]int{"raw_iron": {76, 79}, "coal": {-1, -60}, "diamond": {17, 60}, "emerald": {100, 0}} {
		for _, y := range heights {
			if oreInStep(item, y) != 0 {
				t.Error("there is no", item, "at", y)
			}
		}
	}
}

var ironTools = rockWork{soft: 20, hard: 27}

// A good height near the bot is better than the best one far away.
func TestChoosesTheHeight(t *testing.T) {
	for _, test := range []struct {
		name, item   string
		y, highest   int
		lowest, most int // of the height that it chooses
		isNowhere    bool
	}{
		{name: "down to iron", item: "raw_iron", y: 62, highest: 62, lowest: 10, most: 30},
		{name: "stays where there is enough", item: "raw_iron", y: 18, highest: 18, lowest: 16, most: 18},
		{name: "most is at 96, but enough here", item: "coal", y: 110, highest: 110, lowest: 105, most: 110},
		{name: "deep under it, and no way up", item: "raw_iron", y: -57, highest: -57, lowest: -57, most: -57},
		{name: "up its own stairs", item: "raw_iron", y: -57, highest: 55, lowest: 0, most: 16},
		{name: "down to diamonds", item: "diamond", y: 10, highest: 60, lowest: -57, most: -40},
		{name: "coal is higher", item: "coal", y: -20, highest: 55, lowest: 20, most: 55},
		{name: "no coal below 0", item: "coal", y: -20, highest: -20, isNowhere: true},
		{name: "not known where", item: "emerald", y: 60, highest: 60, isNowhere: true},
	} {
		at := cellAt(0, test.y, 0)
		_, y, ok := lookBelow(test.item, at, -57, test.highest, ironTools, nil)
		if ok == test.isNowhere || ok && (y < test.lowest || y > test.most) {
			t.Errorf("%s: %d %v", test.name, y, ok)
		}
	}
}

func TestOldTunnelsSayHowMuchThereIs(t *testing.T) {
	at := cellAt(0, 14, 0)
	tunnel := func(item string, x, ore int) []level {
		return []level{{item, cellAt(x, 14, 0), cellAt(x+64, 14, 0), 64, ore, true}}
	}
	for name, old := range map[string][]level{"far away": tunnel("raw_iron", 100, 0), "for something else": tunnel("diamond", 0, 0)} {
		if got := poorer("raw_iron", at, old); got != 1 {
			t.Error(name, got)
		}
	}
	one := poorer("raw_iron", at, tunnel("raw_iron", 0, 0))
	four := poorer("raw_iron", at, slices.Repeat(tunnel("raw_iron", 0, 0), 4))
	rich := poorer("raw_iron", at, tunnel("raw_iron", 0, 30))
	if one < 1.1 || one > 1.5 || four < 2 || rich > 0.7 {
		t.Error("one in vain says little, four say more:", one, four, rich)
	}
}

// ---- digging

const minesAt = 16 // where there is the most iron

// inRock is a hole of 3 x 3 in hidden rock that goes on for 80 blocks to each side.
func inRock(t *testing.T, change func(world *grid.Grid), things ...string) *quarry {
	q := inRockAt(t, minesAt, change, things...)
	q.hideFrom(cellAt(-78, minesAt-6, -78), cellAt(78, minesAt+7, 78))
	return q
}

func inRockAt(t *testing.T, y int, change func(world *grid.Grid), things ...string) *quarry {
	world := grid.New()
	for x := -5; x < 5; x++ {
		for z := -5; z < 5; z++ {
			rock := make([]*grid.Section, 4)
			for i := range rock {
				rock[i] = grid.SingleSection(stone.ID)
			}
			world.Load(&grid.Chunk{Column: grid.Column{X: x, Z: z}, MinY: -16, Sections: rock})
		}
	}
	fill(world, -1, y, -1, 1, y+1, 1, "air")
	change(world)
	q := openQuarry(t, world, cellAt(0, y, 0), things...)
	q.Dimension.Name = overworld
	return q
}

func asItIs(*grid.Grid) {}

func (q *quarry) looksFor(item string, count, ticks int) bot.Outcome {
	q.t.Helper()
	order := lookUnderGround(item, count)
	order.Skill = liveAlone
	return q.ends(order, ticks)
}

func (q *quarry) levels() []level { return placesOf(q.Bot).levelsHere(q.Bot) }

// It sees none of it. The ore is some blocks beside the line on which it digs, where the wall shows it.
func TestFindsHiddenIron(t *testing.T) {
	t.Parallel()
	q := inRock(t, func(world *grid.Grid) {
		for _, side := range stairDirections { // whichever way it goes
			across := geom.Cell{X: side.Z, Z: side.X}
			for n := range 3 {
				at := cellAt(12*side.X, minesAt+1, 12*side.Z).Add(geom.Cell{X: across.X * (n + 1), Z: across.Z * (n + 1)})
				testworld.Put(world, at, "iron_ore")
			}
		}
	}, "stone_pickaxe")
	q.wants(q.looksFor("raw_iron", 3, 6000), "")
	if q.held("raw_iron") != 3 || q.Body.Position.Cell().Distance(cellAt(0, minesAt, 0)) > 20 {
		t.Error(q.held("raw_iron"), q.Body.Position, q.levels())
	}
	if all := q.levels(); len(all) != 1 || all[0].ore != 3 || all[0].isEnded {
		t.Error("the tunnel goes on the next time", all)
	}
	q.comesUp(cellAt(0, minesAt, 0))
}

// Rock without ore does not end a tunnel. The next time it goes on, also when the program has started again.
func TestGoesOnWithATunnelWithoutOre(t *testing.T) {
	t.Parallel()
	for _, isStartedAgain := range []bool{false, true} {
		q := inRock(t, asItIs, "stone_pickaxe", "stone_pickaxe", "stone_pickaxe")
		for range 2 {
			q.wants(q.looksFor("raw_iron", 3, 20000), "")
			if isStartedAgain {
				q.startsAgain()
			}
		}
		if all := q.levels(); all[0].steps <= mostInVain+leastOfLevel || len(q.broken)/2 != 2*mostInVain { // up to the end of the world
			t.Error(all)
		}
		q.comesUp(cellAt(0, minesAt, 0))
	}
}

// startsAgain with what it has saved.
func (q *quarry) startsAgain() {
	q.t.Helper()
	text, err := placesOf(q.Bot).toJSON()
	if err != nil {
		q.t.Fatal(err)
	}
	*placesOf(q.Bot) = places{}
	if err := placesOf(q.Bot).fromJSON(text); err != nil {
		q.t.Fatal(err)
	}
}

// Where the rock lets it go no farther the next one is in other rock. Also when the program has started again.
func TestNextTunnelIsElsewhere(t *testing.T) {
	t.Parallel()
	for _, isStartedAgain := range []bool{false, true} {
		q := inRock(t, asItIs, "stone_pickaxe", "stone_pickaxe", "stone_pickaxe")
		q.wants(q.looksFor("raw_iron", 3, 20000), "") // to know that there is none is no failure
		if steps := len(q.broken) / 2; steps != mostInVain {
			t.Fatal(steps, q.levels())
		}
		placesOf(q.Bot).endLevel(q.Bot, q.levels()[0].to, "the test says so")
		first := q.levels()
		if isStartedAgain {
			q.startsAgain()
		}
		before := len(q.broken)
		q.wants(q.looksFor("raw_iron", 3, 20000), "")
		all := q.levels()
		if len(q.broken)-before < mostInVain || len(all) <= len(first) {
			t.Fatal(len(q.broken)-before, all)
		}
		for _, l := range all[len(first):] {
			for at, n := l.from, 0; at != l.to; n++ {
				if at = at.Add(l.direction()); n < besideOld { // where it leaves the other one
					continue
				}
				if slices.ContainsFunc(all, func(o level) bool { return o != l && o.isNear(at, besideOld) }) {
					t.Errorf("the tunnel %v is beside another one at %v: %v", l, at, all)
				}
			}
		}
		for _, old := range first {
			if slices.ContainsFunc(all[len(first):], func(l level) bool { return l.from == old.to && l.direction() == old.direction() }) {
				t.Error("it goes on with one that has ended", all)
			}
		}
		q.comesUp(cellAt(0, minesAt, 0))
	}
}

// Deep down there is little iron, so it digs stairs up first. Not under the open sky, where it is night.
func TestDigsUpToWhereTheOreIs(t *testing.T) {
	t.Parallel()
	for _, top := range []int{45, 6} {
		q := inRockAt(t, -8, asItIs, "stone_pickaxe", "stone_pickaxe", "stone_pickaxe")
		q.hideFrom(cellAt(-40, -14, -40), cellAt(39, 40, 39))
		placesOf(q.Bot).open = map[string]geom.Cell{overworld: cellAt(0, top, 0)}
		q.wants(q.looksFor("raw_iron", 3, 20000), "")
		all := q.levels()
		if len(all) == 0 {
			t.Fatal("no tunnel", q.broken)
		}
		if y := all[0].from.Y; top == 45 && (y < 9 || y > 20) || top == 6 && y > top-mostToCover {
			t.Error(top, all)
		}
		q.comesUp(cellAt(0, -8, 0))
	}
}

// It cannot dig in the rock around it. By day it goes to the nearest other rock, over the open ground of a valley. At night it digs at
// the far end of its tunnel: once it chose one place after another across the open, went to none, and stood for the whole night.
func TestDigsAtNightWhereItGetsUnderTheGround(t *testing.T) {
	const near, far = 24, -30 // blocks
	for _, isNight := range []bool{false, true} {
		q := inRock(t, func(world *grid.Grid) {
			fill(world, far, minesAt-10, -8, 11, minesAt+10, 8, "obsidian")
			fill(world, far, minesAt, 0, near, minesAt+1, 0, "air")
			fill(world, 12, minesAt, -6, near, 47, 6, "air") // up to the sky
		}, "stone_pickaxe", "stone_pickaxe", "stone_pickaxe")
		if isNight {
			q.Apply(protocol.SetTime{Clocks: map[string]protocol.Clock{overworld: {Ticks: 14000}}})
		}
		if outcome := q.looksFor("raw_iron", 3, 9000); isNight {
			q.wants(outcome, "")
		}
		for _, cell := range q.cells() {
			if isFar := cell.X < 0; isFar != isNight {
				t.Fatalf("night %v: digs at %v", isNight, cell)
			}
		}
		if len(q.cells()) < 2*leastOfLevel {
			t.Errorf("night %v: dug %d blocks", isNight, len(q.cells()))
		}
	}
}

// Ore across the open ground is out of reach at night, and in the morning it is not.
func TestForgetsInTheMorningWhatItCouldNotGetToAtNight(t *testing.T) {
	for now, wants := range map[int]int{6000: refusedFor, 14000: lightTicks - 14000} {
		q := inRock(t, asItIs, "stone_pickaxe")
		q.Apply(protocol.SetTime{Clocks: map[string]protocol.Clock{overworld: {Ticks: int64(now)}}})
		q.Jobs.Give(bot.Order{Skill: liveAlone, Run: func(j *bot.Job) { j.Wait(100) }})
		q.tick()
		_, from := newGround(q.Bot, "raw_iron")
		from.(*groundSource).refuse(true, cellAt(30, minesAt, 0))
		if got := refusalsOf(q.Bot)[cellAt(30, minesAt, 0)].until - q.Ticks; got < wants-5 || got > wants {
			t.Errorf("at %d: for %d ticks and not %d", now, got, wants)
		}
	}
}

// The rock between two tunnels has to be worth a look: the walls of the old one have shown what is beside it.
func TestNewTunnelsAreNotBesideOldOnes(t *testing.T) {
	old := level{item: "coal", from: cellAt(0, minesAt, 0), to: cellAt(30, minesAt, 0), steps: 30, isEnded: true}
	rock := inRock(t, asItIs, "stone_pickaxe")
	soil, search := soilOf(rock.Bot, &rock.Grid.View, "raw_iron"), levelSearch{item: "raw_iron", old: []level{old}}
	for _, test := range []struct {
		from, side geom.Cell
		want       bool
	}{
		{cellAt(8, minesAt, besideOld-1), geom.Cell{X: 1}, false},
		{cellAt(8, minesAt, besideOld), geom.Cell{X: 1}, true},
		{cellAt(8, minesAt+besideOld-1, 0), geom.Cell{X: 1}, false},
		{cellAt(8, minesAt, -10), geom.Cell{Z: 1}, false}, // across it
		{cellAt(20, minesAt, 0), geom.Cell{Z: 1}, true},   // away from it
		{cellAt(30, minesAt, 0), geom.Cell{X: 1}, false},  // it ended there
	} {
		if got := search.isNew(soil, test.from, test.side); got != test.want {
			t.Errorf("from %v to %v: %v", test.from, test.side, got)
		}
	}
}

// What it must not open ends a tunnel, and another one goes elsewhere.
func TestLevelTunnelBeforeLava(t *testing.T) {
	t.Parallel()
	q := inRock(t, func(world *grid.Grid) { fill(world, -11, minesAt, -3, -10, minesAt+2, 3, "lava") }, "stone_pickaxe", "stone_pickaxe")
	q.looksFor("raw_iron", 3, 20000)
	all := q.levels()
	if len(all) < 2 || !all[0].isEnded || all[0].to.X < -9 {
		t.Error(all)
	}
	for _, b := range q.broken {
		if -12 <= b.cell.X && b.cell.X <= -10 && abs(b.cell.Z) <= 4 {
			t.Error("it digs on beside the lava that it sees", b)
		}
	}
}

// leaks fails when lava or water has an open cell beside or below it for as long as lava needs to get there.
func (q *quarry) leaks(name string, fluid ...geom.Cell) (shut *int) {
	const lavaTicks = 30
	open, shut := map[geom.Cell]int{}, new(int)
	q.EachTick(func() {
		for _, cell := range fluid {
			for _, side := range touching {
				beside := cell.Add(side)
				if side.Y > 0 || q.Grid.At(beside) == blocks.Unseen || !isNothing(q.Grid.At(beside)) || q.Grid.At(beside).FluidAmount > 0 {
					if open[beside] > 0 {
						*shut++
					}
					delete(open, beside)
				} else if open[beside]++; open[beside] == lavaTicks {
					q.t.Errorf("%s: it flows to %v, the bot is at %v", name, beside, q.Body.Position)
				}
			}
		}
	})
	return shut
}

// One block of lava that no wall has shown killed it each time: it went on past it, and the lava went after it through the
// tunnel. Before it steps there it puts a block back.
func TestShutsOutTheLavaBesideItsTunnel(t *testing.T) {
	t.Parallel()
	for name, at := range map[string]geom.Cell{"at the feet": {X: 12, Z: 1}, "on the other side": {X: 12, Z: -1}, "ahead": {X: 12},
		"at the head": {X: 12, Y: 1, Z: 1}, "over it": {X: 12, Y: 2}} {
		var lava []geom.Cell
		for _, side := range stairDirections { // whichever way it goes
			lava = append(lava, cellAt(side.X*at.X-side.Z*at.Z, minesAt+at.Y, side.Z*at.X+side.X*at.Z))
		}
		q := inRock(t, func(world *grid.Grid) {
			for _, cell := range lava {
				testworld.Put(world, cell, "lava")
			}
		}, "stone_pickaxe", "stone_pickaxe", "stone_pickaxe", "cobblestone")
		shut := q.leaks(name, lava...)
		q.looksFor("raw_iron", 3, 20000)
		if all := q.levels(); *shut == 0 || len(all) < 2 || !all[0].isEnded {
			t.Error(name, *shut, all)
		}
		q.comesUp(cellAt(0, minesAt, 0))
	}
}

// There was lava where it wanted to stand. It took itself for caught, dug straight up and opened other lava over its head.
func TestTurnsAwayWhereTheFloorIsLava(t *testing.T) {
	t.Parallel()
	q := inRock(t, func(world *grid.Grid) {
		for _, side := range stairDirections {
			testworld.Put(world, cellAt(12*side.X, minesAt-1, 12*side.Z), "lava")
		}
	}, "stone_pickaxe", "stone_pickaxe", "stone_pickaxe")
	q.looksFor("raw_iron", 3, 20000)
	for _, b := range q.broken {
		if b.cell.Y > minesAt+1 {
			t.Fatal("it digs up", b, q.levels())
		}
	}
	if all := q.levels(); len(all) < 2 || !all[0].isEnded {
		t.Error(all)
	}
	q.comesUp(cellAt(0, minesAt, 0))
}

// It dug stairs up into a lake, and was under the water then.
func TestShutsOutTheWaterOverItsStairs(t *testing.T) {
	t.Parallel()
	const bottom = 4
	var lake []geom.Cell
	for x := -30; x <= 30; x++ {
		for z := -30; z <= 30; z++ {
			lake = append(lake, cellAt(x, bottom, z))
		}
	}
	q := inRockAt(t, -8, func(world *grid.Grid) { fill(world, -30, bottom, -30, 30, bottom+2, 30, "water") },
		"stone_pickaxe", "stone_pickaxe", "stone_pickaxe", "cobblestone")
	q.hideFrom(cellAt(-40, -14, -40), cellAt(39, 40, 39))
	shut := q.leaks("the lake", lake...)
	q.looksFor("raw_iron", 3, 20000)
	if *shut == 0 {
		t.Error("it has not come to the lake", q.levels())
	}
	q.comesUp(cellAt(0, -8, 0))
}

// What is over it can be the sea, also where its last place under the open sky was a mountain.
func TestDigsUpNoHigherThanTheGroundOfTheSea(t *testing.T) {
	q := inRock(t, asItIs, "stone_pickaxe")
	for top, want := range map[int]int{100: underTheSea, 64: underTheSea, 20: 20 - mostToCover} {
		placesOf(q.Bot).open = map[string]geom.Cell{overworld: cellAt(0, top, 0)}
		if got := highestLevel(q.Bot); got != want {
			t.Error(top, got)
		}
	}
	placesOf(q.Bot).open = nil
	if got := highestLevel(q.Bot); got != underTheSea {
		t.Error("it has never been under the open sky", got)
	}
}

func TestDoesNotBeginOnAWornPickaxe(t *testing.T) {
	q := inRock(t, asItIs, "stone_pickaxe")
	worn := protocol.ItemNamed("stone_pickaxe").With("damage", []byte{100})
	q.Inventory.Slots[bot.FirstRowSlot] = protocol.Stack{Item: worn, Count: 1}
	if got := factsOf(q.Bot).below["raw_iron"]; !got.needsNew || got.each == 0 {
		t.Error(got)
	}
	q.Inventory.Slots[bot.FirstRowSlot+1] = protocol.Stack{Item: protocol.ItemNamed("iron_pickaxe"), Count: 1}
	if got := factsOf(q.Bot).below["raw_iron"]; got.needsNew {
		t.Error("it has a good one too", got)
	}
	q.Inventory.Slots[bot.FirstRowSlot+1] = protocol.Stack{Item: protocol.ItemNamed("wooden_pickaxe"), Count: 1}
	if got := factsOf(q.Bot).below; !got["raw_iron"].needsNew {
		t.Error("a wooden one gets no iron", got)
	}
}

// ---- the planner

// inMineAtNight it has all but armor, and there is no iron to be seen.
func inMineAtNight(t *testing.T, each int) *life {
	l := newLife(t, withItems(settled, itemCounts{"iron_pickaxe": 1, "iron_sword": 1, "iron_axe": 1, "torch": 16, "cobblestone": 90,
		"oak_log": 40, "coal": 200, "furnace": 1, plan.Table: 1}))
	l.isInMine, l.stomach = true, fullFood
	l.searches["get more raw_iron"] = plan.Search{Missing: true}
	if each > 0 {
		l.below = map[string]lookingBelow{"raw_iron": {start: 400, each: each}}
	}
	return l
}

func TestLooksUnderTheGroundAtNight(t *testing.T) {
	const look = "look under the ground for raw_iron"
	for _, test := range []struct {
		name   string
		each   int
		change func(*life)
		want   string
	}{
		{"in its mine", 700, func(*life) {}, look + " 8"},
		{"also when that takes most of the night", 1500, func(*life) {}, look + " 8"},
		{"it did not work just now", 700, func(l *life) { l.refused[look] = true }, ""},
		{"in its hut", 700, func(l *life) { l.isShutIn = true }, ""},
		{"at home", 700, func(l *life) { l.isInMine, l.isInHome = false, true }, ""},
		{"hungry", 700, func(l *life) { l.stomach, l.food, l.has["beef"] = 6, 0, 0 }, ""},
	} {
		l := inMineAtNight(t, test.each)
		test.change(l)
		got := nextOf(l.ask(plan.Question{Goals: []string{"chestplate"}, Dark: 9000, Table: l.hasWorkshop()}))
		if !strings.HasPrefix(got, test.want) || test.want == "" && got != "" {
			t.Errorf("%s: %q instead of %q", test.name, got, test.want)
		}
	}
}

// By day it is a matter of the price: there is much ore below it, or it goes to look elsewhere.
func TestLooksUnderTheGroundByDayWhenThatIsCheaper(t *testing.T) {
	for each, want := range map[int]string{400: "look under the ground for raw_iron 8", 3000: "explore"} {
		l := inMineAtNight(t, each)
		if got := nextOf(l.plan("chestplate")); got != want {
			t.Errorf("%d ticks: %q instead of %q", each, got, want)
		}
	}
}

func TestMakesAPickaxeThatLasts(t *testing.T) {
	l := inMineAtNight(t, 700)
	l.has["iron_pickaxe"], l.has["stick"] = 0, 9
	q := plan.Question{Goals: []string{"chestplate"}, Dark: 9000, Table: true, Special: itemCounts{"stone_pickaxe": 1}}
	if got := nextOf(l.ask(q)); !strings.HasPrefix(got, "look under") {
		t.Error(got)
	}
	l.below["raw_iron"] = lookingBelow{start: 400, each: 700, needsNew: true}
	if got := nextOf(l.ask(q)); got != "craft at my table stone_pickaxe 1" {
		t.Error(got)
	}
}

// It places them in its tunnels. Logs for more come when few are left.
func TestMakesNoTorchesForEachOneThatItPlaces(t *testing.T) {
	for torches, want := range map[int]bool{15: false, leastTorches: false, leastTorches - 1: true, 0: true} {
		l := newLife(t, withItems(settled, itemCounts{"torch": torches, "coal": 20, "stick": 9}))
		l.isInMine = true
		if got := nextOf(l.plan("torches")); (got != "") != want {
			t.Errorf("%d torches: %q", torches, got)
		}
		if l.isInMine = false; nextOf(l.plan("torches")) == "" {
			t.Error("out of the mine it makes them all", torches)
		}
	}
}

// Alone it digs no stairs for an ore that is as common where it is, or not to be found below.
func TestStairsLeadToMoreOfIt(t *testing.T) {
	for _, test := range []struct {
		item string
		y    int
		want bool
	}{{"raw_iron", 62, true}, {"raw_iron", 14, false}, {"raw_iron", -20, false}, {"diamond", 10, true}, {"diamond", -57, false},
		{"coal", 62, false}, {"coal", 120, true}, {"coal", 10, false}} {
		if got := leadsToMore(test.item, test.y); got != test.want {
			t.Error(test.item, test.y, got)
		}
	}
}
