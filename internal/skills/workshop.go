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
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// The crafting table and the furnace of the bot: at home, or placed where it is. What it has placed stays there, and the
// bot remembers it and uses it again when it is near. It takes along only what is worth more than the time for that.

const (
	tableFallTicks = 15 // until what falls from a block can be picked up
	tableFallsNear = 5  // blocks
	mostTableLooks = 4  // places from where it looks for it; somebody else can have taken it
	workshopSize   = 3  // cells around the bot where it places something
	yardOfHome     = 8  // blocks around the entrance where it digs no hole for that

	// Measured in 5 hours of a bot that took 34 tables and 16 furnaces with it again and again.
	ticksToTake   = 45 // to dig it and pick it up, a table in 38
	ticksForNew   = 40 // to make a new one and place it, without the material
	ticksPerLog   = 72
	ticksPerStone = 30
	ticksForMore  = 80 // of the bot for one more furnace: to make it, place it, fill it and come back to it

	fullCoal       = 8  // pieces that one coal smelts
	mostInOne      = 16 // pieces that it puts into one furnace beyond what it needs: the bot stays near until they are done
	takesAlongFrom = 32 // blocks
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

// ---- what stands where the bot is

// material of a thing that the bot places, and how long it takes to get that.
type material struct {
	get   string
	needs float64
	ticks float64 // for all that it needs
	has   func(counts map[string]int) float64
}

func sumOf(counts map[string]int, names []string) (sum float64) {
	for _, name := range names {
		sum += float64(counts[name])
	}
	return sum
}

var materials = map[string]material{
	aTable: {"logs", 1, ticksPerLog, func(counts map[string]int) float64 {
		return sumOf(counts, logNames) + sumOf(counts, plankNames)/planksOfLog
	}},
	aFurnace: {"cobblestone", 8, 8 * ticksPerStone, func(counts map[string]int) float64 { return sumOf(counts, stones) }},
}

// worthOf a table or a furnace is the time to get its material, and less the more of that the bot has. Where it has looked
// for some and has not found any it is the time of a long search.
func worthOf(b *bot.Bot, item string) float64 {
	m := materials[item]
	ticks := m.ticks
	if s := bot.State[living](b).searches["get more "+m.get]; s != nil && (s.isMissing || s.failed > 0) {
		ticks = ticksToFind
	}
	return ticks * m.needs / (m.needs + m.has(b.Inventory.Counts()))
}

// itsNearest table or furnace outside of its home where nothing is going on. At night it goes out to none. The one in a home
// that is not whole it uses too.
func itsNearest(b *bot.Bot, kind string, is func(*landmark) bool) (t *landmark, ticks int, ok bool) {
	mine, hasHome := homeOf(b)
	isNight := isAlone(b) && isTimeToGoIn(b)
	return nearest(b, kind, func(t *landmark) bool {
		return t.isOwn && is(t) && !(hasHome && mine.isPartOf(t.Cell)) && !isBusyAt(b, t.Cell) &&
			!(isNight && !isUnderGround(&b.Grid.View, t.Cell))
	})
}

// standsHere is the one that the bot uses, because the way to it is shorter than what a new one costs.
func standsHere(b *bot.Bot, kind string) (*landmark, bool) {
	t, ticks, ok := itsNearest(b, kind, func(*landmark) bool { return true })
	return t, ok && ticks <= nearHome*ticksWayHome && float64(ticks) <= ticksForNew+worthOf(b, kind)
}

func standingHere(b *bot.Bot) map[string]bool {
	out := map[string]bool{}
	for kind := range materials {
		_, out[kind] = standsHere(b, kind)
	}
	return out
}

// use what stands there. What the bot does not get to it leaves out from then on, and makes another one.
func (t *landmark) use(j *bot.Job, do func()) {
	failed := routine.Try(do)
	if failed == nil {
		t.seen = j.Bot.GameTime
		return
	}
	if failed.Reason == routine.NoPath || failed.Reason == routine.Blocked {
		t.leaveOut(j.Bot)
	}
	panic(failed)
}

// goesAway is whether the bot leaves for the step what stands here. To a furnace it only goes and comes back.
func goesAway(step plan.Step) bool {
	return !slices.ContainsFunc([]string{"craft ", "smelt at ", "fetch ", "throw away "}, func(start string) bool {
		return strings.HasPrefix(step.Key, start)
	})
}

func hasFreeSlot(b *bot.Bot) bool {
	return slices.ContainsFunc(b.Inventory.Slots[bot.MainSlot:bot.OffhandSlot], protocol.Stack.IsEmpty)
}

// takeWhatItPlaced for its work along, when the bot has no other of it and it is worth the time. What belongs to its home, or
// what somebody has told it to place, stays.
func takeWhatItPlaced(j *bot.Job) {
	b := j.Bot
	for _, kind := range []string{aTable, aFurnace} {
		if !hasFreeSlot(b) || b.Inventory.Counts()[kind] > 0 || housingOf(b).isClosedIn(b) {
			continue
		}
		t, ticks, ok := itsNearest(b, kind, func(t *landmark) bool { return t.forWork })
		if !ok || ticks > takesAlongFrom*ticksWayHome || worthOf(b, kind) <= float64(ticksToTake+ticks) || !isDroppedWith(b, b.Grid.At(t.Cell)) {
			continue
		}
		if !t.takeAlong(j) {
			t.leaveOut(b)
		}
	}
}

// takeAlong with what is in it. While something burns there, or without room for it, it stays.
func (t *landmark) takeAlong(j *bot.Job) (isDone bool) {
	failed := routine.Try(func() {
		if t.kind == aFurnace && !clearOut(j, t.Cell) {
			routine.Fail(routine.Blocked, "something burns in it")
		}
		if !hasFreeSlot(j.Bot) { // it could be that not all came out
			routine.Fail(routine.Refused, "I have no room for it")
		}
		takeAway(j, t.Cell, isNamed(t.kind))
	})
	if failed != nil {
		livingLog.Msg("I leave my %s at %v: %s", t.kind, t.Cell, failed.Detail)
	}
	return failed == nil
}

// leaveOrTake what the bot has just used. In its home, its closed hut and its way nothing stays. Alone it takes the rest along
// before it goes away, see liveOn; after an order it does that at once.
func leaveOrTake(j *bot.Job, cell geom.Cell) {
	b := j.Bot
	mine, t := placesOf(b).home, placesOf(b).at(b, cell)
	isAtHome := mine != nil && mine.Dimension == b.Dimension.Name && mine.isPartOf(cell)
	if t != nil && t.forWork && (isAtHome || housingOf(b).isClosedIn(b) || isInTheWay(&b.Grid.View, cell)) {
		t.takeAlong(j)
	} else if !isAlone(b) {
		takeWhatItPlaced(j)
	}
}

// isInTheWay is whether the bot could go from one side of it to another if it was not there.
func isInTheWay(view *grid.View, cell geom.Cell) bool {
	return closesIn(view.With(map[geom.Cell]*blocks.State{cell: blocks.Air}), view, []geom.Cell{cell.Offset(0, -1, 0)})
}

// craftAtTable that stands here, or at home when that is near. Otherwise the bot places one.
func craftAtTable(item string, count int) bot.Order {
	title := fmt.Sprintf("craft %d %s at my table", count, item)
	return bot.Order{Skill: "craft at my table", Title: title, Run: func(j *bot.Job) {
		if t, ok := standsHere(j.Bot, aTable); ok {
			t.use(j, func() { craft(j, item, count, &t.Cell) })
			leaveOrTake(j, t.Cell)
			return
		}
		if mine, isHome := bringsHome(j); isHome {
			table := mine.table()
			craft(j, item, count, &table)
			return
		}
		if _, ok := j.Bot.Inventory.Find(plan.Table); !ok {
			makePlanks(j, planksOfLog)
			craft(j, plan.Table, 1, nil)
		}
		defer unfinished(j.Bot)() // it can stand in the way
		cell := placeForWork(j, plan.Table)
		failed := routine.Try(func() { craft(j, item, count, &cell) })
		leaveOrTake(j, cell)
		if failed != nil {
			panic(failed)
		}
	}}
}

// craftAtOwnTable, which the bot carries: it puts it up where it is, and takes it again. Only for stairs while it digs them:
// it goes on at once, and needs the table again some steps farther.
func craftAtOwnTable(j *bot.Job, item string, count int) {
	defer unfinished(j.Bot)()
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

// placeOwn on the ground near the bot where nobody has to go, or in a hole that it digs for it. Only when there is neither,
// in the way, see leaveOrTake. It returns where.
func placeOwn(j *bot.Job, item string) geom.Cell {
	cell, ok := roomForBlock(j.Bot, false)
	if !ok {
		cell, ok = digRoom(j)
	}
	if !ok {
		cell, ok = roomForBlock(j.Bot, true)
	}
	if !ok {
		routine.Fail(routine.NotFound, "there is no room for my %s", item)
	}
	place(j, item, cell)
	placesOf(j.Bot).hasPlaced(j.Bot, cell)
	return cell
}

// placeForWork is to place a table or a furnace that nobody else has asked for.
func placeForWork(j *bot.Job, item string) geom.Cell {
	cell := placeOwn(j, item)
	if t := placesOf(j.Bot).at(j.Bot, cell); t != nil {
		t.forWork = true
	}
	return cell
}

// roomForBlock is the nearest free cell on the ground, but not one beside which the bot could not move any more, and one in
// the way only when that is allowed.
func roomForBlock(b *bot.Bot, inTheWay bool) (best geom.Cell, ok bool) {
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
				if (!ok || cell.Distance(here.cell) < best.Distance(here.cell)) && isFree(b, cell) &&
					(inTheWay || !isInTheWay(b.Grid.With(map[geom.Cell]*blocks.State{cell: stone}), cell)) {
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
	defer unfinished(b)() // until it has it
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
// fuel of one kind that is enough for all, or for as much as possible. The bot comes back for it anyway, so it takes what
// else there is to smelt too, in some furnaces at once when that saves more time than they cost.
func smeltAtFurnace(result string, count int) bot.Order {
	title := fmt.Sprintf("make %d %s in my furnace", count, result)
	return bot.Order{Skill: "smelt at my furnace", Title: title, Run: func(j *bot.Job) {
		b, from := j.Bot, smelted()[result]
		_, _, _, needed := toSmelt(b.Inventory, from, count)
		if needed == 0 {
			routine.Fail(routine.Missing, "I have nothing to make %s of, or no fuel", result)
		}
		all := allToSmelt(b.Inventory, from, needed)
		_, stands := standsHere(b, aFurnace)
		furnaces := 0
		if !stands {
			if mine, isHome := bringsHome(j); isHome && !isInUse(b, mine.furnace()) && clearOut(j, mine.furnace()) {
				loadOne(j, mine.furnace(), result, min(all, max(needed, mostInOne)))
				return
			} else if isHome { // not a house full of them
				furnaces = 1
			}
		}
		if furnaces == 0 {
			furnaces = furnacesFor(b, all)
		}
		each := min(all, max(needed, mostInOne))
		if furnaces > 1 {
			each = (all + furnaces*fullCoal - 1) / (furnaces * fullCoal) * fullCoal // no coal burns for nothing
		}
		loadNext(j, result, min(all, each))
		for left := all - each; furnaces > 1 && left > 0; left -= each {
			if failed := routine.Try(func() { moreFurnaces(j, (left+each-1)/each); loadNext(j, result, min(left, each)) }); failed != nil {
				livingLog.Msg("no more furnaces: %s", failed.Detail) // those that burn are enough
				return
			}
		}
	}}
}

// allToSmelt is how much the bot puts in when it needs so many: all that is good for nothing else. Food and wood it also
// needs as they are, and for more than it needs it burns only coal.
func allToSmelt(inventory *bot.Inventory, from []string, needed int) int {
	item, _, _, _ := toSmelt(inventory, from, needed)
	_, isFood := protocol.ItemNamed(item).Food()
	coal := fuels()[0]
	if isFood || isPlainLog(item) {
		return needed
	}
	return max(needed, min(inventory.CountShared(item), int(sumOf(inventory.Counts(), coal.names))*coal.ticks/smeltingTicks))
}

// furnacesFor so many pieces. One more is worth it while it saves more time than it costs, but the time to wait has only a
// part of its price. New ones it makes only of stone that it does not miss.
func furnacesFor(b *bot.Bot, pieces int) int {
	counts, count := b.Inventory.Counts(), 1
	for (count+1)*fullCoal <= pieces && pieces*smeltingTicks/(count*(count+1))/waitingCosts > ticksForMore {
		count++
	}
	there := counts[aFurnace]
	if _, ok := standsHere(b, aFurnace); ok {
		there++
	}
	if _, ok := standsHere(b, aTable); ok || counts[aTable] > 0 {
		there += max(0, (int(materials[aFurnace].has(counts))-stockOfStone/2)/int(materials[aFurnace].needs))
	}
	return max(1, min(count, there))
}

// moreFurnaces when none is left for the next load, all that are missing at once.
func moreFurnaces(j *bot.Job, count int) {
	if _, ok := standsHere(j.Bot, aFurnace); !ok && j.Bot.Inventory.Counts()[aFurnace] == 0 {
		craftAtTable(aFurnace, count).Run(j)
	}
}

// loadNext furnace that stands here, or a new one. What is ready in it the bot takes before. Where something still burns it
// goes on to another.
func loadNext(j *bot.Job, result string, count int) {
	for t, ok := standsHere(j.Bot, aFurnace); ok; t, ok = standsHere(j.Bot, aFurnace) {
		isFree := false
		t.use(j, func() {
			if isFree = clearOut(j, t.Cell); isFree {
				loadOne(j, t.Cell, result, count)
			}
		})
		if isFree {
			return
		}
	}
	moreFurnaces(j, 1)
	loadOne(j, placeForWork(j, aFurnace), result, count)
}

// clearOut takes what is ready in its furnace, also what the bot has forgotten. False while something still burns there. Of
// what it does not know it looks again only after some time.
func clearOut(j *bot.Job, cell geom.Cell) (isFree bool) {
	b := j.Bot
	if s := startedAt(b, cell); s != nil {
		takeReady(j, s)
		return startedAt(b, cell) == nil
	}
	_, isBusy := emptyFurnace(j, cell)
	if t := placesOf(b).at(b, cell); isBusy && t != nil {
		t.burns = b.GameTime + mostInOne*smeltingTicks
	}
	return !isBusy
}

// loadOne furnace, which is empty.
func loadOne(j *bot.Job, cell geom.Cell, result string, count int) {
	b := j.Bot
	item, fuel, burns, count := toSmelt(b.Inventory, smelted()[result], count)
	if count == 0 {
		routine.Fail(routine.Missing, "I have no more to make %s of, or no fuel", result)
	}
	ticks := loadFurnace(j, item, count, fuel, burns, cell)
	underWayOf(b).add(b, inFurnace(result, count, cell, b.GameTime+ticks+arrivalMargin))
}

func inFurnace(result string, count int, cell geom.Cell, ready int) *started {
	return &started{what: result, cell: cell, isThere: isFurnace, ready: ready, fetch: fetchSmelted,
		gives: []plan.Amount{{Item: result, Count: count}}}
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

// fetchSmelted takes what is done, and then the furnace too when that is worth it.
func fetchSmelted(j *bot.Job, s *started) {
	comesHomeFor(j, s.cell)
	results := takeReady(j, s)
	if startedAt(j.Bot, s.cell) != nil { // not all of it
		return
	}
	leaveOrTake(j, s.cell)
	if results == 0 {
		routine.Fail(routine.NotFound, "there is no %s any more", s.what)
	}
}

// takeReady what is done out of the furnace, and forget it when that is all.
func takeReady(j *bot.Job, s *started) (results int) {
	b := j.Bot
	if name := b.Grid.At(s.cell).Name; !isFurnace(name) {
		underWayOf(b).forget(s)
		routine.Fail(routine.NotFound, "%v is gone, there is %s", s, name)
	}
	results, isBusy := emptyFurnace(j, s.cell)
	if isBusy {
		s.gives[0].Count = max(1, s.gives[0].Count-results)
		s.ready = max(s.ready, b.GameTime+smeltingTicks)
		livingLog.Msg("%v is not done yet, I got %d", s, results)
		return results
	}
	underWayOf(b).forget(s)
	return results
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
