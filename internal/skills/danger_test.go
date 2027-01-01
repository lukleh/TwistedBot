package skills

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

const (
	bareSkin, inIron        = 1, 0.48
	stoneSword, ironSword   = 5.0 / 13, 6.0 / 13
	stillNight, soonMorning = 9323, 1000
)

// afterTheSecondDeath is the bot at home at 17:31:07 in the log of 1 January: 8 ingots are in the furnace, the other iron of
// its chest is in its bag, it has nothing to eat and knows of no animal.
func afterTheSecondDeath(t *testing.T) *life {
	l := newLife(t, itemCounts{"oak_log": 26, "cobblestone": 64, "raw_iron": 24, "torch": 16, "stone_pickaxe": 1, "stone_sword": 1,
		"stone_axe": 1, "stick": 7, "oak_planks": 26, "birch_planks": 4, aChest: 1})
	l.livesAt(10)
	l.hasInChest(itemCounts{"oak_log": 60, "cobblestone": 300, "coal": 40})
	l.isInHome, l.isInMine, l.isBurning, l.seesMeat = true, true, true, false // there is rock over the house
	l.smelts(8, 5, 1533)
	l.underWay[0].isIn = true
	return l
}

func (l *life) wellEquipped() {
	l.has = withItems(l.has, itemCounts{"cooked_beef": 20, "iron_pickaxe": 1, "iron_sword": 1, "iron_axe": 1, "iron_chestplate": 1,
		"iron_leggings": 1, "iron_helmet": 1, "iron_boots": 1, "shield": 1, "raw_iron": 0})
	l.underWay, l.isBurning = nil, false
}

// weighsDanger as factsOf does, with what it has. It wears its armor.
func (l *life) weighsDanger() {
	b := bot.New("Boss")
	b.Status.GameMode, b.Status.IsKnown, b.Status.Health, b.Status.Food = bot.Survival, true, fullHealth, l.stomach
	slot := bot.MainSlot
	for name, count := range l.has {
		at := slot
		if i := slices.IndexFunc(armorPieces[:], func(piece string) bool { return strings.HasSuffix(name, "_"+piece) }); i >= 0 {
			at = firstArmorSlot + i
		} else {
			slot++
		}
		b.Inventory.Slots[at] = protocol.Stack{Item: protocol.ItemNamed(name), Count: count}
	}
	l.danger, l.safer = dangerFor(b), saferWith(b)
}

func (l *life) at(dark int) *plan.Plan {
	l.weighsDanger()
	return l.ask(plan.Question{Together: len(basicGoals), Stays: len(l.underWay) > 0, Dark: dark, Late: dark > 0, Table: l.hasWorkshop(),
		Safer: l.safer})
}

// afterCrafting is what it does when it has prepared what it can, also for its stocks.
func (l *life) afterCrafting(dark int) string {
	for next := nextOf(l.at(dark)); strings.HasPrefix(next, "craft") || strings.HasPrefix(next, "take out"); next = nextOf(l.at(dark)) {
		l.do(mustNext(l.at(dark)))
	}
	return nextOf(l.at(dark))
}

func TestPriceOfDanger(t *testing.T) {
	naked := condition{fullHealth, fullFood, bareSkin, stoneSword}
	last := naked.price()
	for _, better := range []struct {
		name string
		condition
	}{
		{"with food", condition{fullHealth, fullFood + enoughFood, bareSkin, stoneSword}},
		{"in iron too", condition{fullHealth, fullFood + enoughFood, inIron, stoneSword}},
	} {
		if price := better.price(); price >= last {
			t.Errorf("%s: %d, before %d", better.name, price, last)
		} else {
			last = price
		}
	}
	if last != 0 {
		t.Error("who is well equipped is slowed down by", last)
	}
	for _, worse := range []condition{{9, 16, bareSkin, stoneSword}, {fullHealth, fullFood, bareSkin, 0.1}} {
		if worse.price() <= naked.price() || worse.price() > costOfDeath {
			t.Error(worse, worse.price())
		}
	}
}

