package skills

import (
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// The night of a bot that lives alone.

const (
	comesHome     = 12200 // tick of the day at which it wants to be there
	walkInTheDark = 48    // blocks
	nearBed       = 8     // blocks, to go back there at night
	mostWakes     = 3     // times that it goes to bed again in a night
	afterRefusal  = 100   // ticks, when monsters are near the bed: they do not get in
)

// nightAlone is a need, whatever the bot is doing. It goes home so early that it is there before the monsters come.
func nightAlone(b *bot.Bot) func(*bot.Job) {
	now, isKnown := timeOfDay(b)
	if b.Dimension.Name != overworld || !isAlone(b) || !isKnown {
		return nil
	}
	if mine, ok := homeOf(b); ok {
		if float64(now) >= comesHome-ticksTo(b, mine) && now < lightTicks {
			return spendNight
		}
		return nil
	}
	if isDark(b) || isEvening(b) && canBuildRoom(b) {
		return spendNight
	}
	return nil
}

func canBuildRoom(b *bot.Bot) bool {
	return itemFor(b, bedStuff) != "" && amountOf(b, hutStuff) >= blocksForRoom
}

// spendNight in its bed. When mobs have driven it away from there, in a hut right where it is: on the way back through the
// dark others would only drive it further. In the morning it takes the bed with it, but not from its home.
func spendNight(j *bot.Job) {
	b := j.Bot
	defer housingOf(b).use()()
	try := func(what string, do func()) bool {
		failed := routine.Try(do)
		if failed != nil {
			sleepingLog.Msg("%s: %s", what, failed.Detail)
		}
		return failed == nil
	}
	mine, hasHome := homeOf(b)
	if hasHome && (!isDark(b) || mine.Entrance.Vec().Distance(b.Body.Position) <= walkInTheDark) {
		if try("no night at home", func() { goHome(j, mine); sleepUntilMorning(j, mine.bed()) }) || !isEvening(b) {
			return
		}
	}
	if canBuildRoom(b) {
		if try("no night in a room", func() { sleepInARoom(j) }) {
			return
		}
		openHut(j)
		if !isDark(b) {
			return
		}
	}
	for range mostWakes {
		if !isDark(b) || !hasBedNear(b) || !try("no night in the open", func() { sleep(j) }) {
			break
		}
		j.Wait(bedAnswerTicks) // the time comes after it has got up
	}
	if isDark(b) {
		if amountOf(b, hutStuff) < blocksForHut {
			try("no planks", func() { makePlanks(j, blocksForHut) })
		}
		stayInHut(j)
	}
	takeBed(j)
}

// sleepInARoom that it builds before the monsters come. The bed comes last, when the room is closed.
func sleepInARoom(j *bot.Job) {
	foot, _ := takeShelter(j, roomDesign).bed()
	sleepUntilMorning(j, foot)
	openHut(j) // with the bed
}

// sleepUntilMorning in a closed room.
func sleepUntilMorning(j *bot.Job, foot geom.Cell) {
	b := j.Bot
	for isEvening(b) {
		if !isDark(b) {
			passTime(j, dayTicks, "the dark, to sleep", func() bool { return isDark(b) || !isEvening(b) })
			continue
		}
		if failed := routine.Try(func() { sleepIn(j, foot) }); failed != nil {
			sleepingLog.Msg("%s", failed.Detail)
			if !isBed(b.Grid.At(foot).Name) {
				panic(failed)
			}
			passTime(j, afterRefusal, "another try to sleep, or the morning", func() bool { return !isEvening(b) })
		} else {
			j.Wait(bedAnswerTicks)
		}
	}
}

func hasBedNear(b *bot.Bot) bool {
	cell, ok := placedBed(b)
	return itemFor(b, bedStuff) != "" || ok && cell.Vec().Distance(b.Body.Position) <= nearBed
}
