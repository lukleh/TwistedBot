package skills

import (
	"cmp"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

// Room in the inventory, wherever the bot is. With a chest at home it puts away what it does not need. Without one, or
// when nothing fits there, a full inventory would end everything: it could not even make the table for its new home.

const (
	roomMade    = 3    // slots that are free afterwards
	roomRetryIn = 1200 // ticks; it can have picked up again what it has thrown away
)

// precious is what a player would be sorry for.
var precious = []string{"diamond", "emerald", "gold", "netherite", "enchanted", "ancient"}

// makeRoom is a need: when no slot is free and the chest does not help, it throws away what it needs the least, right
// where it stands.
func makeRoom(b *bot.Bot) func(*bot.Job) {
	h := housingOf(b)
	if !isAlone(b) || h.roomRetryAt > b.Ticks || freeSlots(b) > 0 || canPutAway(b) || len(leastNeeded(b)) == 0 ||
		comesBack(b) {
		return nil
	}
	return func(j *bot.Job) {
		h.roomRetryAt = b.Ticks + roomRetryIn
		standStill(j)
		slots, thrown := leastNeeded(b), map[string]int{}
		throwTo(j, sidesOfCell[:], slots[:min(len(slots), roomMade)], thrown)
		storingLog.Msg("thrown away {%s} to have room", listOf(thrown))
	}
}

func freeSlots(b *bot.Bot) (count int) {
	for _, item := range b.Inventory.Slots[bot.MainSlot:bot.OffhandSlot] {
		if item.IsEmpty() {
			count++
		}
	}
	return count
}

// canPutAway is whether it has a chest with room that has not refused it just now.
func canPutAway(b *bot.Bot) bool {
	_, _, ok := chestWithRoom(b)
	return ok && !livingOf(b).refusedNow(b)["put away"]
}

// leastNeeded are the slots with whole stacks of what the bot does not need: first the rubble, then the small stacks, and
// last what it would only get again for its stocks, such as a second helmet.
func leastNeeded(b *bot.Bot) (slots []int) {
	more := notNeeded(b)
	for slot := bot.MainSlot; slot < bot.OffhandSlot; slot++ {
		item := b.Inventory.Slots[slot]
		isPrecious := func(part string) bool { return strings.Contains(item.Name(), part) }
		if item.IsEmpty() || more[item.Name()] < item.Count || !isPlain(item) || slices.ContainsFunc(precious, isPrecious) {
			continue
		}
		more[item.Name()] -= item.Count
		slots = append(slots, slot)
	}
	all := stocks()
	worth := func(stack protocol.Stack) float64 { // in first stocks, 0 when it gets no more of it
		for _, s := range all {
			if slices.Contains(s.names, stack.Name()) && !isRubble(stack.Name()) {
				return float64(stack.Count) / float64(s.first)
			}
		}
		return 0
	}
	slices.SortStableFunc(slots, func(a, c int) int {
		one, other := b.Inventory.Slots[a], b.Inventory.Slots[c]
		if isRubble(one.Name()) != isRubble(other.Name()) {
			if isRubble(one.Name()) {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(worth(one), worth(other)), cmp.Compare(one.Count, other.Count))
	})
	return slots
}
