package skills

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Out of a closed place. The bot does not remember its hut when the program starts again, so it would stay in it for ever.
// It digs a way out through what is there in nature, or what it builds from itself. Not when a player is in there too:
// then it is their place.

const (
	mostShutIn    = 300 // cells of air; a greater one is a cave, or the world
	mostDugCells  = 600 // through which it looks for a way
	costOfDigging = 3
	shutInEvery   = 20 // ticks
)

type shutInWatch struct{ lookedAt int }

// airAround the cell, everything that somebody small gets to without breaking a block, also through doors. Not ok when it
// is more than the limit.
func airAround(view *grid.View, cell geom.Cell, limit int) (air map[geom.Cell]bool, isAll bool) {
	return airWithin(view, cell, limit, func(s *blocks.State) bool { return s.IsFull })
}

// airWithin is the same with other walls.
func airWithin(view *grid.View, cell geom.Cell, limit int, isWall func(*blocks.State) bool) (air map[geom.Cell]bool, isAll bool) {
	air = map[geom.Cell]bool{cell: true}
	waiting := []geom.Cell{cell}
	for i := 0; i < len(waiting); i++ {
		for _, way := range normals {
			next := waiting[i].Add(way)
			if !air[next] && !isWall(view.At(next)) {
				if len(air) == limit {
					return air, false
				}
				air[next] = true
				waiting = append(waiting, next)
			}
		}
	}
	return air, true
}

// shutIn is a need, whatever the bot is there for: by day, or for an order that needs it elsewhere.
func shutIn(b *bot.Bot) func(*bot.Job) {
	h := housingOf(b)
	_, hasOrder := b.Jobs.Command()
	_, isKnown := timeOfDay(b)
	if h.hut != nil || !hasOrder || !isKnown || isAlone(b) && isEvening(b) || b.Ticks-h.shutIn.lookedAt < shutInEvery {
		return nil
	}
	h.shutIn.lookedAt = b.Ticks
	if h.lid != nil {
		return comeOut
	}
	here := standsOn(b)
	if !here.found {
		return nil
	}
	air, isAll := airAround(&b.Grid.View, here.cell, mostShutIn)
	if !isAll || slices.ContainsFunc(b.Entities.All(), func(e *bot.Entity) bool { return e.IsPlayer() && air[e.Position().Cell()] }) {
		return nil
	}
	return digOut
}

func digOut(j *bot.Job) {
	defer j.Doing("dig a way out")()
	b := j.Bot
	start := lands(j)
	view, whyNotDig := b.Grid.Freeze(), diggableWalls(b)
	way := routine.Compute(j.Routine, func(ctx context.Context) []dugStep { return wayThroughWalls(ctx, view, start, whyNotDig) }).Result()
	if way == nil {
		j.Say("I am shut in by blocks that are not mine")
		routine.Fail(routine.Blocked, "there are blocks around me that are not mine")
	}
	shelterLog.Msg("dig a way out from %v to %v", start, way[len(way)-1].to)
	for _, step := range way {
		for _, cell := range step.dig {
			if len(b.Grid.At(cell).Collision) > 0 {
				digFromHere(j, cell, func() bool { return whyNotDig(&b.Grid.View, cell).isAllowed() })
			}
		}
		(&Trip{Goals: []geom.Cell{step.to}}).Go(j)
	}
}

func digFromHere(j *bot.Job, cell geom.Cell, mayGoOn func() bool) {
	b := j.Bot
	again(j, func() {
		standStill(j)
		chosen, ok := onBlock(cell)(&b.Grid.View, b.Body.Eyes())
		if !ok {
			routine.Fail(routine.Blocked, "I do not see the block at %v", cell)
		}
		dig(j, cell, chosen.point, mayGoOn)
	})
}

