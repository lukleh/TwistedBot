package bot

import (
	"maps"
	"slices"

	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

// Slots of the window with the inventory: 0 crafted item, 1-4 crafting, 5-8 armour, 9-35 the main part, 36-44 the row at
// the bottom of the screen, 45 the other hand.
const (
	playerWindow = 0
	slotCount    = 46
	CraftedSlot  = 0
	MainSlot     = 9
	FirstRowSlot = 36
	OffhandSlot  = 45
	sharedSlots  = OffhandSlot - MainSlot // in every other window too; changes come only for that one
	outside      = -999
)

// What a click does
const (
	Click = iota
	QuickMove
	Swap
	Clone
	Throw
)

var inventoryLog = logbook.Log("INVENTORY")

// after the shared slots; in the other windows those are the last
var slotsAfterShared = map[string]int{"crafter_3x3": 1}

// Window is an opened chest, furnace and so on.
type Window struct {
	ID          int
	Menu        string                   // see gamedata.Menus, empty for an animal
	Slots       []protocol.Stack         // without the shared ones, nil until the server has sent them
	Data        map[int]int              // numbers that it shows
	Offers      *protocol.MerchantOffers // of a trader, nil until the server has sent them. Their uses are of when it did
	firstShared int                      // -1 until the server has sent the slots
	after       int
}

// Inventory is what the bot carries. The server decides about it; the bot only clicks and waits for the answer.
type Inventory struct {
	Slots      [slotCount]protocol.Stack
	ActiveSlot int // of the row at the bottom, from 0
	Cursor     protocol.Stack
	Window     *Window        // nil when none is open
	PickedUp   map[string]int // how many of each item since the connection was made; never less than it was
	Unanswered int            // clicks

	bot           *Bot
	answer        map[string]int // what CountedByServer returns
	unwantedUntil int            // tick; who has clicked on the block is gone before the window is open
	closed        *Window        // the last one; answers for it can still come
}

func newInventory(b *Bot) *Inventory { return &Inventory{bot: b, PickedUp: map[string]int{}} }

// sum is another number when something in the slots has changed, but not when a tool or armor has only worn off.
func (v *Inventory) sum() (out uint64) {
	for slot := range v.Slots {
		if stack := &v.Slots[slot]; !stack.IsEmpty() {
			out = out*31 + uint64(slot)<<32 + uint64(stack.ID)<<16 + uint64(stack.Count)
		}
	}
	return out
}

// ---- from the server

func (v *Inventory) opened(id int, menu string) {
	v.Window = &Window{ID: id, Menu: menu, Data: map[int]int{}, firstShared: -1, after: slotsAfterShared[menu]}
	v.Unanswered = 0 // the server ignores clicks to another window
	if v.bot.Ticks < v.unwantedUntil {
		v.CloseWindow()
	}
}

// windowClosed: what was on the cursor goes back to the inventory or falls to the ground.
func (v *Inventory) windowClosed() {
	if v.Window != nil {
		v.closed = v.Window
	}
	v.Window, v.Cursor = nil, protocol.Stack{}
	v.Unanswered = 0 // the server says nothing to clicks in a window that is not there
}

// other is the window with the number, open or just closed.
func (v *Inventory) other(id int) *Window {
	if v.Window != nil {
		if v.Window.ID == id {
			return v.Window
		}
		return nil
	}
	if v.closed != nil && v.closed.ID == id {
		return v.closed
	}
	return nil
}

// setAll: the server does not send the shared slots again after a window is closed. So they count from that one too.
func (v *Inventory) setAll(e protocol.ContainerSetContent) {
	if e.Window == playerWindow {
		if len(e.Slots) != slotCount {
			inventoryLog.Msg("the inventory has %d slots", len(e.Slots))
			return
		}
		v.Cursor = e.Carried
		v.Slots = [slotCount]protocol.Stack(e.Slots)
		if v.Unanswered = max(0, v.Unanswered-1); v.Unanswered == 0 {
			v.answer = v.count()
		}
		return
	}
	w := v.other(e.Window)
	if w == nil {
		return
	}
	first := len(e.Slots) - w.after - sharedSlots
	if first < 0 { // a lectern: the slot of the book and nothing of the player
		if w == v.Window {
			w.firstShared, w.Slots, v.Cursor = len(e.Slots), e.Slots, e.Carried
			v.Unanswered = max(0, v.Unanswered-1)
		}
		return
	}
	w.firstShared = first
	copy(v.Slots[MainSlot:OffhandSlot], e.Slots[first:])
	if w == v.Window {
		w.Slots = append(slices.Clone(e.Slots[:first]), e.Slots[first+sharedSlots:]...)
		v.Cursor = e.Carried
		v.Unanswered = max(0, v.Unanswered-1)
	}
}

func (v *Inventory) setOne(e protocol.ContainerSetSlot) {
	if e.Window == playerWindow {
		if e.Slot >= 0 && e.Slot < slotCount {
			v.Slots[e.Slot] = e.Stack
		}
		return
	}
	w := v.other(e.Window)
	if w == nil || w.firstShared < 0 {
		return
	}
	place := e.Slot - w.firstShared
	switch {
	case e.Slot < 0 || place >= sharedSlots && e.Slot-sharedSlots >= len(w.Slots):
	case place < 0:
		if w.Slots != nil {
			w.Slots[e.Slot] = e.Stack
		}
	case place < sharedSlots:
		v.Slots[MainSlot+place] = e.Stack
	case w.Slots != nil:
		w.Slots[e.Slot-sharedSlots] = e.Stack
	}
}

// setByIndex: the numbers that the server uses for the inventory of the player differ from those of the window.
func (v *Inventory) setByIndex(e protocol.SetPlayerInventory) {
	switch i := e.Index; {
	case i < 0 || i > 40:
	case i < 9:
		v.Slots[FirstRowSlot+i] = e.Stack
	case i < 36:
		v.Slots[i] = e.Stack
	case i < 40:
		v.Slots[44-i] = e.Stack
	default:
		v.Slots[OffhandSlot] = e.Stack
	}
}

// ---- questions

// Held is what the bot has in its hand.
func (v *Inventory) Held() protocol.Stack { return v.Slots[FirstRowSlot+v.ActiveSlot] }

// Occupied are the slots with something, without the crafted item.
func (v *Inventory) Occupied() (slots []int) {
	for i, stack := range v.Slots {
		if i != CraftedSlot && !stack.IsEmpty() {
			slots = append(slots, i)
		}
	}
	return slots
}

// count is how many of each item there are, less those picked up.
func (v *Inventory) count() map[string]int {
	counts := map[string]int{}
	for _, stack := range append(slices.Clone(v.Slots[CraftedSlot+1:]), v.Cursor) {
		if !stack.IsEmpty() {
			counts[stack.Name()] += stack.Count
		}
	}
	for name, picked := range v.PickedUp {
		counts[name] -= picked
	}
	return counts
}

// Answer is what the server has said after AskForContent, how many of each item less those picked up. Not ok until then.
func (v *Inventory) Answer() (counts map[string]int, ok bool) {
	return maps.Clone(v.answer), v.answer != nil
}

// Counts are all items that the bot carries, by the name.
func (v *Inventory) Counts() map[string]int {
	counts := map[string]int{}
	for _, slot := range v.Occupied() {
		counts[v.Slots[slot].Name()] += v.Slots[slot].Count
	}
	return counts
}

// IsInRow says whether the slot is in the bottom row, where the bot can hold it.
func IsInRow(slot int) bool { return FirstRowSlot <= slot && slot < OffhandSlot }

// Find is a slot with the item, one in the bottom row if possible.
func (v *Inventory) Find(name string) (slot int, ok bool) {
	return v.Best(func(stack protocol.Stack) bool { return stack.Name() == name }, nil)
}

// Best is the slot with the stack that is right, and better than all others that are. Of those that are as good as each
// other it is the one in the hand, then one in the bottom row, and that in the other hand comes last. isBetter is nil when
// all are as good. What somebody wears does not count.
func (v *Inventory) Best(isRight func(protocol.Stack) bool, isBetter func(a, b protocol.Stack) bool) (slot int, ok bool) {
	try := func(i int) {
		if stack := v.Slots[i]; !stack.IsEmpty() && isRight(stack) && (!ok || isBetter != nil && isBetter(stack, v.Slots[slot])) {
			slot, ok = i, true
		}
	}
	try(FirstRowSlot + v.ActiveSlot)
	for i := FirstRowSlot; i < OffhandSlot; i++ {
		try(i)
	}
	for i := MainSlot; i < FirstRowSlot; i++ {
		try(i)
	}
	try(OffhandSlot)
	return slot, ok
}

// ---- clicks

// Click in the window with the inventory. The server sends the whole content after every click, so there is one answer
// to each, and when all have come, the server has done them all.
func (v *Inventory) Click(slot, button, mode int) {
	v.CloseWindow()
	v.Unanswered++
	v.answer = nil
	v.bot.Game.Click(playerWindow, slot, button, mode)
}

// ClickWindow is in the opened window, with its numbers of the slots. The left button (0) takes the stack, puts it down
// or changes it for what is there; the right one (1) puts down one item. QuickMove sends a stack to the other part of
// the window.
func (v *Inventory) ClickWindow(slot, button, mode int) {
	if v.Window != nil {
		v.Unanswered++
		v.bot.Game.Click(v.Window.ID, slot, button, mode)
	}
}

// AskForContent with a click that does nothing else.
func (v *Inventory) AskForContent() { v.Click(outside, 0, Clone) }

func (v *Inventory) PutAwayCursor() {
	for i := MainSlot; i < OffhandSlot; i++ {
		if v.Slots[i].IsEmpty() {
			v.Click(i, 0, Click)
			return
		}
	}
}

// CloseWindow: the server ignores clicks to the inventory while another window is open.
func (v *Inventory) CloseWindow() {
	if v.Window != nil {
		v.bot.Game.CloseWindow(v.Window.ID)
		v.windowClosed()
	}
}

// ThrowOne does nothing when there is something on the cursor.
func (v *Inventory) ThrowOne(slot int) { v.Click(slot, 0, Throw) }

// Drop throws the whole stack away.
func (v *Inventory) Drop(slot int) {
	if !v.Cursor.IsEmpty() {
		v.Click(outside, 0, Click)
		v.Cursor = protocol.Stack{}
	}
	v.Click(slot, 1, Throw)
}

// Hold takes what is in the slot into the hand. Out of the row it swaps it with a slot there, an empty one if possible.
func (v *Inventory) Hold(slot int) {
	if IsInRow(slot) {
		v.ActiveSlot = slot - FirstRowSlot
	} else {
		row := v.Slots[FirstRowSlot:OffhandSlot]
		if i := slices.IndexFunc(row, protocol.Stack.IsEmpty); i >= 0 {
			v.ActiveSlot = i
		}
		v.Click(slot, v.ActiveSlot, Swap)
	}
	v.bot.Game.Hold(v.ActiveSlot)
}

// ---- an opened window

// Unwanted: if a window opens in the next ticks, it is closed at once. 0 when the bot wants it.
func (v *Inventory) Unwanted(ticks int) { v.unwantedUntil = v.bot.Ticks + ticks }

// CountShared is how many of the item there are in the slots that every window shows.
func (v *Inventory) CountShared(name string) (count int) {
	for _, stack := range v.Slots[MainSlot:OffhandSlot] {
		if !stack.IsEmpty() && stack.Name() == name {
			count += stack.Count
		}
	}
	return count
}

// Content are all slots of the opened window, by the numbers that ClickWindow needs. The shared ones are from first to
// before end. Nil until the server has sent them.
func (v *Inventory) Content() (all []protocol.Stack, first, end int) {
	w := v.Window
	if w == nil || w.Slots == nil {
		return nil, 0, 0
	}
	all = append(append(slices.Clone(w.Slots[:w.firstShared]), v.Slots[MainSlot:OffhandSlot]...), w.Slots[w.firstShared:]...)
	return all, w.firstShared, w.firstShared + sharedSlots
}
