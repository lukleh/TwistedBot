package know

import (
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