// It went for more iron at once, naked and without food, and died with all of it. All that it has lost lay there as iron.
func TestMakesArmorOfWhatIsThereBeforeItGoesNaked(t *testing.T) {
	l := afterTheSecondDeath(t)
	if next := l.afterCrafting(stillNight); next != "" {
		t.Errorf("%q instead of a rest until the iron is ready", next)
	}
	l.underWay[0].wait = 0
	l.wants(nextOf(l.at(stillNight)), "fetch iron_ingot at <9 64 0>")
	l.underWay, l.isBurning = nil, false
	l.has["iron_ingot"] = 8
	for range 40 { // the night is long enough for all of it
		step, ok := l.at(stillNight).Next()
		if !ok || strings.HasPrefix(step.Key, "get more") {
			break
		}
		l.has["coal"] = 9
		l.do(step)
	}
	for _, piece := range armors {
		if l.has["iron_"+piece] == 0 {
			t.Errorf("no %s before %q", piece, l.done)
		}
	}
}

// Its iron is in two furnaces, and both of them count. Only then it goes for more.
func TestWaitsForTheIronOfAllItsFurnacesBeforeItGoesNaked(t *testing.T) {
	for _, burns := range []bool{true, false} {
		l := afterTheSecondDeath(t)
		l.has = withItems(l.has, itemCounts{"raw_iron": 0, "iron_pickaxe": 1, "iron_sword": 1, "iron_axe": 1, "shield": 1})
		l.underWay, l.isBurning, l.stands = nil, false, map[string]bool{aTable: true}
		for i, count := range []int{8, 7} {
			l.smeltsToo(fmt.Sprintf("fetch iron_ingot at <%d 64 0>", i), count, 1500)
		}
		if !burns {
			l.underWay = nil
		}
		next, steps := l.afterCrafting(stillNight), strings.Join(textsOf(l.at(stillNight)), ",")
		if !burns {
			l.wants(next, "get more raw_iron 8")
		} else if next != "" || !strings.Contains(steps, "iron_chestplate") || !strings.Contains(steps, "iron_leggings") {
			t.Errorf("%q, %s", next, steps)
		}
	}
}

// A sword makes the way to more iron safer, but it took two of the three ingots from the first iron pickaxe. With five
// it gets both, and with two the sword is all that it can have safely. Iron that is not smelted yet goes the same way.
func TestTakesNoIronFromItsPickaxeForASword(t *testing.T) {
	for _, c := range []struct {
		iron    int
		burns   bool
		pickaxe bool // is made, and before the sword
	}{{3, true, true}, {4, true, true}, {5, true, false}, {2, true, false}, {3, false, true}, {2, false, false}} {
		l := newLife(t, itemCounts{"white_bed": 1, "cooked_beef": 20, "oak_planks": 60, "dirt": 24, "stone_pickaxe": 1, "stone_sword": 1,
			"stone_axe": 1, "torch": 16, "oak_log": 32, "cobblestone": 64, "furnace": 1, "crafting_table": 1, "stick": 9})
		if c.burns {
			l.stands = map[string]bool{aTable: true}
			l.smeltsToo("fetch iron_ingot at <1 64 0>", c.iron, c.iron*smeltingTicks)
		} else {
			l.has["raw_iron"], l.has["torch"] = c.iron, 1 // the coal for more is a way into danger
		}
		first := ""
		for _, step := range textsOf(l.at(0)) {
			if first == "" && strings.Contains(step, "craft") && strings.Contains(step, " iron_") {
				first = step
			}
		}
		if l.danger == 0 || l.safer["iron sword"] == 0 {
			t.Error("no danger for it")
		}
		if want := map[bool]string{true: "iron_pickaxe", false: "iron_sword"}[c.pickaxe]; !strings.Contains(first, want) {
			t.Errorf("%+v: %q first, in %v", c, first, l.at(0))
		}
	}
}

