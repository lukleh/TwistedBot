package skills

import (
	"cmp"
	"slices"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/plan"
)

// The useful things that the bot has seen: what they are, where, and whether they are its own. It notices them when it
// sees the block, and forgets one when it sees that it is gone. What is not its own it takes nothing from.

const (
	aChest   = "chest"
	aFurnace = "furnace"
	aTable   = plan.Table
	aBed     = "bed" // where its head is
)

// kindOf the block. Another kind of thing needs its name here.
func kindOf(state *blocks.State) string {
	switch name := state.Name; {
	case name == aChest || name == aFurnace || name == aTable:
		return name
	case isBed(name) && state.Property("part") == "head":
		return aBed
	}
	return ""
}

type landmark struct {
	kind string
	knownPlace
	isOwn   bool
	forWork bool // the bot has placed it only for its own work, so it may take it along again
	seen    int  // game time when the bot has noticed or used it last
	noWay   int  // game time until which it leaves it out, because there was no way to it
	burns   int  // game time until which it leaves the furnace alone, because something burns there that it does not know of

	store *store // of a chest
}

// notice the block, which is new to the bot or has changed.
func (p *places) notice(b *bot.Bot, cell geom.Cell) {
	at, state := knownPlace{b.Dimension.Name, cell}, b.Grid.At(cell)
	if t := p.things[at]; t != nil {
		p.see(b, t)
	}
	kind := kindOf(state)
	if kind == "" || p.things[at] != nil {
		return
	}
	if half, ok := otherHalfOf(cell, state); ok && kind == aChest {
		if t := p.things[knownPlace{at.Dimension, half}]; t != nil {
			if p.see(b, t); p.things[at] != nil {
				return
			}
		}
	}
	p.add(&landmark{kind: kind, knownPlace: at, seen: b.GameTime})
	p.see(b, p.things[at])
}

func (p *places) add(t *landmark) {
	if t.kind == aChest && t.store == nil {
		t.store = &store{content: map[string]int{}}
	}
	if p.things == nil {
		p.things = map[knownPlace]*landmark{}
	}
	for _, cell := range t.cells() {
		p.things[knownPlace{t.Dimension, cell}] = t
	}
}

func (p *places) drop(t *landmark) {
	for _, cell := range t.cells() {
		delete(p.things, knownPlace{t.Dimension, cell})
	}
}

func (t *landmark) cells() []geom.Cell {
	if t.store != nil && t.store.half != nil {
		return []geom.Cell{t.Cell, *t.store.half}
	}
	return []geom.Cell{t.Cell}
}

// see what the thing is now, as far as the bot knows.
func (p *places) see(b *bot.Bot, t *landmark) {
	if p.things[t.knownPlace] != t { // it is gone already, or a part of another one
		return
	}
	state := b.Grid.At(t.Cell)
	if t.Dimension != b.Dimension.Name || !state.IsKnown() {
		return
	}
	if t.kind == aChest {
		p.seeChest(b, t)
		return
	}
	if kindOf(state) != t.kind {
		p.drop(t)
	}
}

// hasPlaced something here, so it is the bot's own.
func (p *places) hasPlaced(b *bot.Bot, cell geom.Cell) *landmark {
	p.notice(b, cell)
	t := p.things[knownPlace{b.Dimension.Name, cell}]
	if t != nil {
		t.isOwn, t.seen = true, b.GameTime
	}
	return t
}

// at is what the bot knows there, in the dimension where it is, or nil.
func (p *places) at(b *bot.Bot, cell geom.Cell) *landmark {
	return p.things[knownPlace{b.Dimension.Name, cell}]
}

// all things once, always in the same order.
func (p *places) all() (out []*landmark) {
	for at, t := range p.things {
		if at.Cell == t.Cell {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b *landmark) int {
		return cmp.Or(cmp.Compare(a.Dimension, b.Dimension), cmp.Compare(a.kind, b.kind), compareCells(a.Cell, b.Cell))
	})
	return out
}

func compareCells(a, b geom.Cell) int {
	return cmp.Or(cmp.Compare(a.X, b.X), cmp.Compare(a.Y, b.Y), cmp.Compare(a.Z, b.Z))
}

// nearest thing of the kind in this dimension by the ways that the bot knows, and how long it takes to get there. Those
// that are very far it leaves out.
func nearest(b *bot.Bot, kind string, is func(*landmark) bool) (best *landmark, ticks int, ok bool) {
	for _, t := range thingsOf(b, kind) {
		if !is(t) {
			continue
		}
		if takes := ticksToThing(b, t); !ok || takes < ticks {
			best, ticks, ok = t, takes, true
		}
	}
	return best, ticks, ok
}

// thingsOf the kind that are not too far, and not those to which there was no way or around which the bot has died.
func thingsOf(b *bot.Bot, kind string) (out []*landmark) {
	places := placesOf(b)
	for _, t := range places.all() {
		if t.kind != kind || t.Dimension != b.Dimension.Name ||
			t.Cell.Vec().Distance(b.Body.Position)*ticksWayHome > mostTicksHome {
			continue
		}
		if places.see(b, t); places.things[t.knownPlace] == t && !t.isLeftOut(b) &&
			!(t.isOwn && leavesOut(b, "my "+kind+" at "+t.Cell.String(), t.Cell)) {
			out = append(out, t)
		}
	}
	return out
}

// leaveOut a thing to which there is no way, for a day. Otherwise the bot goes there again for each thing that is in it.
func (t *landmark) leaveOut(b *bot.Bot) {
	t.noWay = b.GameTime + dayTicks
	placesLog.Msg("no way to the %s at %v, I leave it out for a day", t.kind, t.Cell)
}

// isLeftOut until the day is over, or the bot can use it from where it is.
func (t *landmark) isLeftOut(b *bot.Bot) bool {
	if t.noWay <= b.GameTime {
		return false
	}
	if _, ok := onBlock(t.Cell)(&b.Grid.View, b.Body.Eyes()); ok {
		t.noWay = 0
	}
	return t.noWay > 0
}

// ticksToThing over the trails that the bot knows, or straight there with something for what is in the way. To what the
// server does not show it, it only goes over the trails (goFar), however much longer they are.
func ticksToThing(b *bot.Bot, t *landmark) int {
	here, trails := b.Body.Position, placesOf(b).trailsOf(b)
	ticks := t.Cell.Vec().Distance(here) * ticksWayHome
	if route := trails.route(here.Cell(), t.Cell, closedEnds{}); len(route) > 0 {
		first, last := trails.points[route[0]], trails.points[route[len(route)-1]]
		known := (first.Vec().Distance(here) + trails.lengthOf(route) + last.Distance(t.Cell)) * ticksForBlock
		if known < ticks || !b.Grid.IsLoaded(t.Cell.X, t.Cell.Z) {
			ticks = known
		}
	}
	return int(ticks)
}

// noticing gets each block that the bot sees for the first time or that changes in its sight.
type noticing struct {
	b *bot.Bot
	p *places
}

func (n *noticing) BlockChanged(cell geom.Cell) { n.p.notice(n.b, cell) }

// ColumnReplaced brings back only what the bot has noticed before.
func (n *noticing) ColumnReplaced(grid.Column) {}

// watch the world in which the bot is now. It gets another one when it connects again.
func (p *places) watch(b *bot.Bot) {
	if p.watched == b.Grid {
		return
	}
	if p.unwatch != nil {
		p.unwatch()
	}
	p.watched, p.unwatch = b.Grid, b.Grid.Observe(&noticing{b, p})
}
