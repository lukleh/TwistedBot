package skills

import (
	"math"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// The night of a bot that lives alone. Under the ground it changes nothing, so there the bot goes on with its work. From the
// open sky it goes under a roof, does what can be done there, and sleeps when there is nothing left.

const (
	comesHome     = 12200 // tick of the day at which it wants to be there
	walkInTheDark = 48    // blocks
	atItsMine     = 16    // blocks
	nearBed       = 8     // blocks, to go back there at night
	mostWakes     = 3     // times that it goes to bed again in a night
	afterRefusal  = 100   // ticks, when monsters are near the bed: they do not get in
	lookForWork   = 200   // ticks, while it lies in bed or in a hut. Where all sleep the night is over after 100
	mostAwake     = 48000 // ticks; after 72000 phantoms come to who is under the open sky. To lie down is enough, see
	// PhantomSpawner and ServerPlayer.startSleeping

	roofAround = 4   // blocks to each side of the bot that are covered too when it is under the ground
	mostToRoof = 128 // blocks above it, also in the highest caves
)

func feetOf(b *bot.Bot) geom.Cell { return b.Body.Position.Offset(0, geom.Tolerance, 0).Cell() }

// isUnderGround is whether there is something over the cell and over those some blocks beside it. So it is not one right
// behind the entrance of a mine or under a tree. What the bot has not seen is rock.
func isUnderGround(view *grid.View, cell geom.Cell) bool {
	for _, side := range sidesOfCell {
		if !hasRoof(view, cell.Offset(roofAround*side.X, 0, roofAround*side.Z)) {
			return false
		}
	}
	return hasRoof(view, cell)
}

// hasRoof is whether there is something over the cell itself, other than a tree.
func hasRoof(view *grid.View, cell geom.Cell) bool {
	for up := 1; up <= mostToRoof; up++ {
		state := view.At(cell.Offset(0, up, 0))
		if state == blocks.Unseen || state.IsFull && !strings.HasSuffix(state.Name, "_leaves") && !isPlainLog(state.Name) {
			return true
		}
	}
	return false
}

func isInHome(b *bot.Bot) bool {
	mine, ok := homeOf(b)
	return ok && homePlan(mine).isInterior(feetOf(b))
}

// homeForNight is its home when it goes there for the night. Where it cannot sleep in it, it does as without a home: it
// works under the ground, when it has a pickaxe and a hut for that, or sleeps in a room. Who can do neither is safe there.
// Who is in there when it gets dark first does what can be done inside, see sleepUntilMorning.
func homeForNight(b *bot.Bot) (mine home, ok bool) {
	mine, ok = homeOf(b)
	if !ok || canSleepIn(b, mine) {
		return mine, ok
	}
	return mine, isDark(b) && isInHome(b) || !canBuildRoom(b) && (!hasPickaxe(b) || amountOf(b, hutStuff) < blocksForHut)
}

// canSleepIn the home: its bed is there, or the bot has one and its place is free.
func canSleepIn(b *bot.Bot, mine home) bool {
	return hasBedIn(b, mine) || itemFor(b, bedStuff) != "" && hasPlaceForBed(b, mine)
}

func hasPickaxe(b *bot.Bot) bool {
	return slices.ContainsFunc(itemsCarried(b), func(s protocol.Stack) bool { return strings.HasSuffix(s.Name(), "_pickaxe") })
}

// isTimeToGoIn is whether it is night, or so late that the bot has to go now to be at home before the monsters come.
func isTimeToGoIn(b *bot.Bot) bool {
	now, isKnown := timeOfDay(b)
	if b.Dimension.Name != overworld || !isKnown {
		return false
	}
	if mine, ok := homeForNight(b); ok {
		return float64(now) >= comesHome-ticksTo(b, mine) && now < lightTicks
	}
	return isDark(b) || isEvening(b) && canBuildRoom(b)
}

// nightAlone is a need, whatever the bot is doing, but not where the night changes nothing.
func nightAlone(b *bot.Bot) func(*bot.Job) {
	if !isAlone(b) || !isTimeToGoIn(b) || isUnderGround(&b.Grid.View, feetOf(b)) {
		return nil
	}
	return spendNight
}

// leavesTheGroundAtNight is whether the way begins under the ground and comes under the open sky. At night no work is worth
// that, only a need such as the way to its bed.
func leavesTheGroundAtNight(b *bot.Bot, way []geom.Cell) bool {
	view := &b.Grid.View
	return isAlone(b) && isTimeToGoIn(b) && isUnderGround(view, feetOf(b)) &&
		slices.ContainsFunc(way, func(cell geom.Cell) bool { return !isUnderGround(view, cell) })
}

// staysUnder is the same for a search, or nil when nothing keeps the bot from going out. Without it the bot chose five places in a
// row to dig at, all of them across the open ground, went to none, and stood in its mine for the rest of the night.
func (s *soil) staysUnder(start geom.Cell) (price func(from, to *path.Place) float64, forbids func(from, to *path.Place) string) {
	if !s.isNight || !isUnderGround(s.View, start) {
		return nil, nil
	}
	isUnder := map[geom.Cell]bool{}
	return func(_, to *path.Place) float64 {
		is, ok := isUnder[to.Cell]
		if !ok {
			is = isUnderGround(s.View, to.Cell)
			isUnder[to.Cell] = is
		}
		if !is {
			return math.Inf(1)
		}
		return 0
	}, because("it is night, and this is under the open sky")
}

func canBuildRoom(b *bot.Bot) bool {
	return itemFor(b, bedStuff) != "" && amountOf(b, hutStuff) >= blocksForRoom
}

// workInMine as long as it is night and there is something to do. It gets well there as at any other time. In the morning
// it goes on with the step that the evening has interrupted, which can lead far away, so first it takes what is ready: it
// left 4 ingots in a furnace 26 blocks above it, and later went 600 blocks for them.
func workInMine(j *bot.Job) {
	b := j.Bot
	work := func() bool {
		defer j.AtWork()() // but not on the way there
		j.LookAfterItself()
		return liveOn(j)
	}
	worked := false
	for isTimeToGoIn(b) && (isUnderGround(&b.Grid.View, feetOf(b)) || goesToMine(j)) && work() {
		worked = true
		j.Tick()
	}
	if !worked || isTimeToGoIn(b) {
		return
	}
	for _, a := range readyNear(arrivals(b)) {
		if failed := routine.Try(func() { a.fetch(0).Run(j) }); failed != nil {
			livingLog.Msg("%s: %s", a.key, failed.Detail)
		}
	}
}

// goesToMine for the night when one is near and there is something to do. In the dark only from its entrance, and
// not out of a home with a bed. Who has not slept for two days and has a bed goes to that first.
func goesToMine(j *bot.Job) bool {
	b, most := j.Bot, float64(walkInTheDark)
	if isDark(b) {
		most = atItsMine
	}
	home, hasHome := homeOf(b)
	hasBed := hasHome && canSleepIn(b, home)
	if isDark(b) && isInHome(b) && hasBed || isLongAwake(b) && (hasBed || canBuildRoom(b)) {
		return false
	}
	mine, ok := placesOf(b).mineNear(b, most)
	if !ok || !hasPickaxe(b) || !hasWork(j, func(f *facts) { f.isInHome, f.isInMine = false, true }) {
		return false
	}
	sleepingLog.Msg("I go to my mine at %v for the night", mine)
	if failed := routine.Try(func() { goFar(j, mine) }); failed != nil {
		sleepingLog.Msg("%s", failed.Detail)
	}
	return isUnderGround(&b.Grid.View, feetOf(b))
}

// spendNight at work in its mine, or in its bed. When mobs have driven it away from there, in a hut right where it is: on the
// way back through the dark others would only drive it further. In the morning it takes the bed with it, but not from its
// home.
func spendNight(j *bot.Job) {
	b := j.Bot
	if workInMine(j); !isTimeToGoIn(b) {
		return
	}
	defer housingOf(b).use()()
	try := func(what string, do func()) bool {
		failed := routine.Try(do)
		if failed != nil {
			sleepingLog.Msg("%s: %s", what, failed.Detail)
		}
		return failed == nil
	}
	mine, hasHome := homeForNight(b)
	if hasHome && (!isDark(b) || mine.Entrance.Vec().Distance(b.Body.Position) <= walkInTheDark) {
		try("no night at home", func() { sleepUntilMorning(j, mine.bed(), func() { goHome(j, mine) }) })
		if !isEvening(b) {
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
	for isDark(b) {
		if amountOf(b, hutStuff) < blocksForHut {
			try("no planks", func() { makePlanks(j, blocksForHut) })
		}
		stayInHut(j)
		workInMine(j)
	}
	takeBed(j)
}

// sleepInARoom that it builds before the monsters come. The bed comes last, when the room is closed.
func sleepInARoom(j *bot.Job) {
	foot, _ := takeShelter(j, roomDesign).bed()
	sleepUntilMorning(j, foot, func() {})
	openHut(j) // with the bed
}

// sleepUntilMorning in a closed room, but first it does all that it can do there. GoIn closes it again after that. In its
// home it also waits without a bed, as long as that is whole and there is nothing to do under the ground. For that it goes
// out, also in the dark: a night is half of its time.
func sleepUntilMorning(j *bot.Job, foot geom.Cell, goIn func()) {
	b, h := j.Bot, housingOf(j.Bot)
	for goIn(); isEvening(b); goIn() {
		if !isDark(b) {
			passTime(j, dayTicks, "the dark, to sleep", func() bool { return isDark(b) || !isEvening(b) })
			continue
		}
		if !isLongAwake(b) && h.doesSomething(j) {
			continue
		}
		if isInHome(b) && !isBed(b.Grid.At(foot).Name) {
			if canWorkBelow(j) {
				sleepingLog.Msg("there is no bed in my home, and work under the ground")
				return
			}
			passTime(j, lookForWork, "work, or the morning, without a bed", func() bool {
				return !isEvening(b) || !isInHome(b) || isBed(b.Grid.At(foot).Name)
			})
			continue
		}
		wakes := func() bool { return hasWork(j, func(*facts) {}) }
		if failed := routine.Try(func() { sleepIn(j, foot, wakes) }); failed != nil {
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

func isLongAwake(b *bot.Bot) bool { return b.Ticks-housingOf(b).restedAt >= mostAwake }

func hasBedNear(b *bot.Bot) bool {
	cell, ok := placedBed(b)
	return itemFor(b, bedStuff) != "" || ok && cell.Vec().Distance(b.Body.Position) <= nearBed
}
