package skills

import (
	"cmp"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/routine"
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
	all := []foe{}
	for _, e := range b.Entities.All() {
		if f, isDanger, _ := judgeForCommander(b, commander, e); isDanger {
			all = append(all, f)
		}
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

// judgeForCommander whether they have to fear somebody whom the bot can get to, and why. The reason is empty for those who
// are never a danger.
func judgeForCommander(b *bot.Bot, commander, e *bot.Entity) (f foe, isDanger bool, why string) {
	kind, view := mobKinds[e.Type], &b.Grid.View
	if kind == nil || commander == nil {
		return f, false, ""
	}
	at := e.Position()
	f = foe{Entity: e, kind: kind, distance: at.Distance(b.Body.Position)}
	switch {
	case !isNearCommander(b, e):
		return f, false, "not near the commander"
	case !kind.canFight && !kind.explodes:
		return f, false, "the bot does not fight with it"
	case isDying(e):
		return f, false, "it dies"
	case dangersOf(b).about(e).outOfReachUntil > b.Ticks:
		return f, false, "the bot has found no way to it"
	case kind.isNeutral && !isDark(b): // a spider in the light
		return f, false, "it does nothing in the light"
	case f.distance > mostWayToFoe:
		return f, false, "too far from the bot"
	case !sees(view, commander.Eyes(), at, kind) && !sees(view, b.Body.Eyes(), at, kind):
		return f, false, "neither the commander nor the bot sees it"
	}
	return f, true, "it is near the commander"
}

func guardCommander(b *bot.Bot) *bot.Order {
	if b.Ticks%guardLookTicks != 0 || !isMortal(b) || len(monstersAtCommander(b)) == 0 {
		return nil
	}
	return &bot.Order{Skill: "protect", Title: "protect " + b.Commander.Name, Run: protect}
}

func protect(j *bot.Job) {
	getUp(j.Bot)
	c := newCombat(j, "protect the commander")
	defer c.lowerShield()
	blows := c.d.blows
	defer func() {
		if c.d.blows > blows {
			c.d.fought++
		}
	}()
	c.judge = func(e *bot.Entity) (foe, bool, string) { return judgeForCommander(j.Bot, j.Bot.Commander.Entity(), e) }
	for {
		foes := monstersAtCommander(j.Bot)
		c.judgeAll()
		if len(foes) == 0 {
			c.describeEnd("the commander has nobody to fear whom the bot could beat")
			return
		}
		c.noted.chance = chance{wins: true}
		target := c.firstToHit(foes)
		if !c.fight(target, foes) {
			if gate := shutGate(j.Bot); gate != nil && !isBarred(j.Bot, gate.cell) &&
				routine.Try(func() { setOpen(j, gate.cell, true) }) == nil {
				continue
			}
			dangerLog.Msg("cannot get to %s at %v", target.Name, target.Position())
			c.d.of(target.Entity).outOfReachUntil = j.Bot.Ticks + outOfReachTicks
		}
	}
}

// Safety is the plugin with what goes before everything else: monsters near the bot or the commander, fire, lava, air.
func Safety(b *bot.Bot) {
	watchDangers(b)
	b.Need("open the gate again", false, openGateAgain)
	b.Alarm("hazards", urgencyOfHazards, findHazard)
	b.Alarm("mobs", urgencyOfMobs, defendMyself)
	b.Alarm("commander in danger", urgencyOfCommander, guardCommander)
}
