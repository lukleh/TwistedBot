package skills

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

var ofIron = itemCounts{"iron_pickaxe": 1, "iron_sword": 1, "iron_axe": 1, "iron_chestplate": 1, "iron_leggings": 1,
	"iron_helmet": 1, "iron_boots": 1}

// hoard is a bot with a home and a real bag and chests. What a step gives comes from the rules of the game, and it takes as
// long as the planner says. By day it is on the land, at night in its mine.
type hoard struct {
	*lot
	planner *plan.Planner[facts]
	now     int // ticks
	done    []string
	refused map[string]bool
	until   int             // tick at which it tries that again
	isHome  bool            // at night, and not in its mine
	lacks   map[string]bool // keys of what is nowhere here
	seeks   map[string]plan.Search
	chests  int
	thrown  map[string]int
}

func startHoard(t *testing.T, has itemCounts) *hoard {
	y, _ := withChest(t, itemCounts{}, singleChest, nil)
	h := &hoard{lot: y, planner: newPlanner(), refused: map[string]bool{}, thrown: itemCounts{}, chests: 1,
		lacks: map[string]bool{}, seeks: map[string]plan.Search{}}
	h.carries(has)
	return h
}

// carries all of it, and wears what it can.
func (h *hoard) carries(has itemCounts) {
	h.t.Helper()
	slots := &h.Inventory.Slots
	clear(slots[:])
	rest := maps.Clone(has)
	for i, piece := range armorPieces {
		for _, name := range []string{"diamond_" + piece, "iron_" + piece} {
			if rest[name] > 0 {
				slots[firstArmorSlot+i] = one(name)
				rest[name]--
				break
			}
		}
	}
	slot := bot.MainSlot
	for _, name := range slices.Sorted(maps.Keys(rest)) {
		for left := rest[name]; left > 0; slot++ {
			if slot == bot.OffhandSlot {
				h.t.Fatalf("no room for %v after %q", has, h.done[max(0, len(h.done)-9):])
			}
			stack := protocol.Stack{Item: protocol.ItemNamed(name)}
			stack.Count = min(left, stack.MaxStack())
			slots[slot], left = stack, left-stack.Count
		}
	}
}

func (h *hoard) has() itemCounts { return h.Inventory.Counts() }

func (h *hoard) gives(items itemCounts) {
	h.t.Helper()
	has := h.has()
	for name, count := range items {
		if has[name] += count; has[name] < 0 {
			h.t.Fatalf("it has no %d %s: %q", -count, name, h.done)
		}
	}
	h.carries(has)
}

func (h *hoard) isNight() bool { return h.now%dayTicks >= 12500 }

func (h *hoard) look() (facts, plan.Question) {
	h.setTime(h.now)
	if h.now >= h.until {
		delete(h.refused, "put away")
	}
	f := factsOf(h.Bot)
	isNight := h.isNight()
	for key := range h.lacks {
		h.seeks[key] = plan.Search{Missing: true, Failed: h.seeks[key].Failed, Rested: h.seeks[key].Rested}
	}
	f.refused, f.seesMeat, f.isShutIn, f.isLate = h.refused, !h.lacks["get more meat"], false, isNight
	f.searches = h.seeks
	f.isInHome, f.isInMine = isNight && h.isHome, isNight && !h.isHome
	q := plan.Question{Has: h.has(), Refused: h.refused, Searches: h.seeks, Stored: f.stored(), Together: len(basicGoals), Table: f.hasWorkshop()}
	if isNight {
		q.Dark = dayTicks - h.now%dayTicks
	}
	return f, q
}

func (h *hoard) next() (plan.Step, bool) {
	h.t.Helper()
	f, q := h.look()
	made := h.planner.Make(h.t.Context(), f, q)
	if len(made.Bugs) > 0 {
		h.t.Fatal(made.Bugs)
	}
	next, ok := made.Next()
	if !ok {
		h.t.Logf("%v, with %+v", made, f)
	}
	return next, ok
}