// Two of its three ingots are ready, and the sword would take a moment.
func TestWaitsForTheLastIngotOfItsPickaxe(t *testing.T) {
	for _, c := range []struct {
		iron, wait int
		makes      string
	}{{3, 250, "iron_pickaxe"}, {2, 150, "iron_sword"}} { // for the meat that it sees it would be away longer
		l := newLife(t, itemCounts{"cooked_beef": 20, "oak_planks": 15, "stone_pickaxe": 1, "stone_sword": 1, "stone_axe": 1,
			"torch": 16, "oak_log": 30, "cobblestone": 64, "stick": 9, aChest: 1})
		l.livesAt(10)
		l.hasInChest(itemCounts{})
		l.searches["get more logs"], l.searches["get more cobblestone"] = plan.Search{Missing: true}, plan.Search{Missing: true}
		l.smeltsToo("fetch iron_ingot at <1 64 0>", c.iron, c.wait)
		made := l.at(0)
		if l.danger == 0 {
			t.Error("no danger for it")
		}
		if steps := textsOf(made); !strings.HasPrefix(steps[0], "fetch") || !strings.Contains(steps[1], c.makes) {
			t.Errorf("%d ingots: %v", c.iron, made)
		}
		l.wants(waitsInstead(startAlone(t).Bot, l.look(), mustNext(made), made.Steps()).Key, "fetch iron_ingot at <1 64 0>")
	}
}

func (l *life) smeltsToo(key string, count, wait int) {
	l.underWay = append(l.underWay, arriving{key: key, way: 5, wait: wait, isIn: true,
		fetch: func(int) bot.Order { return bot.Order{} },
		gives: []plan.Amount{{Item: "iron_ingot", Count: count}, {Item: "furnace", Count: 1}}})
}

func TestGetsFoodFirstByDay(t *testing.T) {
	l := afterTheSecondDeath(t)
	l.isInMine = false
	if next := l.afterCrafting(0); !strings.HasPrefix(next, "get more logs") { // and stays near the furnace meanwhile
		t.Errorf("%q", next)
	}
	l.underWay, l.isBurning, l.has["raw_iron"] = nil, false, 0 // nothing is left for armor
	l.wants(l.afterCrafting(0), "explore")
	l.seesMeat = true
	l.wants(nextOf(l.at(0)), "get more meat 3")
}

func TestGoesMiningAsBeforeWhenWellEquipped(t *testing.T) {
	for _, dark := range []int{0, stillNight} {
		l := afterTheSecondDeath(t)
		l.wellEquipped()
		l.wants(nextOf(l.at(dark)), "get more raw_iron 8")
		if l.danger != 0 {
			t.Error(l.danger)
		}
	}
}

// Nothing is forbidden: with nothing else to do it goes, or it would sit at home and starve.
func TestGoesIntoDangerWhenAllElseCostsMore(t *testing.T) {
	bare := func(dark int) string {
		l := afterTheSecondDeath(t)
		l.underWay, l.isBurning, l.has["raw_iron"] = nil, false, 0
		return l.afterCrafting(dark)
	}
	if next := bare(stillNight); !strings.HasPrefix(next, "get more raw_iron") {
		t.Errorf("a long night: %q", next)
	}
	if next := bare(soonMorning); next != "" {
		t.Errorf("just before the morning: %q", next)
	}
	l := afterTheSecondDeath(t) // a land without animals
	l.underWay, l.isBurning, l.isInMine, l.meets = nil, false, false, meetsNothing
	l.has["raw_iron"] = 0
	for range 60 {
		if step := mustNext(l.at(0)); strings.HasPrefix(step.Key, "get more raw_iron") {
			break
		} else {
			l.do(step)
		}
	}
	if l.legs < 8 || l.legs > 24 {
		t.Errorf("it goes for iron after %d legs: %q", l.legs, l.done)
	}
}

