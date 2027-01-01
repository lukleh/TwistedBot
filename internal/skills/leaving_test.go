package skills

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// What the bot has placed stays there, and it uses it again.

// bench is a lot with the windows of tables and furnaces.
type bench struct {
	*lot
	crafts   *craftServer
	furnaces map[geom.Cell]*fire
	open     geom.Cell // the furnace with the window, when there is one
}

// fire is what AbstractFurnaceBlockEntity does. Started is the time when what is in it began to burn.
type fire struct {
	slots   [3]protocol.Stack
	started int
}

const furnaceWindow = 77

func atBench(t *testing.T, world *grid.Grid, has map[string]int) *bench {
	s := &bench{lot: onLot(t, world, cellAt(0, 1, 0), has), furnaces: map[geom.Cell]*fire{}}
	s.Tags = tagsOfGround()
	s.crafts = &craftServer{game: s.game, size: 2, places: make([]protocol.Stack, 10), onGround: map[string]int{},
		shared: s.Inventory.Slots[bot.MainSlot:bot.OffhandSlot]}
	s.Game = protocol.NewGame(s.hear, func(event protocol.Event, err error) { t.Errorf("%T: %v", event, err) })
	s.pass(1000)
	s.EachTick(func() {
		if s.Ticks%20 == 0 {
			s.pass(20)
		}
	})
	return s
}

func (s *bench) pass(ticks int) { s.Apply(protocol.SetTime{GameTime: int64(s.GameTime + ticks)}) }

func (s *bench) hear(name string, body []byte) {
	defer func() { // at once, as what the lot says
		queue := s.crafts.queue
		s.crafts.queue = nil
		for _, events := range queue {
			s.Apply(events...)
		}
	}()
	r := wire.NewReader(body)
	switch name {
	case "use_item_on":
		r.VarInt()
		cell := r.Position()
		switch s.Grid.At(cell).Name {
		case aTable:
			s.crafts.table = cell
			s.crafts.hear(name, body)
			return
		case aFurnace:
			s.Acknowledged++
			s.open = cell
			s.crafts.send(protocol.OpenScreen{Window: furnaceWindow, Menu: "furnace"})
			s.sendFurnace()
			return
		}
	case "container_close", "container_click":
		number := r.VarInt()
		if number == playerWindow && name == "container_click" {
			r.VarInt()
			r.I16()
			if r.I8(); slices.Contains([]int{bot.Swap, bot.Throw}, r.VarInt()) { // to hold or to drop something
				s.hears(name, body)
				return
			}
		}
		if number != furnaceWindow {
			s.crafts.hear(name, body)
		} else if name == "container_click" {
			r.VarInt()
			s.click(int(r.I16()), int(r.I8()), r.VarInt())
			s.sendFurnace()
		} else {
			s.crafts.sendContent()
		}
		return
	}
	s.hears(name, body)
}

func (s *bench) fire() *fire {
	f := s.furnaces[s.open]
	if f == nil {
		f = &fire{}
		s.furnaces[s.open] = f
	}
	for f.slots[inputSlot].Count > 0 && f.slots[fuelSlot].Count > 0 && s.GameTime-f.started >= smeltingTicks { // the coal stays until the end
		f.started += smeltingTicks
		f.slots[inputSlot].Count--
		f.slots[resultSlot] = things("iron_ingot", f.slots[resultSlot].Count+1)
		if f.slots[inputSlot].Count == 0 {
			f.slots = [3]protocol.Stack{resultSlot: f.slots[resultSlot]}
		}
	}
	return f
}

func (s *bench) sendFurnace() {
	slots := append(slices.Clone(s.fire().slots[:]), s.crafts.shared...)
	s.crafts.send(protocol.ContainerSetContent{Window: furnaceWindow, Slots: slots, Carried: s.crafts.cursor})
}

