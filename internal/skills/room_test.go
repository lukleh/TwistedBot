package skills

import (
	"maps"
	"math"
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// fullBag of a bot whose home a creeper had broken. It could not make a table for a new one, and had no chest either.
var fullBag = []bagItem{{"mutton", 11}, {"torch", 17}, {"stone_pickaxe", 1}, {"acacia_planks", 10}, {"cobblestone", 64},
	{"acacia_log", 37}, {"stick", 1}, {"cobblestone", 64}, {"wooden_pickaxe", 1}, {"wooden_axe", 1}, {"furnace", 1},
	{"crafting_table", 1}, {"stone_sword", 1}, {"wooden_sword", 1}, {"porkchop", 8}, {"raw_iron", 10}, {"wheat_seeds", 1},
	{"dirt", 23}, {"stone_axe", 1}, {"granite", 7}, {"cobblestone", 32}, {"coal", 29}, {"jungle_log", 1}, {"dirt", 64},
	{"chicken", 2}, {"oak_log", 9}, {"gunpowder", 2}, {"diorite", 19}, {"andesite", 8}, {"redstone", 5}, {"string", 2},
	{"spider_eye", 1}, {"iron_axe", 1}, {"iron_pickaxe", 1}, {"iron_sword", 1}, {"diamond", 1}}

type bagItem struct {
	name  string
	count int
}

func withBag(t *testing.T, items []bagItem) *lot {
	y := onLot(t, testworld.Flat(), origin, nil)
	for i, item := range items {
		y.Inventory.Slots[bot.MainSlot+i] = protocol.Stack{Item: protocol.ItemNamed(item.name), Count: item.count}
	}
	y.setTime(1000)
	return y
}

func TestMakesRoomWithoutAHome(t *testing.T) {
	y := withBag(t, fullBag)
	y.wants("full", freeSlots(y.Bot), 0)
	y.wants("not while a player tells it what to do", makeRoom(y.Bot) == nil, true)
	before := y.Inventory.Counts()
	y.Jobs.Give(alone())
	y.ticks(40)
	y.wants("free slots", freeSlots(y.Bot), roomMade)
	after := y.Inventory.Counts()
	gone := map[string]int{}
	for name, count := range before {
		if count > after[name] {
			gone[name] = count - after[name]
		}
	}
	if !maps.Equal(gone, map[string]int{"granite": 7, "andesite": 8, "diorite": 19}) {
		t.Error("the smallest stacks of stone:", gone)
	}
	y.wants("only once", makeRoom(y.Bot) == nil, true)
}

// What it has made or got for its stocks it would only get again. It threw 17 ingots of armor away before some things of no use.
func TestThrowsItsSparesAwayLast(t *testing.T) {
	y := withBag(t, []bagItem{{"iron_helmet", 1}, {"iron_chestplate", 1}, {"rotten_flesh", 40}, {"leather", 9}, {"ink_sac", 12},
		{"coal", 64}, {"cooked_beef", 30}, {"granite", 7}})
	for i, piece := range armorPieces {
		y.Inventory.Slots[firstArmorSlot+i] = one("iron_" + piece)
	}
	var got []string
	for _, slot := range leastNeeded(y.Bot) {
		got = append(got, y.Inventory.Slots[slot].Name())
	}
	if want := []string{"granite", "leather", "ink_sac", "rotten_flesh", "iron_helmet", "iron_chestplate"}; !slices.Equal(got, want) {
		t.Errorf("%q instead of %q", got, want)
	}
}

func TestWhatItNeedsTheLeast(t *testing.T) {
	names := func(y *lot) (out []string) {
		for _, slot := range leastNeeded(y.Bot) {
			out = append(out, y.Inventory.Slots[slot].Name())
		}
		return out
	}
	y := withBag(t, fullBag)
	got := map[string]bool{}
	isStone := true
	for _, name := range names(y) {
		got[name] = true
		if isRubble(name) && !isStone {
			t.Error("stone goes first", names(y))
		}
		isStone = isRubble(name)
	}
	for _, name := range []string{"diamond", "mutton", "raw_iron", "iron_pickaxe", "torch", "crafting_table"} {
		if got[name] {
			t.Error("it would throw away its", name)
		}
	}
	for _, name := range []string{"gunpowder", "wheat_seeds", "redstone", "granite", "cobblestone"} {
		if !got[name] {
			t.Error("it would keep", name)
		}
	}
	y = withBag(t, []bagItem{{"gunpowder", 2}})
	y.Inventory.Slots[bot.MainSlot].Changes = "a name"
	y.wants("what somebody has named", len(leastNeeded(y.Bot)), 0)
	y.wants("there is room", makeRoom(y.Bot) == nil, true)
}

// With a chest at home it goes there. When nothing fits there, it is the same as without one.
func TestMakesRoomBesideAFullChest(t *testing.T) {
	y, mine := inNewHome(t, map[string]int{"chest": 1})
	y.wantsEnd(bot.Order{Skill: "chest", Title: "chest", Run: placeChest}, "", "")
	for i, item := range fullBag {
		y.Inventory.Slots[bot.MainSlot+i] = protocol.Stack{Item: protocol.ItemNamed(item.name), Count: item.count}
	}
	y.Jobs.Default = nil
	is := func() bool { return !canPutAway(y.Bot) && len(leastNeeded(y.Bot)) > 0 && freeSlots(y.Bot) == 0 }
	y.wants("puts it away", is(), false)
	livingOf(y.Bot).refuse(y.Bot, "put away")
	y.wants("the chest is full", is(), true)
	testworld.Put(y.Grid, mine.chest(), "air")
	livingOf(y.Bot).refused = nil
	y.wants("somebody has taken the chest", is(), true)
}

// What it has thrown away it takes up neither by walking over it nor on purpose, until it is gone.
func TestLeavesWhatItHasThrownAway(t *testing.T) {
	y := withBag(t, fullBag)
	way := func() (cells []geom.Cell) {
		y.wantsEnd(bot.Order{Skill: "search", Title: "search", Run: func(j *bot.Job) {
			cells = Search(j, path.Query{Start: origin, Goals: []geom.Cell{origin.Offset(8, 0, 0)}, Return: path.ByAnyWay}).Way
		}}, "", "")
		return cells
	}
	lies := middle(origin.Offset(4, 0, 0))
	isOver := func(cells []geom.Cell) bool {
		return slices.ContainsFunc(cells, func(cell geom.Cell) bool {
			return slices.Contains(cellsToPickUpFrom(&y.Grid.View, lies), cell)
		})
	}
	y.wants("goes straight", isOver(way()), true)
	litterOf(y.Bot).add(y.Bot, lies)
	cells := way()
	y.wants("goes around it", isOver(cells), false)
	for _, cell := range cells {
		if at := middle(cell); max(math.Abs(at.X-lies.X), math.Abs(at.Z-lies.Z)) < 1.9 {
			t.Error("it goes too near", at.Sub(lies))
		}
	}
	y.wants("gets there", len(cells) > 0 && cells[len(cells)-1] == origin.Offset(8, 0, 0), true)
	y.wants("its own", isLitter(y.Bot, lies.Offset(1, 0, 0)), true)
	y.wants("of somebody else", isLitter(y.Bot, lies.Offset(4, 0, 0)), false)
	for x := -48; x < 48; x++ { // only one way is left
		for _, z := range []int{-1, 1} {
			testworld.Fill(y.Grid, geom.Cell{X: x, Y: origin.Y, Z: origin.Z + z}, geom.Cell{X: x, Y: origin.Y + 2, Z: origin.Z + z}, "stone")
		}
	}
	y.wants("rather over it than not at all", isOver(way()), true)
	y.ticks(litterTicks)
	y.wants("it is gone by now", isLitter(y.Bot, lies), false)
}

// In front of a house with a pond it floats to the bank, and from there the bot would take it up again.
func TestKnowsThatWhatItThrowsFloats(t *testing.T) {
	y := withBag(t, fullBag)
	floor := origin.Offset(0, -1, 0)
	testworld.Fill(y.Grid, floor.Offset(3, 0, -1), floor.Offset(5, 0, 0), "water")
	eyes := origin.Vec().Offset(0.5, 1.62, 0.5)
	lies := landing(&y.Grid.View, handOf(eyes), geom.Vec{X: throwSpeed, Y: throwRise})
	if bank := origin.Vec().X + 6; lies.X < bank-0.5 || lies.X > bank || lies.Y < float64(floor.Y)+0.7 || lies.Y > float64(origin.Y) {
		t.Error("it lies at", lies.Sub(origin.Vec()))
	}
	y.wants("takes it up from the bank", slices.Contains(cellsToPickUpFrom(&y.Grid.View, lies), origin.Offset(6, 0, 0)), true)
}

func TestThrowsWhereItRemembers(t *testing.T) {
	y := withBag(t, fullBag)
	y.Jobs.Give(alone())
	y.ticks(40)
	y.wants("places", len(litterOf(y.Bot).all), 1)
	if far := litterOf(y.Bot).all[0].at.Distance(y.Body.Position); far < 1.5 || far > 6 {
		t.Error("it lies", far, "blocks away")
	}
}

func TestDoesNotGoForWhatItHasThrownAway(t *testing.T) {
	y := withBag(t, nil)
	item := entityNumber("item")
	for i, x := range []float64{3.5, 12.5} {
		y.Apply(protocol.AddEntity{Entity: 900 + i, Type: item, Position: origin.Vec().Offset(x, 0, 0.5)},
			protocol.SetEntityData{Entity: 900 + i, Fields: []protocol.Field{{Index: slices.Index(gamedata.EntityFields[item], "item"),
				Value: protocol.Stack{Item: protocol.ItemNamed("cobblestone"), Count: 5}}}})
	}
	y.ticks(5)
	stones := wanted{name: "cobblestone", isItem: func(s protocol.Stack) bool { return s.Name() == "cobblestone" }}
	count := func() int {
		drops, _, _ := stones.drops(y.Bot)
		return len(drops)
	}
	y.Jobs.Give(alone())
	y.ticks(2)
	y.wants("both", count(), 2)
	litterOf(y.Bot).add(y.Bot, origin.Vec().Offset(3.5, 0, 0.5))
	y.wants("only the other one", count(), 1)
	y.Jobs.Give(Sleep())
	y.wants("a player wants it", count(), 2)
}
