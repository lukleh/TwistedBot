package skills

import (
	"strings"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
)

// What many skills use.

const (
	liveAlone  = "live on my own" // name of the skill
	dayTicks   = 24000
	duskTicks  = 11500 // of a day; what is for the night is built before the mobs come
	darkTicks  = 12542 // of a day, when the sky is clear
	lightTicks = 23460
)

var sidesOfCell = [...]geom.Cell{{X: 1}, {X: -1}, {Z: 1}, {Z: -1}}

// isAlone is whether the bot lives on its own now, and not for an order.
func isAlone(b *bot.Bot) bool {
	order, ok := b.Jobs.Command()
	return ok && order.Skill == liveAlone
}

// timeOfDay in ticks. Not ok before the server has said it.
func timeOfDay(b *bot.Bot) (int, bool) {
	ticks, ok := b.Clock.Ticks()
	return ((ticks % dayTicks) + dayTicks) % dayTicks, ok
}

// isDark is whether monsters come now.
func isDark(b *bot.Bot) bool {
	now, ok := timeOfDay(b)
	return ok && darkTicks <= now && now < lightTicks
}

// isEvening or night.
func isEvening(b *bot.Bot) bool {
	now, ok := timeOfDay(b)
	return ok && duskTicks <= now && now < lightTicks
}

func isBed(name string) bool { return strings.HasSuffix(name, "_bed") }

// isFree is whether the bot can stand there and place something that stands on the ground. Also with grass, which goes
// away.
func isFree(b *bot.Bot, cell geom.Cell) bool {
	replaces := replaceableBlocks(b)
	for up := range 2 {
		state := b.Grid.At(cell.Offset(0, up, 0))
		if !replaces.isFor(state, "") || state.FluidAmount > 0 || state.IsHarmful {
			return false
		}
	}
	for _, box := range b.Grid.At(cell.Offset(0, -1, 0)).Outline {
		if box.MaxY == 1 {
			return true
		}
	}
	return false
}

// foodOf is how much the bot can fill itself with.
func foodOf(b *bot.Bot) (fills int) {
	for _, slot := range b.Inventory.Occupied() {
		item := b.Inventory.Slots[slot]
		if food, ok := item.Food(); ok && item.Name() != "rotten_flesh" {
			fills += food.Nutrition * item.Count
		}
	}
	return fills
}

// itemsNamed are the names of all items for which it is true, in the order of the game.
func itemsNamed(is func(name string) bool) (names []string) {
	for _, name := range gamedata.Items {
		if is(name) {
			names = append(names, name)
		}
	}
	return names
}

// ---- a home

// home is a house of the bot. A cell in it is so many to the right of the entrance and so many into the house, as seen
// from the door.
type home struct {
	Dimension string
	Entrance  geom.Cell // the cell behind the door
	Inwards   geom.Cell // one step
}

func (h home) at(right, far int) geom.Cell {
	return h.Entrance.Offset(h.Inwards.X*far-h.Inwards.Z*right, 0, h.Inwards.Z*far+h.Inwards.X*right)
}

// standsOn is whether the block is in the ground under the house or before its door. The bot digs no hole there.
func (h home) standsOn(cell geom.Cell) bool {
	const deep, aside, behind, before = 3, 3, 5, 6
	way := cell.Sub(h.Entrance)
	far, right := way.X*h.Inwards.X+way.Z*h.Inwards.Z, way.Z*h.Inwards.X-way.X*h.Inwards.Z
	return way.Y < 0 && way.Y >= -deep && right >= -aside && right <= aside && far <= behind && far >= -before
}

// isPartOf the house, or of the ground that belongs to it.
func (h home) isPartOf(cell geom.Cell) bool {
	const high = 5
	way := cell.Sub(h.Entrance)
	return h.standsOn(cell) || way.Y >= 0 && way.Y <= high && h.standsOn(cell.Offset(0, -way.Y-1, 0))
}

func (h home) door() geom.Cell    { return h.at(0, -1) }
func (h home) bed() geom.Cell     { return h.at(-1, 2) } // its foot
func (h home) table() geom.Cell   { return h.at(1, 3) }
func (h home) furnace() geom.Cell { return h.at(1, 2) }
func (h home) chest() geom.Cell   { return h.at(1, 1) }

// otherHalf is where a second chest makes a double chest of the first one.
func (h home) otherHalf() geom.Cell { return h.at(1, 0) }

// furniture that is of use to the bot, for the bed where its head is. The chest comes later.
func (h home) furniture() []geom.Cell {
	return []geom.Cell{h.table(), h.furnace(), h.bed().Add(h.Inwards)}
}
