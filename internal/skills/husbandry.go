package skills

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// Keeping animals, and what else a player does to them with an item: shear, milk, feed, breed, tame, lead, name, dye,
// heal. All of it is a use on an entity, see onentity.go. What each kind eats and what it gives stands in package know,
// from the data of the game. When to do it is not here.

var animalsLog = logbook.Log("ANIMALS")

const (
	isTamed       = 7         // entity event
	loveTicks     = 600       // as long as it has hearts
	loveRestTicks = 6000      // after a young one
	mateDistance  = 8         // blocks; farther away they do not find each other
	matingTicks   = loveTicks // for them to come together, and for the young one. A fox sits down on its way
	mostMeals     = 20        // until an animal that is hurt is well and gets its hearts
	mostTreats    = 60        // to tame one. The smallest chance is that of a parrot, 1 of 10
	mostAnimals   = 8         // that the bot goes to for one thing
	tameBit       = 4         // of the flags of cats, wolves and parrots
	sitsBit       = 1         // the same
	tameHorseBit  = 2
	wellGolem     = 100 // health
	barterTicks   = 160 // a piglin looks at its gold for 120
	twoParents    = 2
	cellsToMeet   = 500 // of a search for the way from one to the other
	mostToMeet    = 2 * mateDistance
)

// ---- what one knows of an animal

// Stage of an animal, as far as the bot can know it.
type Stage struct {
	IsYoung  bool
	Wool     string // that it has now, such as "white_wool"
	IsInLove bool   // it has hearts
	// CanBreed is whether it takes food to have young ones. The server does not say when one has had a young one not
	// long ago: the bot only knows it when it was there.
	CanBreed bool
}

func StageOf(b *bot.Bot, e *bot.Entity) Stage {
	wool, _ := woolOf(e)
	known := animalsOf(b).about(e)
	out := Stage{IsYoung: e.Data["baby"] == true, Wool: wool, IsInLove: known.lovesUntil > b.Ticks}
	diet, isFed := diets()[e.Name]
	out.CanBreed = isFed && !out.IsYoung && !out.IsInLove && known.restsUntil <= b.Ticks && (!diet.hasToBeTame || isTame(e))
	return out
}

// animal is what the bot remembers of one: ticks until which something is so.
type animal struct{ lovesUntil, restsUntil int }

type animals struct{ known map[int]animal }

func animalsOf(b *bot.Bot) *animals { return bot.State[animals](b) }

func (a *animals) about(e *bot.Entity) animal { return a.known[e.ID] }

// watchAnimals remembers who has hearts and who has had a young one. One with hearts gets them a second time only then,
// and its mate beside it gets none. [Animal.finalizeSpawnChildFromBreeding]
func watchAnimals(b *bot.Bot) {
	a := animalsOf(b)
	bot.On(b, func(bot.NewSurroundings) { a.known = nil })
	bot.On(b, func(e protocol.EntityEvent) {
		one := b.Entities.Get(e.Entity)
		if e.Kind != hearts || one == nil {
			return
		}
		if a.known == nil {
			a.known = map[int]animal{}
		}
		maps.DeleteFunc(a.known, func(_ int, k animal) bool { return max(k.lovesUntil, k.restsUntil) <= b.Ticks })
		if a.about(one).lovesUntil <= b.Ticks {
			a.known[one.ID] = animal{lovesUntil: b.Ticks + loveTicks}
			return
		}
		a.known[one.ID] = animal{restsUntil: b.Ticks + loveRestTicks}
		for _, mate := range b.Entities.Near(one.Position(), entitiesNear) { // the nearest first
			if mate != one && canMate(one, mate) && a.about(mate).lovesUntil > b.Ticks {
				a.known[mate.ID] = animal{restsUntil: b.Ticks + loveRestTicks}
				return
			}
		}
	})
	bot.On(b, func(e protocol.DamageEvent) { // a blow ends it [Animal.actuallyHurt]
		if known, ok := a.known[e.Entity]; ok && known.lovesUntil > 0 {
			delete(a.known, e.Entity)
		}
	})
}

func canMate(a, b *bot.Entity) bool { return a.Name == b.Name }

func isTame(e *bot.Entity) bool {
	flags, _ := e.Data["flags"].(int)
	horse, _ := e.Data["id_flags"].(int)
	return e.Data["owneruuid"] != nil || flags&tameBit != 0 && slices.Contains(gamedata.EntityFields[e.Type], "owneruuid") || horse&tameHorseBit != 0
}

