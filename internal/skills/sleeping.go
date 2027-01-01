package skills

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Sleeping in a bed. It skips the night, when the mobs are, and the bot comes back there after it has died. The rules are
// those of the official server, ServerPlayer.startSleepInBed.

var sleepingLog = logbook.Log("SLEEPING")

const (
	mostWayToBed    = 48 // blocks
	mostBeds        = 3  // that it tries
	bedSideways     = 3  // blocks; the bed must not be further
	bedUpOrDown     = 2
	bedAnswerTicks  = 20
	badBedTicks     = 12000 // until the next night
	overworld       = "overworld"
	bedMessage      = "block.minecraft.bed."
	bedPlaceRadius  = 3
	notSafe, noTime = "not_safe", "no_sleep"
)

var bedRefusals = map[string]string{
	noTime: "it is not night", "too_far_away": "the bed is too far", "obstructed": "there is something above the bed",
	"occupied": "somebody else is in the bed", notSafe: "there are monsters near the bed",
}

// headsOfBeds are the states of those in which nobody lies.
var headsOfBeds = func() map[int]bool {
	out := map[int]bool{}
	for id := range gamedata.StateCount {
		if s := blocks.Of(id); isBed(s.Name) && s.Property("part") == "head" && s.Property("occupied") == "false" {
			out[id] = true
		}
	}
	return out
}()

// bedOf the bot, in which it lies now.
func bedOf(b *bot.Bot) (cell geom.Cell, ok bool) {
	cell, ok = b.Status.Data["sleeping_pos"].(geom.Cell)
	return cell, ok
}

func leaveBed(b *bot.Bot) {
	if _, lies := bedOf(b); lies {
		b.Game.LeaveBed(b.ID)
	}
}

// night is a need, only while the bot has nothing else to do: an order does not wait until the morning.
func night(b *bot.Bot) func(*bot.Job) {
	if _, hasOrder := b.Jobs.Command(); hasOrder || b.Dimension.Name != overworld || !isDark(b) || housingOf(b).isClosedIn(b) {
		return nil
	}
	return func(j *bot.Job) {
		sleep(j)
		j.Wait(bedAnswerTicks) // the time comes after it has got up
		if isDark(b) {         // others are awake, or the time stands still
			routine.Fail(routine.Refused, "I got up and it is still night")
		}
	}
}

// Sleep until the morning. In a bed that is near, otherwise in its own one.
func Sleep() bot.Order { return bot.Order{Skill: "sleep", Title: "sleep", Run: sleep} }

func sleep(j *bot.Job) {
	b, h := j.Bot, housingOf(j.Bot)
	if b.Dimension.Name != overworld {
		routine.Fail(routine.Refused, "a bed explodes in %s", b.Dimension.Name)
	}
	var reason *routine.Failed
	for _, head := range bedsNear(j) {
		failed, isUseless := trySleepIn(j, head)
		if failed == nil {
			return
		}
		if isUseless { // another bed would not help
			panic(failed)
		}
		sleepingLog.Msg("%s", failed.Detail)
		reason = failed
		if h.badBeds == nil {
			h.badBeds = map[geom.Cell]int{}
		}
		h.badBeds[head] = b.Ticks + badBedTicks
	}
	item := itemFor(b, bedStuff)
	if item == "" {
		if reason != nil {
			panic(reason)
		}
		routine.Fail(routine.Missing, "I have no bed and see none")
	}
	cell, ok := placeForBed(b)
	if !ok {
		routine.Fail(routine.NotFound, "there is no room for my bed")
	}
	place(j, item, cell)
	h.placedBed = &placedThing{b.Dimension.Name, cell}
	for _, side := range sidesOfCell {
		if head := cell.Add(side); sideName(side) == b.Grid.At(cell).Property("facing") {
			placesOf(b).hasPlaced(b, head)
		}
	}
	sleepIn(j, cell, nil)
}

// bedsNear are the heads of the nearest ones in which nobody lies.
func bedsNear(j *bot.Job) []geom.Cell {
	view, here, bad := j.Bot.Grid.Freeze(), j.Bot.Body.Position, map[geom.Cell]bool{}
	for cell, until := range housingOf(j.Bot).badBeds {
		bad[cell] = until > j.Bot.Ticks
	}
	return routine.Compute(j.Routine, func(ctx context.Context) (found []geom.Cell) {
		for _, column := range view.Columns() {
			away := max(math.Abs(float64(column.X*16+8)-here.X), math.Abs(float64(column.Z*16+8)-here.Z))
			if away > mostWayToBed+8 || ctx.Err() != nil {
				continue
			}
			for _, cell := range view.Chunk(column).Find(headsOfBeds) {
				if cell.Vec().Distance(here) <= mostWayToBed && !bad[cell] {
					found = append(found, cell)
				}
			}
		}
		slices.SortStableFunc(found, func(a, b geom.Cell) int {
			return cmp.Compare(a.Vec().Distance(here), b.Vec().Distance(here))
		})
		return found[:min(len(found), mostBeds)]
	}).Result()
}

