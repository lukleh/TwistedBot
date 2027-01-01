package skills

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// The crafting table and the furnace of the bot: at home, or placed for a while where it is.

const (
	tableFallTicks = 15 // until what falls from a block can be picked up
	tableFallsNear = 5  // blocks
	mostTableLooks = 4  // places from where it looks for it; somebody else can have taken it
	workshopSize   = 3  // cells around the bot where it places something
	yardOfHome     = 8  // blocks around the entrance where it digs no hole for that
)

// isNamed is for functions that ask whether a block or an item is the one.
func isNamed(wanted string) func(string) bool {
	return func(name string) bool { return name == wanted }
}

// bringsHome is whether the bot is at home, or has gone there because it is near.
func bringsHome(j *bot.Job) (home, bool) {
	mine, ok := homeOf(j.Bot)
	if !ok || mine.Entrance.Vec().Distance(j.Bot.Body.Position) > nearHome {
		return mine, false
	}
	if failed := routine.Try(func() { goHome(j, mine) }); failed != nil {
		livingLog.Msg("I do not get home: %s", failed.Detail)
		return mine, false
	}
	return mine, true
}

// craftAtTable at home when that is near. Otherwise the bot places its table and takes it with it again.
func craftAtTable(item string, count int) bot.Order {
	title := fmt.Sprintf("craft %d %s at my table", count, item)
	return bot.Order{Skill: "craft at my table", Title: title, Run: func(j *bot.Job) {
		if mine, isHome := bringsHome(j); isHome {
			table := mine.table()
			craft(j, item, count, &table)
			return
		}
		if _, ok := j.Bot.Inventory.Find(plan.Table); !ok {
			makePlanks(j, planksOfLog)
			craft(j, plan.Table, 1, nil)
		}
		craftAtOwnTable(j, item, count)
	}}
}

// craftAtOwnTable, which the bot carries: it puts it up where it is, and takes it again.
func craftAtOwnTable(j *bot.Job, item string, count int) {
	cell := placeOwn(j, plan.Table)
	failed := routine.Try(func() { craft(j, item, count, &cell) })
	takeAway(j, cell, isNamed(plan.Table))
	if failed != nil {
		panic(failed)
	}
}

// PlaceNear is to put it on the ground near the bot, wherever there is room.
func PlaceNear(item string) bot.Order {
	return bot.Order{Skill: "place near", Args: map[string]any{"item_name": item}, Title: "place " + item + " near me",
		Run: func(j *bot.Job) {
			itemNamed(item).orMissing(j.Bot.Inventory)
			placesOf(j.Bot).hasMade(j.Bot, placeOwn(j, item))
		}}
}

// placeOwn on the ground near the bot, or in a hole that it digs for it. It returns where.
func placeOwn(j *bot.Job, item string) geom.Cell {
	cell, ok := roomForBlock(j.Bot)
	if !ok {
		cell, ok = digRoom(j)
	}
	if !ok {
		routine.Fail(routine.NotFound, "there is no room for my %s", item)
	}
	place(j, item, cell)
	placesOf(j.Bot).hasPlaced(j.Bot, cell)
	return cell
}

// roomForBlock is the nearest free cell on the ground, but not one beside which the bot could not move any more.
func roomForBlock(b *bot.Bot) (best geom.Cell, ok bool) {
	here := standsOn(b)
	if !here.found {
		return best, false
	}
	for x := -workshopSize; x <= workshopSize; x++ {
		for z := -workshopSize; z <= workshopSize; z++ {
			if max(x, -x, z, -z) <= 1 {
				continue
			}
			for _, y := range []int{0, 1, -1} {
				cell := here.cell.Offset(x, y, z)
				if (!ok || cell.Distance(here.cell) < best.Distance(here.cell)) && isFree(b, cell) {
					best, ok = cell, true
				}
			}
		}
	}
	return best, ok
}