// isMine is whether it is an animal that belongs to the bot. Of a horse nobody says whose it is.
func isMine(b *bot.Bot, e *bot.Entity) bool {
	owner, isSaid := e.Data["owneruuid"].(wire.UUID)
	return isSaid && owner == b.UUID()
}

// isMob is whether the entity is what package know calls so, such as "mob:sheep{color=red}".
func isMob(e *bot.Entity, thing string) bool {
	name, isA := strings.CutPrefix(thing, "mob:")
	name, more, _ := strings.Cut(strings.TrimSuffix(name, "}"), "{")
	property, value, _ := strings.Cut(more, "=")
	if !isA || name != e.Name {
		return false
	}
	switch property {
	case "":
		return true
	case "color":
		wool, _ := e.Data["wool"].(int)
		return woolColours[wool&colourOfWool] == value
	case "variant": // of a mooshroom
		kind, _ := e.Data["type"].(int)
		return value == "brown" == (kind == 1)
	case "tame":
		return isTame(e)
	case "baby":
		return e.Data["baby"] == true
	}
	return false
}

// diet of a kind of animals.
type diet struct {
	food        []string
	hasToBeTame bool // for young ones
}

// diets by the name of the kind, for those of which two can have young ones.
var diets = sync.OnceValue(func() map[string]diet {
	all := map[string]diet{}
	for _, w := range waysWith("breed") {
		mob, isA := strings.CutPrefix(w.Gives[0].Thing.String(), "mob:")
		if w.Itself != twoParents || !isA || len(w.Needs) != 1 {
			continue // some need more than food and each other
		}
		name, more, _ := strings.Cut(mob, "{")
		all[name] = diet{namesOf(w.Needs[0].Of), more == "tame}"}
	}
	return all
})

// treats are what tames a kind of animals, by its name.
var treats = sync.OnceValue(func() map[string][]string {
	all := map[string][]string{}
	for _, w := range waysWith("tame") {
		if len(w.Needs) == 2 && strings.HasPrefix(w.Needs[1].Of[0].String(), "item:") { // the others one has to ride
			all[nameOf(w.Needs[0].Of[0])] = namesOf(w.Needs[1].Of)
		}
	}
	return all
})

// notOnLand are those that live where the bot does not get to them with its food: in the water, and in the Nether,
// where a hoglin also goes for the bot. A grown sulfur cube takes no food at all. [SulfurCube.mobInteract]
var notOnLand = []string{"axolotl", "nautilus", "strider", "hoglin", "sulfur_cube"}

// isBred is whether the bot can have young ones of two of them.
func isBred(kind string) bool {
	_, ok := diets()[kind]
	return ok && !slices.Contains(notOnLand, kind)
}

func isTamedOnLand(kind string) bool {
	return treats()[kind] != nil && !slices.Contains(notOnLand, kind)
}

// usedMobs are all those on which the bot uses something, by the names of their kinds.
var usedMobs = sync.OnceValue(func() map[string]bool {
	all := map[string]bool{}
	for _, action := range []string{"shear", "use on mob"} {
		for _, w := range waysWith(action) {
			if !canTakeFromMob(w) {
				continue
			}
			for _, n := range w.Needs {
				for _, t := range n.Of {
					if strings.HasPrefix(t.String(), "mob:") {
						all[mobOf(t)] = true
					}
				}
			}
		}
	}
	for kind := range diets() {
		all[kind] = all[kind] || isBred(kind)
	}
	for kind := range treats() {
		all[kind] = all[kind] || isTamedOnLand(kind)
	}
	return all
})

// waysWith are all ways of package know with that action, each one once.
func waysWith(action string) (ways []*know.Way) {
	known := map[*know.Way]bool{}
	for _, name := range know.Things() {
		for _, w := range know.To(named(name)) {
			if w.Action.String() == action && !known[w] {
				known[w] = true
				ways = append(ways, w)
			}
		}
	}
	return ways
}

func namesOf(things []know.Thing) (names []string) {
	for _, t := range things {
		names = append(names, nameOf(t))
	}
	return names
}

// theMost is that one of them of which the bot has the most.
func (t inHand) theMost() inHand {
	t.isBetter = func(a, b protocol.Stack) bool { return a.Count > b.Count }
	return t
}

