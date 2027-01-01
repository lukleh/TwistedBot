package know

import (
	"math"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 0.0005 }

// The tables worked out by hand, without fortune and looting.
func TestLoot(t *testing.T) {
	for _, c := range []struct {
		from, by, item string
		mean, chance   float64
	}{
		{"block:gravel", "dig", "item:flint", 0.1, 0.1},
		{"block:gravel", "dig", "item:gravel", 0.9, 0.9},
		{"mob:zombie", "kill", "item:rotten_flesh", 1, 2.0 / 3},                       // none, one or two
		{"mob:blaze", "kill", "item:blaze_rod", 0.5, 0.5},                             // none or one
		{"block:wheat{age=7}", "dig", "item:wheat_seeds", 1 + 3*0.5714286, 1},         // one, and three times 4/7
		{"block:oak_leaves", "dig", "item:stick", 0.02 * 1.5, 0.02},                   // one or two of them in 2 %
		{"block:oak_leaves", "dig", "item:apple", 0.005, 0.005},                       //
		{"mob:wither_skeleton", "kill", "item:wither_skeleton_skull", 0.025, 0.025},   //
		{"block:amethyst_cluster", "dig", "item:amethyst_shard", 4, 1},                // with a pickaxe
		{"item:gold_ingot", "barter", "item:ender_pearl", 10.0 / 469 * 3, 10.0 / 469}, // two to four, weight 10 of 469
		{"block:glow_lichen", "dig", "item:glow_lichen", 1, 1},                        // on one side
		{"mob:magma_cube", "lure", "item:pearlescent_froglight", 1, 1},                // the frog does it
		{"loot:chests/buried_treasure", "open", "item:heart_of_the_sea", 1, 1},        // always one
		{"loot:chests/simple_dungeon", "open", "item:saddle", 0, 0},                   // no longer in this version
	} {
		found := false
		for _, w := range To(thing(t, c.item)) {
			if g := gift(w, c.item); w.Action.String() == c.by && needs(w, c.from) != nil && near(g.Mean, c.mean) && near(g.Chance, c.chance) {
				found = true
			}
		}
		if found != (c.mean > 0) {
			t.Errorf("%s of %s: %v wanted with the chance %v; there are %v", c.item, c.from, c.mean, c.chance, To(thing(t, c.item)))
		}
	}
}

// digWith is the time for one block with a tool, 0 when it gets nothing with it.
func digWith(t *testing.T, item, block, tool string) float64 {
	t.Helper()
	for _, w := range waysBy(t, item, "dig") {
		if needs(w, block) == nil {
			continue
		}
		if n := needs(w, tool); n != nil {
			for i, x := range n.Of {
				if x.String() == tool {
					return n.Work[i]
				}
			}
		}
	}
	return 0
}

// The times are those that players know: 1.15 seconds for stone with a wooden pickaxe, and so on. Eight ticks to go on.
func TestDigging(t *testing.T) {
	for _, c := range []struct {
		item, block, tool string
		ticks             float64
	}{
		{"item:cobblestone", "block:stone", "item:wooden_pickaxe", 23}, {"item:cobblestone", "block:stone", "item:stone_pickaxe", 12},
		{"item:cobblestone", "block:stone", "item:iron_pickaxe", 8}, {"item:oak_log", "block:oak_log", "other:hand", 60},
		{"item:oak_log", "block:oak_log", "item:iron_axe", 10}, {"item:dirt", "block:dirt", "other:hand", 15},
		{"item:obsidian", "block:obsidian", "item:diamond_pickaxe", 188},
	} {
		if got := digWith(t, c.item, c.block, c.tool); got != c.ticks+8 {
			t.Errorf("%s with %s takes %v ticks, not %v", c.block, c.tool, got, c.ticks+8)
		}
	}
	for _, c := range [][3]string{
		{"item:cobblestone", "block:stone", "other:hand"}, {"item:diamond", "block:diamond_ore", "item:stone_pickaxe"},
		{"item:obsidian", "block:obsidian", "item:iron_pickaxe"}, {"item:stone", "block:stone", "item:iron_pickaxe"},
		{"item:cobweb", "block:cobweb", "item:iron_sword"}, {"item:spawner", "block:spawner", "item:netherite_pickaxe"},
	} {
		if got := digWith(t, c[0], c[1], c[2]); got != 0 {
			t.Errorf("%s gives %s with %s", c[1], c[0], c[2])
		}
	}
	if digWith(t, "item:stone", "block:stone", "item:iron_pickaxe{silk_touch}") == 0 {
		t.Error("silk touch does not keep the stone")
	}
	if digWith(t, "item:cobweb", "block:cobweb", "item:shears") == 0 {
		t.Error("shears do not keep a cobweb")
	}
}

// Better weapons are quicker, and with an iron sword a zombie is dead after four blows: 6 damage each less its armour.
func TestFighting(t *testing.T) {
	var work = map[string]float64{}
	n := needs(waysBy(t, "item:rotten_flesh", "kill")[0], "other:hand")
	for i, x := range n.Of {
		work[x.String()] = n.Work[i]
	}
	if !(work["item:diamond_sword"] <= work["item:iron_sword"] && work["item:iron_sword"] < work["item:wooden_sword"] &&
		work["item:wooden_sword"] < work["other:hand"]) {
		t.Errorf("the times to kill are %v", work)
	}
}