func (h *hoard) do(step plan.Step) {
	h.t.Helper()
	h.done = append(h.done, step.String())
	h.now += max(20, step.Ticks)
	for key, s := range h.seeks {
		s.Rested += max(20, step.Ticks)
		h.seeks[key] = s
	}
	for _, key := range step.LooksFor {
		h.seeks[key] = plan.Search{Failed: h.seeks[key].Failed + 1}
	}
	delete(h.seeks, step.Key)
	what := step.Key[strings.LastIndex(step.Key, " ")+1:]
	chest := func() *store { c, _ := chestToFill(h.Bot); return c.store }
	switch {
	case step.Key == "get more logs":
		h.gives(itemCounts{"birch_log": step.Count})
	case step.Key == "get more meat":
		h.gives(itemCounts{"beef": step.Count})
	case strings.HasPrefix(step.Key, "get more"), strings.HasPrefix(step.Key, "look under the ground"):
		h.gives(itemCounts{what: step.Count})
	case strings.HasPrefix(step.Key, "smelt"): // it is ready at once
		raw := slices.MaxFunc(smelted()[what], func(a, b string) int { return h.has()[a] - h.has()[b] })
		burns := "coal"
		n := (step.Count*smeltingTicks + 1599) / 1600
		if h.has()[burns] < n {
			burns = slices.MaxFunc(plankNames, func(a, b string) int { return h.has()[a] - h.has()[b] })
			n = (step.Count*smeltingTicks + 299) / 300
		}
		h.gives(itemCounts{raw: -step.Count, burns: -n, what: step.Count})
	case strings.HasPrefix(step.Key, "craft"):
		l := &life{t: h.t, facts: facts{has: h.has()}}
		l.craft(what, step.Count, strings.HasPrefix(step.Key, "craft at my table"))
		h.carries(l.has)
	case strings.HasPrefix(step.Key, "take out"):
		h.takes(what, step.Count)
	case step.Key == "place my chest": // the other half
		h.makesDouble()
		h.gives(itemCounts{aChest: -1})
	case step.Key == "put away in a new chest here":
		h.gives(itemCounts{aChest: -1})
		h.chests++
		h.puts(h.hasChest(geom.Cell{X: 20 + 2*h.chests, Y: 1, Z: 20}, singleChest, itemCounts{}).store)
	case step.Key == "put away":
		h.puts(chest())
	case step.Key == "throw away earth and stone":
		h.throws()
	case step.Key == "explore":
	default:
		h.t.Fatalf("what is %v?", step)
	}
}

func (h *hoard) makesDouble() {
	mine, _ := homeOf(h.Bot)
	c := homeChest(h.lot)
	there, facing := *c.store, "chest[facing="+h.Grid.At(c.Cell).Property("facing")+",type="
	for side, other := range map[string]string{"left": "right", "right": "left"} {
		if half, _ := otherHalfOf(mine.chest(), blocks.Of(testworld.State(facing+side+"]"))); half == mine.otherHalf() {
			testworld.Put(h.Grid, mine.chest(), facing+side+"]")
			testworld.Put(h.Grid, half, facing+other+"]")
		}
	}
	c = homeChest(h.lot)
	c.store.content, c.store.isKnown, c.store.slots = there.content, true, 2*singleChest
	h.countRoom(c.store)
}

func (h *hoard) takes(what string, count int) {
	h.t.Helper()
	for _, t := range placesOf(h.Bot).all() {
		if n := min(count, h.contentOf(t)[what]); n > 0 {
			t.store.content[what] -= n
			count -= n
			h.gives(itemCounts{what: n})
			h.countRoom(t.store)
		}
	}
	if count > 0 {
		h.t.Fatalf("there are %d %s too few", count, what)
	}
}

func (h *hoard) contentOf(t *landmark) itemCounts {
	if t.store == nil {
		return nil
	}
	return t.store.content
}

func (h *hoard) countRoom(c *store) {
	maps.DeleteFunc(c.content, func(_ string, count int) bool { return count == 0 })
	c.free, c.looked = c.slots, h.GameTime
	for name, count := range c.content {
		most := protocol.ItemNamed(name).MaxStack()
		c.free -= (count + most - 1) / most
	}
}

