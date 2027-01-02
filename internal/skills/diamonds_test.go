package skills

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

// What the bot does once it has all of iron: it goes for diamonds, in its mine also at night.

const (
	lookForDiamonds = lookBelowFor + "diamond"
	deepest         = -57 // where its feet can be, over the bedrock
)

var allOfIron = itemCounts{"iron_pickaxe": 1, "iron_sword": 1, "iron_axe": 1, "iron_chestplate": 1, "iron_leggings": 1, "iron_helmet": 1,
	"iron_boots": 1, aShield: 1}

// inMineWithIron is as on a player's server at 14:28 on 1 January: in its mine at night with all of iron, and there it waited.
func inMineWithIron(t *testing.T, more itemCounts) *life {
	l := inMineAtNight(t, 700)
	l.has = withItems(l.has, allOfIron, itemCounts{"iron_ingot": ironForPickaxe, "stick": 8}, more)
	l.below["diamond"] = lookingBelow{start: 5000, each: 1500, blocks: 600, uses: 250}
	return l
}

func (l *life) atNight() *plan.Plan {
	return l.ask(plan.Question{Together: len(basicGoals), Dark: 9000, Table: l.hasWorkshop()})
}

func TestGoesForDiamondsWhenItHasAllOfIron(t *testing.T) {
	l := inMineWithIron(t, nil)
	l.wants(nextOf(l.atNight()), lookForDiamonds+" 3")
	l.wants(nextOf(l.nextGoals()), lookForDiamonds+" 3") // and by day
	for name := range allOfIron {
		l := inMineWithIron(t, nil)
		delete(l.has, name)
		for _, key := range []string{"get more raw_iron", lookBelowFor + "raw_iron", "craft at my table " + name} { // nor then
			if got := nextOf(l.atNight()); strings.Contains(got, "diamond") {
				t.Errorf("without %s: %q", name, got)
			}
			l.refused[key] = true
		}
	}
}

// With diamonds in its bag and no way to its leggings it does not make other things of them.
func TestMakesNothingOfDiamondsBeforeItHasAllOfIron(t *testing.T) {
	l := inMineWithIron(t, itemCounts{"diamond": 3, "iron_leggings": 0})
	l.refused[lookBelowFor+"raw_iron"] = true
	if got := nextOf(l.atNight()); strings.Contains(got, "diamond") {
		t.Error(got)
	}
}

// The pickaxe first, as players do, then by what a diamond does in a fight. Never more diamonds than for the next thing.
func TestWhatItMakesOfDiamonds(t *testing.T) {
	l := inMineWithIron(t, nil)
	var made []string
	for range 20 {
		step, ok := l.atNight().Next()
		if !ok || !strings.Contains(step.Key, "diamond") {
			break
		}
		if step.Key == lookForDiamonds {
			l.has["diamond"] += step.Count
		} else {
			l.do(step)
			name, _ := strings.CutPrefix(step.Key, "craft at my table ")
			made = append(made, name)
		}
		if l.has["diamond"] > 8 {
			t.Error("too many in its bag", l.has["diamond"])
		}
	}
	want := []string{"diamond_pickaxe", "diamond_sword", "diamond_boots", "diamond_chestplate", "diamond_helmet", "diamond_leggings"}
	if !slices.Equal(made, want) {
		t.Errorf("%q", made)
	}
	if step, _ := l.atNight().Next(); strings.Contains(step.Key, "diamond") {
		t.Error("it has enough", step)
	}
}

// Two of three diamonds are no sword before the pickaxe. Also not as what it can finish in a moment while it is at something else:
// two of four bots did that while they had iron in the furnace.
func TestKeepsTheFirstDiamondsForThePickaxe(t *testing.T) {
	l := inMineWithIron(t, itemCounts{"diamond": 2})
	l.wants(nextOf(l.atNight()), lookForDiamonds+" 1")
	l.smelts(3, 300, 0)
	l.underWay[0].isIn = true
	l.has["iron_ingot"] = 0
	l.wants(nextOf(l.atNight()), "fetch iron_ingot at <9 64 0>")
}