// A weak bot went for all the iron that it will ever want at once, 32 instead of 8, and would have carried it home without
// having made anything of it. To go later makes nothing safer.
func TestTakesNoMoreAtOnceWhenItIsWeak(t *testing.T) {
	for _, dark := range []int{0, stillNight} {
		for _, hasHome := range []bool{true, false} {
			l := newLife(t, withItems(forIron, itemCounts{"beef": 0, "cooked_beef": 8, "raw_iron": 0}))
			l.isInMine = true
			if hasHome {
				l.livesAt(10)
			}
			l.has["chest"] = 0
			l.hasInChest(nil)
			l.wants(l.afterCrafting(dark), "get more raw_iron 8")
			if l.danger == 0 {
				t.Error("it is not weak")
			}
		}
	}
}

// For who has food nothing but iron makes the way safer, so he gets it as soon as without any danger.
func TestABeginnerGetsItsPickaxeAsSoonAsBefore(t *testing.T) {
	for _, c := range []struct {
		sheep   int // legs until it meets some
		animals bool
	}{{1, true}, {6, true}, {1000, true}, {1000, false}} {
		took := map[bool]int{}
		for _, isMortal := range []bool{true, false} {
			l := newLife(t, nil)
			l.canBuild, l.seesMeat = true, c.animals
			l.meets = func(leg int) {
				if leg%c.sheep == 0 {
					l.sheep["white_wool"] = 3
				}
			}
			for l.has["iron_pickaxe"] == 0 && took[isMortal] < 100000 {
				made := l.at(0)
				if !isMortal {
					l.danger, l.safer = 0, nil
					made = l.ask(plan.Question{Together: len(basicGoals)})
				}
				step := mustNext(made)
				if step.Key == "build my home" {
					l.livesAt(10)
					l.isInHome = false
					took[isMortal] += step.Ticks
					continue
				}
				if step.Key == "place my chest" {
					l.hasInChest(itemCounts{})
					continue
				}
				took[isMortal] += max(1, step.Ticks)
				l.do(step)
			}
		}
		if longer := took[true] - took[false]; longer > 0 && c.animals || longer > ticksToFind {
			t.Errorf("%+v: after %d ticks instead of %d", c, took[true], took[false])
		}
	}
}

// Ore in a cliff is no way into a cave, and stone is everywhere.
func TestOreUnderTheOpenSkyIsNoDanger(t *testing.T) {
	l := newLife(t, nil)
	l.danger = 5000
	for _, c := range []struct {
		item   string
		danger int
	}{{"raw_iron", 5000}, {"coal", 0}, {"cobblestone", 0}} {
		l.outside = map[string]bool{"coal": true}
		way := diggingWay(l.look(), c.item, 1)
		if got := way[len(way)-1].(plan.Step).Danger; got != c.danger {
			t.Errorf("%s: %d", c.item, got)
		}
	}
	a := startAlone(t)
	here := feetOf(a.Bot)
	testworld.Fill(a.Grid, here.Offset(5, 0, 0), here.Offset(5, 0, 0), "coal_ore")
	testworld.Fill(a.Grid, here.Offset(0, -2, 0), here.Offset(0, -2, 0), "iron_ore")
	if got := oresOutside(a.Bot); !got["coal"] || got["raw_iron"] {
		t.Error(got)
	}
}

// It dug on for two and a half minutes with 9 health and nothing to eat. No alarm comes here, only its state is another one.
func TestPlansAnewWhenItIsHurtInTheMiddleOfAStep(t *testing.T) {
	for _, c := range []struct {
		health float64
		food   int
		bread  int
		trips  int
	}{{9, 15, 0, 2}, {18, 20, 0, 1}, {9, 20, 20, 1}} {
		w := startCommuter(t, nil, goThere)
		w.gets(c.bread)
		w.Apply(protocol.SetHealth{Health: fullHealth, Food: fullFood})
		w.livesUntil("half of the way", w.passes(12))
		w.Apply(protocol.SetHealth{Health: c.health, Food: c.food})
		w.livesUntil("there", w.passes(39))
		if w.trips != c.trips {
			t.Errorf("%+v: begun %d times", c, w.trips)
		}
	}
}

