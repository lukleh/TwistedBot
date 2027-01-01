package skills

import (
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

// miner lives alone with one goal, to get 24 blocks to the east over the meadow. What it breaks it gets.
type miner struct {
	*quarry
	trips int
	isOff bool // the goal
}

func startMiner(t *testing.T, world *grid.Grid, tools ...string) *miner {
	m := &miner{quarry: openQuarry(t, world, cellAt(0, 1, 0), tools...)}
	m.Inventory.Slots[30] = protocol.Stack{Item: protocol.ItemNamed("cooked_beef"), Count: 20}
	Living(m.Bot)
	m.Apply(protocol.SetTime{GameTime: 1000})
	livingOf(m.Bot).planner = plan.New[facts](func(string, int, bool) bot.Order { return bot.Order{} })
	m.goal("go there", func(j *bot.Job) { (&Trip{Goals: []geom.Cell{cellAt(24, 1, 0)}, CanLeave: true}).Go(j) })
	return m
}

func (m *miner) goal(name string, do func(*bot.Job)) {
	livingOf(m.Bot).planner.Goal(name, func(facts) []plan.Way {
		if m.isOff {
			return isReached
		}
		return []plan.Way{{simpleStep(name, 10, func(j *bot.Job) { m.trips++; do(j); m.isOff = true })}}
	})
}

func (m *miner) lives(ticks int, until func() bool) bool {
	if _, ok := m.Jobs.Command(); !ok {
		m.Obey("live")
	}
	for range ticks {
		if until() {
			return true
		}
		m.tick()
	}
	return until()
}

func (m *miner) passes(x float64) func() bool { return func() bool { return m.Body.Position.X > x } }

func (m *miner) find(item string) *find {
	for i := range livingOf(m.Bot).finds.all {
		if f := &livingOf(m.Bot).finds.all[i]; f.item == item {
			return f
		}
	}
	return nil
}

// diamonds is a wall 3 blocks beside the way, with three in it.
func diamonds(world *grid.Grid) {
	fill(world, 8, 1, 4, 12, 3, 6, "stone")
	fill(world, 9, 1, 4, 11, 1, 4, "diamond_ore")
}

func TestKnowsWhatItHasSeenAndTheWayThere(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		change func(*grid.Grid)
		tool   string
		count  int // -1 when it is not among the finds
		why    string
	}{
		{"beside the way", diamonds, "iron_pickaxe", 3, ""},
		{"the pickaxe does not get them", diamonds, "wooden_pickaxe", 0, "it does not give what the bot wants, or not with its tools"},
		{"not seen", func(w *grid.Grid) {
			diamonds(w)
			for x := 9; x <= 11; x++ {
				w.Change(cellAt(x, 1, 4), blocks.UnseenID)
			}
		}, "iron_pickaxe", -1, ""},
		{"behind what it does not break", func(w *grid.Grid) { diamonds(w); fill(w, 7, 1, 2, 13, 4, 3, "stone_bricks") }, "iron_pickaxe", 0,
			"this is beside it and not from nature"},
		{"up in the air", func(w *grid.Grid) { fill(w, 9, 12, 4, 11, 12, 4, "diamond_ore") }, "iron_pickaxe", 3, "it is too far from where the bot gets"},
		{"one coal far away with 40", func(w *grid.Grid) { fill(w, 9, 1, 24, 9, 1, 24, "coal_ore") }, "iron_pickaxe", 1, "it is too far for so few"},
	} {
		world := meadow()
		c.change(world)
		m := startMiner(t, world, c.tool)
		m.Inventory.Slots[20] = protocol.Stack{Item: protocol.ItemNamed("coal"), Count: 40}
		m.lives(60, m.passes(6))
		item := "diamond"
		if c.why == "it is too far for so few" {
			item = "coal"
		}
		f := m.find(item)
		switch {
		case f == nil:
			if c.count >= 0 {
				t.Errorf("%s: it knows of none", c.name)
			}
		case f.count != c.count || f.why != c.why || f.isWorthIt() != (c.why == ""):
			t.Errorf("%s: %v, %q, worth %.0f, %d ticks", c.name, f, f.why, f.worth, f.ticks)
		}
	}
}

