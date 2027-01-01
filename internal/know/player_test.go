package know

import (
	"context"
	"slices"
	"testing"
	"time"
)

// What a player knows about well known things. Written down from the rules of the game, and not from what the program says.
func TestWhatPlayersKnow(t *testing.T) {
	check(t, []known{
		// wood and tools
		{"item:oak_planks", "craft", []string{"item:oak_log"}, 4},
		{"item:stick", "craft", []string{"item:oak_planks"}, 4},
		{"item:crafting_table", "craft", []string{"item:birch_planks"}, 1},
		{"item:chest", "craft", []string{"item:oak_planks", "block:crafting_table"}, 1},
		{"item:torch", "craft", []string{"item:coal", "item:stick"}, 4},
		{"item:torch", "craft", []string{"item:charcoal", "item:stick"}, 4},
		{"item:charcoal", "smelt", []string{"item:oak_log", "block:furnace"}, 1},
		{"item:glass", "smelt", []string{"item:sand", "block:furnace"}, 1},
		{"item:shears", "craft", []string{"item:iron_ingot"}, 1},
		{"item:flint", "dig", []string{"block:gravel"}, 0.1},
		// animals and plants
		{"item:white_wool", "shear", []string{"mob:sheep{color=white}", "item:shears"}, 2},
		{"item:leather", "kill", []string{"mob:cow"}, 1},
		{"item:milk_bucket", "use on mob", []string{"item:bucket", "mob:cow"}, 1},
		{"item:egg", "wait", []string{"mob:chicken{variant=temperate}"}, 1},
		{"item:wheat_seeds", "dig", []string{"block:short_grass"}, 0.125},
		{"item:bread", "craft", []string{"item:wheat"}, 1},
		{"item:bone_meal", "craft", []string{"item:bone"}, 3},
		{"mob:cow", "breed", []string{"item:wheat"}, 1},
		{"mob:wolf{tame}", "tame", []string{"mob:wolf", "item:bone"}, 1},
		// monsters
		{"item:gunpowder", "kill", []string{"mob:creeper"}, 1},
		{"item:ender_pearl", "kill", []string{"mob:enderman"}, 0.5},
		{"item:blaze_rod", "kill", []string{"mob:blaze"}, 0.5},
		{"item:totem_of_undying", "kill", []string{"mob:evoker"}, 1},
		{"item:wither_skeleton_skull", "kill", []string{"mob:wither_skeleton"}, 0.025},
		{"item:nether_star", "kill", []string{"mob:wither"}, 1},
		{"mob:wither", "build mob", []string{"item:wither_skeleton_skull", "block:soul_sand"}, 1},
		// water, lava, portals
		{"block:obsidian", "use on block", []string{"block:lava", "item:water_bucket"}, 1},
		{"place:the_nether", "enter portal", []string{"item:obsidian", "item:flint_and_steel"}, 1},
		{"place:the_end", "enter portal", []string{"item:ender_eye", "place:stronghold"}, 1},
		// magic
		{"item:ender_eye", "craft", []string{"item:ender_pearl", "item:blaze_powder"}, 1},
		{"item:enchanting_table", "craft", []string{"item:book", "item:diamond", "item:obsidian"}, 1},
		{"item:beacon", "craft", []string{"item:glass", "item:nether_star", "item:obsidian"}, 1},
		{"item:golden_apple", "craft", []string{"item:apple", "item:gold_ingot"}, 1},
		{"item:potion{fire_resistance}", "brew", []string{"item:potion{awkward}", "item:magma_cream", "item:blaze_powder"}, 3},
		{"item:potion{awkward}", "brew", []string{"item:potion{water}", "item:nether_wart", "block:brewing_stand"}, 3},
		{"effect:fire_resistance", "drink", []string{"item:potion{fire_resistance}"}, 1},
		// far places
		{"item:elytra", "open", []string{"place:end_city"}, 1},
		{"item:netherite_ingot", "craft", []string{"item:netherite_scrap", "item:gold_ingot"}, 1},
		{"item:netherite_scrap", "smelt", []string{"item:ancient_debris"}, 1},
		{"item:netherite_sword", "smith", []string{"item:diamond_sword", "item:netherite_ingot", "item:netherite_upgrade_smithing_template"}, 1},
		{"item:conduit", "craft", []string{"item:heart_of_the_sea", "item:nautilus_shell"}, 1},
		{"item:sponge", "smelt", []string{"item:wet_sponge"}, 1},
		{"item:shulker_shell", "kill", []string{"mob:shulker"}, 0.5},
	})
	if w := waysBy(t, "mob:cow", "breed"); len(w) != 1 || w[0].Itself != 2 {
		t.Errorf("two cows have to be there before there is a calf: %v", w)
	}
}

// Which pickaxe a block needs so that something falls out.
func TestWhichPickaxe(t *testing.T) {
	all := []string{"wooden", "golden", "stone", "copper", "iron", "diamond", "netherite"}
	for block, first := range map[string]int{"coal_ore": 0, "stone": 0, "netherrack": 0, "iron_ore": 2, "copper_ore": 2, "lapis_ore": 2,
		"gold_ore": 4, "diamond_ore": 4, "redstone_ore": 4, "emerald_ore": 4, "obsidian": 5, "ancient_debris": 5} {
		for i, kind := range all {
			tool := thing(t, "item:"+kind+"_pickaxe")
			works := slices.ContainsFunc(For(thing(t, "block:"+block)), func(w *Way) bool {
				n := needs(w, "item:"+kind+"_pickaxe")
				return w.Action.String() == "dig" && n != nil && slices.Contains(n.Of, tool)
			})
			if works != (i >= first) {
				t.Errorf("%s with a %s pickaxe: %v", block, kind, works)
			}
		}
	}
}

// How long the search may take. The bot thinks about more than one wish in a second.
func TestPlansAreQuick(t *testing.T) {
	for _, name := range []string{"item:stone_pickaxe", "item:iron_pickaxe", "item:bread", "item:white_bed", "item:beacon", "item:elytra"} {
		wish := []Need{{Of: []Thing{thing(t, name)}, Count: 1}}
		fastest := time.Hour // of some: other programs may be at work
		for range 5 {
			begin := time.Now()
			Find(context.Background(), nil, wish)
			fastest = min(fastest, time.Since(begin))
		}
		t.Logf("%s: %v", name, fastest)
		if fastest > slower*time.Second {
			t.Errorf("a plan for %s takes %v", name, fastest)
		}
	}
}
