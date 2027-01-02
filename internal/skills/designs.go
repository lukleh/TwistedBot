package skills

import (
	"cmp"
	"context"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// The buildings that the bot knows, and where they could stand. Another one is another function that makes a blueprint.

const (
	mostSiteCells = 300 // that the bot can get to and compares
	mostSiteWay   = 10  // blocks to a site
	mostSettled   = 60  // sites that it thinks through to the last block
	costOfBadSite = 100 // blocks to place, more than any site costs: who cannot work there waits for the whole night
)

// design is a building with its first cell here, that goes this way from there.
type design struct {
	make      func(cell, way geom.Cell) *blueprint
	turns     bool    // whether it is another one for each side of the world
	costOfWay float64 // to walk a block, in blocks to place

	// whyBad is what makes the site worth less than any other one. Nil when nothing does.
	whyBad func(view *grid.View, plan *blueprint) noDig
}

var (
	hutDesign  = design{make: hutPlan, costOfWay: 0.25}
	roomDesign = design{make: roomPlan, turns: true, costOfWay: 0.25}
	homeDesign = design{turns: true, costOfWay: 1, make: func(cell, way geom.Cell) *blueprint {
		return homePlan(home{Entrance: cell, Inwards: way})
	}}
)

// shell is a floor, walls two blocks high and a roof around the cells. There is nothing at the corners, no mob gets
// through there. The door takes the place of a part of the wall.
func shell(inside []geom.Cell, of *stuff, door *geom.Cell) (parts []part) {
	seen := map[geom.Cell]bool{}
	add := func(cell geom.Cell) {
		if !seen[cell] {
			seen[cell] = true
			parts = append(parts, part{cell: cell, of: of})
		}
	}
	for _, cell := range inside {
		add(cell.Offset(0, -1, 0))
		add(cell.Offset(0, 2, 0))
		for _, side := range sidesOfCell {
			beside := cell.Add(side)
			if slices.Contains(inside, beside) || door != nil && *door == beside {
				continue
			}
			add(beside)
			add(beside.Offset(0, 1, 0))
		}
	}
	return parts
}

// hutPlan is so close around the bot that there is room for nothing else.
func hutPlan(cell, _ geom.Cell) *blueprint {
	inside := []geom.Cell{cell}
	return &blueprint{name: "hut", inside: inside, parts: shell(inside, hutStuff, nil)}
}

// roomPlan is for the bot and its bed, which comes when the walls are there.
func roomPlan(cell, way geom.Cell) *blueprint {
	foot := cell.Add(way)
	inside := []geom.Cell{cell, foot, foot.Add(way)}
	parts := append(shell(inside, hutStuff, nil), part{cell: foot, of: bedStuff, facing: way, isInner: true})
	return &blueprint{name: "room", inside: inside, parts: parts}
}

// homePlan is a house of 3 x 4 cells with a door, light, a bed, a crafting table and a furnace. It has to give the same
// for the same home, because the bot remembers only that. The chest comes later, so it does not belong to it. The bed has
// its place from the beginning, but the house is good without it: there can be no sheep for hours.
func homePlan(h home) *blueprint {
	inside := make([]geom.Cell, 0, 12)
	for far := range 4 {
		for _, right := range []int{0, -1, 1} {
			inside = append(inside, h.at(right, far))
		}
	}
	door, front := h.door(), h.at(0, -2)
	outwards := geom.Cell{X: -h.Inwards.X, Z: -h.Inwards.Z}
	parts := append(shell(inside, homeStuff, &door),
		part{cell: door, of: doorStuff, facing: outwards},
		part{cell: h.table(), of: tableStuff, isInner: true},
		part{cell: h.furnace(), of: furnaceStuff, isInner: true},
		part{cell: h.bed(), of: bedStuff, facing: h.Inwards, isInner: true, isExtra: true},
		part{cell: h.at(-1, 0), of: torchStuff, isInner: true, isExtra: true},
		part{cell: h.at(-1, -2), of: torchStuff, isOutside: true, isExtra: true},
		part{cell: h.at(1, -2), of: torchStuff, isOutside: true, isExtra: true})
	return &blueprint{name: "home", inside: inside, parts: parts, front: &front}
}

// findSites are the best places near the bot, those that take the fewest blocks first, for example in a corner or
// beside a tree. Where the bot would have to stand on water it puts a floor.
func findSites(j *bot.Job, what design, most int) []*blueprint {
	defer j.Doing("look for a place to build")()
	start := lands(j)
	view, rules := j.Bot.Grid.Freeze(), rulesFor(j.Bot)
	return routine.Compute(j.Routine, func(ctx context.Context) []*blueprint {
		return what.sites(ctx, view, rules, start, most)
	}).Result()
}

func (d design) sites(ctx context.Context, view *grid.View, rules buildingRules, start geom.Cell, most int) (out []*blueprint) {
	type candidate struct {
		plan *blueprint
		cost float64
	}
	var found []candidate
	ways := sidesOfCell[:1]
	if d.turns {
		ways = sidesOfCell[:]
	}
	for place := range path.Flood(ctx, view, path.Query{Start: start, MaxCells: mostSiteCells, For: "a place to build"}).All() {
		distance := place.Cell.Distance(start)
		if !place.CanStand || distance > mostSiteWay {
			continue
		}
		for _, way := range ways {
			plan := d.make(place.Cell, way)
			if count, ok := plan.fits(view, rules); ok {
				cost := float64(count) + distance*d.costOfWay
				if d.whyBad != nil && !d.whyBad(view, plan).isAllowed() {
					cost += costOfBadSite
				}
				found = append(found, candidate{plan, cost})
			}
		}
	}
	slices.SortStableFunc(found, func(a, b candidate) int { return cmp.Compare(a.cost, b.cost) })
	for _, c := range found[:min(len(found), mostSettled)] {
		if len(out) == most || ctx.Err() != nil {
			break
		}
		if c.plan.settle(ctx, view, rules) == "" {
			out = append(out, c.plan)
		}
	}
	return out
}
