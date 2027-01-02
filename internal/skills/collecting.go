package skills

import (
	"fmt"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Getting so many of something: it is dug or caught at a source, falls to the ground, and the bot picks it up.

var collectingLog = logbook.Log("COLLECTING")

const (
	mostFailures  = 5  // in a row
	nearDrops     = 16 // blocks; the bot goes for what lies farther only when there is nothing else
	farPiece      = 8  // the bot picks up what lies around before it goes there
	mostMissing   = 8  // things that have fallen and that the bot did not get, unless it got more
	usualStack    = 64
	givenUpTicks  = 2400 // until the bot tries again what it could not get to
	tryAgainTicks = 100  // when something was only in the way

	mostTicksAlong = 600 // for more than it needs now; something may wait for that
)

// wanted is what the bot collects: one kind of item, or some that are as good as each other.
type wanted struct {
	name   string // for messages, such as "logs"
	where  string // it is found, such as "trees"
	isItem func(protocol.Stack) bool
}

// held is how many of them the bot has.
func (w wanted) held(b *bot.Bot) (count int) {
	for _, slot := range b.Inventory.Occupied() {
		if item := b.Inventory.Slots[slot]; w.isItem(item) {
			count += item.Count
		}
	}
	return count
}

// hasRoom is whether at least one more could come to the inventory.
func (w wanted) hasRoom(b *bot.Bot) bool {
	for _, stack := range b.Inventory.Slots[bot.MainSlot:bot.OffhandSlot] {
		if stack.IsEmpty() || w.isItem(stack) && stack.Changes == "" && stack.Count < stack.MaxStack() {
			return true
		}
	}
	return false
}

// hasRoomFor is whether one more of the item can be broken off or picked up, when the bot still has to pick up those
// lying, by the name. Of a new stack only the first one: until the bot has it, something else, such as a sapling from
// the tree, can take the slot. What somebody has given a name goes to a stack of its own.
func hasRoomFor(b *bot.Bot, item protocol.Item, lying map[string]int) bool {
	room, empty := map[protocol.Item]int{}, 0
	for _, stack := range b.Inventory.Slots[bot.MainSlot:bot.OffhandSlot] {
		if stack.IsEmpty() {
			empty++
		} else {
			room[stack.Item] += stack.MaxStack() - stack.Count
		}
	}
	for name, count := range lying {
		if other := protocol.ItemNamed(name); other != item {
			empty -= (max(0, count-room[other]) + usualStack - 1) / usualStack
		}
	}
	count := 0
	if item.Changes == "" {
		count = lying[item.Name()]
	}
	if empty > 0 {
		return count <= room[item]
	}
	return count < room[item]
}

// source is where the bot gets something from: trees, the ground or animals. One is made for each order.
type source interface {
	// nearest is where the next piece is, so that what lies around is picked up before the bot goes far away. Lying is
	// what the bot still has to pick up, by the name of the item: it does not look for what has no room then. Not ok
	// when there is no piece that the bot could get.
	nearest(j *bot.Job, lying map[string]int) (at geom.Vec, ok bool)
	// get goes there and digs the block or kills the animal. It returns how many items should have fallen from it, 0 when
	// that is not known. Not ok when it could not get to it, then it does not try the same again. Other problems are
	// failures.
	get(j *bot.Job) (falls int, ok bool)
	// pickUp what has fallen, in the way that is safe there.
	pickUp(j *bot.Job, drop *bot.Entity)
	// moved: the bot is somewhere else now, or somebody asks for it again, so it can try again what it could not get to.
	moved()
	// whyNoMore says why nearest has found nothing. The text goes on after "I have 5 and ", such as "see no more trees
	// with logs".
	whyNoMore() (routine.Reason, string)
}

// sourceOf is what the bot has to do for an item: "logs" for those of any tree, "meat" for any of it, or the name of an
// item. Not ok when it does not know where to get that.
func sourceOf(b *bot.Bot, what string) (w wanted, from source, ok bool) {
	switch {
	case isMined(what):
		w, from = newGround(b, what)
	case isCaught(what):
		w, from = newHunt(b, what)
	case what == "logs" || isPlainLog(what):
		w, from = newTrees(b, what)
	case isDugOut(what):
		w, from = newAnyBlocks(b, what)
	default:
		return w, nil, false
	}
	return w, from, true
}

// ---- what the bot could not get

// givenUp is what the bot could not get to, or could not pick up, and until when it does not try that again. It belongs
// to the bot and not to an order: a bot that lives on its own asks for the same thing again and again.
type givenUp struct {
	cells map[geom.Cell]int // tick
	drops map[*bot.Entity]givenUpDrop
}

type givenUpDrop struct {
	until  int
	at     geom.Cell // it can be another matter when it lies somewhere else
	noPath bool
	from   []geom.Cell // where it could be picked up from, as far as the bot knew
}

func givenUpBy(b *bot.Bot) *givenUp {
	g := bot.State[givenUp](b)
	if g.cells == nil {
		g.cells, g.drops = map[geom.Cell]int{}, map[*bot.Entity]givenUpDrop{}
	}
	return g
}

// giveUpDrop after a failure to pick it up.
func giveUpDrop(b *bot.Bot, drop *bot.Entity, why *routine.Failed) {
	g := givenUpBy(b)
	for other := range g.drops {
		if b.Entities.Get(other.ID) != other {
			delete(g.drops, other)
		}
	}
	ticks := givenUpTicks
	if why.Reason != routine.NoPath && why.Reason != routine.Refused {
		ticks = tryAgainTicks
	}
	g.drops[drop] = givenUpDrop{b.Ticks + ticks, drop.Position().Cell(), why.Reason == routine.NoPath,
		cellsToPickUpFrom(&b.Grid.View, drop.Position())}
	stack, _ := drop.Item()
	logbook.Debug("drop").Text("what", "given up").Int("id", drop.ID).Text("item", stack.Name()).Int("count", stack.Count).
		Point("at", drop.Position()).Text("why", why.Detail).End()
}

// isGivenUp is whether the bot has tried to pick it up not long ago, and whether it could not get there. Not any more when it has
// seen more of the place since then, or has changed it.
func isGivenUp(b *bot.Bot, drop *bot.Entity) (is, noPath bool) {
	g, ok := givenUpBy(b).drops[drop]
	return ok && b.Ticks < g.until && g.at == drop.Position().Cell() &&
		(!g.noPath || slices.Equal(g.from, cellsToPickUpFrom(&b.Grid.View, drop.Position()))), g.noPath
}

// triesAgainIn so many ticks to pick up one of those that the bot did not get because something was in the way, 0 when
// there is none. Each of these that fails again counts as a failure.
func (w wanted) triesAgainIn(b *bot.Bot) (ticks int) {
	for drop, g := range givenUpBy(b).drops {
		left := g.until - b.Ticks
		if stack, ok := drop.Item(); ok && w.isItem(stack) && b.Entities.Get(drop.ID) == drop && left > 0 && left <= tryAgainTicks &&
			(ticks == 0 || left < ticks) {
			ticks = left
		}
	}
	return ticks
}

// ---- the loop

// drops of what is wanted, the nearest first: those that the bot can still get, how many it has given up, and how many
// of these because there is no way to them.
func (w wanted) drops(b *bot.Bot) (drops []*bot.Entity, left, outOfReach int) {
	for _, entity := range b.Entities.Near(b.Body.Position, math.Inf(1)) {
		stack, ok := entity.Item()
		if !ok || entity.Name != "item" || !w.isItem(stack) { // a frame has an item too
			continue
		}
		if isAlone(b) && (isLitter(b, entity.Position()) || leavesOut(b, "what lies there", entity.Position().Cell())) {
			continue
		}
		is, noPath := isGivenUp(b, entity)
		if is {
			left += stack.Count
			if noPath {
				outOfReach += stack.Count
			}
		} else if hasRoomFor(b, stack.Item, nil) {
			drops = append(drops, entity)
		}
	}
	return drops, left, outOfReach
}

// collect until the bot has so many of them, with those it had before. It ends with a true reason, and before it cuts
// the whole forest for nothing: when much more has fallen than it got.
func collect(j *bot.Job, w wanted, count int, from source) {
	defer j.Doing("collect %d %s", count, w.name)()
	b := j.Bot
	if !isAlone(b) { // somebody has asked for it now, perhaps after they have opened a way
		*bot.State[givenUp](b) = givenUp{}
		from.moved()
	}
	fallen, gained, failures := 0, 0, 0
	askForContent(j) // what was picked up comes into the inventory later than it is gone from the ground
	for held := w.held(b); ; askForContent(j) {
		before := held
		if held = w.held(b); held >= count {
			takeAlong(j, w, from)
			if isAlone(b) {
				takeLeftovers(j, from)
			}
			return
		}
		gained += max(0, held-before)
		if !w.hasRoom(b) {
			routine.Fail(routine.Refused, "I have %d and no room for more %s", held, w.name)
		}
		drops, left, outOfReach := w.drops(b)
		lying, near, all := map[string]int{}, 0, 0
		for _, drop := range drops {
			stack, _ := drop.Item()
			lying[stack.Name()] += stack.Count
			all += stack.Count
			if drop.Position().Distance(b.Body.Position) <= nearDrops {
				near += stack.Count
			}
		}
		// First it picks up what it has dug: the block is gone, so nothing would bring it back here for that.
		isLeaving := false
		if near == 0 {
			mayLeave(j)
		} else {
			why, _ := whyLeave(j)
			isLeaving = why != ""
		}
		missing := fallen - gained - all
		isTooMuch := missing > max(mostMissing, gained)
		hasDone := false
		failed := routine.Try(func() {
			if !isTooMuch && !isLeaving && held+near < count {
				at, ok := from.nearest(j, lying)
				if ok && (near == 0 || at.Distance(b.Body.Eyes()) <= farPiece) {
					if near > 0 {
						defer unfinished(b)()
					}
					falls, ok := from.get(j)
					fallen += falls
					if ok {
						failures = 0
					}
					hasDone = true
					return
				}
			}
			if len(drops) > 0 && !isTooMuch {
				hasDone = true
				if failed := routine.Try(func() { from.pickUp(j, drops[0]) }); failed != nil {
					giveUpDrop(b, drops[0], failed)
					if failed.Reason != routine.NoPath { // that says nothing about the others
						panic(failed)
					}
					collectingLog.Msg("%s", failed.Detail)
					return
				}
				failures = 0
			}
		})
		if failed != nil {
			if failures++; failures == mostFailures || failed.Reason == routine.Danger {
				panic(failed)
			}
			collectingLog.Msg("%s", failed.Detail)
			j.WaitAfter(pauseAfterFailure, "%s", failed.Detail)
			continue
		}
		if hasDone {
			continue
		}
		if ticks := w.triesAgainIn(b); ticks > 0 && !isTooMuch && !isAlone(b) { // one of them lies there, and was only missed
			j.WaitAfter(ticks, "I try again to pick up %s", w.name)
			continue
		}
		where := ""
		if outOfReach > 0 {
			where = fmt.Sprintf(". %d %s lie where I cannot get to, or not back", outOfReach, w.name)
		}
		if isTooMuch {
			what := fmt.Sprintf("I did not get %d", missing)
			if gone := missing - left; gone > 0 {
				what = fmt.Sprintf("%d are gone", gone)
			}
			routine.Fail(routine.Refused, "I have %d, and of the %d %s that I have cut %s%s", held, fallen, w.name, what, where)
		}
		reason, why := from.whyNoMore()
		routine.Fail(reason, "I have %d and %s%s", held, why, where)
	}
}

// deposit is a source where the next piece can be right beside the last one.
type deposit interface {
	// hasMoreHere is whether it is, and costs little. Then get takes that one.
	hasMoreHere(j *bot.Job) bool
}

// takeAlong what is right beside the bot when it has enough for the moment: it would come back for it later. Only what it
// can use and not for long, and only when it lives on its own: somebody who asks for a number gets that. What does not
// work is left there.
func takeAlong(j *bot.Job, w wanted, from source) {
	b := j.Bot
	more, ok := from.(deposit)
	if !ok || !isAlone(b) {
		return
	}
	defer j.Doing("take more %s along", w.name)()
	ends := b.Ticks + mostTicksAlong
	failed := routine.Try(func() {
		for hasTaken := false; ; {
			drops, _, _ := w.drops(b)
			switch {
			case hasTaken && len(drops) > 0 && drops[0].Position().Distance(b.Body.Position) <= nearDrops:
				if failed := routine.Try(func() { from.pickUp(j, drops[0]) }); failed != nil {
					giveUpDrop(b, drops[0], failed)
					panic(failed)
				}
			case b.Ticks < ends && isOfUse(b, w.name) && more.hasMoreHere(j):
				mayLeave(j)
				func() {
					defer unfinished(b)()
					from.get(j)
				}()
				hasTaken = true
			default:
				return
			}
		}
	})
	if failed != nil {
		collectingLog.Msg("I leave the rest: %s", failed.Detail)
	}
}

// isOfUse is whether the bot would get more of the item for its stock later, when it has nothing better to do.
func isOfUse(b *bot.Bot, item string) bool {
	return slices.ContainsFunc(stocks(), func(s stock) bool { return s.get == item && s.isOfUse(factsOf(b)) })
}

// Get so many of it for the bot itself, with those it had before.
func Get(what string, count int) bot.Order {
	return bot.Order{Skill: "get", Args: map[string]any{"what": what, "count": count},
		Title: fmt.Sprintf("get %d %s", count, inWords(what)), Run: func(j *bot.Job) {
			w, from, ok := sourceOf(j.Bot, what)
			if !ok {
				routine.Fail(routine.NotFound, "I do not know where %s comes from", what)
			}
			collect(j, w, count, from)
		}}
}

// askForContent of the inventory: what was picked up comes there later than it is gone from the ground. All clicks are
// done then, and Answer of the inventory says how many of each item the bot has.
func askForContent(j *bot.Job) {
	inventory := j.Bot.Inventory
	inventory.AskForContent()
	failed := routine.Try(func() {
		j.Until(func() bool { _, ok := inventory.Answer(); return ok }, mostAnswerTicks, routine.Refused,
			"the server does not answer my clicks")
	})
	if failed != nil {
		inventory.Unanswered = 0
		panic(failed)
	}
}
