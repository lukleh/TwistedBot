package skills

import (
	"fmt"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Getting well again. A bot that lives alone does not go on with half of its health: the next monster would kill it.

var healingLog = logbook.Log("HEALING")

const (
	carefulHealth = 14   // with less it hides where monsters appear, when it has no good armor
	healedAt      = 16   // of 20; the rest comes on the way
	mostHealTicks = 2000 // a point takes 80 ticks when the bot is not hungry
)

// healAlone is a need, whatever the bot is doing. It heals where nothing gets to it: at home, or in a hut.
func healAlone(b *bot.Bot) func(*bot.Job) {
	if !isAlone(b) || !isMortal(b) || !b.Status.IsKnown || !isHurt(b) || !canHeal(b) ||
		housingOf(b).healRetryAt > b.Ticks {
		return nil
	}
	mine, hasHome := homeOf(b)
	hasHut := amountOf(b, hutStuff) >= blocksForHut || housingOf(b).isClosedIn(b)
	staysDown := hasHut && isDark(b) && isUnderGround(&b.Grid.View, feetOf(b)) // not through the dark to its home
	if hasHome && !staysDown && mine.Entrance.Vec().Distance(b.Body.Position) <= walkInTheDark {
		return func(j *bot.Job) { heal(j, func() { goHome(j, mine) }) }
	}
	if hasHut {
		return func(j *bot.Job) {
			wasClosedIn := housingOf(b).isClosedIn(b)
			heal(j, func() {
				if !wasClosedIn {
					takeShelter(j, hutDesign)
				}
			})
			if !wasClosedIn && !isHurt(b) && isUnderGround(&b.Grid.View, feetOf(b)) {
				leaveHut(j)
			}
		}
	}
	return nil
}

// leaveHut in which it has got well, also in the evening, when a hut stays closed otherwise: it went on with its trip in
// there, and gave up its mine as it saw no way out. Under the ground the night changes nothing.
func leaveHut(j *bot.Job) {
	defer housingOf(j.Bot).use()() // or the alarm would open it as well
	if failed := routine.Try(func() { openHut(j) }); failed != nil {
		healingLog.Msg("%s", failed.Detail)
	}
}

// isHurt is whether it has too little health to go on. In the dark that is earlier: a death began there with 10.5,
// just above the limit, and without armor.
func isHurt(b *bot.Bot) bool {
	health := b.Status.Health
	return health <= wellHealth || health < carefulHealth && !wearsIron(b) && isWhereMonstersAppear(b)
}

// isWhereMonstersAppear is under the ground or at night, away from a torch. Lava also gives light, but is no place to be.
func isWhereMonstersAppear(b *bot.Bot) bool {
	feet := feetOf(b)
	return (isDark(b) || isUnderGround(&b.Grid.View, feet)) && !hasBlockNear(b, feet, torchStuff.isRight)
}

// canHeal is whether it is not hungry, or has something to eat.
func canHeal(b *bot.Bot) bool { return b.Status.Food >= healsFrom || hunger(b) != nil }

// needsFoodToHeal is whether it is hurt and has nothing to get well with. Then only food counts: once it left its
// hut with 5 health for two logs, and did not come far.
func needsFoodToHeal(b *bot.Bot) bool {
	return isMortal(b) && b.Status.IsKnown && isHurt(b) && !canHeal(b)
}

func heal(j *bot.Job, hide func()) {
	defer j.Doing("get well")()
	b, h := j.Bot, housingOf(j.Bot)
	defer h.use()()
	healingLog.Msg("I hide until I am well, health %g, food %d", b.Status.Health, b.Status.Food)
	if failed := routine.Try(hide); failed != nil {
		healingLog.Msg("%s", failed.Detail)
		h.healRetryAt = b.Ticks + retryTicks
		return
	}
	passTime(j, mostHealTicks, fmt.Sprintf("health %d, as long as it is not hungry", healedAt), func() bool { return b.Status.Health >= healedAt || !canHeal(b) })
	if b.Status.Health < carefulHealth { // or it would begin again at once
		h.healRetryAt = b.Ticks + retryTicks
	}
	healingLog.Msg("I go on, health %g", b.Status.Health)
}
