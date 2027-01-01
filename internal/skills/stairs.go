package skills

import (
	"cmp"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Stairs of stair blocks instead of whole ones, where the bot goes up and down often under the ground. It walks over them
// and does not have to jump. Recorded on the official server with the bot, for 12 steps: up it takes 66 ticks less, down 25.
// To make and lay 12 of them took 502, with the way there.

const (
	stairBlock    = "cobblestone_stairs"
	ticksForStair = 55 // 42, and some for the half a cobblestone that is gone with each
	// So often it has gone over a step before it lays a stair there, 14 times: as often as it has to go over that until it
	// has paid. Then it is at most twice as dear as if the bot had known before how often it would go there.
	walksForStair = ticksForStair * 2 * 12 / (66 + 25)
	stairsAtOnce  = 16 // for 24 cobblestone
	fewestStairs  = 4  // that come from a table at once
	mostWorn      = 1000
)

var stairsLog = logbook.Log("STAIRS")

// wornStep is one up by a block that the bot has dug itself, with how often it has gone over it under the ground, up or down.
// Of one that it finds it does not know whose it is: a staircase that a player has dug looks the same.
type wornStep struct {
	Low   geom.Cell
	High  geom.Cell
	Walks int
}

// block is the one on which who stands on the higher cell stands.
func (w wornStep) block() geom.Cell { return w.High.Offset(0, -1, 0) }

// findWorn is the index of the one between the two cells, -1 when the bot has not dug it.
func (p *places) findWorn(b *bot.Bot, low, high geom.Cell) int {
	return slices.IndexFunc(p.worn[b.Dimension.Name], func(w wornStep) bool { return w.Low == low && w.High == high })
}

func lowFirst(a, b geom.Cell) (low, high geom.Cell) {
	if a.Y > b.Y {
		return b, a
	}
	return a, b
}

// wears the step that the bot has just taken.
func (p *places) wears(b *bot.Bot, from, to geom.Cell) {
	low, high := lowFirst(from, to)
	if i := p.findWorn(b, low, high); i >= 0 && isUnderGround(&b.Grid.View, low) {
		p.worn[b.Dimension.Name][i].Walks++
	}
}

// dugStep remembers it as its own.
func (p *places) dugStep(b *bot.Bot, step digStep) {
	low, high := lowFirst(step.from, step.to)
	name := b.Dimension.Name
	if high.Y == low.Y || p.findWorn(b, low, high) >= 0 {
		return
	}
	if p.worn == nil {
		p.worn = map[string][]wornStep{}
	}
	if len(p.worn[name]) >= mostWorn { // the first of those on which it has been the least
		least := slices.MinFunc(p.worn[name], func(a, b wornStep) int { return cmp.Compare(a.Walks, b.Walks) })
		p.worn[name] = slices.DeleteFunc(p.worn[name], func(w wornStep) bool { return w == least })
	}
	p.worn[name] = append(p.worn[name], wornStep{low, high, 0})
}

// stepsForStairs are those near the bot that are worth a stair, one after another from the lowest on, as it lays them.
func stepsForStairs(b *bot.Bot) (steps []wornStep) {
	var often []wornStep
	for _, w := range placesOf(b).worn[b.Dimension.Name] {
		if w.Walks >= walksForStair && w.Low.Vec().Distance(b.Body.Position) <= nearHome && b.Grid.At(w.block()).IsFull {
			often = append(often, w)
		}
	}
	if len(often) == 0 {
		return nil
	}
	s := soilOf(b, &b.Grid.View, "cobblestone")
	often = slices.DeleteFunc(often, func(w wornStep) bool { return !mayLayStair(b, s, w) })
	for last := (geom.Cell{}); len(often) > 0; {
		next := slices.MinFunc(often, func(a, b wornStep) int {
			if len(steps) == 0 {
				return cmp.Compare(a.Low.Y, b.Low.Y)
			}
			return cmp.Compare(a.Low.Distance(last), b.Low.Distance(last))
		})
		steps, last = append(steps, next), next.High
		often = slices.DeleteFunc(often, func(w wornStep) bool { return w == next })
	}
	return steps
}

// mayLayStair: the block has to be the bot's to take, with another one under it, and nothing on it, such as a torch.
func mayLayStair(b *bot.Bot, s *soil, w wornStep) bool {
	state := s.At(w.block())
	_, drops := toolFor(b, state, protocol.Stack{})
	return state.IsFull && (drops || isDroppedWith(b, state)) && s.At(w.block().Offset(0, -1, 0)).IsFull && s.At(w.High).IsAir &&
		s.At(w.Low).IsAir && s.mayClear(w.block())
}

func isStairs(state *blocks.State) bool { return strings.HasSuffix(state.Name, "_stairs") }

// layStairs with what it has of them, where that is worth it.
func layStairs(j *bot.Job) {
	b := j.Bot
	laid := 0
	for _, w := range stepsForStairs(b) {
		if b.Inventory.Counts()[stairBlock] == 0 {
			break
		}
		if failed := routine.Try(func() { layStair(j, w) }); failed != nil {
			stairsLog.Msg("no stair at %v: %s", w.block(), failed.Detail)
			if laid == 0 {
				panic(failed)
			}
			break
		}
		laid++
	}
	if laid == 0 {
		routine.Fail(routine.NotFound, "there is no step for a stair")
	}
	stairsLog.Msg("I have laid %d stairs", laid)
}

// layStair from the cell below the step: a stair goes up to where the one who places it looks. When that fails a whole block
// goes back.
func layStair(j *bot.Job, w wornStep) {
	b, cell, up := j.Bot, w.block(), w.High.Sub(w.Low)
	(&Trip{Goals: []geom.Cell{w.Low}, Return: path.ByEachStep}).Go(j)
	standStill(j)
	isGood := func() bool {
		return standsOn(b).cell == w.Low && mayLayStair(b, soilOf(b, &b.Grid.View, "cobblestone"), w)
	}
	_, point, ok := aimAt(&b.Grid.View, b.Body.Eyes(), cell, nil)
	if !ok || !isGood() {
		routine.Fail(routine.Blocked, "I must not change the step to %v", w.High)
	}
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
}
