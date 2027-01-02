package skills

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// awake is a whole night of a bot that lives alone, on a server where somebody else stays awake: nothing skips the night.
type awake struct {
	*lot
	planner *plan.Planner[facts]
	now     int
	isBusy  bool // with a step
	busy    int  // ticks in the dark
	inBed   int
	outside int // ticks in the dark that it was neither under the ground nor closed in
	beds    int // times that it has lain down
	done    map[string]int
}

func startAwake(t *testing.T, world func() *awake) *awake {
	a := world()
	a.t = t
	Living(a.Bot)
	a.planner = plan.New[facts](func(string, int, bool) bot.Order { return bot.Order{} })
	livingOf(a.Bot).planner = a.planner
	a.done = map[string]int{}
	a.useBed = func(cell geom.Cell) { a.beds++; a.Status.Data["sleeping_pos"] = cell }
	a.getUp = func() { a.Status.Data["sleeping_pos"] = nil }
	return a
}

// work is a step that takes so long. It can be done in the house, or only outside.
func (a *awake) work(name string, ticks int, isInside func(facts) bool, isWanted func() bool) {
	a.planner.Goal(name, func(f facts) []plan.Way {
		if !isWanted() {
			return []plan.Way{{}}
		}
		step := simpleStep(name, ticks, func(j *bot.Job) { a.busyWith(func() { j.Wait(ticks) }); a.done[name]++ })
		step.Inside = isInside(f)
		return []plan.Way{{step}}
	})
}

func (a *awake) busyWith(do func()) {
	a.isBusy = true
	defer func() { a.isBusy = false }()
	do()
}

// digs stone as the real planner does.
func (a *awake) digs() {
	a.planner.Source([]string{"cobblestone"}, func(f facts, _ *plan.Draft, item string, count int) []plan.Way {
		return []plan.Way{diggingWay(f, item, count)}
	})
	a.planner.EndlessGoal("stone", func(f facts) []plan.Way {
		way := diggingWay(f, "cobblestone", 8)
		step := way[1].(plan.Step)
		do := step.Do
		step.Do = func(count int) bot.Order {
			order := do(count)
			return bot.Order{Skill: order.Skill, Title: order.Title, Run: func(j *bot.Job) {
				a.Inventory.Slots[bot.OffhandSlot-1] = protocol.Stack{Item: protocol.ItemNamed("cobblestone"), Count: 1}
				a.busyWith(func() { order.Run(j) })
				a.done["stone"]++
			}}
		}
		return []plan.Way{{way[0], step}}
	})
}

// until the time of the day.
func (a *awake) until(from, to int) {
	for a.now = from; a.now < to; a.now++ {
		if a.now%20 == 0 || a.now == from {
			a.Apply(protocol.SetTime{GameTime: int64(a.now), Clocks: map[string]protocol.Clock{"overworld": {Ticks: int64(a.now)}}})
		}
		a.Tick()
		a.getsCobblestone()
		if !isDark(a.Bot) {
			continue
		}
		_, lies := bedOf(a.Bot)
		if a.isBusy {
			a.busy++
		}
		if lies {
			a.inBed++
		}
		if !isInHome(a.Bot) && !isUnderGround(&a.Grid.View, feetOf(a.Bot)) && !housingOf(a.Bot).isClosedIn(a.Bot) {
			a.outside++
		}
	}
}

// getsCobblestone of the stone that it has dug, all on one stack.
func (a *awake) getsCobblestone() {
	const last = bot.OffhandSlot - 1
	for i := range a.Inventory.Slots {
		if s := &a.Inventory.Slots[i]; !s.IsEmpty() && s.Name() == "stone" {
			count := a.Inventory.Slots[last].Count + s.Count
			*s, a.Inventory.Slots[last] = protocol.Stack{}, protocol.Stack{Item: protocol.ItemNamed("cobblestone"), Count: count}
		}
	}
}

func (a *awake) partAtWork() float64 { return float64(a.busy) / (lightTicks - darkTicks) }

func never(facts) bool { return false }

// atHome in a house that it has just built.
func livesAtHome(t *testing.T) *awake {
	return startAwake(t, func() *awake {
		items := maps.Clone(forHome)
		items["stone_pickaxe"] = 1
		y := onLot(t, rock(), origin, items)
		addGroundTags(y)
		y.setTime(1000)
		y.wantsEnd(BuildHome(), "", "")
		return &awake{lot: y}
	})
}

func addGroundTags(y *lot) {
	for name, numbers := range tagsOfGround()["block"] {
		if name != "replaceable" {
			y.Tags["block"][name] = numbers
		}
	}
}

func rock() (world *grid.Grid) {
	world = testworld.Flat()
	fill(world, -32, -16, -32, 31, -1, 31, "stone")
	return world
}

