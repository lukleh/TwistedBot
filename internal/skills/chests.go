package skills

import (
	"maps"
	"slices"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// What is in a chest, and which one of its own chests is of use to the bot. Others can have changed it, so the bot
// corrects that when it sees the chest or opens it.

const singleChest = 27 // slots

// store is what the bot knows of a chest. A double chest is one thing, with one store.
type store struct {
	half    *geom.Cell // the other one of a double chest
	content map[string]int
	isKnown bool // whether the bot has looked into it as it is now; what follows counts only then
	slots   int
	free    int // slots
	looked  int // game time
}

// otherHalfOf the chest at the cell, by ChestBlock.getConnectedDirection.
func otherHalfOf(cell geom.Cell, state *blocks.State) (half geom.Cell, ok bool) {
	way, ok := map[string]geom.Cell{"north": {X: 1}, "east": {Z: 1}, "south": {X: -1}, "west": {Z: -1}}[state.Property("facing")]
	switch state.Property("type") {
	case "left":
		return cell.Add(way), ok
	case "right":
		return cell.Sub(way), ok
	}
	return half, false
}

// seeChest: gone, or with another half than before.
func (p *places) seeChest(b *bot.Bot, t *landmark) {
	state, half := b.Grid.At(t.Cell), t.store.half
	if state.Name != aChest && half != nil && b.Grid.At(*half).Name == aChest { // that one is left
		p.drop(t)
		t.Cell, t.store.half, t.store.isKnown = *half, nil, false
		p.add(t)
		state, half = b.Grid.At(t.Cell), nil
	}
	if state.Name != aChest {
		p.drop(t)
		return
	}
	now, isDouble := otherHalfOf(t.Cell, state)
	if isDouble == (half != nil) && (!isDouble || now == *half) {
		return
	}
	p.drop(t)
	t.store.isKnown, t.store.half = false, nil
	if isDouble {
		t.store.half = &now
		if other := p.things[knownPlace{t.Dimension, now}]; other != nil { // it has become a part of this one
			p.drop(other)
			t.isOwn = t.isOwn || other.isOwn
			for name, count := range other.store.content {
				t.store.content[name] += count
			}
		}
	}
	p.add(t)
}

// chestAtHome is the one there, if there is one.
func chestAtHome(b *bot.Bot) (*landmark, bool) {
	mine, ok := homeOf(b)
	if !ok {
		return nil, false
	}
	return ownChest(b, func(t *landmark) bool { return slices.Contains(t.cells(), mine.chest()) })
}

// ownChest is the nearest one of which that is true.
func ownChest(b *bot.Bot, is func(*landmark) bool) (*landmark, bool) {
	t, _, ok := nearest(b, aChest, func(t *landmark) bool { return t.isOwn && is(t) })
	return t, ok
}

// chestWith at least so many of the item, the nearest one, and how long it takes to get there.
func chestWith(b *bot.Bot, item string, count int) (cell geom.Cell, ticks int, ok bool) {
	return placeOfChest(b, func(t *landmark) bool { return t.store.content[item] >= max(1, count) })
}

// chestWithRoom for something that is no rubble, the nearest one, and how long it takes to get there.
func chestWithRoom(b *bot.Bot) (cell geom.Cell, ticks int, ok bool) {
	return placeOfChest(b, func(t *landmark) bool { return t.store.room(b) > 0 })
}

func placeOfChest(b *bot.Bot, is func(*landmark) bool) (cell geom.Cell, ticks int, ok bool) {
	t, ticks, ok := nearest(b, aChest, func(t *landmark) bool { return t.isOwn && is(t) })
	if !ok {
		return cell, 0, false
	}
	return t.Cell, ticks, true
}

// inChests is what is in all of its own together.
func inChests(b *bot.Bot) map[string]int {
	all := map[string]int{}
	for _, t := range thingsOf(b, aChest) {
		if t.isOwn {
			for name, count := range t.store.content {
				all[name] += count
			}
		}
	}
	return all
}

// inFarChests is what is in all of its own in this dimension, without what the bot can take out now.
func inFarChests(b *bot.Bot, near map[string]int) map[string]int {
	all := map[string]int{}
	for _, t := range placesOf(b).all() {
		if t.kind == aChest && t.isOwn && t.Dimension == b.Dimension.Name {
			for name, count := range t.store.content {
				all[name] += count
			}
		}
	}
	for name, count := range near {
		all[name] -= count
	}
	return all
}

// room is how many slots are free there, or would be without the rubble that is too much. Once a day the bot goes and
// looks again, because somebody can have made room.
func (c *store) room(b *bot.Bot) int {
	if !c.isKnown || b.GameTime-c.looked >= dayTicks {
		return singleChest
	}
	free, there := c.free, maps.Clone(c.content)
	for _, name := range slices.Sorted(maps.Keys(there)) {
		if tooMuch := tooMuchRubble(there, name); tooMuch > 0 {
			there[name] -= tooMuch
			free += tooMuch / protocol.ItemNamed(name).MaxStack()
		}
	}
	return free
}

func goToChest(j *bot.Job, t *landmark) {
	b := j.Bot
	mine, isHome := homeOf(b)
	if isHome = isHome && slices.Contains(t.cells(), mine.chest()); isHome {
		goHome(j, mine)
	} else if t.Cell.Vec().Distance(b.Body.Position) > seesHome {
		goFar(j, t.Cell)
	}
	if !slices.Contains(thingsOf(b, aChest), t) { // from far it could not see that
		routine.Fail(routine.NotFound, "my chest at %v is not there any more", t.Cell)
	}
	if isHome {
		standIn(j, mine.at(0, 1))
	}
}

// openChest goes to the chest and corrects what the bot knows of it, before and after. One to which there is no way it
// leaves out from then on, but not that of its home: it would make another one there.
func openChest(j *bot.Job, t *landmark, do func(w *window)) {
	isOpen := false
	failed := routine.Try(func() {
		goToChest(j, t)
		withWindow(j, t.Cell, func(w *window) {
			isOpen, t.noWay, t.seen = true, 0, j.Bot.GameTime
			t.store.lookInto(w)
			do(w)
			t.store.lookInto(w)
		})
	})
	if failed == nil {
		return
	}
	mine := placesOf(j.Bot).home
	isAtHome := mine != nil && mine.Dimension == t.Dimension && slices.Contains(t.cells(), mine.chest())
	if failed.Reason == routine.NoPath && !isOpen && !isAtHome {
		t.leaveOut(j.Bot)
	}
	panic(failed)
}

// lookInto the open window, what the server shows there.
func (c *store) lookInto(w *window) {
	content := w.content()
	c.content, c.isKnown, c.slots, c.free, c.looked = map[string]int{}, true, len(w.own()), 0, w.j.Bot.GameTime
	for _, slot := range w.own() {
		if item := content[slot]; item.IsEmpty() {
			c.free++
		} else {
			c.content[item.Name()] += item.Count
		}
	}
}
