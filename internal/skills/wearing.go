package skills

import (
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Putting on the best armor that the bot has, and a shield in the other hand, which is kept free for it.

var wearingLog = logbook.Log("WEARING")

const (
	firstArmorSlot = 5
	aShield        = "shield"
)

var (
	armorPieces    = [...]string{"helmet", "chestplate", "leggings", "boots"}                                       // in the order of their slots
	armorMaterials = []string{"leather", "copper", "golden", "chainmail", "turtle", "iron", "diamond", "netherite"} // the best one last
)

// worthOfArmor is 0 for nothing, or what is no armor for there.
func worthOfArmor(item protocol.Stack, piece string) int {
	if item.IsEmpty() {
		return 0
	}
	material, ok := strings.CutSuffix(item.Name(), "_"+piece)
	if !ok {
		return 0
	}
	return slices.Index(armorMaterials, material) + 1
}

// wearsIron is whether all it wears is of iron or better.
func wearsIron(b *bot.Bot) bool {
	for i, piece := range armorPieces {
		if worthOfArmor(b.Inventory.Slots[firstArmorSlot+i], piece) <= slices.Index(armorMaterials, "iron") {
			return false
		}
	}
	return true
}

// betterArmor is something better than what the bot wears: the slot where it is, and the one to wear it.
func betterArmor(v *bot.Inventory) (slot, wornSlot int, ok bool) {
	for i, piece := range armorPieces {
		best := worthOfArmor(v.Slots[firstArmorSlot+i], piece)
		for at := bot.MainSlot; at < bot.OffhandSlot; at++ {
			if worth := worthOfArmor(v.Slots[at], piece); worth > best {
				best, slot, wornSlot, ok = worth, at, firstArmorSlot+i, true
			}
		}
		if ok {
			break
		}
	}
	return slot, wornSlot, ok
}

// armor is a need that does not move the bot.
func armor(b *bot.Bot) func(*bot.Job) {
	if !canStarve(b) {
		return nil
	}
	if _, _, ok := betterArmor(b.Inventory); ok {
		return wearTheBest
	}
	if _, ok := spareShield(b.Inventory); ok {
		return takeShield
	}
	return nil
}

// spareShield is where the bot has one that it could take into the other hand. The one there is used until it breaks.
func spareShield(v *bot.Inventory) (slot int, ok bool) {
	isShield := func(stack protocol.Stack) bool { return !stack.IsEmpty() && stack.Name() == aShield }
	if isShield(v.Slots[bot.OffhandSlot]) {
		return 0, false
	}
	i := slices.IndexFunc(v.Slots[bot.MainSlot:bot.OffhandSlot], isShield)
	return bot.MainSlot + i, i >= 0
}

// takeShield changes places with whatever is in the other hand.
func takeShield(j *bot.Job) {
	v := j.Bot.Inventory
	slot, ok := spareShield(v)
	if !ok {
		return
	}
	v.Click(slot, protocol.OffHandSlot, bot.Swap)
	j.Until(func() bool { return v.Unanswered == 0 }, eatAnswerTicks, routine.Refused, "the server does not answer")
	if now := v.Slots[bot.OffhandSlot]; now.IsEmpty() || now.Name() != aShield {
		routine.Fail(routine.Refused, "I cannot take my shield into the other hand")
	}
	wearingLog.Msg("I hold my shield")
}

// wearTheBest changes places with what the bot wears, so that needs no room.
func wearTheBest(j *bot.Job) {
	v := j.Bot.Inventory
	for {
		slot, wornSlot, ok := betterArmor(v)
		if !ok {
			return
		}
		name := v.Slots[slot].Name()
		v.Hold(slot)
		v.Click(wornSlot, v.ActiveSlot, bot.Swap)
		j.Until(func() bool { return v.Unanswered == 0 }, eatAnswerTicks, routine.Refused, "the server does not answer")
		if now := v.Slots[wornSlot]; now.IsEmpty() || now.Name() != name {
			routine.Fail(routine.Refused, "I cannot put on my %s", name)
		}
		wearingLog.Msg("I wear %s", name)
	}
}