// It hears of each block, so a new one counts at once, and one that is gone does not any more.
func TestFindsComeIntoSightAndGo(t *testing.T) {
	t.Parallel()
	m := startMiner(t, meadow(), "iron_pickaxe")
	m.lives(60, m.passes(4))
	if f := m.find("diamond"); f != nil {
		t.Error(f)
	}
	fill(m.Grid, 9, 1, 4, 11, 1, 4, "diamond_ore")
	m.lives(2*soonestFinds, func() bool { return m.find("diamond") != nil })
	if f := m.find("diamond"); f == nil || f.count != 3 || f.seen <= 0 {
		t.Error("not at once", f)
	}
	fill(m.Grid, 9, 1, 4, 10, 1, 4, "air")
	m.lives(3*nextFinds, func() bool { m.isOff = false; return m.find("diamond").count == 1 })
	if f := m.find("diamond"); f.count != 1 {
		t.Error("two of them are gone", f)
	}
}

// ---- going for one

func (m *miner) arrives(ticks int) bool { return m.lives(ticks, func() bool { return m.isOff }) }

func (m *miner) timeIs(ticks int) {
	m.Apply(protocol.SetTime{GameTime: 1000, Clocks: map[string]protocol.Clock{"overworld": {Ticks: int64(ticks)}}})
}

// The user's bot had an iron pickaxe and walked on to two logs, with three diamonds 3 blocks beside its way.
func TestTakesWhatIsBesideItsWay(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		change func(*grid.Grid)
		what   func(*miner)
		takes  bool
	}{
		{"diamonds", diamonds, func(*miner) {}, true},
		{"no way to them", func(w *grid.Grid) { fill(w, 9, 12, 4, 11, 12, 4, "diamond_ore") }, func(*miner) {}, false},
		{"one coal far away, with 40", func(w *grid.Grid) { fill(w, 9, 1, 24, 9, 1, 24, "coal_ore") }, func(m *miner) {
			m.Inventory.Slots[20] = protocol.Stack{Item: protocol.ItemNamed("coal"), Count: 40}
		}, false},
		{"one coal far away, with none", func(w *grid.Grid) { fill(w, 9, 1, 14, 9, 1, 14, "coal_ore") }, func(*miner) {}, true},
		{"a long way round a wall to one coal", func(w *grid.Grid) {
			fill(w, 12, 1, 8, 12, 1, 8, "coal_ore")
			fill(w, -15, 1, 4, 31, 4, 4, "stone_bricks")
		}, func(*miner) {}, false},
		{"it is hungry and has no food", diamonds, func(m *miner) {
			m.Status.GameMode, m.Status.IsKnown, m.Status.Health, m.Status.Food = bot.Survival, true, 20, 10
			m.Inventory.Slots[30] = protocol.Stack{}
		}, false},
		{"by day", diamonds, func(m *miner) { m.timeIs(6000) }, true},
		{"the night is near", diamonds, func(m *miner) { m.timeIs(duskTicks - 100) }, false},
		{"the evening is near, and it has nothing for a hut", diamonds, func(m *miner) { m.timeIs(duskTicks - 1200) }, false},
		{"the evening is near, and it has earth for a hut", diamonds, func(m *miner) {
			m.timeIs(duskTicks - 1200)
			m.Inventory.Slots[20] = protocol.Stack{Item: protocol.ItemNamed("dirt"), Count: blocksForRoom}
		}, true},
		{"the bag is full", diamonds, func(m *miner) {
			for slot := bot.MainSlot; slot < bot.OffhandSlot; slot++ {
				if m.Inventory.Slots[slot].IsEmpty() {
					m.Inventory.Slots[slot] = protocol.Stack{Item: protocol.ItemNamed("dirt"), Count: 64}
				}
			}
		}, false},
	} {
		world := meadow()
		c.change(world)
		m := startMiner(t, world, "iron_pickaxe")
		c.what(m)
		if !m.arrives(3000) {
			t.Errorf("%s: it never gets there, at %v", c.name, m.Body.Position)
		}
		if got := m.held("diamond") == 3 || m.held("coal") == 1; got != c.takes || !got && m.trips != 1 {
			t.Errorf("%s: takes them %v, begun %d times", c.name, got, m.trips)
		}
	}
}

