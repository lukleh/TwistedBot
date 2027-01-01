package skills

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

func goingForThings() bot.Order {
	return bot.Order{Skill: "fetch my things", Title: "fetch my things", Run: fetchThings}
}

// diesWith one item at the cell, and is back at the origin.
func diesWith(q *quarry, item string, cell geom.Cell) {
	known := placesOf(q.Bot)
	home := q.Body.Position
	q.Body.Position = middle(cell)
	q.Inventory.Slots[20] = protocol.Stack{Item: protocol.ItemNamed(item), Count: 1}
	for range lookEvery {
		known.look(q.Bot)
		q.Ticks++
	}
	q.Inventory.Slots[20] = protocol.Stack{} // the server does this first
	q.Apply(protocol.SetHealth{Health: 20}, protocol.SetHealth{Health: 0})
	q.IsDead = false
	q.Body.Position = home
	q.Apply(protocol.SetHealth{Health: fullHealth, Food: fullFood})
}

func TestFetchesWhatItHasLostInEachDeath(t *testing.T) {
	q := startWithMemory(t, testworld.Flat(), cellAt(0, 1, 0))
	for _, cell := range []geom.Cell{cellAt(24, 1, 0), cellAt(-24, 1, 0)} {
		diesWith(q, "diamond", cell)
		q.drop("diamond", middle(cell.Offset(-4, 0, 5)))
	}
	diesWith(q, "cobblestone", cellAt(0, 1, 30))             // is everywhere
	for i, item := range []string{"stone_sword", "mutton"} { // it does not go with empty hands after it has died again
		q.Inventory.Slots[21+i] = protocol.Stack{Item: protocol.ItemNamed(item), Count: 1}
	}
	for left := 2; left > 0; left-- {
		if got := len(placesOf(q.Bot).losses); got != left {
			t.Fatal(got, left)
		}
		q.wants(q.ends(goingForThings(), 600), "")
	}
	if got := q.Inventory.Counts()["diamond"]; got != 2 {
		t.Error(got)
	}
}

// It was 11 blocks from the other things, and went to explore first.
func TestGetsAllItsThingsBeforeItDoesSomethingElse(t *testing.T) {
	q := startWithMemory(t, testworld.Flat(), cellAt(0, 1, 0))
	for _, cell := range []geom.Cell{cellAt(20, 1, -12), cellAt(20, 1, 12)} {
		diesWith(q, "diamond", cell)
		q.drop("diamond", middle(cell))
	}
	for i, item := range []string{"stone_sword", "mutton"} {
		q.Inventory.Slots[21+i] = protocol.Stack{Item: protocol.ItemNamed(item), Count: 1}
	}
	q.Jobs.Give(Live())
	for range 400 {
		q.tick()
		got := q.Inventory.Counts()["diamond"]
		if got == 2 {
			return
		}
		if livingOf(q.Bot).step != nil {
			t.Fatalf("it begins with something else when it has %d of 2", got)
		}
	}
	t.Error("it does not get them")
}

// For a string and rotten flesh it ran back to lava, and gave up the place with its iron pickaxe.
func TestWorthlessThingsDoNotReplaceGoodOnes(t *testing.T) {
	for item, isWorth := range map[string]bool{"iron_pickaxe": true, "raw_iron": true, "iron_boots": true,
		"mutton": true, "diamond": true, "oak_log": true, "string": false, "rotten_flesh": false, "bone": false,
		"cobblestone": false, "dirt": false, "oak_planks": false} {
		q := startWithMemory(t, testworld.Flat(), cellAt(0, 1, 0))
		diesWith(q, "iron_sword", cellAt(-20, 1, 0))
		diesWith(q, item, cellAt(20, 1, 0))
		want := cellAt(-20, 1, 0)
		if isWorth {
			want = cellAt(20, 1, 0)
		}
		if next := placesOf(q.Bot).lossToFetch(q.Bot); next == nil || next.at.Cell != want {
			t.Errorf("after a death with %s it goes to %v", item, next)
		}
	}
}

