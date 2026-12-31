package skills

import (
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
)

// Not built yet: crafting, and living alone by the planner.

// craft so many of the item, at the crafting table, or without one when it is nil. Only from plain items: the bot does
// not use up what has a name or an enchantment.
func craft(j *bot.Job, item string, count int, table *geom.Cell) { notYet() }

func Craft(item string, count int, table *geom.Cell) bot.Order {
	return bot.Order{Skill: "craft", Title: "craft " + item, Run: func(*bot.Job) { notYet() }}
}

// makePlanks so that the bot has so many in all, of whatever logs it has.
func makePlanks(j *bot.Job, count int) { notYet() }

// takeAway what the bot has placed itself, if it is still there, and picks it up.
func takeAway(j *bot.Job, cell geom.Cell, is func(name string) bool) { notYet() }

// Live on its own: goals, the most important one first, and always something to do.
func Live() bot.Order {
	return bot.Order{Skill: liveAlone, Title: liveAlone, GoesOn: true, Run: func(*bot.Job) { notYet() }}
}

// Living is the plugin with the command "live".
func Living(b *bot.Bot) {}