// seenMobs are those for which it is true, the nearest first.
func seenMobs(b *bot.Bot, isRight func(*bot.Entity) bool) (found []*bot.Entity) {
	away := func(e *bot.Entity) float64 { at, _ := e.LastSeen(); return at.Distance(b.Body.Position) }
	for _, e := range b.Entities.All() {
		if away(e) <= farthestTarget && !isDying(e) && isRight(e) {
			found = append(found, e)
		}
	}
	slices.SortStableFunc(found, func(a, b *bot.Entity) int { return cmp.Compare(away(a), away(b)) })
	return found
}

// ---- feed and breed

// feed it once. A grown one gets hearts from that, or is healed, and a young one grows up sooner.
func feed(j *bot.Job, e *bot.Entity) *EntityOutcome {
	diet, ok := diets()[e.Name]
	if !ok {
		routine.Fail(routine.Refused, "I do not know what a %s eats", e.Name)
	}
	return onEntity{item: itemNamed(diet.food...).theMost(), entity: e,
		worked: func(o *EntityOutcome) bool { return o.isUsed() || o.heard(hearts) }}.do(j)
}

// feedToBreed until it has hearts. One that is hurt is healed by its food first.
func feedToBreed(j *bot.Job, e *bot.Entity) {
	for range mostMeals {
		if StageOf(j.Bot, e).IsInLove {
			return
		}
		if feed(j, e).heard(hearts) {
			return
		}
	}
	routine.Fail(routine.Refused, "the %s eats, but does not get hearts", e.Name)
}

// waitForYoung of the two, that have hearts.
func waitForYoung(j *bot.Job, one, other *bot.Entity) {
	b := j.Bot
	hasBred := func(e *bot.Entity) bool { return animalsOf(b).about(e).restsUntil > b.Ticks }
	j.Until(func() bool { return hasBred(one) || hasBred(other) }, matingTicks, routine.Refused, "the two %s have no young one", one.Name)
}

// canMeet is whether one of them can get to the other, without a detour that an animal does not find. Of those
// that are not on the ground, such as bees, nobody knows.
func canMeet(j *bot.Job, one, other *bot.Entity) bool {
	view := j.Bot.Grid.Freeze()
	from, isOn := cellUnder(view, one)
	to, isOnToo := cellUnder(view, other)
	return !isOn || !isOnToo || routine.Compute(j.Routine, func(ctx context.Context) bool {
		way := path.Find(ctx, view, path.Query{Start: from, Goals: []geom.Cell{to}, MaxCells: cellsToMeet, Price: asAnAnimal,
			Forbids: because(noAnimalOpens), For: "for two " + one.Name + " to meet"}).Way
		return 0 < len(way) && len(way) <= mostToMeet
	}).Result()
}

func cellUnder(view *grid.View, e *bot.Entity) (geom.Cell, bool) {
	body := bodyOf(e)
	return view.StandingOn(geom.BodyBox(e.Position(), body.height, body.width/2))
}

// BreedNear me so many young ones, of animals of that kind that the bot sees.
func BreedNear(kind string, count int) bot.Order {
	return bot.Order{Skill: "breed near", Args: map[string]any{"kind": kind, "count": count}, Title: fmt.Sprintf("breed %d of %s", count, kind),
		Run: func(j *bot.Job) {
			for range count {
				breedNear(j, kind)
			}
		}}
}

func breedNear(j *bot.Job, kind string) {
	diet, ok := diets()[kind]
	if !ok {
		routine.Fail(routine.Refused, "I do not know what a %s eats", kind)
	}
	food := itemNamed(diet.food...)
	food.orMissing(j.Bot.Inventory)
	refused := map[*bot.Entity]bool{} // those that rest, which nobody says, and those that had no young one
	var last *routine.Failed
	for range mostAnimals {
		one, other := pairOf(j, kind, refused)
		if one == nil {
			break
		}
		hungry, has := 0, 0
		for _, e := range []*bot.Entity{one, other} {
			if !StageOf(j.Bot, e).IsInLove {
				hungry++
			}
		}
		for _, name := range diet.food {
			has += j.Bot.Inventory.Counts()[name]
		}
		if has < hungry {
			routine.Fail(routine.Missing, "don't have enough %s for two", food.name)
		}
		tried := []*bot.Entity{one}
		last = routine.Try(func() {
			defer j.Doing("breed two of %s", kind)()
			feedToBreed(j, one)
			tried = []*bot.Entity{other}
			feedToBreed(j, other)
			tried = []*bot.Entity{one, other}
			waitForYoung(j, one, other)
		})
		if last == nil {
			return
		}
		if last.Reason == routine.Missing || last.Reason == routine.Danger {
			panic(last)
		}
		animalsLog.Msg("%s", last.Detail)
		for _, e := range tried {
			refused[e] = true
		}
	}
	if last != nil {
		panic(last)
	}
	routine.Fail(routine.NotFound, "I see no two %s near each other that could have a young one", kind)
}

