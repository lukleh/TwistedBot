package skills

import (
	"maps"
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
