package skills

import (
	"cmp"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
)

// Keeping monsters away from the commander: the bot kills them before they get to hit. A monster near the commander is
// an emergency. It goes before every order and whatever else the bot does; only its own life comes first, and it goes for
// nothing that it could not beat.

const (
	mostWayToFoe    = 32 // blocks from the bot
	fightsTogether  = 6  // blocks; those so near to the first one join the fight
	guardLookTicks  = 10 // between two looks around
	outOfReachTicks = 100
)

// monstersAtCommander are those that the commander has to fear and that the bot can beat, the nearest to them first.
func monstersAtCommander(b *bot.Bot) (found []foe) {
	commander := b.Commander.Entity()
	if commander == nil {
		return nil
	}
	d, view := dangersOf(b), &b.Grid.View
	all := []foe{}
	for _, e := range b.Entities.All() {
		kind := mobKinds[e.Type]
		if kind == nil || !isNearCommander(b, e) || !kind.canFight && !kind.explodes || isDying(e) ||
			d.about(e).outOfReachUntil > b.Ticks || kind.isNeutral && !isDark(b) { // a spider in the light
			continue
		}
		at := e.Position()
		distance := at.Distance(b.Body.Position)
		if distance > mostWayToFoe || !sees(view, commander.Eyes(), at, kind) && !sees(view, b.Body.Eyes(), at, kind) {
			continue
		}
		all = append(all, foe{e, kind, distance})
	}
	slices.SortStableFunc(all, func(a, c foe) int {
		return cmp.Compare(a.Position().Distance(commander.Position()), c.Position().Distance(commander.Position()))
	})
	for _, f := range all {
		var together []foe
		for _, other := range all {
			if other.Position().Distance(f.Position()) <= fightsTogether {
				together = append(together, other)
			}
		}
		if canWin(b, together) {
			found = append(found, f)
		}
	}
	return found
}

func guardCommander(b *bot.Bot) *bot.Order {
	if b.Ticks%guardLookTicks != 0 || !isMortal(b) || len(monstersAtCommander(b)) == 0 {
		return nil
	}
	return &bot.Order{Skill: "protect", Title: "protect " + b.Commander.Name, Run: protect}
}

func protect(j *bot.Job) {
	getUp(j.Bot)
	c := newCombat(j)
	for {
		foes := monstersAtCommander(j.Bot)
		if len(foes) == 0 {
			return
		}
		target := c.firstToHit(foes)
		if !c.fight(target, foes) {
			dangerLog.Msg("cannot get to %s at %v", target.Name, target.Position())
			c.d.of(target.Entity).outOfReachUntil = j.Bot.Ticks + outOfReachTicks
		}
	}
}

// Safety is the plugin with what goes before everything else: monsters near the bot or the commander, fire, lava, air.
func Safety(b *bot.Bot) {
	watchDangers(b)
	b.Alarm("hazards", urgencyOfHazards, findHazard)
	b.Alarm("mobs", urgencyOfMobs, defendMyself)
	b.Alarm("commander in danger", urgencyOfCommander, guardCommander)
}