// pairOf the kind that can have a young one: the nearest to the bot, and the nearest to that one that it can get to. Not
// one that sits: it stays where it is. Nil when there is none.
func pairOf(j *bot.Job, kind string, without map[*bot.Entity]bool) (one, other *bot.Entity) {
	can := seenMobs(j.Bot, func(e *bot.Entity) bool {
		stage := StageOf(j.Bot, e)
		flags, _ := e.Data["flags"].(int)
		return e.Name == kind && !without[e] && (stage.CanBreed || stage.IsInLove) && !(isTame(e) && flags&sitsBit != 0)
	})
	for i, one := range can {
		away := func(e *bot.Entity) float64 { return e.Position().Distance(one.Position()) }
		mates := slices.DeleteFunc(slices.Clone(can[i+1:]), func(e *bot.Entity) bool { return away(e) > mateDistance })
		slices.SortStableFunc(mates, func(a, b *bot.Entity) int { return cmp.Compare(away(a), away(b)) })
		for _, other := range mates {
			if canMeet(j, one, other) {
				return one, other
			}
		}
	}
	return nil, nil
}

// ---- tame

// tame it with what it likes, as often as it takes.
func tame(j *bot.Job, e *bot.Entity) {
	defer j.Doing("tame the %s", e.Name)()
	food, ok := treats()[e.Name]
	if !ok {
		routine.Fail(routine.Refused, "I do not know how to tame a %s", e.Name)
	}
	for range mostTreats {
		if isTame(e) {
			if e.Data["owneruuid"] != nil && !isMine(j.Bot, e) {
				routine.Fail(routine.Refused, "the %s belongs to somebody else", e.Name)
			}
			return
		}
		onEntity{item: itemNamed(food...).theMost(), entity: e, is: func(e *bot.Entity) bool { return !isTame(e) }, // else it sits down
			worked: func(o *EntityOutcome) bool { return o.isUsed() || isTame(e) }}.do(j) // mostly it is in vain
	}
	routine.Fail(routine.Refused, "the %s does not get tame", e.Name)
}

// TameNear is to tame one of a kind that the bot sees.
func TameNear(kind string) bot.Order {
	return bot.Order{Skill: "tame near", Args: map[string]any{"kind": kind}, Title: "tame a " + kind, Run: func(j *bot.Job) {
		wild := seenMobs(j.Bot, func(e *bot.Entity) bool { return e.Name == kind && !isTame(e) })
		if len(wild) == 0 {
			routine.Fail(routine.NotFound, "I see no %s that is not tame", kind)
		}
		tame(j, wild[0])
	}}
}

// ---- on a lead, a name, a colour, health

// lead puts it on a lead, which the bot holds then. The animal comes along.
func lead(j *bot.Job, e *bot.Entity) {
	if e.IsOnLead {
		routine.Fail(routine.Refused, "the %s is on a lead already", e.Name)
	}
	onEntity{item: itemNamed("lead"), entity: e, is: func(e *bot.Entity) bool { return !e.IsOnLead },
		worked: func(o *EntityOutcome) bool { return o.Is.Holder == j.Bot.ID }}.do(j)
}

// letGo of it, and take the lead back. From a fence the bot takes it into its hand first.
func letGo(j *bot.Job, e *bot.Entity) {
	b := j.Bot
	if !e.IsOnLead {
		routine.Fail(routine.NotFound, "the %s is on no lead", e.Name)
	}
	if e.Holder != b.ID {
		untie(j, e)
	}
	onEntity{item: noItem, entity: e, lead: true, is: func(e *bot.Entity) bool { return e.Holder == b.ID },
		worked: func(*EntityOutcome) bool { return !e.IsOnLead }}.do(j).pickUpWhatCame(j)
}

