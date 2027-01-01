package skills

import (
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// A second chest beside the full one at home makes a double chest of it.

// needsHalf is whether its chest at home is full, no other one near has room, and it can become a double chest. Two
// chests side by side do that when they look the same way, and not towards each other.
func needsHalf(b *bot.Bot, c *landmark) bool {
	if c.store.half != nil || c.store.room(b) > 0 {
		return false
	}
	if _, ticks, ok := chestWithRoom(b); ok && ticks <= nearHome*ticksWayHome {
		return false
	}
	mine, _ := homeOf(b)
	chest, there := b.Grid.At(mine.chest()), b.Grid.At(mine.otherHalf())
	if !chest.IsKnown() || !there.IsKnown() {
		return true // the bot sees it when it is there
	}
	looksInwards := chest.Property("facing") == sideName(mine.Inwards)
	looksOutwards := chest.Property("facing") == sideName(geom.Cell{X: -mine.Inwards.X, Z: -mine.Inwards.Z})
	return !looksInwards && !looksOutwards && (isTorch(there.Name) || replaceableBlocks(b).isFor(there, aChest))
}

func isTorch(name string) bool { return name == "torch" || name == "wall_torch" }

// placeHalf beside the chest, in the place of the torch that is there in an older home.
func placeHalf(j *bot.Job, c *landmark) {
	b := j.Bot
	goToChest(j, c)
	mine, _ := homeOf(b)
	chest, half := mine.chest(), mine.otherHalf()
	if !needsHalf(b, c) {
		routine.Fail(routine.Refused, "my chest cannot become a double chest")
	}
	hadTorch := isTorch(b.Grid.At(half).Name)
	takeAway(j, half, isTorch)
	replaces := replaceableBlocks(b)
	placeWith(j, aChest, half, onSideOf(chest, half, replaces), replaces)
	if b.Grid.At(half).Property("type") == "single" {
		routine.Fail(routine.Refused, "this did not make a double chest")
	}
	storingLog.Msg("made a double chest at %v", chest)
	c = placesOf(b).hasPlaced(b, half)
	if hadTorch {
		if failed := routine.Try(func() { place(j, "torch", mine.at(-1, 0)) }); failed != nil {
			storingLog.Msg("no light in my home: %s", failed.Detail)
		}
	}
	openChest(j, c, func(*window) {})
}

// onSideOf the chest, to place the other half there. The bot sneaks when it places something, and then the server joins
// them only with a click on that side.
func onSideOf(chest, half geom.Cell, replaces replaceable) finder {
	face := facesToPlace[slices.IndexFunc(facesToPlace[:], func(face protocol.Face) bool {
		return normals[face] == half.Sub(chest)
	})]
	return func(view *grid.View, eyes geom.Vec) (touch, bool) {
		if !replaces.isFor(view.At(half), aChest) {
			return touch{}, false
		}
		normal := half.Sub(chest).Vec()
		for _, box := range view.At(chest).Outline {
			point := middleOfSide(box.At(chest), half.Sub(chest))
			way := point.Sub(eyes)
			if way.X*normal.X+way.Z*normal.Z >= 0 || way.Size() > reachDistance {
				continue
			}
			if hit, ok := view.Ray(eyes, way, 1+inside, false); ok && hit.Cell == chest {
				return touch{chest, face, point}, true
			}
		}
		return touch{}, false
	}
}
