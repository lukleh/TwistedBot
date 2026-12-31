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
}

func TestFetchesWhatItHasLostInEachDeath(t *testing.T) {
	q := startWithMemory(t, testworld.Flat(), cellAt(0, 1, 0))
	for _, cell := range []geom.Cell{cellAt(12, 1, 0), cellAt(0, 1, 14)} {
		diesWith(q, "diamond", cell)
		q.drop("diamond", middle(cell.Offset(5, 0, 5)))
	}
	diesWith(q, "cobblestone", cellAt(-9, 1, 0)) // is everywhere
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
		known.lose(q.Bot, cellAt(c.x, 1, 0))
		known.countLosses(q.Bot, c.ticks)
		if goes := known.lossToFetch(q.Bot) != nil; goes != c.goes || goes != (len(known.losses) == 1) {
			t.Error(c, goes)
		}
	}
}
