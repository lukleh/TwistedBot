package skills

import (
	"context"
	"math"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Animals as a source of meat, leather, feathers and wool. The bot leaves those that somebody keeps: with a name, on a
// lead, in a boat or a minecart, and those that cannot get far, because there is a fence around.

var huntingLog = logbook.Log("HUNTING")

const (
	meat             = "meat" // any of it
	seenFrom         = 64     // blocks
	penCells         = 200    // who cannot get to so many is kept by somebody
	mostHuntTicks    = 900    // for one animal
	huntCells        = 3000   // of a search for the way to one, enough for a detour of its own length
	unreachableTicks = 2400   // until it tries again; the animal walks around
	mostJumpTicks    = 100
	closeToIt        = 8 // blocks; there the bot sees whether there is a fence around
	sweepReach       = 4
	// A blow with a sword also hits who is so near to the animal, to the sides and up, and to the bot. It is 1, 0.25 and
	// 3 blocks, the rest is for those who walk before the server gets the blow. [Player.doSweepAttack]
	sweepAside, sweepUp = 1.5, 0.75

	shearedWool, colourOfWool = 16, 15 // bits
)

var (
	cowKind     = mobKind{health: 10, height: 1.4, width: 0.9}
	animalKinds = kindsByType(map[string]mobKind{
		"cow": cowKind, "mooshroom": cowKind, "pig": {health: 10, height: 0.9, width: 0.9},
		"sheep": {health: 8, height: 1.3, width: 0.9}, "chicken": {health: 4, height: 0.7, width: 0.4},
		"rabbit": {health: 3, height: 0.6, width: 0.49},
	})
	largestKind = mobKind{height: 2.5, width: 1.4} // for those whose size the bot does not know

	// By the loot tables of the official game. Of ten rabbits one drops a foot.
	animalsWith = map[string][]string{
		"beef": {"cow", "mooshroom"}, "leather": {"cow", "mooshroom"}, "porkchop": {"pig"}, "mutton": {"sheep"},
		"chicken": {"chicken"}, "feather": {"chicken"}, "rabbit": {"rabbit"}, "rabbit_hide": {"rabbit"},
		"rabbit_foot": {"rabbit"},
	}
	kindsOfMeat = []string{"beef", "porkchop", "mutton", "chicken", "rabbit"}
	woolColours = [...]string{"white", "orange", "magenta", "light_blue", "yellow", "lime", "pink", "gray", "light_gray",
		"cyan", "purple", "blue", "brown", "green", "red", "black"} // in the order of their numbers
)

// isCaught is whether the item comes from animals. "meat" is any of it.
func isCaught(item string) bool {
	colour, isWool := strings.CutSuffix(item, "_wool")
	return item == meat || animalsWith[item] != nil || isWool && slices.Contains(woolColours[:], colour)
}

// isWild is whether nobody keeps the animal: it has no name, no lead and no owner. The young are left alone too.
func isWild(animal *bot.Entity) bool {
	return animal.Data["baby"] != true && animal.Data["custom_name"] == nil && animal.Data["owneruuid"] == nil &&
		!animal.IsOnLead && animal.Vehicle == nil
}

// woolOf is the name of the wool that a sheep has now. Not ok for a sheared one, a lamb, or another animal.
func woolOf(animal *bot.Entity) (name string, ok bool) {
	wool, _ := animal.Data["wool"].(int)
	if animal.Name != "sheep" || animal.Data["baby"] == true || wool&shearedWool != 0 {
		return "", false
	}
	return woolColours[wool&colourOfWool] + "_wool", true
}

// herd are the animals that have what the bot wants. For the bot they are what trees are when it needs logs.
type herd struct {
	bot         *bot.Bot
	item        string
	unreachable map[int]*bot.Entity // by the number, which another one can get later
	lying       map[string]int
}

func newHunt(b *bot.Bot, item string) (wanted, source) {
	return wanted{name: item, where: "animals", isItem: func(s protocol.Stack) bool {
		return !s.IsEmpty() && (s.Name() == item || item == meat && slices.Contains(kindsOfMeat, s.Name()))
	}}, &herd{bot: b, item: item, unreachable: map[int]*bot.Entity{}}
}

// itemsFrom the animal that the bot wants.
func (h *herd) itemsFrom(animal *bot.Entity) (items []string) {
	if strings.HasSuffix(h.item, "_wool") {
		if wool, ok := woolOf(animal); ok && wool == h.item {
			return []string{wool}
		}
		return nil
	}
	kinds := []string{h.item}
	if h.item == meat {
		kinds = kindsOfMeat
	}
	for _, kind := range kinds {
		if slices.Contains(animalsWith[kind], animal.Name) {
			items = append(items, kind)
		}
	}
	return items
}

// wild are those that nobody keeps, the nearest first.
func (h *herd) wild() (animals []*bot.Entity) {
	for _, e := range h.bot.Entities.Near(h.bot.Body.Position, seenFrom) {
		if animalKinds[e.Type] != nil && !isDying(e) && isWild(e) && len(h.itemsFrom(e)) > 0 {
			animals = append(animals, e)
		}
	}
	return animals
}

// mayHunt is the rule for the choice and for every blow. What it drops has to have room beside what lies there.
func (h *herd) mayHunt(animal *bot.Entity) bool {
	return isWild(animal) && slices.ContainsFunc(h.itemsFrom(animal), h.hasRoom)
}

// hasRoom for one more of the item, when the bot still has to pick up those lying. Of a new stack only the first one:
// until the bot has it, something else can take the slot.
func (h *herd) hasRoom(item string) bool {
	room, empty := map[string]int{}, 0
	for _, stack := range h.bot.Inventory.Slots[bot.MainSlot:bot.OffhandSlot] {
		if stack.IsEmpty() {
			empty++
		} else if stack.CustomName() == "" {
			room[stack.Name()] += max(0, stack.MaxStack()-stack.Count)
		}
	}
	for other, count := range h.lying { // a sum, so the order does not matter
		if missing := count - room[other]; other != item && missing > 0 {
			empty -= (missing + 63) / 64
		}
	}
	if empty > 0 {
		return h.lying[item] <= room[item]
	}
	return h.lying[item] < room[item]
}

// animalsNear are those that the bot could go for now, with meat.
func animalsNear(b *bot.Bot) []*bot.Entity {
	h := &herd{bot: b, item: meat}
	return slices.DeleteFunc(h.wild(), h.isUnreachable)
}

func (h *herd) isUnreachable(animal *bot.Entity) bool {
	return h.unreachable[animal.ID] == animal || dangersOf(h.bot).about(animal).outOfReachUntil > h.bot.Ticks
}

// next is the animal to hunt now, or nil.
func (h *herd) next() *bot.Entity {
	for _, animal := range h.wild() {
		if h.mayHunt(animal) && !h.isUnreachable(animal) {
			return animal
		}
	}
	return nil
}

func (h *herd) nearest(_ *bot.Job, lying map[string]int) (at geom.Vec, ok bool) {
	h.lying = lying
	if animal := h.next(); animal != nil {
		return animal.Position(), true
	}
	return at, false
}

func (h *herd) moved() { clear(h.unreachable) }

func (h *herd) whyNoMore() (routine.Reason, string) {
	wild := h.wild()
	name := strings.ReplaceAll(h.item, "_", " ")
	switch {
	case slices.ContainsFunc(wild, func(e *bot.Entity) bool { return h.mayHunt(e) }):
		return routine.NoPath, "cannot get to the other " + name
	case len(wild) > 0:
		return routine.Refused, "no room for the other " + name
	}
	return routine.NotFound, "no animals with " + name + " around"
}

// get kills the animal. What falls is not known: a cow can drop three pieces of beef or none of leather.
func (h *herd) get(j *bot.Job) (falls int, ok bool) {
	j.LookAfterItself()
	animal := h.next()
	if animal == nil {
		return 0, false
	}
	defer j.Doing("hunt the %s", animal.Name)()
	kind := animalKinds[animal.Type]
	if !h.isPenned(j, animal, kind, true) && h.hunt(j, animal, kind) {
		return 0, true
	}
	if !h.mayHunt(animal) || h.bot.Entities.Get(animal.ID) != animal { // it is not the fault of the way
		return 0, false
	}
	huntingLog.Msg("cannot get to the %s at %v", animal.Name, animal.Position().Cell())
	h.unreachable[animal.ID] = animal
	dangersOf(h.bot).of(animal).outOfReachUntil = h.bot.Ticks + unreachableTicks
	return 0, false
}

// isPenned is whether the animal cannot get far. From a distance the bot does not see all the ground around it, and then
// it may be free. Close to it only what the bot sees counts.
func (h *herd) isPenned(j *bot.Job, animal *bot.Entity, kind *mobKind, mayBeFree bool) bool {
	for range mostJumpTicks { // it can jump
		view := h.bot.Grid.Freeze()
		if start, ok := cellOfMob(view, animal, kind); ok {
			return routine.Compute(j.Routine, func(ctx context.Context) bool {
				reach := path.Flood(ctx, view, path.Query{Start: start, MaxCells: penCells, Price: asAnAnimal,
					Forbids: because(noAnimalOpens), For: "whether an animal can get away"})
				if reach.Len() >= penCells {
					return false
				}
				return !mayBeFree || !slices.ContainsFunc(reach.Cells(), func(c geom.Cell) bool { return path.LeadsToUnseen(view, c, -1, 1) })
			}).Result()
		}
		if mayBeFree && isOnUnseen(view, animal) {
			return false
		}
		j.Tick()
	}
	return true
}

func isOnUnseen(view *grid.View, e *bot.Entity) bool {
	at := e.Position().Cell()
	return view.At(at) == blocks.Unseen || view.At(at.Offset(0, -1, 0)) == blocks.Unseen
}

// hunt returns whether it is dead, or gone in another way.
func (h *herd) hunt(j *bot.Job, animal *bot.Entity, kind *mobKind) bool {
	b, ends := h.bot, h.bot.Ticks+mostHuntTicks
	trip, isFree := &Trip{Return: path.ByAnyWay}, false
	mayHold := func(item protocol.Stack) bool {
		return item.IsEmpty() || !strings.HasSuffix(item.Name(), "_sword") || !isAnybodyBeside(b, animal, kind)
	}
	mayHit := func() bool { return h.mayHunt(animal) && mayHold(b.Inventory.Held()) }
	for b.Entities.Get(animal.ID) == animal && !isDying(animal) {
		if b.Ticks > ends || !h.mayHunt(animal) {
			return false
		}
		if !isFree && b.Body.Position.Distance(animal.Position()) < closeToIt {
			if h.isPenned(j, animal, kind, false) {
				return false
			}
			isFree = true
			continue
		}
		if !sees(&b.Grid.View, b.Body.Eyes(), animal.Position(), kind) || !strike(j, animal, kind, mayHold, mayHit) {
			if !h.goNearer(j, trip, animal, kind) {
				return false
			}
		}
	}
	return true
}

// goNearer goes half of the way, because the animal does not stay there. Not down to where there is no way back from.
// When it does not see a way, it goes to where it sees more.
func (h *herd) goNearer(j *bot.Job, trip *Trip, animal *bot.Entity, kind *mobKind) bool {
	b := h.bot
	here := standsOn(b)
	goal, ok := cellOfMob(&b.Grid.View, animal, kind)
	if !ok && isOnUnseen(&b.Grid.View, animal) {
		goal, ok = animal.Position().Cell(), true
	}
	if !here.found || !ok || here.cell == goal {
		if here.found && ok { // right at it, but something is between them
			b.GoTowards(animal.Position().X, animal.Position().Z, false)
		}
		j.Tick()
		return true
	}
	view := b.Grid.Freeze()
	query := path.Query{Start: here.cell, Goals: []geom.Cell{goal}, MaxCells: huntCells, For: "to the " + animal.Name}
	query.Price, query.Forbids = priceOfDangers(b, view)
	way := routine.Compute(j.Routine, func(ctx context.Context) []geom.Cell {
		way := path.Find(ctx, view, query).Way
		if len(way) == 0 {
			return nil
		}
		way = way[:min(len(way), max(4, len(way)/2))]
		if _, outcome := path.WayBack(ctx, view, way, nil); outcome != path.Found {
			return nil
		}
		return way
	}).Result()
	if way == nil {
		trip.Goals = []geom.Cell{goal}
		if way = trip.wayToLook(j, here.cell); way == nil {
			return false
		}
		huntingLog.Msg("I do not see a way to the %s, I look from %v", animal.Name, way[len(way)-1])
		defer b.LookAround(j)
	}
	_, isHurt := animal.Data["health"].(float64) // then it runs
	runAlong(j, way, isHurt, func() bool { return b.Entities.Get(animal.ID) != animal || isInReach(b, animal, kind) })
	if !isInReach(b, animal, kind) {
		j.Tick()
	}
	return true
}

// pickUp what has fallen, but not from where the bot could not come back.
func (h *herd) pickUp(j *bot.Job, drop *bot.Entity) {
	pickUp(j, drop, func(cells []geom.Cell) []geom.Cell {
		here := standsOn(h.bot)
		if !here.found || len(cells) == 0 {
			return nil
		}
		way := Search(j, path.Query{Start: here.cell, Goals: cells, Return: path.ByAnyWay}).Way
		return way[max(0, len(way)-1):]
	})
}

// isAnybodyBeside is whether a blow with a sword could hit somebody else too. Anybody counts: an animal without a name
// can be behind a fence.
func isAnybodyBeside(b *bot.Bot, animal *bot.Entity, kind *mobKind) bool {
	at := animal.Position()
	return slices.ContainsFunc(b.Entities.All(), func(other *bot.Entity) bool {
		if other == animal || !isAlive[other.Type] {
			return false
		}
		size := animalKinds[other.Type]
		if size == nil {
			size = &largestKind
		}
		way := other.Position().Sub(at)
		near := (kind.width+size.width)/2 + sweepAside
		return max(math.Abs(way.X), math.Abs(way.Z)) < near && -size.height-sweepUp < way.Y && way.Y < kind.height+sweepUp &&
			other.Position().Distance(b.Body.Position) < sweepReach
	})
}