func (s *bench) click(slot, button, mode int) {
	f, cursor := s.fire(), &s.crafts.cursor
	if mode == bot.QuickMove {
		s.crafts.putBack(f.slots[slot])
		f.slots[slot] = protocol.Stack{}
		return
	}
	at := &s.Inventory.Slots[bot.MainSlot]
	if slot < 3 {
		at = &f.slots[slot]
	} else {
		at = &s.crafts.shared[slot-3]
	}
	switch {
	case cursor.IsEmpty():
		*cursor, *at = *at, protocol.Stack{}
	case at.IsEmpty() || at.Item == cursor.Item:
		n := min(choiceOf(button == 1, 1, cursor.Count), cursor.MaxStack()-at.Count)
		*at = protocol.Stack{Item: cursor.Item, Count: at.Count + n}
		if cursor.Count -= n; cursor.Count == 0 {
			*cursor = protocol.Stack{}
		}
	}
	f.started = s.GameTime
}

func choiceOf(is bool, a, b int) int {
	if is {
		return a
	}
	return b
}

func (s *bench) does(order bot.Order) {
	s.t.Helper()
	if end := s.ends(order, 3000); end.Reason != "" {
		s.t.Fatalf("%s: %q %s, it has %v", order.Title, end.Reason, end.Detail, s.Inventory.Counts())
	}
}

func (s *bench) inFire() (pieces int) {
	for _, f := range s.furnaces {
		pieces += f.slots[inputSlot].Count
	}
	return pieces
}

// waits beside its furnaces.
func (s *bench) waits(ticks int) {
	for range ticks {
		s.Tick()
	}
}

// At 16:47 on the server of the user it placed its table twice within 5 seconds and took it away twice, made one furnace,
// put 3 of its 40 pieces of iron into it, and walked back 70 blocks for 3 ingots and the furnace.
func TestLeavesItsWorkshopAndFillsIt(t *testing.T) {
	s := atBench(t, testworld.New(2, "stone"), map[string]int{"raw_iron": 40, "coal": 12, "cobblestone": 64, "oak_log": 3, "stick": 4,
		aTable: 1, "stone_axe": 1})
	s.does(craftAtTable("stone_pickaxe", 1))
	s.does(craftAtTable(aFurnace, 1))
	s.does(smeltAtFurnace("iron_ingot", 3))
	if s.placed(aTable) != 1 || len(s.broken) > 0 {
		t.Errorf("%d tables, it has broken %v", s.placed(aTable), s.broken)
	}
	furnaces := s.placed(aFurnace)
	if s.inFire() != 40 || furnaces < 2 || furnaces > 5 || len(underWayOf(s.Bot).all) != furnaces || s.held("raw_iron") != 0 {
		t.Errorf("%d pieces in %d furnaces, %v", s.inFire(), furnaces, underWayOf(s.Bot).all)
	}
	s.waits(700) // enough for three in each
	first := underWayOf(s.Bot).all[0]
	s.does(bot.Order{Skill: "fetch", Title: "fetch", Run: func(j *bot.Job) { first.get(j, 3) }})
	if s.held("iron_ingot") < 3 || len(underWayOf(s.Bot).all) != furnaces {
		t.Errorf("three are ready for the pickaxe: %d, %v", s.held("iron_ingot"), underWayOf(s.Bot).all)
	}
	s.waits(3000)
	for _, a := range arrivals(s.Bot) {
		s.does(a.fetch(0))
	}
	if s.held("iron_ingot") != 40 || s.placed(aFurnace) != furnaces || len(underWayOf(s.Bot).all) > 0 || len(s.broken) > 0 {
		t.Errorf("%d ingots, %d furnaces, broken %v", s.held("iron_ingot"), s.placed(aFurnace), s.broken)
	}
	if stands := standingHere(s.Bot); !stands[aTable] || !stands[aFurnace] {
		t.Error("it does not know them any more", stands)
	}
}

