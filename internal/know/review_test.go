package know

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

// What a player knows of the places where things are, and of what it costs to go there. Each expectation here is a rule
// of the game, from the code of the server.

func condition(w *Way, kind string) *Condition {
	for i := range w.When {
		if w.When[i].Kind == kind {
			return &w.When[i]
		}
	}
	return nil
}

func only(w *Way, where string) bool { return slices.Contains(from(w), "place:"+where) }

// The height of an ore is the first thing that a player knows of it.
func TestHeights(t *testing.T) {
	for _, c := range []struct {
		name      string
		low, high float64 // the ore is nowhere else
		some      float64 // there it has to be looked for, among others
	}{
		{"block:deepslate_diamond_ore", -64, 16, -56},
		{"block:iron_ore", -64, 320, 16},
		{"block:lapis_ore", -64, 64, 8},
		{"block:ancient_debris", 8, 119, 16},
		{"block:coal_ore", 0, 320, 40},
	} {
		for _, by := range []string{"find", "mine"} {
			for _, w := range waysBy(t, c.name, by) {
				if !only(w, "overworld") && !only(w, "the_nether") {
					continue // in a structure
				}
				height := condition(w, "height")
				// whole layers of sixteen are counted, so it may be a layer too wide
				if height == nil || height.Low < c.low-16 || height.High > c.high+16 {
					t.Errorf("%s: it is from %v to %v, and not at %v", c.name, c.low, c.high, w)
				} else if by == "mine" && (c.some < height.Low || c.some > height.High) {
					t.Errorf("%s: there are many at %v, and it says %v", c.name, c.some, height)
				}
			}
		}
	}
	for i := range books().ways {
		if w := &books().ways[i]; w.Action.String() == "mine" && condition(w, "height") == nil {
			t.Errorf("nobody knows how deep to dig: %v", w)
		}
	}
	for name, highest := range map[string]float64{"trial_chambers": -20, "ancient_city": -27, "lush_caves": 64, "deep_dark": 0} {
		for _, w := range waysBy(t, "place:"+name, "find") {
			if height := condition(w, "height"); height == nil || height.High > highest {
				t.Errorf("%s is deep down: %v", name, w)
			}
		}
	}
}

// Who wants the ground of one land has to find this land first.
func TestGroundOfOneBiome(t *testing.T) {
	badlands := []string{"badlands", "eroded_badlands", "wooded_badlands"}
	for name, biomes := range map[string][]string{
		"block:red_sand": badlands, "block:terracotta": badlands, "block:yellow_terracotta": badlands,
		"block:mycelium": {"mushroom_fields"}, "block:sulfur": {"sulfur_caves"}, "block:cinnabar": {"sulfur_caves"},
		"block:crimson_nylium": {"crimson_forest"}, "block:warped_nylium": {"warped_forest"},
		"block:soul_soil": {"soul_sand_valley"},
	} {
		ways := 0
		for _, w := range append(waysBy(t, name, "find"), waysBy(t, name, "mine")...) {
			if !only(w, "overworld") && !only(w, "the_nether") {
				continue
			}
			ways++
			where := condition(w, "biome")
			if where == nil || slices.ContainsFunc(where.Names, func(n string) bool { return !slices.Contains(biomes, n) }) {
				t.Errorf("%s is only in %v: %v", name, biomes, w)
			} else if land := To(thing(t, "place:"+where.Names[0]))[0]; w.Once*float64(len(biomes)) < land.Once/2 {
				t.Errorf("%s takes %v to find, and its land alone %v", name, w.Once, land.Once)
			}
		}
		if ways == 0 {
			t.Errorf("no way to %s", name)
		}
	}
	for _, name := range []string{"block:stone", "block:deepslate", "block:dirt", "block:netherrack", "block:iron_ore"} {
		if ways := waysBy(t, name, "find"); !slices.ContainsFunc(ways, func(w *Way) bool { return condition(w, "biome") == nil && w.Once == 0 }) {
			t.Errorf("%s is everywhere: %v", name, ways)
		}
	}
}