// They come into sight while it is on its way: it leaves the step, and begins it again when it has them.
func TestLeavesItsStepForAFind(t *testing.T) {
	t.Parallel()
	m := startMiner(t, meadow(), "iron_pickaxe")
	m.lives(60, m.passes(6))
	fill(m.Grid, 9, 1, 4, 11, 1, 4, "diamond_ore")
	if !m.arrives(2000) || m.held("diamond") != 3 || m.trips != 2 {
		t.Errorf("%d diamonds, begun %d times, at %v", m.held("diamond"), m.trips, m.Body.Position)
	}
}

// An alarm comes when it has just dug one: that one comes along before the bot plans anew, also when it has run a little.
func TestLeavesNoDiamondAfterAnAlarm(t *testing.T) {
	t.Parallel()
	for _, runs := range []float64{0, 12} {
		world, m, fights := meadow(), (*miner)(nil), 0
		fill(world, 9, 1, 4, 9, 1, 4, "diamond_ore")
		m = startMiner(t, world, "iron_pickaxe")
		wins(m.Bot, func() bool { return len(m.broken) > 0 && fights == 0 }, func() {
			fights++
			m.Body.Position = m.Body.Position.Offset(0, 0, -runs)
		})
		if !m.arrives(2000) || fights != 1 || m.held("diamond") != 1 {
			t.Errorf("runs %.0f blocks: %d alarms, %d diamonds", runs, fights, m.held("diamond"))
		}
	}
}

// Diamonds come into sight on a way with something open behind the bot, such as its table: it goes for them after the step.
func TestTakesAFindAfterAStepWithSomethingOpen(t *testing.T) {
	t.Parallel()
	m, ended := startMiner(t, meadow(), "iron_pickaxe"), false
	m.isOff = true
	livingOf(m.Bot).planner.Goal("craft", func(facts) []plan.Way {
		if ended {
			return isReached
		}
		return []plan.Way{{simpleStep("craft", 10, func(j *bot.Job) {
			fill(m.Grid, 9, 1, 4, 11, 1, 4, "diamond_ore")
			j.Wait(2 * soonestFinds)
			(&Trip{Goals: []geom.Cell{cellAt(-20, 1, 0)}}).Go(j)
			ended = true
		})}}
	})
	m.lives(1000, func() bool { return len(m.broken) > 0 })
	if len(m.broken) == 0 || !ended {
		t.Errorf("dug %v, the step came to its end: %v", m.broken, ended)
	}
}

// With diamonds in sight all around it did not make its pickaxe, for which it had enough, and dug them all with that of iron.
func TestMakesWhatItCanBeforeTheNextFind(t *testing.T) {
	t.Parallel()
	world := meadow()
	diamonds(world)
	m, dugBefore := startMiner(t, world, "iron_pickaxe"), -1
	m.isOff = true
	livingOf(m.Bot).planner.Goal("pickaxe", func(facts) []plan.Way {
		if dugBefore >= 0 {
			return isReached
		}
		return []plan.Way{{simpleStep("craft at my table diamond_pickaxe", ticksToFindNow, func(*bot.Job) { dugBefore = len(m.broken) })}}
	})
	m.lives(1000, func() bool { return m.held("diamond") == 3 })
	if dugBefore != 0 || m.held("diamond") != 3 {
		t.Errorf("it has dug %d before, and has %d diamonds", dugBefore, m.held("diamond"))
	}
}

// An order goes before every find.
func TestLeavesNoOrderForAFind(t *testing.T) {
	t.Parallel()
	world := meadow()
	diamonds(world)
	m := startMiner(t, world, "iron_pickaxe")
	m.wants(m.ends(bot.Order{Skill: "go", Title: "go", Run: func(j *bot.Job) {
		(&Trip{Goals: []geom.Cell{cellAt(24, 1, 0)}, CanLeave: true}).Go(j)
	}}, 1000), "")
	if m.held("diamond") > 0 {
		t.Error("it has dug them")
	}
}

// What answers a danger is not left for a find, and comes to its end first.
func TestTakesNoFindInAFight(t *testing.T) {
	t.Parallel()
	m := startMiner(t, meadow(), "iron_pickaxe")
	isDue, ended := false, 0
	m.Alarm("danger", 1, func(*bot.Bot) *bot.Order {
		if !isDue {
			return nil
		}
		isDue = false
		return &bot.Order{Skill: "fight", Title: "fight", Run: func(j *bot.Job) { j.Wait(150); mayLeave(j); ended = m.Ticks }}
	})
	m.lives(60, m.passes(6))
	isDue = true
	fill(m.Grid, 9, 1, 4, 11, 1, 4, "diamond_ore")
	m.lives(1000, func() bool { return len(m.broken) > 0 })
	if ended == 0 || len(m.broken) == 0 {
		t.Errorf("dug %v, the fight ended in tick %d", m.broken, ended)
	}
}

