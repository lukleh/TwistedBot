package skills

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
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
		"stone_axe": 1, "stick": 7, "oak_planks": 26, "birch_planks": 4})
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

// afterCrafting is what it does when it has prepared what it can.
func (l *life) afterCrafting(dark int) string {
	for strings.HasPrefix(nextOf(l.at(dark)), "craft") {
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
	if next := nextOf(l.at(stillNight)); next != "" {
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
		next, steps := nextOf(l.at(stillNight)), strings.Join(textsOf(l.at(stillNight)), ",")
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
	}{{3, 250, "iron_pickaxe"}, {2, 150, "iron_sword"}} {
		l := newLife(t, itemCounts{"cooked_beef": 20, "oak_planks": 15, "stone_pickaxe": 1, "stone_sword": 1, "stone_axe": 1,
			"torch": 16, "oak_log": 30, "cobblestone": 64, "stick": 9})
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
		l.wants(nextOf(made), "fetch iron_ingot at <1 64 0>")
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
	if next := nextOf(l.at(0)); !strings.HasPrefix(next, "get more logs") { // and stays near the furnace meanwhile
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
				(&Trip{Goals: []geom.Cell{far}}).Go(j)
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
