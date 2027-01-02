package skills

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// What the bot does not need to carry goes into a chest, and it gets it back from there. It remembers what is in it, so
// that it can count on that when it plans.

var storingLog = logbook.Log("STORING")

const (
	fewFree    = 8 // slots; with fewer it puts things away
	manyStacks = 6 // that the way would free, which are always worth it

	enoughRubble = 256             // of one kind in the chest, or of all stones: more than the bot ever takes for its stock
	uselessStone = 64              // of all kinds together that it never takes out again; there are more kinds than room in a chest
	keptFood     = 2 * stockOfFood // what it fills
	outside      = 3               // blocks before the entrance, from where on it throws the rest away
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
	out := []keptItems{{itemsNamed(isLog), 32}, {planks, 48}, {stones, 64}, {[]string{"dirt"}, 32},
		{[]string{"torch"}, 32}, {[]string{"coal", "charcoal"}, 32}, {[]string{"stick"}, 8}, {[]string{"raw_iron"}, 32},
		{[]string{"iron_ingot"}, 32}, {[]string{"crafting_table"}, 1}, {[]string{"furnace"}, 1},
		{shotFromBow, 64}, {[]string{"string"}, stringInBow}, {[]string{"flint"}, wantedArrows / 4}, {[]string{"feather"}, wantedArrows / 4},
		{itemsNamed(isSeed), 64}, {itemsNamed(isRawCrop), 64}, {[]string{aChest}, 1}, {[]string{stairBlock}, stairsAtOnce},
		{itemsNamed(isSapling), mostSaplings}}
	for _, name := range append(itemsNamed(ends("_bed", "bucket")), aBow) {
		out = append(out, keptItems{[]string{name}, 1})
	}
	return out
}()

// keptBest are the tools and the armor of which the bot carries only the best, whatever they are made of, with what it wears.
// The names have the best one first. With diamond armor on it once kept all of its iron armor in the bag, besides three sets
// of tools. No slot was free, all of it was needed, and so it had nothing to do for a whole night.
var keptBest = func() (out []keptItems) {
	of := func(most int, kind string, materials []string) {
		names := []string{}
		for _, material := range slices.Backward(materials) {
			names = append(names, material+"_"+kind)
		}
		out = append(out, keptItems{names, most})
	}
	for _, kind := range []string{"sword", "axe", "shovel", "hoe"} {
		of(1, kind, toolMaterials)
	}
	of(2, "pickaxe", toolMaterials) // it can break far down
	for _, piece := range armors {
		of(1, piece, armorMaterials)
	}
	return append(out, keptItems{[]string{aShield}, 1})
}()

// keptForDiamonds is what the bot keeps besides when it digs for them: pickaxes for the way, and the diamonds for the next thing.
// It put five away, and took them out again for the sixth.
var keptForDiamonds = []keptItems{{[]string{wayPickaxe}, mostForWay}, {[]string{"diamond"}, mostDiamonds}}

type keptItems struct {
	names []string
	most  int
}

// notNeeded is what the bot does not need to carry, with how many. What it wears it does not need a second time.
func notNeeded(b *bot.Bot) map[string]int {
	counts := map[string]int{}
	for _, item := range b.Inventory.Slots[bot.MainSlot:bot.OffhandSlot] {
		if item.IsEmpty() {
			continue
		}
		counts[item.Name()] += item.Count
	}
	more, worn := maps.Clone(counts), map[string]int{}
	for _, item := range append(slices.Clone(b.Inventory.Slots[firstArmorSlot:firstArmorSlot+len(armorPieces)]), b.Inventory.Slots[bot.OffhandSlot]) {
		if !item.IsEmpty() {
			worn[item.Name()] = item.Count
		}
	}
	keepFood(more)
	groups := kept
	if (facts{has: b.Inventory.Counts()}).digsForDiamonds() {
		groups = append(slices.Clone(keptForDiamonds), kept...)
	}
	for _, group := range groups {
		if isSeed(group.names[0]) && placesOf(b).home == nil { // then it has no field either
			continue
		}
		most := group.most
		names := slices.DeleteFunc(slices.Clone(group.names), func(name string) bool { return counts[name] == 0 })
		slices.SortStableFunc(names, func(a, b string) int { return counts[b] - counts[a] }) // most of what it has the most of
		for _, name := range names {
			keeps := min(most-worn[name], counts[name])
			more[name] -= keeps
			most -= keeps
		}
	}
	for _, group := range keptBest {
		most := group.most
		for _, name := range group.names {
			keeps := min(max(0, most-worn[name]), more[name])
			more[name] -= keeps
			most -= keeps + worn[name]
		}
	}
	maps.DeleteFunc(more, func(_ string, count int) bool { return count <= 0 })
	return more
}

