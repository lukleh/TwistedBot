package bot

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/protocol"
)

func worn(name string, damage byte) protocol.Stack {
	return protocol.Stack{Item: protocol.ItemNamed(name).With("damage", []byte{damage}), Count: 1}
}

func TestBest(t *testing.T) {
	isPickaxe := func(s protocol.Stack) bool { return s.Name() == "iron_pickaxe" }
	isLessWorn := func(a, b protocol.Stack) bool { return a.Damage() < b.Damage() }
	v := newInventory(New("Boss"))
	v.ActiveSlot = 4
	check := func(what string, isBetter func(a, b protocol.Stack) bool, want int) {
		t.Helper()
		if slot, ok := v.Best(isPickaxe, isBetter); slot != want || ok != (want > 0) {
			t.Errorf("%s: slot %d %v, not %d", what, slot, ok, want)
		}
	}
	v.Slots[10], v.Slots[5] = worn("iron_axe", 0), worn("iron_pickaxe", 0)
	check("only another thing, and one that it wears", isLessWorn, 0)
	v.Slots[OffhandSlot] = worn("iron_pickaxe", 9)
	check("in the other hand", nil, OffhandSlot)
	v.Slots[12] = worn("iron_pickaxe", 9)
	check("rather in the bag", nil, 12)
	v.Slots[37] = worn("iron_pickaxe", 9)
	check("rather in the row", isLessWorn, 37)
	v.Slots[40] = worn("iron_pickaxe", 9)
	check("rather in the hand", isLessWorn, 40)
	v.Slots[20] = worn("iron_pickaxe", 8)
	check("the better one", isLessWorn, 20)
	check("when none is better than another", nil, 40)
	if slot, ok := v.Find("iron_axe"); !ok || slot != 10 {
		t.Error("found the axe in", slot, ok)
	}
}