// digRoom in a wall beside the bot, such as on its stairs, where no cell is free. It takes the hole from the last time
// when there is one. Without a tool that gets the block it digs with its hands, and the block is lost: the bot stood in
// its shaft for a night, as its pickaxe had broken and there was no room for the table to make another one.
func digRoom(j *bot.Job) (cell geom.Cell, ok bool) {
	b := j.Bot
	again(j, func() {
		standStill(j)
		if cell, ok = holeBeside(b, standsOn(b)); !ok || isNothing(b.Grid.At(cell)) {
			return
		}
		chosen, isSeen := onBlock(cell)(&b.Grid.View, b.Body.Eyes())
		if !isSeen {
			routine.Fail(routine.Moved, "it cannot be reached from here any more")
		}
		ground, isLost := soilOf(b, &b.Grid.View, ""), !isDroppedWith(b, b.Grid.At(cell))
		if isLost {
			ground = ground.byHand()
		}
		dig(j, cell, chosen.point, func() bool {
			return (isLost || isDroppedWith(b, b.Grid.At(cell))) && ground.whyDigNoHole(cell).isAllowed()
		})
	})
	return cell, ok
}

// holeBeside the bot is the one that is dug the soonest with what it has, of those the nearest to its eyes. Only right
// beside it, or it would not get back what it places there. One for which it has no tool is only for when there is no
// other.
func holeBeside(b *bot.Bot, here spot) (best geom.Cell, ok bool) {
	if !here.found || housingOf(b).isClosedIn(b) {
		return best, false
	}
	ground := soilOf(b, &b.Grid.View, "")
	if best, ok = holeIn(b, here, ground, "a hole to place something in"); !ok {
		best, ok = holeIn(b, here, ground.byHand(), "a hole by hand to place something in")
	}
	return best, ok
}

func holeIn(b *bot.Bot, here spot, ground *soil, what string) (best geom.Cell, ok bool) {
	view, eyes := &b.Grid.View, b.Body.Eyes()
	space, notes, result := path.NewSpace(view), newDigNotes(), "none"
	least, nearest := math.Inf(1), math.Inf(1)
	for _, side := range sidesOfCell {
		for y := -1; y <= 1; y++ {
			cell, ticks := here.cell.Add(side).Offset(0, y, 0), 0.0
			state, no := b.Grid.At(cell), noDig{}
			switch _, isSeen := onBlock(cell)(view, eyes); {
			case space.At(cell).CanStand: // also through grass
				no = noDig{why: "somebody could go there", at: cell}
			case isNothing(state):
				no = ground.whyNoHole(cell)
			case !isSeen:
				no = noDig{why: "the bot does not see it from here", at: cell}
			default:
				no, ticks = ground.whyDigNoHole(cell), ticksWithBest(b, state)
			}
			if !no.isAllowed() {
				notes.add(view, here.cell, cell, no)
				continue
			}
			away := distanceToBlock(eyes, cell)
			if ticks < least || ticks == least && away < nearest {
				best, least, nearest, ok, result = cell, ticks, away, true, "found"
			}
		}
	}
	notes.write(what, here.cell, result, 3*len(sidesOfCell), nil)
	return best, ok
}

// byHand is the same ground for a bot that digs without getting anything. By hand stone takes 150 ticks and deepslate,
// the hardest of these, 300. Ores are too good for that.
func (s *soil) byHand() *soil {
	other := *s
	other.traits = slices.Clone(s.traits)
	for number := range other.traits {
		name := gamedata.Blocks[number].Name
		if s.traits[number]&isGround != 0 && !strings.HasSuffix(name, "_ore") {
			other.traits[number] |= isDiggable
		}
	}
	return &other
}

// ticksWithBest is how long it takes to dig the block with the best tool that the bot has.
func ticksWithBest(b *bot.Bot, state *blocks.State) float64 {
	most := digProgress(b, state, protocol.Stack{})
	for _, slot := range b.Inventory.Occupied() {
		most = max(most, digProgress(b, state, b.Inventory.Slots[slot]))
	}
	return math.Ceil(1 / most)
}