// keepFood leaves only what is more than the bot carries. What fills the most it keeps first, and last what does harm.
func keepFood(more map[string]int) {
	factsOf := func(name string) know.Facts { return know.FactsOf(named("item:" + name)) }
	names := slices.DeleteFunc(slices.Sorted(maps.Keys(more)), func(name string) bool { return factsOf(name).Food == 0 })
	slices.SortStableFunc(names, func(a, b string) int {
		one, other := factsOf(a), factsOf(b)
		return cmp.Or(cmp.Compare(min(1, len(one.Effects)), min(1, len(other.Effects))), cmp.Compare(other.Food, one.Food))
	})
	left := keptFood
	for _, name := range names {
		fills := factsOf(name).Food
		keeps := min(more[name], (left+fills-1)/fills)
		more[name] -= keeps
		left -= keeps * fills
	}
}

// surplus is what is worth carrying to the chest now: how many of each item. Empty when it is not worth the way. With
// little room it is worth it when that at least doubles the room, so the bot does not go home for each stack that it
// finds. With so little room that it gets no more of its stocks, each stack is.
func surplus(b *bot.Bot) map[string]int {
	more, free := notNeeded(b), 0
	var stacks []protocol.Stack
	for _, item := range b.Inventory.Slots[bot.MainSlot:bot.OffhandSlot] {
		if item.IsEmpty() {
			free++
		} else if more[item.Name()] > 0 {
			stacks = append(stacks, item)
		}
	}
	slices.SortStableFunc(stacks, func(a, b protocol.Stack) int { return a.Count - b.Count })
	freed, left, fits := 0, maps.Clone(more), singleChest // it can make one
	if c, ok := ownChest(b, func(t *landmark) bool { return t.store.room(b) > 0 }); ok {
		fits = c.store.room(b)
	}
	for _, item := range stacks { // the small ones first, that makes the most room
		if left[item.Name()] < item.Count {
			continue
		}
		if !isPlenty(item.Name()) { // that the bot can throw away
			if fits == 0 {
				continue
			}
			fits--
		}
		left[item.Name()] -= item.Count
		freed++
	}
	if freed >= manyStacks || free < fewFree && freed >= max(1, free) || free < freeForStock && freed > 0 {
		return more
	}
	return nil
}

// placeChest at home, or the other half to the one that is there. The bot has one.
func placeChest(j *bot.Job) {
	if c, ok := chestAtHome(j.Bot); ok {
		placeHalf(j, c)
		return
	}
	mine, ok := homeOf(j.Bot)
	if !ok {
		routine.Fail(routine.NotFound, "I have no home")
	}
	goHome(j, mine)
	standIn(j, mine.at(0, 1))
	if j.Bot.Grid.At(mine.chest()).Name != "chest" {
		place(j, "chest", mine.chest())
	}
	placesOf(j.Bot).hasPlaced(j.Bot, mine.chest())
}

// chestToFill is the nearest one with room, or that at home when none has any.
func chestToFill(b *bot.Bot) (*landmark, bool) {
	if c, ok := ownChest(b, func(t *landmark) bool { return t.store.room(b) > 0 }); ok {
		return c, true
	}
	return chestAtHome(b)
}

