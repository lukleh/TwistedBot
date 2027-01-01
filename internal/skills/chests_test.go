package skills

import (
	"maps"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// hasChest at the cell. It has looked into it, and there are so many free slots.
func (y *lot) hasChest(cell geom.Cell, free int, content map[string]int) *landmark {
	testworld.Put(y.Grid, cell, "chest[facing=north,type=single]")
	c := placesOf(y.Bot).hasPlaced(y.Bot, cell)
	c.store = &store{content: content, isKnown: true, slots: singleChest, free: free, looked: y.GameTime}
	return c
}

func (y *lot) knows(t *landmark) { placesOf(y.Bot).drop(t); placesOf(y.Bot).add(t) }

func TestFindsTheNearestChest(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, nil)
	far, near := origin.Offset(20, 0, 0), origin.Offset(8, 0, 0)
	y.hasChest(far, 5, map[string]int{"beef": 9, "torch": 3})
	y.hasChest(near, 0, map[string]int{"beef": 2})
	y.hasChest(origin.Offset(3, 0, 0), 5, map[string]int{"beef": 50}).isOwn = false
	for _, at := range []knownPlace{{"the_nether", origin.Offset(4, 0, 0)}, {"overworld", origin.Offset(9999, 0, 0)}} { // too far to use
		placesOf(y.Bot).add(&landmark{kind: aChest, knownPlace: at, isOwn: true, store: &store{content: map[string]int{"beef": 50}}})
	}
	for _, c := range []struct {
		item  string
		count int
		cell  geom.Cell
		ok    bool
	}{{"beef", 2, near, true}, {"beef", 3, far, true}, {"torch", 1, far, true}, {"beef", 10, geom.Cell{}, false},
		{"torch", 0, far, true}, {"egg", 0, geom.Cell{}, false}} {
		if cell, ticks, ok := chestWith(y.Bot, c.item, c.count); cell != c.cell || ok != c.ok || ok != (ticks > 0) {
			t.Error(c, cell, ticks, ok)
		}
	}
	if cell, _, ok := chestWithRoom(y.Bot); cell != far || !ok {
		t.Error("the near one is full", cell, ok)
	}
	if all := inChests(y.Bot); !maps.Equal(all, map[string]int{"beef": 11, "torch": 3}) {
		t.Error(all)
	}
}

// What is near through the rock can be a long way, and the bot knows the way to the other one.
func TestTheWayToAChestIsThatWhichItKnows(t *testing.T) {
	y := onLot(t, testworld.Flat(), cellAt(0, 1, 0), nil)
	c := y.hasChest(cellAt(24, 1, 0), 1, map[string]int{})
	straight := ticksToThing(y.Bot, c)
	placesOf(y.Bot).trailsOf(y.Bot).walked(1, [2]int{0, 0}, [2]int{24, 0})
	if known := ticksToThing(y.Bot, c); known >= straight || known < 24*ticksForBlock-20 {
		t.Error(straight, known)
	}
}

// It set off over 1396 blocks to a chest that was near in a straight line, and the one at home was 411 blocks away.
func TestDoesNotTakeADetourForAShortWay(t *testing.T) {
	y := onLot(t, testworld.Flat(), cellAt(0, 1, 0), nil)
	near, far := cellAt(200, 1, 0), cellAt(-400, 1, 0)
	hasFarChest := func(cell geom.Cell) { // where the server does not show it
		y.knows(&landmark{kind: aChest, knownPlace: knownPlace{"overworld", cell}, isOwn: true,
			store: &store{content: map[string]int{"egg": 1}}})
	}
	hasFarChest(near)
	trails := placesOf(y.Bot).trailsOf(y.Bot)
	if cell, _, _ := chestWithRoom(y.Bot); cell != near || y.Grid.IsLoaded(near.X, near.Z) {
		t.Fatal("it has to be out of sight", cell)
	}
	trails.walked(1, [2]int{0, 0}, [2]int{0, 500}, [2]int{200, 500}, [2]int{200, 0})
	trails.leave()
	trails.walked(1, [2]int{0, 0}, [2]int{-400, 0})
	hasFarChest(far)
	if cell, ticks, _ := chestWithRoom(y.Bot); cell != far || ticks < 395*ticksForBlock || ticks > 405*ticksForBlock {
		t.Error("the longer way is the shorter one:", cell, ticks)
	}
	if _, ticks, _ := chestWith(y.Bot, "egg", 1); ticks > 405*ticksForBlock {
		t.Error(ticks)
	}

	// When it sees the place it goes there straight.
	y = onLot(t, testworld.New(5, "stone"), cellAt(0, 1, 0), nil)
	c := y.hasChest(cellAt(60, 1, 0), 5, nil)
	placesOf(y.Bot).trailsOf(y.Bot).walked(1, [2]int{0, 0}, [2]int{0, 200}, [2]int{60, 200}, [2]int{60, 0})
	if ticks := ticksToThing(y.Bot, c); ticks > 61*ticksWayHome {
		t.Error("a detour to what it sees:", ticks)
	}
}

