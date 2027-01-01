package skills

import (
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/know"
)

// The table of what the bot digs, against the loot tables of the game.
func TestMinedItemsAreAsInTheGame(t *testing.T) {
	// Blocks that give the item too, and that the bot leaves alone for a reason.
	left := map[string][]string{
		"dirt":              {"dirt_path", "farmland", "mycelium", "podzol"}, // somebody made the first two, the others lie in few places
		"redstone":          {"redstone_wire"},                               // a part of a machine
		"cobblestone":       {"cobblestone"},                                 // somebody built with it
		"cobbled_deepslate": {"cobbled_deepslate"},
	}
	same := 0
	for item, mined := range minedItems {
		thing, _ := know.Named("item:" + item)
		var from []string
		for _, w := range know.To(thing) {
			if w.Action.String() != "dig" || strings.Contains(w.Needs[1].Of[0].String(), "{") {
				continue
			}
			for _, block := range w.Needs[0].Of {
				from = append(from, strings.TrimPrefix(block.String(), "block:"))
			}
			for _, g := range w.Gives {
				if g.Thing == thing && slices.Contains(mined.from, from[len(from)-1]) && (g.Mean < float64(mined.atOnce) || (g.Chance == 1) != (mined.atOnce > 0)) {
					t.Errorf("%s gives %v of %s, in the table there are %d", from, g.Mean, item, mined.atOnce)
				}
			}
		}
		want := append(slices.Clone(mined.from), left[item]...)
		if slices.Sort(from); !slices.Equal(from, slices.Sorted(slices.Values(want))) {
			t.Errorf("%s comes from %v, not %v", item, from, want)
		}
		if left[item] == nil {
			same++
		}
	}
	if len(minedItems) != 19 || same != 15 {
		t.Errorf("%d of %d are the same", same, len(minedItems))
	}
}
