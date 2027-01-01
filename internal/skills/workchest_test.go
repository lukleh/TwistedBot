package skills

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// Going home from a mine 300 blocks away with stone cost more time than the mine.
func TestWhereItPutsThingsAway(t *testing.T) {
	const here, stone = "put away in a new chest here", "throw away earth and stone"
	for _, c := range []struct {
		what      string
		chests    chestWays
		hasRubble bool
		wants     string
	}{
		{"near", chestWays{hasRoom: true, toRoom: 200}, false, "put away"},
		{"stone, near", chestWays{hasRoom: true, toRoom: 200}, true, "put away"},
		{"far", chestWays{hasRoom: true, toRoom: 2000}, false, here},
		{"stone, far", chestWays{hasRoom: true, toRoom: 2000}, true, stone},
		{"no chest has room", chestWays{}, false, here},
	} {
		l := newLife(t, itemCounts{"oak_planks": 8, "crafting_table": 1})
		l.livesAt(2000)
		l.isAtHome = false
		l.hasInChest(nil)
		l.isTooFull, l.chests, l.hasRubble = true, c.chests, c.hasRubble
		if got := textsOf(l.plan("order")); len(got) == 0 || got[len(got)-1] != c.wants {
			t.Errorf("%s: %q", c.what, got)
		}
	}
}

// Between walls it cannot throw away the stone. Then it goes to a chest, also to one far away, or does something else.
func TestWhatItDoesWithStoneThatItCannotThrowAway(t *testing.T) {
	const stone = "throw away earth and stone"
	for _, c := range []struct {
		what   string
		chests chestWays
		wants  string
	}{
		{"a chest far away", chestWays{hasRoom: true, toRoom: 2000}, "put away"},
		{"no chest has room", chestWays{}, "get more "}, // whatever is next
	} {
		l := newLife(t, itemCounts{"oak_planks": 8, "crafting_table": 1})
		l.livesAt(2000)
		l.isAtHome = false
		l.hasInChest(nil)
		l.isTooFull, l.chests, l.hasRubble = true, c.chests, true
		if got := nextOf(l.plan("order", "stock")); got != stone {
			t.Errorf("%s: %q", c.what, got)
		}
		l.refused = map[string]bool{stone: true}
		if got := nextOf(l.plan("order", "stock")); !strings.HasPrefix(got, c.wants) {
			t.Errorf("%s: %q when that is refused", c.what, got)
		}
	}
}

// At night it does not leave its mine for that, and in the house it throws nothing on the floor.
func TestWhereItPutsThingsAwayAtNight(t *testing.T) {
	near := chestWays{hasRoom: true, toRoom: 200}
	for _, c := range []struct {
		what  string
		is    func(l *life)
		wants string
	}{
		{"in the mine", func(l *life) { l.isInMine = true }, "throw away earth and stone"},
		{"in the mine, with a chest near", func(l *life) { l.isInMine, l.chests = true, near }, "throw away earth and stone"},
		{"closed in", func(l *life) { l.isInMine, l.isShutIn = true, true }, ""},
		{"closed in, with a chest near", func(l *life) { l.isInMine, l.isShutIn, l.chests = true, true, near }, ""},
		{"outside", func(*life) {}, ""},
		{"at home", func(l *life) { l.isInHome, l.isAtHome = true, true }, "put away"},
		{"at home, for outside", func(l *life) { l.isInHome, l.isAtHome, l.throws = true, true, true }, ""},
	} {
		l := newLife(t, nil)
		l.livesAt(2000)
		l.isAtHome = false
		l.hasInChest(nil)
		l.isTooFull, l.hasRubble, l.chests, l.isLate = true, true, chestWays{}, true
		c.is(l)
		if got := nextOf(l.ask(plan.Question{Goals: []string{"order"}, Together: 1, Dark: 9000})); got != c.wants {
			t.Errorf("%s: %q instead of %q", c.what, got, c.wants)
		}
	}
}

// It stood closed in for nearly 4 minutes with 7 stacks of stone, 37 blocks from its chest, until the morning came.
func TestMakesRoomInItsMineAtNight(t *testing.T) {
	for _, c := range []struct {
		name  string
		now   int
		wants string
	}{{"by day", noon, "put away"}, {"at night", midnight, "throw away earth and stone"}} {
		y, mine := withChest(t, map[string]int{}, 20, nil)
		y.setTime(c.now)
		y.Inventory.Slots[bot.MainSlot] = protocol.Stack{Item: protocol.ItemNamed("stone_pickaxe"), Count: 1}
		for i := 1; i < 36; i++ {
			y.Inventory.Slots[bot.MainSlot+i] = protocol.Stack{Item: protocol.ItemNamed("cobblestone"), Count: 64}
		}
		under := mine.at(0, -12)
		testworld.Fill(y.Grid, under.Offset(-4, -1, -4), under.Offset(4, 9, 4), "stone")
		testworld.Fill(y.Grid, under.Offset(-3, 0, 0), under.Offset(3, 1, 0), "air")
		y.Body.Position = middle(under)
		f := factsOf(y.Bot)
		if !f.isTooFull || !f.isInMine || f.chests.isFar() {
			t.Fatalf("%s: not the case that is meant: %+v", c.name, f)
		}
		made := plannerOf(y.Bot).Make(t.Context(), f, questionOf(y.Bot, []string{"order"}))
		if step, ok := made.Next(); c.name == "at night" && (!ok || step.Key != c.wants) ||
			c.name == "by day" && made.Steps()[0].Key != c.wants {
			t.Errorf("%s: %v instead of %q", c.name, made, c.wants)
		}
	}
}