// putDown to the end of a tunnel under the ground, which leads up to the ground by stairs.
func (a *awake) hasMine(x, z int) geom.Cell {
	for step := range 12 {
		fill(a.Grid, x+step, -step, z, x+step, 3-step, z, "air")
	}
	end := cellAt(x+11, -11, z)
	placesOf(a.Bot).dugStairs(a.Bot, end, end)
	return end
}

func (a *awake) goesTo(cell geom.Cell) {
	a.Apply(protocol.PlayerPosition{Position: middle(cell)})
	a.ticks(25)
}

// Under the ground the night changes nothing, so it goes on there.
func TestWorksUnderTheGroundAtNight(t *testing.T) {
	a := livesAtHome(t)
	a.goesTo(a.hasMine(12, 9))
	a.digs()
	a.Jobs.Give(Live())
	a.until(11900, 15500)
	a.worksAllNight(15500)
	a.wants("the night is a need", nightAlone(a.Bot) != nil, false)
	a.goesTo(cellAt(-2, 1, 9))
	a.wants("the night is a need outside", nightAlone(a.Bot) != nil, true)
}

// In the evening it goes to a mine that is near, when there is something to do.
func TestGoesToItsMineForTheNight(t *testing.T) {
	a := livesAtHome(t)
	a.hasMine(12, 9)
	a.goesTo(cellAt(-2, 1, 9))
	a.work("dig", 100, facts.canDig, func() bool { return true })
	a.Jobs.Give(Live())
	a.until(11900, 15500)
	a.worksAllNight(15500)
}

func (a *awake) worksAllNight(until int) {
	a.t.Helper()
	if part := float64(a.busy) / float64(until-darkTicks); part < 0.9 || a.beds > 0 || a.outside > 0 {
		a.t.Errorf("it works %.2f of the time, went to bed %d times and was %d ticks outside", part, a.beds, a.outside)
	}
}

// hasHomeWithoutBed beside which it digs for stone.
func hasHomeWithoutBed(t *testing.T, more map[string]int) (*awake, home) {
	a := startAwake(t, func() *awake {
		items := maps.Clone(withoutBed)
		maps.Copy(items, more)
		y := onLot(t, rock(), origin, items)
		addGroundTags(y)
		y.setTime(1000)
		y.wantsEnd(BuildHome(), "", "")
		return &awake{lot: y}
	})
	mine, _ := homeOf(a.Bot)
	a.digs()
	return a, mine
}

// A house without a bed does not make the night longer: the bot works under the ground as without a home, wherever it is in
// the evening. It once built its hut before its own door, where it must not dig, and sat there until the morning.
func TestWorksAtNightWhenItsHomeHasNoBed(t *testing.T) {
	for what, far := range map[string]int{"far away": -14, "near": -8, "before the door": -3, "behind the house": 6, "in the house": 1} {
		for _, from := range []int{11900, 12300, 13500} {
			t.Run(fmt.Sprint(what, " at ", from), func(t *testing.T) {
				a, mine := hasHomeWithoutBed(t, map[string]int{"stone_pickaxe": 1, "dirt": 30})
				a.goesTo(mine.at(0, far))
				a.Jobs.Give(Live())
				a.until(from, 18000)
				if part := float64(a.busy) / float64(18000-max(from, darkTicks)); part < 0.7 {
					t.Errorf("it works %.2f of the night, at %v, with the home at %v", part, feetOf(a.Bot), mine.Entrance)
				}
				a.until(18000, lightTicks+1500)
				a.wants("its home is whole", homePlan(mine).isWhole(&a.Grid.View), true)
				a.wants("its hut is gone", housingOf(a.Bot).hut == nil && housingOf(a.Bot).lid == nil, true)
			})
		}
	}
}

// First it does what can be done in the house. It goes out only for work, and not without blocks for a hut.
func TestStaysInItsHomeWithoutABedWhenThereIsNoWorkOutside(t *testing.T) {
	for what, s := range map[string]struct {
		dirt   int
		isWork bool
		leaves bool
	}{"work": {30, true, true}, "no work": {30, false, false}, "no blocks": {0, true, false}} {
		t.Run(what, func(t *testing.T) {
			a, mine := hasHomeWithoutBed(t, map[string]int{"stone_pickaxe": 1, "dirt": s.dirt})
			a.goesTo(mine.at(0, 1))
			wasIn := true
			a.planner = plan.New[facts](func(string, int, bool) bot.Order { return bot.Order{} })
			livingOf(a.Bot).planner = a.planner
			a.work("smelt", 300, func(f facts) bool { return f.isInHome }, func() bool {
				wasIn = wasIn && (a.done["smelt"] >= 3 || isInHome(a.Bot))
				return a.done["smelt"] < 3
			})
			a.work("dig", 100, facts.canDig, func() bool { return s.isWork })
			a.Jobs.Give(Live())
			a.until(12600, 18000)
			a.wants("smelted", a.done["smelt"], 3)
			a.wants("in the house until then", wasIn, true)
			a.wants("in the house", isInHome(a.Bot), !s.leaves)
			a.wants("works", a.done["dig"] > 20, s.leaves)
		})
	}
}

