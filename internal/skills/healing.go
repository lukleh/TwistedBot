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
	healedAt      = 16   // of 20; the rest comes on the way
	mostHealTicks = 2000 // a point takes 80 ticks when the bot is not hungry
)

// healAlone is a need, whatever the bot is doing. It heals where nothing gets to it: at home, or in a hut.
func healAlone(b *bot.Bot) func(*bot.Job) {
	if !isAlone(b) || !isMortal(b) || !b.Status.IsKnown || b.Status.Health > wellHealth || !canHeal(b) ||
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
			heal(j, func() {
				if !housingOf(b).isClosedIn(b) {
					takeShelter(j, hutDesign)
				}
			})
		}
	}
	return nil
}

// canHeal is whether it is not hungry, or has something to eat.
func canHeal(b *bot.Bot) bool { return b.Status.Food >= healsFrom || hunger(b) != nil }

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
	if b.Status.Health <= wellHealth {
		h.healRetryAt = b.Ticks + retryTicks
	}
	healingLog.Msg("I go on, health %g", b.Status.Health)
}