// Without stone to spare it puts all that one furnace should take into the one that it has.
func TestMakesNoMoreFurnacesOfItsLastStone(t *testing.T) {
	s := atBench(t, testworld.New(2, "stone"), map[string]int{"raw_iron": 40, "coal": 12, "cobblestone": 20, aTable: 1, aFurnace: 1, "stone_pickaxe": 1})
	s.does(smeltAtFurnace("iron_ingot", 3))
	if s.placed(aFurnace) != 1 || s.inFire() != mostInOne || s.held("cobblestone") != 20 {
		t.Errorf("%d in %d furnaces, %v", s.inFire(), s.placed(aFurnace), s.Inventory.Counts())
	}
}

// Wood and food it also needs as they are.
func TestSmeltsOnlyWhatItWantsOfWoodAndFood(t *testing.T) {
	s := atBench(t, testworld.New(2, "stone"), map[string]int{"oak_log": 30, "coal": 1, aFurnace: 1, "stone_pickaxe": 1, "beef": 20})
	for item, from := range map[string][]string{"charcoal": smelted()["charcoal"], "cooked_beef": smelted()["cooked_beef"]} {
		if got := allToSmelt(s.Inventory, from, 4); got != 4 {
			t.Error(item, got)
		}
	}
}

// looksInVain for the material since the bot has wanted it.
func looksInVain(b *bot.Bot, what string) { livingOf(b).misses(b, "get more "+what, b.Body.Position) }

// In a desert the wood for another table costs a long search, and in a forest nothing.
func TestTakesItsTableAlongWhereThereIsNoWood(t *testing.T) {
	for _, hasWood := range []bool{true, false} {
		s := atBench(t, testworld.New(2, "sand"), map[string]int{"cobblestone": 64, aTable: 1, "oak_log": 3, "stone_pickaxe": 1})
		if !hasWood {
			looksInVain(s.Bot, "logs")
		}
		s.does(craftAtTable(aFurnace, 1))
		if stays := s.placed(aTable) == 1; stays != hasWood || s.held(aTable) != choiceOf(stays, 0, 1) {
			t.Errorf("wood %v: stays %v, %v", hasWood, stays, s.Inventory.Counts())
		}
	}
}

func TestWhatAThingIsWorth(t *testing.T) {
	for _, c := range []struct {
		item    string
		has     map[string]int
		isScant bool
		takes   bool
	}{
		{aFurnace, nil, false, true}, {aFurnace, map[string]int{"cobblestone": 9}, false, true},
		{aFurnace, map[string]int{"cobblestone": 64}, false, false}, {aFurnace, map[string]int{"cobbled_deepslate": 64}, false, false},
		{aTable, nil, false, true}, {aTable, map[string]int{"birch_log": 2}, false, false},
		{aTable, map[string]int{"oak_planks": 12}, false, false}, {aTable, map[string]int{"oak_planks": 12}, true, true},
	} {
		s := onLot(t, testworld.New(2, "stone"), cellAt(0, 1, 0), c.has)
		if c.isScant {
			looksInVain(s.Bot, materials[c.item].get)
		}
		if takes := worthOf(s.Bot, c.item) > ticksToTake; takes != c.takes {
			t.Errorf("%+v: %v", c, worthOf(s.Bot, c.item))
		}
	}
}

// Alone it takes its table along only when it goes away, so that it does not place it again for the next thing.
func TestTakesItsTableOnlyWhenItGoesAway(t *testing.T) {
	for _, next := range []string{"throw away earth and stone", "craft at my table furnace", "go far"} {
		s := atBench(t, testworld.New(2, "sand"), map[string]int{"oak_log": 3, "stone_axe": 1})
		cell := cellAt(3, 1, 0)
		s.standsAt(cell, aTable)
		Living(s.Bot)
		looksInVain(s.Bot, "logs")
		livingOf(s.Bot).planner = plan.New[facts](func(string, int, bool) bot.Order { return bot.Order{} })
		wasThere, done := false, false
		livingOf(s.Bot).planner.Goal("next", func(facts) []plan.Way {
			if done {
				return isReached
			}
			return []plan.Way{{simpleStep(next, 10, func(*bot.Job) { wasThere, done = s.Grid.At(cell).Name == aTable, true })}}
		})
		s.Obey("live")
		for range 300 {
			s.tick()
		}
		if isAway := next == "go far"; !done || wasThere == isAway || isAway && s.held(aTable) != 1 {
			t.Errorf("%s: done %v, the table was there %v, %v", next, done, wasThere, s.Inventory.Counts())
		}
	}
}

