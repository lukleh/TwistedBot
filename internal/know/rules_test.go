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
func TestTheRest(t *testing.T) {
	check(t, []known{
		{"other:experience", "throw", []string{"item:experience_bottle"}, 7}, // three to eleven
		{"item:pumpkin_seeds", "use on block", []string{"block:pumpkin", "item:shears"}, 4},
		{"item:filled_map", "use item", []string{"item:map"}, 1},
		{"item:written_book", "use item", []string{"item:writable_book"}, 1},
		{"block:bubble_column", "place", []string{"item:soul_sand", "block:water"}, 1},
		{"block:nether_portal", "enter portal", []string{"item:obsidian", "item:flint_and_steel"}, 6},
		{"mob:ender_dragon", "use on block", []string{"item:end_crystal", "place:the_end"}, 1},
		{"effect:haste", "use on block", []string{"block:beacon", "item:iron_ingot", "block:diamond_block"}, 1},
		{"effect:conduit_power", "wait", []string{"block:conduit", "block:dark_prismarine", "block:water"}, 1},
		{"effect:trial_omen", "wait", []string{"effect:bad_omen", "place:trial_chambers"}, 1},
		{"loot:spawners/ominous/trial_chamber/key", "kill", []string{"effect:trial_omen", "place:trial_chambers"}, 0.3},
		{"loot:spawners/trial_chamber/key", "kill", []string{"place:trial_chambers"}, 0.5},
		{"item:suspicious_stew{night_vision}", "craft", []string{"item:bowl", "item:brown_mushroom", "item:poppy"}, 1},
		{"effect:night_vision", "eat", []string{"item:suspicious_stew{night_vision}"}, 1},
		{"block:infested_stone", "wait", []string{"mob:silverfish", "block:stone"}, 1},
		{"place:buried_treasure", "find", []string{"item:buried_treasure_map", "place:overworld"}, 1},
		{"place:mansion", "find", []string{"item:woodland_mansion_map"}, 1},
	})
	for name, layers := range map[string]float64{"effect:speed": 9, "effect:resistance": 34, "effect:strength": 83, "effect:regeneration": 164} {
		if w := waysBy(t, name, "use on block"); len(w) != 1 || needs(w[0], "block:iron_block").Count != layers {
			t.Errorf("a beacon for %s has to stand on %v blocks: %v", name, layers, w)
		}
	}
}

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

func TestMobs(t *testing.T) {
	check(t, []known{
		{"mob:wither", "build mob", []string{"item:wither_skeleton_skull", "block:soul_sand"}, 1},
		{"item:nether_star", "kill", []string{"mob:wither"}, 1},
		{"mob:iron_golem", "build mob", []string{"item:iron_block", "item:carved_pumpkin"}, 1},
		{"mob:cow", "breed", []string{"item:wheat"}, 1},
		{"mob:pig", "breed", []string{"item:carrot"}, 1},
		{"mob:mule", "breed", []string{"mob:horse{tame}", "mob:donkey{tame}", "item:golden_carrot"}, 1},
		{"item:sniffer_egg", "breed", []string{"mob:sniffer", "item:torchflower_seeds"}, 1},
		{"mob:cat{tame}", "tame", []string{"mob:cat", "item:cod"}, 1},
		{"mob:sheep{color=lime}", "use on mob", []string{"mob:sheep", "item:lime_dye"}, 1},
		{"item:lime_wool", "shear", []string{"mob:sheep{color=lime}", "item:shears"}, 2},
		{"item:goat_horn", "lure", []string{"mob:goat", "block:stone"}, 1},
		{"item:armadillo_scute", "use on mob", []string{"mob:armadillo", "item:brush"}, 1},
		{"item:phantom_membrane", "kill", []string{"mob:phantom"}, 0.5},
		{"mob:creeper{charged}", "throw", []string{"mob:creeper", "item:trident{channeling}", "other:thunder"}, 1},
		{"item:creeper_head", "lure", []string{"mob:creeper{charged}", "mob:creeper"}, 1},
		{"block:wither_rose", "lure", []string{"mob:wither"}, 1},
		{"mob:zoglin", "lure", []string{"mob:hoglin", "place:overworld"}, 1},
		{"mob:warden", "wait", []string{"block:sculk_shrieker", "place:ancient_city"}, 1},
		{"mob:happy_ghast", "wait", []string{"block:dried_ghast", "block:water"}, 1},
		{"mob:villager", "use on mob", []string{"mob:zombie_villager", "item:golden_apple", "item:splash_potion{weakness}"}, 1},
		{"item:pearlescent_froglight", "lure", []string{"mob:frog{variant=warm}"}, 1},
		{"effect:hero_of_the_village", "kill", []string{"other:raid"}, 1},
	})
	if ways := waysBy(t, "item:dragon_egg", "dig"); len(ways) > 0 { // it jumps away
		t.Errorf("a dragon egg by %v", ways)
	}
}

// To have young ones two old ones have to be there, and they stay.
func TestBreeding(t *testing.T) {
	cow, wheat := thing(t, "mob:cow"), thing(t, "item:wheat")
	plan, _ := Find(context.Background(), &Now{Has: map[Thing]float64{cow: 2, wheat: 20}, Can: func(w *Way) bool { return w.Action.String() == "breed" }},
		[]Need{{Of: []Thing{cow}, Count: 5}})
	if len(plan.Steps) != 1 || plan.Steps[0].Runs != 3 || len(plan.Steps[0].Picks) != 1 || plan.Steps[0].Picks[0].Count != 6 {
		t.Errorf("three young cows: %v", plan)
	}
	plan, cannot := Find(context.Background(), &Now{Has: map[Thing]float64{cow: 1, wheat: 20}, Can: func(w *Way) bool { return w.Action.String() == "breed" }},
		[]Need{{Of: []Thing{cow}, Count: 5}})
	if len(cannot) == 0 {
		t.Errorf("from one cow: %v", plan)
	}
}

// Time to wait has a price: who has the means does not stand there.
func TestDoesNotWaitForNothing(t *testing.T) {
	for _, c := range []struct {
		wish string
		has  []string
		not  string
	}{
		{"block:water_cauldron", []string{"block:cauldron", "item:water_bucket", "block:pointed_dripstone", "block:water"}, "wait"},
		{"block:wheat{age=7}", []string{"block:wheat", "item:bone_meal"}, "wait"},
	} {
		now := &Now{Has: map[Thing]float64{}}
		for _, name := range c.has {
			now.Has[thing(t, name)] = 20
		}
		plan, cannot := Find(context.Background(), now, []Need{{Of: []Thing{thing(t, c.wish)}, Count: 1}})
		if len(cannot) > 0 || len(plan.Steps) != 1 || plan.Steps[0].Way.Action.String() == c.not {
			t.Errorf("%s: %v\n%v", c.wish, cannot, plan)
		}
	}
}