// puts as putInto does: stone not without end, and the rest as long as there is room.
func (h *hoard) puts(c *store) {
	h.t.Helper()
	more, before := notNeeded(h.Bot), len(h.Inventory.Occupied())
	for _, name := range rubbleLast(more) {
		count, most := more[name], protocol.ItemNamed(name).MaxStack()
		if isRubble(name) {
			count = min(count, max(0, roomForRubble(c.content, name)))
		}
		count = min(count, c.free*most+(most-c.content[name]%most)%most)
		c.content[name] += count
		h.gives(itemCounts{name: -count})
		h.countRoom(c)
	}
	if h.throws(); len(h.Inventory.Occupied()) == before { // the chest is full
		h.refused["put away"], h.until = true, h.now+refusedTicks
	}
}

func (h *hoard) throws() {
	gone := itemCounts{}
	for _, slot := range needlessRubble(h.Bot) {
		stack := h.Inventory.Slots[slot]
		gone[stack.Name()] -= stack.Count
		h.thrown[stack.Name()] += stack.Count
	}
	h.gives(gone)
}

// uses up what a day costs: it eats, a pickaxe breaks, and there are torches in its tunnels.
func (h *hoard) uses() {
	has := h.has()
	for name, count := range (itemCounts{"cooked_beef": 2, "iron_pickaxe": 1, "torch": 12}) {
		has[name] = max(0, has[name]-count)
	}
	h.carries(has)
}

// levels of all that has no end. Of stone it gets as much as its chests want.
func (h *hoard) levels() map[string]int {
	f, _ := h.look()
	out := map[string]int{}
	for _, s := range stocks() {
		if s.most == 0 && s.get != "cobblestone" {
			out[s.get] = s.level(f)
		}
	}
	return out
}

func (h *hoard) owned() map[string]int {
	f, _ := h.look()
	out := map[string]int{}
	for _, s := range stocks() {
		out[s.get] = f.owns(s.names)
	}
	return out
}

// madeOfDiamonds is what the bot makes of them before it gets more of its stocks.
var madeOfDiamonds = itemCounts{"diamond_pickaxe": 1, "diamond_sword": 1, "diamond_chestplate": 1, "diamond_leggings": 1,
	"diamond_helmet": 1, "diamond_boots": 1}

var hasEverything = withItems(hasTools, madeOfDiamonds, itemCounts{"iron_axe": 1, "white_bed": 1, "crafting_table": 1, "furnace": 1, "dirt": 24, "torch": 16,
	"oak_log": 32, "cobblestone": 64, "coal": 9, "stick": 9, "cooked_beef": 10, "chest": 1, "shield": 1})

// The case from the server: all of iron, and 8 times each stock. It had nothing to do, day and night.
func TestNeverHasEnough(t *testing.T) {
	h := startHoard(t, hasEverything)
	homeChest(h.lot).store.content = itemCounts{"oak_log": 128, "cobblestone": 256, "coal": 64, "raw_iron": 64}
	h.countRoom(homeChest(h.lot).store)
	for _, now := range []int{1000, 18000} {
		h.now = now
		if step, ok := h.next(); !ok || step.Key == "explore" {
			t.Errorf("at %d: %v", now, step)
		}
	}
}