// untie it from a fence, by a click on the knot: one on the animal does nothing for its lead. All that are tied there
// come into the hand, and if the bot leads one already, that is tied there too. Both are not for somebody who wants only
// this one. [LeashFenceKnotEntity.interact]
func untie(j *bot.Job, e *bot.Entity) {
	b, knot := j.Bot, j.Bot.Entities.Get(e.Holder)
	if knot == nil || knot.Name != "leash_knot" {
		routine.Fail(routine.Refused, "somebody else has the %s on a lead", e.Name)
	}
	for _, other := range b.Entities.All() {
		if other != e && other.IsOnLead && (other.Holder == knot.ID || other.Holder == b.ID) {
			routine.Fail(routine.Refused, "I cannot untie the %s alone, there is a %s too", e.Name, other.Name)
		}
	}
	onEntity{item: noItem, entity: knot, lead: true, worked: func(*EntityOutcome) bool { return e.Holder == b.ID }}.do(j)
}

// name it with a tag that has this name, whatever its letters are like, or with any when that is empty.
func name(j *bot.Job, e *bot.Entity, called string) {
	what := "name_tag"
	if called != "" {
		what += " with " + called
	}
	tag := inHand{name: what, isRight: func(s protocol.Stack) bool {
		return s.Name() == "name_tag" && s.CustomName() != "" && (called == "" || strings.EqualFold(s.CustomName(), called))
	}}
	onEntity{item: tag, entity: e, worked: func(o *EntityOutcome) bool {
		return o.isUsed() || o.Is.Data["custom_name"] != o.Was.Data["custom_name"]
	}}.do(j)
}

// dye a sheep. It gives wool of that colour from then on.
func dye(j *bot.Job, e *bot.Entity, colour string) {
	wanted := "mob:sheep{color=" + colour + "}"
	onEntity{item: itemNamed(colour + "_dye"), entity: e, is: func(e *bot.Entity) bool { return canDye(e, wanted) },
		worked: func(o *EntityOutcome) bool { return o.isUsed() && isMob(e, wanted) }}.do(j)
}

// canDye: a sheared one takes none. [DyeItem.interactLivingEntity]
func canDye(e *bot.Entity, wanted string) bool {
	wool, _ := e.Data["wool"].(int)
	return e.Name == "sheep" && !isMob(e, wanted) && wool&shearedWool == 0
}

// healGolem with iron, until it is well or there is no more iron.
func healGolem(j *bot.Job, e *bot.Entity) {
	isHurt := func(e *bot.Entity) bool {
		health, ok := e.Data["health"].(float64)
		return e.Name == "iron_golem" && ok && health < wellGolem
	}
	if !isHurt(e) {
		routine.Fail(routine.NotFound, "the %s is no golem that is hurt", e.Name)
	}
	iron := itemNamed("iron_ingot")
	for first := true; isHurt(e) && (first || iron.has(j.Bot.Inventory)); first = false {
		onEntity{item: iron, entity: e, is: isHurt}.do(j)
	}
}

// cure a zombie villager that is weak. That it is weak nobody says: without it the apple is not used. It is a villager
// some minutes later.
func cure(j *bot.Job, e *bot.Entity) {
	onEntity{item: itemNamed("golden_apple"), entity: e, is: func(e *bot.Entity) bool { return e.Data["converting"] != true },
		worked: says("converting", true)}.do(j)
}

// barter gives a piglin one ingot and takes what it throws to the bot for it.
func barter(j *bot.Job, e *bot.Entity) {
	b := j.Bot
	isFree := func(e *bot.Entity) bool { return e.Equipment["offhand"].IsEmpty() && e.Data["baby"] != true }
	onEntity{item: itemNamed("gold_ingot"), entity: e, is: isFree, worked: func(o *EntityOutcome) bool {
		stack := o.Is.Equipment["offhand"]
		return o.isUsed() && stack.Name() == "gold_ingot"
	}}.do(j)
	known := map[int]bool{}
	for _, other := range b.Entities.All() {
		known[other.ID] = true
	}
	j.Until(func() bool { orGone(b, e); return isFree(e) }, barterTicks, routine.Refused, "the piglin gives nothing for the gold")
	out := &EntityOutcome{}
	for _, other := range b.Entities.Near(e.Position(), 2*entitiesNear) {
		if !known[other.ID] {
			out.Came = append(out.Came, other)
		}
	}
	out.pickUpWhatCame(j)
}

