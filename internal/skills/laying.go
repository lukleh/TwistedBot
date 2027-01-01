package skills

import (
	"cmp"
	"slices"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Blocks that the bot places on its way: under its feet, or as the floor of the next cell. Here is what it takes for
// that, where it may, and how its hands do it. Where a way needs one is for the search.
//
// All of it was recorded on the official server, see tools/placing_reference: a click counts when the body is not in
// the new block at the last place that the bot has sent.

const (
	ticksToLay      = 16 // a bridge takes 16 for a block, a pillar 10
	ticksToGetAgain = 14 // a block that is spent has to be dug again somewhere
	mostRiseTicks   = 100
	mostLeanTicks   = 60
	leansOver       = 0.8  // blocks from the middle of the cell. Who sneaks stops by himself before he falls
	mostLaid        = 2000 // that it remembers
)

// layable are the blocks that the bot can use up for a way: earth and rubble in whole blocks, on which it does not slide.
var layable = func() map[string]bool {
	out := map[string]bool{}
	for i := range gamedata.Blocks {
		state := blocks.Of(gamedata.Blocks[i].FirstState)
		out[state.Name] = isRubble(state.Name) && state.IsFull && state.Friction <= ordinaryGround
	}
	return out
}()

var laidState = stateOf("dirt") // for the search one is like the others

// toLay are the names of what the bot has for that, what it needs the least first: earth, then stone, then cobblestone,
// from which it makes tools.
func toLay(b *bot.Bot) (names []string, count int) {
	for name, n := range b.Inventory.Counts() {
		if n > 0 && layable[name] {
			names, count = append(names, name), count+n
		}
	}
	worth := func(name string) int {
		switch name {
		case "dirt":
			return 0
		case "cobblestone", "cobbled_deepslate":
			return 2
		}
		return 1
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(cmp.Compare(worth(a), worth(b)), cmp.Compare(a, b)) })
	return names, count
}

// ---- where it may

// layer knows where the bot may place a block, as values for other threads.
type layer struct {
	*soil
	replaces replaceable
	things   map[geom.Cell]bool // such as its table
}

func layerOf(b *bot.Bot, t *trade) *layer {
	known, s := placesOf(b), *t.soil
	s.laid = known.laidIn(b.Dimension.Name) // with those since the trade began
	l := &layer{&s, t.replaces, map[geom.Cell]bool{}}
	for at, thing := range known.things {
		if thing.isOwn && at.Dimension == b.Dimension.Name {
			l.things[at.Cell] = true
		}
	}
	return l
}

// hasLaid is whether the block is one that the bot has placed on its ways.
func (s *soil) hasLaid(view *grid.View, cell geom.Cell) bool {
	return s.laid[cell] && (isRubble(view.At(cell).Name) || view.At(cell).Name == stairBlock)
}

// isBuilt is whether somebody else has placed the block. It can only tell that of one that is not there by nature.
func (l *layer) isBuilt(view *grid.View, cell geom.Cell) bool {
	state := view.At(cell)
	return !state.IsAir && !l.isByNature(state) && !isEarthOrStone(state.Name) && !l.hasLaid(view, cell) &&
		!(l.things[cell] && kindOf(state) != "")
}

// isBesideBuilt is whether something that somebody has built is right beside the block, also at a corner. A torch or a rail
// counts for who digs under it, but not for a block that is placed beside it.
func (l *layer) isBesideBuilt(view *grid.View, cell geom.Cell, onlySolid bool) bool {
	for x := -1; x <= 1; x++ {
		for y := -1; y <= 1; y++ {
			for z := -1; z <= 1; z++ {
				beside := cell.Offset(x, y, z)
				if l.isBuilt(view, beside) && (!onlySolid || len(view.At(beside).Collision) > 0) {
					return true
				}
			}
		}
	}
	return false
}

// mayLay a block there: into air, water and grass, and never where it touches what somebody has built, also over a
// corner.
func (l *layer) mayLay(view *grid.View, cell geom.Cell) bool {
	return l.replaces.isFor(view.At(cell), "") && !l.hanging[cell] && !l.isBesideBuilt(view, cell, true)
}

// hasLaid remembers the block, so that the bot does not take it for one of a player. Also over a restart.
func (p *places) hasLaid(b *bot.Bot, cell geom.Cell) {
	p.laid = withCell(p.laid, b.Dimension.Name, cell)
}

func (p *places) laidIn(dimension string) map[geom.Cell]bool { return cellsOf(p.laid[dimension]) }

// withCell is the same list with one more, and without the oldest when there are too many.
func withCell(all map[string][]geom.Cell, dimension string, cell geom.Cell) map[string][]geom.Cell {
	if all == nil {
		all = map[string][]geom.Cell{}
	}
	if slices.Contains(all[dimension], cell) {
		return all
	}
	all[dimension] = append(all[dimension], cell)
	if n := len(all[dimension]); n > mostLaid {
		all[dimension] = slices.Clone(all[dimension][n-mostLaid:])
	}
	return all
}