// Three weeks: it always has something to do, and all of its stocks grow, none far more than the others.
func TestItsStocksGrowForEver(t *testing.T) {
	const days = 21
	h := startHoard(t, hasEverything)
	least, turns, last := slices.Min(slices.Collect(maps.Values(h.levels()))), 0, ""
	for day := range days {
		for h.now < (day+1)*dayTicks {
			step, ok := h.next()
			if !ok || step.Key == "explore" {
				t.Fatalf("day %d, tick %d: nothing to do after %q, with %v and %v free, and %v", day,
					h.now%dayTicks, h.done[max(0, len(h.done)-5):], h.has(), freeSlots(h.Bot), h.owned())
			}
			if strings.HasPrefix(step.Key, "get more") && step.Key != last {
				turns, last = turns+1, step.Key
			}
			h.do(step)
		}
		h.uses()
		if day == days/2 || day == days-1 {
			now := slices.Min(slices.Collect(maps.Values(h.levels())))
			if now <= least {
				t.Errorf("day %d: %v, and the least before was %d", day, h.levels(), least)
			}
			least = now
			t.Logf("day %d: %v in %d chests, levels %v", day, h.owned(), h.chests, h.levels())
		}
	}
	levels := slices.Sorted(maps.Values(h.levels()))
	if levels[len(levels)-1]-levels[0] > mostAhead {
		t.Errorf("one side grows alone: %v", h.levels())
	}
	if h.chests < 2 {
		t.Error("it makes no more chests")
	}
	if turns > 12*days {
		t.Errorf("it goes from one thing to the next %d times", turns)
	}
	t.Logf("%d steps, %d turns", len(h.done), turns)
	if stone := h.owned()["cobblestone"]; stone <= enoughRubble+stockOfStone {
		t.Errorf("only %d stones in %d chests", stone, h.chests)
	} else if h.thrown["cobblestone"] > stone/3 { // a chest can be full before it has put them away
		t.Errorf("it has thrown away what it got: %v of %d", h.thrown, stone)
	}
}

func TestWorksAtNightWhereverItCan(t *testing.T) {
	h := startHoard(t, hasEverything)
	h.now = 18000
	step, ok := h.next()
	if !ok || !step.Inside {
		t.Errorf("in its mine: %v", step)
	}
	h.isHome = true
	homeChest(h.lot).store.content = itemCounts{"raw_iron": 16, "coal": 16}
	if step, ok := h.next(); !ok || step.Key != "take out raw_iron" { // for the furnace
		t.Errorf("at home: %v", step)
	}
	h.isHome = false
	homeChest(h.lot).store.content = itemCounts{"raw_iron": 192, "iron_ingot": 192, "coal": 192, "cooked_beef": 192, "torch": 192,
		"shield": 1}
	for name := range ofIron {
		homeChest(h.lot).store.content[name] = 1
	}
	h.carries(withItems(hasEverything, itemCounts{"oak_log": 20})) // it is short of these, and there are no trees at night
	h.countRoom(homeChest(h.lot).store)
	h.refused["get more cobblestone"] = true
	if step, ok := h.next(); !ok || !strings.HasPrefix(step.Key, "get more") || !step.Inside {
		t.Errorf("far ahead with the rest: %v", step)
	}
	h.now = 1000
	h.lacks["get more logs"] = true // by day it goes where there may be some, and makes before what it can in a moment
	step, _ = h.next()
	for range 40 {
		if step.Key == "explore" {
			break
		}
		if step.Ticks > 600 {
			t.Errorf("it does %v first", step)
		}
		h.do(step)
		step, _ = h.next()
	}
	if step.Key != "explore" || !slices.Equal(step.LooksFor, []string{"get more logs"}) {
		t.Errorf("without trees: %v for %v", step, step.LooksFor)
	}
}