// On a bridge over a deep fall it goes on to the other side first.
func TestLeavesNoBridgeForAFind(t *testing.T) {
	t.Parallel()
	world := meadow()
	fill(world, 6, -9, -32, 16, 0, 31, "air")
	fill(world, 6, 0, 0, 16, 0, 0, "stone")
	m := startMiner(t, world, "iron_pickaxe")
	m.lives(100, m.passes(9))
	fill(m.Grid, 2, 1, 4, 4, 1, 4, "diamond_ore")
	turns := 0.0
	for range 3000 {
		if m.tick(); m.held("diamond") == 3 {
			break
		}
		turns = max(turns, m.Body.Position.X)
	}
	if m.held("diamond") != 3 || turns < 17 || turns > 20 {
		t.Errorf("%d diamonds, it turned at %.1f", m.held("diamond"), turns)
	}
}

// Two of the same worth, one on each side: first all of the one, then all of the other.
func TestDoesNotGoToAndFroBetweenFinds(t *testing.T) {
	t.Parallel()
	m := startMiner(t, meadow(), "iron_pickaxe")
	m.lives(60, m.passes(6))
	for _, z := range []int{-9, 9} {
		fill(m.Grid, 10, 1, z, 12, 1, z, "diamond_ore")
	}
	sides, side := 0, 0.0
	for range 3000 {
		if m.tick(); m.isOff {
			break
		}
		if z := m.Body.Position.Z; (z > 3 || z < -3) && z*side <= 0 {
			sides, side = sides+1, z
		}
	}
	if m.held("diamond") != 6 || sides != 2 || m.trips > 3 {
		t.Errorf("%d diamonds, %d times to a side, begun %d times", m.held("diamond"), sides, m.trips)
	}
}

// On its way to some coal it sees diamonds: they go first, and the coal after them. The other way round it goes on.
func TestLeavesAFindForAMuchBetterOne(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ first, second, dugFirst string }{{"coal_ore", "diamond_ore", "diamond_ore"}, {"diamond_ore", "coal_ore", "diamond_ore"}} {
		m := startMiner(t, meadow(), "iron_pickaxe")
		m.lives(60, m.passes(6))
		fill(m.Grid, 9, 1, 20, 11, 1, 20, c.first)
		m.lives(200, func() bool { return m.Body.Position.Z > 6 })
		fill(m.Grid, 13, 1, 14, 14, 1, 14, c.second)
		if !m.arrives(2000) || len(m.broken) != 5 || m.broken[0].name != c.dugFirst || m.broken[1].name != c.dugFirst {
			t.Errorf("%s and then %s: dug %v", c.first, c.second, m.broken)
		}
	}
}

// What did not work has to wait, and what the step gets anyway is no reason to leave it.
func TestBestFind(t *testing.T) {
	t.Parallel()
	world := meadow()
	fill(world, 5, 1, 2, 5, 1, 3, "iron_ore")
	m := startMiner(t, world, "iron_pickaxe")
	m.wants(m.ends(bot.Order{Skill: "look", Title: "look", Run: func(j *bot.Job) {
		f := &livingOf(m.Bot).finds
		f.watch(m.Bot)
		f.begin(j)
		f.end(j)
		best := f.bestFor(m.Bot, nil)
		if best == nil || best.count != 2 || f.bestFor(m.Bot, []plan.Amount{{Item: "raw_iron", Count: 1}}) != nil {
			t.Error("the iron", best)
		}
		livingOf(m.Bot).refuse(m.Bot, best.key())
		if f.bestFor(m.Bot, nil) != nil {
			t.Error("it tries the same again")
		}
	}}, 100), "")
}

// Somebody else has taken them: it goes on with its work, and does not come back.
func TestFindThatIsGone(t *testing.T) {
	t.Parallel()
	m := startMiner(t, meadow(), "iron_pickaxe")
	m.lives(60, m.passes(6))
	fill(m.Grid, 9, 1, 20, 11, 1, 20, "diamond_ore")
	m.lives(200, func() bool { return m.Body.Position.Z > 8 })
	fill(m.Grid, 9, 1, 20, 11, 1, 20, "air")
	if !m.arrives(1000) || m.trips != 2 {
		t.Errorf("begun %d times, at %v", m.trips, m.Body.Position)
	}
}