// putAway the surplus into the nearest chest with room, or at home when none has any.
// In a full chest the rubble makes room for it: what is too much of that ends outside.
func putAway(j *bot.Job) {
	c, ok := chestToFill(j.Bot)
	if !ok {
		routine.Fail(routine.NotFound, "I have no chest")
	}
	putInto(j, c)
}

// putInto the chest what the bot does not need to carry, and throw away the rubble that is too much.
func putInto(j *bot.Job, c *landmark) {
	moved := map[string]int{}
	openChest(j, c, func(w *window) {
		put := func() {
			more := notNeeded(j.Bot)
			for _, name := range rubbleLast(more) {
				count := more[name]
				if isPlenty(name) {
					count = min(count, roomForRubble(c.store.content, name))
				}
				if count > 0 {
					moved[name] += w.move(name, count, w.shared(), w.own())
					c.store.lookInto(w) // the next kind may share its room with this one
				}
			}
		}
		put()
		if !slices.ContainsFunc(slices.Collect(maps.Keys(notNeeded(j.Bot))), isNotPlenty) {
			return
		}
		there := maps.Clone(c.store.content)
		for _, name := range slices.Sorted(maps.Keys(there)) {
			if tooMuch := tooMuchRubble(there, name); tooMuch > 0 {
				there[name] -= w.move(name, tooMuch, w.own(), w.shared())
			}
		}
		c.store.lookInto(w)
		put()
	})
	maps.DeleteFunc(moved, func(_ string, count int) bool { return count == 0 })
	if len(moved) > 0 {
		storingLog.Msg("put away {%s} in the chest at %v", listOf(moved), c.Cell)
	}
	thrown := map[string]int{}
	if home, ok := chestAtHome(j.Bot); ok && home == c {
		thrown = throwAway(j)
	} else if len(needlessRubble(j.Bot)) > 0 && !comesBack(j.Bot) {
		throwAwayHere(j)
		return
	}
	if len(moved) == 0 && len(thrown) == 0 {
		routine.Fail(routine.Refused, "my chest is full")
	}
}

func listOf(items map[string]int) string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(items)) {
		out = append(out, fmt.Sprintf("%s: %d", name, items[name]))
	}
	return strings.Join(out, ", ")
}

// isRubble is whether it is earth or stone, which the bot gets with every hole that it digs.
func isRubble(name string) bool {
	return isEarthOrStone(name) || name == "cobblestone" || name == "cobbled_deepslate"
}

// isPlenty is of what the bot gets more than it will ever need: rubble, and seeds with every harvest.
func isPlenty(name string) bool { return isRubble(name) || isSeed(name) }

// roomForRubble is how much more of the rubble the bot wants in the chest, where that is there already. Below zero it is
// too much.
func roomForRubble(there map[string]int, name string) int {
	groupOf := func(name string) int {
		return slices.IndexFunc(kept, func(group keptItems) bool { return slices.Contains(group.names, name) })
	}
	isUsed := func(name string) bool { return groupOf(name) >= 0 }
	if isUsed(name) {
		room := enoughRubble
		for _, same := range kept[groupOf(name)].names {
			room -= there[same]
		}
		return room
	}
	room := uselessStone
	for other, count := range there {
		if isPlenty(other) && !isUsed(other) {
			room -= count
		}
	}
	return room
}

// tooMuchRubble is how much of it has to get out of the chest where that is there.
func tooMuchRubble(there map[string]int, name string) int {
	if !isPlenty(name) {
		return 0
	}
	return max(0, min(-roomForRubble(there, name), there[name]))
}

func isNotPlenty(name string) bool { return !isPlenty(name) }

func rubbleLast(items map[string]int) []string {
	names := slices.Sorted(maps.Keys(items))
	slices.SortStableFunc(names, func(a, b string) int {
		switch {
		case isPlenty(a) == isPlenty(b):
			return 0
		case isPlenty(b):
			return -1
		}
		return 1
	})
	return names
}