// diggableWalls are earth and stone and what the bot builds from, when nothing flows in or falls down behind them.
// The function says why it must not dig one.
func diggableWalls(b *bot.Bot) func(view *grid.View, cell geom.Cell) noDig {
	return func(view *grid.View, cell geom.Cell) noDig {
		name := view.At(cell).Name
		if !isEarthOrStone(name) && !isBuildingMaterial(name) && view.At(cell) != blocks.Unseen {
			return noDig{why: "this is not from nature, and the bot does not build with it", at: cell}
		}
		for _, way := range normals {
			if state := view.At(cell.Add(way)); state == blocks.Unknown {
				return noDig{why: "what is beside it has not come from the server", at: cell.Add(way)}
			} else if state.FluidAmount > 0 {
				return noDig{why: "this would flow in", at: cell.Add(way)}
			}
		}
		above := view.At(cell.Offset(0, 1, 0)).Name
		if above == "sand" || above == "red_sand" || above == "gravel" || strings.HasSuffix(above, "_powder") ||
			strings.HasSuffix(above, "anvil") {
			return noDig{why: "this would fall down", at: cell.Offset(0, 1, 0)}
		}
		return noDig{}
	}
}

// dugStep is to a cell beside, or one higher or lower there, and what the bot has to dig before it.
type dugStep struct {
	to  geom.Cell
	dig []geom.Cell
}

// wayThroughWalls is the cheapest one to a cell from which the bot gets on without digging. Nil when there is none.
func wayThroughWalls(ctx context.Context, view *grid.View, start geom.Cell, whyNotDig func(*grid.View, geom.Cell) noDig) (way []dugStep) {
	type reached struct {
		cost     int
		from     geom.Cell
		by       dugStep
		isClosed bool
	}
	notes, looked := newDigNotes(), 0
	inner, _ := airAround(view, start, mostShutIn)
	defer func() { notes.writeWayOut("a way through the walls", start, looked, len(inner), way) }()
	best := map[geom.Cell]*reached{start: {}}
	waiting := []geom.Cell{start} // sorted by the cost
	for ; len(waiting) > 0 && looked < mostDugCells && ctx.Err() == nil; looked++ {
		cell := waiting[0]
		waiting = waiting[1:]
		best[cell].isClosed = true
		if !inner[cell] {
			air, isAll := airAround(view, cell, mostShutIn)
			if !isAll {
				for at := cell; at != start; at = best[at].from {
					way = append(way, best[at].by)
				}
				slices.Reverse(way)
				return way
			}
			for c := range air {
				inner[c] = true
			}
		}
		for _, step := range dugSteps(view, cell, whyNotDig, notes) {
			cost := best[cell].cost + 1 + costOfDigging*len(step.dig)
			old := best[step.to]
			if old != nil && (old.isClosed || old.cost <= cost) {
				continue
			}
			if old != nil {
				waiting = slices.DeleteFunc(waiting, func(c geom.Cell) bool { return c == step.to })
			}
			best[step.to] = &reached{cost: cost, from: cell, by: step}
			at, _ := slices.BinarySearchFunc(waiting, cost+1, func(c geom.Cell, cost int) int { return cmp.Compare(best[c].cost, cost) })
			waiting = slices.Insert(waiting, at, step.to)
		}
	}
	return nil
}

func dugSteps(view *grid.View, cell geom.Cell, whyNotDig func(*grid.View, geom.Cell) noDig, notes *digNotes) (out []dugStep) {
	for _, side := range sidesOfCell {
		for _, up := range []int{0, 1, -1} {
			to := cell.Add(side).Offset(0, up, 0)
			way := []geom.Cell{to.Offset(0, 1, 0), to}
			switch up { // room to jump, or to come over the edge
			case 1:
				way = append([]geom.Cell{cell.Offset(0, 2, 0)}, way...)
			case -1:
				way = append([]geom.Cell{to.Offset(0, 2, 0)}, way...)
			}
			floor := view.At(to.Offset(0, -1, 0))
			step, why := dugStep{to: to}, noDig{}
			if floor != blocks.Unseen && (!floor.IsFull || floor.IsHarmful) {
				why = noDig{why: "this is no floor", at: to.Offset(0, -1, 0)}
			}
			for _, c := range way {
				state := view.At(c)
				if len(state.Collision) == 0 && !state.IsHarmful && state.FluidAmount == 0 {
					continue
				}
				if no := whyNotDig(view, c); !no.isAllowed() {
					why = no
					break
				}
				step.dig = append(step.dig, c)
			}
			if why.isAllowed() {
				out = append(out, step)
			} else {
				notes.add(view, cell, to, why)
			}
		}
	}
	return out
}