// From `/locate` in some worlds a player knows: a cherry grove is some thousand blocks away, and a forest is beside him.
func TestRareLandIsFound(t *testing.T) {
	far := func(name string) float64 { return waysBy(t, "place:"+name, "find")[0].Once }
	order := []string{"forest", "dark_forest", "cherry_grove", "pale_garden", "mushroom_fields"}
	for i := range order[1:] {
		if far(order[i]) >= far(order[i+1]) {
			t.Errorf("%s is %v away and %s %v", order[i], far(order[i]), order[i+1], far(order[i+1]))
		}
	}
	if grove := far("cherry_grove"); grove < 20000 || grove > 300000 {
		t.Errorf("a cherry grove takes %v ticks to find", grove)
	}
	for _, name := range []string{"item:azalea", "item:spore_blossom", "mob:axolotl"} {
		if p := find(t, &Now{}, need(t, 1, name)); slices.ContainsFunc(p.Steps, func(s Step) bool { return s.Gives.String() == "mob:wandering_trader" }) {
			t.Errorf("%s: nobody waits weeks for a trader:\n%v", name, p)
		}
	}
	// both are in the same grid, two fortresses for three bastions
	fortress, bastion := waysBy(t, "place:fortress", "find")[0], waysBy(t, "place:bastion_remnant", "find")[0]
	if ratio := fortress.Ticks / bastion.Ticks; ratio < 1 || ratio > 2 {
		t.Errorf("a fortress takes %v and a bastion %v", fortress.Ticks, bastion.Ticks)
	}
}

// A dolphin and a map lead to one place, and nobody can choose which one. Then the map is of no use any more.
func TestLeadsToOnePlace(t *testing.T) {
	maps := 0
	for i := range books().ways {
		w := &books().ways[i]
		sum, isMap, isDolphin := 0.0, false, false
		for _, g := range w.Gives {
			if strings.HasPrefix(g.Thing.String(), "place:") {
				sum += g.Mean
			}
		}
		for _, n := range w.Needs {
			for _, name := range n.Of {
				if strings.HasSuffix(name.String(), "_map") && sum > 0 {
					if isMap = true; n.Stays {
						t.Errorf("the map shows the same place again: %v", w)
					}
				}
				if name.String() == "mob:dolphin" && sum > 0 {
					if isDolphin = true; n.Stays {
						t.Errorf("the dolphin swims to the same place again: %v", w)
					}
				}
			}
		}
		if (isMap || isDolphin) && (sum < 0.99 || sum > 1.01) {
			t.Errorf("%v places at once: %v", sum, w)
		}
		if isMap {
			maps++
		}
		if isDolphin && len(w.Gives) != 4 { // two kinds of wrecks and two of ruins
			t.Errorf("a dolphin knows all wrecks and ruins: %v", w)
		}
	}
	if maps == 0 {
		t.Error("no map leads anywhere")
	}
	if ways := waysBy(t, "item:buried_trial_chambers_map", "craft"); len(ways) != 0 {
		t.Errorf("the copy of a map shows the same place: %v", ways)
	}
	// the maps of a camp lead to eight kinds of other camps, all by one name
	for _, kind := range []string{"swamp", "cherry_grove", "windswept_forest"} {
		if !slices.ContainsFunc(waysBy(t, "place:abandoned_camp_"+kind, "find"), func(w *Way) bool {
			return needs(w, "item:abandoned_camp_map") != nil && gift(w, "place:abandoned_camp_"+kind).Mean < 0.2
		}) {
			t.Errorf("no map to a camp in a %s", kind)
		}
	}
}

// One omen is for the trials of one place.
func TestOmenIsUsedUp(t *testing.T) {
	ways := For(thing(t, "effect:trial_omen"))
	if len(ways) == 0 {
		t.Error("the omen is good for nothing")
	}
	for _, w := range ways {
		if n := needs(w, "effect:trial_omen"); n.Stays && !n.Share {
			t.Errorf("one omen for all trials: %v", w)
		}
	}
}

// Only a ghast that dies by its own ball leaves this disc.
func TestDiscOfGhast(t *testing.T) {
	ways := waysBy(t, "item:music_disc_tears", "kill")
	if len(ways) != 1 || needs(ways[0], "other:fireball_sent_back") == nil || needs(ways[0], "item:iron_sword") != nil {
		t.Errorf("by %v", ways)
	}
}