// needlessRubble are the slots with whole stacks of it.
func needlessRubble(b *bot.Bot) (slots []int) {
	more := notNeeded(b)
	for slot := bot.MainSlot; slot < bot.OffhandSlot; slot++ {
		stack := b.Inventory.Slots[slot]
		if !stack.IsEmpty() && isPlenty(stack.Name()) && more[stack.Name()] >= stack.Count {
			more[stack.Name()] -= stack.Count
			slots = append(slots, slot)
		}
	}
	return slots
}

// throwAway whole stacks of the rubble that the bot does not need and that the chest did not take, before the house and
// to the side, where the bot does not walk over it at once.
func throwAway(j *bot.Job) map[string]int {
	b, thrown := j.Bot, map[string]int{}
	mine, ok := homeOf(b)
	if !ok || len(needlessRubble(b)) == 0 {
		return thrown
	}
	var places []geom.Cell // there may be a hole or a tree at one of them
	for far := outside; far <= 2*outside; far++ {
		for right := -outside; right <= outside; right++ {
			for up := -1; up <= 1; up++ {
				places = append(places, mine.at(right, -far).Offset(0, up, 0))
			}
		}
	}
	(&Trip{Goals: places, Return: path.ByAnyWay, StopsAtDanger: true}).Go(j)
	standStill(j)
	throwTo(j, []geom.Cell{mine.at(-1, 0).Sub(mine.Entrance), mine.at(1, 0).Sub(mine.Entrance)}, needlessRubble(b), thrown)
	storingLog.Msg("thrown away {%s}", listOf(thrown))
	return thrown
}

// farthestThrow is the side to which it flies the farthest, and where it lies then.
func farthestThrow(view *grid.View, feet, eyes geom.Vec, sides []geom.Cell) (side geom.Cell, lies geom.Vec) {
	farthest := -1.0
	for _, at := range sides {
		speed, rise := thrownAt(0)
		lands := landing(view, handOf(eyes), geom.Vec{X: float64(at.X) * speed, Y: rise, Z: float64(at.Z) * speed})
		if way := lands.Distance(feet); way > farthest {
			farthest, side, lies = way, at, lands
		}
	}
	return side, lies
}

// comesBack is whether the bot would take up again at once what it throws away here, as it lies at its feet: between
// walls it threw away 309 stones, and had them all back after two seconds.
func comesBack(b *bot.Bot) bool {
	return fallsBack(&b.Grid.View, feetOf(b), b.Body.Position, b.Body.Eyes())
}

func fallsBack(view *grid.View, cell geom.Cell, feet, eyes geom.Vec) bool {
	_, lies := farthestThrow(view, feet, eyes, sidesOfCell[:])
	return slices.Contains(cellsToPickUpFrom(view, lies), cell)
}

// throwTo the side where it flies the farthest, whole slots, and count them.
func throwTo(j *bot.Job, sides []geom.Cell, slots []int, thrown map[string]int) {
	b := j.Bot
	eyes := b.Body.Eyes()
	side, lies := farthestThrow(&b.Grid.View, b.Body.Position, eyes, sides)
	b.LookAt(eyes.Offset(float64(side.X), 0, float64(side.Z)))
	j.Tick() // the server has to know where the bot looks
	litterOf(b).add(b, lies)
	for _, slot := range slots {
		thrown[b.Inventory.Slots[slot].Name()] += b.Inventory.Slots[slot].Count
		b.Inventory.Drop(slot)
		j.Tick()
	}
}

// takeOut of the nearest chests that have it, of one if that has enough.
func takeOut(j *bot.Job, item string, count int) {
	b, moved, tried := j.Bot, 0, map[*landmark]bool{}
	for moved < count {
		with := func(least int) func(*landmark) bool {
			return func(t *landmark) bool { return !tried[t] && t.store.content[item] >= least }
		}
		c, ok := ownChest(b, with(count-moved))
		if !ok {
			c, ok = ownChest(b, with(1))
		}
		if !ok {
			routine.Fail(routine.Missing, "there were only %d %s in my chests", moved, item)
		}
		tried[c] = true
		openChest(j, c, func(w *window) { moved += w.move(item, count-moved, w.own(), w.shared()) })
	}
}