// One of a player it does not use, nor one that is farther than a new one is worth.
func TestUsesOnlyItsOwnTableThatIsNear(t *testing.T) {
	for _, c := range []struct {
		what   string
		x      int
		isOwn  bool
		places bool
	}{{"its own, near", 4, true, false}, {"its own, far", 25, true, true}, {"of a player", 4, false, true}} {
		s := atBench(t, testworld.New(3, "stone"), map[string]int{"cobblestone": 64, aTable: 1, "oak_log": 9})
		cell := cellAt(c.x, 1, 0)
		testworld.Put(s.Grid, cell, aTable)
		if placesOf(s.Bot).notice(s.Bot, cell); c.isOwn {
			placesOf(s.Bot).hasPlaced(s.Bot, cell)
		}
		s.does(craftAtTable(aFurnace, 1))
		if isNew := s.held(aTable) == 0; isNew != c.places || s.held(aFurnace) != 1 || len(s.broken) > 0 {
			t.Errorf("%s: a new one %v, %v, broken %v", c.what, isNew, s.Inventory.Counts(), s.broken)
		}
	}
}

// Before it goes on it takes what is ready, also what it has forgotten or what has come back with an older memory.
func TestTakesWhatIsInTheFurnaceBeforeItUsesIt(t *testing.T) {
	for _, isKnown := range []bool{true, false} {
		s := atBench(t, testworld.New(2, "stone"), map[string]int{"raw_iron": 3, "coal": 3, "cobblestone": 20, "stone_pickaxe": 1})
		cell := cellAt(3, 1, 0)
		s.standsAt(cell, aFurnace)
		s.furnaces[cell] = &fire{slots: [3]protocol.Stack{resultSlot: things("iron_ingot", 5)}}
		if isKnown {
			underWayOf(s.Bot).add(s.Bot, inFurnace("iron_ingot", 5, cell, s.GameTime))
		}
		s.does(smeltAtFurnace("iron_ingot", 3))
		if s.held("iron_ingot") != 5 || s.inFire() != 3 || s.placed(aFurnace) != 1 || len(underWayOf(s.Bot).all) != 1 {
			t.Errorf("known %v: %v, %d in the furnace, %v", isKnown, s.Inventory.Counts(), s.inFire(), underWayOf(s.Bot).all)
		}
	}
}

// standsAt is one that it has placed there for its work.
func (y *lot) standsAt(cell geom.Cell, kind string) *landmark {
	testworld.Put(y.Grid, cell, kind)
	t := placesOf(y.Bot).hasPlaced(y.Bot, cell)
	t.forWork = true
	return t
}

// goesFar is the only thing that there is to do for it alone. It returns whether it has gone.
func (s *bench) goesFar(next string) bool {
	Living(s.Bot)
	livingOf(s.Bot).planner = plan.New[facts](func(string, int, bool) bot.Order { return bot.Order{} })
	done := false
	livingOf(s.Bot).planner.Goal("next", func(facts) []plan.Way {
		if done {
			return isReached
		}
		return []plan.Way{{simpleStep(next, 10, func(*bot.Job) { done = true })}}
	})
	s.Obey("live")
	for range 400 {
		s.tick()
	}
	return done
}

