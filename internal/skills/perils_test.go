package skills

import (
	"bytes"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// cave is a wide hall under the ground, with the feet at y 1.
func cave(radius int) *grid.Grid {
	world, n := testworld.New(radius, "stone"), 16*radius
	fill(world, -n, 12, -n, n-1, 12, n-1, "bedrock")
	return world
}

// onItsOwn does it as a part of its life, and not for an order.
func onItsOwn(run func(*bot.Job)) bot.Order {
	return bot.Order{Skill: liveAlone, Title: liveAlone, Run: run}
}

// isLiving from now on, without doing anything.
func isLiving(b *bot.Bot) { b.Jobs.Give(onItsOwn(func(j *bot.Job) { j.Wait(1 << 30) })) }

// hasDiedAt the cells under the ground, one after another at this game time.
func hasDiedAt(b *bot.Bot, cells ...geom.Cell) {
	for _, cell := range cells {
		p := placesOf(b)
		p.deaths = append(slices.Clone(p.deaths), death{knownPlace{b.Dimension.Name, cell}, b.GameTime})
	}
}

func TestOnlyADeathUnderTheGroundSaysSomethingAboutThePlace(t *testing.T) {
	shaft := testworld.New(2, "stone")
	fill(shaft, -32, 1, -32, 31, 10, 31, "stone")
	fill(shaft, -1, 1, -1, 1, 10, 1, "air")
	wall := testworld.Flat()
	fill(wall, 2, 1, -32, 31, 10, 31, "stone")
	for name, c := range map[string]struct {
		world  *grid.Grid
		counts bool
	}{"on open ground": {testworld.Flat(), false}, "beside a hill": {wall, false}, "in a cave": {cave(2), true}, "in a shaft": {shaft, true}} {
		q := startWithMemory(t, c.world, cellAt(0, 1, 0))
		diesWith(q, "diamond", cellAt(0, 1, 0))
		isLiving(q.Bot)
		if counts := perilsOf(q.Bot).has(cellAt(5, 1, 0)); counts != c.counts {
			t.Errorf("%s: %v", name, counts)
		}
	}
}

func TestAvoidsAPlaceLongerAfterEachDeath(t *testing.T) {
	q := startWithMemory(t, cave(2), cellAt(0, 1, 0))
	isLiving(q.Bot)
	here, near, far := cellAt(0, 1, 0), cellAt(samePeril, 1, 0), cellAt(samePeril+1, 1, 0)
	for i, days := range []int{1, 2, 4, 8, 8} {
		q.Apply(protocol.SetTime{GameTime: int64(i*100 + 1)})
		diesWith(q, "diamond", here)
		isLiving(q.Bot)
		p := perilsOf(q.Bot)
		if deaths, ticks, _ := p.around(near); deaths != i+1 || ticks != days*dayTicks || p.has(far) {
			t.Errorf("death %d: %d, %d ticks, far away %v", i+1, deaths, ticks, p.has(far))
		}
		p.now += days*dayTicks - 1
		before := p.has(here)
		if p.now++; !before || p.has(here) {
			t.Errorf("death %d: the time is over at another moment", i+1)
		}
		if p.dimension = "the_nether"; p.has(here) {
			t.Error("it is another world")
		}
	}
	q.Apply(protocol.SetTime{GameTime: diedLongAgo + 1000}) // all that is long ago
	diesWith(q, "diamond", here)
	isLiving(q.Bot)
	if deaths, ticks, _ := perilsOf(q.Bot).around(here); deaths != 1 || ticks != dayTicks || len(placesOf(q.Bot).deaths) != 1 {
		t.Error(deaths, ticks)
	}
}

func TestFetchesItsThingsOnceFromAPeril(t *testing.T) {
	for _, c := range []struct {
		name   string
		deaths int
		tries  int
		later  int // ticks
		goes   bool
	}{
		{"after the first death", 1, 0, 0, true},
		{"again after it did not get them", 1, 1, 0, false},
		{"after the second death, also with a sword", 2, 0, 0, false},
		{"when the time is over", 2, 0, 2 * dayTicks, true},
	} {
		q := startWithMemory(t, cave(3), cellAt(0, 1, 0))
		for range c.deaths {
			diesWith(q, "diamond", cellAt(20, 1, 0))
		}
		for i, item := range []string{"stone_sword", "mutton"} {
			q.Inventory.Slots[21+i] = one(item)
		}
		lost := q.drop("diamond", middle(cellAt(20, 1, 3)))
		placesOf(q.Bot).losses[c.deaths-1].tries = c.tries
		q.Apply(protocol.SetTime{GameTime: int64(c.later)})
		q.wants(q.ends(onItsOwn(fetchThings), 600), "")
		if goes := q.Entities.Get(lost.ID) == nil; goes != c.goes {
			t.Errorf("%s: goes %v", c.name, goes)
		}
		if !c.goes && len(placesOf(q.Bot).losses) != c.deaths {
			t.Errorf("%s: it has forgotten them", c.name)
		}
	}
}

// Six times it went back to where it had died for the iron in its furnace.
func TestLeavesItsFurnaceWhereItHasDied(t *testing.T) {
	var log bytes.Buffer
	logbook.AddOutput(&log)
	world := cave(4)
	q := startWithMemory(t, world, cellAt(0, 1, 0))
	a := &aloneBot{game: q.game}
	Living(a.Bot)
	a.gameTime(1000)
	planner := plan.New[facts](func(string, int, bool) bot.Order { return bot.Order{} })
	livingOf(a.Bot).planner = planner
	planner.Goal("fetch", func(f facts) []plan.Way {
		way := plan.Way{}
		for _, arriving := range f.underWay {
			way = append(way, arriving.step(f))
		}
		return []plan.Way{way}
	})
	a.goal("other", func() bool { return false }, func() routine.Reason { return "" })
	furnace := cellAt(40, 1, 0)
	testworld.Put(a.Grid, furnace, "furnace")
	a.hasStarted(furnace, 0)
	hasDiedAt(a.Bot, cellAt(25, 1, 0), cellAt(20, 1, 9))
	a.lives(100)
	if slices.Contains(a.did, "fetch") || len(a.did) < 5 || len(underWayOf(a.Bot).all) != 1 {
		t.Error("it does not do other work meanwhile", a.did)
	}
	text := "[PLACES] I leave out fetch iron_ingot at <40 1 0>: I have died around <40 1 0>, deaths: 2, for 2400 s more"
	if strings.Count(log.String(), text) != 1 {
		t.Error("it does not say it once", log.String())
	}
	a.gameTime(1000 + 2*dayTicks)
	a.lives(600)
	if !slices.Contains(a.did, "fetch") {
		t.Error("it does not come for it when the time is over", a.did)
	}
}

// An order of the player goes before its fear, and what is right beside it costs no way.
func TestWhenItGoesToAPerilAllTheSame(t *testing.T) {
	a := startAlone(t)
	furnace := ground(a.Grid, 20, 2)
	testworld.Put(a.Grid, furnace, "furnace")
	a.hasStarted(furnace, 600)
	hasDiedAt(a.Bot, furnace)
	isLiving(a.Bot)
	if len(arrivals(a.Bot)) != 0 || hasToStay(a.Bot) {
		t.Error("it stays for it, or goes there")
	}
	a.Body.Position = middle(furnace.Offset(-5, 0, 0))
	if len(arrivals(a.Bot)) != 1 {
		t.Error("it stands beside it")
	}
	a.Body.Position = middle(furnace.Offset(-18, 0, 0))
	a.Jobs.Give(Get("logs", 3))
	if len(arrivals(a.Bot)) != 1 || perilsOf(a.Bot).has(furnace) {
		t.Error("the player has asked for it")
	}
}

func TestMakesIronInAnotherFurnaceMeanwhile(t *testing.T) {
	l := newLife(t, itemCounts{"raw_iron": 3, "coal": 2, "furnace": 1, "stick": 4, plan.Table: 1})
	l.isInMine = true // the one that is left out is not among the facts
	if got := textsOf(l.plan("iron pickaxe")); !slices.Contains(got, "smelt at my furnace iron_ingot 3") {
		t.Error(got)
	}
}

func TestTakesAnotherChestThanThatWhereItHasDied(t *testing.T) {
	y := onLot(t, testworld.New(4, "stone"), origin, nil)
	near, far := geom.Cell{X: 12, Y: 1}, geom.Cell{X: -25, Y: 1}
	y.hasChest(near, 20, map[string]int{"coal": 5})
	y.hasChest(far, 20, map[string]int{"coal": 5})
	isLiving(y.Bot)
	for _, want := range []geom.Cell{near, far} {
		if cell, _, ok := chestWith(y.Bot, "coal", 3); !ok || cell != want {
			t.Error(cell, want)
		}
		hasDiedAt(y.Bot, geom.Cell{X: 20, Y: 1})
	}
	if got := inChests(y.Bot)["coal"]; got != 5 {
		t.Error("it counts on what it does not fetch", got)
	}
}

// A death at the door does not make it homeless.
func TestItsHomeIsNoPeril(t *testing.T) {
	y, mine := inNewHome(t, nil)
	y.hasChest(mine.chest(), 20, map[string]int{"coal": 5})
	isLiving(y.Bot)
	hasDiedAt(y.Bot, mine.door(), mine.door(), mine.door())
	p := perilsOf(y.Bot)
	for _, cell := range append(mine.furniture(), mine.Entrance, mine.chest(), mine.otherHalf()) {
		if p.has(cell) {
			t.Error(cell)
		}
	}
	if !p.has(mine.Entrance.Offset(12, 0, 0)) {
		t.Error("what is around is one")
	}
	if _, _, ok := chestWith(y.Bot, "coal", 3); !ok {
		t.Error("it does not use its chest")
	}
	y.Body.Position = middle(mine.at(0, -20))
	y.wants("way home", string(y.ends(onItsOwn(func(j *bot.Job) { goHome(j, mine) }), 2000).Reason), "")
	if !isInHome(y.Bot) {
		t.Error(y.Body.Position)
	}
}

func TestRemembersWhereItHasDiedWhenItIsStartedAgain(t *testing.T) {
	q, file := startWithMemory(t, cave(2), cellAt(0, 1, 0)), filepath.Join(t.TempDir(), "a.json")
	q.Apply(protocol.SetTime{GameTime: 5000})
	diesWith(q, "diamond", cellAt(9, 1, 0))
	(&memoryFile{name: file}).save(placesOf(q.Bot), true)
	again := start(t, cave(2), cellAt(0, 1, 0))
	Memory(file)(again.Bot)
	isLiving(again.Bot)
	for _, c := range []struct {
		time  int
		avoid bool
	}{{0, true}, {6000, true}, {4999 + dayTicks, true}, {5000 + dayTicks, false}} { // 0 until the server has said it
		if again.GameTime = c.time; perilsOf(again.Bot).has(cellAt(9, 1, 0)) != c.avoid {
			t.Error(c)
		}
	}
}

// Ways are more expensive there, and not closed.
func TestWayThroughAPeril(t *testing.T) {
	for _, c := range []struct {
		name   string
		beside int // how far away the other way is, 0 for none
		goes   bool
	}{{"the only way", 0, true}, {"another one is not much longer", 34, false}} {
		world := testworld.New(5, "stone")
		fill(world, -80, 1, -80, 79, 3, 79, "bedrock")
		fill(world, -50, 1, 0, 50, 3, 0, "air")
		if c.beside > 0 {
			fill(world, -50, 1, c.beside, 50, 3, c.beside, "air")
			fill(world, -50, 1, 0, -50, 3, c.beside, "air")
			fill(world, 50, 1, 0, 50, 3, c.beside, "air")
		}
		q := startWithMemory(t, world, cellAt(-50, 1, 0))
		hasDiedAt(q.Bot, cellAt(0, 1, 0), cellAt(0, 1, 0))
		went := false
		q.EachTick(func() { went = went || q.Body.Position.Distance(middle(cellAt(0, 1, 0))) < 5 })
		q.wants(q.ends(onItsOwn(func(j *bot.Job) { (&Trip{Goals: []geom.Cell{cellAt(50, 1, 0)}}).Go(j) }), 5000), "")
		if went != c.goes {
			t.Errorf("%s: it went through there: %v", c.name, went)
		}
		out := q.ends(onItsOwn(func(j *bot.Job) { (&Trip{Goals: []geom.Cell{cellAt(0, 1, 0)}}).Go(j) }), 5000)
		q.wants(out, "")
		q.wants(q.ends(onItsOwn(func(j *bot.Job) { (&Trip{Goals: []geom.Cell{cellAt(-50, 1, 0)}}).Go(j) }), 5000), "") // and out of it
	}
}

func TestRouteAroundAPeril(t *testing.T) {
	trail := &trails{}
	trail.walked(1, [2]int{-80, 0}, [2]int{80, 0}, [2]int{80, 60}, [2]int{-80, 60}, [2]int{-80, 0})
	passes := func() bool {
		return slices.ContainsFunc(trail.route(cellAt(-80, 1, 0), cellAt(80, 1, 0), closedEnds{}), func(n int) bool {
			return trail.points[n].Distance(cellAt(0, 1, 0)) < 9
		})
	}
	if !passes() {
		t.Error("this is the shortest")
	}
	trail.perils = perils{deaths: []death{{at: knownPlace{"overworld", cellAt(0, 1, 0)}}}, dimension: "overworld"}
	if passes() {
		t.Error("it goes around")
	}
	trail = &trails{perils: trail.perils}
	trail.walked(1, [2]int{-80, 0}, [2]int{80, 0})
	if !passes() {
		t.Error("this is the only one")
	}
}

func TestExploresAwayFromWhereItHasDied(t *testing.T) {
	q := startWithMemory(t, testworld.New(5, "stone"), cellAt(0, 1, 0))
	isLiving(q.Bot)
	b := q.Bot
	leg := func(start geom.Cell, places ...geom.Cell) (out leg) {
		return newLeg(b, start, places, nil).find(t.Context())
	}
	been := cellAt(-40, 1, 0)
	if way := leg(cellAt(0, 1, 0), been).way; len(way) == 0 || way[len(way)-1].X < 8 {
		t.Error("it goes on outwards", way)
	}
	died := cellAt(36, 1, 0)
	hasDiedAt(b, died)
	for _, start := range []geom.Cell{cellAt(0, 1, 0), cellAt(20, 1, 0)} {
		way := leg(start, been).way
		if len(way) == 0 || way[len(way)-1].Distance(died) <= samePeril {
			t.Error(start, way)
			continue
		}
		for i := 1; i < len(way); i++ {
			if after := way[i].Distance(died); after <= samePeril && after < way[i-1].Distance(died) {
				t.Error("it goes past there", way)
				break
			}
		}
	}
	fill(b.Grid, 26, 1, -10, 46, 9, 10, "bedrock") // where it has died it is shut in, and looks around there all the same
	fill(b.Grid, 27, 1, -9, 45, 9, 9, "air")
	if way := leg(cellAt(28, 1, 0)).way; len(way) == 0 {
		t.Error("it stays there")
	}
}

func TestGetsNothingFromWhereItHasDied(t *testing.T) {
	t.Run("ore", func(t *testing.T) {
		world := meadow()
		testworld.Put(world, cellAt(8, 1, 0), "coal_ore")
		testworld.Put(world, cellAt(-20, 1, 0), "coal_ore")
		q := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe")
		hasDiedAt(q.Bot, cellAt(25, -8, 0))
		q.wants(q.ends(onItsOwn(Get("coal", 1).Run), 3000), "")
		if len(q.broken) != 1 || q.broken[0].cell != cellAt(-20, 1, 0) {
			t.Error(q.broken)
		}
	})
	t.Run("stone", func(t *testing.T) { // nor does it dig down there; the planner looks elsewhere then
		q := openQuarry(t, meadow(), cellAt(0, 1, 0), "wooden_pickaxe")
		for _, died := range []geom.Cell{cellAt(0, 20, 0), cellAt(10, -8, 0)} { // the steps would lead away from it, or to it
			placesOf(q.Bot).deaths = nil
			hasDiedAt(q.Bot, died)
			q.wants(q.ends(onItsOwn(Get("cobblestone", 1).Run), 3000), routine.NotFound)
			if len(q.broken) > 0 {
				t.Error(died, q.broken)
			}
		}
		q.wants(q.ends(Get("cobblestone", 1), 3000), "") // for the player it does
	})
	t.Run("its mine", func(t *testing.T) {
		q := startWithMemory(t, testworld.Flat(), cellAt(0, 1, 0))
		p := placesOf(q.Bot)
		p.mines = map[string][]geom.Cell{"overworld": {cellAt(20, -5, 0), cellAt(-24, -5, 0)}}
		isLiving(q.Bot)
		for _, want := range []geom.Cell{cellAt(20, -5, 0), cellAt(-24, -5, 0)} {
			if mine, ok := p.mineNear(q.Bot, wayToMine); !ok || mine != want {
				t.Error(mine, want)
			}
			hasDiedAt(q.Bot, cellAt(20, -8, 0))
		}
		if len(p.mines["overworld"]) != 2 {
			t.Error("it has forgotten its mine")
		}
	})
	t.Run("trees", func(t *testing.T) {
		y := newYard(t, trees2([2]int{10, 0}, [2]int{-12, 0}), home0, boss0)
		nearest := func() (at geom.Vec) {
			_, from, _ := sourceOf(y.Bot, "logs")
			y.Jobs.Give(onItsOwn(func(j *bot.Job) { at, _ = from.nearest(j, nil) }))
			y.until(func() bool { return at != geom.Vec{} }, 400)
			return at
		}
		if at := nearest(); at.X != 10.5 {
			t.Error(at)
		}
		hasDiedAt(y.Bot, cellAt(28, -12, 0))
		if at := nearest(); at.X != -11.5 {
			t.Error(at)
		}
	})
	t.Run("animals", func(t *testing.T) {
		q := startWithMemory(t, testworld.New(4, "stone"), cellAt(0, 1, 0))
		for i, x := range []int{12, -20} {
			q.Apply(protocol.AddEntity{Entity: 50 + i, UUID: wire.UUID{byte(i + 1)},
				Type: gamedata.EntityIDs["cow"], Position: middle(cellAt(x, 1, 0))})
		}
		q.Tick()
		isLiving(q.Bot)
		before := len(animalsNear(q.Bot))
		hasDiedAt(q.Bot, cellAt(30, 1, 0))
		if left := animalsNear(q.Bot); before != 2 || len(left) != 1 || left[0].ID != 51 {
			t.Error(before, left)
		}
	})
}
