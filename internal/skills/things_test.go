package skills

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// changes a block while the bot looks.
func (q *quarry) changes(cell geom.Cell, block string) { q.Grid.Change(cell, testworld.State(block)) }

// It learns of them when it sees them, as a player does. None of them is its own.
func TestNoticesUsefulThings(t *testing.T) {
	y := startWithMemory(t, testworld.Flat(), origin)
	y.Tick()
	head := origin.Offset(7, 0, 1)
	for cell, block := range map[geom.Cell]string{origin.Offset(3, 0, 0): "chest", origin.Offset(4, 0, 0): "furnace",
		origin.Offset(5, 0, 0): "crafting_table", head: "red_bed[part=head,facing=south]",
		origin.Offset(7, 0, 0): "red_bed[part=foot,facing=south]", origin.Offset(8, 0, 0): "stone",
		origin.Offset(9, 0, 0): "ender_chest"} {
		y.changes(cell, block)
	}
	for kind, x := range map[string]int{aChest: 3, aFurnace: 4, aTable: 5, aBed: 7} {
		things := thingsOf(y.Bot, kind)
		if len(things) != 1 || things[0].Cell.X != origin.X+x || things[0].isOwn {
			t.Errorf("%s: %+v", kind, things)
		}
	}
	if things := placesOf(y.Bot).all(); len(things) != 4 || placesOf(y.Bot).things[knownPlace{"overworld", head}] == nil {
		t.Errorf("%+v", things)
	}
	if _, _, ok := chestWithRoom(y.Bot); ok {
		t.Error("it would use the chest of somebody else")
	}
	for x := 3; x <= 5; x++ {
		y.changes(origin.Offset(x, 0, 0), "air")
	}
	y.changes(head, "red_bed[part=foot,facing=south]")
	if things := placesOf(y.Bot).all(); len(things) != 0 {
		t.Errorf("they are gone: %+v", things[0])
	}
}

func TestKnowsWhatIsItsOwn(t *testing.T) {
	y, mine := inNewHome(t, map[string]int{plan.Table: 1, "chest": 1})
	for _, cell := range mine.furniture() {
		if thing := placesOf(y.Bot).things[knownPlace{"overworld", cell}]; thing == nil || !thing.isOwn {
			t.Error("of its home", y.Grid.At(cell), thing)
		}
	}
	y.wantsEnd(bot.Order{Skill: "chest", Title: "chest", Run: placeChest}, "", "")
	if c, ok := chestAtHome(y.Bot); !ok || c.Cell != mine.chest() {
		t.Error("the chest", c, ok)
	}
	y.wantsEnd(trip(mine.at(0, -8)), "", "")
	var cell geom.Cell
	y.wantsEnd(bot.Order{Skill: "table", Title: "table", Run: func(j *bot.Job) { cell = placeOwn(j, plan.Table) }}, "", "")
	if table, _, ok := nearest(y.Bot, aTable, func(*landmark) bool { return true }); !ok || table.Cell != cell || !table.isOwn {
		t.Error("a table outside", table, cell)
	}
	y.wantsEnd(bot.Order{Skill: "take", Title: "take", Run: func(j *bot.Job) { takeAway(j, cell, isNamed(plan.Table)) }}, "", "")
	if table, _, _ := nearest(y.Bot, aTable, func(*landmark) bool { return true }); table == nil || table.Cell != mine.table() {
		t.Error("it has taken it along", table)
	}
}