// Down there is little iron, and one pickaxe of iron does not last for the stairs and the first diamonds.
func TestTakesIronForAnotherPickaxe(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*life, *lookingBelow)
		want   string
	}{
		{"none with it", func(*life, *lookingBelow) {}, lookBelowFor + "raw_iron 3"},
		{"in its bag, not smelted", func(l *life, _ *lookingBelow) { l.has["raw_iron"] = 3 }, lookForDiamonds + " 3"},
		{"down there it smelts it", func(l *life, d *lookingBelow) { l.has["raw_iron"], d.start = 3, 0 }, "smelt at my furnace iron_ingot 3"},
		{"it has some", func(l *life, _ *lookingBelow) { l.has["iron_ingot"] = 3 }, lookForDiamonds + " 3"},
		{"its pickaxes last", func(_ *life, d *lookingBelow) { d.uses = 750 }, lookForDiamonds + " 3"},
		{"it is down there", func(_ *life, d *lookingBelow) { d.start = 0 }, lookForDiamonds + " 3"}, // not up and down again
	} {
		l := inMineWithIron(t, nil)
		delete(l.has, "iron_ingot")
		there := l.below["diamond"]
		test.change(l, &there)
		l.below["diamond"] = there
		if got := nextOf(l.atNight()); got != test.want {
			t.Errorf("%s: %q instead of %q", test.name, got, test.want)
		}
	}
}

// It makes the next pickaxe where it is, and does not begin without one that lasts, nor when it is short of food.
func TestEndsTheWorkInTime(t *testing.T) {
	for _, test := range []struct {
		name string
		uses int
		more itemCounts
		food int
		want string
	}{
		{"its pickaxe lasts", 90, itemCounts{"iron_ingot": 0}, 30, lookForDiamonds + " 3"},
		{"it makes another one", 20, itemCounts{"iron_ingot": 3}, 30, "craft at my table iron_pickaxe 1"},
		{"it smelts for it", 20, itemCounts{"iron_ingot": 0, "raw_iron": 3}, 30, "smelt at my furnace iron_ingot 3"},
		{"there is no iron", 20, itemCounts{"iron_ingot": 0}, 30, ""},
		{"it gets hungry", 90, nil, 0, ""},
	} {
		l := inMineWithIron(t, test.more)
		delete(l.has, "beef")
		l.food, l.stomach = test.food, 12
		l.refused[lookBelowFor+"raw_iron"] = true
		l.below["diamond"] = lookingBelow{each: 1500, blocks: 400, uses: test.uses, needsNew: test.uses < leastUses}
		q := plan.Question{Goals: []string{"iron tools", "iron to take along", "diamond pickaxe"}, Dark: 9000, Table: true, Has: maps.Clone(l.has),
			Special: itemCounts{"iron_pickaxe": 1}, Refused: l.refused, Searches: l.searches}
		delete(q.Has, "iron_pickaxe") // it is worn: a tool, but no material
		l.wants(nextOf(newPlanner().Make(context.Background(), l.look(), q)), test.want)
	}
}

// ---- how deep

// Lava lakes begin at y -55. Two more diamonds in a hundred steps are not worth the tunnels that end there.
func TestDigsForDiamondsJustAboveTheLavaLakes(t *testing.T) {
	const aboveTheLakes = -53 // the floor under its feet is at -54
	diamondTools := rockWork{soft: 16, hard: 23}
	inVain := level{item: "diamond", from: cellAt(0, aboveTheLakes, 0), to: cellAt(64, aboveTheLakes, 0), steps: 64}
	for name, test := range map[string]struct {
		work rockWork
		old  []level
	}{"iron": {work: ironTools}, "diamond": {work: diamondTools}, "after tunnels in vain": {ironTools, slices.Repeat([]level{inVain}, 9)}} {
		// On the whole way down, and when it is there or too deep, it has the same aim: it does not go up and down.
		for y := 30; y >= aboveTheLakes-1; y-- {
			if _, got, ok := lookBelow("diamond", cellAt(0, y, 0), deepest, underTheSea, test.work, test.old); !ok || got != aboveTheLakes {
				t.Errorf("%s: from %d to %d", name, y, got)
			}
		}
	}
	if oreInStep("diamond", deepest) <= oreInStep("diamond", aboveTheLakes) {
		t.Error("there is more below, only the lava is in the way")
	}
}

