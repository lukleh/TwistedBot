package skills

import (
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/physics"
)

// How the bot keeps its place while it works, on the ground and in water.

// isAt is whether the bot is in the cell. Above water its head goes up and down, so there the feet can be a little out of
// it.
func isAt(b *bot.Bot, cell geom.Cell) bool {
	if here := standsOn(b); here.found && here.cell == cell {
		return true
	}
	body, view := &b.Body, &b.Grid.View
	up := body.Position.Y - float64(cell.Y)
	return view.At(cell).IsWater && !body.OnGround && body.Position.Cell().X == cell.X && body.Position.Cell().Z == cell.Z &&
		up > -0.2 && up < 1.2
}

// keysToStay at the cell: on its floor, also under water, or afloat with the feet in it.
func keysToStay(b *bot.Bot, cell geom.Cell) physics.Keys {
	view, body := &b.Grid.View, &b.Body
	if !body.InWater(view) {
		return body.Hold(view)
	}
	at := middle(cell)
	keys := physics.Keys{Direction: body.SteerTo(view, at.X, at.Z, false)}
	if !path.NewSpaceFrom(view, cell).At(cell).CanStand {
		keys.Jump = body.Position.Y < at.Y+afloatAt
	}
	return keys
}

const (
	afloatAt        = 0.3  // of a block, for the feet. The eyes are over the water then when it ends in the next cell
	mostSettleTicks = 100  // to sink through a block takes 40
	ordinaryGround  = 0.6  // friction; the bot slides on what has more
	afloatStill     = 0.15 // blocks in a tick, up or down
)

// settle until the bot keeps its place at the cell. On a ladder or a vine it holds on when it does nothing, also right above
// the floor, and it cannot work like that.
func settle(j *bot.Job, cell geom.Cell) {
	b := j.Bot
	if !b.Body.InWater(&b.Grid.View) {
		for i := 0; i < mostLandingTicks && !b.Body.OnGround; i++ {
			b.Press(physics.Keys{})
			j.Tick()
		}
		standStill(j)
		return
	}
	stands := path.NewSpaceFrom(&b.Grid.View, cell).At(cell).CanStand
	for range mostSettleTicks {
		body, from := &b.Body, middle(cell)
		isStill := max(body.Velocity.X, -body.Velocity.X, body.Velocity.Z, -body.Velocity.Z) < 0.05
		isMiddle := max(body.Position.X-from.X, from.X-body.Position.X, body.Position.Z-from.Z, from.Z-body.Position.Z) < 0.2
		up := body.Position.Y - from.Y
		if isStill && isMiddle && (stands && body.OnGround || !stands && up > -0.1 && up < 0.8 && body.Velocity.Y < afloatStill) {
			return
		}
		b.Press(keysToStay(b, cell))
		j.Tick()
	}
}
