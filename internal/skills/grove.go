package skills

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Trees near the home, so that the wood there does not run out. The bot takes the saplings that lie near when it cuts trees,
// and plants them when it is around its home. It waits for neither. What has grown it cuts like any other tree, and then that
// place is as good for a new one as it was before. So it does not remember the places, only which saplings are its own, with
// the other blocks that it has made.
//
// The rules are those of SaplingBlock and TreeGrower of the official game: a sapling grows in light of 9 or more, in two
// steps, each on one of 7 random ticks. That is 19,000 ticks on average. Measured with 5 blocks between them: of 48 of each
// kind nearly all grow, and give 4 to 7 logs, four saplings of a dark oak 14.

const (
	enoughTrees   = 12 // near the home, also those that were there before. It is the stock of wood twice, and some still grow
	treesApart    = 5  // blocks from one to the next, so that they do not grow into each other
	besideTree    = 4  // blocks around it where nobody may have built anything
	besideHome    = 4  // the same for its home and the ground before the door
	heightForTree = 12
	mostSaplings  = 16 // that it carries
	treeTicks     = 40 // to plant one sapling. 11 of them took 490
	worthOfTree   = 200
	saplingWay    = 8 // blocks of a way that one is worth: there, back, and to plant it
	cellsToDrop   = 1500
	mostOfTree    = 40 // logs of one that it has planted
)

// isSapling is whether a tree grows of it on earth. Propagules need mud, and hang on the roots of their own tree.
func isSapling(name string) bool {
	return strings.HasSuffix(name, "_sapling") && !strings.HasPrefix(name, "potted_")
}

// needsFour is whether one alone never grows. Others can be four too, but those trees are too high to cut.
func needsFour(sapling string) bool {
	return sapling == "dark_oak_sapling" || sapling == "pale_oak_sapling"
}

// forTrees is what the planner knows about it.
type forTrees struct {
	count    int // trees that it can plant now
	saplings int
	way      int // ticks
	lying    bool
}

// newTree is one to plant: the earth for each of its saplings.
type newTree struct {
	sapling string
	earth   []geom.Cell
}

// grove is where the next ones can be, as the bot has found it out.
type grove struct {
	next   []newTree
	looked int // tick
	from   geom.Cell
	has    string // saplings
}

