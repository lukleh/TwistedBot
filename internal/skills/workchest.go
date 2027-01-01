package skills

import (
	"context"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Far from a chest with room the bot does not carry everything home: it makes a chest where it is, such as at its mine.
// Earth and stone are not worth one, also with a few other things: those it throws away there.

const (
	fewThings    = 5   // kinds of them that it goes on carrying
	cellsToThrow = 400 // to look at for a place to throw from
)

// chestWays are what the planner has to know of its chests.
type chestWays struct {
	hasRoom bool           // one of them
	toRoom  int            // ticks to the nearest of those
	toItem  map[string]int // ticks to the nearest one with the item
}

func chestWaysOf(b *bot.Bot) (w chestWays) {
	_, w.toRoom, w.hasRoom = chestWithRoom(b)
	w.toItem = map[string]int{}
	for name := range inChests(b) {
		if _, ticks, ok := chestWith(b, name, 1); ok {
			w.toItem[name] = ticks
		}
	}
	return w
}

// onlyChest is for when it goes to no other one.
func onlyChest(b *bot.Bot, c *landmark) chestWays {
	w := chestWays{c.store.room(b) > 0, ticksToWalk(b, c.Cell), map[string]int{}}
	for name := range c.store.content {
		w.toItem[name] = w.toRoom
	}
	return w
}

// isFar is whether no chest with room is near.
func (w *chestWays) isFar() bool { return !w.hasRoom || w.toRoom > nearHome*ticksWayHome }

// isMostlyRubble is whether there is some, and few other things. When the bag is still too full without the rubble, only
// those are left, and the bot makes a chest for them.
func isMostlyRubble(items map[string]int) bool {
	others := 0
	for name := range items {
		if isNotPlenty(name) {
			others++
		}
	}
	return others < len(items) && others <= fewThings
}

// hasRubbleToThrow is whether that is what makes the bag too full. It throws only whole stacks: of 65 stones in stacks
// of 54, 9 and 2 one was too much, and it threw away nothing, for ever.
func hasRubbleToThrow(b *bot.Bot, items map[string]int) bool {
	return isMostlyRubble(items) && len(needlessRubble(b)) > 0
}

// putAwayHere what the bot does not need, in a new chest.
func putAwayHere(j *bot.Job) {
	b := j.Bot
	cell := placeOwn(j, aChest)
	isChest := func(name string) bool { return name == aChest }
	if failed := routine.Try(func() { openLid(j, cell) }); failed != nil {
		takeAway(j, cell, isChest)
		panic(failed)
	}
	c := placesOf(b).hasPlaced(b, cell)
	if c == nil {
		routine.Fail(routine.Refused, "my new chest is not there any more")
	}
	storingLog.Msg("I have a new chest at %v", cell)
	putInto(j, c)
}

// openLid digs away what is above the chest: under a whole block it does not open.
func openLid(j *bot.Job, chest geom.Cell) {
	b, above := j.Bot, chest.Offset(0, 1, 0)
	if !b.Grid.At(above).IsFull {
		return
	}
	mayDig := func() bool {
		ground := soilOf(b, &b.Grid.View, "")
		return isEarthOrStone(b.Grid.At(above).Name) && ground.whyUnsafe(above).isAllowed()
	}
	standStill(j)
	lid, isSeen := onBlock(above)(&b.Grid.View, b.Body.Eyes())
	if !isSeen || !mayDig() {
		routine.Fail(routine.NotFound, "there is no room above my chest")
	}
	dig(j, above, lid.point, mayDig)
}

// placeToThrow is the nearest place from where it does not come back. In the hole of a vein there is none, and with its bag full
// the bot went home from there, over 117 blocks up.
func placeToThrow(j *bot.Job) (to geom.Cell, ok bool) {
	view, start := j.Bot.Grid.Freeze(), lands(j)
	routine.Compute(j.Routine, func(ctx context.Context) struct{} {
		near := path.Flood(ctx, view, path.Query{Start: start, Return: path.ByEachStep, MaxCells: cellsToThrow, For: "where to throw"})
		for _, cell := range standsIn(near).inOrderOfCost {
			feet := middle(cell)
			if ok = !fallsBack(view, cell, feet, feet.Offset(0, eyeLevel, 0)); ok {
				to = cell
				break
			}
		}
		return struct{}{}
	}).Result()
	return to, ok
}

// throwAwayHere the earth and stone that the bot does not need.
func throwAwayHere(j *bot.Job) {
	slots, thrown := needlessRubble(j.Bot), map[string]int{}
	if len(slots) == 0 { // so that the plan leaves this out for a while
		routine.Fail(routine.NotFound, "there is no whole stack of it that I do not need")
	}
	standStill(j)
	if comesBack(j.Bot) {
		if to, ok := placeToThrow(j); ok {
			(&Trip{Goals: []geom.Cell{to}, Return: path.ByEachStep}).Go(j)
			standStill(j)
		}
	}
	if comesBack(j.Bot) {
		routine.Fail(routine.Blocked, "there is no room here to throw it away")
	}
	throwTo(j, sidesOfCell[:], slots, thrown)
	storingLog.Msg("thrown away {%s}", listOf(thrown))
}