// whyNoHole is why nothing can stand in the cell: it needs firm ground that the bot has seen, and nothing may flow or
// fall into it.
func (s *soil) whyNoHole(cell geom.Cell) noDig {
	below := cell.Offset(0, -1, 0)
	if floor := s.At(below); !floor.IsFull || floor.IsHarmful {
		return noDig{why: "this is no firm ground", at: below}
	}
	for _, side := range touching {
		if s.has(s.At(cell.Add(side)), isFalling) {
			return noDig{why: "this can fall", at: cell.Add(side)}
		}
	}
	return s.whyUnsafe(cell)
}

// whyDigNoHole is why the bot must not make a hole of the block.
func (s *soil) whyDigNoHole(cell geom.Cell) noDig {
	if s.home != nil && s.home.Entrance.Distance(cell) <= yardOfHome {
		return noDig{why: "it is at the home of the bot", at: cell}
	}
	if no := s.whyNoHole(cell); !no.isAllowed() {
		return no
	}
	if no := s.whyNotClear(cell); !no.isAllowed() {
		return no
	}
	if closesAWay(s.View, []geom.Cell{cell}) {
		return noDig{why: wouldClose, at: cell}
	}
	return noDig{}
}

// takeAway what the bot has placed itself, if it is still there, and picks it up. From where it breaks it, it may not see
// what has fallen into a hole or from there on a step below. Then it goes to each place around until it has it.
func takeAway(j *bot.Job, cell geom.Cell, is func(name string) bool) {
	b := j.Bot
	if !is(b.Grid.At(cell).Name) {
		return
	}
	held := func() (count int) {
		for name, n := range b.Inventory.Counts() {
			if is(name) {
				count += n
			}
		}
		return count
	}
	pickUpSeen := func() {
		for _, entity := range b.Entities.Near(cell.Vec(), tableFallsNear) {
			if item, ok := entity.Item(); ok && is(item.Name()) {
				pickUp(j, entity, nil)
			}
		}
	}
	before, falls := held(), isDroppedWith(b, b.Grid.At(cell))
	breakBlock(j, cell, false)
	j.Wait(tableFallTicks)
	pickUpSeen()
	places := cellsToPickUpFrom(&b.Grid.View, middle(cell))
	for looks := 0; falls && held() == before && len(places) > 0 && looks < mostTableLooks; looks++ {
		(&Trip{Goals: places, Return: path.ByAnyWay}).Go(j)
		standStill(j)
		j.Wait(pauseTicks)
		here := standsOn(b).cell
		if !slices.Contains(places, here) {
			return
		}
		places = slices.DeleteFunc(places, func(place geom.Cell) bool { return place == here })
		pickUpSeen()
	}
}

// ---- the furnace

// smeltAtFurnace puts it to the furnace and leaves it to burn: what is most of that from which the result comes, with a
// fuel of one kind that is enough for all, or for as much as possible.
func smeltAtFurnace(result string, count int) bot.Order {
	title := fmt.Sprintf("make %d %s in my furnace", count, result)
	return bot.Order{Skill: "smelt at my furnace", Title: title, Run: func(j *bot.Job) {
		item, fuel, burns, count := toSmelt(j.Bot.Inventory, smelted()[result], count)
		if count == 0 {
			routine.Fail(routine.Missing, "I have nothing to make %s of, or no fuel", result)
		}
		cell, isOwn := geom.Cell{}, false
		if mine, isHome := bringsHome(j); isHome && !isInUse(j.Bot, mine.furnace()) {
			cell = mine.furnace()
		} else {
			cell, isOwn = placeOwn(j, "furnace"), true
		}
		ticks := 0
		if failed := routine.Try(func() { ticks = loadFurnace(j, item, count, fuel, burns, cell) }); failed != nil {
			if isOwn {
				takeAway(j, cell, isNamed("furnace"))
			}
			panic(failed)
		}
		underWayOf(j.Bot).add(j.Bot, inFurnace(result, count, cell, j.Bot.GameTime+ticks+arrivalMargin, isOwn))
	}}
}

