package skills

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Making items from others, in the four places of the inventory or at a crafting table.

const planksOfLog = 4

// leftBehind in the place where the item was used up, by craftRemainder in Items of the official game.
var leftBehind = map[string]string{"milk_bucket": "bucket", "water_bucket": "bucket", "lava_bucket": "bucket",
	"honey_bottle": "glass_bottle", "dragon_breath": "glass_bottle"}

// logNames are the logs of all trees, plankNames the planks from each, in the same order.
var logNames, plankNames = func() (logs, planks []string) {
	for _, name := range itemsNamed(isPlanks) {
		wood := strings.TrimSuffix(name, "_planks")
		for _, log := range itemsNamed(func(name string) bool { return name == wood+"_log" || name == wood+"_stem" }) {
			logs, planks = append(logs, log), append(planks, name)
		}
	}
	return logs, planks
}()

func isPlanks(name string) bool { return strings.HasSuffix(name, "_planks") }

func Craft(item string, count int, table *geom.Cell) bot.Order {
	return bot.Order{Skill: "craft", Args: map[string]any{"item_name": item, "count": count, "coords": table},
		Title: fmt.Sprintf("craft %d %s", count, item), Run: func(j *bot.Job) { craft(j, item, count, table) }}
}

// craft at least so many, because some recipes make more at once: at the crafting table, or without one when it is nil.
// Only from plain items: the bot does not use up what has a name or an enchantment.
func craft(j *bot.Job, item string, count int, table *geom.Cell) {
	defer j.Doing("craft %d %s", count, item)()
	recipes := plan.Recipes(item, table != nil)
	if len(recipes) == 0 {
		if len(plan.Recipes(item, true)) > 0 {
			routine.Fail(routine.NotFound, "I need a crafting table for %s", item)
		}
		routine.Fail(routine.NotFound, "there is no recipe for %s", item)
	}
	if table == nil {
		withInventory(j, func(w *window) { w.craft(item, count, 4, recipes) })
		return
	}
	if name := j.Bot.Grid.At(*table).Name; name != plan.Table {
		routine.Fail(routine.NotFound, "there is no crafting table at %v, but %s", *table, name)
	}
	withWindow(j, *table, func(w *window) { w.craft(item, count, 9, recipes) })
}

func (w *window) craft(item string, count, places int, recipes []plan.Recipe) {
	before, made := w.held(item), 0
	for made < count {
		failed := routine.Try(func() {
			best, ok := chooseMaking(recipes, count-made, w.roomFor(item), w.stock())
			if !ok {
				routine.Fail(routine.Missing, "I do not have what %s is made of", item)
			}
			made += w.craftOnce(item, places, best)
		})
		if failed != nil {
			if made = w.held(item) - before; made > 0 { // the table can be gone right after the last ones came
				routine.Fail(failed.Reason, "%s, I made only %d", failed.Detail, made)
			}
			panic(failed)
		}
	}
}

// makingOf is what goes where, and how many times it is made at once.
type makingOf struct {
	each, times int
	goes        []itemAt // to each place one kind of item
}

type itemAt struct {
	slot int
	item string
}

// chooseMaking is the recipe that makes the most of the wanted items at once.
func chooseMaking(recipes []plan.Recipe, count, room int, stock map[string]int) (best makingOf, ok bool) {
	for _, recipe := range recipes {
		for times := min((count+recipe.Each-1)/recipe.Each, stackSize, max(1, room/recipe.Each)); times > 0; times-- {
			if times*recipe.Each <= best.times*best.each {
				break
			}
			if goes, fits := fillPlaces(recipe.Places, times, stock); fits {
				best, ok = makingOf{recipe.Each, times, goes}, true
				break
			}
		}
	}
	return best, ok
}

// stock of plain items by their names.
func (w *window) stock() map[string]int {
	content, stock := w.content(), map[string]int{}
	for _, slot := range w.shared() {
		if stack := content[slot]; isPlain(stack) {
			stock[stack.Name()] += stack.Count
		}
	}
	return stock
}

// isPlain is without a name, an enchantment or damage.
func isPlain(stack protocol.Stack) bool { return !stack.IsEmpty() && stack.Changes == "" }