// trySleepIn says also whether it is useless to try another bed now.
func trySleepIn(j *bot.Job, cell geom.Cell) (failed *routine.Failed, isUseless bool) {
	j.Bot.Status.Overlay = ""
	failed = routine.Try(func() { sleepIn(j, cell, nil) })
	why := strings.TrimPrefix(j.Bot.Status.Overlay, bedMessage)
	return failed, failed != nil && (why == noTime || why == notSafe)
}

// sleepIn the bed until the server wakes the bot, or until there is something better to do. Wakes is asked now and then, nil
// for never.
func sleepIn(j *bot.Job, cell geom.Cell, wakes func() bool) {
	defer j.Doing("sleep in the bed at %v", cell)()
	b := j.Bot
	find := func(view *grid.View, eyes geom.Vec) (touch, bool) {
		away := eyes.Sub(cell.Vec().Offset(0.5, eyeLevel, 0.5))
		if max(math.Abs(away.X), math.Abs(away.Z)) > bedSideways || math.Abs(away.Y) > bedUpOrDown {
			return touch{}, false
		}
		return onBlock(cell)(view, eyes)
	}
	defer leaveBed(b)
	again(j, func() {
		reach(j, cell, find)
		b.Status.Overlay = ""
		click(j, find, false)
	})
	lies := func() bool { _, lies := bedOf(b); return lies }
	j.Until(func() bool { return lies() || b.Status.Overlay != "" }, bedAnswerTicks, routine.Refused,
		"the server does not let me sleep in the bed at %v", cell)
	if !lies() {
		why := strings.TrimPrefix(b.Status.Overlay, bedMessage)
		if why == noTime || why == notSafe {
			comesBackTo(b, cell)
		}
		if text, ok := bedRefusals[why]; ok {
			why = text
		}
		routine.Fail(routine.Refused, "cannot sleep, %s", why)
	}
	comesBackTo(b, cell)
	sleepingLog.Msg("sleep in the bed at %v", cell)
	housingOf(b).restedAt = b.Ticks
	defer j.WaitingFor(0, "the morning, or that somebody wakes it")()
	for next := b.Ticks + lookForWork; lies(); j.Tick() {
		if wakes == nil || b.Ticks < next {
			continue
		}
		if next = b.Ticks + lookForWork; wakes() {
			sleepingLog.Msg("the night goes on, and I have something to do")
			return
		}
	}
}

// placeForBed is the middle of nine free cells on firm ground, so that it does not matter where the bot looks.
func placeForBed(b *bot.Bot) (best geom.Cell, ok bool) {
	here := standsOn(b)
	if !here.found {
		return best, false
	}
	for x := -bedPlaceRadius; x <= bedPlaceRadius; x++ {
		for z := -bedPlaceRadius; z <= bedPlaceRadius; z++ {
			for _, y := range []int{0, 1, -1} {
				cell := here.cell.Offset(x, y, z)
				if max(x, -x, z, -z) <= 1 || ok && best.Distance(here.cell) <= cell.Distance(here.cell) {
					continue
				}
				if hasRoomAround(b, cell) {
					best, ok = cell, true
				}
			}
		}
	}
	return best, ok
}

func hasRoomAround(b *bot.Bot, cell geom.Cell) bool {
	for dx := -1; dx <= 1; dx++ {
		for dz := -1; dz <= 1; dz++ {
			if !isFree(b, cell.Offset(dx, 0, dz)) {
				return false
			}
		}
	}
	return true
}

// placedBed is the bed that the bot has placed outside of its home and has to take with it again.
func placedBed(b *bot.Bot) (cell geom.Cell, ok bool) {
	placed := housingOf(b).placedBed
	if placed == nil || placed.dimension != b.Dimension.Name {
		return cell, false
	}
	if state := b.Grid.At(placed.cell); state.IsKnown() && !isBed(state.Name) { // somebody has taken it
		housingOf(b).placedBed = nil
		return cell, false
	}
	return placed.cell, !leavesOut(b, "my bed", placed.cell)
}

// takeBed takes it. Whatever goes wrong, the bot does not come back for it.
func takeBed(j *bot.Job) {
	if cell, ok := placedBed(j.Bot); ok {
		housingOf(j.Bot).placedBed = nil
		takeAway(j, cell, isBed)
	}
}