// It once broke a furnace with five ingots in it, as they were ready and nobody had got them. What burns in it is of no
// less worth, and it may have forgotten what there is.
func TestTakesNoFurnaceWithSomethingInIt(t *testing.T) {
	full := [3]protocol.Stack{resultSlot: things("iron_ingot", 5)}
	burning := [3]protocol.Stack{things("raw_iron", 30), things("coal", 4), things("iron_ingot", 5)}
	for name, c := range map[string]struct {
		slots   [3]protocol.Stack
		isKnown bool
		isAlone bool
	}{"ready": {full, true, true}, "forgotten": {full, false, true}, "after an order": {full, true, false}, "forgotten, and it burns": {burning, false, true}} {
		s := atBench(t, testworld.New(2, "stone"), map[string]int{"stone_pickaxe": 1, "iron_ingot": 3, "stick": 2, "oak_log": 5})
		cell := cellAt(3, 1, 0)
		s.standsAt(cell, aFurnace)
		s.furnaces[cell] = &fire{slots: c.slots, started: s.GameTime}
		if c.isKnown {
			underWayOf(s.Bot).add(s.Bot, inFurnace("iron_ingot", 5, cell, s.GameTime))
		}
		if c.isAlone {
			if !s.goesFar("go far") {
				t.Error(name, "it does not go")
			}
		} else {
			s.standsAt(cellAt(0, 1, 3), aTable)
			s.does(craftAtTable("iron_pickaxe", 1))
		}
		got, isThere := s.held("iron_ingot")-choiceOf(c.isAlone, 3, 0), s.Grid.At(cell).Name == aFurnace
		if burns := c.slots[inputSlot].Count > 0; got != 5 || isThere != burns || s.held(aFurnace) != choiceOf(burns, 0, 1) || len(underWayOf(s.Bot).all) > 0 {
			t.Errorf("%s: %d ingots, it stands %v, %v, %v", name, got, isThere, s.Inventory.Counts(), underWayOf(s.Bot).all)
		}
	}
}

// What the commander wants to stand there is not the bot's to take, however dear a table is.
func TestLeavesTheTableThatItWasToldToPlace(t *testing.T) {
	s := atBench(t, testworld.New(2, "stone"), map[string]int{aTable: 1, "stick": 4, "cobblestone": 3})
	s.does(PlaceNear(aTable))
	s.does(craftAtTable("stone_pickaxe", 1))
	if s.placed(aTable) != 1 || len(s.broken) > 0 || s.held("stone_pickaxe") != 1 {
		t.Errorf("%d tables, %v, broken %v", s.placed(aTable), s.Inventory.Counts(), s.broken)
	}
}

// A creeper has made a hole in its house. Its table and furnace are still those of the house, which it mends next.
func TestLeavesTheFurnitureOfItsBrokenHouse(t *testing.T) {
	y, h, _ := furnished(t, func(h home, cell geom.Cell) bool { return cell == h.at(2, 1) })
	for slot := range y.Inventory.Slots {
		y.Inventory.Slots[slot] = protocol.Stack{}
	}
	y.Inventory.Slots[bot.MainSlot] = things("stone_pickaxe", 1)
	if _, ok := homeOf(y.Bot); ok {
		t.Fatal("it is whole")
	}
	y.wantsEnd(bot.Order{Skill: "go", Title: "go", Run: func(j *bot.Job) { goHome(j, *placesOf(y.Bot).home) }}, "", "")
	if stands := standingHere(y.Bot); !stands[aTable] || !stands[aFurnace] {
		t.Error("it makes others beside them", stands)
	}
	y.ends(bot.Order{Skill: "go", Title: "go", Run: takeWhatItPlaced}, 600)
	for _, cell := range []geom.Cell{h.table(), h.furnace()} { // it has used them
		y.ends(bot.Order{Skill: "leave", Title: "leave", Run: func(j *bot.Job) { leaveOrTake(j, cell) }}, 600)
	}
	if table, furnace := y.Grid.At(h.table()).Name, y.Grid.At(h.furnace()).Name; table != aTable || furnace != aFurnace || len(y.broken) > 0 {
		t.Error(table, furnace, y.broken)
	}
}