// BarterFor an item, as long as there is gold: nobody knows what a piglin gives for the next ingot.
func BarterFor(item string, count int) bot.Order {
	return bot.Order{Skill: "barter for", Args: map[string]any{"item_name": item, "count": count}, Title: fmt.Sprintf("barter for %d of %s", count, item),
		Run: func(j *bot.Job) {
			has := func() (count int) {
				v := j.Bot.Inventory
				for _, slot := range v.Occupied() {
					if isItem(j.Bot, v.Slots[slot], item) {
						count += v.Slots[slot].Count
					}
				}
				return count
			}
			for had := has(); has()-had < count; {
				piglins := seenMobs(j.Bot, func(e *bot.Entity) bool { return e.Name == "piglin" && e.Data["baby"] != true })
				if len(piglins) == 0 {
					routine.Fail(routine.NotFound, "I see no piglin")
				}
				barter(j, piglins[0])
			}
		}}
}

// ---- what a mob gives for the use of an item on it

// fromMob is a way of package know that is one use of one item on one mob.
type fromMob struct {
	item  string
	mobs  []string // such as "mob:sheep{color=red}"
	gives string   // what one of them gives, or what it becomes
	takes bool     // the mob too, such as a fish
}

// takingFrom reads such a way.
func takingFrom(w *know.Way) (f fromMob, ok bool) {
	if action := w.Action.String(); action != "shear" && action != "use on mob" || len(w.Needs) != 2 {
		return f, false
	}
	for _, n := range w.Needs {
		kind, _, _ := strings.Cut(n.Of[0].String(), ":")
		switch {
		case kind == "item" && len(n.Of) == 1 && n.Count == 1:
			f.item = nameOf(n.Of[0])
		case kind == "mob":
			f.takes = !n.Stays
			for _, t := range n.Of {
				f.mobs = append(f.mobs, t.String())
			}
		}
	}
	f.gives = w.Gives[0].Thing.String()
	isGiven := strings.HasPrefix(f.gives, "item:") || strings.HasPrefix(f.gives, "mob:sheep{")
	return f, f.item != "" && len(f.mobs) > 0 && isGiven && !slices.Contains(f.mobs, "mob:ender_dragon") // that one is a cloud, and no mob
}

// isRight is whether the mob would give it now. The young give nothing, but go into a bucket.
func (f fromMob) isRight(e *bot.Entity) bool {
	if !slices.ContainsFunc(f.mobs, func(mob string) bool { return isMob(e, mob) }) {
		return false
	}
	switch {
	case strings.HasPrefix(f.gives, "mob:"):
		return canDye(e, f.gives)
	case f.takes:
		return true
	case e.Data["baby"] == true:
		return false
	case f.item != "shears":
		return true
	case e.Name == "sheep":
		_, ok := woolOf(e)
		return ok
	}
	pumpkin, isSaid := e.Data["pumpkin"].(int)
	return e.Data["sheared"] != true && (!isSaid || pumpkin != 0)
}

func (f fromMob) hand() inHand {
	if f.isLasting() {
		return itemNamed(f.item).lastsLongest()
	}
	return itemNamed(f.item)
}

// isLasting is whether the item only wears. What the mob gives for it falls on the ground.
func (f fromMob) isLasting() bool { return f.item == "shears" || f.item == "brush" }

// spoils is whether the mob is not what it was after that: it is in the bucket, has another colour, or is shorn for good.
// Only wool grows again.
func (f fromMob) spoils(e *bot.Entity) bool {
	return f.takes || strings.HasPrefix(f.gives, "mob:") || f.item == "shears" && e.Name != "sheep"
}

