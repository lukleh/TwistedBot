package skills

import (
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// The rules are those of BlockItem.place and SnowLayerBlock of the official game.

const inside = 0.001 // of the block, so that the ray does not end just before it

var (
	normals = [...]geom.Cell{protocol.Down: {Y: -1}, protocol.Up: {Y: 1}, protocol.North: {Z: -1}, protocol.South: {Z: 1},
		protocol.West: {X: -1}, protocol.East: {X: 1}}
	facesToPlace = [...]protocol.Face{protocol.Up, protocol.North, protocol.South, protocol.West, protocol.East, protocol.Down}
	blockNames   = func() map[string]bool {
		names := map[string]bool{}
		for i := range gamedata.Blocks {
			names[gamedata.Blocks[i].Name] = true
		}
		return names
	}()
	merging = []string{"snow", "scaffolding", "vine", "glow_lichen", "sculk_vein", "resin_clump"} // with more of the same
)

// hasWindow is for blocks that take a click whatever the bot holds.
func hasWindow(name string) bool {
	return slices.Contains([]string{"chest", "trapped_chest", "ender_chest", "barrel", "furnace", "blast_furnace", "smoker",
		"crafting_table"}, name) || strings.HasSuffix(name, "copper_chest") || strings.HasSuffix(name, "shulker_box")
}

// replaceable are the blocks that give way to a new one, by the tag of the server. Other threads may read them.
type replaceable map[int]bool

func replaceableBlocks(b *bot.Bot) replaceable {
	out := replaceable{}
	for _, number := range b.Tags["block"]["replaceable"] {
		out[number] = true
	}
	return out
}

// isFor is whether the block from the item can be placed there, instead of what is there now.
func (r replaceable) isFor(state *blocks.State, item string) bool {
	if state.IsAir {
		return true
	}
	layers := state.Property("layers")
	return r[state.BlockID] && state.Name != item && (layers == "" || layers == "1")
}

// takesItIn is whether a block of the same kind gets bigger, instead of a new one beside it.
func takesItIn(state *blocks.State, face protocol.Face, item string) bool {
	if state.Name != item {
		return false
	}
	kind := state.Property("type")
	return slices.Contains(merging, state.Name) || kind == "bottom" && face == protocol.Up || kind == "top" && face == protocol.Down
}

// toPlace finds a side of a neighbouring block, or the grass that is there.
func toPlace(cell geom.Cell, item string, replaces replaceable) finder {
	return toPlaceFrom(cell, item, replaces, func(geom.Vec) bool { return true })
}

// toPlaceFrom uses only those where the bot looks the right way: a bed and a door stand as it looks.
func toPlaceFrom(cell geom.Cell, item string, replaces replaceable, isRight func(way geom.Vec) bool) finder {
	return func(view *grid.View, eyes geom.Vec) (touch, bool) {
		state := view.At(cell)
		if !replaces.isFor(state, item) {
			return touch{}, false
		}
		if len(state.Outline) > 0 { // it is in the way of all others
			click, ok := onBlock(cell)(view, eyes)
			click.face = protocol.Up
			return click, ok && isRight(click.point.Sub(eyes))
		}
		for _, face := range facesToPlace {
			normal := normals[face]
			at := cell.Sub(normal)
			neighbour := view.At(at)
			if replaces.isFor(neighbour, item) || takesItIn(neighbour, face, item) {
				continue // it would be placed there and not beside it
			}
			for _, box := range neighbour.Outline {
				point := middleOfSide(box.At(at), normal)
				way := point.Sub(eyes)
				if way.X*float64(normal.X)+way.Y*float64(normal.Y)+way.Z*float64(normal.Z) >= 0 || way.Size() > reachDistance || !isRight(way) {
					continue
				}
				if hit, ok := view.Ray(eyes, way, 1+inside, false); ok && hit.Cell == at {
					return touch{at, face, point}, true
				}
			}
		}
		return touch{}, false
	}
}

func middleOfSide(box geom.Box, normal geom.Cell) geom.Vec {
	choose := func(low, high float64, side int) float64 {
		switch {
		case side > 0:
			return high
		case side < 0:
			return low
		}
		return (low + high) / 2
	}
	return geom.Vec{X: choose(box.MinX, box.MaxX, normal.X), Y: choose(box.MinY, box.MaxY, normal.Y), Z: choose(box.MinZ, box.MaxZ, normal.Z)}
}

// isFromItem is whether it is what the item places. Some have another block on a wall, and seeds or redstone have other
// names.
func isFromItem(state *blocks.State, item string, replaces replaceable) bool {
	if blockNames[item] {
		return state.Name == item || state.Name == wallName(item)
	}
	return !replaces.isFor(state, "")
}

// wallName: torch -> wall_torch, soul_torch -> soul_wall_torch, oak_sign -> oak_wall_sign
func wallName(name string) string {
	for _, last := range []string{"hanging_sign", name[strings.LastIndex(name, "_")+1:]} {
		if before, ok := strings.CutSuffix(name, last); ok {
			return before + "wall_" + last
		}
	}
	return name
}

func Place(item string, cell geom.Cell) bot.Order {
	return bot.Order{Skill: "place", Args: map[string]any{"item_name": item, "coords": cell},
		Title: "place " + item + " at " + cell.String(), Run: func(j *bot.Job) { place(j, item, cell) }}
}

// place it sneaking, because otherwise the bot would open a chest or a door that it clicks on.
func place(j *bot.Job, item string, cell geom.Cell) {
	defer j.Doing("place %s at %v", item, cell)()
	replaces := replaceableBlocks(j.Bot)
	find := toPlace(cell, item, replaces)
	described(j, "place", cell, item, func() { placeWith(j, item, cell, find, replaces) })
	j.Wait(pauseTicks)
}

func placeWith(j *bot.Job, item string, cell geom.Cell, find finder, replaces replaceable) {
	b := j.Bot
	again(j, func() {
		if before := b.Grid.At(cell); !replaces.isFor(before, item) {
			routine.Fail(routine.Blocked, "there is %s at %v", before.Name, cell)
		}
		if _, ok := b.Inventory.Find(item); !ok {
			routine.Fail(routine.Missing, "don't have %s in my inventory", item)
		}
		reach(j, cell, whenSneaking(find), cell)
		hold(j, item)
		click(j, find, true)
		if !isFromItem(b.Grid.At(cell), item, replaces) {
			routine.Fail(routine.Refused, "the server did not let me place %s at %v", item, cell)
		}
	})
}

// ---- using a block

// isHarmless: a click with it on a block does nothing by itself.
func isHarmless(item protocol.Stack) bool {
	return item.IsEmpty() || strings.HasSuffix(item.Name(), "_pickaxe") || strings.HasSuffix(item.Name(), "_sword")
}

// freeHand: a block that does nothing with the click leaves it to the item, which would be placed there or used.
func freeHand(j *bot.Job, mayHold func(protocol.Stack) bool) {
	inventory := j.Bot.Inventory
	if mayHold(inventory.Held()) {
		return
	}
	row := inventory.Slots[bot.FirstRowSlot:bot.OffhandSlot]
	if i := slices.IndexFunc(row, mayHold); i >= 0 {
		inventory.Hold(bot.FirstRowSlot + i)
		return
	}
	empty := slices.IndexFunc(inventory.Slots[bot.MainSlot:bot.FirstRowSlot], protocol.Stack.IsEmpty)
	if empty < 0 {
		routine.Fail(routine.Refused, "I have no free hand and no room for what I hold")
	}
	inventory.Hold(bot.MainSlot + empty)
	j.Until(func() bool { return mayHold(inventory.Held()) }, mostAnswerTicks, routine.Refused,
		"the server did not let me free my hand")
}

func UseBlock(cell geom.Cell) bot.Order {
	return bot.Order{Skill: "use block", Args: map[string]any{"coords": cell}, Title: "use the block at " + cell.String(),
		Run: func(j *bot.Job) { useBlock(j, cell) }}
}

func useBlock(j *bot.Job, cell geom.Cell) {
	defer j.Doing("use the block at %v", cell)()
	find := onBlock(cell)
	again(j, func() {
		reach(j, cell, find)
		if !hasWindow(j.Bot.Grid.At(cell).Name) {
			freeHand(j, isHarmless)
		}
		click(j, find, false)
	})
	j.Wait(pauseTicks)
}

func SetOpen(cell geom.Cell, isOpen bool) bot.Order {
	verb := "close"
	if isOpen {
		verb = "open"
	}
	return bot.Order{Skill: "open", Args: map[string]any{"coords": cell, "is_open": isOpen},
		Title: verb + " the door at " + cell.String(), Run: func(j *bot.Job) { setOpen(j, cell, isOpen) }}
}
