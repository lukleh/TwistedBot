package skills

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// The chest at home: what the bot does not need to carry, and what it gets back from there. It remembers what is in it, so
// that it can count on that when it plans. It looks again each time it opens it, because others can use the chest too.

var storingLog = logbook.Log("STORING")

const (
	fewFree    = 8 // slots; with fewer it puts things away
	manyStacks = 6 // that it does not need, which are worth the way
)

// kept are so many of all of these together that the bot carries. At least as many as its goals want, or it would put
// away and take out the same for ever.
var kept = func() []keptItems {
	ends := func(all ...string) func(string) bool {
		return func(name string) bool {
			return slices.ContainsFunc(all, func(end string) bool { return strings.HasSuffix(name, end) })
		}
	}
	isLog := func(name string) bool { return ends("_log", "_stem")(name) && !strings.HasPrefix(name, "stripped_") }
	out := []keptItems{{itemsNamed(isLog), 32}, {planks, 48}, {[]string{"cobblestone"}, 64}, {[]string{"dirt"}, 32},
		{[]string{"torch"}, 32}, {[]string{"coal", "charcoal"}, 32}, {[]string{"stick"}, 8}, {[]string{"raw_iron"}, 32},
		{[]string{"iron_ingot"}, 32}, {[]string{"crafting_table"}, 1}, {[]string{"furnace"}, 1}}
	for _, name := range itemsNamed(ends("_sword", "_axe", "_pickaxe", "_shovel", "_hoe", "_bed", "bucket", "_helmet",
		"_chestplate", "_leggings", "_boots")) {
		out = append(out, keptItems{[]string{name}, 1})
	}
	return out
}()

type keptItems struct {
	names []string
	most  int
}

// chestAtHome is where it is, if there is one.
func chestAtHome(b *bot.Bot) (cell geom.Cell, ok bool) {
	mine, ok := homeOf(b)
	if !ok || placesOf(b).chest == nil {
		return cell, false
	}
	if state := b.Grid.At(mine.chest()); state != blocks.Unknown && state.Name != "chest" {
		placesOf(b).chest = nil
		return cell, false
	}
	return mine.chest(), true
}

// notNeeded is what the bot does not need to carry, with how many. Food it keeps, and what it wears does not count.
func notNeeded(b *bot.Bot) map[string]int {
	counts := map[string]int{}
	for _, item := range b.Inventory.Slots[bot.MainSlot:bot.OffhandSlot] {
		if item.IsEmpty() {
			continue
		}
		if _, isFood := item.Food(); !isFood {
			counts[item.Name()] += item.Count
		}
	}
	more := maps.Clone(counts)
	for _, group := range kept {
		most := group.most
		names := slices.DeleteFunc(slices.Clone(group.names), func(name string) bool { return counts[name] == 0 })
		slices.SortStableFunc(names, func(a, b string) int { return counts[b] - counts[a] }) // most of what it has the most of
		for _, name := range names {
			keeps := min(most, counts[name])
			more[name] -= keeps
			most -= keeps
		}
	}
	maps.DeleteFunc(more, func(_ string, count int) bool { return count == 0 })
	return more
}

// surplus is what is worth carrying to the chest now: how many of each item. Empty when it is not worth the way.
func surplus(b *bot.Bot) map[string]int {
	more, stacks, free := notNeeded(b), 0, 0
	for _, item := range b.Inventory.Slots[bot.MainSlot:bot.OffhandSlot] {
		if item.IsEmpty() {
			free++
		} else if more[item.Name()] > 0 {
			stacks++
		}
	}
	if stacks < manyStacks && free >= fewFree {
		return nil
	}
	return more
}

func goToChest(j *bot.Job) geom.Cell {
	cell, ok := chestAtHome(j.Bot)
	if !ok {
		routine.Fail(routine.NotFound, "I have no chest")
	}
	mine, _ := homeOf(j.Bot)
	goHome(j, mine)
	if _, ok := chestAtHome(j.Bot); !ok { // from far it could not see that
		routine.Fail(routine.NotFound, "my chest is not there any more")
	}
	standIn(j, mine.at(0, 1))
	return cell
}

// placeChest at home. The bot has one.
func placeChest(j *bot.Job) {
	mine, ok := homeOf(j.Bot)
	if !ok {
		routine.Fail(routine.NotFound, "I have no home")
	}
	goHome(j, mine)
	standIn(j, mine.at(0, 1))
	if j.Bot.Grid.At(mine.chest()).Name != "chest" {
		place(j, "chest", mine.chest())
	}
	placesOf(j.Bot).chest = map[string]int{}
}

// lookInto the open window, what the server shows there.
func lookInto(w *window) {
	found, content := map[string]int{}, w.content()
	for _, slot := range w.own() {
		if item := content[slot]; !item.IsEmpty() {
			found[item.Name()] += item.Count
		}
	}
	placesOf(w.j.Bot).chest = found
}

// putAway the surplus.
func putAway(j *bot.Job) {
	cell := goToChest(j)
	var moved []string
	withWindow(j, cell, func(w *window) {
		more := notNeeded(j.Bot)
		for _, name := range slices.Sorted(maps.Keys(more)) {
			if count := w.move(name, more[name], w.shared(), w.own()); count > 0 {
				moved = append(moved, fmt.Sprintf("%s: %d", name, count))
			}
		}
		lookInto(w)
	})
	if moved == nil {
		routine.Fail(routine.Refused, "my chest is full")
	}
	storingLog.Msg("put away {%s} in the chest at %v", strings.Join(moved, ", "), cell)
}

// takeOut of the chest at home.
func takeOut(j *bot.Job, item string, count int) {
	cell, moved := goToChest(j), 0
	withWindow(j, cell, func(w *window) {
		moved = w.move(item, count, w.own(), w.shared())
		lookInto(w)
	})
	if moved < count {
		routine.Fail(routine.Missing, "there were only %d %s in my chest", moved, item)
	}
}
