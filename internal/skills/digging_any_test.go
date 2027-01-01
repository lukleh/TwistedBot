package skills

import (
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// digsFor is an open place with these blocks, and what the bot has. All that is there by nature but for what is under it.
func digsFor(t *testing.T, has []protocol.Stack, there map[geom.Cell]string) *recorded {
	s := using(t, "air", protocol.Stack{})
	s.knowsTools()
	copy(s.Inventory.Slots[bot.FirstRowSlot:], has)
	for cell, block := range there {
		testworld.Put(s.Grid, cell, block)
	}
	return s
}

func (s *recorded) names() (out []string) {
	for _, d := range s.dug {
		out = append(out, d.with)
	}
	return out
}

// One of four tufts gives seeds, and the bot goes on until it has two. The number of tufts is enough for that, or not.
func TestDigsUntilItHasLuck(t *testing.T) {
	for tufts, want := range map[int]routine.Reason{12: "", 6: routine.NotFound} {
		there := map[geom.Cell]string{}
		for i := range tufts {
			there[geom.Cell{X: 3 + i%4, Y: 1, Z: i / 4}] = "short_grass"
		}
		s := digsFor(t, []protocol.Stack{some(1, "shears")}, there) // with these the grass itself would fall
		s.lets = func(_ *blocks.State, with protocol.Stack) []protocol.Stack {
			if with.Name() == "shears" {
				return []protocol.Stack{some(1, "short_grass")}
			}
			if len(s.dug)%4 == 0 {
				return []protocol.Stack{some(1, "wheat_seeds")}
			}
			return nil
		}
		end := s.run(Get("wheat_seeds", 2).Run)
		if end.Reason != want || want == "" && (s.held("wheat_seeds") != 2 || len(s.dug) != 8) || want != "" && len(s.dug) != tufts {
			t.Errorf("%d tufts: %q %s, %d seeds, dug with %v", tufts, end.Reason, end.Detail, s.held("wheat_seeds"), s.names())
		}
	}
}

// [the loot table of wheat: age 7] The field is its own, else it would take nothing.
func TestTakesOnlyWhatIsRipe(t *testing.T) {
	ripe, green := geom.Cell{X: 5, Y: 1}, geom.Cell{X: 4, Y: 1}
	for _, isOwn := range []bool{true, false} {
		s := digsFor(t, nil, map[geom.Cell]string{ripe: "wheat[age=7]", green: "wheat[age=6]",
			ripe.Offset(0, -1, 0): "farmland", green.Offset(0, -1, 0): "farmland"})
		if isOwn {
			placesOf(s.Bot).hasMade(s.Bot, ripe.Offset(0, -1, 0))
			placesOf(s.Bot).hasMade(s.Bot, green.Offset(0, -1, 0))
		}
		s.lets = func(*blocks.State, protocol.Stack) []protocol.Stack { return []protocol.Stack{some(1, "wheat")} }
		end := s.run(Get("wheat", 2).Run)
		if isOwn && (len(s.dug) != 1 || s.dug[0].cell != ripe || s.held("wheat") != 1) || !isOwn && len(s.dug) > 0 || end.Reason != routine.NotFound {
			t.Errorf("own %v: %q %s, dug %v", isOwn, end.Reason, end.Detail, s.dug)
		}
		if !isOwn && !strings.Contains(end.Detail, "somebody has built") {
			t.Error(end.Detail)
		}
	}
}

func TestDigsWithWhatGetsIt(t *testing.T) {
	at := geom.Cell{X: 4, Y: 1}
	for _, c := range []struct {
		block, item string
		has         []protocol.Stack
		with        string // that it was dug with, empty when it was not
		reason      routine.Reason
	}{
		{"sweet_berry_bush[age=3]", "sweet_berries", nil, "air", ""}, // it hurts as long as it is there
		{"ice", "ice", []protocol.Stack{some(1, "diamond_pickaxe")}, "", routine.Missing},
		{"ice", "ice", []protocol.Stack{some(1, "diamond_pickaxe"), silky("wooden_shovel")}, "wooden_shovel", ""},
		{"bee_nest", "bee_nest", []protocol.Stack{some(1, "iron_axe")}, "", routine.Missing},
		{"oak_leaves[persistent=false,distance=2]", "oak_leaves", []protocol.Stack{some(1, "iron_hoe"), some(1, "shears")}, "shears", ""},
		{"oak_leaves[persistent=false,distance=2]", "stick", []protocol.Stack{some(1, "shears"), some(1, "iron_hoe")}, "iron_hoe", ""},
		{"oak_leaves[persistent=true]", "stick", []protocol.Stack{some(1, "iron_hoe")}, "", routine.NotFound}, // a hedge
		{"poppy", "poppy", nil, "", routine.NotFound},                                                         // beside a house, see below
		{"glowstone", "glowstone_dust", nil, "air", ""},
		{"obsidian", "obsidian", []protocol.Stack{some(1, "iron_pickaxe")}, "", routine.Missing},
	} {
		s := digsFor(t, c.has, map[geom.Cell]string{at: c.block})
		if c.block == "poppy" {
			testworld.Put(s.Grid, at.Offset(1, 0, 0), "oak_planks")
		}
		s.lets = func(*blocks.State, protocol.Stack) []protocol.Stack { return []protocol.Stack{some(1, c.item)} }
		end := s.run(Get(c.item, 1).Run)
		with := ""
		if len(s.dug) > 0 {
			with = s.dug[0].with
		}
		if end.Reason != c.reason || with != c.with && !(c.with == "air" && len(s.dug) == 1) {
			t.Errorf("%s of %s: %q %s, dug with %q", c.item, c.block, end.Reason, end.Detail, with)
		}
	}
}

// Carrots fall out of young plants too, one of each, and the bot leaves them: they are nearer here. [the waits of package
// know: what grows to which age]
func TestLeavesYoungPlants(t *testing.T) {
	for _, c := range []struct{ item, young, ripe, ground string }{
		{"carrot", "carrots[age=1]", "carrots[age=7]", "farmland"}, {"potato", "potatoes[age=6]", "potatoes[age=7]", "farmland"},
		{"wheat_seeds", "wheat[age=1]", "wheat[age=7]", "farmland"}, {"beetroot_seeds", "beetroots[age=2]", "beetroots[age=3]", "farmland"},
		{"nether_wart", "nether_wart[age=2]", "nether_wart[age=3]", "soul_sand"}, {"melon_seeds", "melon_stem[age=6]", "melon_stem[age=7]", "farmland"},
	} {
		there := map[geom.Cell]string{}
		for x, plant := range map[int]string{3: c.young, 4: c.young, 5: c.ripe, 6: c.ripe} {
			there[geom.Cell{X: x, Y: 1}], there[geom.Cell{X: x}] = plant, c.ground
		}
		s := digsFor(t, nil, there)
		for x := 3; x < 7; x++ {
			placesOf(s.Bot).hasMade(s.Bot, geom.Cell{X: x})
		}
		s.lets = func(*blocks.State, protocol.Stack) []protocol.Stack { return []protocol.Stack{some(2, c.item)} }
		if end := s.run(Get(c.item, 4).Run); end.Reason != "" || len(s.dug) != 2 || s.dug[0].cell.X < 5 || s.dug[1].cell.X < 5 {
			t.Errorf("%s: %q %s, dug %v", c.item, end.Reason, end.Detail, s.dug)
		}
		if end := s.run(Get(c.item, 9).Run); end.Reason != routine.NoPath || !strings.Contains(end.Detail, "not ripe yet") || len(s.dug) != 2 {
			t.Errorf("%s: %q %s, dug %v", c.item, end.Reason, end.Detail, s.dug)
		}
	}
}

// The lowest part grows again, also when it is all that is left. What does not get higher is taken.
func TestLeavesTheRootOfACane(t *testing.T) {
	root := geom.Cell{X: 4, Y: 1}
	for _, c := range []struct {
		item   string
		blocks []string // from below
		dug    int
	}{
		{"sugar_cane", []string{"sugar_cane", "sugar_cane", "sugar_cane"}, 1}, {"sugar_cane", []string{"sugar_cane"}, 0},
		{"cactus", []string{"cactus", "cactus"}, 1}, {"bamboo", []string{"bamboo", "bamboo"}, 1},
		{"twisting_vines", []string{"twisting_vines_plant", "twisting_vines"}, 1}, {"brown_mushroom", []string{"brown_mushroom"}, 1},
	} {
		there := map[geom.Cell]string{}
		for y, block := range c.blocks {
			there[root.Offset(0, y, 0)] = block
		}
		s := digsFor(t, nil, there)
		s.lets = func(*blocks.State, protocol.Stack) []protocol.Stack { // what is above falls too
			for y := s.dug[0].cell.Y; y <= len(c.blocks); y++ {
				testworld.Put(s.Grid, root.Offset(0, y-1, 0), "air")
			}
			return []protocol.Stack{some(1, c.item)}
		}
		end := s.run(Get(c.item, 5).Run)
		if hasRoot := s.Grid.At(root).Name == c.blocks[0]; len(s.dug) != c.dug || hasRoot == (c.item == "brown_mushroom") || end.Reason == "" {
			t.Errorf("%v: %q %s, dug %v", c.blocks, end.Reason, end.Detail, s.dug)
		} else if strings.Contains(end.Detail, "hole") || hasRoot && !strings.Contains(end.Detail, "the lowest part stays") {
			t.Error(end.Detail)
		}
	}
}

// Nobody sees what is below a block in the ground. When the first one falls into a hole there, the bot leaves the others
// beside it, and not one that lies somewhere else.
func TestDoesNotLoseMoreInTheSameHole(t *testing.T) {
	far := geom.Cell{X: -8}
	there := map[geom.Cell]string{far: "glowstone", far.Offset(0, -1, 0): "stone"}
	for x := 3; x < 6; x++ {
		there[geom.Cell{X: x}] = "glowstone"
	}
	s := digsFor(t, nil, there)
	for x := 3; x < 6; x++ {
		s.Grid.Change(geom.Cell{X: x, Y: -1}, blocks.UnseenID)
	}
	s.lets = func(*blocks.State, protocol.Stack) []protocol.Stack {
		if last := s.dug[len(s.dug)-1].cell; last != far {
			testworld.Put(s.Grid, last.Offset(0, -1, 0), "lava")
			return nil
		}
		return []protocol.Stack{some(3, "glowstone_dust")}
	}
	if end := s.run(Get("glowstone_dust", 6).Run); len(s.dug) != 2 || s.dug[1].cell != far || !strings.Contains(end.Detail, "hole") {
		t.Errorf("%q %s, dug %v", end.Reason, end.Detail, s.dug)
	}
}

// A pad lies on water, and what falls there swims. From the shore the bot gets it, and not out in the lake.
func TestTakesAPadFromTheShore(t *testing.T) {
	for x, takes := range map[int]bool{3: true, 5: false} {
		at := geom.Cell{X: x, Y: 1}
		there := map[geom.Cell]string{at: "lily_pad"}
		for lx := 3; lx < 8; lx++ {
			for z := -3; z <= 3; z++ {
				there[geom.Cell{X: lx, Z: z}] = "water"
			}
		}
		s := digsFor(t, nil, there)
		s.lets = func(*blocks.State, protocol.Stack) []protocol.Stack { return []protocol.Stack{some(1, "lily_pad")} }
		if end := s.run(Get("lily_pad", 1).Run); (end.Reason == "") != takes || (len(s.dug) == 1) != takes {
			t.Errorf("at %v: %q %s, dug %v", at, end.Reason, end.Detail, s.dug)
		}
	}
}

// What has code of its own is not got out of the blocks that this code does not look for.
func TestCanDigOnlyWhatItLooksFor(t *testing.T) {
	for _, c := range []struct {
		item, block string
		can         bool
	}{
		{"dirt", "grass_block", true}, {"dirt", "podzol", false}, {"white_wool", "white_wool", false}, {"redstone", "redstone_wire", false},
		{"redstone", "redstone_ore", true}, {"cobblestone", "cobblestone", false}, {"cobblestone", "stone", true}, {"podzol", "podzol", true},
		{"oak_log", "oak_log", true}, {"carrot", "carrots{age=7}", true}, {"carrot", "carrots", false}, {"stripped_oak_log", "stripped_oak_log", true},
	} {
		isThere := false
		for _, w := range know.To(named("item:" + c.item)) {
			if fallsOut(w) && slices.Contains(dugBlocks(w), c.block) {
				isThere = true
				if Can(w) != c.can && len(dugBlocks(w)) == 1 {
					t.Errorf("%s out of %s: %v", c.item, c.block, !c.can)
				}
			}
		}
		if !isThere {
			t.Errorf("%s does not fall out of %s", c.item, c.block)
		}
	}
}

// What would fall on it, flow in, or what falls into lava, is left.
func TestLeavesWhatIsNotSafeToDig(t *testing.T) {
	at := geom.Cell{X: 4, Y: 1}
	for what, c := range map[string]struct {
		beside geom.Cell
		block  string
		takes  bool
	}{"nothing": {at, "glowstone", true}, "gravel over it": {at.Offset(0, 1, 0), "gravel", false}, "lava beside it": {at.Offset(0, 0, 1), "lava", false},
		"water over it": {at.Offset(0, 1, 0), "water", false}, "lava below": {at.Offset(0, -1, 0), "lava", false}} {
		s := digsFor(t, nil, map[geom.Cell]string{at: "glowstone", c.beside: c.block})
		s.lets = func(*blocks.State, protocol.Stack) []protocol.Stack {
			return []protocol.Stack{some(3, "glowstone_dust")}
		}
		end := s.run(Get("glowstone_dust", 3).Run)
		if (len(s.dug) == 1) != c.takes || (end.Reason == "") != c.takes {
			t.Errorf("%s: %q %s, dug %v", what, end.Reason, end.Detail, s.dug)
		}
	}
}

// Tall grass goes as a whole, whichever half is dug.
func TestTakesATallPlantByItsLowerHalf(t *testing.T) {
	for plant, item := range map[string]string{"peony": "peony", "tall_grass": "wheat_seeds"} {
		there := map[geom.Cell]string{}
		for x := 3; x < 6; x++ {
			there[geom.Cell{X: x, Y: 1}], there[geom.Cell{X: x, Y: 2}] = plant+"[half=lower]", plant+"[half=upper]"
		}
		s := digsFor(t, nil, there)
		s.lets = func(*blocks.State, protocol.Stack) []protocol.Stack { return []protocol.Stack{some(1, item)} }
		end := s.run(Get(item, 3).Run)
		if end.Reason != "" || slices.ContainsFunc(s.dug, func(d dugBlock) bool { return d.cell.Y != 1 }) {
			t.Errorf("%s: %q %s, dug %v", plant, end.Reason, end.Detail, s.dug)
		}
	}
}

// A piece that it did not get because something was in the way still lies there. It is the last one, and the bot has to
// try it again before it says that there are no more.
func TestTriesThePieceAgainThatItMissed(t *testing.T) {
	s := digsFor(t, nil, map[geom.Cell]string{{X: 6, Y: 1}: "poppy"})
	s.lets = func(*blocks.State, protocol.Stack) []protocol.Stack {
		s.Apply(s.falls(some(1, "poppy"), geom.Cell{X: 6, Y: 1})...)
		get := s.later[s.Ticks+15]
		delete(s.later, s.Ticks+15)
		s.later[s.Ticks+tryAgainTicks+50] = get
		for _, e := range s.Entities.All() {
			giveUpDrop(s.Bot, e, &routine.Failed{Reason: routine.Moved})
		}
		return nil
	}
	if end := s.run(Get("poppy", 1).Run); end.Reason != "" || s.held("poppy") != 1 {
		t.Errorf("%q %s", end.Reason, end.Detail)
	}
}

// As of obsidian that was lava: nobody has seen the ground below it.
func TestDigsWhatLiesOnUnseenGround(t *testing.T) {
	at := geom.Cell{X: 4}
	s := digsFor(t, nil, map[geom.Cell]string{at: "glowstone"})
	s.Grid.Change(at.Offset(0, -1, 0), blocks.UnseenID)
	s.lets = func(*blocks.State, protocol.Stack) []protocol.Stack {
		return []protocol.Stack{some(3, "glowstone_dust")}
	}
	if end := s.run(Get("glowstone_dust", 3).Run); end.Reason != "" {
		t.Errorf("%q %s", end.Reason, end.Detail)
	}
}

// The edge of the hole hides what has fallen into it. The bot goes there, and only then it knows.
func TestLooksIntoTheHole(t *testing.T) {
	at := geom.Cell{X: 4}
	for _, isSeen := range []bool{true, false} {
		s := digsFor(t, nil, map[geom.Cell]string{at: "glowstone", at.Offset(0, -1, 0): "stone", at.Offset(0, -2, 0): "stone"})
		if !isSeen { // the edge can hide the ground too
			s.Grid.Change(at.Offset(0, -1, 0), blocks.UnseenID)
		}
		var take func()
		take = func() {
			if s.Body.Position.Distance(middle(at)) < 1.8 {
				testworld.Put(s.Grid, at.Offset(0, -1, 0), "stone") // from the edge it sees that
			}
			if s.Body.Position.Distance(middle(at)) > 0.6 { // it lies in the corner below the edge
				s.later[s.Ticks+1] = take
				return
			}
			for range 3 {
				s.gets("glowstone_dust")
			}
		}
		s.lets = func(*blocks.State, protocol.Stack) []protocol.Stack { s.later[s.Ticks+10] = take; return nil }
		if end := s.run(Get("glowstone_dust", 3).Run); end.Reason != "" {
			t.Errorf("the ground is seen %v: %q %s", isSeen, end.Reason, end.Detail)
		}
	}
}