// One thing is nowhere here. On a server it then went 400 blocks away, past the trees and the ore beside its home, until it
// had no home any more; that was most of each day. It goes to look for it, but the rest grows as before.
func TestGetsTheRestWhenOneThingIsNotHere(t *testing.T) {
	const days = 10
	for _, lacks := range []string{"meat", "logs"} {
		h := startHoard(t, hasEverything)
		h.lacks["get more "+lacks] = true
		looked, byDay := 0, 0
		for h.now < days*dayTicks {
			if h.isHome = h.now%(2*dayTicks) > dayTicks; h.has()["cooked_beef"] < 10 { // that would be a need
				h.gives(itemCounts{"cooked_beef": 10 - h.has()["cooked_beef"]})
			}
			begin, isNight := h.now, h.isNight()
			step, ok := h.next()
			if !ok && !h.isHome {
				t.Fatalf("without %s: nothing to do at %d after %q", lacks, h.now%dayTicks, h.done[max(0, len(h.done)-5):])
			}
			if !ok { // it sleeps
				h.now += dayTicks - h.now%dayTicks
				continue
			}
			if h.do(step); !isNight {
				byDay += h.now - begin
				if step.Key == "explore" {
					looked += h.now - begin
				}
			}
		}
		owned := h.owned()
		t.Logf("without %s: %d of %d ticks of the days, and it has %v", lacks, looked, byDay, owned)
		if looked == 0 || looked > byDay/4 {
			t.Errorf("without %s it looks for that for %d of %d ticks", lacks, looked, byDay)
		}
		for name, least := range map[string]int{"coal": 128, "raw_iron": 100, "iron_ingot": 64, "torch": 64} {
			if owned[name] < least {
				t.Errorf("without %s it has only %d %s", lacks, owned[name], name)
			}
		}
	}
}

// Farther away it would live as if it had no home. When there is no way there it works where it is, and only when it has
// no room for that it goes on.
func TestGoesHomeBeforeItIsTooFarAway(t *testing.T) {
	for _, c := range []struct {
		toHome         int
		has, refuse    bool
		looks, hasFull string
	}{{1000, true, false, "explore", "explore"}, {mostTicksHome - 100, true, false, "go home", "go home"},
		{mostTicksHome - 100, true, true, "get more logs", "explore"}, {0, false, false, "explore", "explore"}} {
		for freeSlots, want := range map[int]string{20: c.looks, 0: c.hasFull} {
			l := newLife(t, withItems(hasEverything, itemCounts{"oak_log": 300, "cobblestone": 64, "coal": 300,
				"raw_iron": 300, "torch": 300}))
			l.freeSlots, l.seesMeat, l.refused["go home"] = freeSlots, false, c.refuse
			l.refused["smelt at my furnace iron_ingot"] = true
			l.searches["get more meat"] = plan.Search{Failed: 1}
			if l.toHome = c.toHome; c.has {
				l.hasHome, l.hasChest = true, true
			}
			if got := mustNext(l.nextGoals()).Key; got != want {
				t.Errorf("%v with %d free slots: %q", c, freeSlots, got)
			}
		}
	}
}

// It has a house with two chests 440 blocks away, and began another one: it looked for wool for the bed, and made a door.
func TestGoesBackToItsHomeFromFarAway(t *testing.T) {
	for _, c := range []struct {
		wayBack int
		refuse  bool
		home    string
		hasBed  bool
	}{{mostTicksHome + 100, false, "go home", true}, {mostTicksHome + 100, true, "build my home", false}, {0, false, "build my home", false}} {
		l := newLife(t, withItems(hasEverything, itemCounts{"oak_planks": 64, "oak_door": 1, "crafting_table": 1, "furnace": 1, "torch": 30}))
		delete(l.has, "white_bed")
		l.wayBack, l.refused["go home"], l.sheep["white_wool"] = c.wayBack, c.refuse, 3
		l.canBuild, l.forHome = true, []string{"oak_planks", "cobblestone"}
		if steps := l.plan("bed").Steps(); (len(steps) == 0) != c.hasBed {
			t.Errorf("%v: for the bed %v", c, steps)
		}
		steps := l.plan("home").Steps()
		if len(steps) == 0 || steps[len(steps)-1].Key != c.home {
			t.Errorf("%v: %v", c, steps)
		}
	}
}

func TestKnowsTheWayBackHome(t *testing.T) {
	t.Parallel()
	y := newYard(t, testworld.Flat(), home0, boss0)
	for blocks, want := range map[int]int{100: 0, 420: 0, 440: 3080, 1100: 7700, 1200: 0} {
		placesOf(y.Bot).home = &home{Dimension: y.Dimension.Name, Entrance: feetOf(y.Bot).Offset(blocks, 0, 0), Inwards: geom.Cell{Z: 1}}
		if got := wayBackHome(y.Bot); got < want-10 || got > want+10 {
			t.Errorf("%d blocks: %d", blocks, got)
		}
	}
	placesOf(y.Bot).home = &home{Dimension: "the_nether", Entrance: feetOf(y.Bot).Offset(440, 0, 0), Inwards: geom.Cell{Z: 1}}
	if got := wayBackHome(y.Bot); got != 0 {
		t.Error("in another dimension", got)
	}
}

