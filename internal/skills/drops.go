package skills

import (
	"slices"
	"strings"
	"sync"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

// What falls out of a block, by what the bot breaks it with. All of it is in the data of the game, in the ways "dig" of
// package know: which tools it takes, and where silk touch or shears get something else out of it.

const (
	silkTouch = "{silk_touch}"
	shears    = "item:shears"
)

// digWays are the ways to dig a block, by its name. Some are only for one state of it.
var digWays = sync.OnceValue(func() map[string][]*know.Way {
	out := map[string][]*know.Way{}
	for _, name := range know.Things() {
		if !strings.HasPrefix(name, "item:") {
			continue
		}
		for _, w := range know.To(named(name)) {
			if !fallsOut(w) {
				continue
			}
			for _, block := range dugBlocks(w) {
				plain, _, _ := strings.Cut(block, "{")
				if !slices.Contains(out[plain], w) {
					out[plain] = append(out[plain], w)
				}
			}
		}
	}
	return out
})

// fallsOut is whether the way is to dig a block for the things that fall out of it.
func fallsOut(w *know.Way) bool {
	return w.Action.String() == "dig" && strings.HasPrefix(w.Source, "loot_table/blocks/")
}

// dugBlocks are those that the way is for, such as "stone" and "wheat{age=7}".
func dugBlocks(w *know.Way) (out []string) {
	for _, n := range w.Needs {
		for _, t := range n.Of {
			if block, isBlock := strings.CutPrefix(t.String(), "block:"); isBlock {
				out = append(out, block)
			}
		}
	}
	return out
}

// tools that the way takes, one of them. "other:hand" is for everything.
func toolsOf(w *know.Way) []know.Thing {
	for _, n := range w.Needs {
		if len(n.Of) > 0 && !strings.HasPrefix(n.Of[0].String(), "block:") {
			return n.Of
		}
	}
	return nil
}

// isSpecial is whether the way is only for silk touch, or only for shears. The game asks for these first, and then
// nothing else falls out.
func isSpecial(w *know.Way) bool {
	return !slices.ContainsFunc(toolsOf(w), func(t know.Thing) bool {
		return t.String() != shears && !strings.HasSuffix(t.String(), silkTouch)
	})
}

// takes is whether the way works with what is in the hand.
func takes(b *bot.Bot, w *know.Way, stack protocol.Stack) bool {
	hasTouch := !stack.IsEmpty() && b.Enchantments(stack.Item)["silk_touch"] > 0
	return slices.ContainsFunc(toolsOf(w), func(t know.Thing) bool {
		name := t.String()
		item, needsTouch := strings.CutSuffix(name, silkTouch)
		return name == "other:hand" || !stack.IsEmpty() && item == "item:"+stack.Name() && (!needsTouch || hasTouch)
	})
}

// dropsOf the block when it is broken with this in the hand: the ways by which something falls out.
func dropsOf(b *bot.Bot, state *blocks.State, stack protocol.Stack) []*know.Way {
	out := slices.DeleteFunc(waysFor(state), func(w *know.Way) bool { return !takes(b, w, stack) })
	if slices.ContainsFunc(out, isSpecial) {
		out = slices.DeleteFunc(out, func(w *know.Way) bool { return !isSpecial(w) })
	}
	return out
}

// waysFor the block as it is, with any tool.
func waysFor(state *blocks.State) (out []*know.Way) {
	isForState := false
	for _, w := range digWays()[state.Name] {
		for _, block := range dugBlocks(w) {
			if !isInState(state, block) {
				continue
			}
			isExact := strings.Contains(block, "{")
			if isExact && !isForState { // ripe wheat is not also wheat that is not ripe
				out, isForState = nil, true
			}
			if isExact == isForState {
				out = append(out, w)
			}
		}
	}
	return out
}

// isInState is isState for what can be seen: of a pot nobody sees from which sherds it is.
func isInState(state *blocks.State, name string) bool {
	return isState(state, name) && (!strings.Contains(name, "{") || strings.Contains(name, "="))
}

// gives is whether the item falls out of the block, at least sometimes.
func gives(b *bot.Bot, state *blocks.State, stack protocol.Stack, item string) bool {
	return slices.ContainsFunc(dropsOf(b, state, stack), func(w *know.Way) bool { return givesAny(w, "item:"+item) })
}

// ---- what else comes of it

// aftermath is what a broken block leaves or sets free. The tags of the server say which enchantments prevent it.
type aftermath struct {
	what   string
	unless string // the tag of enchantments
	isSo   func(state, below *blocks.State) bool
}

var aftermaths = []aftermath{
	// [IceBlock.playerDestroy]
	{"water", "prevents_ice_melting", func(state, below *blocks.State) bool {
		return (state.Name == "ice" || state.Name == "frosted_ice" || state.Name == "brittle_ice") &&
			(len(below.Collision) > 0 || below.FluidAmount > 0)
	}},
	// [InfestedBlock.spawnAfterBreak]
	{"a silverfish", "prevents_infested_spawns", func(state, _ *blocks.State) bool { return strings.HasPrefix(state.Name, "infested_") }},
	// [BeehiveBlock.playerDestroy]
	{"angry bees", "prevents_bee_spawns_when_mining", func(state, _ *blocks.State) bool {
		return state.Name == "bee_nest" || state.Name == "beehive"
	}},
	// [TntBlock.playerWillDestroy]
	{"lit TNT", "", func(state, _ *blocks.State) bool { return state.Name == "tnt" && state.Property("unstable") == "true" }},
}

// leavesBehind is what comes out of the block when it is broken with this in the hand, empty for nothing.
func leavesBehind(b *bot.Bot, cell geom.Cell, stack protocol.Stack) string {
	state, below := b.Grid.At(cell), b.Grid.At(cell.Offset(0, -1, 0))
	for _, a := range aftermaths {
		if !a.isSo(state, below) {
			continue
		}
		isPrevented := !stack.IsEmpty() && slices.ContainsFunc(stack.Enchantments(), func(e protocol.Enchantment) bool {
			return a.unless != "" && b.IsInTag("enchantment", a.unless, e.ID)
		})
		if !isPrevented {
			return a.what
		}
	}
	return ""
}

// ---- what to take for it

// fastest is what the bot breaks the block with the fastest, of what is right for it. When the hand is as good, it is the
// hand, or whatever the bot holds if that is right too. Not ok when the bot has nothing right.
func fastest(b *bot.Bot, state *blocks.State, isRight func(protocol.Stack) bool) (tool inHand, ok bool) {
	best := 0.0
	if isRight(protocol.Stack{}) {
		best = digProgress(b, state, protocol.Stack{})
		tool = inHand{name: "my free hand", mayBeEmpty: true, isRight: func(stack protocol.Stack) bool {
			return isRight(stack) && stack.MaxDamage() == 0 || stack == b.Inventory.Held() && isRight(stack)
		}}
		ok = true
	}
	for _, slot := range b.Inventory.Occupied() {
		stack := b.Inventory.Slots[slot]
		if progress := digProgress(b, state, stack); isRight(stack) && progress > best*clearlyBetter {
			best, ok = progress, true
			tool = inHand{name: stack.Name(), isRight: func(other protocol.Stack) bool { return other.Item == stack.Item }}
		}
	}
	return tool, ok
}