// The evening does not hold it in a house without a bed: until it is dark it goes on with what is outside.
func TestWorksOutsideUntilItIsDarkWhenItsHomeHasNoBed(t *testing.T) {
	a, mine := hasHomeWithoutBed(t, map[string]int{"stone_pickaxe": 1, "dirt": 30})
	a.goesTo(mine.at(0, 1))
	a.planner = plan.New[facts](func(string, int, bool) bot.Order { return bot.Order{} })
	livingOf(a.Bot).planner = a.planner
	a.work("wood", 50, never, func() bool { return true })
	a.Jobs.Give(Live())
	a.until(comesHome, darkTicks)
	if a.done["wood"] < 4 {
		t.Error("it does not work:", a.done["wood"])
	}
}

// It goes out of its house only for a place from which it can dig down, and with the blocks for a hut.
func TestKnowsWhereItCannotWorkBelow(t *testing.T) {
	for what, s := range map[string]struct {
		dirt   int
		change func(a *awake)
		wants  bool
	}{
		"rock":      {30, func(*awake) {}, true},
		"no blocks": {0, func(*awake) {}, false},
		"somebody's cellar": {30, func(a *awake) {
			fill(a.Grid, -20, -2, -20, 20, -2, 20, "stone_bricks")
		}, false},
	} {
		t.Run(what, func(t *testing.T) {
			a, mine := hasHomeWithoutBed(t, map[string]int{"stone_pickaxe": 1, "dirt": s.dirt})
			a.goesTo(mine.at(0, 1))
			s.change(a)
			a.setTime(midnight)
			got := false
			a.wantsEnd(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) { got = canWorkBelow(j) }}, "", "")
			a.wants("can work below", got, s.wants)
		})
	}
	a, mine := hasHomeWithoutBed(t, map[string]int{"stone_pickaxe": 1, "dirt": 30})
	cell := mine.at(0, -12)
	isGood := func() bool { return hutToDigDown(a.Bot).whyBad(&a.Grid.View, hutPlan(cell, geom.Cell{})).isAllowed() }
	a.wants("a good place", isGood(), true)
	housingOf(a.Bot).badGround = &cell
	a.wants("one where it has found a cave", isGood(), false)
}

// Somebody has put something where its bed would be. It sleeps in a room then, which can be in there, and does not wait in its house with the bed in
// its bag. By day it does not try to put the bed there.
func TestSleepsInARoomWhenThePlaceOfItsBedIsTaken(t *testing.T) {
	for _, what := range []string{"", "torch", "crafting_table"} {
		t.Run(what, func(t *testing.T) {
			a, mine := hasHomeWithoutBed(t, map[string]int{"dirt": 30})
			a.Inventory.Slots[bot.OffhandSlot-1] = protocol.Stack{Item: protocol.ItemNamed("white_bed"), Count: 1}
			if what != "" {
				testworld.Put(a.Grid, mine.bed(), what)
			}
			a.goesTo(mine.at(0, -8))
			f := factsOf(a.Bot)
			a.wants("lacks a bed", f.lacksBed, true)
			a.wants("the bed fits", f.bedFits, what == "")
			a.planner = plan.New[facts](func(string, int, bool) bot.Order { return bot.Order{} })
			livingOf(a.Bot).planner = a.planner
			a.planner.Goal("bed", func(f facts) []plan.Way {
				if !f.bedFits || !f.isInHome {
					return []plan.Way{{}}
				}
				step := simpleStep("put my bed into my home", 20, putBedIn)
				step.Inside = true
				return []plan.Way{{step}}
			})
			a.Jobs.Give(Live())
			a.until(11900, 15000)
			if a.inBed < 2000 {
				t.Errorf("%d ticks in bed, at %v", a.inBed, feetOf(a.Bot))
			}
			a.until(15000, lightTicks)
			a.getUp() // as the server does in the morning
			a.until(lightTicks, lightTicks+1500)
			a.wants("its bed is in the house", hasBedIn(a.Bot, mine), what == "")
			a.wants("or in its bag", a.held("white_bed"), map[bool]int{true: 0, false: 1}[what == ""])
		})
	}
}

