package bot

import (
	"math"
	"time"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

const (
	respawnTicks = 40
	mostTurn     = 15 // degrees in a tick, while the bot does nothing with what it looks at
	mostFaster   = 3
	partOfTurn   = 0.2 // of what is missing, in a tick
	tooNear      = 1.2 // blocks, nearly below or above
)

// Press the keys for this tick. Without it the bot holds its position.
func (b *Bot) Press(keys physics.Keys) { b.keys, b.moves = keys, true }

// GoTowards presses the keys that bring the body as fast as it can to the point, and stop it there.
func (b *Bot) GoTowards(x, z float64, sprints bool) {
	b.Press(physics.Keys{Direction: b.Body.SteerTo(b.world(), x, z, sprints), Sprint: sprints})
}

// CanMove is false without the blocks around: the bot would fall through the ground.
func (b *Bot) CanMove() bool {
	return b.LoggedIn && b.isPlaced && !b.IsDead && b.world().AllLoaded(b.Body.Box())
}

// Tick is one of the game: the job presses keys, they move the body, and the server hears about it.
func (b *Bot) Tick() {
	if !b.LoggedIn {
		return
	}
	if logbook.IsDebugging() {
		logbook.SetTick(b.Ticks)
		began := time.Now()
		b.debugging.begins(began)
		defer func() {
			b.Ticks-- // the state is that of the tick that ends
			b.describe(time.Since(began))
			b.Ticks++
		}()
	}
	if b.CanMove() {
		if !b.isLoaded { // the server ignores moves and keys before this
			b.isLoaded = true
			b.Game.Loaded()
		}
		b.lookAround()
		b.debugging.ends("look around")
		for _, look := range b.watchers {
			look()
		}
		b.debugging.ends("watchers")
		b.keys, b.moves = physics.Keys{}, false
		b.Jobs.step()
		b.debugging.ends("job")
		if b.Vehicle != nil {
			b.ride()
		} else {
			b.walk()
		}
		b.debugging.ends("body")
	} else if b.IsDead && b.respawnAt == b.Ticks {
		b.Game.Respawn()
	}
	b.Chat.tick()
	b.Game.TickEnd()
	b.Ticks++
}

// walk, or whatever the pressed keys do with the body.
func (b *Bot) walk() {
	if !b.moves {
		b.keys = b.Body.Settle(b.world())
	}
	if b.keys.Sprint && !b.Body.CanSprint(b.world(), b.keys, b.Status.Food) {
		b.keys.Sprint = false
	}
	b.tellKeys()
	b.Body.Tick(b.world(), b.keys)
	b.Game.Move(b.Body.Position, b.Body.Yaw, b.Body.Pitch, b.Body.OnGround, b.Body.HitsWall)
}

// SprintEnds is what a blow of full strength does to who sprints: the server ends the sprint and brakes the bot.
// [Player.causeExtraKnockback]
func (b *Bot) SprintEnds() {
	b.toldSprint, b.Body.IsSprinting = false, false
	b.Body.Velocity.X, b.Body.Velocity.Z = b.Body.Velocity.X*0.6, b.Body.Velocity.Z*0.6
}

// tellKeys: from the keys the server learns about sneaking, of sprinting from a packet of its own.
func (b *Bot) tellKeys() {
	if b.keys.Sprint != b.toldSprint {
		b.toldSprint = b.keys.Sprint
		b.Game.Sprint(b.ID, b.keys.Sprint)
	}
	keys := protocol.Input{Jump: b.keys.Jump, Sneak: b.keys.Sneak, Sprint: b.keys.Sprint}
	if b.toldKeys == nil || *b.toldKeys != keys {
		b.toldKeys = &keys
		b.Game.Input(keys)
	}
}

// LookAt turns the head at once, for when the server checks what the bot looks at.
func (b *Bot) LookAt(point geom.Vec) { b.LookAlong(point.Sub(b.Body.Eyes())) }

// LookAlong the direction, at once.
func (b *Bot) LookAlong(direction geom.Vec) {
	b.turning = [2]float64{}
	if direction.X == 0 && direction.Z == 0 { // straight up or down, any yaw is right
		if direction.Y > 0 {
			b.Body.Pitch = -90
		} else if direction.Y < 0 {
			b.Body.Pitch = 90
		}
		return
	}
	b.Body.Yaw, b.Body.Pitch = direction.Angles()
}

// LookTowards goes a part of the way in each tick, as a head turns: it gets faster, and slower before the end. For when
// the bot does nothing with what it looks at. The keys do not depend on it, so it walks the same.
func (b *Bot) LookTowards(point geom.Vec) {
	if b.Ticks-b.lookedAt > 1 {
		b.turning = [2]float64{}
	}
	b.lookedAt = b.Ticks
	way := point.Sub(b.Body.Eyes())
	yaw, pitch := way.Angles()
	if (geom.Vec2{X: way.X, Z: way.Z}).Size() < tooNear {
		yaw = b.Body.Yaw
	}
	missing := [2]float64{between(b.Body.Yaw, yaw), pitch - b.Body.Pitch}
	for i, angle := range missing {
		wanted := max(-mostTurn, min(mostTurn, angle*partOfTurn))
		b.turning[i] += max(-mostFaster, min(mostFaster, wanted-b.turning[i]))
	}
	b.Body.Yaw += b.turning[0]
	b.Body.Pitch = max(-90, min(90, b.Body.Pitch+b.turning[1]))
}

// between two directions, from -180 to 180.
func between(from, to float64) float64 {
	turn := math.Mod(to-from+180, 360)
	if turn < 0 {
		turn += 360
	}
	return turn - 180
}