func TestDanger(t *testing.T) {
	for name, mob := range map[string]string{"monument": "elder_guardian", "bastion_remnant": "piglin_brute", "fortress": "blaze",
		"mansion": "evoker", "ancient_city": "warden", "trial_chambers": "", "end_city": "shulker"} {
		for _, w := range waysBy(t, "place:"+name, "find") {
			if w.Danger == 0 {
				t.Errorf("%s is dangerous: %v", name, w)
			}
			if c := condition(w, "mobs"); mob != "" && len(w.Gives) == 1 && (c == nil || !slices.Contains(c.Names, mob)) {
				t.Errorf("a %s waits in %s: %v", mob, name, w)
			}
		}
	}
	for _, name := range []string{"shipwreck", "desert_pyramid"} {
		if w := waysBy(t, "place:"+name, "find")[0]; w.Danger != 0 && w.Action.String() == "find" && needs(w, "mob:dolphin") == nil {
			t.Errorf("no monster lives in %s: %v", name, w)
		}
	}
	for _, name := range []string{"block:deepslate_diamond_ore", "block:ancient_debris", "block:nether_quartz_ore"} {
		for _, by := range []string{"find", "mine"} {
			for _, w := range waysBy(t, name, by) {
				if w.Danger == 0 {
					t.Errorf("monsters come under the ground and in the Nether: %v", w)
				}
			}
		}
	}
	for _, w := range waysBy(t, "item:obsidian", "barter") {
		if needs(w, "item:golden_helmet") == nil || w.Danger == 0 {
			t.Errorf("piglins fight who wears no gold: %v", w)
		}
	}
	p := find(t, &Now{}, need(t, 1, "item:sponge"))
	sum := 0.0
	for i := range p.Steps {
		sum += p.Steps[i].Runs * p.Steps[i].Way.Danger
	}
	if p.Danger != sum || sum < 40 || !strings.Contains(p.String(), "; danger") || !strings.Contains(p.String(), "elder_guardian") {
		t.Errorf("a plan to the monument says danger %v, not %v:\n%v", p.Danger, sum, p)
	}
}

// What comes beside the block that is there already comes too.
func TestSideGifts(t *testing.T) {
	for _, c := range []struct{ name, on string }{
		{"block:azalea", "block:moss_block"}, {"block:flowering_azalea", "block:moss_block"}, {"block:pale_moss_carpet", "block:pale_moss_block"},
	} {
		has := map[Thing]float64{thing(t, c.on): 1, thing(t, "block:stone"): 20, thing(t, "item:bone_meal"): 64}
		can := Obtainable(&Now{Has: has, Can: func(w *Way) bool { return strings.Contains(w.Source, "BonemealableFeaturePlacerBlock") }})
		if !can(thing(t, c.name)) {
			t.Errorf("bone meal on %s gives no %s", c.on, c.name)
		}
	}
	for i := range books().ways {
		if w := &books().ways[i]; w.Itself > 0 && len(w.Gives) > 1 {
			t.Errorf("who wants the second gift does not need it first: %v", w)
		}
	}
}

// The files of the trades say for which level they are, and a villager gets there by other trades.
func TestLevels(t *testing.T) {
	level := func(name string) (n int) {
		if _, after, ok := strings.Cut(name, ",level="); ok {
			n, _ = strconv.Atoi(strings.TrimSuffix(after, "}"))
			return n
		}
		return 1
	}
	trades := 0
	for i := range books().ways {
		w := &books().ways[i]
		parts := strings.Split(w.Source, "/") // villager_trade/cleric/4/emerald_ender_pearl
		if len(parts) != 4 || parts[0] != "villager_trade" || strings.Contains(w.Source, ", ") {
			continue
		}
		wants, err := strconv.Atoi(parts[2])
		if err != nil {
			continue
		}
		trades++
		for _, n := range w.Needs {
			for _, t2 := range n.Of {
				if name := t2.String(); strings.HasPrefix(name, "mob:villager") && level(name) < wants {
					t.Errorf("%s does not sell that yet: %v", name, w)
				}
			}
		}
	}
	if trades < 100 {
		t.Errorf("only %d trades of villagers", trades)
	}
	// ten points to the second level, and two for each twenty pieces of wheat
	if !slices.ContainsFunc(waysBy(t, "mob:villager{farmer,level=2}", "trade"), func(w *Way) bool {
		n := needs(w, "item:wheat")
		return n != nil && n.Count == 100 && gift(w, "item:emerald").Mean == 5 && needs(w, "mob:villager{farmer}") != nil
	}) {
		t.Errorf("a farmer buys a hundred pieces of wheat: %v", To(thing(t, "mob:villager{farmer,level=2}")))
	}
}

