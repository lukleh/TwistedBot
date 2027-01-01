package skills

import (
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

// What the bot can do of all that there is to do in the game: internal/know says how something can be had, and this says
// for which of these ways the bot has code. What is not here nobody has written yet.

// ability is for one action of the game.
type ability struct {
	can func(*know.Way) bool
	// step does it. Nil when that is done together with a step that needs it: to look for a tree is a part of getting logs,
	// and the table is placed by who crafts at it.
	step func(way *know.Way, item string, count int) plan.Step
}

var abilities = map[string]ability{
	"none": {can: func(*know.Way) bool { return true }}, // one thing is the other one too
	"find": {can: canFind},
	"mine": {can: canMine},
	"place": {can: canPlace, step: func(w *know.Way, _ string, _ int) plan.Step {
		item := nameOf(w.Needs[0].Of[0])
		if givesAny(w, "block:"+plan.Table, "block:furnace") { // whoever needs it places it
			return plan.Step{}
		}
		return plan.Step{Key: "place " + item, Ticks: int(w.Ticks), Do: func(int) bot.Order { return PlaceNear(item) }}
	}},
	"use on block": {can: func(w *know.Way) bool { _, ok := makingBy(w); return ok }, step: func(w *know.Way, item string, count int) plan.Step {
		runs := 1.0
		for _, g := range w.Gives {
			if nameOf(g.Thing) == item {
				runs = math.Ceil(float64(count) / g.Mean)
			}
		}
		count = int(math.Ceil(runs * w.Gives[0].Mean))
		return plan.Step{Key: "make " + w.Gives[0].Thing.String(), Count: count, Ticks: int(runs * w.Ticks), Elsewhere: ticksToFind,
			Do: func(count int) bot.Order { return makeBy(w, count) }}
	}},
	"cook on fire": {can: func(*know.Way) bool { return true }, step: func(w *know.Way, item string, count int) plan.Step {
		return plan.Step{Key: "cook on fire " + item, Count: count, Ticks: cookingTicks, Elsewhere: ticksToFind,
			Do: func(count int) bot.Order { return CookOnFire(item, count) }}
	}},
	"dig":  {can: canDig, step: getsMore},
	"kill": {can: canKill, step: getsMore},
	"craft": {can: canCraft, step: func(w *know.Way, item string, count int) plan.Step {
		if needsAny(w, "block:"+plan.Table) {
			return plan.Step{Key: "craft at my table " + item, Count: count, Ticks: int(w.Ticks),
				Do: func(count int) bot.Order { return craftAtTable(item, count) }}
		}
		return plan.Step{Key: "craft " + item, Count: count, Ticks: int(w.Ticks),
			Do: func(count int) bot.Order { return Craft(item, count, nil) }}
	}},
	"shear":      {can: canTakeFromMob, step: takeFromMob},
	"use on mob": {can: canTakeFromMob, step: takeFromMob},
	"breed": {can: func(w *know.Way) bool { return w.Itself == twoParents && isBred(mobOf(w.Gives[0].Thing)) }, step: func(w *know.Way, _ string, count int) plan.Step {
		kind := mobOf(w.Gives[0].Thing)
		return plan.Step{Key: "breed " + kind, Count: count, Ticks: int(w.Ticks) * count, Elsewhere: ticksToFind,
			Do: func(count int) bot.Order { return BreedNear(kind, count) }}
	}},
	"tame": {can: func(w *know.Way) bool { return isTamedOnLand(mobOf(w.Gives[0].Thing)) }, step: func(w *know.Way, _ string, _ int) plan.Step {
		kind := mobOf(w.Gives[0].Thing)
		return plan.Step{Key: "tame " + kind, Ticks: int(w.Ticks), Elsewhere: ticksToFind, Do: func(int) bot.Order { return TameNear(kind) }}
	}},
	"barter": {can: func(*know.Way) bool { return true }, step: func(w *know.Way, item string, count int) plan.Step {
		return plan.Step{Key: "barter for " + item, Count: count, Ticks: int(w.Ticks), Elsewhere: ticksToFind,
			Do: func(count int) bot.Order { return BarterFor(item, count) }}
	}},
	"smelt": {can: canSmelt, step: func(_ *know.Way, item string, count int) plan.Step { // and it is fetched when it is ready
		return plan.Step{Key: "smelt at my furnace " + item, Count: count, Ticks: ticksAtFurnace,
			Do: func(count int) bot.Order { return smeltAtFurnace(item, count) }}
	}},
	"eat": {can: canEat, step: func(w *know.Way, _ string, _ int) plan.Step {
		food := nameOf(w.Needs[0].Of[0])
		return plan.Step{Key: "eat " + food, Ticks: int(w.Ticks), Do: func(int) bot.Order { return Eat(food) }}
	}},
}

// Can is whether the bot has code for this way, if all that the way needs is there. For know.Now.
func Can(w *know.Way) bool {
	a, ok := abilities[w.Action.String()]
	return ok && a.can(w)
}

// stepOf a plan as something that the bot does, not ok when it is done together with a step after it.
func stepOf(s *know.Step) (step plan.Step, ok bool) {
	a := abilities[s.Way.Action.String()]
	if a.step == nil || isHeat(s.Gives) {
		return step, false
	}
	wanted := s.Gives
	if !strings.HasPrefix(wanted.String(), "item:") { // the points that come with it, say
		wanted = s.Way.Gives[0].Thing
	}
	step = a.step(s.Way, nameOf(wanted), int(math.Ceil(s.Count)))
	return step, step.Do != nil
}

// Prepare reads what is known about the game. It takes a while, and nobody should wait for it in the middle of a fight.
func Prepare() { smelted() }

// smelted things and what each is made of, by the recipes of the furnace.
var smelted = sync.OnceValue(func() map[string][]string {
	all := map[string][]string{}
	for _, w := range know.For(named("block:furnace")) {
		if w.Action.String() == "smelt" {
			item := nameOf(w.Gives[0].Thing)
			for _, t := range w.Needs[0].Of {
				all[item] = append(all[item], nameOf(t))
			}
		}
	}
	return all
})

// pickaxesFor is what the pickaxe has to be made of, for the item to fall out of the rock.
func pickaxesFor(item string) []string {
	return slices.DeleteFunc(slices.Clone(anyMaterial), func(material string) bool {
		return !slices.ContainsFunc(know.To(named("item:"+item)), func(w *know.Way) bool {
			return canDig(w) && needsAny(w, "item:"+material+"_pickaxe")
		})
	})
}

func named(name string) know.Thing {
	t, ok := know.Named(name)
	if !ok {
		panic("there is no " + name)
	}
	return t
}

// nameOf a thing without its kind.
func nameOf(t know.Thing) string {
	_, name, _ := strings.Cut(t.String(), ":")
	return name
}

func isHeat(t know.Thing) bool { return t.String() == "other:heat" }

func isAny(names []string) func(know.Thing) bool {
	return func(t know.Thing) bool { return slices.Contains(names, t.String()) }
}

func givesAny(w *know.Way, names ...string) bool {
	return slices.ContainsFunc(w.Gives, func(g know.Gift) bool { return isAny(names)(g.Thing) })
}

func needsAny(w *know.Way, names ...string) bool {
	return slices.ContainsFunc(w.Needs, func(n know.Need) bool { return slices.ContainsFunc(n.Of, isAny(names)) })
}

// allGives is whether the items that the way is for are of that kind. Points and what fills come beside them.
func allGives(w *know.Way, is func(item string) bool) bool {
	return len(w.Gives) > 0 && !slices.ContainsFunc(w.Gives, func(g know.Gift) bool {
		item, isItem := strings.CutPrefix(g.Thing.String(), "item:")
		return isItem && !is(item)
	})
}

// canFind is for what it looks for when it gets something: trees, animals, what is in the ground, and what it uses something
// on. It does not go to other dimensions, nor into buildings.
func canFind(w *know.Way) bool {
	return findsOnly(w, func(block string) bool { return isDug(block) || usedBlocks()[block] })
}

// canMine is for what it digs stairs for. What it uses something on it does not look for under the ground.
func canMine(w *know.Way) bool { return findsOnly(w, isDug) }

func findsOnly(w *know.Way, isWanted func(block string) bool) bool {
	return needsAny(w, "place:overworld") && !needsAny(w, "other:dark") && !slices.ContainsFunc(w.Gives, func(g know.Gift) bool {
		kind, name, _ := strings.Cut(g.Thing.String(), ":")
		return !(kind == "block" && isWanted(name) || kind == "mob" && (isHunted(name) || usedMobs()[name]))
	})
}

// canPlace its table and its furnace, and what it uses something on, when that stands by itself on any ground.
func canPlace(w *know.Way) bool {
	if givesAny(w, "block:"+plan.Table, "block:furnace") {
		return true
	}
	kind, name, _ := strings.Cut(w.Gives[0].Thing.String(), ":")
	state := firstStates()[name]
	return kind == "block" && usedBlocks()[name] && len(w.Needs) == 1 && w.Needs[0].Count == 1 && len(state.Collision) > 0 &&
		state.Property("half") == "" && !slices.ContainsFunc(w.Needs[0].Of, func(t know.Thing) bool { return nameOf(t) != name })
}

func isDug(block string) bool {
	for _, m := range minedItems {
		if slices.Contains(m.from, block) {
			return true
		}
	}
	return isPlainLog(block)
}

func isHunted(mob string) bool {
	for _, mobs := range animalsWith {
		if slices.Contains(mobs, mob) {
			return true
		}
	}
	return false
}

// canTakeFromMob does not go to a monster for that.
func canTakeFromMob(w *know.Way) bool {
	f, ok := takingFrom(w)
	return ok && !slices.ContainsFunc(w.Needs, func(n know.Need) bool {
		id, isMob := gamedata.EntityIDs[mobOf(n.Of[0])]
		return isMob && strings.HasPrefix(n.Of[0].String(), "mob:") && mobKinds[id] != nil
	}) && len(f.mobs) > 0
}

func takeFromMob(w *know.Way, _ string, count int) plan.Step {
	f, _ := takingFrom(w)
	return plan.Step{Key: "get " + f.gives + " with " + f.item, Count: count, Ticks: int(w.Ticks) * count, Elsewhere: ticksToFind,
		Do: func(count int) bot.Order { return fromMobs(f, count) }}
}

// mobOf is the kind of a mob, without what it is like.
func mobOf(t know.Thing) string {
	kind, _, _ := strings.Cut(nameOf(t), "{")
	return kind
}

func canDig(w *know.Way) bool {
	return !needsTouch(w) && allGives(w, func(item string) bool {
		return isPlainLog(item) && needsAny(w, "block:"+item) || slices.ContainsFunc(minedItems[item].from, func(block string) bool {
			return needsAny(w, "block:"+block)
		})
	})
}

// needsTouch is whether it takes something enchanted: the bot does not look at that.
func needsTouch(w *know.Way) bool {
	return slices.ContainsFunc(w.Needs, func(n know.Need) bool {
		return !slices.ContainsFunc(n.Of, func(t know.Thing) bool { return !strings.Contains(t.String(), "{") })
	})
}

// canKill the animals that it hunts, for what it hunts them for. Other things fall too, and it leaves them.
func canKill(w *know.Way) bool {
	return slices.ContainsFunc(w.Gives, func(g know.Gift) bool { return isCaught(nameOf(g.Thing)) }) &&
		slices.ContainsFunc(w.Needs[0].Of, func(t know.Thing) bool {
			mob, _, _ := strings.Cut(nameOf(t), "{")
			return isHunted(mob)
		})
}

// canCraft what has a recipe that puts items on places. Those that keep what is in the item have other rules.
func canCraft(w *know.Way) bool {
	return !needsTouch(w) && strings.HasPrefix(w.Source, "recipe/") &&
		allGives(w, func(item string) bool { return len(plan.Recipes(item, needsAny(w, "block:"+plan.Table))) > 0 })
}

func canSmelt(w *know.Way) bool {
	if isHeat(w.Gives[0].Thing) {
		for _, f := range fuels() {
			if slices.Contains(f.names, nameOf(w.Needs[0].Of[0])) {
				return true
			}
		}
		return false
	}
	from := smelted()[nameOf(w.Gives[0].Thing)]
	return needsAny(w, "block:furnace") && slices.ContainsFunc(w.Needs[0].Of, func(t know.Thing) bool { return slices.Contains(from, nameOf(t)) })
}

func canEat(w *know.Way) bool {
	_, isEaten := protocol.Item{ID: gamedata.ItemIDs[nameOf(w.Needs[0].Of[0])]}.Consumable()
	return isEaten && !needsTouch(w)
}

func getsMore(_ *know.Way, item string, count int) plan.Step {
	ticks := ticksForAnimal
	if isPlainLog(item) || isMined(item) {
		ticks = ticksForLog
	}
	return gettingStep(item, item, count, ticks)
}
