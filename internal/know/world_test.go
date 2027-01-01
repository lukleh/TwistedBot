package know

import (
	"slices"
	"strings"
	"testing"
)

// from are the names of all needs of the way.
func from(w *Way) (out []string) {
	for _, n := range w.Needs {
		for _, t := range n.Of {
			out = append(out, t.String())
		}
	}
	return out
}

func TestPlaces(t *testing.T) {
	places := 0
	for _, name := range Things() {
		if !strings.HasPrefix(name, "place:") || name == "place:the_void" {
			continue
		}
		places++
		if len(To(thing(t, name))) == 0 {
			t.Errorf("no way to %s", name)
		}
	}
	// 3 dimensions, one of which is a biome too; the outer End; 66 more biomes; 52 structures; 9 sets of more than one.
	if places < 3+1+66+52 {
		t.Errorf("only %d places", places)
	}
	for _, name := range []string{"overworld", "the_nether", "the_end", "plains", "crimson_forest", "end_highlands", "village_plains",
		"stronghold", "fortress", "end_city", "ancient_city", "villages"} {
		thing(t, "place:"+name)
	}
}

// Where things are, as a player knows it. These are the ones that a program that reads the data gets wrong first.
func TestWhereThingsAre(t *testing.T) {
	for _, c := range []struct{ item, by, from string }{
		{"item:flow_pottery_sherd", "dig", "block:decorated_pot{flow_pottery_sherd}"},
		{"block:decorated_pot{flow_pottery_sherd}", "find", "place:trial_chambers"},
		{"item:elytra", "open", "place:end_city"},
		{"block:tube_coral", "find", "place:overworld"},
		{"block:tube_coral_block", "find", "place:overworld"},
		{"block:wither_rose", "plant", "item:wither_rose"},
		{"mob:shulker", "find", "place:end_city"},
		{"mob:blaze", "find", "place:fortress"},
		{"mob:elder_guardian", "find", "place:monument"},
		{"mob:evoker", "find", "place:mansion"},
		{"mob:villager", "find", "place:villages"},
		{"mob:creeper", "find", "other:dark"},
		{"mob:drowned", "find", "place:overworld"},
		{"loot:chests/ancient_city", "find", "place:ancient_city"},
		{"loot:chests/nether_bridge", "find", "place:fortress"},
		{"loot:chests/trial_chambers/reward_ominous", "find", "item:ominous_trial_key"},
		{"loot:archaeology/ocean_ruin_warm", "find", "place:ocean_ruin_warm"},
		{"block:nether_wart", "find", "place:fortress"},
		{"block:brewing_stand", "find", "place:village_plains"},
		{"block:chorus_flower", "find", "place:outer_end"},
		{"block:ancient_debris", "mine", "place:the_nether"},
		{"block:wheat{age=7}", "find", "place:village_plains"},
		{"block:wheat", "plant", "block:farmland"},
		{"block:farmland", "use on block", "item:wooden_hoe"},
		{"block:potted_fern", "use on block", "item:fern"},
		{"block:cocoa", "plant", "block:jungle_log"},
	} {
		if !slices.ContainsFunc(waysBy(t, c.item, c.by), func(w *Way) bool { return slices.Contains(from(w), c.from) }) {
			t.Errorf("%s: no way to %s that needs %s", c.item, c.by, c.from)
		}
	}
	for _, c := range [][2]string{ // and where they are not
		{"loot:archaeology/ocean_ruin_warm", "place:ocean_ruin_cold"}, {"block:ice", "place:monument"},
		{"block:diamond_ore", "place:the_nether"}, {"mob:creeper", "place:the_nether"},
	} {
		for _, w := range To(thing(t, c[0])) {
			if slices.Contains(from(w), c[1]) {
				t.Errorf("%s is not in %s: %v", c[0], c[1], w)
			}
		}
	}
	for _, name := range []string{"block:petrified_oak_slab", "block:player_head", "block:structure_void"} {
		if ways := waysBy(t, name, "find"); len(ways) != 0 {
			t.Errorf("nothing places %s, but %v", name, ways)
		}
	}
}

func cheapest(t *testing.T, name string) float64 {
	t.Helper()
	least := 1e9
	for _, by := range []string{"find", "mine"} {
		for _, w := range waysBy(t, name, by) {
			if slices.Contains(from(w), "place:overworld") {
				least = min(least, w.Once+w.Ticks)
			}
		}
	}
	return least
}

// What is rare takes longer. A block of raw iron is in few veins, and diamonds are deep.
func TestRareThingsTakeLonger(t *testing.T) {
	order := []string{"block:stone", "block:iron_ore", "block:diamond_ore"}
	for i := range order[1:] {
		if a, b := cheapest(t, order[i]), cheapest(t, order[i+1]); a >= b {
			t.Errorf("%s takes %v and %s %v", order[i], a, order[i+1], b)
		}
	}
	if a, b := cheapest(t, "block:iron_ore"), cheapest(t, "block:raw_iron_block"); a*100 > b {
		t.Errorf("iron ore takes %v and a block of raw iron %v", a, b)
	}
	if a, b := cheapest(t, "block:oak_log"), cheapest(t, "place:village_plains"); a >= b {
		t.Errorf("a tree takes %v and a village %v", a, b)
	}
}
