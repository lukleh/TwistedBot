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

// Eating when the bot is hungry. With less than 18 of 20 it does not heal, with 6 it cannot run, with 0 it starves. With a
// full stomach and saturation left it heals eight times faster. [FoodData.tick]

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

	// What a meal is worth, in ticks.
	slowHealing   = 80 // for a point of health
	fastHealing   = 10 // the same with a full stomach and saturation
	foodPerHealth = 1.5
	lackOfFood    = 100 // for each point less than it heals and runs from; a guess
)

// chooseFood is what to eat now, or "": what is worth the most. Nothing that does harm, and no golden apple. What can only
// make the bot hungrier, such as rotten flesh, just when there is nothing else and it could not run or is not well: it
// fills more than the effect costs. Without it the bot did not heal and did not hide, and died with 18 of them.
func chooseFood(status *bot.Status, items []protocol.Stack) string {
	if !status.IsKnown || status.Food >= fullFood { // then the server does not let it
		return ""
	}
	type choice struct {
		name          string
		worth, points float64
	}
	var good, bad []choice
	for _, item := range items {
		food, isFood := item.Food()
		how, isEaten := item.Consumable()
		if !isFood || !isEaten || how.DoesMore || item.Name() == strangeFood ||
			slices.ContainsFunc(how.Effects, func(effect string) bool { return effect != effectOfBadFood }) {
			continue
		}
		c := choice{item.Name(), worthOfMeal(status, food, how.Seconds*ticksOfASecond), float64(food.Nutrition) + food.Saturation}
		switch {
		case c.worth <= 0:
		case len(how.Effects) > 0:
			bad = append(bad, c)
		default:
			good = append(good, c)
		}
	}
	if len(good) == 0 && (status.Food <= hungry || status.Food < healsFrom && status.Health < healedAt) {
		good = bad
	}
	if len(good) == 0 {
		return ""
	}
	return slices.MaxFunc(good, func(a, b choice) int {
		return cmp.Or(cmp.Compare(a.worth, b.worth), cmp.Compare(a.points, b.points))
	}).name
}

// worthOfMeal is what it brings now, without the time to eat and to get again what does not fit in. Saturation counts as
// what it fills, as the body uses up one like the other.
func worthOfMeal(status *bot.Status, food protocol.Food, ticks float64) float64 {
	after := min(fullFood, status.Food+food.Nutrition)
	saturation := min(float64(after), status.Saturation+food.Saturation)
	worth := float64(lackOfFood * max(0, min(after, healsFrom)-status.Food))
	if after == fullFood {
		worth += (slowHealing - fastHealing) * max(0, min(fullHealth-status.Health, saturation/foodPerHealth))
	}
	fits := float64(after-status.Food) + max(0, saturation-status.Saturation)
	wasted := 1 - fits/(float64(food.Nutrition)+food.Saturation)
	return math.Round(worth - ticks - ticksForAnimal*wasted)
}

// canStarve is not so in the creative mode, where the bot also needs no armor.
func canStarve(b *bot.Bot) bool {
	return b.Status.GameMode == bot.Survival || b.Status.GameMode == bot.Adventure
}

// hunger is a need that does not move the bot.
func hunger(b *bot.Bot) func(*bot.Job) {
	if !canStarve(b) || !b.Status.IsKnown || b.Status.Food >= fullFood {
		return nil
	}
	var items []protocol.Stack
	for _, slot := range b.Inventory.Occupied() {
		items = append(items, b.Inventory.Slots[slot])
	}
	if item := chooseFood(&b.Status, items); item != "" {
		return func(j *bot.Job) { eat(j, item) }
	}
	return nil
}

func Eat(item string) bot.Order {
	return bot.Order{Skill: "eat", Args: map[string]any{"item_name": item}, Title: "eat " + item,
		Run: func(j *bot.Job) { eat(j, item) }}
}

// eat one. The server ends it, after the time that the item needs.
func eat(j *bot.Job, item string) {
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
	j.Until(func() bool { return b.Inventory.Counts()[item] < before },
		int(math.Round(how.Seconds*ticksOfASecond))+eatAnswerTicks, routine.Refused, "the server does not let me eat %s", item)
}