// On a server it went past the iron beside its home to look for meat, as it wanted 23 of it at once.
func TestTakesTheOreThatIsHereBeforeItLooks(t *testing.T) {
	l := newLife(t, withItems(hasEverything, itemCounts{"oak_log": 300, "cobblestone": 64, "coal": 300, "raw_iron": 92, "torch": 300}))
	for _, key := range []string{"smelt at my furnace iron_ingot", "get more logs", "get more coal"} {
		l.refused[key] = true
	}
	l.seesMeat, l.searches["get more meat"] = false, plan.Search{Rested: 900}
	l.wants(nextOf(l.nextGoals()), "get more raw_iron 8")
}

// In the morning its chest takes them. It had thrown away 3 stacks at dusk, and then got new ones.
func TestKeepsTheStonesThatItsChestWants(t *testing.T) {
	for _, c := range []struct {
		freeSlots, stoneRoom int
		throws               bool
	}{{10, 100, false}, {10, 0, true}, {3, 100, true}} {
		l := newLife(t, withItems(hasEverything, itemCounts{"cobblestone": 250}))
		l.livesAt(400)
		l.hasInChest(itemCounts{})
		l.isInMine, l.isLate, l.isTooFull, l.hasRubble, l.freeSlots, l.stoneRoom = true, true, true, true, c.freeSlots, c.stoneRoom
		if got := l.nightGoals(); (got == "throw away earth and stone") != c.throws {
			t.Errorf("%v: %q", c, got)
		}
	}
}

// A whole night in its mine with a new pickaxe and none to spare. The spare one has to wait for the table at home, and all
// that it could dig waited for that: it did nothing until the morning.
func TestDigsAllNightWithANewPickaxe(t *testing.T) {
	h := startHoard(t, hasEverything)
	there := itemCounts{"oak_log": 200, "cobblestone": 200, "coal": 100, "raw_iron": 50, "iron_ingot": 50, "cooked_beef": 128, "torch": 100,
		"shield": 1}
	for name := range ofIron {
		there[name] = 1
	}
	delete(there, "iron_pickaxe")
	homeChest(h.lot).store.content = there
	h.countRoom(homeChest(h.lot).store)
	for h.now = 12600; h.now < 23000; {
		step, ok := h.next()
		if !ok {
			t.Fatalf("nothing to do at %d after %q", h.now, h.done)
		}
		h.do(step)
	}
}

// While its furnace burned it made ten spares of 45 of its 50 ingots, and had the least of those then.
func TestLeavesIngotsWhenItMakesSpares(t *testing.T) {
	l := newLife(t, withItems(hasEverything, itemCounts{"oak_log": 300, "cobblestone": 64, "coal": 300, "raw_iron": 200, "iron_ingot": 50,
		"cooked_beef": 200, "torch": 300}))
	l.smelts(8, 50, 900)
	for _, key := range []string{"get more raw_iron", "get more coal", "get more cobblestone", "get more logs", "get more meat"} {
		l.refused[key] = true
	}
	for range 40 {
		step, ok := l.nextGoals().Next()
		if !ok || step.Key == "explore" || strings.HasPrefix(step.Key, "fetch") {
			break
		}
		l.do(step)
	}
	if l.has["iron_ingot"] < 16 || l.has["iron_ingot"] == 50 {
		t.Errorf("%d ingots are left: %q", l.has["iron_ingot"], l.done)
	}
}