// It is well, but what made the way safe is gone.
func TestPlansAnewWhenItHasLostItsSword(t *testing.T) {
	for isLost, trips := range map[bool]int{true: 2, false: 1} {
		w := startCommuter(t, nil, goThere)
		w.gets(20)
		w.Inventory.Slots[bot.MainSlot+1] = one("iron_sword")
		w.livesUntil("half of the way", w.passes(12))
		if isLost {
			w.Inventory.Slots[bot.MainSlot+1] = protocol.Stack{}
		}
		w.livesUntil("there", w.passes(39))
		if w.trips != trips {
			t.Errorf("lost %v: begun %d times", isLost, w.trips)
		}
	}
}

// A step that it has begun from its bed is in the middle of a need. There it dug on with 9 health until it had its iron. And
// with 12 health, which is enough in the light of its home but not in the dark, it turned back though nothing had happened.
func TestLeavesAStepOfTheNightOnlyWhenItIsWorse(t *testing.T) {
	for _, c := range []struct {
		health, later float64
		work          int // tick at which there is some
		isThere       bool
	}{{20, 9, 13000, false}, {20, 9, 14000, false}, {20, 20, 14000, true}, {12, 12, 13000, true}, {12, 12, 14000, true}} {
		a := livesAtHome(t)
		fill(a.Grid, -40, 8, -40, 40, 12, 40, "stone") // it lives under the ground
		far, trips, isThere := origin.Offset(24, 0, 24), 0, false
		a.planner.Goal("far", func(facts) []plan.Way {
			if isThere || a.now < c.work {
				return []plan.Way{{}}
			}
			step := simpleStep("go far", 100, func(j *bot.Job) {
				trips++
				(&Trip{Goals: []geom.Cell{far}, CanLeave: true}).Go(j)
				isThere = true
			})
			step.Inside = true
			return []plan.Way{{step}}
		})
		a.Status.GameMode, a.Status.IsKnown, a.Status.Health, a.Status.Food = bot.Survival, true, c.health, 15
		a.Jobs.Give(Live())
		a.until(13000, 13001)
		for now := 13001; now < 16000; now += 20 {
			if a.until(now, now+20); trips > 0 && far.Vec().Distance(a.Body.Position) < 18 {
				a.Status.Health = c.later
			}
		}
		if isThere != c.isThere || trips != 1 || !isInHome(a.Bot) {
			t.Errorf("%+v: there %v, begun %d times, now at %v", c, isThere, trips, a.Body.Position)
		}
	}
}

func (w *commuter) gets(bread int) {
	if bread > 0 {
		w.Inventory.Slots[bot.MainSlot] = protocol.Stack{Item: protocol.ItemNamed("bread"), Count: bread}
	}
}

// ---- with its stocks, finds and furnaces

// untilItLooks is how many ticks it works with what is here before it goes to look for what is not.
func (l *life) untilItLooks() (ticks int) {
	l.t.Helper()
	for range 200 {
		step := mustNext(l.at(0))
		if step.Key == "explore" {
			return ticks
		}
		ticks += max(1, step.Ticks)
		l.do(step)
	}
	l.t.Fatal("it never looks", l.done)
	return 0
}