// What a tunnel met in natural rock of the official server: 49476 steps at each height.
func TestHowOftenATunnelComesToLava(t *testing.T) {
	for y, want := range map[int]float64{-58: 0.0041, -57: 0.0047, -56: 0.0049, -55: 0.0046, -54: 0.0037, -53: 0, -40: 0, 14: 0} {
		if got := lavaAt(y); got < want/1.3 || got > want*1.3 {
			t.Error(y, got, want)
		}
	}
}

// The price of another ore stays as it was where the bot gets its iron and coal.
func TestLavaChangesNothingHigherUp(t *testing.T) {
	for _, item := range []string{"raw_iron", "coal"} {
		for y := lavaLakes + 1; y < 60; y++ {
			if got, want := ironTools.ticksForOre(item, y), ironTools.level(y)/oreInStep(item, y); got != want {
				t.Error(item, y, got, want)
			}
		}
	}
}

// The facts have what the planner asks for.
func TestKnowsWhetherItsPickaxesLast(t *testing.T) {
	q := inRock(t, asItIs, "iron_pickaxe")
	one := factsOf(q.Bot).below["diamond"]
	if one.uses != 250 || one.blocks <= one.uses || one.start < farDown || one.needsNew {
		t.Error("one of iron is not enough for the way down and 8 diamonds", one)
	}
	q.Inventory.Slots[bot.FirstRowSlot+1] = protocol.Stack{Item: protocol.ItemNamed("diamond_pickaxe"), Count: 1}
	if all := factsOf(q.Bot).below["diamond"]; all.uses != 250+1561 || all.blocks > all.uses {
		t.Error(all)
	}
}

// Its pickaxe broke on the way, and for that the step was refused: then it went up 54 blocks for more iron and came back.
func TestABrokenPickaxeIsNoReasonToGoUp(t *testing.T) {
	q := inRock(t, asItIs, "iron_pickaxe")
	q.EachTick(func() {
		if slot, ok := q.Inventory.Find("iron_pickaxe"); ok && len(q.broken) >= 9 {
			q.Inventory.Slots[slot] = protocol.Stack{}
		}
	})
	q.wants(q.looksFor("diamond", 3, 20000), "")
	if len(q.broken) != 9 {
		t.Error(len(q.broken), q.levels())
	}
	if got := q.looksFor("diamond", 3, 2000).Detail; !strings.Contains(got, "no tool") {
		t.Errorf("without any it has not even begun: %q", got)
	}
}

// The way down costs up to 350 blocks. It broke the only pickaxe of iron on each of them, with one of stone in the bag.
func TestTakesPickaxesOfStoneForTheWay(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*lookingBelow)
		want   string
	}{
		{"a long way", func(*lookingBelow) {}, "craft at my table stone_pickaxe 3"},
		{"a short one", func(d *lookingBelow) { d.way = 100 }, "craft at my table stone_pickaxe 1"},
		{"some last for a part", func(d *lookingBelow) { d.others = 131 }, "craft at my table stone_pickaxe 2"},
		{"those that it has last", func(d *lookingBelow) { d.others = 350 }, lookForDiamonds + " 3"},
		{"it is down there", func(d *lookingBelow) { d.start = 0 }, lookForDiamonds + " 3"},
		{"it has one of diamond", func(d *lookingBelow) { d.uses = 1561 }, lookForDiamonds + " 3"},
	} {
		l := inMineWithIron(t, nil)
		there := l.below["diamond"]
		there.way = 325
		test.change(&there)
		l.below["diamond"] = there
		if got := nextOf(l.atNight()); got != test.want {
			t.Errorf("%s: %q instead of %q", test.name, got, test.want)
		}
	}
	l := inMineWithIron(t, nil) // before it has all of iron, it makes none
	l.below["diamond"] = lookingBelow{start: 8000, way: 325}
	delete(l.has, "iron_boots")
	if got := nextOf(l.atNight()); strings.Contains(got, wayPickaxe) {
		t.Error(got)
	}
}