// Where a mob comes by itself, by the method of its class.
func TestWhereMobsCome(t *testing.T) {
	slimes := map[bool]int{}
	for _, w := range waysBy(t, "mob:slime", "find") {
		if !only(w, "overworld") {
			continue
		}
		height, biome := condition(w, "height"), condition(w, "biome")
		isSwamp := biome != nil && slices.Equal(biome.Names, []string{"mangrove_swamp", "swamp"})
		switch {
		case height == nil:
			t.Errorf("slimes come only at some heights: %v", w)
		case isSwamp && (height.Low != 51 || height.High != 69 || needs(w, "other:dark") == nil || condition(w, "moon") == nil):
			t.Errorf("in swamps they come at night and by the moon: %v", w)
		case !isSwamp && (height.High >= 40 || condition(w, "one chunk of") == nil || needs(w, "other:dark") != nil):
			t.Errorf("elsewhere they come deep down, in some chunks: %v", w)
		}
		slimes[isSwamp]++
	}
	if slimes[true] == 0 || slimes[false] == 0 {
		t.Errorf("slimes come in swamps and in caves: %v", slimes)
	}
	for _, c := range []struct {
		mob, kind string
		low, high float64
		dark      bool
	}{
		{"husk", "under the sky", 0, 0, true}, {"zombie", "light", 0, 7, true}, {"glow_squid", "height", -64, 30, false},
		{"cow", "light", 9, 15, false}, {"turtle", "height", -64, 66, false}, {"squid", "height", 50, 63, false},
	} {
		for _, w := range waysBy(t, "mob:"+c.mob, "find") {
			got := condition(w, c.kind)
			if only(w, "overworld") && !strings.Contains(w.Source, "placed_feature") &&
				(got == nil || got.Low != c.low || got.High != c.high || (needs(w, "other:dark") != nil) != c.dark) {
				t.Errorf("%s: %v", c.mob, w)
			}
		}
	}
}

// A mob leaves what it wears in 85 of 1000 cases, and some things always.
func TestWhatMobsWear(t *testing.T) {
	for _, c := range []struct {
		item, mob string
		mean      float64
	}{
		{"item:golden_sword", "mob:zombified_piglin", 0.95 * 0.085},
		{"item:trident", "mob:drowned", 0.1 * 10 / 16 * 0.085},
		{"item:nautilus_shell", "mob:drowned", 0.03},
		{"item:bow", "mob:skeleton", 0.085},
		{"item:iron_axe", "mob:vindicator", 0.085},
		{"item:crossbow", "mob:pillager", 0.085},
		{"item:stone_sword", "mob:wither_skeleton", 0.085},
		{"item:golden_axe", "mob:piglin_brute", 0.085},
		{"item:saddle", "mob:strider", 1.0 / 30},
		{"item:iron_spear", "mob:husk{riding=camel_husk}", 0.085},
		{"item:white_banner{ominous}", "mob:pillager{captain}", 1},
	} {
		if !slices.ContainsFunc(waysBy(t, c.item, "kill"), func(w *Way) bool {
			return needs(w, c.mob) != nil && near(gift(w, c.item).Mean, c.mean)
		}) {
			t.Errorf("%s does not leave %v of %s", c.mob, c.mean, c.item)
		}
	}
	// the armour of zombies: three kinds are common, and each piece after the first is rarer
	of := func(piece string) float64 {
		for _, w := range waysBy(t, "item:"+piece, "kill") {
			if needs(w, "mob:zombie") != nil {
				return gift(w, "item:"+piece).Mean
			}
		}
		t.Errorf("a zombie leaves no %s", piece)
		return 0
	}
	for _, order := range [][]string{{"copper_helmet", "leather_helmet", "chainmail_helmet", "iron_helmet", "diamond_helmet"},
		{"copper_helmet", "copper_chestplate", "copper_leggings", "copper_boots"}} {
		for i := range order[1:] {
			if of(order[i]) <= of(order[i+1]) {
				t.Errorf("%s is not more common than %s", order[i], order[i+1])
			}
		}
	}
}