// No goal needs the meat for its stock, so it does not run far for that while it is weak. In the end it goes, as nothing is
// forbidden. The price of it is the danger, and who is well equipped goes as soon as before.
func TestAWeakBotLooksLaterForAStock(t *testing.T) {
	took := map[string]int{}
	for _, state := range []string{"no danger", "well equipped", "naked"} {
		l := newLife(t, withItems(hasEverything, itemCounts{"oak_log": 200, "cobblestone": 64, "coal": 200, "raw_iron": 0, "torch": 200}))
		l.seesMeat = false
		for _, key := range []string{"get more raw_iron", lookBelowFor + "raw_iron"} {
			l.refused[key] = true
		}
		if state == "naked" {
			for _, piece := range armors {
				delete(l.has, "diamond_"+piece)
			}
		}
		if l.weighsDanger(); (l.danger > 0) != (state == "naked") {
			t.Fatalf("%s: the danger is %d", state, l.danger)
		}
		if took[state] = l.untilItLooks(); state == "naked" && took[state] < took["no danger"]+l.danger/2 {
			t.Errorf("naked it looks after %d ticks, instead of %d, with a danger of %d", took[state], took["no danger"], l.danger)
		}
	}
	if took["well equipped"] != took["no danger"] {
		t.Error("it is held back", took)
	}
}

// After a death its spares lie in its chest. It puts them on before it goes for the ore that it has the least of.
func TestWearsItsSparesBeforeItGoesForItsStocks(t *testing.T) {
	l := newLife(t, withItems(hasEverything, itemCounts{"coal": 0, "raw_iron": 0, "iron_chestplate": 0, "iron_leggings": 0, "iron_helmet": 0, "iron_boots": 0}))
	for _, piece := range armors {
		delete(l.has, "diamond_"+piece)
	}
	l.livesAt(200)
	l.hasInChest(itemCounts{"iron_chestplate": 1, "iron_leggings": 1, "iron_helmet": 1, "iron_boots": 1})
	for range 20 {
		step := mustNext(l.at(0))
		if step.Danger > 0 {
			break
		}
		l.do(step)
	}
	for _, piece := range armors {
		if l.has["iron_"+piece] != 1 {
			t.Errorf("no %s: %q", piece, l.done)
		}
	}
}

// Of its ingots it makes what it wears, and only then a second sword.
func TestMakesItsArmorBeforeASpare(t *testing.T) {
	l := newLife(t, withItems(hasEverything, itemCounts{"oak_log": 200, "coal": 200, "raw_iron": 100, "torch": 200, "cooked_beef": 100,
		"iron_ingot": 64, "iron_chestplate": 0}))
	delete(l.has, "diamond_chestplate")
	for range 20 {
		step := mustNext(l.at(0))
		if step.Danger > 0 {
			t.Fatalf("%v before %q", step, l.done)
		}
		if l.do(step); strings.Contains(step.Key, " iron_") && strings.HasPrefix(step.Key, "craft") {
			l.wants(step.Key, "craft at my table iron_chestplate")
			return
		}
	}
	t.Error("no chestplate", l.done)
}

// Its armor is ready in 10 s. The way to the ore is too dangerous without it, and for what is safe it would be away longer.
func TestWaitsForItsArmorThatIsReadySoon(t *testing.T) {
	for wait, waits := range map[int]bool{200: true, 1500: false} {
		l := afterTheSecondDeath(t)
		l.isInMine = false
		l.underWay[0].wait = wait
		l.afterCrafting(0)
		made := l.at(0)
		got := waitsInstead(startAlone(t).Bot, l.look(), mustNext(made), made.Steps())
		if got.Danger > 0 || strings.HasPrefix(got.Key, "fetch iron_ingot") != waits {
			t.Errorf("ready in %d ticks: %v", wait, got)
		}
	}
}

