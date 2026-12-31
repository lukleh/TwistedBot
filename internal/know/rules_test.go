package know

import (
	"context"
	"slices"
	"testing"
)

type known struct {
	name, by string
	from     []string // all of these are needed
	mean     float64
}

// check looks for a way that gives so many of the thing and needs at least all of those things.
func check(t *testing.T, all []known) {
	t.Helper()
	for _, c := range all {
		id := thing(t, c.name)
		if !slices.ContainsFunc(waysBy(t, c.name, c.by), func(w *Way) bool {
			for _, name := range c.from {
				if !slices.Contains(from(w), name) {
					return false
				}
			}
			return slices.ContainsFunc(w.Gives, func(g Gift) bool { return g.Thing == id && g.Mean == c.mean })
		}) {
			t.Errorf("%s: no way to %s %v of it from %v", c.name, c.by, c.mean, c.from)
		}
	}
}

func TestLiquids(t *testing.T) {
	check(t, []known{
		{"item:water_bucket", "use on block", []string{"item:bucket", "block:water"}, 1},
		{"item:lava_bucket", "use on block", []string{"item:bucket", "block:lava_cauldron"}, 1},
		{"item:milk_bucket", "use on mob", []string{"item:bucket", "mob:goat"}, 1},
		{"item:axolotl_bucket", "use on mob", []string{"item:water_bucket", "mob:axolotl"}, 1},
		{"item:sulfur_cube_bucket", "use on mob", []string{"item:bucket", "mob:sulfur_cube"}, 1},
		{"item:potion{water}", "use on block", []string{"item:glass_bottle", "block:water"}, 1},
		{"item:dragon_breath", "use on mob", []string{"item:glass_bottle", "mob:ender_dragon"}, 1},
		{"item:honeycomb", "use on block", []string{"item:shears", "block:beehive{honey_level=5}"}, 3},
		{"item:honey_bottle", "use on block", []string{"item:glass_bottle", "block:bee_nest{honey_level=5}"}, 1},
		{"block:obsidian", "use on block", []string{"block:lava", "item:water_bucket"}, 1},
		{"block:lime_concrete", "place", []string{"item:lime_concrete_powder", "block:water"}, 1},
		{"block:mud", "use on block", []string{"item:potion{water}", "block:dirt"}, 1},
		{"block:clay", "wait", []string{"block:mud", "block:pointed_dripstone"}, 1},
		{"block:wet_sponge", "place", []string{"item:sponge", "block:water"}, 1},
		{"item:shulker_box", "use on block", []string{"item:red_shulker_box", "block:water_cauldron"}, 1},
	})
	// A bucket that is poured out is there again, and the one with milk is not a way to a cow.
	if w := waysBy(t, "block:lava", "use on block"); len(w) != 1 || !slices.ContainsFunc(w[0].Gives, func(g Gift) bool { return g.Thing.String() == "item:bucket" }) {
		t.Errorf("to pour out lava: %v", w)
	}
}

func TestPlants(t *testing.T) {
	check(t, []known{
		{"block:wheat{age=7}", "wait", []string{"block:wheat"}, 1},
		{"block:beetroots{age=3}", "use on block", []string{"block:beetroots", "item:bone_meal"}, 1},
		{"item:nether_wart", "dig", []string{"block:nether_wart{age=3}"}, 3},
		{"item:nether_wart", "dig", []string{"block:nether_wart"}, 1},
		{"item:cocoa_beans", "dig", []string{"block:cocoa{age=2}"}, 3},
		{"item:sweet_berries", "use on block", []string{"block:sweet_berry_bush{age=3}"}, 2.5},
		{"item:sweet_berries", "dig", []string{"block:sweet_berry_bush{age=3}"}, 2.5},
		{"item:pitcher_plant", "dig", []string{"block:pitcher_crop{age=4}"}, 1},
		{"item:glow_berries", "use on block", []string{"block:cave_vines{berries=true}"}, 1},
		{"block:pumpkin", "wait", []string{"block:pumpkin_stem{age=7}"}, 1},
		{"block:dark_oak_log", "wait", []string{"block:dark_oak_sapling"}, 24},
		{"block:hanging_roots", "use on block", []string{"block:rooted_dirt", "item:bone_meal"}, 1},
		{"block:dead_horn_coral_block", "wait", []string{"block:horn_coral_block"}, 1},
		{"block:oxidized_cut_copper_slab", "wait", []string{"block:weathered_cut_copper_slab"}, 1},
		{"block:amethyst_cluster", "wait", []string{"block:large_amethyst_bud", "block:budding_amethyst"}, 1},
		{"block:open_eyeblossom", "wait", []string{"block:closed_eyeblossom"}, 1},
		{"block:frosted_ice", "place", []string{"block:water", "enchantment:frost_walker"}, 1},
	})
	for _, name := range []string{"item:waxed_copper_block", "block:nether_wart{age=3}"} { // wax stays, and bone meal does nothing there
		for _, w := range append(waysBy(t, name, "wait"), waysBy(t, name, "use on block")...) {
			if slices.Contains(from(w), "item:bone_meal") || name == "item:waxed_copper_block" {
				t.Errorf("%s from %v", name, from(w))
			}
		}
	}
}

// Twenty plants beside each other are ripe at the same time, and a furnace takes one after the other.
func TestSideBySide(t *testing.T) {
	wheat := thing(t, "item:wheat")
	without := func(w *Way) bool { return w.Action.String() != "use on block" } // no bone meal
	for _, n := range []float64{1, 20} {
		now := &Now{Has: map[Thing]float64{thing(t, "block:wheat"): n, thing(t, "other:hand"): 1}, Can: without}
		plan, cannot := Find(context.Background(), now, []Need{{Of: []Thing{wheat}, Count: n}})
		if len(cannot) > 0 || len(plan.Steps) != 2 || plan.Steps[0].Wait != 28700 {
			t.Errorf("%v wheat: %v\n%v", n, cannot, plan)
		}
	}
}