// fillPlaces chooses what goes where, for those places first for which there is the least choice.
func fillPlaces(places []plan.Place, times int, stock map[string]int) (goes []itemAt, ok bool) {
	left := maps.Clone(stock)
	places = slices.Clone(places)
	slices.SortStableFunc(places, func(a, b plan.Place) int { return len(a.Items) - len(b.Items) })
	for _, place := range places {
		best := ""
		for _, item := range place.Items {
			if left[item] >= times && left[item] > left[best] && protocol.ItemNamed(item).MaxStack() >= times {
				best = item
			}
		}
		if best == "" {
			return nil, false
		}
		left[best] -= times
		goes = append(goes, itemAt{place.Slot, best})
	}
	return goes, true
}

// roomBeside is how many more go to the stacks that are there already.
func (w *window) roomBeside(item string) (room int) {
	content := w.content()
	for _, slot := range w.shared() {
		if stack := content[slot]; isPlain(stack) && stack.Name() == item {
			room += stack.MaxStack() - stack.Count
		}
	}
	return room
}

func (w *window) emptySlots() (count int) {
	content := w.content()
	for _, slot := range w.shared() {
		if content[slot].IsEmpty() {
			count++
		}
	}
	return count
}

func (w *window) roomFor(item string) int {
	return w.roomBeside(item) + w.emptySlots()*protocol.ItemNamed(item).MaxStack()
}

func (w *window) hasRoomFor(items map[string]int) bool {
	slots := 0
	for item, count := range items {
		most := protocol.ItemNamed(item).MaxStack()
		slots += (max(0, count-w.roomBeside(item)) + most - 1) / most
	}
	return slots <= w.emptySlots()
}

func (w *window) craftOnce(item string, places int, making makingOf) int {
	comes := map[string]int{item: making.each * making.times}
	for _, goes := range making.goes {
		w.fill(goes, making.times)
		if left := leftBehind[goes.item]; left != "" {
			comes[left] += making.times
		}
	}
	if made := w.content()[bot.CraftedSlot]; made.IsEmpty() || made.Name() != item || made.Count != making.each {
		routine.Fail(routine.Refused, "the server makes %v of it", made)
	}
	if !w.hasRoomFor(comes) { // the rest would fall to the ground
		routine.Fail(routine.Refused, "I have no room for %s", item)
	}
	before := w.held(item)
	w.click(bot.CraftedSlot, 0, bot.QuickMove) // makes it until something is used up
	w.waitForAnswers()
	content := w.content()
	for slot := 1; slot <= places; slot++ {
		if !content[slot].IsEmpty() { // an empty bucket
			w.click(slot, 0, bot.QuickMove)
		}
	}
	w.waitForAnswers()
	got := w.held(item) - before
	if got <= 0 {
		routine.Fail(routine.Refused, "I did not get %s", item)
	}
	return got
}

// fill one place with so many, from more stacks when needed.
func (w *window) fill(goes itemAt, count int) {
	for {
		content := w.content()
		there := content[goes.slot]
		if !there.IsEmpty() && there.Name() != goes.item {
			routine.Fail(routine.Refused, "there is still %v in %s", there, w.title)
		}
		if there.Count >= count {
			return
		}
		shared := w.shared()
		i := slices.IndexFunc(shared, func(slot int) bool { return isPlain(content[slot]) && content[slot].Name() == goes.item })
		if i < 0 {
			routine.Fail(routine.Missing, "I have no more %s", goes.item)
		}
		available := content[shared[i]].Count
		w.carry(shared[i], goes.slot, min(count-there.Count, available), available)
		if now := w.content()[goes.slot]; now.IsEmpty() || now.Name() != goes.item || now.Count <= there.Count {
			routine.Fail(routine.Refused, "%s does not go to %s", goes.item, w.title)
		}
	}
}

// makePlanks so that the bot has so many in all, of whatever logs it has.
func makePlanks(j *bot.Job, count int) {
	for i, log := range logNames {
		counts := j.Bot.Inventory.Counts()
		missing := count
		for _, planks := range plankNames {
			missing -= counts[planks]
		}
		if missing <= 0 {
			return
		}
		if counts[log] > 0 {
			craft(j, plankNames[i], min(missing, planksOfLog*counts[log]), nil)
		}
	}
}
