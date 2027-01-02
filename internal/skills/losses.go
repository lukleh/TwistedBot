package skills

import (
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// What the bot has lost when it died. Things on the ground are gone after five minutes, but only the time counts in which
// somebody is near enough for the server to have the place loaded. So the bot goes at once, or not at all.

const (
	lostFor     = 6000 // ticks that things lie on the ground
	lossTries   = 2    // what has killed it can still be there
	mostOfLoss  = 5    // deaths that it knows
	thingsNear  = 10   // blocks; the server throws them up to 7 far on level ground
	ticksToLoss = 7    // for a block of the way, which is not straight
	leastDamage = 5    // of a stone sword
	nextMeal    = 1    // of food over hungry: then it does not choose what does harm
)

// loss is what lies at one place.
type loss struct {
	at     knownPlace
	loaded int // ticks that the bot has seen the place since then
	tries  int
	deaths int // since then, wherever that was
}

// diesAgainAt counts it for all that still lies somewhere, and returns how often it has died by now since it lost what
// is near there. A death on the way to its things counts for them too: it ran the same way three times with empty
// hands, and skeletons got it 100 blocks before the place.
func (p *places) diesAgainAt(b *bot.Bot, cell geom.Cell) (deaths int) {
	for _, l := range p.losses {
		l.deaths++
		if l.at.Dimension == b.Dimension.Name && l.at.Cell.Distance(cell) <= samePeril {
			deaths = max(deaths, l.deaths)
		}
	}
	return deaths
}

func (p *places) lose(b *bot.Bot, cell geom.Cell, deaths int) {
	p.losses = append(p.losses, &loss{at: knownPlace{b.Dimension.Name, cell}, deaths: deaths})
	p.losses = p.losses[max(0, len(p.losses)-mostOfLoss):]
}

// valuables are not for what the bot makes itself, but worth a way.
var valuables = []string{"diamond", "emerald", "gold_ingot", "raw_gold"}

// isWorthFetching is whether it has something that it wants to carry and that is not everywhere. For a string it ran
// back into a cave, and gave up its iron pickaxe for that.
func isWorthFetching(b *bot.Bot) bool {
	items := itemsCarried(b)
	return hasMeal(items) || slices.ContainsFunc(items, func(item protocol.Stack) bool {
		name := item.Name()
		isKept := slices.ContainsFunc(slices.Concat(kept, keptBest), func(group keptItems) bool { return slices.Contains(group.names, name) })
		return (isKept || slices.Contains(valuables, name)) && !isEarthOrStone(name) && !isBuildingMaterial(name) && !slices.Contains(smallThings, name)
	})
}

// hasMeal is whether there is food that does no harm.
func hasMeal(items []protocol.Stack) bool {
	wouldBeHungry := bot.Status{IsKnown: true, Health: fullHealth, Food: hungry + nextMeal}
	return chooseFood(&wouldBeHungry, items) != ""
}

// isReadyForPeril is whether it has a weapon and something to eat.
func isReadyForPeril(b *bot.Bot) bool {
	items := itemsCarried(b)
	return bestWeapon(items).damage >= leastDamage && hasMeal(items)
}

func (p *places) countLosses(b *bot.Bot, ticks int) {
	for _, l := range p.losses {
		if l.at.Dimension == b.Dimension.Name && b.Grid.IsLoaded(l.at.Cell.X, l.at.Cell.Z) {
			l.loaded += ticks
		}
	}
}

// lossToFetch is the last one that it can get to in time. It forgets the others, but not those that it only leaves out.
func (p *places) lossToFetch(b *bot.Bot) *loss {
	p.losses = slices.DeleteFunc(p.losses, func(l *loss) bool {
		if l.at.Dimension != b.Dimension.Name {
			return false
		}
		way := int(middle(l.at.Cell).Distance(b.Body.Position) * ticksToLoss)
		isLate := l.tries >= lossTries || l.loaded+way > lostFor
		if isLate {
			placesLog.Msg("I give up my things at %v", l.at.Cell)
		}
		return isLate
	})
	for _, l := range slices.Backward(p.losses) {
		if l.at.Dimension == b.Dimension.Name && !l.isLeftOut(b) {
			return l
		}
	}
	return nil
}

// fetchThings from where the bot has died, when it can be there in time. It goes at once, with empty hands. But when it
// has died again since then, it goes only with a weapon and food, and does other things until it has them.
// It also gets food first when it is hurt and cannot heal: a zombie on its stairs took it from 20 health to 4 that way.
func fetchThings(j *bot.Job) {
	b, known := j.Bot, placesOf(j.Bot)
	lost := known.lossToFetch(b)
	if lost == nil || lost.deaths > 0 && !isReadyForPeril(b) {
		return
	}
	if needsFoodToHeal(b) && middle(lost.at.Cell).Distance(b.Body.Position) > thingsNear {
		return
	}
	defer j.Doing("fetch my things")()
	lost.tries++
	goFarFor(j, lost.at.Cell, false)
	tried := map[int]bool{}
	for {
		var next *bot.Entity
		for _, entity := range b.Entities.Near(b.Body.Position, 2*thingsNear) { // the nearest to the bot first
			if _, isItem := entity.Item(); isItem && entity.Name == "item" && !tried[entity.ID] &&
				entity.Position().Distance(lost.at.Cell.Vec()) <= thingsNear {
				next = entity
				break
			}
		}
		if next == nil {
			break
		}
		tried[next.ID] = true
		if failed := routine.Try(func() { pickUp(j, next, nil) }); failed != nil {
			placesLog.Msg("%s", failed.Detail)
		}
	}
	known.losses = slices.DeleteFunc(known.losses, func(l *loss) bool { return l == lost })
	if len(tried) == 0 {
		routine.Fail(routine.NotFound, "my things are not there any more")
	}
	placesLog.Msg("I have been at %d of my things", len(tried))
}