// When it has made all that it wants of diamonds, it takes nothing along for them any more.
func TestTakesNothingAlongWhenItHasAllOfDiamonds(t *testing.T) {
	l := inMineWithIron(t, nil)
	l.below["diamond"] = lookingBelow{start: 8000, way: 325, blocks: 620}
	maps.Copy(l.has, madeOfDiamonds)
	delete(l.has, "raw_iron")
	delete(l.has, "iron_ingot")
	if got := nextOf(l.atNight()); strings.Contains(got, wayPickaxe) || strings.Contains(got, "raw_iron 3") {
		t.Error(got)
	}
	q := inRock(t, asItIs, "stone_pickaxe", "stone_pickaxe", "iron_axe", "diamond")
	for i, name := range slices.Sorted(maps.Keys(madeOfDiamonds)) {
		q.Inventory.Slots[bot.MainSlot+10+i] = one(name)
	}
	if more := notNeeded(q.Bot); !maps.Equal(more, map[string]int{"stone_pickaxe": 1, "diamond": 1}) {
		t.Error(more)
	}
}

// What stone gets it digs with stone, and only for ore that needs iron.
func TestSparesThePickaxeOfIron(t *testing.T) {
	for _, test := range []struct {
		item string
		has  []string
		want string // that wears out
	}{
		{"diamond", []string{"iron_pickaxe", "stone_pickaxe"}, "stone_pickaxe"},
		{"diamond", []string{"iron_pickaxe"}, "iron_pickaxe"},
		{"diamond", []string{"diamond_pickaxe", "stone_pickaxe"}, "diamond_pickaxe"},
		{"raw_iron", []string{"iron_pickaxe", "stone_pickaxe"}, "iron_pickaxe"}, // as before
	} {
		q := inRock(t, asItIs, test.has...)
		held := map[string]int{}
		q.EachTick(func() {
			if len(q.broken) > held["all"] {
				held["all"]++
				held[q.Inventory.Held().Name()]++
			}
		})
		q.looksFor(test.item, 1, 20000)
		if held["all"] < 20 || held[test.want] != held["all"] {
			t.Error(test, held)
		}
	}
}

// Not for each meal from y -53 to the animals, but when half of its food is gone. Then it takes all that belongs to its stock.
func TestStaysAtTheDiamondsWithEnoughToEat(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*life)
		want   string
	}{
		{"food is left, of 60", func(l *life) { l.has["cooked_beef"] = 7 }, lookForDiamonds + " 3"},
		{"32 of 60", func(l *life) { l.has["cooked_beef"] = 4 }, lookForDiamonds + " 3"},
		{"half is gone", func(l *life) { l.has["cooked_beef"] = 3 }, "get more meat 3"},
		{"up there", func(l *life) { l.has["cooked_beef"], l.isInMine = 7, false }, "get more meat 3"},
		{"logs are left", func(l *life) { l.has["oak_log"] = 15 }, lookForDiamonds + " 3"},
		{"few logs", func(l *life) { l.has["oak_log"] = 7 }, "get more logs 25"},
		{"before it has all of iron", func(l *life) { l.has["cooked_beef"] = 7; delete(l.has, "iron_boots") }, "get more meat 3"},
	} {
		l := inMineWithIron(t, itemCounts{"cooked_beef": 8})
		delete(l.has, "beef")
		test.change(l)
		if got := nextOf(l.nextGoals()); got != test.want {
			t.Errorf("%s: %q instead of %q", test.name, got, test.want)
		}
	}
}

