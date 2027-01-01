package skills

import (
	"context"
	"maps"
	"reflect"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Using what the bot holds on an entity. What a thing does to whom is not here, see husbandry.go, only how to click and
// how to see what has come of it.
//
// The server gives no answer to such a click, also when it refuses it. So the bot asks for one right after it, see
// bot.Bot.Mark: all that the click has done comes before. What the entity does by itself comes later, such as a calf.

const (
	touchReach     = 3.0 // blocks, from the eyes to the body
	touchFrom      = 2.3 // to where the bot goes for it: the animal walks on meanwhile
	mostApproaches = 12
	walksWithin    = 10 // an armadillo hides from who runs within 7 blocks of it, and takes nothing then. [Armadillo.isScaredBy]
	mostHeard      = 50
	ticksToSit     = 6
	hearts         = 18 // entity event: the animal wants to mate, and a second time when a young one has come
)

// EntityOutcome is what has come of one use on an entity.
type EntityOutcome struct {
	Outcome
	Was, Is seenOn
	Events  []int // that came for it, such as the hearts of an animal: protocol.EntityEvent
	IsGone  bool  // there is another one in its place, or it is in the bucket
	Rides   bool  // the bot, on it
}

// seenOn is what one sees on an entity.
type seenOn struct {
	Data      map[string]any
	Equipment map[string]protocol.Stack
	Holder    int // of the lead
}

func lookOver(e *bot.Entity) seenOn {
	return seenOn{maps.Clone(e.Data), maps.Clone(e.Equipment), e.Holder}
}

// isAnything is whether something has come of it at all. Only what it says of itself does not count: a villager that
// shakes its head says so too. Nor does what came beside it: that can be from somebody else, and nothing falls for a
// click that does not use up or wear the item.
func (o *EntityOutcome) isAnything() bool {
	return o.isUsed() || o.Window != nil || o.IsGone || o.Rides ||
		o.Was.Holder != o.Is.Holder || !reflect.DeepEqual(o.Was.Equipment, o.Is.Equipment)
}

// says is for a use after which the entity has this value.
func says(field string, value any) func(*EntityOutcome) bool {
	return func(o *EntityOutcome) bool { return o.Was.Data[field] != value && o.Is.Data[field] == value }
}

// onEntity is all that there is to say about one use.
type onEntity struct {
	item   inHand
	entity *bot.Entity
	point  *geom.Vec // from its feet; nil for its chest. Only an armor stand asks where it is
	sneaks bool
	lead   bool                      // the click is for the lead that it is on
	is     func(*bot.Entity) bool    // what it still has to be right before the click, nil for anything
	worked func(*EntityOutcome) bool // nil when everything that comes of it is right
}

// clicked are the entity events since the last click.
type clicked struct{ heard []protocol.EntityEvent }

func watchClicked(b *bot.Bot) {
	c := bot.State[clicked](b)
	bot.On(b, func(e protocol.EntityEvent) {
		if len(c.heard) < mostHeard {
			c.heard = append(c.heard, e)
		}
	})
}

// bodyOf the entity. The young are half as big.
func bodyOf(e *bot.Entity) *mobKind {
	size := gamedata.Bodies[e.Name]
	if e.Data["baby"] == true {
		size.Width, size.Height = size.Width/2, size.Height/2
	}
	return &mobKind{width: size.Width, height: size.Height}
}

// touches is whether a player with the eyes there can click on a body with its feet there. The server would let the bot
// do it through a wall and from farther away.
func touches(view *grid.View, eyes, feet geom.Vec, body *mobKind, most float64) bool {
	return distanceToBody(eyes, feet, body) <= most && sees(view, eyes, feet, body)
}

// isSeenNow is whether the bot knows where the entity is, and not only where it was.
func isSeenNow(b *bot.Bot, e *bot.Entity) bool {
	_, tick := e.LastSeen()
	return b.Ticks-tick <= outOfSightTicks
}

func orGone(b *bot.Bot, e *bot.Entity) {
	if b.Entities.Get(e.ID) != e || isDying(e) {
		routine.Fail(routine.NotFound, "the %s is not there any more", e.Name)
	}
}

// canTouch the entity from where the bot is.
func canTouch(b *bot.Bot, e *bot.Entity) bool {
	return isSeenNow(b, e) && touches(&b.Grid.View, b.Body.Eyes(), e.Position(), bodyOf(e), touchReach)
}

// comeTo where the bot can click on the entity. It walks on meanwhile, so that can take a few ways.
func comeTo(j *bot.Job, e *bot.Entity) {
	defer j.Doing("get to the %s", e.Name)()
	b := j.Bot
	trip := &Trip{MustWalk: func() bool { at, _ := e.LastSeen(); return at.Distance(b.Body.Position) < walksWithin }}
	for range mostApproaches {
		standStill(j)
		orGone(b, e)
		if canTouch(b, e) {
			return
		}
		at, _ := e.LastSeen()
		if !isSeenNow(b, e) && at.Distance(b.Body.Position) < closeToIt {
			if b.LookAround(j); !isSeenNow(b, e) {
				routine.Fail(routine.NotFound, "I do not see the %s any more, it was at %v", e.Name, at.Cell())
			}
			continue
		}
		view, body := b.Grid.Freeze(), bodyOf(e)
		trip.Goals = routine.Compute(j.Routine, func(ctx context.Context) []geom.Cell { return cellsToTouchFrom(ctx, view, at, body) }).Result()
		if len(trip.Goals) == 0 && isUnseen(view, at) {
			trip.Goals = []geom.Cell{at.Cell()}
		}
		if len(trip.Goals) == 0 {
			routine.Fail(routine.NoPath, "there is no place from which I could reach the %s at %v", e.Name, at.Cell())
		}
		if failed := routine.Try(func() { trip.Go(j) }); failed != nil {
			if failed.Reason == routine.NoPath {
				routine.Fail(routine.NoPath, "cannot get to the %s at %v", e.Name, at.Cell())
			}
			if failed.Reason == routine.Danger {
				panic(failed)
			}
			usingLog.Msg("%s", failed.Detail)
			j.WaitAfter(pauseTicks, "%s", failed.Detail)
		}
	}
	routine.Fail(routine.Stuck, "the %s does not let me come near", e.Name)
}

// cellsToTouchFrom are those to stand in, near enough that it can take a step. When there are none, such as for a fish,
// they can be as far away as the bot reaches.
func cellsToTouchFrom(ctx context.Context, view *grid.View, at geom.Vec, body *mobKind) (cells []geom.Cell) {
	places := placesAround(ctx, view, at.Cell())
	for _, most := range []float64{touchFrom, touchReach} {
		for _, place := range places {
			if touches(view, place.Middle().Offset(0, eyeLevel, 0), at, body, most) {
				cells = append(cells, place.Cell)
			}
		}
		if len(cells) > 0 {
			break
		}
	}
	return cells
}

// try it once. It fails when the bot has no such item or does not get there, and not when nothing comes of it.
func (u onEntity) try(j *bot.Job) (out *EntityOutcome) {
	defer j.Doing("use %s on the %s", u.item.name, u.entity.Name)()
	u.item.orMissing(j.Bot.Inventory)
	again(j, func() {
		holdThe(j, u.item) // before the way: an animal comes along to who holds what it eats
		comeTo(j, u.entity)
		holdThe(j, u.item) // it can have eaten or fought on the way
		out = u.once(j)
	})
	if u.worked == nil {
		out.Worked = out.isAnything() || u.hasSatOrStood(j, out)
	} else {
		out.Worked = u.worked(out)
	}
	return out
}

// do it once, and fail also when not that has come of it what was wanted.
func (u onEntity) do(j *bot.Job) *EntityOutcome {
	out := u.try(j)
	switch {
	case out.Worked:
		return out
	case out.isUsed():
		routine.Fail(routine.Refused, "the %s has not done what I wanted, I had %v and have %v", u.entity.Name, out.Before, out.After)
	case u.worked != nil && u.hasSatOrStood(j, out): // the same again undoes it
		if failed := routine.Try(func() { u.once(j) }); failed != nil {
			usingLog.Msg("%s", failed.Detail)
		}
	}
	routine.Fail(routine.Refused, "the %s did not take %s", u.entity.Name, u.item.name)
	return nil
}

// hasSatOrStood is whether its own animal has sat down or got up from the click. It does so for all that it does not
// take, and says it a few ticks later.
func (u onEntity) hasSatOrStood(j *bot.Job, out *EntityOutcome) bool {
	if !isMine(j.Bot, u.entity) {
		return false
	}
	before, _ := out.Was.Data["flags"].(int)
	for range ticksToSit {
		if now, _ := u.entity.Data["flags"].(int); (now^before)&sitsBit != 0 {
			return true
		}
		j.Tick()
	}
	return false
}

// orOnLead fails when the click would only take the animal off its lead. The server looks at that before it asks the
// animal itself, and only a name goes before. [Entity.interact, Mob.interact]
func (u onEntity) orOnLead(b *bot.Bot) {
	item, e := b.Inventory.Held().Name(), u.entity
	if !u.lead && e.IsOnLead && (e.Holder == b.ID && item != "name_tag" || item == "shears") {
		routine.Fail(routine.Refused, "the %s is on a lead, and the click would only take it off", e.Name)
	}
}

func (u onEntity) once(j *bot.Job) *EntityOutcome {
	b, e := j.Bot, u.entity
	point := geom.Vec{Y: bodyOf(e).height * 0.7}
	if u.point != nil {
		point = *u.point
	}
	hold := func() {
		b.LookAt(e.Position().Add(point))
		keys := b.Body.Hold(&b.Grid.View)
		keys.Sneak = keys.Sneak || u.sneaks
		b.Press(keys)
	}
	hold()
	j.Tick() // the server has to know where the bot looks
	orGone(b, e)
	if !canTouch(b, e) {
		routine.Fail(routine.Moved, "the %s has walked away before the click", e.Name)
	}
	if u.is != nil && !u.is(e) {
		routine.Fail(routine.NotFound, "the %s is not what I wanted any more", e.Name)
	}
	u.orOnLead(b)
	hold()
	known, window, vehicle := map[int]bool{}, b.Inventory.Window, b.Vehicle
	for _, other := range b.Entities.All() {
		known[other.ID] = true
	}
	out := &EntityOutcome{Was: lookOver(e), Outcome: Outcome{Before: b.Inventory.Held()}}
	at, counts, c := e.Position(), b.Inventory.Counts(), bot.State[clicked](b)
	c.heard = nil
	b.Game.Interact(e.ID, protocol.MainHand, point, u.sneaks)
	b.Game.Punch()
	number := b.Mark()
	j.Until(func() bool { return b.Acknowledged >= number }, mostAnswerTicks, routine.Refused, "the server does not answer")

	out.Is, out.After, out.Got = lookOver(e), b.Inventory.Held(), moreThan(counts, b.Inventory.Counts())
	out.IsGone = b.Entities.Get(e.ID) != e
	out.Rides = b.Vehicle != nil && b.Vehicle != vehicle
	for _, event := range c.heard {
		if event.Entity == e.ID {
			out.Events = append(out.Events, event.Kind)
		}
	}
	for _, other := range b.Entities.Near(at, entitiesNear) {
		if !known[other.ID] {
			out.Came = append(out.Came, other)
		}
	}
	if b.Inventory.Window != window {
		out.Window = b.Inventory.Window
	}
	return out
}

// moreThan is how many more there are now of each item, below 0 for what is used up.
func moreThan(before, now map[string]int) map[string]int {
	got := maps.Clone(now)
	for name, count := range before {
		got[name] -= count
	}
	maps.DeleteFunc(got, func(_ string, count int) bool { return count == 0 })
	return got
}

// pickUpWhatCame of it. What the bot cannot get to, it leaves.
func (o *EntityOutcome) pickUpWhatCame(j *bot.Job) {
	for _, e := range o.Came {
		if _, isItem := e.Item(); !isItem {
			continue
		}
		if failed := routine.Try(func() { pickUp(j, e, nil) }); failed != nil {
			usingLog.Msg("%s", failed.Detail)
		}
	}
}

func (o *EntityOutcome) heard(event int) bool { return slices.Contains(o.Events, event) }

// UseOnEntity is a click on the entity with the item, or with the free hand when that is empty.
func UseOnEntity(item string, e *bot.Entity) bot.Order {
	hand, with := noItem, "my free hand"
	if item != "" {
		hand, with = itemNamed(item).cheapest(), item
	}
	return bot.Order{Skill: "use on entity", Args: map[string]any{"item_name": item, "entity": e.ID}, Title: "use " + with + " on the " + e.Name,
		Run: func(j *bot.Job) {
			out := onEntity{item: hand, entity: e}.do(j)
			if out.Window != nil { // nobody here knows what to do with it
				j.Bot.Inventory.CloseWindow()
			}
		}}
}
