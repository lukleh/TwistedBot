package skills

import (
	"math"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Stairs of stair blocks instead of whole ones, on the ways that the bot goes again. It walks over them and does not have to
// jump. Recorded on the official server with the bot, for 12 steps: up it takes 66 ticks less, down 25.
//
// It lays them as it comes along, each from the cell below it, so that costs no walk of its own. Who has made the steps does
// not matter, as long as they are plain ground.

const (
	stairBlock    = "cobblestone_stairs"
	ticksForStair = 42                   // to dig the whole block and to lay the stair
	savedByStair  = (66.0 + 25) / 2 / 12 // ticks on each walk
	stoneForStair = 1.5
	stairsAtOnce  = 16
	fewestStairs  = 4   // that come from a table at once
	ticksForTable = 120 // to put its own one up and to take it again, when it makes them where it digs
	plentyOfStone = 64  // with so many a block is worth what it takes to dig another one, and with fewer more
)

var stairsLog = logbook.Log("STAIRS")

// stepUp is a step of a way by one block.
type stepUp struct{ low, high geom.Cell }

// stepUpOf a step of a way. Not ok when that is level, goes over a corner, or is higher.
func stepUpOf(from, to geom.Cell) (f stepUp, ok bool) {
	side := to.Sub(from)
	if abs(side.X)+abs(side.Z) != 1 || abs(side.Y) != 1 {
		return f, false
	}
	if side.Y > 0 {
		return stepUp{from, to}, true
	}
	return stepUp{to, from}, true
}

// block is the one on which who stands on the higher cell stands.
func (f stepUp) block() geom.Cell { return f.high.Offset(0, -1, 0) }

// isConfined is whether the way can lead nowhere else: under the ground, or between two walls. Over open ground it is another
// one each time.
func (f stepUp) isConfined(view *grid.View) bool {
	up := f.high.Sub(f.low)
	isWall := func(side int) bool { return view.At(f.low.Offset(side*up.Z, 1, side*up.X)).IsFull }
	return isUnderGround(view, f.low) || isWall(1) && isWall(-1)
}

// paysStair, also when it has to be made, with so much stone left after that.
func paysStair(walks, stoneLeft, ticksMore float64) bool {
	return walks*savedByStair > ticksForStair+ticksMore+stoneForStair*worthOfStone(stoneLeft)
}

// worthOfStone is how many ticks one is worth when the bot has so many: next to nothing when it has plenty, and a lot when it
// has hardly any.
func worthOfStone(has float64) float64 { return ticksToGetAgain * plentyOfStone / max(1, has) }

// stairsToMake of those that are wanted, as many as are worth the stone.
func stairsToMake(wanted, stone int, walks, ticksForAll float64) int {
	count := min(stairsAtOnce, wanted/fewestStairs*fewestStairs)
	for ; count > 0; count -= fewestStairs {
		left := float64(stone) - stoneForStair*float64(count)
		if left >= 0 && paysStair(walks, left, ticksForAll/float64(count)) {
			break
		}
	}
	return count
}

// mayLayStair: the block has to be ground that the bot may take, with another one under it, and nothing on it, such as a
// torch. Where the bot digs, it has not seen the one below yet.
func mayLayStair(b *bot.Bot, s *soil, f stepUp) bool {
	state, below := s.At(f.block()), s.At(f.block().Offset(0, -1, 0))
	_, drops := toolFor(b, state, protocol.Stack{})
	return state.IsFull && (drops || isDroppedWith(b, state)) && (below.IsFull || below == blocks.Unseen) && s.At(f.high).IsAir &&
		s.At(f.low).IsAir && s.mayClear(f.block())
}

// layStair from the cell below the step: a stair goes up to where the one who places it looks. When that fails a whole block
// goes back.
func layStair(j *bot.Job, f stepUp) {
	defer j.Doing("lay a stair at %v", f.block())()
	b, cell, up := j.Bot, f.block(), f.high.Sub(f.low)
	if standsOn(b) != (spot{f.low, true}) {
		(&Trip{Goals: []geom.Cell{f.low}, Return: path.ByEachStep}).Go(j)
	}
	standStill(j)
	isGood := func() bool {
		return standsOn(b).cell == f.low && mayLayStair(b, soilOf(b, &b.Grid.View, "cobblestone"), f)
	}
	_, point, ok := aimAt(&b.Grid.View, b.Body.Eyes(), cell, nil)
	if !ok || !isGood() {
		routine.Fail(routine.Blocked, "I must not change the step to %v", f.high)
	}
	defer unfinished(b)() // it digs up its way
	dig(j, cell, point, isGood)
	if why := shutsOutWhatFlows(j, cell); why != "" {
		routine.Fail(routine.Blocked, "%s", why)
	}
	replaces := replaceableBlocks(b)
	find := toPlaceFrom(cell, stairBlock, replaces, func(way geom.Vec) bool {
		along, aside := way.X*float64(up.X)+way.Z*float64(up.Z), way.X*float64(up.Z)+way.Z*float64(up.X)
		return along > max(aside, -aside)
	})
	failed := routine.Try(func() { placeWith(j, stairBlock, cell, find, replaces) })
	if isNothing(b.Grid.At(cell)) {
		if names, _ := toLay(b); len(names) > 0 {
			place(j, names[0], cell)
		}
	}
	placesOf(b).hasLaid(b, cell)
	if failed != nil {
		panic(failed)
	}
	stairsLog.Msg("a stair at %v, up to %v", cell, f.high)
}

// laysStairBehind the bot, which has just dug the step down and stands on the lower cell. It makes the stairs there and then,
// from the stone that it has dug, at the table that it carries.
func laysStairBehind(j *bot.Job, step digStep) {
	b := j.Bot
	f, ok := stepUpOf(step.from, step.to)
	walks := walksToCome(b, step.to)
	if !ok || standsOn(b) != (spot{f.low, true}) || !f.isConfined(&b.Grid.View) ||
		!mayBuildNow(b, []geom.Cell{f.low}) ||
		!paysStair(walks, math.Inf(1), 0) || !mayLayStair(b, soilOf(b, &b.Grid.View, "cobblestone"), f) {
		return
	}
	has, known, interruptions := b.Inventory.Counts(), bot.State[betterWays](b), j.Interruptions
	failed := routine.Try(func() {
		if has[stairBlock] == 0 && has[plan.Table] > 0 && b.Ticks >= known.makesFrom {
			if count := stairsToMake(stairsAtOnce, has["cobblestone"], walks, ticksForTable); count > 0 {
				known.makesFrom = b.Ticks + triedFor // unless it works
				craftAtOwnTable(j, stairBlock, count)
				known.makesFrom = 0
			}
		}
		if b.Inventory.Counts()[stairBlock] > 0 {
			layStair(j, f)
		}
	})
	if failed != nil && j.Interruptions > interruptions {
		panic(failed)
	}
	if failed != nil { // the step is good enough to go on
		stairsLog.Msg("no stair at %v: %s", f.block(), failed.Detail)
	}
}
