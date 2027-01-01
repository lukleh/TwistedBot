package know

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/gamedata"
)

// Everything in the game can be had from empty hands, or there is a reason why not. Never both, and never neither.
func TestNothingIsMissing(t *testing.T) {
	can := Obtainable(nil)
	count := map[string]*[2]int{}
	for i := range Things() {
		one := Thing(i)
		kind, _, _ := strings.Cut(one.String(), ":")
		if count[kind] == nil {
			count[kind] = &[2]int{}
		}
		switch reason := Why(one); {
		case can(one) && reason != "":
			t.Errorf("%s: there is a way, and a reason why not: %s", one, reason)
		case can(one):
			count[kind][0]++
		case reason != "":
			count[kind][1]++
		default:
			t.Errorf("%s: no way and no reason", one)
		}
	}
	items, not := 0, 0
	for _, name := range gamedata.Items {
		if can(thing(t, "item:"+name)) {
			items++
		} else {
			not++
		}
	}
	// By hand: 89 eggs that spawn a mob, and 36 others that are only for creative mode, or that nobody can pick up.
	if items != len(gamedata.Items)-125 || not != 125 {
		t.Errorf("%d items can be had and %d not", items, not)
	}
	for _, b := range gamedata.Blocks {
		thing(t, "block:"+b.Name)
	}
	for kind, not := range map[string]int{"enchantment": 0, "effect": 3, "mob": 4, "place": 1} {
		if count[kind] == nil || count[kind][1] != not {
			t.Errorf("%s: %v cannot be had, not %d", kind, count[kind], not)
		}
	}
}

// What nobody can have in survival, from the rules of the game and not from the data.
func TestNotInSurvival(t *testing.T) {
	for _, name := range []string{"item:bedrock", "item:barrier", "item:command_block", "item:debug_stick", "item:spawner",
		"item:zombie_spawn_egg", "item:farmland", "item:end_portal_frame", "item:budding_amethyst", "item:player_head",
		"item:reinforced_deepslate", "item:petrified_oak_slab", "item:infested_stone", "effect:luck", "mob:giant",
		"mob:illusioner", "place:the_void", "block:light", "item:tipped_arrow{luck}"} {
		if one := thing(t, name); Obtainable(nil)(one) || Why(one) == "" {
			t.Errorf("%s: there is a way, or no reason", name)
		}
	}
	for _, name := range []string{"block:bedrock", "block:spawner", "block:end_portal_frame", "block:budding_amethyst", "item:dragon_egg",
		"item:sponge", "item:dragon_head", "item:heavy_core", "item:enchanted_golden_apple", "item:elytra", "mob:wither"} {
		if !Obtainable(nil)(thing(t, name)) {
			t.Errorf("%s: no way", name)
		}
	}
}

// The measure is measured: when one piece of knowledge is taken away, exactly what depends on it is missing.
func TestMissingRuleIsSeen(t *testing.T) {
	for _, c := range []struct {
		what    string
		without func(w *Way) bool
		missing []string // some of the items
		count   int      // of items in all, -1 when nobody has worked it out in another way
	}{
		// Of the sixteen colours white and red are in structures too, and of each colour there are stairs and slabs.
		{"concrete", func(w *Way) bool { return strings.Contains(w.Source, "ConcretePowderBlock") }, []string{"item:lime_concrete", "item:black_concrete_stairs"}, 14 * 3},
		{"corals that die", func(w *Way) bool { return strings.Contains(w.Source, "Coral") }, []string{"item:dead_horn_coral", "item:dead_tube_coral_fan"}, 5 * 2},
		{"copper that gets green", func(w *Way) bool { return strings.Contains(w.Source, "ChangeOverTimeBlock") }, []string{"item:oxidized_copper_bars"}, -1},
		{"dragon breath", func(w *Way) bool { return gift(w, "item:dragon_breath").Mean > 0 }, []string{"item:dragon_breath"}, 1},
		{"the end portal", func(w *Way) bool { return gift(w, "place:the_end").Mean > 0 }, []string{"item:dragon_egg", "item:elytra", "item:shulker_shell", "item:end_rod"}, -1},
		{"shulkers", func(w *Way) bool { return gift(w, "mob:shulker").Mean > 0 }, []string{"item:shulker_shell", "item:shulker_box"}, 1 + 1 + 16},
		{"the wither", func(w *Way) bool { return gift(w, "mob:wither").Mean > 0 }, []string{"item:nether_star", "item:beacon", "item:wither_rose"}, 3},
		{"signed books", func(w *Way) bool { return gift(w, "item:written_book").Mean > 0 }, []string{"item:written_book"}, 1},
		{"the treasure chest", func(w *Way) bool { return gift(w, "item:heart_of_the_sea").Mean > 0 }, []string{"item:heart_of_the_sea", "item:conduit"}, 2},
		{"smithing", func(w *Way) bool {
			return strings.HasPrefix(w.Source, "recipe/netherite_") && w.Action.String() == "smith"
		}, []string{"item:netherite_pickaxe", "item:netherite_boots"}, -1},
	} {
		can := Obtainable(&Now{Can: func(w *Way) bool { return !c.without(w) }})
		all := Obtainable(nil)
		var missing []string
		for _, name := range gamedata.Items {
			if one := thing(t, "item:"+name); all(one) && !can(one) {
				missing = append(missing, one.String())
			}
		}
		for _, name := range c.missing {
			if !slices.Contains(missing, name) {
				t.Errorf("without %s nobody sees that %s is missing", c.what, name)
			}
		}
		if c.count >= 0 && c.count != len(missing) {
			t.Errorf("without %s: %d are missing, not %d: %v", c.what, len(missing), c.count, missing)
		}
	}
}

// What the data say already does not stand in a rule too: when the game changes, one of both would be wrong.
func TestNothingIsSaidTwice(t *testing.T) {
	first := map[string]*Way{}
	for i := range books().ways {
		w := &books().ways[i]
		key := w.Action.String()
		for _, g := range w.Gives {
			key += " " + g.Thing.String()
		}
		for _, n := range w.Needs {
			key += fmt.Sprint(" ", n.Of, n.Count, n.Stays)
		}
		if other := first[key]; other != nil && isRule(w) != isRule(other) {
			t.Errorf("%s is in the data and in a rule: %s, %s", key, w.Source, other.Source)
		}
		first[key] = w
	}
}

// isRule is whether a method of the code is the source, and not a file of the data.
func isRule(w *Way) bool {
	class, _, _ := strings.Cut(w.Source, ", ")
	return strings.Contains(class, ".") && !strings.ContainsAny(class, " /")
}
