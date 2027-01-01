package skills

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// silky has silk touch, as the server with the registry and the tags below sends it. All three tags have only that one.
func silky(name string) protocol.Stack {
	return protocol.Stack{Item: protocol.ItemNamed(name).With("enchantments", []byte{1, 1, 1}), Count: 1}
}

// knowsTools has the tags that the tools of the game ask for, and the enchantments.
func (s *recorded) knowsTools() {
	s.Registries = protocol.Registries{"enchantment": {{Name: "efficiency"}, {Name: "silk_touch"}}}
	s.Tags = tagsOfGround()
	s.Tags["block"]["mineable/hoe"] = []int{blocks.Of(testworld.State("oak_leaves")).BlockID}
	s.Tags["enchantment"] = map[string][]int{"prevents_ice_melting": {1}, "prevents_infested_spawns": {1}, "prevents_bee_spawns_when_mining": {1}}
}

// From the loot tables of the blocks: what is under "alternatives" comes only when what stands before it does not.
func TestWhatFallsOutOfABlock(t *testing.T) {
	hand := protocol.Stack{}
	for _, c := range []struct {
		block string
		hold  protocol.Stack
		item  string
		falls bool
	}{
		{"stone", hand, "cobblestone", false},
		{"stone", some(1, "wooden_pickaxe"), "cobblestone", true},
		{"stone", some(1, "wooden_pickaxe"), "stone", false},
		{"stone", silky("iron_pickaxe"), "stone", true},
		{"stone", silky("iron_pickaxe"), "cobblestone", false},
		{"stone", silky("iron_shovel"), "stone", false},
		{"diamond_ore", some(1, "stone_pickaxe"), "diamond", false},
		{"diamond_ore", some(1, "iron_pickaxe"), "diamond", true},
		{"short_grass", hand, "wheat_seeds", true},
		{"short_grass", some(1, "shears"), "wheat_seeds", false},
		{"short_grass", some(1, "shears"), "short_grass", true},
		{"oak_leaves", some(1, "dirt"), "oak_sapling", true},
		{"oak_leaves", some(1, "shears"), "oak_sapling", false},
		{"oak_leaves", some(1, "shears"), "oak_leaves", true},
		{"gravel", hand, "flint", true},
		{"gravel", silky("iron_shovel"), "flint", false},
		{"glass", hand, "glass", false},
		{"glass", silky("iron_axe"), "glass", true},
		{"white_wool", hand, "white_wool", true},
		{"wheat[age=7]", hand, "wheat", true},
		{"wheat[age=6]", hand, "wheat", false},
		{"wheat[age=6]", hand, "wheat_seeds", true},
		{"sweet_berry_bush[age=3]", hand, "sweet_berries", true},
		{"sweet_berry_bush[age=1]", hand, "sweet_berries", false},
		{"snow", hand, "snowball", false},
		{"snow", some(1, "iron_shovel"), "snowball", true},
		{"decorated_pot", some(1, "iron_pickaxe"), "flow_pottery_sherd", false}, // nobody sees that it has one
		{"wall_torch", hand, "torch", true},
		{"spawner", silky("diamond_pickaxe"), "spawner", false},
	} {
		s := using(t, c.block, c.hold)
		s.knowsTools()
		if got := gives(s.Bot, s.Grid.At(besideBot), c.hold, c.item); got != c.falls {
			t.Errorf("%s with %q: %s %v", c.block, c.hold.Name(), c.item, got)
		}
	}
}

// [IceBlock.playerDestroy, InfestedBlock.spawnAfterBreak, BeehiveBlock.playerDestroy, TntBlock.playerWillDestroy]
func TestKnowsWhatABlockLeavesBehind(t *testing.T) {
	for _, c := range []struct {
		block, below string
		hold         protocol.Stack
		want         string
	}{
		{"ice", "stone", protocol.Stack{}, "water"},
		{"ice", "air", protocol.Stack{}, ""},
		{"ice", "water", protocol.Stack{}, "water"},
		{"ice", "stone", silky("iron_pickaxe"), ""},
		{"packed_ice", "stone", protocol.Stack{}, ""},
		{"infested_stone", "stone", some(1, "iron_pickaxe"), "a silverfish"},
		{"infested_stone", "stone", silky("iron_pickaxe"), ""},
		{"bee_nest", "air", some(1, "iron_axe"), "angry bees"},
		{"bee_nest", "air", silky("iron_axe"), ""},
		{"tnt[unstable=true]", "stone", silky("iron_axe"), "lit TNT"},
		{"tnt[unstable=false]", "stone", protocol.Stack{}, ""},
		{"stone", "stone", protocol.Stack{}, ""},
	} {
		s := using(t, c.block, some(1, "stick"))
		s.knowsTools()
		testworld.Put(s.Grid, besideBot.Offset(0, -1, 0), c.below)
		if got := leavesBehind(s.Bot, besideBot, c.hold); got != c.want {
			t.Errorf("%s over %s with %q: %q", c.block, c.below, c.hold.Name(), got)
		}
	}
}

// What it holds when it breaks the block, or why it does not.
func TestBreaksWithTheRightTool(t *testing.T) {
	for what, c := range map[string]struct {
		block     string
		has       []protocol.Stack
		wantsDrop bool
		with      string
		reason    routine.Reason
	}{
		"only away":                     {"short_grass", []protocol.Stack{some(1, "shears")}, false, "shears", ""},
		"seeds or the grass":            {"short_grass", []protocol.Stack{some(1, "shears")}, true, "shears", ""},
		"glass away":                    {"glass", []protocol.Stack{some(1, "stick")}, false, "stick", ""},
		"glass, nothing for it":         {"glass", []protocol.Stack{some(1, "iron_pickaxe")}, true, "", routine.Missing},
		"glass":                         {"glass", []protocol.Stack{some(1, "stick"), silky("iron_axe")}, true, "iron_axe", ""},
		"stone away":                    {"stone", []protocol.Stack{some(1, "stick"), some(1, "iron_pickaxe")}, false, "iron_pickaxe", ""},
		"stone, no pickaxe":             {"stone", []protocol.Stack{some(1, "iron_shovel")}, true, "", routine.Missing},
		"stone, the fastest":            {"stone", []protocol.Stack{some(1, "wooden_pickaxe"), some(1, "diamond_pickaxe")}, true, "diamond_pickaxe", ""},
		"leaves, by the hoe":            {"oak_leaves", []protocol.Stack{some(1, "stick"), some(1, "iron_hoe")}, true, "iron_hoe", ""},
		"a silverfish, silk is slower":  {"infested_stone", []protocol.Stack{some(1, "iron_pickaxe"), silky("wooden_shovel")}, false, "wooden_shovel", ""},
		"a silverfish cannot be helped": {"infested_stone", []protocol.Stack{some(1, "iron_pickaxe")}, false, "iron_pickaxe", ""},
		"nothing ever falls out":        {"spawner", []protocol.Stack{silky("iron_pickaxe")}, true, "", routine.Refused},
	} {
		s := using(t, c.block, c.has[0])
		s.knowsTools()
		copy(s.Inventory.Slots[bot.FirstRowSlot:], c.has)
		end, with := s.run(Break(besideBot, c.wantsDrop).Run), "nothing"
		if len(s.dug) > 0 {
			with = s.dug[0].with
		}
		if end.Reason != c.reason || c.reason == "" && with != c.with || c.reason != "" && with != "nothing" {
			t.Errorf("%s: %q %s, broken with %s", what, end.Reason, end.Detail, with)
		}
	}
}