// saplingsOf the bot, by the name.
func saplingsOf(b *bot.Bot) (names []string, counts map[string]int) {
	counts = b.Inventory.Counts()
	for name, count := range counts {
		if isSapling(name) && count > 0 {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, counts
}

// treesNear the home that the bot can plant with what it has. It looks only now and then.
func treesNear(b *bot.Bot, h home) (f forTrees) {
	names, counts := saplingsOf(b)
	if len(names) == 0 {
		return f
	}
	has := ""
	for _, name := range names {
		has += fmt.Sprintf("%s %d ", name, counts[name])
	}
	g := bot.State[grove](b)
	if g.looked == 0 || g.from != h.Entrance || g.has != has || b.Ticks-g.looked >= siteTicks {
		g.looked, g.from, g.has = max(1, b.Ticks), h.Entrance, has
		g.next = placesForTrees(b, h, names, counts)
	}
	for i, t := range g.next {
		f.saplings += len(t.earth)
		if way := ticksToWalk(b, t.earth[0]); i == 0 || way < f.way {
			f.way = way
		}
	}
	f.count = len(g.next)
	return f
}

// ---- where

// treeLand is what is around the home, as it is for a tree.
type treeLand struct {
	*siteMap
	view  *grid.View
	space *path.Space
	home  home
	layer *layer
	field *ownField // or where one could be
	bases []geom.Cell
}

// cellAt the column, on the earth.
func (l *treeLand) cellAt(x, z int) geom.Cell {
	return geom.Cell{X: l.home.Entrance.X + x - siteReach, Y: l.earth[x][z], Z: l.home.Entrance.Z + z - siteReach}
}

func landAround(b *bot.Bot, h home) (l *treeLand, standing int) {
	view := &b.Grid.View
	l = &treeLand{view: view, space: path.NewSpace(view), home: h, layer: layerOf(b, tradeOf(b)), field: placesOf(b).field}
	l.siteMap = mapAround(l.layer, view, h)
	if s := bot.State[sites](b); l.field == nil {
		if l.field = s.best; l.field == nil {
			l.field = s.later
		}
	}
	var trees []geom.Cell
	for x := range siteSize {
		for z := range siteSize {
			for y := upOrDown + 1; y >= -upOrDown; y-- {
				cell := h.Entrance.Offset(x-siteReach, y, z-siteReach)
				state, below := view.At(cell), view.At(cell.Offset(0, -1, 0))
				if !isSapling(state.Name) && !(isPlainLog(state.Name) && below.IsFull && !isPlainLog(below.Name)) {
					continue
				}
				l.bases = append(l.bases, cell)
				if isSapling(state.Name) {
					l.isTaken[x][z] = false // for the field it is
				} else if !isUnderLeaves(view, cell) {
					continue
				}
				if !slices.ContainsFunc(trees, func(t geom.Cell) bool { return t.Distance(cell) < 2 }) { // of four it is one
					trees = append(trees, cell)
				}
			}
		}
	}
	return l, len(trees)
}

// isUnderLeaves is whether leaves have grown where the trunk ends. A post has none.
func isUnderLeaves(view *grid.View, cell geom.Cell) (is bool) {
	for isPlainLog(view.At(cell).Name) {
		cell.Y++
	}
	eachAround(cell, 1, func(near geom.Cell) bool {
		is = isGrownLeaf(view.At(near))
		return !is
	})
	return is || isGrownLeaf(view.At(cell))
}

// placesForTrees as near to the home as they can be, for as many as are missing.
func placesForTrees(b *bot.Bot, h home, names []string, counts map[string]int) (next []newTree) {
	l, standing := landAround(b, h)
	var columns [][2]int
	for x := siteReach - fieldWay; x <= siteReach+fieldWay; x++ {
		for z := siteReach - fieldWay; z <= siteReach+fieldWay; z++ {
			if l.earth[x][z] != noEarth {
				columns = append(columns, [2]int{x, z})
			}
		}
	}
	slices.SortStableFunc(columns, func(a, c [2]int) int {
		return cmp.Compare(l.cellAt(a[0], a[1]).Distance(h.Entrance), l.cellAt(c[0], c[1]).Distance(h.Entrance))
	})
	for _, name := range names {
		left, size := counts[name], 1
		if needsFour(name) {
			size = 2
			if rest := l.restOfFour(name, placesOf(b).madeIn(b.Dimension.Name)); len(rest) > 0 && len(rest) <= left {
				next = append(next, newTree{name, rest})
				left -= len(rest)
			}
		}
		for _, at := range columns {
			if left < size*size || standing+len(next) >= enoughTrees {
				break
			}
			if earth := l.squareAt(at[0], at[1], size); l.isGood(earth) {
				next = append(next, newTree{name, earth})
				left -= len(earth)
				for _, cell := range earth {
					l.bases = append(l.bases, cell.Offset(0, 1, 0))
				}
			}
		}
	}
	return next
}

// squareAt is the earth there, nil when it is not level.
func (l *treeLand) squareAt(x, z, size int) (earth []geom.Cell) {
	for dx := range size {
		for dz := range size {
			if l.earth[x+dx][z+dz] != l.earth[x][z] {
				return nil
			}
			earth = append(earth, l.cellAt(x+dx, z+dz))
		}
	}
	return earth
}

// isGood is whether a tree can grow on that earth, in nobody's way. The bot can go around it on all sides: so it is in no way
// of the bot either, and is cut easily.
func (l *treeLand) isGood(earth []geom.Cell) bool {
	if len(earth) == 0 || slices.ContainsFunc(earth, func(cell geom.Cell) bool {
		return !slices.Contains([]string{"grass_block", "dirt"}, l.view.At(cell).Name) || l.isNearOthers(cell)
	}) {
		return false
	}
	for _, cell := range earth {
		isOpen := true
		eachAround(geom.Cell{X: cell.X, Z: cell.Z}, 1, func(side geom.Cell) bool {
			if side.Y == 0 && !slices.Contains(earth, geom.Cell{X: side.X, Y: cell.Y, Z: side.Z}) {
				isOpen = slices.ContainsFunc([]int{1, 2, 0}, func(up int) bool {
					return l.space.At(geom.Cell{X: side.X, Y: cell.Y + up, Z: side.Z}).IsReachable()
				})
			}
			return isOpen
		})
		if !isOpen || !l.hasRoomAbove(cell) || isUnderGround(l.view, cell.Offset(0, 1, 0)) {
			return false
		}
	}
	return true
}

func (l *treeLand) isNearOthers(earth geom.Cell) bool {
	x, z := earth.X-l.home.Entrance.X+siteReach, earth.Z-l.home.Entrance.Z+siteReach
	for dx := -besideTree; dx <= besideTree; dx++ {
		for dz := -besideTree; dz <= besideTree; dz++ {
			at := geom.Cell{X: earth.X + dx, Y: l.home.Entrance.Y, Z: earth.Z + dz}
			if l.isTaken[x+dx][z+dz] || max(abs(dx), abs(dz)) <= besideHome && l.home.isPartOf(at) {
				return true
			}
		}
	}
	isNear := func(c geom.Cell, most int) bool { return max(abs(c.X-earth.X), abs(c.Z-earth.Z)) < most }
	return l.field != nil && isNear(l.field.water, wetted+besideTree) ||
		slices.ContainsFunc(l.bases, func(c geom.Cell) bool { return isNear(c, treesApart) })
}

// hasRoomAbove is whether nothing is in the way of its trunk and its leaves. Other leaves are not.
func (l *treeLand) hasRoomAbove(earth geom.Cell) bool {
	for up := 1; up <= heightForTree; up++ {
		wide := min(up-1, 2)
		for dx := -wide; dx <= wide; dx++ {
			for dz := -wide; dz <= wide; dz++ {
				state := l.view.At(earth.Offset(dx, up, dz))
				if !isGrownLeaf(state) && (!l.layer.replaces.isFor(state, "") || state.FluidAmount > 0) {
					return false
				}
			}
		}
	}
	return true
}

// restOfFour is what is missing of four that the bot has begun to plant, or they would never grow.
func (l *treeLand) restOfFour(name string, made map[geom.Cell]string) []geom.Cell {
	isOwn := func(cell geom.Cell) bool { return made[cell] == name && l.view.At(cell).Name == name }
	for _, base := range l.bases {
		if !isOwn(base) {
			continue
		}
		together := 1
		eachAround(base, 1, func(near geom.Cell) bool {
			if isOwn(near) {
				together++
			}
			return true
		})
		for _, corner := range []geom.Cell{{}, {X: -1}, {Z: -1}, {X: -1, Z: -1}} {
			var rest []geom.Cell
			isWhole := true
			for _, side := range []geom.Cell{{}, {X: 1}, {Z: 1}, {X: 1, Z: 1}} {
				cell := base.Add(corner).Add(side)
				if earth := cell.Offset(0, -1, 0); !isOwn(cell) {
					rest = append(rest, earth)
					isWhole = isWhole && isTillable(l.view.At(earth)) && isOpenAbove(l.view, earth, l.layer.replaces)
				}
			}
			if isWhole && len(rest) > 0 && len(rest)+together == 4 {
				return rest
			}
		}
	}
	return nil
}

// ---- for the planner

// saplingGoal comes before the bot goes away from where it has cut trees.
func saplingGoal(p *plan.Planner[facts]) {
	p.Goal("saplings", func(f facts) []plan.Way {
		if !f.trees.lying || f.isShortOfFood() {
			return isReached
		}
		return []plan.Way{{simpleStep("take saplings", 2*saplingWay*ticksForBlock, takeSaplings)}}
	})
}

// treeGoal is only for when the bot is around its home.
func treeGoal(f facts) []plan.Way {
	ticks := f.trees.saplings * treeTicks
	if f.trees.count == 0 || !f.isAroundHome() || f.isShortOfFood() || f.trees.count*worthOfTree < ticks+2*f.trees.way {
		return isReached
	}
	return []plan.Way{{simpleStep("plant trees", ticks+f.trees.way, plantTrees)}}
}

// ---- the work

// plantTrees with the saplings that the bot has.
func plantTrees(j *bot.Job) {
	defer j.Doing("plant trees")()
	b := j.Bot
	mine, ok := homeOf(b)
	if !ok {
		routine.Fail(routine.NotFound, "I have no home")
	}
	g := bot.State[grove](b)
	g.looked = 0 // somebody can have built there meanwhile
	treesNear(b, mine)
	next := g.next
	if len(next) == 0 {
		routine.Fail(routine.NotFound, "there is no place for a tree")
	}
	defer func() { placesOf(b).isToSave, g.looked = true, 0 }()
	if at := next[0].earth[0]; at.Vec().Distance(b.Body.Position) > nearWay {
		goFar(j, at)
	}
	var done []string
	for _, t := range next {
		failed := eachNear(j, t.earth, func(earth geom.Cell) {
			above := earth.Offset(0, 1, 0)
			if !b.Grid.At(above).IsAir {
				snap(j, above)
			}
			useOn(j, itemNamed(t.sapling), earth, protocol.Up, nil, false,
				becomes(above, func(s *blocks.State) bool { return s.Name == t.sapling })).orFail(t.sapling, earth)
			placesOf(b).hasMade(b, above)
		})
		if len(failed) == 0 {
			done = append(done, fmt.Sprintf("%s at %v", t.sapling, t.earth[0].Offset(0, 1, 0)))
		}
	}
	if len(done) == 0 {
		routine.Fail(routine.Refused, "I could plant no tree")
	}
	growingLog.Msg("planted %d trees near my home: %s", len(done), strings.Join(done, ", "))
}

// lyingSaplings near the bot that it has use and room for. Those that it cannot get to it has given up.
func lyingSaplings(b *bot.Bot) []*bot.Entity {
	w := wanted{name: "saplings", where: "trees", isItem: func(s protocol.Stack) bool { return !s.IsEmpty() && isSapling(s.Name()) }}
	free := 0
	for _, stack := range b.Inventory.Slots[bot.MainSlot:bot.OffhandSlot] {
		if stack.IsEmpty() {
			free++
		}
	}
	if !isAlone(b) || free < freeForStock || w.held(b) >= mostSaplings {
		return nil
	}
	drops, _, _ := w.drops(b)
	return slices.DeleteFunc(drops, func(e *bot.Entity) bool { return e.Position().Distance(b.Body.Position) > saplingWay })
}

// takeSaplings that are worth their way, as the bot walks it. One on top of a tree is not.
func takeSaplings(j *bot.Job) {
	b := j.Bot
	for {
		drops := lyingSaplings(b)
		if len(drops) == 0 {
			return
		}
		view := b.Grid.Freeze()
		query := path.Query{Start: lands(j), MaxCells: cellsToDrop}
		query.Price, query.Forbids = priceOfDangers(b, view)
		reached := routine.Compute(j.Routine, func(ctx context.Context) map[geom.Cell]float64 {
			out := map[geom.Cell]float64{}
			for place, cost := range path.Flood(ctx, view, query).All() {
				if cost > saplingWay {
					break
				}
				out[place.Cell] = cost
			}
			return out
		}).Result()
		best, least := drops[0], saplingWay+1.0
		for _, drop := range drops {
			for _, cell := range cellsToPickUpFrom(view, drop.Position()) {
				if cost, ok := reached[cell]; ok && cost < least {
					best, least = drop, cost
				}
			}
		}
		if failed := routine.Try(func() {
			if least > saplingWay {
				routine.Fail(routine.NoPath, "a sapling is not worth the way")
			}
			pickUp(j, best, nil)
		}); failed != nil {
			giveUpDrop(b, best, failed)
			if failed.Reason == routine.Danger {
				panic(failed)
			}
			growingLog.Msg("%s", failed.Detail)
		}
	}
}

// grownHere are the trees that have grown of saplings of the bot. Also those with long branches it knows then, which it would
// leave alone somewhere else. Not with what somebody has built of logs beside them.
func grownHere(b *bot.Bot, logs map[int]bool) (out []grownTree) {
	view, seen := &b.Grid.View, map[geom.Cell]bool{}
	for cell, name := range placesOf(b).madeIn(b.Dimension.Name) {
		log := strings.TrimSuffix(name, "_sapling") + "_log"
		if !isSapling(name) || seen[cell] || view.At(cell).Name != log {
			continue
		}
		t, _ := treeAt(view, cell, logs, nil, seen)
		isItsOwn := len(t.logs) <= mostOfTree && isUnderLeaves(view, cell)
		for _, c := range t.logs {
			isBeside := max(abs(c.X-cell.X), abs(c.Z-cell.Z)) > 1
			isItsOwn = isItsOwn && view.At(c).Name == log && !(isBeside && c.Y <= cell.Y)
		}
		if isItsOwn {
			out = append(out, t)
		}
	}
	return out
}