// Something of somebody burns there, or the bot does not know any more what. It makes its iron in another one at once.
func TestUsesAnotherFurnaceWhenItsOwnBurns(t *testing.T) {
	s := atBench(t, testworld.New(2, "stone"), map[string]int{aFurnace: 1, "cobblestone": 64, "raw_iron": 3, "coal": 3, "stone_pickaxe": 1})
	cell := cellAt(3, 1, 0)
	s.standsAt(cell, aFurnace)
	s.furnaces[cell] = &fire{slots: [3]protocol.Stack{things("raw_iron", 60), things("coal", 8)}, started: s.GameTime}
	s.does(smeltAtFurnace("iron_ingot", 3))
	if s.placed(aFurnace) != 2 || s.held("raw_iron") != 0 || standingHere(s.Bot)[aFurnace] || s.furnaces[cell].slots[inputSlot].Count < 58 {
		t.Errorf("%d furnaces, %v, %v", s.placed(aFurnace), s.Inventory.Counts(), standingHere(s.Bot))
	}
}

// ---- where

// In a tunnel one block wide it once stood in the bot's way only for a moment. Now it stays, so it goes into the wall.
func TestPlacesNothingInItsWay(t *testing.T) {
	world := shaft("stone")
	fill(world, -6, 1, 0, 6, 2, 0, "air")
	y := inTheHole(t, world, "stone_pickaxe")
	cell := y.hasPlaced("tunnel", "stone")
	if cell.Z == 0 {
		t.Error("it stands in the tunnel at", cell)
	}
	for _, x := range []int{-6, 6} {
		if end := y.ends(trip(cellAt(x, 1, 0)), 600); end.Reason != "" {
			t.Error(x, end)
		}
	}
}

// With walls that it cannot dig there is only the way itself. There it does not leave it.
func TestLeavesNothingInItsWay(t *testing.T) {
	world := shaft("bedrock")
	fill(world, -6, 1, 0, 6, 2, 0, "air")
	s := atBench(t, world, map[string]int{"cobblestone": 64, "oak_log": 9, aTable: 1})
	s.does(craftAtTable(aFurnace, 1))
	if s.placed(aTable) != 0 || s.held(aTable) != 1 {
		t.Error(s.Inventory.Counts(), s.broken)
	}
}

func TestLeavesNothingInItsClosedHut(t *testing.T) {
	s := atBench(t, testworld.New(2, "stone"), map[string]int{"cobblestone": 64, "oak_log": 9, "stone_pickaxe": 1})
	cell := cellAt(2, 1, 0)
	s.standsAt(cell, aTable)
	hut := newBuilding(s.Bot, roomPlan(cellAt(0, 1, 0), geom.Cell{X: 1}))
	for _, part := range hut.plan.parts {
		if !part.isInner {
			testworld.Put(s.Grid, part.cell, "oak_planks")
		}
	}
	housingOf(s.Bot).hut, housingOf(s.Bot).isInUse = hut, true // or it opens it, as it is day
	if !housingOf(s.Bot).isClosedIn(s.Bot) {
		t.Fatal("it is not closed")
	}
	s.ends(bot.Order{Skill: "leave", Title: "leave", Run: func(j *bot.Job) { leaveOrTake(j, cell) }}, 600)
	if s.Grid.At(cell).Name == aTable {
		t.Error("the table stays in its hut")
	}
}

// It has placed another table in the house. That does not stay there.
func TestLeavesNothingInItsHouse(t *testing.T) {
	y, mine := inNewHome(t, map[string]int{"cobblestone": 64, "stone_pickaxe": 1})
	cell := mine.otherHalf() // in nobody's way, but a chest comes there
	y.standsAt(cell, aTable)
	y.wantsEnd(bot.Order{Skill: "leave", Title: "leave", Run: func(j *bot.Job) { leaveOrTake(j, cell) }}, "", "")
	if y.Grid.At(cell).Name == aTable || y.Grid.At(mine.table()).Name != aTable {
		t.Error("in the house:", y.Grid.At(cell).Name, y.Grid.At(mine.table()).Name)
	}
}