// At home it does all that can be done there, then it sleeps. What comes later gets it out of its bed, and what is outside
// does not.
func TestSleepsWhenNothingIsLeftToDo(t *testing.T) {
	a := livesAtHome(t)
	a.work("smelt", 300, func(f facts) bool { return f.isInHome }, func() bool {
		return a.done["smelt"] < 3 || a.now > 16000 && a.done["smelt"] < 5
	})
	a.work("wood", 200, never, func() bool { return a.now > 12000 })
	a.Jobs.Give(Live())
	a.until(12100, 15900)
	_, lies := bedOf(a.Bot)
	a.wants("smelted", a.done["smelt"], 3)
	a.wants("lies in bed", lies, true)
	a.until(15900, 18000)
	_, lies = bedOf(a.Bot)
	a.wants("smelted later", a.done["smelt"], 5)
	a.wants("lies in bed again", lies, true)
	a.wants("times in bed", a.beds, 2)
	a.wants("wood", a.done["wood"], 0)
	a.wants("ticks outside", a.outside, 0)
}

// Without a home it is in a hut when it has nothing to do in its mine, but only until there is something again.
func TestLeavesItsHutUnderTheGroundForWork(t *testing.T) {
	a := startAwake(t, func() *awake {
		y := onLot(t, rock(), origin, map[string]int{"dirt": 14, "stone_pickaxe": 1})
		addGroundTags(y)
		return &awake{lot: y}
	})
	a.goesTo(a.hasMine(12, 9))
	a.work("dig", 100, facts.canDig, func() bool { return a.now < 13500 || a.now > 15000 })
	a.Jobs.Give(Live())
	a.until(12600, 15000)
	a.wants("closed in", housingOf(a.Bot).isClosedIn(a.Bot), true)
	before := a.done["dig"]
	a.until(15000, 17000)
	a.wants("closed in while there is work", housingOf(a.Bot).isClosedIn(a.Bot), false)
	if before == 0 || a.done["dig"] < before+5 {
		t.Error("it does not work:", before, a.done["dig"])
	}
}

// Phantoms come to who has not slept for three days. To lie down is enough, and it is up again soon.
func TestLiesDownAfterTwoDaysAwake(t *testing.T) {
	for awake, beds := range map[int]int{mostAwake - 5000: 0, mostAwake + 1: 1} {
		a := livesAtHome(t)
		a.work("smelt", 100, func(f facts) bool { return f.isInHome }, func() bool { return true })
		a.Jobs.Give(Live())
		a.until(12600, 12601)
		housingOf(a.Bot).restedAt = a.Ticks - awake
		a.until(12601, 15000)
		a.wants("times in bed", a.beds, beds)
		if a.done["smelt"] < 15 {
			t.Error("it does not work", a.done["smelt"])
		}
	}
}

func TestIsUnderGround(t *testing.T) {
	y := onLot(t, rock(), origin, nil)
	fill(y.Grid, 8, -12, 8, 8, -11, 8, "air")
	fill(y.Grid, -9, 3, -9, 9, 4, 9, "oak_leaves")
	fill(y.Grid, 20, -4, 8, 20, -3, 8, "air") // beside the stairs of a mine
	fill(y.Grid, 24, -4, 8, 24, 0, 8, "air")
	for cell, wants := range map[geom.Cell]bool{origin: false, cellAt(8, -12, 8): true, cellAt(20, -4, 8): false} {
		y.wants(cell.String(), isUnderGround(&y.Grid.View, cell), wants)
	}
	fill(y.Grid, 8, -10, 8, 8, 0, 8, "air") // a shaft
	y.wants("open to the sky", isUnderGround(&y.Grid.View, cellAt(8, -12, 8)), false)
	// A high cave is no open sky. Four blocks beside one the bot stood closed in for the whole night, at y -53.
	fill(y.Grid, -2, 40, -2, 18, 40, 18, "stone")
	y.wants("under a high cave", isUnderGround(&y.Grid.View, cellAt(8, -12, 8)), true)
}

// Hurt in its mine at night it hides there. The way home leads through the monsters.
func TestGetsWellInItsMineAtNight(t *testing.T) {
	for now, isHome := range map[int]bool{noon: true, midnight: false} {
		a := livesAtHome(t)
		a.gets("dirt")
		a.Inventory.Slots[bot.OffhandSlot-1] = protocol.Stack{Item: protocol.ItemNamed("dirt"), Count: 14}
		a.goesTo(a.hasMine(12, 9))
		a.Jobs.Give(alone())
		a.Status.GameMode, a.Status.IsKnown, a.Status.Health, a.Status.Food = bot.Survival, true, 5, 20
		a.until(now, now+900)
		a.wants("at home", isInHome(a.Bot), isHome)
		a.wants("in a hut", housingOf(a.Bot).isClosedIn(a.Bot), !isHome)
	}
}