func TestSeesWhatHasBecomeOfItsChest(t *testing.T) {
	at, east := origin.Offset(5, 0, 0), origin.Offset(6, 0, 0)
	put := func(y *lot, cell geom.Cell, kind string) {
		testworld.Put(y.Grid, cell, "chest[facing=north,type="+kind+"]")
	}

	y := onLot(t, testworld.Flat(), origin, nil)
	y.hasChest(at, 3, map[string]int{"dirt": 5})
	y.hasChest(east, 3, map[string]int{"dirt": 2, "egg": 1})
	if chests := thingsOf(y.Bot, aChest); len(chests) != 2 {
		t.Fatal("two chests side by side stay two", len(chests))
	}
	put(y, at, "left")
	put(y, east, "right")
	chests := thingsOf(y.Bot, aChest)
	if len(chests) != 1 || len(chests[0].cells()) != 2 || chests[0].store.isKnown ||
		!maps.Equal(chests[0].store.content, map[string]int{"dirt": 7, "egg": 1}) {
		t.Fatalf("a double chest is one thing: %+v", chests)
	}
	c := chests[0]
	c.store.isKnown = true
	thingsOf(y.Bot, aChest)
	y.wants("nothing has changed", c.store.isKnown, true)

	left := *c.store.half
	testworld.Put(y.Grid, c.Cell, "air") // the half by which it knows it
	put(y, left, "single")
	if chests := thingsOf(y.Bot, aChest); len(chests) != 1 || chests[0].Cell != left || len(chests[0].cells()) != 1 ||
		chests[0].store.isKnown || !chests[0].isOwn {
		t.Fatalf("one half is left: %+v", chests)
	}
	testworld.Put(y.Grid, left, "air")
	if things := thingsOf(y.Bot, aChest); len(things) != 0 || len(placesOf(y.Bot).things) != 0 {
		t.Fatalf("it is gone: %+v", things)
	}
}

func TestHalvesOfADoubleChest(t *testing.T) {
	for facing, way := range map[string]geom.Cell{"north": {X: 1}, "south": {X: -1}, "east": {Z: 1}, "west": {Z: -1}} {
		for kind, cell := range map[string]geom.Cell{"left": origin.Add(way), "right": origin.Sub(way)} {
			y := onLot(t, testworld.Flat(), origin.Offset(4, 0, 4), nil)
			testworld.Put(y.Grid, origin, "chest[facing="+facing+",type="+kind+"]")
			if half, ok := otherHalfOf(origin, y.Grid.At(origin)); !ok || half != cell {
				t.Error(facing, kind, half, ok)
			}
		}
	}
}

// With a full chest it went home every few minutes, and nothing was put away.
func TestDoesNotGoToAFullChest(t *testing.T) {
	full := map[string]int{"cobblestone": 256, "raw_copper": 51}
	seven := map[string]int{"raw_copper": 7, "gunpowder": 7, "bone": 7, "ink_sac": 7, "slime_ball": 7, "leather": 7, "egg": 7}
	for _, c := range []struct {
		what   string
		there  map[string]int
		free   int
		days   int
		items  map[string]int
		isGood bool
	}{
		{"nothing fits, so it makes another one", full, 0, 0, seven, true},
		{"two of seven fit", full, 2, 0, seven, false},
		{"all fit", full, 7, 0, seven, true},
		{"there is rubble to throw out for them", map[string]int{"cobblestone": 256, "andesite": 64 * 8}, 0, 0, seven, true},
		{"what it throws away needs no room", full, 0, 0, map[string]int{"andesite": 64 * 6}, true},
		{"the next day somebody may have made room", full, 0, 1, seven, true},
	} {
		y := onLot(t, testworld.Flat(), origin, c.items)
		y.hasChest(origin.Offset(5, 0, 0), c.free, c.there)
		y.GameTime += c.days * dayTicks
		if got := len(surplus(y.Bot)) > 0; got != c.isGood {
			t.Error(c.what, got)
		}
	}
}

