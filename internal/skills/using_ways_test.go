package skills

import (
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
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
