package skills

import (
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// ---- along the look

// pours as the server does: it goes through water, into what can hold some, or else beside.
func (s *recorded) pours(liquid string) func(used) []protocol.Event {
	return func(u used) []protocol.Event {
		hit, ok := s.Grid.Hit(s.Body.Eyes(), geom.Direction(s.Body.Yaw, s.Body.Pitch), 4.5, false)
		if !u.isAlong || !ok {
			return s.refusal(u)
		}
		cell := hit.Cell.Add(hit.Side)
		state := s.Grid.At(hit.Cell)
		switch empty := s.bag(some(1, "bucket")); {
		case liquid == "water" && state.Property("waterlogged") == "false" && !u.sneaks:
			return []protocol.Event{empty, changed(hit.Cell, state.With("waterlogged", "true").ID)}
		case s.Grid.At(cell).Name == liquid:
			return []protocol.Event{empty} // lost
		default:
			return []protocol.Event{empty, turns(cell, liquid)}
		}
	}
}

func TestPours(t *testing.T) {
	above := besideBot.Offset(0, 1, 0)
	for what, c := range map[string]struct {
		block, item string
		cell        geom.Cell
		reason      routine.Reason
		isThere     func(s *recorded) bool
	}{
		"on the floor": {"air", "water_bucket", besideBot, "", func(s *recorded) bool { return s.Grid.At(besideBot).Name == "water" }},
		"on a block":   {"stone", "lava_bucket", above, "", func(s *recorded) bool { return s.Grid.At(above).Name == "lava" }},
		"into a slab": {"oak_slab[type=bottom,waterlogged=false]", "water_bucket", besideBot, "", func(s *recorded) bool {
			return s.Grid.At(besideBot).Property("waterlogged") == "true"
		}},
		"lava, which does not get into a slab": {"oak_slab[type=bottom,waterlogged=false]", "lava_bucket", above, "", func(s *recorded) bool {
			return s.Grid.At(above).Name == "lava" && s.Grid.At(besideBot).Name == "oak_slab"
		}},
		"into lava":          {"lava", "water_bucket", besideBot, "", func(s *recorded) bool { return s.Grid.At(besideBot).Name == "water" }},
		"where there is one": {"water", "water_bucket", besideBot, routine.Blocked, func(s *recorded) bool { return len(s.uses) == 0 }},
		"high in the air":    {"air", "water_bucket", geom.Cell{X: 2, Y: 5}, routine.NoPath, func(s *recorded) bool { return len(s.uses) == 0 }},
	} {
		s := using(t, c.block, some(1, c.item))
		s.answers = s.pours(strings.TrimSuffix(c.item, "_bucket"))
		if end := s.run(Pour(c.item, c.cell).Run); end.Reason != c.reason || !c.isThere(s) {
			t.Errorf("%s: %s %s, %v there", what, end.Reason, end.Detail, s.Grid.At(c.cell))
		}
	}
}

func TestFills(t *testing.T) {
	potion := protocol.Stack{Item: bottleOfWater, Count: 1}
	for what, c := range map[string]struct {
		block   string
		hold    protocol.Stack
		answers func(s *recorded, u used) []protocol.Event
		isAlong bool
		reason  routine.Reason
	}{
		"bucket, a source": {"water", some(1, "bucket"), func(s *recorded, u used) []protocol.Event {
			return []protocol.Event{s.bag(some(1, "water_bucket")), turns(besideBot, "air")}
		}, true, ""},
		"bucket, a source, 16 in the hand": {"lava", some(16, "bucket"), func(s *recorded, u used) []protocol.Event {
			return []protocol.Event{s.bag(some(15, "bucket"), some(1, "lava_bucket")), turns(besideBot, "air")}
		}, true, ""},
		"bucket, powder snow": {"powder_snow", some(1, "bucket"), func(s *recorded, u used) []protocol.Event {
			return []protocol.Event{s.bag(some(1, "powder_snow_bucket")), turns(besideBot, "air")}
		}, true, ""},
		"bucket, a waterlogged slab": {"oak_slab[type=bottom,waterlogged=true]", some(1, "bucket"), func(s *recorded, u used) []protocol.Event {
			return []protocol.Event{s.bag(some(1, "water_bucket")), turns(besideBot, "oak_slab[type=bottom,waterlogged=false]")}
		}, true, ""},
		"bottle, a source, which stays": {"water", some(1, "glass_bottle"), func(s *recorded, u used) []protocol.Event {
			return []protocol.Event{s.bag(potion)}
		}, true, ""},
		"bottle, lava": {"lava", some(1, "glass_bottle"), (*recorded).refusal, true, routine.Refused},
		"bucket, from a full cauldron": {"water_cauldron[level=3]", some(1, "bucket"), func(s *recorded, u used) []protocol.Event {
			return []protocol.Event{turns(u.cell, "cauldron"), s.is(u.side()), inHandNow(some(1, "water_bucket"))}
		}, false, ""},
		"bucket, from one that is not full": {"water_cauldron[level=2]", some(1, "bucket"), (*recorded).refusal, false, routine.Refused},
	} {
		s := using(t, c.block, c.hold)
		s.answers = func(u used) []protocol.Event { return c.answers(s, u) }
		if end := s.run(Fill(c.hold.Name(), besideBot).Run); end.Reason != c.reason {
			t.Errorf("%s: %s %s", what, end.Reason, end.Detail)
		}
		if len(s.uses) != 1 || s.uses[0].isAlong != c.isAlong {
			t.Errorf("%s: %+v", what, s.uses)
		}
	}
}

// Water beside lava makes obsidian of it a few ticks later, and the water is in the bucket again.
func TestObsidianOfLava(t *testing.T) {
	s := using(t, "stone", some(1, "water_bucket"))
	hole := geom.Cell{X: 2}
	testworld.Put(s.Grid, besideBot, "air")
	testworld.Put(s.Grid, hole, "lava")
	pours := s.pours("water")
	s.answers = func(u used) []protocol.Event {
		if s.Inventory.Held().Name() == "bucket" {
			for _, cell := range append([]geom.Cell{besideBot}, geom.Cell{X: 1, Y: 1}, geom.Cell{X: 3, Y: 1}, geom.Cell{X: 2, Y: 1, Z: 1}, geom.Cell{X: 2, Y: 1, Z: -1}) {
				if s.Grid.At(cell).Name == "water" {
					return []protocol.Event{s.bag(some(1, "water_bucket")), turns(cell, "air")}
				}
			}
			return nil
		}
		s.later[s.Ticks+5] = func() { testworld.Put(s.Grid, hole, "obsidian") }
		return pours(u)
	}
	if end := s.run(func(j *bot.Job) { quench(j, hole) }); end.Reason != "" || s.held("water_bucket") != 1 ||
		s.Grid.At(hole).Name != "obsidian" {
		t.Errorf("%s %s, %v, %v", end.Reason, end.Detail, s.Grid.At(hole), s.Inventory.Counts())
	}
	if end := s.run(func(j *bot.Job) { quench(j, hole) }); end.Reason != routine.NotFound {
		t.Errorf("it is obsidian already: %s", end.Detail)
	}
}

// ---- campfire

func TestCooksOnACampfire(t *testing.T) {
	s := using(t, "campfire[lit=true]", some(6, "beef"))
	s.answers = func(u used) []protocol.Event {
		if u.number%5 == 4 { // four fit, and the next one only when they are done
			return s.refusal(u)
		}
		left := s.Inventory.Held().Count - 1
		stack := some(left, "beef")
		if left == 0 {
			stack = protocol.Stack{}
		}
		s.later[s.Ticks+600] = func() { s.Apply(s.falls(some(1, "cooked_beef"), besideBot)...) }
		return []protocol.Event{s.is(u.cell), s.is(u.side()), inHandNow(stack)}
	}
	if end := s.run(CookOnFire("cooked_beef", 4).Run); end.Reason != "" || s.held("cooked_beef") != 4 || s.held("beef") != 2 {
		t.Errorf("%s %v", end.Detail, s.Inventory.Counts())
	}
}

// One that is out takes the food too, and never cooks it.
func TestDoesNotCookOnACampfireThatIsOut(t *testing.T) {
	s := using(t, "campfire[lit=false]", some(6, "beef"))
	if end := s.run(CookOnFire("cooked_beef", 1).Run); end.Reason != routine.NotFound || len(s.uses) > 0 {
		t.Errorf("%s %s, %d uses", end.Reason, end.Detail, len(s.uses))
	}
	if end := s.run(CookOnFire("bread", 1).Run); end.Reason != routine.NotFound || len(s.uses) > 0 {
		t.Errorf("%s %s, %d uses", end.Reason, end.Detail, len(s.uses))
	}
}

// It does not stand there for half a minute when the fire goes out.
func TestStopsToCookWhenTheFireIsOut(t *testing.T) {
	s := using(t, "campfire[lit=true]", some(2, "beef"))
	s.answers = func(u used) []protocol.Event {
		s.later[s.Ticks+100] = func() { testworld.Put(s.Grid, besideBot, "campfire[lit=false]") }
		return []protocol.Event{s.is(u.cell), s.is(u.side()), inHandNow(some(1, "beef"))}
	}
	if end := s.run(CookOnFire("cooked_beef", 1).Run); end.Reason != routine.NotFound || s.Ticks > 400 {
		t.Errorf("%s %s after %d ticks", end.Reason, end.Detail, s.Ticks)
	}
}

// ---- ways of package know

// Which ways are a use of one thing on one block that the bot gets to from the land.
func TestWaysThatAreOneUse(t *testing.T) {
	for name, want := range map[string]bool{
		"block:wheat{age=7}": true, "block:farmland": true, "block:stripped_oak_log": true, "block:obsidian": true,
		"item:water_bucket": true, "item:powder_snow_bucket": true, "item:potion{water}": true, "item:bone_meal": true,
		"block:composter{level=8}": true, "item:sweet_berries": true, "item:peony": true, "block:dirt_path": true,
		"block:water":      false,                                                        // where to is not decided
		"block:sea_pickle": false, "block:seagrass": false, "block:tall_seagrass": false, // in the water
		"item:dragon_egg": false, // has to fall on a torch
		"item:honeycomb":  false, // and a campfire under it
		"effect:speed":    false,
	} {
		can := false
		for _, w := range know.To(named(name)) {
			_, ok := makingBy(w)
			can = can || ok
		}
		if can != want {
			t.Errorf("%s: %v", name, can)
		}
	}
}

// Seeds into the composter, some without luck, until it is ready a second after the last, and then the bone meal.
func TestMakesWithAWayOfTheGame(t *testing.T) {
	s := using(t, "composter[level=5]", some(9, "wheat_seeds"))
	s.hasMade() // one of a player it would leave alone
	hasLuck := []bool{false, true, false, true}
	s.answers = func(u used) []protocol.Event {
		level := s.Grid.At(u.cell).Property("level")
		switch level {
		case "7":
			return s.refusal(u)
		case "8":
			return append(s.falls(some(1, "bone_meal"), u.cell), turns(u.cell, "composter[level=0]"))
		}
		next := s.is(u.cell)
		if hasLuck[u.number] {
			next = turns(u.cell, "composter[level="+string(level[0]+1)+"]")
			if level == "6" {
				s.later[s.Ticks+20] = func() { testworld.Put(s.Grid, besideBot, "composter[level=8]") }
			}
		}
		return []protocol.Event{next, s.is(u.side()), inHandNow(some(s.Inventory.Held().Count-1, "wheat_seeds"))}
	}
	for _, name := range []string{"1 block:composter{level=8}", "1 bone meal"} {
		order, problem := makeOrder(s.Bot, "make", strings.Fields(name))
		if problem != "" {
			t.Fatal(problem)
		}
		if end := s.run(order.Run); end.Reason != "" {
			t.Fatalf("%s: %s", name, end.Detail)
		}
	}
	if s.held("bone_meal") != 1 || s.held("wheat_seeds") != 5 || s.Grid.At(besideBot).Property("level") != "0" {
		t.Errorf("%v, %v", s.Inventory.Counts(), s.Grid.At(besideBot))
	}
	if _, problem := makeOrder(s.Bot, "make", []string{"1", "block:farmland"}); problem == "" {
		t.Error("it has no hoe")
	}
}

// Ripe wheat takes no bone meal. The bot says so and does not go on.
func TestDoesNotGoOnWhenItIsRefused(t *testing.T) {
	s := using(t, "dirt", worn("iron_hoe", 0))
	order, problem := makeOrder(s.Bot, "make", []string{"1", "block:farmland"})
	if problem != "" {
		t.Fatal(problem)
	}
	if end := s.run(order.Run); end.Reason != routine.Refused || len(s.uses) != 1 {
		t.Errorf("%s %s, %d uses", end.Reason, end.Detail, len(s.uses))
	}
	testworld.Put(s.Grid, besideBot, "stone")
	if end := s.run(order.Run); end.Reason != routine.NotFound {
		t.Errorf("%s %s", end.Reason, end.Detail)
	}
}

func TestPlacesWhatItUsesSomethingOn(t *testing.T) {
	for name, want := range map[string]bool{"campfire": true, "composter": true, "cauldron": true, "crafting_table": true,
		"wheat": false, "sweet_berry_bush": false, // these need their ground
		"copper_door": false, "small_dripleaf": false, "pitcher_crop": false} {
		can := false
		for _, w := range know.To(named("block:" + name)) {
			can = can || w.Action.String() == "place" && canPlace(w)
		}
		if can != want {
			t.Errorf("%s: %v", name, can)
		}
	}
}

// ---- what has gone wrong before

// fill the bag but for the slot of the hand.
func (s *recorded) fill() {
	for i := bot.MainSlot; i < bot.OffhandSlot; i++ {
		if i != bot.FirstRowSlot {
			s.Inventory.Slots[i] = some(1, "iron_sword")
		}
	}
}

// Lava kills who stands in it, and flows to who stands beside it.
func TestDoesNotPourLavaOnItself(t *testing.T) {
	for what, cell := range map[string]geom.Cell{"its feet": {Y: 1}, "its head": {Y: 2}, "beside it": {X: 1, Y: 1}, "over its head": {X: 1, Y: 3}} {
		s := using(t, "air", some(1, "lava_bucket"))
		if cell.Y > 1 {
			testworld.Put(s.Grid, cell.Offset(0, 1, 0), "stone")
		}
		pours, where := s.pours("lava"), geom.Vec{}
		s.answers = func(u used) []protocol.Event { where = s.Body.Position; return pours(u) }
		end := s.run(Pour("lava_bucket", cell).Run)
		at := where.Cell()
		if end.Reason != "" || s.Grid.At(cell).Name != "lava" || max(at.X-cell.X, cell.X-at.X, at.Z-cell.Z, cell.Z-at.Z) < 2 {
			t.Errorf("%s: %s, stood at %v", what, end.Detail, where)
		}
	}
	// A room of three by three has no place for that.
	s := using(t, "air", some(1, "lava_bucket"))
	for x := -2; x <= 2; x++ {
		for z := -2; z <= 2; z++ {
			if max(x, -x, z, -z) == 2 {
				testworld.Put(s.Grid, geom.Cell{X: x, Y: 1, Z: z}, "stone")
				testworld.Put(s.Grid, geom.Cell{X: x, Y: 2, Z: z}, "stone")
			}
		}
	}
	if end := s.run(Pour("lava_bucket", geom.Cell{Y: 1}).Run); end.Reason != routine.NoPath || len(s.uses) > 0 {
		t.Errorf("in a small room: %s %s, %d uses", end.Reason, end.Detail, len(s.uses))
	}
}

func TestDoesNotLightItself(t *testing.T) {
	s := using(t, "air", worn("flint_and_steel", 0))
	isIn := true
	s.answers = func(u used) []protocol.Event {
		isIn = s.Body.Box().Collides(geom.CellBox(u.side()))
		return []protocol.Event{s.is(u.cell), turns(u.side(), "fire"), inHandNow(worn("flint_and_steel", 1))}
	}
	if end := s.run(UseOn("flint_and_steel", geom.Cell{}).Run); end.Reason != "" || isIn {
		t.Errorf("%s, in the fire: %v", end.Detail, isIn)
	}
}

// What opens with a click is waxed or scraped only by who sneaks. An axe, a hoe and a shovel are used sneaking always, for a shield in
// the other hand.
func TestSneaksWhereAClickOpens(t *testing.T) {
	for _, c := range []struct {
		block, item string
		sneaks      bool
	}{{"waxed_copper_chest", "iron_axe", true}, {"copper_trapdoor", "honeycomb", true}, {"copper_block", "honeycomb", false},
		{"composter", "wheat_seeds", false}, {"oak_log", "iron_axe", true}, {"dirt", "iron_hoe", true}, {"dirt", "iron_shovel", true}} {
		s := using(t, c.block, some(1, c.item))
		s.run(UseOn(c.item, besideBot).Run)
		if len(s.uses) != 1 || s.uses[0].sneaks != c.sneaks {
			t.Errorf("%s on %s: %+v", c.item, c.block, s.uses)
		}
	}
	s := using(t, "exposed_copper_chest", worn("iron_axe", 0))
	s.hasMade()
	s.answers = func(u used) []protocol.Event {
		if !u.sneaks {
			return s.refusal(u)
		}
		return []protocol.Event{turns(u.cell, "copper_chest"), s.is(u.side()), inHandNow(worn("iron_axe", 1))}
	}
	order, problem := makeOrder(s.Bot, "make", []string{"1", "block:copper_chest"})
	if problem != "" {
		t.Fatal(problem)
	}
	if end := s.run(order.Run); end.Reason != "" {
		t.Error(end.Detail)
	}
}

func (s *recorded) cooks(after int) {
	s.answers = func(u used) []protocol.Event {
		stack := some(s.Inventory.Held().Count-1, "beef")
		if stack.Count == 0 {
			stack = protocol.Stack{}
		}
		at := s.Ticks + after
		for s.later[at] != nil {
			at++
		}
		s.later[at] = func() { s.Apply(s.falls(some(1, "cooked_beef"), besideBot)...) }
		return []protocol.Event{s.is(u.cell), s.is(u.side()), inHandNow(stack)}
	}
}

// The three that it has are not left on the fire.
func TestCooksWhatItHas(t *testing.T) {
	s := using(t, "campfire[lit=true]", some(3, "beef"))
	s.cooks(600)
	end := s.run(CookOnFire("cooked_beef", 5).Run)
	if end.Reason != routine.Missing || s.held("cooked_beef") != 3 {
		t.Errorf("%s %s %v", end.Reason, end.Detail, s.Inventory.Counts())
	}
}

func TestPutsNothingOnAFireThatGoesOut(t *testing.T) {
	s := using(t, "air", some(2, "beef"))
	far := geom.Cell{X: 14, Y: 1}
	testworld.Put(s.Grid, far, "campfire[lit=true]")
	s.later[s.Ticks+20] = func() { testworld.Put(s.Grid, far, "campfire[lit=false]") }
	if end := s.run(CookOnFire("cooked_beef", 2).Run); end.Reason != routine.NotFound || len(s.uses) > 0 {
		t.Errorf("%s %s, %d uses", end.Reason, end.Detail, len(s.uses))
	}
}

// What the player has put there falls off sooner.
func TestLeavesTheFoodOfOthers(t *testing.T) {
	s := using(t, "campfire[lit=true]", some(2, "beef"))
	for i := range 2 {
		s.later[s.Ticks+200+i] = func() {
			kind := entityNumber("item")
			s.Apply(protocol.AddEntity{Entity: 700 + i, Type: kind, Position: besideBot.Vec().Offset(0.5, 1, 0.8)}, protocol.SetEntityData{Entity: 700 + i,
				Fields: []protocol.Field{{Index: slices.Index(gamedata.EntityFields[kind], "item"), Value: some(1, "cooked_beef")}}})
		}
	}
	s.cooks(600)
	from := s.Ticks
	if end := s.run(CookOnFire("cooked_beef", 2).Run); end.Reason != "" || s.Ticks-from < 600 || s.held("cooked_beef") != 2 ||
		s.Entities.Get(700) == nil {
		t.Errorf("%s after %d ticks, %v", end.Detail, s.Ticks-from, s.Inventory.Counts())
	}
}

// The piece of the bot falls beside that of somebody else, and both become one stack.
func TestTakesItsFoodOutOfTheStackOfOthers(t *testing.T) {
	s := using(t, "campfire[lit=true]", some(1, "beef"))
	kind := entityNumber("item")
	becomes := func(count int) protocol.SetEntityData {
		return protocol.SetEntityData{Entity: 700, Fields: []protocol.Field{{Index: slices.Index(gamedata.EntityFields[kind], "item"), Value: some(count, "cooked_beef")}}}
	}
	s.later[s.Ticks+200] = func() {
		s.Apply(protocol.AddEntity{Entity: 700, Type: kind, Position: besideBot.Vec().Offset(0.5, 1, 0.8)}, becomes(1))
	}
	s.answers = func(u used) []protocol.Event {
		s.later[s.Ticks+600] = func() { s.Apply(becomes(2)) }
		var take func()
		take = func() { // when it comes there
			if s.Body.Position.Distance(besideBot.Vec().Offset(0.5, 0, 0.8)) > 1.6 {
				s.later[s.Ticks+1] = take
				return
			}
			s.Apply(protocol.RemoveEntities{Entities: []int{700}})
			s.gets("cooked_beef")
			s.gets("cooked_beef")
		}
		s.later[s.Ticks+601] = take
		return []protocol.Event{s.is(u.cell), s.is(u.side()), inHandNow(protocol.Stack{})}
	}
	if end := s.run(CookOnFire("cooked_beef", 1).Run); end.Reason != "" || s.held("cooked_beef") != 2 {
		t.Errorf("%s, %v", end.Detail, s.Inventory.Counts())
	}
}

// The ground around it is covered, and there is some farther away that is not.
func TestUsesABlockThatItReaches(t *testing.T) {
	for _, cover := range []string{"white_carpet", "short_grass"} { // over grass it sees the ground
		usesWhatIsNotCovered(t, cover)
	}
}

func usesWhatIsNotCovered(t *testing.T, cover string) {
	s := using(t, "stone", worn("iron_hoe", 0))
	for x := -4; x <= 4; x++ {
		for z := -4; z <= 4; z++ {
			testworld.Put(s.Grid, geom.Cell{X: x, Z: z}, "dirt")
			testworld.Put(s.Grid, geom.Cell{X: x, Y: -1, Z: z}, "dirt")
			testworld.Put(s.Grid, geom.Cell{X: x, Y: 1, Z: z}, cover)
		}
	}
	testworld.Put(s.Grid, origin, "air") // where the bot stands
	testworld.Put(s.Grid, origin.Offset(0, -1, 0), "stone")
	free := geom.Cell{X: 7}
	testworld.Put(s.Grid, free, "dirt")
	s.answers = func(u used) []protocol.Event {
		if !s.Grid.At(u.cell.Offset(0, 1, 0)).IsAir {
			return s.refusal(u)
		}
		return []protocol.Event{turns(u.cell, "farmland"), s.is(u.side()), inHandNow(worn("iron_hoe", 1))}
	}
	order, _ := makeOrder(s.Bot, "make", []string{"1", "block:farmland"})
	if end := s.run(order.Run); end.Reason != "" || s.Grid.At(free).Name != "farmland" {
		t.Errorf("%s: %s, %v", cover, end.Detail, s.uses)
	}
	testworld.Put(s.Grid, free, "stone")
	if end := s.run(order.Run); end.Reason != routine.NoPath {
		t.Errorf("all under %s: %s %s", cover, end.Reason, end.Detail)
	}
}

// The block becomes another one while the bot goes there.
func TestDoesNotUseAnotherBlock(t *testing.T) {
	s := using(t, "air", worn("iron_hoe", 0))
	far := geom.Cell{X: 14, Y: 1}
	testworld.Put(s.Grid, far, "dirt")
	s.later[s.Ticks+20] = func() { testworld.Put(s.Grid, far, "stone") }
	order, _ := makeOrder(s.Bot, "make", []string{"1", "block:farmland"})
	if end := s.run(order.Run); end.Reason != routine.NotFound || len(s.uses) > 0 {
		t.Errorf("%s %s, %v", end.Reason, end.Detail, s.uses)
	}
}

// Fire beside soul sand is no fire of souls.
func TestLightsTheTop(t *testing.T) {
	s := using(t, "soul_sand", worn("flint_and_steel", 0))
	s.answers = func(u used) []protocol.Event {
		return []protocol.Event{s.is(u.cell), turns(u.side(), "soul_fire"), inHandNow(worn("flint_and_steel", 1))}
	}
	order, _ := makeOrder(s.Bot, "make", []string{"1", "block:soul_fire"})
	if end := s.run(order.Run); end.Reason != "" || len(s.uses) != 1 || s.uses[0].face != protocol.Up {
		t.Errorf("%s %+v", end.Detail, s.uses)
	}
}

// What is filled does not fall on the ground. The last one leaves its place.
func TestNoRoomForWhatIsFilled(t *testing.T) {
	for count, want := range map[int]routine.Reason{1: "", 2: routine.Refused} {
		s := using(t, "water", some(count, "bucket"))
		s.fill()
		s.answers = func(u used) []protocol.Event {
			return []protocol.Event{s.bag(some(1, "water_bucket")), turns(besideBot, "air")}
		}
		if end := s.run(Fill("bucket", besideBot).Run); end.Reason != want || len(s.uses) != 2-count {
			t.Errorf("%d: %s %s, %d uses", count, end.Reason, end.Detail, len(s.uses))
		}
	}
	s := using(t, "composter[level=8]", some(1, "stick"))
	s.hasMade()
	s.fill()
	order, _ := makeOrder(s.Bot, "make", []string{"1", "bone", "meal"})
	if end := s.run(order.Run); end.Reason != routine.Refused || len(s.uses) > 0 {
		t.Errorf("bone meal: %s %s, %d uses", end.Reason, end.Detail, len(s.uses))
	}
	s = using(t, "campfire[lit=true]", some(3, "beef"))
	s.fill()
	if end := s.run(CookOnFire("cooked_beef", 2).Run); end.Reason != routine.Refused || len(s.uses) > 0 {
		t.Errorf("beef: %s %s, %d uses", end.Reason, end.Detail, len(s.uses))
	}
}

// Water from one place gets to more lava.
func TestCountsAllTheObsidian(t *testing.T) {
	s := using(t, "stone", some(1, "water_bucket"))
	lava := []geom.Cell{{X: 2}, {X: 3}, {X: 2, Z: 1}, {X: 3, Z: 1}}
	testworld.Put(s.Grid, besideBot, "air")
	for _, cell := range lava {
		testworld.Put(s.Grid, cell, "lava")
	}
	pours, water := s.pours("water"), geom.Cell{}
	s.answers = func(u used) []protocol.Event {
		if s.Inventory.Held().Name() == "bucket" {
			return []protocol.Event{s.bag(some(1, "water_bucket")), turns(water, "air")}
		}
		s.later[s.Ticks+5] = func() {
			for _, cell := range lava {
				testworld.Put(s.Grid, cell, "obsidian")
			}
		}
		hit, _ := s.Grid.Hit(s.Body.Eyes(), geom.Direction(s.Body.Yaw, s.Body.Pitch), 4.5, false)
		water = hit.Cell.Add(hit.Side)
		return pours(u)
	}
	order, problem := makeOrder(s.Bot, "make", []string{"3", "block:obsidian"})
	if problem != "" {
		t.Fatal(problem)
	}
	if end := s.run(order.Run); end.Reason != "" || len(s.uses) != 2 {
		t.Errorf("%s, %d uses", end.Detail, len(s.uses))
	}
}

// Bone meal without any effect ends before the whole stack is gone.
func TestStopsWhenNothingComesOfIt(t *testing.T) {
	s := using(t, "dirt", some(1, "bone_meal"))
	testworld.Put(s.Grid, besideBot.Offset(0, 1, 0), "oak_sapling")
	placesOf(s.Bot).hasMade(s.Bot, besideBot.Offset(0, 1, 0))
	s.Inventory.Slots[bot.FirstRowSlot] = some(64, "bone_meal")
	s.answers = func(u used) []protocol.Event {
		return []protocol.Event{s.is(u.cell), s.is(u.side()), inHandNow(some(s.Inventory.Held().Count-1, "bone_meal"))}
	}
	order, _ := makeOrder(s.Bot, "make", []string{"1", "block:oak_log"})
	if end := s.run(order.Run); end.Reason != routine.Refused || len(s.uses) != mostUsesInVain {
		t.Errorf("%s %s, %d uses", end.Reason, end.Detail, len(s.uses))
	}
}

// A composter with bad luck takes more than that, and each layer starts to count again.
func TestGoesOnWhileItGrows(t *testing.T) {
	s := using(t, "composter[level=4]", some(64, "wheat_seeds"))
	s.hasMade()
	s.answers = func(u used) []protocol.Event {
		level := s.Grid.At(u.cell)
		if u.number%(mostUsesInVain-10) == mostUsesInVain-11 {
			level = level.With("level", string(level.Property("level")[0]+1))
		}
		if level.Property("level") == "7" {
			level = level.With("level", "8")
		}
		return []protocol.Event{changed(u.cell, level.ID), s.is(u.side()), inHandNow(some(s.Inventory.Held().Count-1, "wheat_seeds"))}
	}
	order, _ := makeOrder(s.Bot, "make", []string{"1", "block:composter{level=8}"})
	if end := s.run(order.Run); end.Reason != "" || len(s.uses) != 3*(mostUsesInVain-10) {
		t.Errorf("%s, %d uses", end.Detail, len(s.uses))
	}
}
