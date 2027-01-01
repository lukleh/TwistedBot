package skills

import (
	"fmt"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Chests, furnaces and other blocks with a window: what the bot puts there and what it takes. Only the content that the
// server sends says what has really moved, because hoppers and other players use them too.

const (
	mostRounds = 100 // stacks for one order

	// Slots of a furnace
	inputSlot  = 0
	fuelSlot   = 1
	resultSlot = 2

	burning       = 0 // number of the window: ticks until the fuel is burnt
	cooked        = 2 // ticks of the piece that is in the fire now, only for the debug log
	toCook        = 3 // and how many it needs
	fuelReserve   = 8 // pieces in the furnace; the worst, bamboo in a smoker, burns 25 ticks
	smeltingTicks = 200
	checkTicks    = 20
	stackSize     = 64

	playerWindow = 0 // number of the one with the inventory
)

func isFurnace(name string) bool {
	return name == "furnace" || name == "blast_furnace" || name == "smoker"
}

// window that the bot has opened.
type window struct {
	j         *bot.Job
	opened    *bot.Window // nil for the one with the inventory
	title     string
	isFurnace bool
}

// withWindow opens the block, and closes it at the end, whatever happens.
func withWindow(j *bot.Job, cell geom.Cell, do func(w *window)) {
	inventory := j.Bot.Inventory
	inventory.CloseWindow()
	inventory.Unwanted(0)
	name := j.Bot.Grid.At(cell).Name
	defer j.Doing("%s at %v", name, cell)()
	defer func() {
		if inventory != j.Bot.Inventory { // the bot has connected again
			return
		}
		if inventory.Window == nil {
			inventory.Unwanted(mostAnswerTicks) // it can still open
		}
		inventory.CloseWindow()
	}()
	useBlock(j, cell)
	j.Until(func() bool { all, _, _ := inventory.Content(); return all != nil }, mostAnswerTicks, routine.Refused,
		"%s at %v does not open", name, cell)
	do(&window{j, inventory.Window, fmt.Sprintf("%s at %v", name, cell), isFurnace(name)})
}

// withInventory uses the window with what the bot wears, which is open while no other is. At the end the server puts back
// what is left in the places for crafting, as for a player who closes it.
func withInventory(j *bot.Job, do func(w *window)) {
	inventory, game := j.Bot.Inventory, j.Bot.Game
	inventory.CloseWindow()
	w := &window{j: j, title: "my inventory"}
	defer func() {
		if inventory == j.Bot.Inventory { // otherwise the bot has connected again
			game.CloseWindow(playerWindow)
		}
	}()
	if inventory.Cursor.IsEmpty() {
		inventory.AskForContent()
	} else {
		inventory.PutAwayCursor()
	}
	w.waitForAnswers()
	do(w)
}

func (w *window) inventory() *bot.Inventory { return w.j.Bot.Inventory }

// slots with their content, by the numbers for a click. The shared ones are from first to before end.
func (w *window) slots() (all []protocol.Stack, first, end int) {
	if w.opened == nil {
		return slices.Clone(w.inventory().Slots[:]), bot.MainSlot, bot.OffhandSlot
	}
	return w.inventory().Content()
}

// check: the server closes it when the block is broken, or when somebody pushes the bot away.
func (w *window) check() {
	if w.inventory().Window != w.opened {
		routine.Fail(routine.Moved, "%s was closed", w.title)
	}
}

func (w *window) click(slot, button, mode int) {
	w.check()
	if w.opened == nil {
		w.inventory().Click(slot, button, mode)
	} else {
		w.inventory().ClickWindow(slot, button, mode)
	}
}

func (w *window) waitForAnswers() {
	w.j.Until(func() bool { w.check(); return w.inventory().Unanswered == 0 }, mostAnswerTicks, routine.Refused,
		"the server does not answer my clicks")
}

func (w *window) content() []protocol.Stack {
	w.check()
	all, _, _ := w.slots()
	return all
}

// shared are the slots of the inventory, own the others.
func (w *window) shared() (slots []int) {
	_, first, end := w.slots()
	for slot := first; slot < end; slot++ {
		slots = append(slots, slot)
	}
	return slots
}

func (w *window) own() (slots []int) {
	all, first, end := w.slots()
	for slot := range all {
		if slot < first || slot >= end {
			slots = append(slots, slot)
		}
	}
	return slots
}

// held by the bot, without what it picks up meanwhile.
func (w *window) held(name string) int {
	inventory := w.inventory()
	count := inventory.CountShared(name) - inventory.PickedUp[name]
	if cursor := inventory.Cursor; !cursor.IsEmpty() && cursor.Name() == name {
		count += cursor.Count
	}
	return count
}

// move so many from the ones to the others. It returns how many it could, by what the bot has then. A result comes as a
// whole, because it cannot be put back.
func (w *window) move(name string, count int, from, to []int) int {
	if len(from) == 0 {
		return 0
	}
	gives := slices.Contains(w.shared(), from[0])
	start := w.held(name)
	moved := func() int {
		if gives {
			return start - w.held(name)
		}
		return w.held(name) - start
	}
	if w.isFurnace { // with the same in hand, a click takes the result
		to = slices.DeleteFunc(slices.Clone(to), func(slot int) bool { return slot == resultSlot })
	}
	for range mostRounds {
		before := moved()
		left := count - before
		if left <= 0 {
			break
		}
		content := w.content()
		i := slices.IndexFunc(from, func(slot int) bool { return !content[slot].IsEmpty() && content[slot].Name() == name })
		if i < 0 {
			break
		}
		source := from[i]
		stack := content[source]
		target, ok := placeFor(stack, content, to)
		if !ok {
			break
		}
		if w.isFurnace && source == resultSlot { // what has no room stays there
			w.click(source, 0, bot.QuickMove)
			w.waitForAnswers()
		} else {
			w.carry(source, target, min(left, stack.Count), stack.Count)
		}
		if moved() <= before {
			break // the server does not want it there
		}
	}
	return max(0, moved())
}

// placeFor the stack: first where the same is. What does not fit there goes back.
func placeFor(stack protocol.Stack, content []protocol.Stack, slots []int) (slot int, ok bool) {
	for _, slot := range slots {
		if other := content[slot]; !other.IsEmpty() && other.Item == stack.Item && other.Count < stack.MaxStack() {
			return slot, true
		}
	}
	for _, slot := range slots {
		if content[slot].IsEmpty() {
			return slot, true
		}
	}
	return 0, false
}

// carry so many of the available ones. What is not to be moved goes back. At the end the cursor is empty, or the window
// is closed, which does the same.
func (w *window) carry(source, target, count, available int) {
	inventory := w.inventory()
	if !inventory.Cursor.IsEmpty() {
		routine.Fail(routine.Refused, "I hold %v", inventory.Cursor)
	}
	w.click(source, 0, bot.Click)
	if count == available {
		w.click(target, 0, bot.Click)
	} else {
		for range count {
			w.click(target, 1, bot.Click)
		}
	}
	w.waitForAnswers()
	if !inventory.Cursor.IsEmpty() { // with an empty hand it would take what has come there meanwhile
		w.click(source, 0, bot.Click)
		w.waitForAnswers()
	}
	for !inventory.Cursor.IsEmpty() { // somebody else has put something there
		slot, ok := placeFor(inventory.Cursor, w.content(), w.shared())
		if !ok {
			routine.Fail(routine.Refused, "%v does not go to %s", inventory.Cursor, w.title)
		}
		w.click(slot, 0, bot.Click)
		w.waitForAnswers()
	}
}

// ---- chests

func Put(item string, count int, cell geom.Cell) bot.Order {
	return bot.Order{Skill: "put", Args: map[string]any{"item_name": item, "count": count, "coords": cell},
		Title: fmt.Sprintf("put %d %s to %v", count, item, cell), Run: func(j *bot.Job) { put(j, item, count, cell) }}
}

func put(j *bot.Job, item string, count int, cell geom.Cell) {
	if held := j.Bot.Inventory.CountShared(item); held < count {
		routine.Fail(routine.Missing, "I have only %d %s", held, item)
	}
	withWindow(j, cell, func(w *window) {
		if moved := w.move(item, count, w.shared(), w.own()); moved < count {
			routine.Fail(routine.Refused, "only %d %s could get to %s", moved, item, w.title)
		}
	})
}

func Take(item string, count int, cell geom.Cell) bot.Order {
	return bot.Order{Skill: "take", Args: map[string]any{"item_name": item, "count": count, "coords": cell},
		Title: fmt.Sprintf("take %d %s from %v", count, item, cell), Run: func(j *bot.Job) { take(j, item, count, cell) }}
}

func take(j *bot.Job, item string, count int, cell geom.Cell) {
	withWindow(j, cell, func(w *window) {
		moved := w.move(item, count, w.own(), w.shared())
		if moved >= count {
			return
		}
		reason := routine.Missing
		for _, slot := range w.own() {
			if stack := w.content()[slot]; !stack.IsEmpty() && stack.Name() == item {
				reason = routine.Refused
			}
		}
		routine.Fail(reason, "I got only %d %s from %s", moved, item, w.title)
	})
}

// ---- furnaces

// Smelt waits beside the furnace. To do something else meanwhile, see loadFurnace and emptyFurnace.
func Smelt(item string, count int, fuel string, cell geom.Cell) bot.Order {
	return bot.Order{Skill: "smelt", Args: map[string]any{"item_name": item, "count": count, "fuel": fuel, "coords": cell},
		Title: fmt.Sprintf("smelt %d %s at %v", count, item, cell), Run: func(j *bot.Job) { smelt(j, item, count, fuel, cell) }}
}

func checkFurnace(j *bot.Job, item string, count int, cell geom.Cell) {
	if name := j.Bot.Grid.At(cell).Name; !isFurnace(name) {
		routine.Fail(routine.NotFound, "there is no furnace at %v, but %s", cell, name)
	}
	if held := j.Bot.Inventory.CountShared(item); held < count {
		routine.Fail(routine.Missing, "I have only %d %s", held, item)
	}
}

func (w *window) wantsEmpty() {
	content := w.content()
	for _, slot := range []int{inputSlot, fuelSlot, resultSlot} {
		if !content[slot].IsEmpty() {
			routine.Fail(routine.Blocked, "%s is not empty", w.title)
		}
	}
}

// loadFurnace puts in at most a stack with all the fuel that it needs, and leaves it to burn. BurnTicks is how long one
// piece of the fuel burns. It returns after how many ticks all is done. What is still in there from before, and does not
// burn, it takes out first.
func loadFurnace(j *bot.Job, item string, count int, fuel string, burnTicks int, cell geom.Cell) (ticks int) {
	count = min(count, stackSize)
	checkFurnace(j, item, count, cell)
	perItem := smeltingTicks
	if name := j.Bot.Grid.At(cell).Name; name != "furnace" {
		perItem /= 2
		burnTicks /= 2
	}
	pieces := (count*perItem + burnTicks - 1) / burnTicks
	spare := j.Bot.Inventory.CountShared(fuel)
	if fuel == item {
		spare -= count
	}
	if spare < pieces {
		routine.Fail(routine.Missing, "I need %d %s to burn and have %d", pieces, fuel, max(0, spare))
	}
	withWindow(j, cell, func(w *window) {
		if !w.isBusy() {
			w.takeBack(resultSlot, inputSlot, fuelSlot)
		}
		w.wantsEmpty()
		failed := routine.Try(func() {
			if put := w.move(fuel, pieces, w.shared(), []int{fuelSlot}); put < pieces {
				routine.Fail(routine.Refused, "%s does not go to %s", fuel, w.title)
			}
			if put := w.move(item, count, w.shared(), []int{inputSlot}); put < count {
				routine.Fail(routine.Refused, "%s does not go to %s", item, w.title)
			}
		})
		if failed != nil {
			w.takeBack(inputSlot, fuelSlot)
			panic(failed)
		}
	})
	return count * perItem
}

// emptyFurnace takes what is done. It returns how many results, and whether something is still being smelted there.
func emptyFurnace(j *bot.Job, cell geom.Cell) (results int, isBusy bool) {
	withWindow(j, cell, func(w *window) {
		if result := w.content()[resultSlot]; !result.IsEmpty() {
			if results = w.move(result.Name(), result.Count, []int{resultSlot}, w.shared()); results == 0 {
				routine.Fail(routine.Refused, "I have no room for %s", result.Name())
			}
		}
		if isBusy = w.isBusy(); !isBusy {
			w.takeBack(inputSlot, fuelSlot)
		}
	})
	return results, isBusy
}

// isBusy is whether something is being smelted there.
func (w *window) isBusy() bool {
	content := w.content()
	return !content[inputSlot].IsEmpty() && (w.opened.Data[burning] > 0 || !content[fuelSlot].IsEmpty())
}

// smelt puts it in with some fuel, waits and takes what comes out. The furnace has to be empty.
func smelt(j *bot.Job, item string, count int, fuel string, cell geom.Cell) {
	checkFurnace(j, item, count, cell)
	withWindow(j, cell, func(w *window) {
		w.wantsEmpty()
		if failed := routine.Try(func() { w.smelt(item, count, fuel) }); failed != nil {
			if w.inventory().Window == w.opened {
				w.takeBack(fuelSlot, resultSlot, inputSlot)
			}
			panic(failed)
		}
	})
}

func (w *window) smelt(item string, count int, fuel string) {
	inventory := w.inventory()
	done, waited, seen, toDo := 0, 0, 0, count // seen: results in the furnace
	defer w.j.WaitingFor(0, "%v", routine.Changing(func() string {
		return fmt.Sprintf("%d of %d results from %s at %s; %s; nothing new for %d of %d ticks", done+seen, count, item, w.title,
			w.fire(), waited, 2*smeltingTicks)
	}))()
	for done < count {
		content := w.content()
		if result := content[resultSlot]; !result.IsEmpty() && content[inputSlot].IsEmpty() {
			if toDo == 0 { // before the result gets the place that the fuel had
				w.takeBack(fuelSlot)
				if left := w.content()[fuelSlot]; !left.IsEmpty() {
					routine.Fail(routine.Refused, "I have no room for %s", left.Name())
				}
			}
			got := w.move(result.Name(), result.Count, []int{resultSlot}, w.shared())
			if got == 0 {
				routine.Fail(routine.Refused, "I have no room for %s", result.Name())
			}
			done, waited, seen = done+got, 0, 0
			continue
		}
		if content[inputSlot].IsEmpty() && toDo > 0 {
			put := w.move(item, min(toDo, stackSize), w.shared(), []int{inputSlot})
			if put == 0 {
				routine.Fail(routine.Refused, "%s does not go to %s", item, w.title)
			}
			toDo -= put
			continue
		}
		if there := content[fuelSlot]; !there.IsEmpty() && there.Name() != fuel {
			w.takeBack(fuelSlot) // the bucket of the lava
		}
		spare := inventory.CountShared(fuel)
		if fuel == item {
			spare -= toDo
		}
		w.addFuel(fuel, spare)
		w.j.Wait(checkTicks)
		before := seen
		seen = w.content()[resultSlot].Count
		waited += checkTicks
		if seen > before {
			waited = 0
		}
		if waited > 2*smeltingTicks {
			routine.Fail(routine.Refused, "nothing comes from %s in %s", item, w.title)
		}
	}
}

// fire is what is in the furnace, and how far it is.
func (w *window) fire() string {
	if w.inventory().Window != w.opened {
		return "it is not open any more"
	}
	content, _, _ := w.slots()
	if len(content) <= resultSlot {
		return "the server has not said what is in it"
	}
	fire := "no fire"
	if w.opened.Data[burning] > 0 {
		fire = "it burns"
	}
	if all := w.opened.Data[toCook]; all > 0 { // in tenths, else there would be something new in each tick
		fire += fmt.Sprintf(", the next one is done to %d%%", 10*(10*w.opened.Data[cooked]/all))
	}
	return fmt.Sprintf("in it %v, fuel %v, results %v, %s", content[inputSlot], content[fuelSlot], content[resultSlot], fire)
}

// addFuel keeps a reserve in the furnace, so that the fire does not go out before the bot sees it: then what is half
// cooked cools down. The furnace takes a piece only when it needs one, and at the end the bot takes back what is left.
func (w *window) addFuel(fuel string, spare int) {
	there := w.content()[fuelSlot].Count
	if there > fuelReserve/2 {
		return
	}
	added := w.move(fuel, min(spare, fuelReserve-there), w.shared(), []int{fuelSlot})
	if there == 0 && added == 0 && w.opened.Data[burning] == 0 {
		routine.Fail(routine.Missing, "I have no %s to burn", fuel)
	}
}

func (w *window) takeBack(slots ...int) {
	for _, slot := range slots {
		if stack := w.content()[slot]; !stack.IsEmpty() {
			w.move(stack.Name(), stack.Count, []int{slot}, w.shared())
		}
	}
}