// A fight began with 10.5 health in a dark cave, without armor: just above the limit for hiding. It died in it.
func TestHidesSoonerWhereMonstersAppear(t *testing.T) {
	type situation struct {
		health  float64
		now     int
		inMine  bool
		wears   string
		isLit   bool
		isHurt  bool
		because string
	}
	for _, s := range []situation{
		{11, noon, true, "", false, true, "in the dark"},
		{13, midnight, true, "", false, true, "in a mine at night"},
		{14, noon, true, "", false, false, "well enough"},
		{11, noon, false, "", false, false, "by day in the open"},
		{13, midnight, false, "", false, true, "by night in the open"},
		{11, noon, true, "iron", false, false, "in iron"},
		{11, noon, true, "diamond", false, false, "in something better"},
		{11, noon, true, "chainmail", false, true, "in something worse"},
		{11, noon, true, "", true, false, "beside a torch"},
		{10, noon, true, "iron", true, true, "half of its health is too little everywhere"},
	} {
		a := livesAtHome(t)
		where := cellAt(20, 0, 20)
		if s.inMine {
			where = a.hasMine(12, 9)
		}
		a.goesTo(where)
		a.setTime(s.now)
		a.Status.GameMode, a.Status.IsKnown, a.Status.Health, a.Status.Food = bot.Survival, true, s.health, 20
		if s.wears != "" {
			for i, piece := range armorPieces {
				a.Inventory.Slots[firstArmorSlot+i] = protocol.Stack{Item: protocol.ItemNamed(s.wears + "_" + piece), Count: 1}
			}
		}
		if s.isLit {
			fill(a.Grid, where.X, where.Y, where.Z, where.X, where.Y, where.Z, "torch")
		}
		a.wants(s.because, isHurt(a.Bot), s.isHurt)
	}
	a := livesAtHome(t)
	a.goesTo(a.hasMine(12, 9))
	for i, piece := range armorPieces[:3] {
		a.Inventory.Slots[firstArmorSlot+i] = protocol.Stack{Item: protocol.ItemNamed("iron_" + piece), Count: 1}
	}
	a.wants("without boots it is not in iron", wearsIron(a.Bot), false)
}

// It had nothing else, and ran about with 9 health until a creeper got it.
func TestHidesWithRottenFleshOnly(t *testing.T) {
	for food, hides := range map[string]bool{"rotten_flesh": true, "spider_eye": false} {
		a := livesAtHome(t)
		a.Inventory.Slots[bot.OffhandSlot-1] = protocol.Stack{Item: protocol.ItemNamed("cobblestone"), Count: 30}
		a.Inventory.Slots[bot.OffhandSlot-2] = protocol.Stack{Item: protocol.ItemNamed(food), Count: 10}
		a.goesTo(a.hasMine(12, 9))
		a.Jobs.Give(alone())
		a.Status.GameMode, a.Status.IsKnown, a.Status.Health, a.Status.Food = bot.Survival, true, 8, 12
		a.wants("hides with "+food, healAlone(a.Bot) != nil, hides)
	}
}

// In its mine it went on with its work at 5 health, and then left its hut for two logs. That waits until it has
// something to get well with.
func TestGetsOnlyFoodWhenItCannotHeal(t *testing.T) {
	for _, c := range []struct {
		because string
		health  float64
		food    int
		has     string
		refused []string
		byDay   string // the next step, empty for any other than the following ones
		atNight bool   // whether it works
	}{
		{"nothing to eat", 5, 13, "", nil, "explore", false},
		{"only poison, which counts as food that it carries", 5, 17, "spider_eye", nil, "explore", false},
		{"it does not get the animals here", 5, 13, "", []string{"get more meat"}, "explore", false},
		{"nor others", 5, 13, "", []string{"get more meat", "explore"}, "", false},
		{"flesh is enough to get well", 5, 13, "rotten_flesh", nil, "explore", true}, // it is hungry
		{"it heals without a meal", 5, 18, "", nil, "", true},
		{"it is not hurt", 20, 18, "", nil, "", true},
	} {
		a := livesAtHome(t)
		livingOf(a.Bot).planner = newPlanner()
		a.goesTo(a.hasMine(12, 9))
		if c.has != "" {
			a.Inventory.Slots[bot.OffhandSlot-1] = protocol.Stack{Item: protocol.ItemNamed(c.has), Count: 1}
		}
		livingOf(a.Bot).refused = map[string]refusedStep{}
		for _, key := range c.refused {
			livingOf(a.Bot).refused[key] = refusedStep{until: a.Ticks + 1000}
		}
		a.Status.GameMode, a.Status.IsKnown, a.Status.Health, a.Status.Food = bot.Survival, true, c.health, c.food
		for now, atNight := range map[int]bool{1000: false, midnight: true} {
			a.setTime(now)
			var made *plan.Plan
			a.Jobs.Give(bot.Order{Skill: liveAlone, Title: liveAlone,
				Run: func(j *bot.Job) { made = makePlan(j, nil, factsOf(a.Bot)) }})
			for range 100 {
				if a.Tick(); made != nil {
					break
				}
			}
			if made == nil {
				t.Fatal("there is no plan")
			}
			next, ok := made.Next()
			looks := ok && next.Key == "explore" && slices.Equal(next.LooksFor, []string{"get more meat"})
			switch {
			case atNight && ok != c.atNight:
				t.Errorf("%s, at night: %v of %v", c.because, next, made)
			case !atNight && (!ok || looks != (c.byDay == "explore")):
				t.Errorf("%s, by day: %v of %v", c.because, next, made)
			}
		}
	}
}

