package skills

import (
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

// What would fall down, or flow in, when a block is gone.

// How the names end of what players put on blocks.
var (
	fixedBeside = []string{"ladder", "_button", "lever", "tripwire_hook", "bell"}
	fixedBelow  = []string{"lantern", "hanging_sign", "chain", "bell", "_button", "lever"}
	fixedAbove  = []string{"torch", "sign", "_banner", "_button", "lever", "lantern", "rail", "redstone_wire", "repeater",
		"comparator", "_pressure_plate", "candle", "_door", "flower_pot", "bell"}
)

func endsWithAny(name string, ends []string) bool {
	for _, end := range ends {
		if strings.HasSuffix(name, end) {
			return true
		}
	}
	return false
}

// isFixed is whether something next to a block, or above or below it, is there only as long as the block is.
func isFixed(state *blocks.State, height int) bool {
	switch {
	case height > 0:
		return endsWithAny(state.Name, fixedAbove)
	case height < 0:
		return endsWithAny(state.Name, fixedBelow)
	}
	return strings.Contains(state.Name, "wall_") || endsWithAny(state.Name, fixedBeside)
}

// hanging is an item frame or a painting: the cell where it or its middle is, the side where it looks, and how many
// cells it covers to each side.
type hanging struct {
	cell, looks geom.Cell
	size        int
}

func (h hanging) isOn(cell geom.Cell) bool {
	way := cell.Sub(h.cell)
	fits := func(distance, side int) bool {
		if side != 0 {
			return distance == -side
		}
		return max(distance, -distance) <= h.size
	}
	return fits(way.X, h.looks.X) && fits(way.Y, h.looks.Y) && fits(way.Z, h.looks.Z)
}

// hangingAround are all that the bot sees, as values for other threads.
func hangingAround(b *bot.Bot) (out []hanging) {
	for _, entity := range b.Entities.All() {
		size := 0
		switch entity.Name {
		case "item_frame", "glow_item_frame":
		case "painting":
			size = 2
		default:
			continue
		}
		if entity.Extra >= 0 && entity.Extra < len(normals) {
			out = append(out, hanging{entity.Position().Cell(), normals[entity.Extra], size})
		}
	}
	return out
}

// isHeldBy is whether the block holds back lava, or carries a thing that a player has put on it.
func isHeldBy(view *grid.View, around []hanging, cell geom.Cell) bool {
	for _, side := range normals {
		if state := view.At(cell.Add(side)); state.IsLava || isFixed(state, side.Y) {
			return true
		}
	}
	for _, h := range around {
		if h.isOn(cell) {
			return true
		}
	}
	return false
}

// holdsSomething is whether lava would flow in when the block is gone, or a thing of a player would fall down.
func holdsSomething(b *bot.Bot, cell geom.Cell) bool {
	return isHeldBy(&b.Grid.View, hangingAround(b), cell)
}