// Iron for a shield was ready in 11 s, and the bot went down into its mine for ten minutes.
func TestWaitsForWhatIsReadySoon(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, key string
		wait      int // for both pieces, the first one is ready 200 ticks sooner
		plans     int // pieces
		change    func(*facts)
		waits     bool
	}{
		{"before it goes to the mine", "get more raw_iron", 216, 0, func(*facts) {}, true},
		{"before it looks for more", lookBelowFor + "raw_iron", 216, 0, func(*facts) {}, true},
		{"it grows, and that takes days", "get more raw_iron", 216, 0, func(f *facts) { f.underWay[0].grows = true }, false},
		{"the piece that it needs is ready sooner", "get more raw_iron", 416, 1, func(*facts) {}, true},
		{"it needs all of it", "get more raw_iron", 416, 2, func(*facts) {}, false},
		{"80 s are too long", "get more raw_iron", 1600, 0, func(*facts) {}, false},
		{"what it does here goes first", "craft at my table shield", 216, 0, func(*facts) {}, false},
		{"there is stone beside it", "get more cobblestone", 216, 0, func(f *facts) { f.isInMine = true }, false},
		{"the furnace is far away", "get more raw_iron", 216, 0, func(f *facts) { f.underWay[0].way = 300 }, false},
		{"it did not work just now", "get more raw_iron", 216, 0, func(f *facts) { f.refused = map[string]bool{"fetch iron_ingot": true} }, false},
	} {
		m := startMiner(t, meadow())
		now := facts{underWay: []arriving{{key: "fetch iron_ingot", wait: c.wait, way: 5, gives: []plan.Amount{{Item: "iron_ingot", Count: 2}}}}}
		c.change(&now)
		planned := []plan.Step{{Key: c.key}}
		if c.plans > 0 {
			planned = append(planned, now.underWay[0].part(0, c.plans).step(now))
		}
		if got := waitsInstead(m.Bot, now, plan.Step{Key: c.key}, planned); (got.Key == "fetch iron_ingot") != c.waits {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// All of it: with the next iron right beside the furnace the bot takes that meanwhile.
func TestFetchesBeforeItLeaves(t *testing.T) {
	t.Parallel()
	for _, isNear := range []bool{false, true} {
		world := meadow()
		fill(world, 2, 1, 2, 2, 1, 2, "furnace")
		if isNear {
			fill(world, -2, 1, -2, -2, 1, -2, "iron_ore")
		}
		m, did := startMiner(t, world, "stone_pickaxe"), []string{}
		m.isOff = true
		s := &started{what: "iron_ingot", cell: cellAt(2, 1, 2), isThere: isFurnace, ready: m.GameTime + 220,
			gives: []plan.Amount{{Item: "iron_ingot", Count: 1}},
			fetch: func(_ *bot.Job, s *started) { did = append(did, "fetch"); underWayOf(m.Bot).forget(s) }}
		underWayOf(m.Bot).add(m.Bot, s)
		livingOf(m.Bot).planner.Goal("iron", func(facts) []plan.Way {
			return []plan.Way{{plan.Step{Key: "get more raw_iron", Ticks: 1600, Do: func(int) bot.Order {
				return bot.Order{Run: func(j *bot.Job) { did = append(did, "work"); j.Wait(50) }}
			}}}}
		})
		for tick := 0; tick < 400 && len(did) < 3; tick++ {
			m.Apply(protocol.SetTime{GameTime: int64(1000 + tick)})
			m.lives(1, func() bool { return false })
		}
		if did[0] != "fetch" || did[1] != "work" || m.held("raw_iron") != map[bool]int{true: 1}[isNear] {
			t.Errorf("iron beside it %v: it did %v, has %d", isNear, did, m.held("raw_iron"))
		}
	}
}

// inAFloor is a tunnel to the east with a pit in its floor, and two diamonds below that. Without the first one nobody gets past.
func inAFloor() *grid.Grid {
	world := meadow()
	fill(world, 3, 1, -4, 20, 4, 4, "stone")
	fill(world, 3, 1, 0, 20, 2, 0, "air")
	fill(world, 9, 0, 0, 9, 0, 0, "air")
	fill(world, 9, -2, 0, 9, -1, 0, "diamond_ore")
	return world
}

// An alarm in the middle does not leave the floor open and the diamonds below, also when it is hungry then and takes no find.
func TestTakesAFindInTheFloor(t *testing.T) {
	t.Parallel()
	for _, hasAlarm := range []bool{false, true} {
		m, fights, isOpen := startMiner(t, inAFloor(), "iron_pickaxe", "iron_sword"), 0, 0
		m.has("cobblestone", 20)
		wins(m.Bot, func() bool { return hasAlarm && len(m.broken) > 0 && fights == 0 }, func() {
			fights++
			m.Status.GameMode, m.Status.IsKnown, m.Status.Health, m.Status.Food = bot.Survival, true, 20, 10
			m.Inventory.Slots[30] = protocol.Stack{}
		})
		livingOf(m.Bot).planner.GoalBefore("go there", "see", func(facts) []plan.Way {
			if len(m.broken) > 0 && !m.Grid.At(cellAt(9, -1, 0)).IsFull {
				isOpen++
			}
			return isReached
		})
		if !m.arrives(3000) || m.held("diamond") != 2 || isOpen > 0 || (fights == 1) != hasAlarm {
			t.Errorf("an alarm %v: %d diamonds, planned %d times with a hole in the floor, %d fights, at %v", hasAlarm, m.held("diamond"),
				isOpen, fights, m.Body.Position)
		}
		if f := m.find("diamond"); !hasAlarm && f != nil {
			t.Errorf("%v is still a find", f)
		}
	}
}

// The price of such a find is also the way into the hole and out of it.
func TestCountsTheHoleToTheWayOfAFind(t *testing.T) {
	t.Parallel()
	m := startMiner(t, inAFloor(), "iron_pickaxe")
	m.has("cobblestone", 20)
	m.wants(m.ends(onItsOwn(func(j *bot.Job) {
		f := &livingOf(m.Bot).finds
		f.watch(m.Bot)
		f.begin(j)
		f.end(j)
		digging := 2 * (ticksWithBest(m.Bot, firstState("diamond_ore")) + ticksToPickUp)
		if v := m.find("diamond"); v == nil || v.plan == nil || v.plan.inHole < 2 ||
			v.ticks != ticksThereAndBack(v.plan.way)+int(digging+v.plan.inHole*ticksForBlock) {
			t.Errorf("%+v", v)
		}
	}), 100), "")
}

// What has killed it there is still there. Its rule is for all that it could go for.
func TestLeavesOutAFindWhereItHasDied(t *testing.T) {
	t.Parallel()
	for _, hasDied := range []bool{false, true} {
		world := cave(2)
		fill(world, 24, 1, 4, 26, 1, 4, "diamond_ore")
		m := startMiner(t, world, "iron_pickaxe", "iron_sword")
		if hasDied {
			hasDiedAt(m.Bot, cellAt(30, 1, 4))
		}
		m.lives(40, func() bool { return m.find("diamond") != nil })
		v := m.find("diamond")
		if v == nil || v.isWorthIt() == hasDied || hasDied && v.why != "it has died around there" {
			t.Errorf("died %v: %v, %+v", hasDied, v, v)
		}
	}
}

// From a find it comes back, and takes its table along only when it goes away for good.
func TestLeavesItsTableForAFind(t *testing.T) {
	t.Parallel()
	world := meadow()
	diamonds(world)
	m := startMiner(t, world, "iron_pickaxe")
	m.isOff = true
	fill(world, 2, 1, 2, 2, 1, 2, aTable)
	placesOf(m.Bot).hasPlaced(m.Bot, cellAt(2, 1, 2)).forWork = true
	livingOf(m.Bot).searchFor(m.Bot, "get more logs").isMissing = true // now a table is dear
	table := cellAt(2, 1, 2)
	m.lives(1500, func() bool { return m.held("diamond") == 3 })
	if m.held("diamond") != 3 || slices.Contains(m.cells(), table) {
		t.Errorf("%d diamonds, broken %v", m.held("diamond"), m.broken)
	}
	m.isOff = false
	m.arrives(1500)
	if !slices.Contains(m.cells(), table) {
		t.Error("it has not taken its table along", m.broken)
	}
}