// use it on this one, and pick up what falls. Something that falls beside it is no sign that it has worked, when the
// shears are as they were: somebody else can have been faster. Only good ones do not wear each time.
func (f fromMob) use(j *bot.Job, e *bot.Entity) {
	b, hand, item, wear := j.Bot, f.hand(), strings.TrimPrefix(f.gives, "item:"), 1
	if f.isLasting() {
		wear = 0
	}
	if item != "" && item != f.gives { // it comes into the hand or the bag
		hand.orNoRoom(b.Inventory, item, wear)
	}
	out := onEntity{item: hand, entity: e, is: f.isRight, worked: func(o *EntityOutcome) bool {
		if f.isLasting() {
			maySpare := o.Before.IsUnbreakable() || b.Enchantments(o.Before.Item)["unbreaking"] > 0
			return o.isUsed() || maySpare && slices.ContainsFunc(o.Came, func(e *bot.Entity) bool {
				stack, isItem := e.Item()
				return isItem && (item == "" || stack.Name() == item)
			})
		}
		return o.isUsed() && (o.Got[item] > 0 || isMob(e, f.gives))
	}}.do(j)
	out.pickUpWhatCame(j)
}

// fromMobs is an order to get so many of it from the mobs that the bot sees.
func fromMobs(f fromMob, count int) bot.Order {
	name := f.gives[strings.Index(f.gives, ":")+1:]
	return bot.Order{Skill: "get from mob", Args: map[string]any{"thing": f.gives, "count": count}, Title: fmt.Sprintf("get %d of %s with %s", count, name, f.item),
		Run: func(j *bot.Job) { f.get(j, count) }}
}

func (f fromMob) get(j *bot.Job, count int) {
	b, item := j.Bot, strings.TrimPrefix(f.gives, "item:")
	defer j.Doing("get %d of %s with %s", count, item, f.item)()
	f.hand().orMissing(b.Inventory)
	had, made, useless := b.Inventory.Counts()[item], 0, map[*bot.Entity]bool{}
	var last *routine.Failed
	for len(useless) < mostAnimals {
		has := b.Inventory.Counts()[item]
		if max(has-had, made) >= count {
			return
		}
		near := seenMobs(b, func(e *bot.Entity) bool { return !useless[e] && f.isRight(e) && !(f.spoils(e) && isKept(e)) })
		if len(near) == 0 {
			break
		}
		if last = routine.Try(func() { f.use(j, near[0]) }); last == nil {
			if item == f.gives { // a sheep of another colour
				made++
			} else if b.Inventory.Counts()[item] <= has { // it has fallen where the bot does not get to it, and so would the next one
				useless[near[0]] = true
			}
			continue
		}
		if last.Reason == routine.Missing || last.Reason == routine.Danger {
			panic(last)
		}
		animalsLog.Msg("%s", last.Detail)
		useless[near[0]] = true
	}
	if last != nil {
		panic(last)
	}
	routine.Fail(routine.NotFound, "I see nobody that gives me %s for %s", item, f.item)
}

// shear it, whatever falls.
func shear(j *bot.Job, e *bot.Entity) {
	f := fromMob{item: "shears", mobs: []string{"mob:" + e.Name}, gives: "item:"}
	f.use(j, e)
}

func milk(j *bot.Job, e *bot.Entity) {
	f := fromMob{item: "bucket", mobs: []string{"mob:" + e.Name}, gives: "item:milk_bucket"}
	f.use(j, e)
}

// careOf has what the bot can do to one animal, by the word for it. With is the name for it or the colour.
var careOf = map[string]func(j *bot.Job, e *bot.Entity, with string){
	"feed":   func(j *bot.Job, e *bot.Entity, _ string) { feed(j, e) },
	"shear":  func(j *bot.Job, e *bot.Entity, _ string) { shear(j, e) },
	"milk":   func(j *bot.Job, e *bot.Entity, _ string) { milk(j, e) },
	"tame":   func(j *bot.Job, e *bot.Entity, _ string) { tame(j, e) },
	"lead":   func(j *bot.Job, e *bot.Entity, _ string) { lead(j, e) },
	"let go": func(j *bot.Job, e *bot.Entity, _ string) { letGo(j, e) },
	"name":   name,
	"dye":    dye,
	"heal":   func(j *bot.Job, e *bot.Entity, _ string) { healGolem(j, e) },
	"cure":   func(j *bot.Job, e *bot.Entity, _ string) { cure(j, e) },
	"barter": func(j *bot.Job, e *bot.Entity, _ string) { barter(j, e) },
}

// CareFor the animal, what is one of careOf.
func CareFor(what string, e *bot.Entity, with string) bot.Order {
	return bot.Order{Skill: what, Args: map[string]any{"entity": e.ID, "with": with}, Title: what + " the " + e.Name,
		Run: func(j *bot.Job) { careOf[what](j, e, with) }}
}
