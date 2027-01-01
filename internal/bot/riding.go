package bot

import (
	"cmp"
	"slices"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

var ridingLog = logbook.Log("RIDING")

// passengersChanged when the bot gets into something or out of it. It may not have asked for that: a command can put
// it there, and a click on a horse or a boat does more than a job may have meant.
func (b *Bot) passengersChanged(e protocol.SetPassengers) {
	if slices.Contains(e.Passengers, b.ID) {
		if b.Vehicle != nil && b.Vehicle.ID == e.Vehicle {
			return
		}
		b.Vehicle = b.Entities.get(e.Vehicle)
		if b.Vehicle == nil { // after a login the server says what it is only later
			b.Vehicle = &Entity{ID: e.Vehicle}
			ridingLog.Msg("I ride something, entity %d", e.Vehicle)
			return
		}
		ridingLog.Msg("I ride %s at %v", b.Vehicle.Name, b.Vehicle.Position())
	} else if b.Vehicle != nil && b.Vehicle.ID == e.Vehicle {
		b.gotOff()
	}
}

// vehicleCame when the server says what the entity is, also when it says it again.
func (b *Bot) vehicleCame(entity *Entity) {
	if b.Vehicle != nil && b.Vehicle.ID == entity.ID {
		b.Vehicle = entity
		ridingLog.Msg("what I ride is %s at %v", entity.Name, entity.Position())
	}
}

func (b *Bot) gotOff() {
	ridingLog.Msg("I am off %s", cmp.Or(b.Vehicle.Name, "what I rode"))
	b.Vehicle, b.Body.Velocity = nil, geom.Vec{}
}

// ride instead of moving. The body goes with the vehicle and the server does not listen to where it is. Nothing here
// knows how to steer, so the bot gets off: the server lets go of who sneaks. When it has, it says so and the keys are
// those of the job again.
func (b *Bot) ride() {
	b.keys = physics.Keys{Sneak: true}
	b.tellKeys()
	b.Body.Velocity = geom.Vec{}
	if b.Vehicle.Name != "" { // otherwise nobody has said where it is
		b.Body.Position = b.Vehicle.riderPosition()
	}
	b.Game.Move(b.Body.Position, b.Body.Yaw, b.Body.Pitch, b.Body.OnGround, false)
}
