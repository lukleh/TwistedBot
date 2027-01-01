package skills

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

func pickaxeWorn(damage byte) protocol.Stack {
	return protocol.Stack{Item: protocol.ItemNamed("iron_pickaxe").With("damage", []byte{damage}), Count: 1}
}

// Two pickaxes have the same name and only the data say which one to take. The server swaps the slots.
func TestHoldsByTheData(t *testing.T) {
	for what, c := range map[string]struct {
		t    inHand
		want int // damage
	}{
		"any, so the one in the hand": {itemNamed("iron_pickaxe"), 50},
		"the best, out of the bag":    {itemNamed("iron_pickaxe").lastsLongest(), 7},
		"the worst, out of the row":   {itemNamed("iron_pickaxe").wornMost(), 100},
	} {
		y := onLot(t, testworld.Flat(), geom.Cell{}, nil)
		y.Inventory.Slots[bot.FirstRowSlot], y.Inventory.Slots[20], y.Inventory.Slots[38] = pickaxeWorn(50), pickaxeWorn(7), pickaxeWorn(100)
		var held protocol.Stack
		y.ends(bot.Order{Skill: "a", Title: "a", Run: func(j *bot.Job) { held = holdThe(j, c.t) }}, 100)
		if held.Damage() != c.want || y.Inventory.Held() != held {
			t.Errorf("%s: %v with damage %d", what, held, held.Damage())
		}
	}
}

func TestWaterInABottleIsAnItemOfItsOwn(t *testing.T) {
	water := protocol.Stack{Item: bottleOfWater, Count: 1}
	healing := protocol.Stack{Item: protocol.ItemNamed("potion").With("potion_contents", []byte{1, 24, 0, 0, 0}), Count: 1}
	if named := (protocol.Stack{Item: bottleOfWater.With("repair_cost", []byte{1}), Count: 1}); !itemNamed(waterInBottle).isRight(named) {
		t.Error("other data of it do not matter")
	}
	for name, want := range map[string][2]bool{waterInBottle: {true, false}, "potion": {true, true}, "glass_bottle": {}} {
		if got := [2]bool{itemNamed(name).isRight(water), itemNamed(name).isRight(healing)}; got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A plain new one rather than an old one with a name or an enchantment, and of the plain ones the old one.
func TestSparesWhatIsWorthMore(t *testing.T) {
	plain, old := pickaxeWorn(0), pickaxeWorn(90)
	named := protocol.Stack{Item: old.With("custom_name", []byte{8, 0, 4, 'G', 'i', 'f', 't'}), Count: 1}
	if named.CustomName() == "" {
		t.Fatal("it has no name")
	}
	isCheaper := itemNamed("iron_pickaxe").cheapest().isBetter
	if !isCheaper(plain, named) || isCheaper(named, plain) || !isCheaper(old, plain) || isCheaper(plain, old) {
		t.Error("the wrong one")
	}
	for ever := (protocol.Stack{Item: old.With("unbreakable", nil), Count: 1}); usesLeft(ever) <= usesLeft(plain); {
		t.Fatal("what does not break lasts longest")
	}
}

func TestHoldsNothingThatIsNotThere(t *testing.T) {
	y := onLot(t, testworld.Flat(), geom.Cell{}, map[string]int{"iron_axe": 1})
	failed := routine.Try(func() { itemNamed("iron_pickaxe").orMissing(y.Inventory) })
	if failed == nil || failed.Reason != routine.Missing {
		t.Error(failed)
	}
	if itemNamed("iron_axe").orMissing(y.Inventory); !noItem.has(y.Inventory) || !whatever.has(y.Inventory) {
		t.Error("a hand is always there")
	}
}

var bottleOfWater = protocol.ItemNamed("potion").With("potion_contents", []byte{1, 0, 0, 0, 0}) // as it was recorded