// It may dig beside its own table, which stays there now, and not beside that of a player.
func TestDigsBesideItsOwnTable(t *testing.T) {
	for _, isOwn := range []bool{true, false} {
		s := onLot(t, testworld.New(2, "stone"), cellAt(0, 1, 0), map[string]int{"stone_pickaxe": 1})
		cell := cellAt(2, 1, 0)
		testworld.Put(s.Grid, cell, aTable)
		if s.Tags = tagsOfGround(); isOwn {
			placesOf(s.Bot).hasPlaced(s.Bot, cell)
		}
		if may := soilOf(s.Bot, &s.Grid.View, "").mayClear(cell.Offset(0, -1, 0)); may != isOwn {
			t.Errorf("own %v: %v", isOwn, may)
		}
	}
}

// ---- the plan

// A furnace with ingots 600 blocks away is no reason to go there, with iron and stone in the bag, nor does it wait for that.
func TestAFurnaceFarAwayHoldsUpNothing(t *testing.T) {
	l := newLife(t, withItems(forIron, itemCounts{"raw_iron": 40}))
	l.smelts(3, 3000, 0)
	l.live("iron pickaxe")
	if l.has["iron_pickaxe"] != 1 || slices.ContainsFunc(l.done, func(s string) bool { return strings.HasPrefix(s, "fetch") }) {
		t.Error(l.done)
	}
}

// A furnace as such is a reason to go back only when a new one costs more.
func TestCountsOnAFurnaceOnlyWhenItIsNear(t *testing.T) {
	for x, gives := range map[int]int{3: 2, 25: 1} {
		s := onLot(t, testworld.New(3, "stone"), cellAt(0, 1, 0), map[string]int{"cobblestone": 64})
		testworld.Put(s.Grid, cellAt(x, 1, 0), aFurnace)
		underWayOf(s.Bot).add(s.Bot, inFurnace("iron_ingot", 3, cellAt(x, 1, 0), 600))
		if got := arrivals(s.Bot)[0].gives; len(got) != gives {
			t.Error(x, got)
		}
	}
}

func TestPlansWithWhatStandsHere(t *testing.T) {
	l := newLife(t, itemCounts{"oak_planks": 20, "cobblestone": 20, "raw_iron": 3, "coal": 3, "stick": 4, "stone_pickaxe": 1})
	l.stands = map[string]bool{aTable: true, aFurnace: true}
	if got := textsOf(l.plan("iron pickaxe")); !slices.Equal(got, []string{"smelt at my furnace iron_ingot 3", "fetch iron_ingot",
		"craft at my table iron_pickaxe 1"}) {
		t.Errorf("%q", got)
	}
}

// 16 pieces are in the furnace, and a pickaxe needs three: it fetches those when they are done.
func TestWaitsOnlyForWhatItNeeds(t *testing.T) {
	l := newLife(t, forIron)
	l.smelts(16, 50, 16*smeltingTicks)
	fetched := 0
	l.underWay[0].fetch = func(count int) bot.Order { fetched = count; return bot.Order{} }
	steps := l.plan("iron pickaxe").Steps()
	if steps[0].Wait != 3*smeltingTicks || steps[0].Gives[0].Count != 16 {
		t.Errorf("%+v", steps[0])
	}
	if steps[0].Do(0); fetched != 3 {
		t.Error(fetched)
	}
}