// It went to a chest in a closed cave for one kind of stone, and then again for the next one.
func TestLeavesOutAChestToWhichThereIsNoWay(t *testing.T) {
	for _, distance := range []int{6, 20} {
		y := onLot(t, testworld.Flat(), origin, nil)
		at := origin.Offset(distance, 0, 0)
		y.hasChest(at, 5, map[string]int{"cobblestone": 64, "diorite": 9})
		for _, way := range normals {
			if y.Grid.At(at.Add(way)).Name == "air" {
				testworld.Put(y.Grid, at.Add(way), "bricks")
			}
		}
		other := origin.Offset(-8, 0, 0)
		y.hasChest(other, 0, map[string]int{"cobblestone": 3})
		y.wantsEnd(bot.Order{Skill: "take", Title: "take", Run: func(j *bot.Job) { takeOut(j, "diorite", 9) }}, routine.NoPath, "")

		known := placesOf(y.Bot)
		text, err := known.toJSON() // a restart changes nothing
		if err == nil {
			err = known.fromJSON(text)
		}
		if err != nil {
			t.Fatal(err)
		}
		if all := inChests(y.Bot); !maps.Equal(all, map[string]int{"cobblestone": 3}) {
			t.Error(distance, "what it counts on", all)
		}
		if _, _, ok := chestWithRoom(y.Bot); ok {
			t.Error(distance, "it would put things away there")
		}
		y.wants("it still knows both", len(known.all()), 2)

		y.GameTime += dayTicks
		y.wants("the next day", inChests(y.Bot)["diorite"], 9)
		known.things[knownPlace{"overworld", at}].leaveOut(y.Bot)
		y.wants("left out again", inChests(y.Bot)["diorite"], 0)
		testworld.Put(y.Grid, at.Offset(-1, 0, 0), "air")
		y.Body.Position = middle(at.Offset(-2, 0, 0))
		y.wants("it stands before it", inChests(y.Bot)["diorite"], 9)
	}
}

// Otherwise it would make another one in its home.
func TestDoesNotLeaveOutTheChestOfItsHome(t *testing.T) {
	y, mine := withChest(t, map[string]int{"diorite": 9}, 5, nil)
	y.wantsEnd(trip(mine.at(0, -8)), "", "")
	here := feetOf(y.Bot)
	for _, side := range sidesOfCell {
		for up := range 2 {
			testworld.Put(y.Grid, here.Add(side).Offset(0, up, 0), "bricks")
		}
	}
	testworld.Put(y.Grid, here.Offset(0, 2, 0), "bricks")
	y.wantsEnd(bot.Order{Skill: "take", Title: "take", Run: func(j *bot.Job) { takeOut(j, "diorite", 9) }}, routine.NoPath, "")
	if _, ok := chestAtHome(y.Bot); !ok {
		t.Error("it has left out the chest of its home")
	}
}

func TestLooksIntoItsChest(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, nil)
	c := y.hasChest(origin.Offset(2, 0, 0), 0, map[string]int{"gone": 64})
	slots := make([]protocol.Stack, singleChest+bot.OffhandSlot-bot.MainSlot)
	slots[3] = protocol.Stack{Item: protocol.ItemNamed("beef"), Count: 9}
	slots[4] = protocol.Stack{Item: protocol.ItemNamed("beef"), Count: 1}
	slots[singleChest] = protocol.Stack{Item: protocol.ItemNamed("torch"), Count: 1} // that is the bot's
	y.inChest = slots
	y.wantsEnd(bot.Order{Skill: "look", Title: "look", Run: func(j *bot.Job) { openChest(j, c, func(*window) {}) }}, "", "")
	if !maps.Equal(c.store.content, map[string]int{"beef": 10}) || c.store.slots != singleChest ||
		c.store.free != singleChest-2 || !c.store.isKnown {
		t.Errorf("%+v", c.store)
	}
}
