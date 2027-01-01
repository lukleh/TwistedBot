package skills

import (
	"cmp"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Eating when the bot is hungry. With less than 18 of 20 it does not heal, with 6 it cannot run, with 0 it starves.

var eatingLog = logbook.Log("EATING")

const (
	healsFrom       = 18 // of 20
	hungry          = 6
	fullFood        = 20
	fullHealth      = 20
	eatAnswerTicks  = 40
	ticksOfASecond  = 20
	strangeFood     = "suspicious_stew" // its effects are not in the data that the server sends
	effectOfBadFood = "hunger"
)

// chooseFood is what to eat now, or "". Nothing that does harm, and no golden apple. What can only make the bot hungrier,
// such as rotten flesh, just when there is nothing else and it could not run or is not well: it fills more than the
// effect costs. Without it the bot did not heal and did not hide, and died with 18 of them. Not more than it needs,
// unless it is hurt.
func chooseFood(status *bot.Status, items []protocol.Stack) string {
	if !status.IsKnown || status.Food >= healsFrom {
		return ""
	}
	type choice struct {
		name  string
		fills protocol.Food
	}
	var good, bad []choice
	for _, item := range items {
		food, isFood := item.Food()
		how, isEaten := item.Consumable()
		if !isFood || !isEaten || how.DoesMore || item.Name() == strangeFood ||
			slices.ContainsFunc(how.Effects, func(effect string) bool { return effect != effectOfBadFood }) {
			continue
		}
		if len(how.Effects) > 0 {
			bad = append(bad, choice{item.Name(), food})
		} else {
			good = append(good, choice{item.Name(), food})
		}
	}
	isUrgent := status.Food <= hungry
	if len(good) == 0 && (isUrgent || status.Health < healedAt) {
		good = bad
	}
	if len(good) == 0 {
		return ""
	}
	better := func(a, b choice) int {
		return cmp.Or(cmp.Compare(a.fills.Nutrition, b.fills.Nutrition), cmp.Compare(a.fills.Saturation, b.fills.Saturation))
	}
	fitting := slices.DeleteFunc(slices.Clone(good), func(c choice) bool { return c.fills.Nutrition > fullFood-status.Food })
	switch {
	case len(fitting) > 0:
		return slices.MaxFunc(fitting, better).name
	case isUrgent || status.Health < fullHealth:
		return slices.MinFunc(good, better).name
	}
	return ""
}

// canStarve is not so in the creative mode, where the bot also needs no armor.
func canStarve(b *bot.Bot) bool {
	return b.Status.GameMode == bot.Survival || b.Status.GameMode == bot.Adventure
}

// hunger is a need that does not move the bot.
func hunger(b *bot.Bot) func(*bot.Job) {
	if item := mealOf(b); item != "" {
		return func(j *bot.Job) { eat(j, item, nil) }
	}
	return nil
}

// mealOf the bot is what it carries and should eat now, or "".
func mealOf(b *bot.Bot) string {
	if !canStarve(b) || !b.Status.IsKnown || b.Status.Food >= healsFrom {
		return ""
	}
	var items []protocol.Stack
	for _, slot := range b.Inventory.Occupied() {
		items = append(items, b.Inventory.Slots[slot])
	}
	return chooseFood(&b.Status, items)
}

func Eat(item string) bot.Order {
	return bot.Order{Skill: "eat", Args: map[string]any{"item_name": item}, Title: "eat " + item,
		Run: func(j *bot.Job) { eat(j, item, nil) }}
}

// eat one. The server ends it, after the time that the item needs. The bot stops before that when isDisturbed says so,
// which it is asked in every tick. It can be nil.
func eat(j *bot.Job, item string, isDisturbed func() bool) {
	defer j.Doing("eat %s", item)()
	b := j.Bot
	hold(j, item)
	how, ok := b.Inventory.Held().Consumable()
	if !ok {
		routine.Fail(routine.Refused, "cannot eat %s", item)
	}
	before := b.Inventory.Counts()[item]
	eatingLog.Msg("eat %s, food %d, health %g", item, b.Status.Food, b.Status.Health)
	b.Game.UseItem(b.NextSequence(), b.Body.Yaw, b.Body.Pitch)
	isEaten := func() bool { return b.Inventory.Counts()[item] < before }
	j.Until(func() bool { return isEaten() || isDisturbed != nil && isDisturbed() },
		int(math.Round(how.Seconds*ticksOfASecond))+eatAnswerTicks, routine.Refused, "the server does not let me eat %s", item)
	if !isEaten() {
		b.Game.LetGo()
	}
}
