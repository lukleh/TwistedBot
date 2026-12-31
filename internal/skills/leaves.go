package skills

import (
	"cmp"
	"container/heap"
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Getting out of a tree. The bot can be on the leaves or in them, and then there may be no way for it any more. It cuts
// one through the leaves, but not through those that a player has placed, or that hold something.
//
// The leaves go away when the trunk is cut. Then it can stand on the rest of the trunk, too high to jump down, and cuts
// that below itself.
//
// When it lives alone it also digs itself out of a pit, through earth and stone as they are in nature. And when there is
// no other way it jumps down from where it gets hurt, as from the rest of a trunk that is cut away below.
//
// A trip does this by itself when it has found no way.

var leavesLog = logbook.Log("LEAVES")

const (
	mostPocket      = 300  // cells; who can get to more is not caught
	mostPassed      = 2000 // cells through which it looks for a way out
	passedForEach   = 40   // the same for each cell of a large place: the way out can begin at every side of it
	costOfCutting   = 3    // steps, for each block
	costInPocket    = 0.1  // of a step where it can walk now, so that it looks from all places in a long tunnel
	mostCuts        = 40
	costOfHurt      = 50 // steps, for each point of health
	mostFallTicks   = 40
	caughtAnewTicks = 200 // until it tries again to get out from the same cell
)

// earthNames are what the bot digs through. Sand and gravel would fall on it, and ice turns into water.
var earthNames = func() map[string]bool {
	out := map[string]bool{}
	for _, name := range []string{"dirt", "grass_block", "coarse_dirt", "podzol", "rooted_dirt", "mud", "clay", "moss_block",
		"snow_block", "stone", "granite", "diorite", "andesite", "tuff", "calcite", "dripstone_block", "sandstone",
		"red_sandstone", "deepslate", "mycelium", "packed_ice", "blue_ice", "smooth_basalt", "terracotta",
		"white_terracotta", "orange_terracotta", "yellow_terracotta", "red_terracotta", "brown_terracotta",
		"light_gray_terracotta", "netherrack", "basalt", "blackstone", "crimson_nylium", "warped_nylium", "soul_soil",
		"end_stone"} {
		out[name] = true
	}
	return out
}()

var fallingEnds = []string{"sand", "gravel", "_powder", "anvil"}

// isEarth is whether the block is as it is in nature, and nothing comes in or falls down when it is gone.
func isEarth(view *grid.View, cell geom.Cell) bool { return whyNoEarth(view, cell).isAllowed() }

func whyNoEarth(view *grid.View, cell geom.Cell) noDig {
	if !earthNames[view.At(cell).Name] {
		return noDig{why: "the bot does not dig through this", at: cell}
	}
	if above := cell.Offset(0, 1, 0); endsWithAny(view.At(above).Name, fallingEnds) {
		return noDig{why: "this would fall down", at: above}
	}
	for _, side := range normals {
		if state := view.At(cell.Add(side)); state == blocks.Unknown {
			return noDig{why: "what is beside it has not come from the server", at: cell.Add(side)}
		} else if state.FluidAmount > 0 {
			return noDig{why: "this would flow in", at: cell.Add(side)}
		}
	}
	return noDig{}
}

// digger knows through what the bot may get out, as values for other threads.
type digger struct {
	logs    grid.Places[int] // of trees
	hanging []hanging
	isAlone bool
	hurts   int // points of health that a fall may cost

	notes *digNotes // of wayOut, nil when there is no debug log
}

func newDigger(b *bot.Bot) digger {
	return digger{logs: knownLogs(b), hanging: hangingAround(b), isAlone: isAlone(b)}
}

func (d digger) canCut(view *grid.View, cell geom.Cell) bool {
	return d.whyNotCut(view, cell).isAllowed()
}

func (d digger) whyNotCut(view *grid.View, cell geom.Cell) noDig {
	state := view.At(cell)
	if log, isLog := d.logs[cell]; !isGrownLeaf(state) && !(isLog && log == state.ID) && !(d.isAlone && state == blocks.Unseen) {
		if !d.isAlone {
			return noDig{why: "it cuts only leaves and trees that it knows while it has an order", at: cell}
		}
		if no := whyNoEarth(view, cell); !no.isAllowed() {
			return no
		}
	}
	if isHeldBy(view, d.hanging, cell) {
		return noDig{why: "something hangs on it", at: cell}
	}
	return noDig{}
}

func (d digger) canPass(view *grid.View, cell geom.Cell) bool {
	return d.whyNotPass(view, cell).isAllowed()
}

func (d digger) whyNotPass(view *grid.View, cell geom.Cell) noDig {
	state := view.At(cell)
	if len(state.Collision) > 0 {
		return d.whyNotCut(view, cell)
	}
	if state.IsHarmful || state.FluidAmount > 0 {
		return noDig{why: "this hurts or flows, or it has not seen it", at: cell}
	}
	return noDig{}
}

// cutStep is a step to the cell, with what has to be cut before it.
type cutStep struct {
	cell   geom.Cell
	blocks []geom.Cell
	hurt   int // points of health
}

// stepsFrom the cell: to the four sides, also up a block, and down through what is under the bot.
func (d digger) stepsFrom(view *grid.View, cell geom.Cell) (out []cutStep) {
	for _, side := range sidesOfCell {
		for up := 1; up >= 0; up-- {
			beside := cell.Offset(side.X, up, side.Z)
			way := []geom.Cell{beside.Offset(0, 1, 0), beside}
			if up > 0 { // to jump
				way = append(way, cell.Offset(0, 2, 0))
			}
			no := noDig{}
			for i := 0; i < len(way) && no.isAllowed(); i++ {
				no = d.whyNotPass(view, way[i])
			}
			if !no.isAllowed() {
				d.notes.add(view, cell, beside, no)
				continue
			}
			way = slices.DeleteFunc(way, func(c geom.Cell) bool { return len(view.At(c).Collision) == 0 })
			if landing, ok := d.fall(view, beside, (path.MaxFall+d.hurts)*(1-up)); ok {
				out = append(out, cutStep{landing, way, hurtOf(cell, landing)})
			} else {
				d.notes.add(view, cell, beside, noDig{why: noLanding, at: landing.Offset(0, -1, 0)})
			}
		}
	}
	under := cell.Offset(0, -1, 0)
	if no := d.whyNotCut(view, under); !no.isAllowed() {
		d.notes.add(view, cell, under, no)
	} else if landing, ok := d.fall(view, under, path.MaxFall+d.hurts-1); ok {
		out = append(out, cutStep{landing, []geom.Cell{under}, hurtOf(cell, landing)})
	} else {
		d.notes.add(view, cell, under, noDig{why: noLanding, at: landing.Offset(0, -1, 0)})
	}
	return out
}

const noLanding = "nothing below to stand on, or it is too deep"

// hurtOf a fall: one point for each block after the third. [LivingEntity.calculateFallDamage]
func hurtOf(from, landing geom.Cell) int { return max(0, from.Y-landing.Y-path.MaxFall) }

// fall is where the bot lands when it comes to the cell. Other leaves hold it. A fence is too high to jump on it.
func (d digger) fall(view *grid.View, cell geom.Cell, most int) (landing geom.Cell, ok bool) {
	for depth := 0; depth <= most; depth++ {
		landing = cell.Offset(0, -depth, 0)
		if !d.canPass(view, landing) {
			break
		}
		if floor := view.At(landing.Offset(0, -1, 0)); len(floor.Collision) > 0 {
			return landing, d.isAlone && floor == blocks.Unseen || !floor.IsHarmful && floor.Height <= 1
		}
	}
	return landing, false
}

// passage is a place in the search for a way out.
type passage struct {
	cell  geom.Cell
	cost  float64
	order int
}

type passages []passage

func (p passages) Len() int      { return len(p) }
func (p passages) Swap(i, k int) { p[i], p[k] = p[k], p[i] }
func (p passages) Less(i, k int) bool {
	return cmp.Or(cmp.Compare(p[i].cost, p[k].cost), p[i].order-p[k].order) < 0
}
func (p *passages) Push(one any) { *p = append(*p, one.(passage)) }
func (p *passages) Pop() any {
	last := (*p)[len(*p)-1]
	*p = (*p)[:len(*p)-1]
	return last
}

// wayOut has the steps with the blocks to cut before each. It ends where the bot can go on without cutting. IsCaught is
// false when the bot can get from the start to so many cells that it is no small place.
func (d digger) wayOut(ctx context.Context, view *grid.View, start geom.Cell, size int) (way []cutStep, isCaught bool) {
	pocketOf := func(cell geom.Cell) *path.Reach {
		return path.Flood(ctx, view, path.Query{Start: cell, MaxCells: size, For: "whether the bot is caught"})
	}
	pocket := pocketOf(start)
	if pocket.Len() >= size {
		return nil, false
	}
	small := map[geom.Cell]bool{}
	add := func(reach *path.Reach) {
		for _, cell := range reach.Cells() {
			small[cell] = true
		}
	}
	add(pocket)
	d.notes = newDigNotes()
	closed := map[geom.Cell]bool{}
	defer func() {
		var steps []dugStep
		for _, step := range way {
			steps = append(steps, dugStep{step.cell, step.blocks})
		}
		d.notes.writeWayOut("a way out of the pit or the tree", start, len(closed), pocket.Len(), steps)
	}()
	type arrival struct {
		from   geom.Cell
		blocks []geom.Cell
		cost   float64
	}
	known := map[geom.Cell]arrival{start: {}}
	waiting := &passages{{cell: start}}
	for order := 1; waiting.Len() > 0 && len(closed) < max(mostPassed, passedForEach*pocket.Len()) && ctx.Err() == nil; {
		here := heap.Pop(waiting).(passage)
		if closed[here.cell] {
			continue
		}
		closed[here.cell] = true
		if !small[here.cell] {
			reach := pocketOf(here.cell)
			if reach.Len() >= size {
				for cell := here.cell; cell != start; cell = known[cell].from {
					way = append(way, cutStep{cell: cell, blocks: known[cell].blocks})
				}
				slices.Reverse(way)
				return way, true
			}
			add(reach)
		}
		for _, step := range d.stepsFrom(view, here.cell) {
			cost := here.cost + 1 + costOfCutting*float64(len(step.blocks)) + costOfHurt*float64(step.hurt)
			if small[step.cell] && len(step.blocks) == 0 && step.hurt == 0 {
				cost = here.cost + costInPocket
			}
			if before, ok := known[step.cell]; !ok || cost < before.cost {
				known[step.cell] = arrival{here.cell, step.blocks, cost}
				heap.Push(waiting, passage{step.cell, cost, order})
				order++
			}
		}
	}
	return nil, true
}

// ---- doing it

// caughtAt is where the bot has not got out, so that it does not look for a way out before each trip.
type caughtAt struct {
	cell  geom.Cell
	until int
}

// getOut when the bot is caught in a small place. It returns whether it is somewhere else now.
func getOut(j *bot.Job) bool { return getOutOf(j, mostPocket) }

// getOutOf a place with fewer cells than that, to where there are at least as many.
func getOutOf(j *bot.Job, size int) bool {
	b, start := j.Bot, standsOn(j.Bot)
	last := bot.State[caughtAt](b)
	if !start.found || last.cell == start.cell && b.Ticks < last.until {
		return false
	}
	defer j.Doing("get out of %v", start.cell)()
	d, view := newDigger(b), b.Grid.Freeze()
	d.logs = maps.Clone(d.logs)
	most := 0
	if isAlone(b) {
		most = int(healthOf(b) / 2)
	}
	type result struct {
		way      []cutStep
		isCaught bool
	}
	found := routine.Compute(j.Routine, func(ctx context.Context) result {
		way, isCaught := d.wayOut(ctx, view, start.cell, size)
		if isCaught && len(way) == 0 && most > 0 {
			d.hurts = most
			way, isCaught = d.wayOut(ctx, view, start.cell, size)
		}
		return result{way, isCaught}
	}).Result()
	if !found.isCaught {
		return false
	}
	failed := routine.Try(func() {
		if len(found.way) == 0 {
			routine.Fail(routine.NoPath, "I cannot get out of here")
		}
		leavesLog.Msg("cut a way through the %s from %v to %v", whatIsCut(view, found.way), start.cell,
			found.way[len(found.way)-1].cell)
		for _, step := range found.way {
			for _, cell := range step.blocks {
				cutThrough(j, cell)
			}
			stepTo(j, step.cell)
		}
	})
	if failed != nil {
		leavesLog.Msg("%s", failed.Detail)
	}
	if here := standsOn(b); here == start {
		*last = caughtAt{start.cell, b.Ticks + caughtAnewTicks}
		return false
	}
	return true
}

func whatIsCut(view *grid.View, way []cutStep) string {
	var kinds []string
	for _, step := range way {
		for _, cell := range step.blocks {
			kind := "tree"
			if isGrownLeaf(view.At(cell)) {
				kind = "leaves"
			} else if isEarth(view, cell) {
				kind = "ground"
			}
			kinds = append(kinds, kind)
		}
	}
	slices.Sort(kinds)
	return strings.Join(slices.Compact(kinds), " and ")
}

// cutThrough the block, with what is before it.
func cutThrough(j *bot.Job, cell geom.Cell) {
	b := j.Bot
	view := &b.Grid.View
	mayCut := func(cell geom.Cell) bool { return newDigger(b).canCut(view, cell) }
	for range mostCuts {
		standStill(j)
		if len(view.At(cell).Collision) == 0 || !mayCut(cell) {
			return
		}
		hit, point, ok := aimAt(view, b.Body.Eyes(), cell, func(block grid.Block) bool { return mayCut(block.Cell) })
		if !ok {
			routine.Fail(routine.Blocked, "I cannot cut the block at %v", cell)
		}
		failed := routine.Try(func() { dig(j, hit.Cell, point, func() bool { return mayCut(hit.Cell) }) })
		switch {
		case failed == nil:
			if hit.Cell == cell {
				return
			}
		case failed.Reason != routine.Moved:
			panic(failed)
		default:
			leavesLog.Msg("%s", failed.Detail) // leaves also go away on their own
			j.Tick()
		}
	}
}

func stepTo(j *bot.Job, cell geom.Cell) {
	b := j.Bot
	if here := standsOn(b); here.found && hurtOf(here.cell, cell) > 0 && (here.cell.X != cell.X || here.cell.Z != cell.Z) {
		leavesLog.Msg("jump down from %v to %v", here.cell, cell)
		for range mostStepTicks { // no step of a way goes so far down
			if here := standsOn(b); here.found && here.cell == cell {
				return
			}
			at := cell.Vec().Offset(0.5, 0, 0.5)
			b.Press(physics.Keys{Direction: b.Body.SteerTo(&b.Grid.View, at.X, at.Z, false)})
			j.Tick()
		}
	} else if here.found && here.cell != cell {
		(&Trip{}).step(j, stride{from: here.cell, to: cell, ahead: cell})
	}
	j.Until(func() bool { return standsOn(b).found }, mostFallTicks, routine.Moved, "in the air")
}