// Hungry it eats first, because without that it does not heal. Then it stays until it is well, and does not begin again.
func TestEatsAndStaysHiddenUntilItIsWell(t *testing.T) {
	a := livesAtHome(t)
	a.Inventory.Slots[bot.OffhandSlot-1] = protocol.Stack{Item: protocol.ItemNamed("cobblestone"), Count: 30}
	a.Inventory.Slots[bot.OffhandSlot-2] = protocol.Stack{Item: protocol.ItemNamed("cooked_beef"), Count: 3}
	a.goesTo(a.hasMine(12, 9))
	a.Jobs.Give(alone())
	a.Status.GameMode, a.Status.IsKnown, a.Status.Health, a.Status.Food = bot.Survival, true, 12, 15
	a.wants("wants to eat", hunger(a.Bot) != nil, true)
	a.Status.Food = 20 // as the server says after the meal
	a.until(midnight, midnight+900)
	a.wants("hides", housingOf(a.Bot).isClosedIn(a.Bot), true)
	a.Status.Health = 15 // above the limit, but not well
	a.until(midnight+900, midnight+1100)
	a.wants("stays", housingOf(a.Bot).isClosedIn(a.Bot), true)
	a.Status.Health = 16
	a.until(midnight+1100, midnight+1105)
	a.wants("does not begin again", healAlone(a.Bot) == nil, true)
}

// It went on with its trip in the closed hut, and gave up its mine because it saw no way out.
func TestOpensItsHutWhenItIsWell(t *testing.T) {
	const evening = duskTicks + 300
	for _, c := range []struct {
		because      string
		underGround  bool
		wasThereThen bool // in its hut before it was hurt
		opens        bool
	}{
		{"under the ground", true, false, true},
		{"on open ground", false, false, false},
		{"it was in there already", true, true, false},
	} {
		a := &awake{lot: onLot(t, rock(), origin, map[string]int{"cobblestone": 40, "stone_pickaxe": 1, "cooked_beef": 3})}
		addGroundTags(a.lot)
		if c.underGround {
			a.goesTo(a.hasMine(12, 9))
		}
		a.setTime(evening)
		a.Status.GameMode, a.Status.IsKnown, a.Status.Health, a.Status.Food = bot.Survival, true, 20, 20
		a.wants(c.because+": under the ground", isUnderGround(&a.Grid.View, feetOf(a.Bot)), c.underGround)
		isClosedIn := func() bool { return housingOf(a.Bot).isClosedIn(a.Bot) }
		runs := func(ticks int, until bool) bool {
			for range ticks {
				if a.ticks(1); isClosedIn() == until {
					return true
				}
			}
			return false
		}
		if c.wasThereThen {
			a.wantsEnd(TakeShelter(), "", "")
		}
		a.Jobs.Give(alone())
		a.wants(c.because+": closed in before", isClosedIn(), c.wasThereThen)
		a.Status.Health = 8
		a.wants(c.because+": hides", runs(900, true), true)
		a.ticks(20)
		a.wants(c.because+": stays until it is well", isClosedIn(), true)
		a.Status.Health = healedAt
		a.wants(c.because+": opens it", runs(200, false), c.opens)
	}
}

// The stone in the wall of a shaft that is open to the sky is left for the day.
func TestDigsAtNightOnlyUnderTheGround(t *testing.T) {
	y := onLot(t, rock(), origin, map[string]int{"stone_pickaxe": 1})
	addGroundTags(y)
	fill(y.Grid, 8, -4, 8, 8, 0, 8, "air")
	fill(y.Grid, 8, -12, 8, 8, -11, 8, "air")
	y.Jobs.Give(alone())
	for now, isAllowed := range map[int]bool{noon: true, midnight: false} {
		y.setTime(now)
		s := soilOf(y.Bot, &y.Grid.View, "cobblestone")
		y.wants("open to the sky", s.mayMine(cellAt(9, -3, 8)), isAllowed)
		y.wants("deep", s.mayMine(cellAt(9, -11, 8)), true)
	}
}