// Going for a find has the same price of danger as going for ore in a plan. On the server it went naked for two iron at the end
// of a dark tunnel, with the iron for a chestplate in its bag. On a way to ore it is there anyway, and only the time counts.
func TestWeighsTheDangerOfAFind(t *testing.T) {
	t.Parallel()
	iron := func(w *grid.Grid) { fill(w, 9, 1, 18, 9, 1, 18, "iron_ore") }
	for _, c := range []struct {
		name                     string
		isOpen, isArmed, isOnWay bool
		ore                      func(*grid.Grid)
		item                     string
		takes                    bool
	}{
		{"naked in the dark", false, false, false, iron, "raw_iron", false},
		{"in iron in the dark", false, true, false, iron, "raw_iron", true},
		{"naked under the open sky", true, false, false, iron, "raw_iron", true},
		{"naked, for diamonds", false, false, false, diamonds, "diamond", false},
		{"naked, for diamonds on its way to ore", false, false, true, diamonds, "diamond", true},
		{"naked, for a little iron on its way to ore", false, false, true, iron, "raw_iron", false},
	} {
		world := cave(2)
		if c.isOpen {
			world = meadow()
		}
		c.ore(world)
		m := startMiner(t, world, "iron_pickaxe")
		m.Status.GameMode, m.Status.IsKnown, m.Status.Health, m.Status.Food = bot.Survival, true, 9, 15
		m.Inventory.Slots[30] = protocol.Stack{Item: protocol.ItemNamed("cooked_beef"), Count: 1}
		m.has("raw_iron", 8)
		if c.isArmed {
			for i, piece := range armorPieces {
				m.Inventory.Slots[firstArmorSlot+i] = one("iron_" + piece)
			}
			m.Inventory.Slots[bot.MainSlot+5], m.Status.Health, m.Status.Food = one("iron_sword"), fullHealth, fullFood
		}
		m.wants(m.ends(onItsOwn(func(j *bot.Job) {
			f := &livingOf(m.Bot).finds
			livingOf(m.Bot).step = newUnderway(j)
			livingOf(m.Bot).step.leadsToDanger = c.isOnWay
			f.watch(m.Bot)
			f.begin(j)
			f.end(j)
		}), 100), "")
		v := m.find(c.item)
		if v == nil || v.plan == nil {
			t.Errorf("%s: no way to it: %v, %+v", c.name, v, v)
			continue
		}
		t.Logf("%s: worth %.0f, %d ticks, danger %d", c.name, v.worth, v.ticks, v.danger)
		if v.isWorthIt() != c.takes || v.isInDark == c.isOpen || (v.why == "") != c.takes {
			t.Errorf("%s: worth %.0f, %d ticks, danger %d, in the dark %v, %q", c.name, v.worth, v.ticks, v.danger, v.isInDark, v.why)
		}
	}
}

// It has lost its armor since the last look around, or something has hit it.
func TestTakesNoFindWhenItHasBecomeWeaker(t *testing.T) {
	a := startAlone(t)
	for _, c := range []struct {
		isInDark bool
		danger   int
		takes    bool
	}{{true, 0, true}, {true, 900, false}, {false, 900, true}} {
		v := &find{item: "raw_iron", worth: 1000, ticks: 400, isInDark: c.isInDark}
		if got := mayTake(a.Bot, facts{danger: c.danger, stomach: fullFood, isInMine: true}, v); got != c.takes {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// On the server it cut trees while the first ingot of its full furnace was ready, as its chestplate goes before its shield when
// it is naked.
func TestMakesItsShieldOfTheFirstIngot(t *testing.T) {
	for count, want := range map[int]string{13: "shield", 8: "shield"} {
		l := newLife(t, itemCounts{"white_bed": 1, "cooked_beef": 20, "oak_planks": 20, "oak_log": 32, "cobblestone": 64, "dirt": 24,
			"iron_pickaxe": 1, "iron_sword": 1, "stone_axe": 1, "torch": 16, "coal": 2, "stick": 9})
		l.stands = map[string]bool{aTable: true}
		l.smeltsToo("fetch iron_ingot at <1 64 0>", count, count*smeltingTicks)
		made := l.at(0)
		got := waitsInstead(startAlone(t).Bot, l.look(), mustNext(made), made.Steps())
		if l.danger == 0 || !strings.HasPrefix(got.Key, "fetch iron_ingot") || got.Wait != smeltingTicks || !strings.Contains(textsOf(made)[1], want) {
			t.Errorf("%d ingots, danger %d: %v, wait %d, of %v", count, l.danger, got, got.Wait, made)
		}
	}
}
