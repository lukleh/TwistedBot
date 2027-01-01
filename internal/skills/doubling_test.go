package skills

import (
	"maps"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// withChest is a bot at its new home, with a chest there that looks to a side of the house and has so many free slots.
func withChest(t *testing.T, there map[string]int, free int, items map[string]int) (*lot, home) {
	y, mine := inNewHome(t, items)
	side := mine.at(0, 0).Sub(mine.at(1, 0))
	testworld.Put(y.Grid, mine.chest(), "chest[facing="+sideName(side)+",type=single]")
	c := placesOf(y.Bot).hasPlaced(y.Bot, mine.chest())
	c.store.content, c.store.isKnown, c.store.slots = there, true, singleChest
	c.store.free, c.store.looked = free, y.GameTime
	return y, mine
}

func homeChest(y *lot) *landmark { c, _ := chestAtHome(y.Bot); return c }

func TestWhenItNeedsTheOtherHalf(t *testing.T) {
	full := map[string]int{"cobblestone": 256, "raw_copper": 51}
	for _, c := range []struct {
		what   string
		change func(y *lot, mine home)
		isGood bool
	}{
		{"full", func(*lot, home) {}, true},
		{"a torch is there", func(y *lot, mine home) { testworld.Put(y.Grid, mine.otherHalf(), "torch") }, true},
		{"it has never looked", func(y *lot, _ home) { homeChest(y).store.isKnown = false }, false},
		{"there is room", func(y *lot, _ home) { homeChest(y).store.free = 1 }, false},
		{"there is rubble to throw out", func(y *lot, _ home) {
			homeChest(y).store.content = map[string]int{"andesite": 640}
		}, false},
		{"a player has put something there", func(y *lot, mine home) {
			testworld.Put(y.Grid, mine.otherHalf(), "oak_planks")
		}, false},
		{"another one near has room", func(y *lot, mine home) { y.hasChest(mine.at(0, -9), 5, map[string]int{}) }, false},
		{"it looks the wrong way", func(y *lot, mine home) {
			testworld.Put(y.Grid, mine.chest(), "chest[facing="+sideName(mine.Inwards)+",type=single]")
		}, false},
	} {
		y, mine := withChest(t, maps.Clone(full), 0, nil)
		c.change(y, mine)
		if got := needsHalf(y.Bot, homeChest(y)); got != c.isGood {
			t.Error(c.what, got)
		}
	}
}

func TestMakesADoubleChest(t *testing.T) {
	y, mine := withChest(t, map[string]int{"cobblestone": 256}, 0, map[string]int{"chest": 1})
	testworld.Put(y.Grid, mine.otherHalf(), "torch") // as in the homes from before
	testworld.Put(y.Grid, mine.at(-1, 0), "air")
	y.ends(bot.Order{Skill: "test", Title: "test", Run: placeChest}, 600) // the test server opens no window
	for _, cell := range []geom.Cell{mine.chest(), mine.otherHalf()} {
		if state := y.Grid.At(cell); state.Name != "chest" || state.Property("type") == "single" {
			t.Error(cell, state)
		}
	}
	if c := homeChest(y); c.store.half == nil || needsHalf(y.Bot, c) {
		t.Error("it wants another half", c)
	}
	y.wants("light", y.Grid.At(mine.at(-1, 0)).Name, "torch")
	y.wants("it is still at home", homePlan(mine).isWhole(&y.Grid.View), true)
}