// Without anything for a hut it waits in its cave until the morning. It is the same order all the time.
func TestLivesOnWhenItCannotShutItselfIn(t *testing.T) {
	a := startAwake(t, func() *awake {
		y := onLot(t, rock(), origin, map[string]int{"torch": 3})
		addGroundTags(y)
		return &awake{lot: y}
	})
	a.goesTo(a.hasMine(12, 9))
	a.Jobs.Give(Live())
	a.until(13000, 14000)
	order, _ := a.Jobs.Command()
	a.wants("order", order.Skill, liveAlone)
	for _, ended := range a.Jobs.History() {
		if ended.Skill == liveAlone {
			t.Fatal("it does not live any more:", ended.Detail)
		}
	}
}

// Ore in another tunnel, to which the way leads over the open ground, is left for the day. The step ends, and it does
// something else where it is.
func TestDoesNotCrossTheGroundForOreAtNight(t *testing.T) {
	for now, isFetched := range map[int]bool{1000: true, 12100: false, 12600: false} {
		a := livesAtHome(t)
		other := a.hasMine(12, -20)
		testworld.Put(a.Grid, other.Offset(1, 0, 0), "iron_ore")
		a.goesTo(a.hasMine(12, 9))
		a.planner.Source([]string{"raw_iron"}, func(f facts, _ *plan.Draft, item string, count int) []plan.Way {
			return []plan.Way{diggingWay(f, item, count)}
		})
		a.planner.Goal("iron", func(f facts) []plan.Way { return []plan.Way{diggingWay(f, "raw_iron", 1)} })
		a.work("dig", 100, facts.canDig, func() bool { return true })
		a.Jobs.Give(Live())
		a.until(now, now+1200)
		a.wants("ore is gone", a.Grid.At(other.Offset(1, 0, 0)).Name != "iron_ore", isFetched)
		a.wants("ticks outside in the dark", a.outside, 0)
		if !isFetched {
			a.wants("knows the other mine", slices.Contains(placesOf(a.Bot).mines["overworld"], other), true)
			if a.done["dig"] < 4 {
				t.Error("it does nothing else", a.done["dig"])
			}
		}
	}
}

// hasIron in a furnace, which it wants to have, and after that there is always something to dig.
func (a *awake) hasIron(cell geom.Cell) {
	testworld.Put(a.Grid, cell, "furnace")
	underWayOf(a.Bot).add(a.Bot, &started{what: "iron_ingot", cell: cell, isThere: isFurnace, ready: a.GameTime,
		gives: []plan.Amount{{Item: "iron_ingot", Count: 3}},
		fetch: func(_ *bot.Job, s *started) { a.done["fetch"]++; underWayOf(a.Bot).forget(s) }})
	a.planner.Goal("iron", func(f facts) []plan.Way {
		for _, s := range f.underWay {
			return []plan.Way{{s.step(f)}}
		}
		return []plan.Way{{}}
	})
	a.work("dig", 100, facts.canDig, func() bool { return true })
}

// On a server it left 8 ingots in a furnace 83 blocks above it, at which it walked past twice in each round, and dug.
func TestFetchesAtNightWhatIsFarAwayUnderTheGround(t *testing.T) {
	a := livesAtHome(t)
	end := a.hasMine(12, 9)
	far := cellAt(-25, end.Y, end.Z)
	fill(a.Grid, far.X, far.Y, far.Z, end.X, end.Y+1, end.Z, "air")
	a.goesTo(end)
	a.hasIron(far)
	if away := far.Vec().Distance(a.Body.Position); away <= nearWay {
		t.Fatal("that is not far", away)
	}
	a.Jobs.Give(Live())
	a.until(12600, 14000)
	a.wants("fetched", a.done["fetch"], 1)
	a.wants("ticks outside in the dark", a.outside, 0)
}

// The evening came while it was after logs, and it worked in its mine. In the morning it went on with the logs at once, far
// away from the iron that was ready near it.
func TestTakesInTheMorningWhatIsReadyBeforeItGoesOn(t *testing.T) {
	a := livesAtHome(t)
	end := a.hasMine(12, 9)
	a.goesTo(cellAt(-2, 1, 9))
	a.work("dig", 100, facts.canDig, func() bool { return true })
	fetchedBefore := -1
	a.Jobs.Give(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) { // a long step
		for a.now < 24200 {
			j.LookAfterItself()
			if fetchedBefore < 0 && !isTimeToGoIn(a.Bot) && a.now > 20000 {
				fetchedBefore = a.done["fetch"]
			}
			j.Tick()
		}
	}})
	a.until(12100, 22000)
	furnace := end.Offset(1, 0, 0)
	testworld.Put(a.Grid, furnace, "furnace")
	underWayOf(a.Bot).add(a.Bot, &started{what: "iron_ingot", cell: furnace, isThere: isFurnace, ready: a.GameTime,
		gives: []plan.Amount{{Item: "iron_ingot", Count: 3}},
		fetch: func(_ *bot.Job, s *started) { a.done["fetch"]++; underWayOf(a.Bot).forget(s) }})
	a.until(22000, 24200)
	a.wants("fetched before it went on", fetchedBefore, 1)
}