// On a tree, and on rock over gravel, an order ended after some steps without any ore, and that counted as done: 30 a minute for the
// whole day, and nothing else got its turn.
func TestLooksNoMoreWhereItComesNoCloser(t *testing.T) {
	const y = 24
	for name, change := range map[string]func(world *grid.Grid){
		"on a tree": func(w *grid.Grid) {
			fill(w, -40, 10, -40, 40, 47, 40, "air")
			fill(w, -2, y-2, -2, 2, y-2, 2, "stone")
			fill(w, -1, y-1, -1, 1, y-1, 1, "stone")
		},
		"over gravel": func(w *grid.Grid) {
			fill(w, -40, y, -40, 40, 47, 40, "air")
			fill(w, -40, y-8, -40, 40, y-4, 40, "gravel")
		},
	} {
		q := inRockAt(t, y, change, "iron_pickaxe")
		done := 0
		for ; done < 30 && q.looksFor("diamond", 3, 3000).Detail == ""; done++ {
		}
		if done > 6 { // each one goes a block down at least
			t.Errorf("%s: %d orders in a row were done without any ore, %d blocks dug", name, done, len(q.broken))
		}
	}
}

// Otherwise it would put them into its chest, and make new ones or take them out again.
func TestKeepsWhatItNeedsForDiamonds(t *testing.T) {
	q := inRock(t, asItIs, "stone_pickaxe", "stone_pickaxe", "stone_pickaxe", "iron_pickaxe")
	if more := notNeeded(q.Bot); more["stone_pickaxe"] != 2 { // as before
		t.Error(more)
	}
	for i, name := range slices.Sorted(maps.Keys(allOfIron)) {
		if name != "iron_pickaxe" {
			q.Inventory.Slots[bot.MainSlot+i] = protocol.Stack{Item: protocol.ItemNamed(name), Count: 1}
		}
	}
	q.Inventory.Slots[bot.MainSlot+20] = protocol.Stack{Item: protocol.ItemNamed("diamond"), Count: 10}
	if more := notNeeded(q.Bot); !maps.Equal(more, map[string]int{"diamond": 2}) { // eight are for the chestplate
		t.Error(more)
	}
}

// At the height it does not give up at the first bed of gravel: everything else is far above. But it does not dig there for ever.
func TestTriesAgainInABedOfGravel(t *testing.T) {
	const y = -9 // the lowest in this world, and the best
	q := inRockAt(t, y, func(w *grid.Grid) {
		fill(w, -40, -16, -40, 40, y-1, 40, "gravel")
		fill(w, -1, y-1, -1, 1, y-1, 1, "stone")
	}, "iron_pickaxe")
	q.Dimension.MinY = -16
	q.hideFrom(cellAt(-40, -16, -40), cellAt(40, y+7, 40))
	done, last := 0, bot.Outcome{}
	for ; done < 30; done++ {
		if last = q.looksFor("diamond", 3, 6000); last.Detail != "" {
			break
		}
	}
	if done == 0 || done > 6 || q.Body.Position.Y > y+1 {
		t.Error(done, last, q.Body.Position, q.broken)
	}
}

// Chickens are 120 blocks above it. On the way down it still gets its arrows first.
func TestDoesNotGoUpForArrowsFromTheDiamonds(t *testing.T) {
	for start, wants := range map[int]bool{0: false, 5000: true} {
		l := inMineWithIron(t, itemCounts{aBow: 1})
		l.below["diamond"] = lookingBelow{start: start, each: 1500, blocks: 600, uses: 250}
		if got := len(textsOf(l.plan("arrows"))) > 0; got != wants {
			t.Errorf("%d ticks above them: %v", start, got)
		}
	}
}