func inFurnace(result string, count int, cell geom.Cell, ready int, isOwn bool) *started {
	return &started{what: result, cell: cell, isThere: isFurnace, ready: ready, isOwn: isOwn, fetch: fetchSmelted,
		gives: []plan.Amount{{Item: result, Count: count}, {Item: "furnace", Count: 1}}}
}

// toSmelt chooses what goes to the furnace, at most a stack. Plain things only: what has a name is not used up.
func toSmelt(inventory *bot.Inventory, from []string, count int) (item, fuel string, burns, most int) {
	counts := map[string]int{}
	for _, stack := range inventory.Slots[bot.MainSlot:bot.OffhandSlot] {
		if isPlain(stack) {
			counts[stack.Name()] += stack.Count
		}
	}
	item = slices.MaxFunc(from, func(a, b string) int { return counts[a] - counts[b] })
	count = min(count, counts[item], stackSize)
	for _, kind := range fuels() {
		for _, name := range kind.names {
			if n := min(count, counts[name]*kind.ticks/smeltingTicks); n > most {
				fuel, burns, most = name, kind.ticks, n
			}
		}
	}
	return item, fuel, burns, most
}

// fetchSmelted takes what is done. The furnace stays while something is in it, and at home for ever.
func fetchSmelted(j *bot.Job, s *started) {
	b := j.Bot
	comesHomeFor(j, s.cell)
	if name := b.Grid.At(s.cell).Name; !isFurnace(name) {
		underWayOf(b).forget(s)
		routine.Fail(routine.NotFound, "%v is gone, there is %s", s, name)
	}
	results, isBusy := emptyFurnace(j, s.cell)
	if isBusy {
		s.gives[0].Count = max(1, s.gives[0].Count-results)
		s.ready = b.GameTime + smeltingTicks
		livingLog.Msg("%v is not done yet, I got %d", s, results)
		return
	}
	underWayOf(b).forget(s)
	if s.isOwn {
		if failed := routine.Try(func() { takeAway(j, s.cell, isNamed("furnace")) }); failed != nil {
			livingLog.Msg("I leave my furnace at %v: %s", s.cell, failed.Detail)
		}
	}
	if results == 0 {
		routine.Fail(routine.NotFound, "there is no %s any more", s.what)
	}
}

// comesHomeFor the furnace in the house: through the door, and it is closed behind the bot.
func comesHomeFor(j *bot.Job, cell geom.Cell) {
	if mine, ok := homeOf(j.Bot); ok && mine.furnace() == cell {
		bringsHome(j)
	}
}

// ---- getting

// getMore of it for the bot itself. It is of use also when it is not all.
func getMore(what string, more int) bot.Order {
	return bot.Order{Skill: "get more", Title: fmt.Sprintf("get %d more %s", more, what), Run: func(j *bot.Job) {
		w, from, ok := sourceOf(j.Bot, what)
		if !ok {
			routine.Fail(routine.NotFound, "I do not know where %s comes from", what)
		}
		if slices.Contains(stones, what) {
			w, from = newGround(j.Bot, anyStone)
		}
		before := w.held(j.Bot)
		failed := routine.Try(func() { collect(j, w, before+more, from) })
		if failed == nil {
			return
		}
		if w.held(j.Bot) <= before {
			panic(failed)
		}
		livingLog.Msg("a part of it is done: %s", failed.Detail)
	}}
}

func heldOf(b *bot.Bot, amounts []plan.Amount) (count int) {
	for _, amount := range amounts {
		count += b.Inventory.CountShared(amount.Item)
	}
	return count
}