// When the way there leads over the open ground it waits for the day, and does not give it up.
func TestKeepsInMindAtNightWhatItFetchesByDay(t *testing.T) {
	a := livesAtHome(t)
	other := a.hasMine(12, -28)
	a.goesTo(a.hasMine(12, 9))
	a.hasIron(other)
	a.Jobs.Give(Live())
	a.until(12600, 20000)
	a.wants("fetched at night", a.done["fetch"], 0)
	a.wants("ticks outside in the dark", a.outside, 0)
	a.wants("knows that it is there", len(underWayOf(a.Bot).all), 1)
	if a.done["dig"] < 40 {
		t.Error("it does nothing else", a.done["dig"])
	}
	a.until(24000, 29000)
	a.wants("fetched by day", a.done["fetch"], 1)
}

// It hides in the middle of a long step too, also when the evening has sent it to its mine.
func TestGetsWellInTheMineToWhichItWentForTheNight(t *testing.T) {
	a := livesAtHome(t)
	a.Inventory.Slots[bot.OffhandSlot-1] = protocol.Stack{Item: protocol.ItemNamed("dirt"), Count: 14}
	a.hasMine(12, 9)
	a.goesTo(cellAt(-2, 1, 9))
	a.planner.Goal("dig", func(f facts) []plan.Way {
		step := simpleStep("dig", 3000, func(j *bot.Job) {
			for range 3000 {
				j.LookAfterItself()
				j.Tick()
			}
		})
		step.Inside = f.canDig()
		return []plan.Way{{step}}
	})
	a.Jobs.Give(Live())
	a.until(12100, 13000)
	a.wants("under the ground", isUnderGround(&a.Grid.View, feetOf(a.Bot)), true)
	a.Status.GameMode, a.Status.IsKnown, a.Status.Health, a.Status.Food = bot.Survival, true, 5, 20
	a.until(13000, 13400)
	a.wants("in a hut", housingOf(a.Bot).isClosedIn(a.Bot), true)
	a.wants("under the ground", isUnderGround(&a.Grid.View, feetOf(a.Bot)), true)
}

// Its bed is near in the evening, so who has been awake for two days goes there first.
func TestGoesToBedInsteadOfItsMineAfterTwoDaysAwake(t *testing.T) {
	a := livesAtHome(t)
	a.hasMine(12, 9)
	a.goesTo(cellAt(-2, 1, 9))
	a.work("dig", 100, facts.canDig, func() bool { return true })
	a.Jobs.Give(Live())
	housingOf(a.Bot).restedAt = a.Ticks - mostAwake
	a.until(12100, 13500)
	a.wants("times in bed", a.beds, 1)
}

// In the dark it does not leave its house for its mine, however near that is.
func TestStaysInItsHomeInTheDark(t *testing.T) {
	a := livesAtHome(t)
	mine := a.hasMine(-2, 5)
	home, _ := homeOf(a.Bot)
	a.goesTo(homePlan(home).inside[0])
	a.wants("in its home", isInHome(a.Bot), true)
	if away := middle(mine).Distance(a.Body.Position); away > atItsMine {
		t.Fatal("the mine is not near", away)
	}
	a.work("dig", 100, facts.canDig, func() bool { return true })
	a.Jobs.Give(Live())
	a.until(16000, 16600)
	a.wants("in its home", isInHome(a.Bot), true)
	a.wants("ticks outside", a.outside, 0)
}

// At night the bot has what is in the chest at home, and by day also what is in another one. It goes to none outside.
func TestCountsAtNightOnlyOnTheChestAtHome(t *testing.T) {
	for now, isNight := range map[int]bool{6000: false, 14000: true} {
		a := livesAtHome(t)
		mine, _ := homeOf(a.Bot)
		a.goesTo(mine.at(0, 1))
		a.hasChest(mine.chest(), 0, map[string]int{"raw_iron": 2})
		a.hasChest(mine.Entrance.Offset(-9, 0, -9), 9, map[string]int{"raw_iron": 5, "string": 1})
		a.until(now, now+1)
		f := factsOf(a.Bot)
		a.wants("in the house", f.isInHome, true)
		a.wants("iron", f.chest["raw_iron"], map[bool]int{false: 7, true: 2}[isNight])
		a.wants("has to go out to put things away", f.throws, isNight)
		a.wants("a chest with room", f.chests.hasRoom, !isNight)
		_, isThere := f.chests.toItem["string"]
		a.wants("a way to what is only in the other one", isThere, !isNight)
		_, isThere = f.chests.toItem["raw_iron"]
		a.wants("a way to the iron", isThere, true)
	}
}