func cellsOf(cells []geom.Cell) map[geom.Cell]bool {
	out := make(map[geom.Cell]bool, len(cells))
	for _, cell := range cells {
		out[cell] = true
	}
	return out
}

// ---- the hands

// lay a block at the cell, on the way from one cell to the next: under the feet, or as the floor of the next one.
func lay(j *bot.Job, hands func() *path.Hands, from, to, cell geom.Cell) {
	defer j.Doing("place a block at %v", cell)()
	described(j, "place", cell, "", func() { layOne(j, hands, from, to, cell) })
}

func layOne(j *bot.Job, hands func() *path.Hands, from, to, cell geom.Cell) {
	b := j.Bot
	view := &b.Grid.View
	replaces := replaceableBlocks(b)
	for range buildAttempts {
		if view.At(cell).IsFull {
			return
		}
		names, _ := toLay(b)
		if len(names) == 0 {
			routine.Fail(routine.Missing, "I have no blocks for my way")
		}
		item := names[0]
		hold(j, item)
		look := toPlace(cell, item, replaces)
		find := func(view *grid.View, eyes geom.Vec) (touch, bool) {
			if held := b.Inventory.Held(); held.IsEmpty() || held.Name() != item {
				return touch{}, false
			}
			return look(view, eyes)
		}
		mayLay := func() {
			if h := hands(); h.MayPut == nil || !h.MayPut(view, cell) {
				routine.Fail(routine.Blocked, "I must not place a block at %v", cell)
			}
		}
		mayLay()
		if path.IsRise(from, to) {
			settle(j, from)
			clickInTheJump(j, from, cell, find, mayLay)
		} else {
			standStill(j)
			clickOverTheEdge(j, from, to, cell, find, mayLay)
		}
		if view.At(cell).IsFull {
			return
		}
		usingLog.Msg("the block at %v is not there", cell)
		j.Wait(pauseTicks)
	}
	routine.Fail(routine.Refused, "the server did not let me place a block at %v", cell)
}

// clickInTheJump when the feet are over the cell. In water it takes several ticks until they are.
func clickInTheJump(j *bot.Job, from, cell geom.Cell, find finder, mayLay func()) {
	b := j.Bot
	var aimed *touch
	for range mostRiseTicks {
		now, ok := find(&b.Grid.View, b.Body.Eyes())
		isClear := !b.Body.Box().Collides(geom.CellBox(cell))
		if ok && isClear && aimed != nil && aimed.cell == now.cell && aimed.face == now.face {
			mayLay()
			sendClick(j, now, cell, func() physics.Keys { return b.Body.Hold(&b.Grid.View) })
			return
		}
		aimed = nil
		if ok {
			b.LookAt(now.point)
			aimed = &now
		}
		at := middle(from)
		b.Press(physics.Keys{Jump: true, Direction: b.Body.SteerTo(&b.Grid.View, at.X, at.Z, false)})
		j.Tick() // the server has to know where the bot looks
	}
	routine.Fail(routine.Blocked, "I do not get over %v", cell)
}

// clickOverTheEdge sneaks towards the next cell until the side to click on is in sight. A step beside the bot it sees
// at once.
func clickOverTheEdge(j *bot.Job, from, to, cell geom.Cell, find finder, mayLay func()) {
	b := j.Bot
	start, side := middle(from), to.Sub(from)
	over := start.Offset(float64(side.X)*leansOver, 0, float64(side.Z)*leansOver)
	var aimed *touch
	for range mostLeanTicks {
		now, ok := find(&b.Grid.View, b.Body.Eyes())
		keys, isClear := physics.Keys{Sneak: true}, !b.Body.Box().Collides(geom.CellBox(cell))
		if ok && isClear && aimed != nil && aimed.cell == now.cell && aimed.face == now.face {
			mayLay()
			sendClick(j, now, cell, func() physics.Keys { return keys })
			return
		}
		aimed = nil
		switch {
		case !isClear:
			keys.Direction = b.Body.SteerTo(&b.Grid.View, start.X, start.Z, false)
		case ok:
			b.LookAt(now.point)
			aimed = &now
		default:
			keys.Direction = b.Body.SteerTo(&b.Grid.View, over.X, over.Z, false)
		}
		b.Press(keys)
		j.Tick()
	}
	routine.Fail(routine.Blocked, "I do not see where to place the block at %v", cell)
}

// sendClick and wait with these keys until the server has answered. The bot remembers the block also when it is
// interrupted before that.
func sendClick(j *bot.Job, at touch, cell geom.Cell, keys func() physics.Keys) {
	b := j.Bot
	b.LookAt(at.point)
	number := b.NextSequence()
	b.Game.UseItemOn(at.cell, at.face, at.point.Sub(at.cell.Vec()), number)
	b.Game.Punch()
	placesOf(b).hasLaid(b, cell)
	for range mostAnswerTicks {
		if b.Acknowledged >= number {
			return
		}
		b.Press(keys())
		j.Tick()
	}
	routine.Fail(routine.Refused, "the server does not answer")
}