// It has lost all that it had. What it put aside comes out of the chest, and it makes nothing new.
func TestTakesItsSparesAfterADeath(t *testing.T) {
	h := startHoard(t, nil)
	there := withItems(ofIron, itemCounts{"oak_planks": 64, "white_bed": 1, "dirt": 32, "torch": 64, "cooked_beef": 20, "oak_log": 64,
		"cobblestone": 64, "stick": 9, "coal": 9, "crafting_table": 1, "furnace": 1})
	homeChest(h.lot).store.content = there
	for range 30 {
		step, ok := h.next()
		if !ok || !strings.HasPrefix(step.Key, "take out") {
			break
		}
		h.do(step)
	}
	has := h.has()
	for name := range ofIron {
		if has[name] != 1 {
			t.Errorf("no %s: %q", name, h.done)
		}
	}
	if has["cooked_beef"]*know.FactsOf(named("item:cooked_beef")).Food < stockOfFood {
		t.Errorf("%d to eat: %q", has["cooked_beef"], h.done)
	}
}

func TestPutsAwayMoreFoodThanItCarries(t *testing.T) {
	for _, c := range []struct{ has, more itemCounts }{
		{itemCounts{"cooked_beef": 10, "rotten_flesh": 5}, itemCounts{}},
		{itemCounts{"cooked_beef": 20, "beef": 4, "rotten_flesh": 5}, itemCounts{"cooked_beef": 5, "beef": 4, "rotten_flesh": 5}},
		{itemCounts{"beef": 50}, itemCounts{"beef": 10}},
	} {
		y := onLot(t, testworld.Flat(), origin, c.has)
		if more := notNeeded(y.Bot); !maps.Equal(more, c.more) {
			t.Errorf("%v of %v", more, c.has)
		}
	}
	if keptFood < stockOfFood {
		t.Error("it would put away and take out the same for ever")
	}
}

func TestKeepsAChestForItsMine(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, itemCounts{aChest: 3})
	if more := notNeeded(y.Bot); !maps.Equal(more, itemCounts{aChest: 2}) {
		t.Error(more)
	}
}

func TestPutsAwayTheArmorThatItDoesNotWear(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, itemCounts{"iron_helmet": 1, "iron_sword": 1})
	if more := notNeeded(y.Bot); len(more) > 0 {
		t.Error("it may need it", more)
	}
	y.Inventory.Slots[firstArmorSlot] = one("iron_helmet")
	if more := notNeeded(y.Bot); !maps.Equal(more, itemCounts{"iron_helmet": 1}) {
		t.Error("it wears one", more)
	}
}

// The bag of the night of 2027-01-02, with diamond armor on. No slot was free, and it would have needed all of it.
func TestCarriesOnlyTheBest(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, itemCounts{"diamond_sword": 1, "diamond_pickaxe": 1, "iron_axe": 1, "iron_pickaxe": 1,
		"stone_pickaxe": 1, "iron_sword": 1, "stone_axe": 1, "stone_sword": 1, "iron_helmet": 1, "iron_chestplate": 1,
		"iron_leggings": 1, "iron_boots": 1, aShield: 1})
	for i, piece := range []string{"helmet", "chestplate", "leggings", "boots"} {
		y.Inventory.Slots[firstArmorSlot+i] = one("diamond_" + piece)
	}
	y.Inventory.Slots[bot.OffhandSlot] = one(aShield)
	if more := notNeeded(y.Bot); !maps.Equal(more, itemCounts{"stone_pickaxe": 1, "iron_sword": 1, "stone_axe": 1, "stone_sword": 1,
		"iron_helmet": 1, "iron_chestplate": 1, "iron_leggings": 1, "iron_boots": 1, aShield: 1}) {
		t.Error(more)
	}
	y = onLot(t, testworld.Flat(), origin, itemCounts{"iron_helmet": 1, aShield: 1, "wooden_sword": 1, "golden_sword": 1})
	y.Inventory.Slots[firstArmorSlot] = one("leather_helmet")
	if more := notNeeded(y.Bot); !maps.Equal(more, itemCounts{"wooden_sword": 1}) {
		t.Error("the better ones it will wear and hold", more)
	}
}

