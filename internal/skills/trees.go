package skills

import (
	"context"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

// Which logs are a tree that has grown: the walls of a house are made of logs too. There is no way to be sure, so the bot
// rather leaves a tree alone: one that touches a house, and one with long branches. Trees that touch each other are trees
// when each of their trunks ends under leaves that have grown there, and no log lies between them.

const mostRemembered = 20000 // logs, that is hundreds of trees

// isPlainLog is whether the block is a log as a tree has it. Wood with bark on all sides and stripped logs are only made
// by players.
func isPlainLog(name string) bool {
	return strings.HasSuffix(name, "_log") && !strings.HasPrefix(name, "stripped_")
}

// isGrownLeaf is whether the leaves have grown there, and nobody has placed them.
func isGrownLeaf(state *blocks.State) bool {
	return strings.HasSuffix(state.Name, "_leaves") && state.Property("persistent") == "false"
}

// logsWanted are those of any tree for "logs", otherwise the one kind.
func logsWanted(b *bot.Bot, what string) wanted {
	return wanted{name: what, where: "trees", isItem: func(stack protocol.Stack) bool {
		if what == "logs" {
			return b.IsInTag("item", what, stack.ID)
		}
		return stack.Name() == what
	}}
}

// logStates are the numbers of all states of blocks that are logs for the server, or of the one kind.
func logStates(b *bot.Bot, what string) map[int]bool {
	out := map[int]bool{}
	for id := range gamedata.StateCount {
		if state := blocks.Of(id); what == state.Name || what == "logs" && b.IsInTag("block", what, state.BlockID) {
			out[id] = true
		}
	}
	return out
}

// ---- what the bot remembers of them

// treeLogs are the logs of the trees that the bot has seen, with the number of the state. When a part is cut or the
// leaves have gone, nobody can see any more that the rest was a tree.
type treeLogs struct {
	all  map[string]grid.Places[int] // by the dimension
	of   *grid.Grid                  // whose changes it hears of
	stop func()
}

// knownLogs in this dimension. One that changes is not among them any more, also when it is the same again: somebody has
// built it.
func knownLogs(b *bot.Bot) grid.Places[int] {
	t := bot.State[treeLogs](b)
	if t.all == nil {
		t.all = map[string]grid.Places[int]{}
	}
	name := b.Dimension.Name
	if t.all[name] == nil {
		t.all[name] = grid.Places[int]{}
	}
	if t.of != b.Grid {
		if t.stop != nil {
			t.stop()
		}
		t.of, t.stop = b.Grid, grid.Keep(b.Grid, t.all[name])
	}
	return t.all[name]
}

func isTreeLog(b *bot.Bot, cell geom.Cell) bool {
	state, ok := knownLogs(b)[cell]
	return ok && state == b.Grid.At(cell).ID
}

func rememberTrees(b *bot.Bot, trees []grownTree) {
	known := knownLogs(b)
	if len(known) > mostRemembered {
		clear(known)
	}
	for _, t := range trees {
		for i, cell := range t.logs {
			known[cell] = t.states[i]
		}
	}
}

// ownWalls are the blocks that the bot's home is made of. A tree beside which it was built can be a part of it.
func ownWalls(b *bot.Bot) map[geom.Cell]bool {
	out := map[geom.Cell]bool{}
	if mine := placesOf(b).home; mine != nil && mine.Dimension == b.Dimension.Name {
		for _, p := range homePlan(*mine).parts {
			if p.of == homeStuff {
				out[p.cell] = true
			}
		}
	}
	return out
}

// holdsUp is whether one of these walls is a log of the tree, or leaves that may go when it is cut.
func (t grownTree) holdsUp(view *grid.View, walls map[geom.Cell]bool) bool {
	const leavesReach = 6 // steps from a log, farther away they go
	for wall := range walls {
		isLeaf := isGrownLeaf(view.At(wall))
		for _, log := range t.logs {
			way := log.Sub(wall)
			if log == wall || isLeaf && max(way.X, -way.X)+max(way.Y, -way.Y)+max(way.Z, -way.Z) <= leavesReach {
				return true
			}
		}
	}
	return false
}

// ---- how the bot knows them

// grownTree has all logs that are together, and the number of the state of each.
type grownTree struct {
	logs   []geom.Cell
	states []int
}

// nearLeaves is how far leaves have to be from a log that is not straight above the ground, by its axis. Bent trunks are
// made of standing logs, beams of lying ones.
var nearLeaves = map[string]int{"y": 3, "x": 2, "z": 2}

// leavesOf are those that a tree with so many logs of the kind grows. The leaves of another tree can hang over a wall.
func leavesOf(log string, count int) []string {
	names := []string{strings.TrimSuffix(log, "_log") + "_leaves"}
	if log == "oak_log" {
		names = append(names, "azalea_leaves", "flowering_azalea_leaves")
	}
	if log == "jungle_log" && count == 1 { // a bush
		names = append(names, "oak_leaves")
	}
	return names
}

func eachAround(cell geom.Cell, distance int, yield func(geom.Cell) (goesOn bool)) {
	for x := -distance; x <= distance; x++ {
		for y := -distance; y <= distance; y++ {
			for z := -distance; z <= distance; z++ {
				if (x != 0 || y != 0 || z != 0) && !yield(cell.Offset(x, y, z)) {
					return
				}
			}
		}
	}
}

// findTrees with wanted logs, in the order of their places. Logs are the states of any log, known those that the bot has
// found out about before.
func findTrees(ctx context.Context, view *grid.View, wanted, logs map[int]bool, known grid.Places[int]) (out []grownTree) {
	seen := map[geom.Cell]bool{}
	for _, column := range view.Columns() {
		if ctx.Err() != nil {
			return nil
		}
		for _, cell := range view.Chunk(column).Find(wanted) {
			if seen[cell] {
				continue
			}
			if t, isTree := treeAt(view, cell, logs, known, seen); isTree {
				out = append(out, t)
			}
		}
	}
	return out
}

// treeAt is what is joined with the log, and whether that is a tree. All of it is seen then, so that a big building is
// not looked at again for each of its logs.
func treeAt(view *grid.View, start geom.Cell, logs map[int]bool, known grid.Places[int], seen map[geom.Cell]bool) (t grownTree, isTree bool) {
	first := view.At(start)
	leaves, hasLeaves := []string{}, false
	isWhole, isKnown := true, true
	leavesAbove := map[geom.Cell]string{}
	onGround := map[geom.Cell]bool{}
	seen[start] = true
	t.logs = []geom.Cell{start}
	for i := 0; i < len(t.logs); i++ {
		cell := t.logs[i]
		state := view.At(cell)
		t.states = append(t.states, state.ID)
		was, ok := known[cell]
		isKnown = isKnown && ok && was == state.ID
		isWhole = isWhole && state.Name == first.Name
		eachAround(cell, 1, func(near geom.Cell) bool {
			state := view.At(near)
			switch {
			case state == blocks.Unknown:
				isWhole = false
			case logs[state.ID]:
				if !seen[near] {
					seen[near] = true
					t.logs = append(t.logs, near)
				}
			case near == cell.Offset(0, 1, 0) && isGrownLeaf(state):
				leavesAbove[cell] = state.Name
			case near == cell.Offset(0, -1, 0) && len(state.Collision) > 0 && !strings.HasSuffix(state.Name, "_leaves"):
				onGround[cell] = true
			}
			return true
		})
	}
	if !isPlainLog(first.Name) {
		return t, false
	}
	if isKnown { // the rest of one, whose bottom or leaves have gone
		return t, true
	}
	leaves = leavesOf(first.Name, len(t.logs))
	for _, name := range leavesAbove {
		hasLeaves = hasLeaves || slices.Contains(leaves, name)
	}
	trunks := trunksOf(onGround)
	if !isWhole || !hasLeaves || len(trunks) == 0 {
		return t, false
	}
	inColumn := map[geom.Cell]bool{}
	for _, trunk := range trunks {
		isUnderLeaves := false
		for _, cell := range trunk {
			if !isUpright(view, cell) {
				return t, false
			}
			for ; logs[view.At(cell).ID] && isUpright(view, cell); cell.Y++ {
				inColumn[cell] = true
			}
			isUnderLeaves = isUnderLeaves || slices.Contains(leaves, leavesAbove[cell.Offset(0, -1, 0)])
		}
		if !isThin(trunk) || len(trunks) > 1 && !isUnderLeaves { // a post of a house has none that have grown there
			return t, false
		}
	}
	for _, cell := range t.logs {
		isBeam := len(trunks) > 1 && !isUpright(view, cell) // it can be of a floor or a bridge from tree to tree
		if !inColumn[cell] && (isBeam || !isNearLeaves(view, cell, leaves)) {
			return t, false
		}
	}
	return t, true
}

func isUpright(view *grid.View, cell geom.Cell) bool { return view.At(cell).Property("axis") == "y" }

func isNearLeaves(view *grid.View, cell geom.Cell, leaves []string) (is bool) {
	eachAround(cell, nearLeaves[view.At(cell).Property("axis")], func(near geom.Cell) bool {
		state := view.At(near)
		is = isGrownLeaf(state) && slices.Contains(leaves, state.Name)
		return !is
	})
	return is
}

// trunksOf the logs on the ground. Those that touch each other only with an edge are one too, on a slope.
func trunksOf(onGround map[geom.Cell]bool) (trunks [][]geom.Cell) {
	seen := map[geom.Cell]bool{}
	for cell := range onGround {
		if seen[cell] {
			continue
		}
		seen[cell] = true
		trunk := []geom.Cell{cell}
		for i := 0; i < len(trunk); i++ {
			eachAround(trunk[i], 1, func(near geom.Cell) bool {
				if onGround[near] && !seen[near] {
					seen[near] = true
					trunk = append(trunk, near)
				}
				return true
			})
		}
		trunks = append(trunks, trunk)
	}
	return trunks
}

// isThin is whether the trunk is at most two by two.
func isThin(trunk []geom.Cell) bool {
	return !slices.ContainsFunc(trunk, func(a geom.Cell) bool {
		return slices.ContainsFunc(trunk, func(b geom.Cell) bool { return max(abs(a.X-b.X), abs(a.Z-b.Z)) > 1 })
	})
}

// ---- what changes while another thread looks

// changedSince are the places that are not as they were, also when they are the same again.
type changedSince struct {
	cells   map[geom.Cell]bool
	columns map[grid.Column]bool
}

func watchChanges(g *grid.Grid) (c *changedSince, stop func()) {
	c = &changedSince{map[geom.Cell]bool{}, map[grid.Column]bool{}}
	return c, g.Observe(c)
}

func (c *changedSince) BlockChanged(cell geom.Cell)       { c.cells[cell] = true }
func (c *changedSince) ColumnReplaced(column grid.Column) { c.columns[column] = true }

func (c *changedSince) has(cells []geom.Cell) bool {
	return slices.ContainsFunc(cells, func(cell geom.Cell) bool {
		return c.cells[cell] || c.columns[grid.ColumnOf(cell.X, cell.Z)]
	})
}