func TestTakesThingsOutOfTheNearestChest(t *testing.T) {
	l := newLife(t, itemCounts{"beef": 64})
	l.livesAt(3000)
	l.isAtHome = false
	l.hasInChest(itemCounts{"oak_log": 40})
	l.chests.toItem = map[string]int{"oak_log": 50}
	near := l.plan("stock").Ticks
	l.chests.toItem = map[string]int{"oak_log": 2500}
	if far := l.plan("stock").Ticks; far <= near {
		t.Error(near, far)
	}
}

func TestMakesAChestWhereItIs(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"chest": 1})
	y.ends(bot.Order{Skill: "test", Title: "test", Run: putAwayHere}, 600) // the test server opens no window
	own := thingsOf(y.Bot, aChest)
	if len(own) != 1 || !own[0].isOwn || y.Grid.At(own[0].Cell).Name != aChest || own[0].Cell.Distance(origin) > 4 {
		t.Error(own)
	}
}

// On its stairs there is only a hole in the wall for it, and below stone a chest does not open.
func TestMakesRoomAboveItsChest(t *testing.T) {
	q := openQuarry(t, testworld.New(2, "stone"), cellAt(0, 1, 0), "iron_pickaxe")
	fill(q.Grid, -9, 1, -9, 9, 9, 9, "stone")
	fill(q.Grid, 0, 1, 0, 0, 2, 0, "air")
	chest := cellAt(1, 1, 0)
	testworld.Put(q.Grid, chest, "chest[facing=west]")
	q.wants(q.ends(bot.Order{Skill: "test", Title: "test", Run: func(j *bot.Job) { openLid(j, chest) }}, 600), "")
	if above := q.Grid.At(chest.Offset(0, 1, 0)); above.IsFull {
		t.Error(above)
	}
	fill(q.Grid, 1, 2, 0, 1, 2, 0, "stone")
	fill(q.Grid, 1, 3, 0, 1, 3, 0, "gravel")
	order := bot.Order{Skill: "test", Title: "test", Run: func(j *bot.Job) { openLid(j, chest) }}
	q.wants(q.ends(order, 600), routine.NotFound)
}

// Gravel would fall in from above all places around it.
func TestLeavesNoChestThatDoesNotOpen(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"chest": 1, "iron_pickaxe": 1})
	around := func(up int, name string) {
		testworld.Fill(y.Grid, origin.Offset(-5, up, -5), origin.Offset(5, up, 5), name)
	}
	around(1, "stone")
	around(2, "gravel")
	testworld.Put(y.Grid, origin.Offset(0, 1, 0), "air")
	outcome := y.ends(bot.Order{Skill: "test", Title: "test", Run: putAwayHere}, 1200)
	if outcome.Detail != "there is no room above my chest" {
		t.Errorf("%+v", outcome)
	}
	for x := -5; x <= 5; x++ {
		for z := -5; z <= 5; z++ {
			if cell := origin.Offset(x, 0, z); y.Grid.At(cell).Name == aChest {
				t.Error("a chest is left at", cell)
			}
		}
	}
	y.wants("remembers", len(thingsOf(y.Bot, aChest)), 0)
}