// The nearest one is not always the one that it can use: it has just not got there, or it is night and only the other one is
// in its mine.
func TestFetchesFromAnotherFurnaceWhenItCannotUseTheNearest(t *testing.T) {
	for name, c := range map[string]struct {
		refused string
		dark    int
		want    string
	}{"both": {"", 0, "near"}, "refused": {"near", 0, "far"}, "night": {"", 9000, "far"}, "both of them": {"far", 9000, ""}} {
		l := newLife(t, forIron)
		l.smelts(8, 50, 0)
		far := l.underWay[0]
		l.underWay[0].key = "fetch near"
		far.key, far.way, far.isIn = "fetch far", 90, true
		l.underWay = append(l.underWay, far)
		if c.refused != "" {
			l.refused = map[string]bool{"fetch " + c.refused: true}
		}
		l.isInMine, l.isLate = true, c.dark > 0
		step, ok := l.ask(plan.Question{Goals: []string{"iron pickaxe"}, Together: 99, Dark: c.dark}).Next()
		if isFetch := strings.HasPrefix(step.Key, "fetch "); c.want != "" && step.Key != "fetch "+c.want || c.want == "" && ok && isFetch {
			t.Errorf("%s: %v %v", name, step, ok)
		}
	}
}

// Ten furnaces that are alike do not make the search long.
func TestManyFurnacesDoNotSlowDownThePlan(t *testing.T) {
	l := newLife(t, forIron)
	one := func(at string) arriving {
		l.smelts(8, 50, 1600)
		a := l.underWay[0]
		a.key = "fetch iron_ingot at " + at
		return a
	}
	var all []arriving
	for _, at := range strings.Split("abcdefghij", "") {
		all = append(all, one(at))
	}
	l.underWay = all
	made := newPlanner().Make(context.Background(), l.look(), plan.Question{Has: l.has, Stored: l.stored(), Together: 99, Stays: true})
	if made.Trials > 1500 || len(made.NoWay) > 0 {
		t.Error(made.Trials, made.NoWay)
	}
}

// ---- when it is started again

func TestRemembersItsWorkshop(t *testing.T) {
	s := atBench(t, testworld.New(2, "stone"), map[string]int{"cobblestone": 64, "oak_log": 9})
	table, furnace := cellAt(3, 1, 0), cellAt(3, 1, 2)
	for cell, kind := range map[geom.Cell]string{table: aTable, furnace: aFurnace} {
		s.standsAt(cell, kind)
	}
	placesOf(s.Bot).remember(s.Bot, "here", cellAt(0, 1, 0)) // a file without any place is not written
	underWayOf(s.Bot).add(s.Bot, inFurnace("iron_ingot", 5, furnace, s.GameTime+900))
	file := filepath.Join(t.TempDir(), "a.json")
	(&memoryFile{name: file}).save(placesOf(s.Bot), true)

	after := atBench(t, s.Grid, map[string]int{"cobblestone": 64, "oak_log": 9})
	(&memoryFile{name: file}).load(placesOf(after.Bot))
	if stands := standingHere(after.Bot); !stands[aTable] || stands[aFurnace] || len(underWayOf(after.Bot).all) != 1 {
		t.Error("its table stands there, and its furnace is in use", stands, underWayOf(after.Bot).all)
	}
	if !placesOf(after.Bot).at(after.Bot, table).forWork {
		t.Error("it may not take it along any more")
	}
	after.waits(1000)
	if !standingHere(after.Bot)[aFurnace] {
		t.Error("the furnace is ready")
	}
}

// The file of an older version says of a furnace that it is taken along.
func TestReadsTheFurnacesOfAnOlderVersion(t *testing.T) {
	text := `{"version":1,"trails":{},"named":{},"mines":{},"home":null,"burning":{"last":8000,"furnaces":[` +
		`{"what":"iron_ingot","count":3,"dimension":"overworld","cell":[848,70,-1213],"ready":9000,"own":true}]}}`
	p := &places{}
	if err := p.fromJSON([]byte(text)); err != nil || len(p.underWay.all) != 1 || p.underWay.all[0].cell != cellAt(848, 70, -1213) ||
		p.underWay.all[0].gives[0].Count != 3 {
		t.Error(err, p.underWay.all)
	}
}