// With 3 free slots it gets no more of its stocks, and 2 that it could put away were not worth the way: so it did nothing.
func TestMakesRoomForItsStocks(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, itemCounts{"gravel": 128})
	y.hasChest(origin.Offset(5, 0, 0), singleChest, itemCounts{})
	tools := itemsEnding("_sword", "_axe", "_pickaxe", "_shovel", "_hoe")
	for slot := bot.MainSlot; freeSlots(y.Bot) > 3; slot++ {
		if y.Inventory.Slots[slot].IsEmpty() {
			y.Inventory.Slots[slot], tools = one(tools[0]), tools[1:]
		}
	}
	if len(surplus(y.Bot)) == 0 {
		t.Error("it does not put the gravel away")
	}
}

// Of stone it gets only as much as its chest wants: it would throw the rest away.
func TestGetsOnlyTheStoneThatItKeeps(t *testing.T) {
	for _, c := range []struct {
		carried, room int
		isFar, wants  bool
	}{{32, 0, false, true}, {33, 0, false, false}, {64, 32, false, true}, {65, 32, false, false}, {64, 32, true, false}} {
		l := newLife(t, itemCounts{"cobblestone": c.carried})
		l.stoneRoom, l.chests.hasRoom = c.room, !c.isFar
		gets := slices.ContainsFunc(stocks(), func(s stock) bool { return s.get == "cobblestone" && s.isOfUse(l.look()) })
		if gets != c.wants {
			t.Error(c, gets)
		}
	}
}

func TestCountsWhatIsInFarChests(t *testing.T) {
	y, mine := withChest(t, itemCounts{"coal": 5}, singleChest, itemCounts{"coal": 2})
	y.Body.Position = middle(mine.at(0, 1)) // in the house, which it does not leave at night
	y.hasChest(geom.Cell{X: 30, Y: 1, Z: 30}, singleChest, itemCounts{"coal": 40})
	for _, now := range []int{1000, 18000} {
		y.setTime(now)
		if got := factsOf(y.Bot).owns([]string{"coal"}); got != 47 {
			t.Errorf("at %d: %d", now, got)
		}
	}
}

// The step for more of a made thing makes it, and does not take it out of the chest.
func TestMakesNewOnesAndTakesNoneOut(t *testing.T) {
	l := newLife(t, withItems(hasEverything, itemCounts{"iron_ingot": 60, "coal": 64, "raw_iron": 60}))
	l.livesAt(10)
	l.hasInChest(itemCounts{"torch": 99, "iron_pickaxe": 1, "oak_log": 999, "cobblestone": 999, "coal": 999, "raw_iron": 999, "iron_ingot": 999,
		"cooked_beef": 999})
	for range 40 {
		step := mustNext(l.nextGoals())
		if what, isOut := strings.CutPrefix(step.Key, "take out "); isOut { // what it makes them of
			if what == "torch" || ofIron[what] > 0 {
				t.Fatal(step, l.done)
			}
			l.has[what] += step.Count
			continue
		}
		if l.do(step); l.has["torch"] > 16 {
			return
		}
	}
	t.Errorf("no torches: %q", l.done)
}

// On a server it put seven furnaces into its house, and at night it did not get at what was in them.
func TestSmeltsItsStocksInOneFurnace(t *testing.T) {
	for _, item := range []string{"raw_iron", "beef"} {
		for wait, want := range map[int]bool{0: true, 900: false} {
			l := newLife(t, withItems(hasEverything, itemCounts{item: 32, "cobblestone": 64}))
			smelts := func() bool {
				return slices.ContainsFunc(allMoreStock(l.look()), func(way plan.Way) bool {
					return slices.ContainsFunc(way, func(p plan.Part) bool { s, ok := p.(plan.Step); return ok && strings.HasPrefix(s.Key, "smelt") })
				})
			}
			if wait > 0 {
				l.smelts(8, 50, wait)
			}
			if got := smelts(); got != want {
				t.Errorf("%s, %d ticks left of another one: %v", item, wait, got)
			}
		}
	}
}