// The bag of the bot that threw away nothing seven times a second. It keeps 64 stones, and had 65 in three stacks.
func TestThrowsStoneAwayOnlyWhenThereIsAWholeStack(t *testing.T) {
	bag := []bagItem{{"raw_iron", 1}, {"birch_log", 17}, {"stone_sword", 1}, {"stone_pickaxe", 1}, {"oak_log", 14},
		{"chicken", 4}, {"porkchop", 10}, {"oak_sapling", 2}, {"mutton", 2}, {"white_wool", 1}, {"crafting_table", 1},
		{"dirt", 9}, {"cornflower", 1}, {"wooden_axe", 1}, {"cobblestone", 9}, {"jungle_log", 1},
		{"cobbled_deepslate", 2}, {"feather", 3}, {"cobbled_deepslate", 54}, {"leather", 3}, {"furnace", 1},
		{"birch_planks", 5}, {"jungle_planks", 3}, {"coal", 14}, {"iron_ingot", 5}, {"iron_pickaxe", 1}, {"torch", 16},
		{"beef", 8}, {"oak_planks", 2}, {"stick", 6}, {"stone_axe", 1}, {"acacia_planks", 2}}
	for _, c := range []struct {
		name   string
		more   []bagItem
		throws bool
	}{
		{"one stone too much", nil, false},
		{"a whole stack too much", []bagItem{{"cobbled_deepslate", 64}}, true},
	} {
		y, mine := withChest(t, map[string]int{}, 20, nil)
		for i, item := range append(slices.Clone(bag), c.more...) {
			y.Inventory.Slots[bot.MainSlot+i] = protocol.Stack{Item: protocol.ItemNamed(item.name), Count: item.count}
		}
		y.Body.Position = middle(mine.at(0, -12))
		f := factsOf(y.Bot)
		y.wants(c.name+": too full", f.isTooFull, true)
		y.wants(c.name+": throws it away", f.hasRubble, c.throws)
		var want routine.Reason // with nothing to throw it must not say that it is done
		if !c.throws {
			want = routine.NotFound
		}
		y.wants(c.name, y.ends(bot.Order{Skill: "test", Title: "test", Run: throwAwayHere}, 600).Reason, want)
		if f := factsOf(y.Bot); f.hasRubble {
			t.Errorf("%s: it does the same again", c.name)
		}
	}
}

// In a shaft it had 309 stones back two seconds after it had thrown them away.
func TestThrowsNothingAwayThatComesBack(t *testing.T) {
	for _, c := range []struct {
		name   string
		free   int // cells from the bot to the one side
		throws bool
	}{
		{"walls all around", 0, false}, {"a cell beside it", 1, false}, {"a tunnel", 4, true},
	} {
		y := withBag(t, fullBag)
		testworld.Fill(y.Grid, origin.Offset(-6, 0, -6), origin.Offset(6, 3, 6), "stone")
		testworld.Fill(y.Grid, origin, origin.Offset(c.free, 1, 0), "air")
		y.wants(c.name+": a full bag", freeSlots(y.Bot), 0)
		before := maps.Clone(y.Inventory.Counts())
		y.Jobs.Give(alone())
		y.ticks(1)
		y.wants(c.name+": makes room", makeRoom(y.Bot) != nil || freeSlots(y.Bot) > 0, c.throws)
		var want routine.Reason
		if !c.throws {
			want = routine.Blocked
		}
		y.wants(c.name, y.ends(bot.Order{Skill: "test", Title: "test", Run: throwAwayHere}, 600).Reason, want)
		y.wants(c.name+": still has all", maps.Equal(before, y.Inventory.Counts()), !c.throws)
	}
}

// The bot stood in the hole of a vein beside its tunnel. It went home with the stones, 117 blocks up, and came back.
func TestGoesIntoItsTunnelToThrowStoneAway(t *testing.T) {
	y := withBag(t, fullBag)
	testworld.Fill(y.Grid, origin.Offset(-6, 0, -6), origin.Offset(6, 3, 6), "stone")
	testworld.Fill(y.Grid, origin, origin.Offset(1, 1, 0), "air")                  // the hole
	testworld.Fill(y.Grid, origin.Offset(1, 0, -5), origin.Offset(1, 1, 5), "air") // the tunnel
	y.wants("comes back", comesBack(y.Bot), true)
	before := y.Inventory.Counts()["cobblestone"]
	y.wantsEnd(bot.Order{Skill: "test", Title: "test", Run: throwAwayHere}, "", "")
	if now := y.Inventory.Counts()["cobblestone"]; now >= before {
		t.Error(before, now)
	}
}

func TestThrowsStoneAwayWhereItIs(t *testing.T) {
	y := withBag(t, []bagItem{{"cobblestone", 64}, {"cobblestone", 64}, {"diorite", 30}, {"raw_iron", 10}, {"string", 2}})
	y.wantsEnd(bot.Order{Skill: "test", Title: "test", Run: throwAwayHere}, "", "")
	has := y.Inventory.Counts()
	for name, count := range map[string]int{"cobblestone": 64, "diorite": 0, "raw_iron": 10, "string": 2} {
		y.wants(name, has[name], count)
	}
	for _, c := range []struct {
		items map[string]int
		want  bool
	}{
		{map[string]int{"diorite": 1, "dirt": 2}, true},
		{map[string]int{"cobblestone": 101, "leather": 2, "oak_log": 1, "gravel": 1, "white_wool": 1}, true}, // from a log
		{map[string]int{"leather": 2, "string": 2}, false},                                                   // the rest, when the stone is gone
		{map[string]int{"cobblestone": 99, "leather": 1, "string": 1, "egg": 1, "bone": 1, "flint": 1, "arrow": 1}, false},
		{nil, false},
	} {
		y.wants(listOf(c.items), isMostlyRubble(c.items), c.want)
	}
}
