package skills

import (
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Light: around the commander in the evening, and on the ways of the bot under the ground. Monsters do not appear where a
// block gives any light, and the commander sees those that come.

var lightingLog = logbook.Log("LIGHTING")

const (
	torchLight      = 14
	brightest       = 15
	nearLight       = 8 // blocks around the commander, in which there should be a torch
	lightUpOrDown   = 4
	wayToLight      = 24 // blocks from the bot to the commander
	staysTicks      = 60 // not while the commander walks: that would leave a trail of torches
	samePlace       = 3  // blocks
	lookForLight    = 20 // ticks
	besideCommander = 2  // blocks, not in the face
	torchRadius     = 4
)

// "torch" gives 14, one less with each block.
var lights = []string{"torch", "soul_torch", "copper_torch", "glowstone", "shroomlight", "campfire", "soul_campfire", "end_rod",
	"beacon", "redstone_lamp", "furnace", "smoker", "blast_furnace", "lava", "fire"}

// lightWatch is since when the commander stays at a place.
type lightWatch struct {
	who      *bot.Entity
	where    geom.Vec
	since    int
	lookedAt int
}

// isLight of a block. Some give it only while they burn. That of redstone torches is weak.
func isLight(state *blocks.State) bool {
	is := slices.Contains(lights, state.Name)
	for _, end := range []string{"lantern", "wall_torch", "froglight", "copper_bulb"} {
		is = is || strings.HasSuffix(state.Name, end) && !strings.HasPrefix(state.Name, "redstone")
	}
	return is && state.Property("lit") != "false"
}

// lightOf a block, by Blocks of the official game.
func lightOf(state *blocks.State) int {
	switch name := state.Name; {
	case !isLight(state):
		return 0
	case strings.HasPrefix(name, "soul_"):
		return 10
	case strings.HasSuffix(name, "torch") || name == "end_rod":
		return torchLight
	case isFurnace(name):
		return 13
	case strings.HasSuffix(name, "copper_bulb"):
		for old, light := range map[string]int{"exposed": 12, "weathered": 8, "oxidized": 4} {
			if strings.Contains(name, old) {
				return light
			}
		}
	}
	return brightest
}

// lightSpreads from the cell through all that lets it through, one cell with each step, and comes to each cell once. It ends
// when visit returns false.
func lightSpreads(view *grid.View, from geom.Cell, most int, visit func(cell geom.Cell, steps int) bool) {
	seen, now := map[geom.Cell]bool{from: true}, []geom.Cell{from}
	for steps := 0; steps <= most && len(now) > 0; steps++ {
		var next []geom.Cell
		for _, cell := range now {
			if !visit(cell, steps) {
				return
			}
			if state := view.At(cell); state.IsFull || !state.IsKnown() {
				continue
			}
			for _, side := range touching {
				if beside := cell.Add(side); !seen[beside] {
					seen[beside] = true
					next = append(next, beside)
				}
			}
		}
		now = next
	}
}

// lightAt the cell, only that of blocks.
func lightAt(view *grid.View, cell geom.Cell) (light int) {
	lightSpreads(view, cell, brightest, func(at geom.Cell, steps int) bool {
		light = max(light, lightOf(view.At(at))-steps)
		return steps < brightest-light
	})
	return light
}

// wayOfLight from one cell to another in steps, not ok when it is longer than that of a torch.
func wayOfLight(view *grid.View, from, to geom.Cell) (way int, ok bool) {
	lightSpreads(view, from, torchLight-1, func(at geom.Cell, steps int) bool {
		way, ok = steps, at == to
		return !ok
	})
	return way, ok
}

// ---- on its ways

// wayLight is the first dark cell on the way of the bot, behind its last torch.
type wayLight struct{ dark *geom.Cell }

// lightsTheWay under the ground. The bot has just taken the step. It puts a torch behind it only when the next one would not
// light all that is dark between, or when it comes to where there is light again. So two torches have up to 26 cells between
// them, and a short dark end gets none. It puts up none beside what somebody has built.
func lightsTheWay(j *bot.Job, step digStep, goesAgain bool) {
	b, view, way := j.Bot, &j.Bot.Grid.View, bot.State[wayLight](j.Bot)
	if b.Inventory.Counts()["torch"] <= torchesKept(b, goesAgain) || !isUnderGround(view, step.from) {
		way.dark = nil
		return
	}
	isLit := lightAt(view, step.to) > 0
	if way.dark != nil {
		_, isNear := wayOfLight(view, *way.dark, step.from)
		_, staysNear := wayOfLight(view, *way.dark, step.to)
		if !isNear || lightAt(view, *way.dark) > 0 { // it has come from elsewhere, or there is another light
			way.dark = nil
		} else if (isLit || !staysNear) && isFree(b, step.from) &&
			layerOf(b, &trade{soil: soilOf(b, view, "cobblestone"), replaces: replaceableBlocks(b)}).mayLay(view, step.from) {
			if failed := routine.Try(func() { place(j, "torch", step.from) }); failed != nil {
				lightingLog.Msg("no light here: %s", failed.Detail)
			}
			way.dark, isLit = nil, lightAt(view, step.to) > 0
		}
	}
	if way.dark == nil && !isLit {
		way.dark = &step.to
	}
}

// torchesKept are those that it does not put up on its way: for its home, and when it does not come along there again, some
// for the ways on which it does.
func torchesKept(b *bot.Bot, goesAgain bool) (count int) {
	if _, ok := homeOf(b); !ok {
		count = torchesInHome
	}
	if !goesAgain {
		count = max(count, leastTorches)
	}
	return count
}

// ---- around the commander

// hasBlockNear is whether there is such a block around the cell.
func hasBlockNear(b *bot.Bot, middle geom.Cell, isRight func(*blocks.State) bool) bool {
	for x := -nearLight; x <= nearLight; x++ {
		for z := -nearLight; z <= nearLight; z++ {
			for y := -lightUpOrDown; y <= lightUpOrDown; y++ {
				if isRight(b.Grid.At(middle.Offset(x, y, z))) {
					return true
				}
			}
		}
	}
	return false
}

// lightForCommander is a need.
func lightForCommander(b *bot.Bot) func(*bot.Job) {
	watch, who := &housingOf(b).light, b.Commander.Entity()
	if mode := b.Commander.GameMode(); who == nil || mode == bot.Creative || mode == bot.Spectator {
		return nil
	}
	if watch.who != who || watch.where.Distance(who.Position()) > samePlace {
		*watch = lightWatch{who: who, where: who.Position(), since: b.Ticks}
		return nil
	}
	if b.Ticks-watch.since < staysTicks || b.Ticks-watch.lookedAt < lookForLight {
		return nil
	}
	watch.lookedAt = b.Ticks
	if _, ok := b.Inventory.Find("torch"); !ok || !isEvening(b) && b.Dimension.Name == overworld ||
		who.Position().Distance(b.Body.Position) > wayToLight || lightAt(&b.Grid.View, who.Position().Cell()) >= torchLight-nearLight {
		return nil
	}
	return lightThePlace
}

func lightThePlace(j *bot.Job) {
	b, middle := j.Bot, commander(j).Position().Cell()
	var best geom.Cell
	found := false
	isNearer := func(a, c geom.Cell) bool {
		if first, second := a.Distance(middle), c.Distance(middle); first != second {
			return first < second
		}
		return a.Vec().Distance(b.Body.Position) < c.Vec().Distance(b.Body.Position)
	}
	for x := -torchRadius; x <= torchRadius; x++ {
		for z := -torchRadius; z <= torchRadius; z++ {
			for _, y := range []int{0, 1, -1} {
				cell := middle.Offset(x, y, z)
				if cell.Distance(middle) >= besideCommander && isFree(b, cell) && (!found || isNearer(cell, best)) {
					best, found = cell, true
				}
			}
		}
	}
	if found {
		place(j, "torch", best)
		lightingLog.Msg("a torch for the commander at %v", best)
	}
}
