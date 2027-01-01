package skills

import (
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
)

// Light around the commander in the evening. Monsters do not appear where a block gives any light, and the commander sees
// those that come.

var lightingLog = logbook.Log("LIGHTING")

const (
	nearLight       = 8 // blocks around the commander, in which there should be one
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

func hasLight(b *bot.Bot, middle geom.Cell) bool { return hasBlockNear(b, middle, isLight) }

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
		who.Position().Distance(b.Body.Position) > wayToLight || hasLight(b, who.Position().Cell()) {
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
