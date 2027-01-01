package bot

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/wire"
)

const crouchingPose = 5

// How much higher than the vehicle the feet of a player are, measured on the server. About zero for the others.
var riderHeight = map[string]float64{
	"minecart": -0.41, "horse": 0.84, "skeleton_horse": 0.72, "zombie_horse": 0.72, "donkey": 0.51, "mule": 0.61, "pig": 0.27,
	"strider": 1.1, "camel": 1.4, "camel_husk": 1.4, "llama": 0.77, "trader_llama": 0.77, "nautilus": 0.54,
	"zombie_nautilus": 0.54, "happy_ghast": 3.4,
}

// Entity is somebody or something around the bot: a player, a mob, an item on the ground, an arrow.
type Entity struct {
	ID        int
	Type      int    // index to gamedata.Entities
	Name      string // of the kind, such as "zombie"
	Username  string // of a player
	Velocity  geom.Vec
	Extra     int                       // depends on the kind, for a painting or an item frame it is the side where it looks
	Data      map[string]any            // see gamedata.EntityFields; only what is not usual for the entity
	Equipment map[string]protocol.Stack // see protocol.Equipment
	Vehicle   *Entity
	IsOnLead  bool
	Holder    int // of the lead: an entity, which can be the knot on a fence. 0 without one
	BodyYaw   float64
	Pitch     float64
	Yaw       float64 // where it looks
	position  geom.Vec
	seenAt    int      // tick
	seenIn    geom.Vec // the position then
	fallsTill int      // tick; what falls out of a block of the bot's own, and that it has not seen. 0 for all others
	isTold    bool     // the debug log has it
}

func (e *Entity) IsPlayer() bool { return e.Name == "player" }

// Position. The server does not send that of those who ride, only that of the vehicle.
func (e *Entity) Position() geom.Vec {
	if e.Vehicle == nil {
		return e.position
	}
	return e.Vehicle.riderPosition()
}

// riderPosition is where a player is who rides the entity.
func (e *Entity) riderPosition() geom.Vec {
	height := riderHeight[e.Name]
	if strings.HasSuffix(e.Name, "_boat") {
		height = -0.41
	} else if strings.HasSuffix(e.Name, "_raft") {
		height = -0.1
	}
	return e.Position().Offset(0, height, 0)
}

// LastSeen is where the bot has seen it last, and in which tick. When it is out of sight now, Position is more than the
// bot can know.
func (e *Entity) LastSeen() (at geom.Vec, tick int) { return e.seenIn, e.seenAt }

func (e *Entity) isSeen(now int) { e.seenIn, e.seenAt = e.Position(), now }

// Item is what lies there, for an item on the ground.
func (e *Entity) Item() (protocol.Stack, bool) {
	stack, ok := e.Data["item"].(protocol.Stack)
	return stack, ok && !stack.IsEmpty()
}

// Eyes and Box are those of a player.
func (e *Entity) Eyes() geom.Vec {
	if e.Data["pose"] == crouchingPose {
		return e.Position().Offset(0, 1.27, 0)
	}
	return e.Position().Offset(0, 1.62, 0)
}

func (e *Entity) Box() geom.Box { return geom.PlayerBox(e.Position()) }

// Entities around the bot. The bot itself is not among them.
type Entities struct {
	all  []*Entity // that the server has sent
	seen []*Entity // that the bot knows of, see sight.go
}

// All that the bot sees or has just seen, those that came first are the first.
func (es *Entities) All() []*Entity { return es.seen }

// Get is nil when there is none.
func (es *Entities) Get(id int) *Entity { return withID(es.seen, id) }

func (es *Entities) get(id int) *Entity { return withID(es.all, id) }

func withID(among []*Entity, id int) *Entity {
	for _, e := range among {
		if e.ID == id {
			return e
		}
	}
	return nil
}

// Player with the name, in whatever letters, or nil.
func (es *Entities) Player(name string) *Entity {
	for _, e := range es.seen {
		if e.IsPlayer() && strings.EqualFold(e.Username, name) {
			return e
		}
	}
	return nil
}

// Near are those up to the distance, the nearest first.
func (es *Entities) Near(position geom.Vec, distance float64) []*Entity {
	near := slices.DeleteFunc(slices.Clone(es.seen), func(e *Entity) bool { return e.Position().Distance(position) > distance })
	slices.SortStableFunc(near, func(a, b *Entity) int {
		return cmp.Compare(a.Position().Distance(position), b.Position().Distance(position))
	})
	return near
}

func (es *Entities) add(e protocol.AddEntity, players map[wire.UUID]protocol.PlayerInfo) *Entity {
	entity := &Entity{ID: e.Entity, Type: e.Type, Name: gamedata.Entities[e.Type], Velocity: e.Velocity, Extra: e.Extra,
		Data: map[string]any{}, Equipment: map[string]protocol.Stack{}, BodyYaw: e.Yaw, Pitch: e.Pitch, Yaw: e.HeadYaw,
		position: e.Position, seenAt: never}
	if entity.IsPlayer() {
		entity.Username = players[e.UUID].Name
	}
	es.remove([]int{e.Entity})
	es.all = append(es.all, entity)
	return entity
}

func (es *Entities) remove(ids []int) {
	for _, id := range ids {
		es.setPassengers(id, nil)
	}
	isGone := func(e *Entity) bool { return slices.Contains(ids, e.ID) }
	es.all = slices.DeleteFunc(es.all, isGone)
	es.seen = slices.DeleteFunc(slices.Clone(es.seen), isGone)
}

// setPassengers says who rides the entity now; the others have got off.
func (es *Entities) setPassengers(id int, passengers []int) {
	vehicle := es.get(id)
	if vehicle == nil {
		return
	}
	for _, e := range es.all {
		if slices.Contains(passengers, e.ID) && e != vehicle {
			e.Vehicle = vehicle
		} else if e.Vehicle == vehicle {
			e.position = e.Position() // until the server says where they are
			e.Vehicle = nil
		}
	}
}

// move by 1/4096 of a block. The server counts from a position rounded to the same units.
func (e *Entity) move(delta [3]int) {
	for i, p := range []*float64{&e.position.X, &e.position.Y, &e.position.Z} {
		if delta[i] != 0 {
			*p = (math.Floor(float64(*p*4096)+0.5) + float64(delta[i])) / 4096
		}
	}
}
