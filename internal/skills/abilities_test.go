package skills

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

func wishFor(t *testing.T, name string, count float64) []know.Need {
	t.Helper()
	thing, ok := know.Named(name)
	if !ok {
		t.Fatalf("there is no %s", name)
	}
	return []know.Need{{Of: []know.Thing{thing}, Count: count}}
}

// Each way that the bot can do ends in an order that it has, and that order gets just this.
func TestAbilitiesHaveOrders(t *testing.T) {
	b := bot.New("Boss", Basics)
	b.Apply(protocol.Login{Entity: 1, Dimension: protocol.Dimension{Name: "overworld", MinY: -64}})
	kinds := map[string]int{}
	for _, name := range know.Things() {
		thing, _ := know.Named(name)
		for _, w := range know.To(thing) {
			if !Can(w) {
				continue
			}
			for _, n := range w.Needs {
				if n.Stays && strings.HasPrefix(n.Of[0].String(), "block:") && !needsAny(w, "block:crafting_table", "block:furnace") &&
					!usedBlocks()[strings.Split(nameOf(n.Of[0]), "{")[0]] {
					t.Errorf("%s by %s: the bot has no %v", name, w.Source, n.Of)
				}
			}
			step, ok := stepOf(&know.Step{Way: w, Gives: thing, Count: 2, Runs: 2})
			if !ok {
				continue
			}
			kinds[w.Action.String()]++
			key, item, _ := strings.Cut(step.Do(2).Title, " ")
			switch _, isItem := gamedata.ItemIDs[nameOf(thing)]; {
			case !isItem || !strings.HasPrefix(name, "item:"):
			case w.Action.String() == "craft":
				if key != "craft" || len(plan.Recipes(nameOf(thing), true)) == 0 {
					t.Errorf("%s by %s: %s %s", name, w.Source, key, item)
				}
			case w.Action.String() == "smelt":
				if smelted()[nameOf(thing)] == nil {
					t.Errorf("%s by %s: the bot does not smelt that", name, w.Source)
				}
			case w.Action.String() == "dig" || w.Action.String() == "kill":
				if _, _, ok := sourceOf(b, nameOf(thing)); !ok {
					t.Errorf("%s by %s: the bot does not know where it comes from", name, w.Source)
				}
			}
		}
	}
	for _, action := range []string{"dig", "kill", "craft", "smelt", "eat", "place", "use on block", "cook on fire", "shear",
		"use on mob", "breed", "tame", "barter"} {
		if kinds[action] == 0 {
			t.Errorf("there is no way with %s that the bot can do", action)
		}
	}
	for action := range abilities {
		if !slices.Contains(know.Actions(), action) {
			t.Errorf("%s is no action of the game", action)
		}
	}
}

// What it has done in worlds before, and what it has no code for, from what the bot is known to do.
func TestWhatTheBotCanDo(t *testing.T) {
	can := know.Obtainable(&know.Now{Can: Can})
	for name, want := range map[string]bool{
		"item:stone_pickaxe": true, "item:iron_pickaxe": true, "item:diamond": true, "item:white_bed": true, "item:shield": true,
		"item:chest": true, "item:torch": true, "item:cobbled_deepslate": true, "item:beef": true, "item:leather": true,
		"item:cooked_beef": true, "item:glass": true, "item:gold_ingot": true, "item:obsidian": true, "item:flint": true, "item:sugar_cane": true, "item:poppy": true, "item:wheat_seeds": true, "item:melon_slice": true,
		"item:oak_sapling": true, "item:glowstone_dust": false, "item:wheat": false, "item:ice": false, "item:water_bucket": true,
		"item:lava_bucket": true, "item:bone_meal": true, "item:white_dye": true, "item:campfire": true, "item:sweet_berries": true, "item:bread": false,
		"item:milk_bucket": true, "item:mushroom_stew": true, "item:cod_bucket": true, "item:armadillo_scute": true,
		"mob:sheep{color=red}": true, "mob:parrot{tame}": true, "mob:cat{tame}": false, "mob:wolf{tame}": false, // it goes to no village, and has no bones
		"mob:axolotl": true, "mob:mule": false, "mob:villager{baby}": false, "item:ender_pearl": false,
		"item:string": false, "item:blaze_rod": false, "item:elytra": false, "item:diamond_ore": false,
	} {
		if got := can(wishFor(t, name, 1)[0].Of[0]); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestWhatTheBotIsMissing(t *testing.T) {
	names := func(name string) (out []string) {
		actions, ok := know.Missing(context.Background(), &know.Now{Can: Can}, wishFor(t, name, 1))
		if !ok {
			return []string{"nobody can"}
		}
		for _, a := range actions {
			out = append(out, a.String())
		}
		return out
	}
	for name, want := range map[string][]string{
		"item:iron_pickaxe": nil, "item:water_bucket": nil, "item:obsidian": nil, "item:bread": {"find"}, "item:bedrock": {"nobody can"},
	} {
		if got := names(name); !slices.Equal(got, want) {
			t.Errorf("for %s it is missing %v, not %v", name, got, want)
		}
	}
	if got := names("item:ender_eye"); !slices.Contains(got, "enter portal") || !slices.Contains(got, "kill") {
		t.Errorf("for an eye of ender it is missing %v", got)
	}
}

// What the planner takes from know instead of tables of its own, against the rules of the game.
func TestTablesFromTheGame(t *testing.T) {
	for item, want := range map[string][]string{
		"cobblestone": {"wooden", "golden", "stone", "copper", "iron", "diamond", "netherite"},
		"coal":        {"wooden", "golden", "stone", "copper", "iron", "diamond", "netherite"},
		"raw_iron":    {"stone", "copper", "iron", "diamond", "netherite"},
		"diamond":     {"iron", "diamond", "netherite"},
	} {
		if got := pickaxesFor(item); !slices.Equal(got, want) {
			t.Errorf("%s needs a pickaxe of %v", item, got)
		}
	}
	for item, from := range map[string]string{"iron_ingot": "raw_iron", "charcoal": "birch_log", "glass": "sand", "cooked_beef": "beef",
		"stone": "cobblestone", "brick": "clay_ball"} {
		if !slices.Contains(smelted()[item], from) {
			t.Errorf("%s from %v", item, smelted()[item])
		}
	}
	for item, want := range map[string]bool{"coal": true, "charcoal": true, "oak_planks": true, "warped_planks": false, "crimson_planks": false} {
		if got := slices.ContainsFunc(fuels(), func(f fuel) bool { return slices.Contains(f.names, item) }); got != want {
			t.Errorf("%s burns: %v", item, got)
		}
	}
}
