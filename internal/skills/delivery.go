package skills

import (
	"fmt"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

// What becomes of the things that the bot has thrown to the commander.
//
// The server says who has picked up each thing. When a player has room for a part of a stack only, it says nothing, not
// even that the stack is smaller. Things that lie together become one stack: one of them goes away, nobody has taken it,
// and in the same tick of the server the other one grows. The server seldom says where something flies, so the other one
// is not always the nearest to the last known place, but it is not far from there.
//
// What goes away without that is lost, or was never thrown: when a command gives the bot something, the server shows it
// at the hand for one tick.

const (
	nearHand = 0.5 // blocks, where something thrown appears
	mostWay  = 8   // blocks that it can be away from its last known place
	mostGap  = 3   // ticks of the bot in which the packets of one tick of the server come
)

// thrownStack is a stack with some that the bot has thrown; there can be others in it.
type thrownStack struct {
	entity *bot.Entity
	count  int
}

// lostStack is one that has gone away, and nobody has taken it.
type lostStack struct {
	thrownStack
	at int // tick
}

// delivery belongs to one order, also when it starts again after a death or a new connection.
type delivery struct {
	given       int               // what the bot has thrown, or could have
	unconfirmed int               // of them, not yet by the server
	arrived     int               // the commander has them
	takenBack   int               // by the bot
	hands       func() []geom.Vec // from where the bot throws, only while it does
	lying       []thrownStack
	gone        []lostStack
	sizes       map[*bot.Entity]int // of all stacks on the ground, to see that one grows
}

// deliveries is where the handlers of events find that of the order which the bot does now.
type deliveries struct{ now *delivery }

// watchDeliveries registers the handlers.
func watchDeliveries(b *bot.Bot) {
	current := bot.State[deliveries](b)
	bot.On(b, func(e protocol.AddEntity) {
		if entity := b.Entities.Get(e.Entity); current.now != nil && entity != nil && entity.Name == "item" {
			current.now.added(entity)
		}
	})
	bot.On(b, func(e protocol.SetEntityData) {
		if entity := b.Entities.Get(e.Entity); current.now != nil && entity != nil {
			if stack, ok := entity.Item(); ok && entity.Name == "item" {
				current.now.sized(entity, stack.Count, b.Ticks)
			}
		}
	})
	bot.On(b, func(e protocol.TakeItemEntity) {
		if entity := b.Entities.Get(e.Entity); current.now != nil && entity != nil {
			commander := b.Commander.Entity()
			// It can have grown and be taken in the same tick of the server, which only says how many were taken then.
			if stack, ok := entity.Item(); ok && entity.Name == "item" {
				current.now.sized(entity, max(e.Count, stack.Count, current.now.sizes[entity]), b.Ticks)
			}
			current.now.taken(entity, e.Taker, e.Taker == b.ID, commander != nil && e.Taker == commander.ID)
		}
	})
	bot.On(b, func(e protocol.RemoveEntities) {
		if current.now != nil {
			current.now.removed(e.Entities, b.Ticks)
		}
	})
	bot.On(b, func(bot.NewSurroundings) {
		if current.now != nil { // the numbers of the entities are other ones now
			current.now.lying, current.now.gone, current.now.sizes = nil, nil, map[*bot.Entity]int{}
		}
	})
}

// begin to hear about it.
func (d *delivery) begin(b *bot.Bot) {
	current := bot.State[deliveries](b)
	if current.now == d {
		return
	}
	current.now, d.sizes = d, map[*bot.Entity]int{}
	for _, entity := range b.Entities.All() {
		if stack, ok := entity.Item(); ok {
			d.sizes[entity] = stack.Count
		}
	}
}

func (d *delivery) added(entity *bot.Entity) {
	if d.hands != nil && slices.ContainsFunc(d.hands(), func(hand geom.Vec) bool {
		return entity.Position().Distance(hand) < nearHand
	}) {
		d.lying = append(d.lying, thrownStack{entity, 1})
	}
}

func (d *delivery) taken(entity *bot.Entity, taker int, isBot, isCommander bool) {
	if stack, ok := entity.Item(); ok {
		d.sizes[entity] = stack.Count
	}
	i := slices.IndexFunc(d.lying, func(l thrownStack) bool { return l.entity == entity })
	if i < 0 {
		return
	}
	switch count := d.lying[i].count; {
	case isBot:
		d.takenBack += count
	case isCommander:
		d.arrived += count
	default:
		collectingLog.Msg("%d for the commander were taken by %d", count, taker)
	}
	d.lying = slices.Delete(d.lying, i, i+1)
}

func (d *delivery) removed(ids []int, now int) {
	for entity := range d.sizes {
		if slices.Contains(ids, entity.ID) {
			delete(d.sizes, entity)
		}
	}
	d.lying = slices.DeleteFunc(d.lying, func(l thrownStack) bool {
		is := slices.Contains(ids, l.entity.ID)
		if is {
			d.gone = append(d.gone, lostStack{l, now})
		}
		return is
	})
}

// sized: when a stack grows, those that have just gone away have become a part of it. Which one does not matter, only
// how many. More stacks can come together at once.
func (d *delivery) sized(entity *bot.Entity, size, now int) {
	by := size - d.sizes[entity]
	if _, isKnown := d.sizes[entity]; !isKnown {
		by = 0
	}
	d.sizes[entity] = size
	if by <= 0 {
		return
	}
	d.forgetGone(now)
	whole, all := by, d.gone
	slices.SortStableFunc(all, func(a, b lostStack) int { return b.count - a.count }) // small ones fit in the next one too
	d.gone = nil
	for _, g := range all {
		if by > 0 && g.count <= whole && isSameItem(entity, g.entity) && entity.Position().Distance(g.entity.Position()) < mostWay {
			joined := min(g.count, by)
			d.join(entity, joined)
			by, g.count = by-joined, g.count-joined
		}
		if g.count > 0 {
			d.gone = append(d.gone, g)
		}
	}
}

func isSameItem(a, b *bot.Entity) bool {
	one, ok := a.Item()
	other, isOther := b.Item()
	return ok && isOther && one.Item == other.Item
}

func (d *delivery) join(entity *bot.Entity, count int) {
	for i := range d.lying {
		if d.lying[i].entity == entity {
			d.lying[i].count += count
			return
		}
	}
	d.lying = append(d.lying, thrownStack{entity, count})
}

func (d *delivery) forgetGone(now int) {
	d.gone = slices.DeleteFunc(d.gone, func(g lostStack) bool {
		isOver := now-g.at > mostGap
		if isOver {
			collectingLog.Msg("%d for the commander have gone away at %v, and nobody has taken them", g.count, g.entity.Position())
		}
		return isOver
	})
}

// isOnItsWay is whether the commander can still get some.
func (d *delivery) isOnItsWay(now int) bool {
	d.forgetGone(now)
	return len(d.gone) > 0 || len(d.stillLying()) > 0
}

// stillLying are they with how many the bot has thrown; there can be less in the stack.
func (d *delivery) stillLying() (out []thrownStack) {
	for _, l := range d.lying {
		if stack, ok := l.entity.Item(); ok {
			l.count = min(l.count, stack.Count)
		}
		if l.count > 0 {
			out = append(out, l)
		}
	}
	return out
}

// notFound of those that the bot has thrown, or may have.
func (d *delivery) notFound() int {
	lost := d.given - d.arrived - d.takenBack
	for _, l := range d.stillLying() {
		lost -= l.count
	}
	return lost
}

// problems are what the commander did not get, by what the server says, and where it is.
func (d *delivery) problems(name string) (said []string) {
	// The server can be unclear about what the bot has thrown, and then clear about where it is.
	if missing := min(d.unconfirmed, d.notFound()); missing > 0 {
		said = append(said, fmt.Sprintf("%d %s may be missing, I am not sure that I have thrown them", missing, name))
	}
	var cells []geom.Cell
	counts := map[geom.Cell]int{}
	for _, l := range d.stillLying() {
		cell := l.entity.Position().Cell()
		if counts[cell] == 0 {
			cells = append(cells, cell)
		}
		counts[cell] += l.count
	}
	for _, cell := range cells {
		said = append(said, fmt.Sprintf("%d %s did not get to you, they lie at %v", counts[cell], name, cell))
	}
	if d.takenBack > 0 {
		said = append(said, fmt.Sprintf("I have picked up %d %s again", d.takenBack, name))
	}
	if lost := d.notFound() - d.unconfirmed; lost > 0 {
		said = append(said, fmt.Sprintf("%d %s may not have got to you, I do not know where they are", lost, name))
	}
	return said
}