// It died three times in one cave: it ran back there with empty hands each time.
func TestGoesBackWhereItDiedAgainOnlyWithAWeaponAndFood(t *testing.T) {
	first, near, far := cellAt(20, 1, 0), cellAt(12, 1, 10), cellAt(-20, 1, 0)
	for _, c := range []struct {
		name    string
		deaths  []geom.Cell // after the first one
		with    string      // in its hands at those
		carries []string
		goes    bool
	}{
		{"the first time at once", nil, "", nil, true},
		{"again with its things", []geom.Cell{near}, "diamond", nil, false},
		{"again with nothing", []geom.Cell{near}, "", nil, false},
		{"a sword and no food", []geom.Cell{near}, "diamond", []string{"stone_sword"}, false},
		{"food and no sword", []geom.Cell{near}, "diamond", []string{"mutton"}, false},
		{"food that does harm", []geom.Cell{near}, "diamond", []string{"stone_sword", "rotten_flesh"}, false},
		{"a weak sword", []geom.Cell{near}, "diamond", []string{"wooden_sword", "mutton"}, false},
		{"both", []geom.Cell{near}, "diamond", []string{"stone_sword", "mutton"}, true},
		{"somewhere else, for what it lost there", []geom.Cell{far}, "diamond", nil, true},
		{"on the way with nothing", []geom.Cell{far}, "", nil, false},
		{"on the way with only a bone", []geom.Cell{far}, "bone", nil, false},
		{"on the way with nothing, now with both", []geom.Cell{far}, "", []string{"stone_sword", "mutton"}, true},
	} {
		q := startWithMemory(t, testworld.Flat(), cellAt(0, 1, 0))
		diesWith(q, "diamond", first)
		for _, cell := range c.deaths {
			if c.with != "" {
				diesWith(q, c.with, cell)
				continue
			}
			home := q.Body.Position
			q.Body.Position = middle(cell)
			q.Apply(protocol.SetHealth{Health: 20}, protocol.SetHealth{Health: 0})
			q.IsDead, q.Body.Position = false, home
			q.Apply(protocol.SetHealth{Health: fullHealth, Food: fullFood})
		}
		for i, item := range c.carries {
			q.Inventory.Slots[20+i] = protocol.Stack{Item: protocol.ItemNamed(item), Count: 1}
		}
		known := placesOf(q.Bot)
		text, err := known.toJSON() // a restart changes nothing
		if err == nil {
			err = known.fromJSON(text)
		}
		if err != nil {
			t.Fatal(err)
		}
		lost := known.losses[len(known.losses)-1]
		q.ends(goingForThings(), 600)
		if goes := lost.tries == 1; goes != c.goes {
			t.Errorf("%s: goes %v", c.name, goes)
		}
		if !c.goes && len(known.losses) == 0 {
			t.Errorf("%s: it has forgotten them", c.name)
		}
	}
}

// It went for them with 4 health and nothing to eat, past the zombie that had hit it seven times.
func TestGetsFoodBeforeItsThingsWhenItCannotHeal(t *testing.T) {
	for _, c := range []struct {
		name    string
		x       int // of its things, it is at 0
		health  float64
		food    int
		carries string
		goes    bool
	}{
		{"hurt and hungry", 20, 4, 13, "", false},
		{"hurt, with food that does harm", 20, 4, 13, "spider_eye", false},
		{"hurt, and they lie beside it", 8, 4, 13, "", true},
		{"hurt, with a meal", 20, 4, 13, "mutton", true},
		{"hurt, and it heals", 20, 4, 18, "", true},
		{"hungry and well", 20, 20, 13, "", true},
	} {
		q := startWithMemory(t, testworld.Flat(), cellAt(0, 1, 0))
		diesWith(q, "diamond", cellAt(c.x, 1, 0))
		q.drop("diamond", middle(cellAt(c.x, 1, 3)))
		q.Apply(protocol.SetHealth{Health: c.health, Food: c.food})
		if c.carries != "" {
			q.Inventory.Slots[20] = protocol.Stack{Item: protocol.ItemNamed(c.carries), Count: 1}
		}
		q.wants(q.ends(goingForThings(), 600), "")
		if got := q.Inventory.Counts()["diamond"] == 1; got != c.goes {
			t.Errorf("%s: it got its things: %v", c.name, got)
		}
		if c.goes {
			continue
		}
		if losses := placesOf(q.Bot).losses; len(losses) != 1 || losses[0].tries != 0 {
			t.Errorf("%s: that it waits counts as a try", c.name)
		}
		q.Apply(protocol.SetHealth{Health: 20, Food: 20})
		q.wants(q.ends(goingForThings(), 600), "")
		if q.Inventory.Counts()["diamond"] != 1 {
			t.Errorf("%s: it does not get them when it is well", c.name)
		}
	}
}

// What has killed it can still be there, or the way is not free just now. It tries once more, and then goes on.
func TestTriesTwiceToGetItsThings(t *testing.T) {
	world := testworld.Flat()
	q := startWithMemory(t, world, cellAt(0, 1, 0))
	diesWith(q, "diamond", cellAt(12, 1, 0))
	fill(world, 5, 1, -30, 5, 9, 30, "bedrock")
	fill(world, -5, 1, -30, -5, 9, 30, "bedrock")
	fill(world, -5, 1, -30, 5, 9, -30, "bedrock")
	fill(world, -5, 1, 30, 5, 9, 30, "bedrock")
	for range lossTries {
		if len(placesOf(q.Bot).losses) != 1 {
			t.Fatal("it has given up")
		}
		if outcome := q.ends(goingForThings(), 3000); outcome.Reason == "" {
			t.Fatal("there is no way")
		}
	}
	q.wants(q.ends(goingForThings(), 100), "")
	if len(placesOf(q.Bot).losses) != 0 {
		t.Error("it never gives up")
	}
}

func TestGoesForItsThingsOnlyInTime(t *testing.T) {
	q := startWithMemory(t, testworld.Flat(), cellAt(0, 1, 0))
	known := placesOf(q.Bot)
	for _, c := range []struct {
		x, ticks int
		goes     bool
	}{
		{10, lostFor - 200, true},
		{10, lostFor - 10, false}, // it would come too late
		{400, 3 * lostFor, true},  // nobody was near, so the time stood still there
		{lostFor / 5, 0, false},   // far
	} {
		known.losses = nil
		known.lose(q.Bot, cellAt(c.x, 1, 0), 0)
		known.countLosses(q.Bot, c.ticks)
		if goes := known.lossToFetch(q.Bot) != nil; goes != c.goes || goes != (len(known.losses) == 1) {
			t.Error(c, goes)
		}
	}
}
