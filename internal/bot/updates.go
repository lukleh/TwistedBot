package bot

import (
	"fmt"
	"maps"
	"runtime/debug"
	"slices"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/wire"
)

var updatesLog = logbook.Log("UPDATES")

// Apply what the server says, in the order in which it came.
func (b *Bot) Apply(events ...protocol.Event) {
	for _, event := range events {
		b.apply(event)
	}
}

// apply makes the change that the server says, and then the plugins hear about it. A bug here means that the world is
// not what the bot thinks, so the connection is made again.
func (b *Bot) apply(event protocol.Event) {
	defer func() {
		if p := recover(); p != nil {
			updatesLog.Msg("bug in %T: %v\n%s", event, p, debug.Stack())
			b.Scene("bug", fmt.Sprintf("%T: %v", event, p))
			b.Game.Fail(event, fmt.Errorf("%v", p))
		}
	}()
	b.change(event)
	b.fire(event)
}

func (b *Bot) change(event protocol.Event) {
	switch e := event.(type) {

	// ---- the connection
	case protocol.GameStarted:
		b.Game, b.uuid, b.Tags, b.Registries = e.Game, e.UUID, e.Tags, e.Registries
	case protocol.TagsChanged:
		b.Tags = e.Tags
	case protocol.GameEnded:
		b.LoggedIn = false
	case protocol.Disconnected:
		b.LoggedIn = false
		b.Game = noGame()
		clear(b.players)
		b.Chat.clear()
		b.Inventory = newInventory(b)
		b.newSurroundings(b.Dimension)

	// ---- the bot
	case protocol.Login:
		updatesLog.Msg("logged in, eid %d, game mode %d", e.Entity, e.GameMode)
		b.ID, b.LoggedIn = e.Entity, true
		b.Status = newStatus()
		b.Status.GameMode = GameMode(e.GameMode)
		clear(b.players)
		b.Inventory, b.Clock = newInventory(b), DayClock{}
		b.newSurroundings(b.dimension(e.Dimension))
	case protocol.Respawn:
		b.respawned(e)
	case protocol.PlayerPosition:
		b.teleported(e)
	case protocol.PlayerRotation:
		b.Body.Yaw = added(e.Yaw, b.Body.Yaw, e.RelativeYaw)
		b.Body.Pitch = max(-90, min(90, added(e.Pitch, b.Body.Pitch, e.RelativePitch)))
	case protocol.PlayerLookAt:
		start := b.Body.Position
		if e.FromEyes {
			start = b.Body.Eyes()
		}
		b.Body.Yaw, b.Body.Pitch = e.Point.Sub(start).Angles()
	case protocol.GameEvent:
		if e.Kind == protocol.GameModeChanged {
			b.Status.GameMode = GameMode(int(e.Value))
		}
	case protocol.SetTime:
		b.Clock.advance(int(e.GameTime))
		b.GameTime = int(e.GameTime)
		if clock, ok := e.Clocks["overworld"]; ok {
			b.Clock.set(int(clock.Ticks), clock.Part, clock.Rate)
		}
	case protocol.SetExperience:
		b.Status.Level, b.Status.LevelProgress = e.Level, e.Progress
	case protocol.UpdateMobEffect:
		if e.Entity == b.ID {
			b.Status.Effects[e.Effect] = e.Strength
			if delete(b.Status.EffectEnds, e.Effect); e.Duration >= 0 {
				b.Status.EffectEnds[e.Effect] = b.Ticks + e.Duration
			}
		}
	case protocol.RemoveMobEffect:
		if e.Entity == b.ID {
			delete(b.Status.Effects, e.Effect)
			delete(b.Status.EffectEnds, e.Effect)
		}
	case protocol.SetHealth:
		b.Status.Health, b.Status.Food, b.Status.Saturation = e.Health, e.Food, e.Saturation
		b.Status.IsKnown = true
		if e.Health > 0 {
			b.Jobs.onAlive()
		} else if !b.IsDead {
			b.IsDead, b.respawnAt = true, b.Ticks+respawnTicks
			logbook.Log("BOT_ENTITY").Msg("I am dead")
			b.Scene("death", b.debugging.hurtBy)
			b.fire(Died{})
			b.Jobs.onDeath()
		}
	case protocol.UpdateAttributes:
		if e.Entity == b.ID {
			for _, attribute := range e.Attributes {
				modifiers := make([]physics.Modifier, len(attribute.Modifiers))
				for i, m := range attribute.Modifiers {
					modifiers[i] = physics.Modifier{ID: m.Name, Amount: m.Amount, Operation: physics.Operation(m.Operation)}
				}
				b.Body.Attributes.Update(attribute.Name, attribute.Base, modifiers)
			}
		}

	// ---- players and chat
	case protocol.PlayerInfoUpdate:
		for _, player := range e.Players {
			known, ok := b.players[player.UUID]
			if player.Name == "" {
				player.Name = known.Name
			}
			if player.GameMode < 0 && ok {
				player.GameMode = known.GameMode
			}
			b.players[player.UUID] = player
		}
	case protocol.PlayerInfoRemove:
		for _, uuid := range e.Players {
			delete(b.players, uuid)
		}
	case protocol.PlayerChat:
		b.heard(e)
	case protocol.SystemChat:
		updatesLog.Msg("server: %s", e.Message)
		if e.IsOverlay {
			b.Status.Overlay = e.Message
		}

	// ---- blocks
	case protocol.LevelChunk:
		b.loadChunk(e.Chunk)
		for _, sign := range e.Signs {
			b.Signs.update(sign.Cell, sign.Lines)
		}
	case protocol.ForgetLevelChunk:
		b.unloadChunk(e.Column)
	case protocol.BlocksChanged:
		b.blocksChanged(e.Changes)
	case protocol.SignChanged:
		b.Signs.update(e.Cell, e.Lines)
	case protocol.BlockChangedAck:
		b.Acknowledged = e.Sequence

	// ---- entities
	case protocol.AddEntity:
		entity := b.Entities.add(e, b.players)
		b.noticed(entity, false)
		if b.fallsOutOfMine(entity) && b.Entities.Get(entity.ID) == nil {
			entity.fallsTill = b.Ticks + ticksOfFall
			b.noticed(entity, true)
		}
		b.vehicleCame(entity)
	case protocol.RemoveEntities:
		b.Entities.remove(e.Entities)
		if b.Vehicle != nil && slices.Contains(e.Entities, b.Vehicle.ID) {
			b.gotOff()
		}
	case protocol.SetPassengers:
		b.Entities.setPassengers(e.Vehicle, e.Passengers)
		b.passengersChanged(e)
	case protocol.SetEntityMotion:
		if e.Entity == b.ID {
			b.Body.Velocity = e.Velocity
		} else if entity := b.Entities.get(e.Entity); entity != nil {
			entity.Velocity = e.Velocity
		}
	case protocol.AddEntityMotion:
		if e.Entity == b.ID {
			b.Body.Velocity = b.Body.Velocity.Add(e.Velocity)
		} else if entity := b.Entities.get(e.Entity); entity != nil {
			entity.Velocity = entity.Velocity.Add(e.Velocity)
		}
	case protocol.DamageEvent:
		b.hurt(e)
		if e.Entity == b.ID {
			by, at := "nobody that I see", "?"
			if entity := b.Entities.get(e.Attacker); entity != nil {
				by, at = entity.Name, entity.Position().String()
				b.noticed(entity, true)
			}
			b.Status.LastHarm = &Harm{b.Ticks, e.Kind, b.Entities.Get(e.Attacker), b.Entities.Get(e.Direct), e.Position}
			updatesLog.Msg("hit by %s at %s, I am at %v, my health was %v, kind %s", by, at, b.Body.Position, b.Status.Health, e.Kind)
		}
	case protocol.TakeItemEntity:
		b.taken(e)
	case protocol.SetEntityData:
		if e.Entity == b.ID {
			addFields(b.Status.Data, playerType, e.Fields)
		} else if entity := b.Entities.get(e.Entity); entity != nil {
			addFields(entity.Data, entity.Type, e.Fields)
		}
	default:
		b.changeEntity(event)
		b.changeInventory(event)
	}
	b.changeAround(event)
}

func (b *Bot) changeEntity(event protocol.Event) {
	switch e := event.(type) {
	case protocol.MoveEntity:
		if entity := b.Entities.get(e.Entity); entity != nil {
			entity.move(e.Delta)
			if e.Look != nil {
				entity.BodyYaw, entity.Pitch = e.Look.Yaw, e.Look.Pitch
			}
		}
	case protocol.RotateHead:
		if entity := b.Entities.get(e.Entity); entity != nil {
			entity.Yaw = e.HeadYaw
		}
	case protocol.EntityPositionSync:
		if entity := b.Entities.get(e.Entity); entity != nil {
			entity.position, entity.BodyYaw, entity.Pitch, entity.Yaw = e.Position, e.Yaw, e.Pitch, e.HeadYaw
		}
	case protocol.TeleportEntity:
		if entity := b.Entities.get(e.Entity); entity != nil {
			now := pose{entity.Position(), entity.Velocity, entity.BodyYaw, entity.Pitch}
			now = now.after(pose{e.Position, e.Velocity, e.Yaw, e.Pitch}, e.Relative)
			entity.position, entity.Velocity, entity.BodyYaw, entity.Pitch = now.position, now.velocity, now.yaw, now.pitch
		}
	case protocol.SetEntityLink:
		if entity := b.Entities.get(e.Entity); entity != nil {
			entity.IsOnLead, entity.Holder = e.Holder != 0, e.Holder
		}
	case protocol.SetEquipment:
		if entity := b.Entities.get(e.Entity); entity != nil {
			for _, equipment := range e.Equipment {
				entity.Equipment[equipment.Slot] = equipment.Stack
			}
		}
	}
}

func (b *Bot) changeInventory(event protocol.Event) {
	switch e := event.(type) {
	case protocol.ContainerSetContent:
		b.Inventory.setAll(e)
	case protocol.ContainerSetSlot:
		b.Inventory.setOne(e)
	case protocol.SetPlayerInventory:
		b.Inventory.setByIndex(e)
	case protocol.SetCursorItem:
		b.Inventory.Cursor = e.Stack
	case protocol.SetHeldSlot:
		b.Inventory.ActiveSlot = max(0, min(8, e.Slot))
	case protocol.OpenScreen:
		b.Inventory.opened(e.Window, e.Menu)
	case protocol.MountScreenOpen:
		b.Inventory.opened(e.Window, "")
	case protocol.ContainerClose:
		b.Inventory.windowClosed()
	case protocol.ContainerSetData:
		if w := b.Inventory.Window; w != nil && w.ID == e.Window {
			w.Data[e.Index] = e.Value
		}
	}
}

func addFields(data map[string]any, kind int, fields []protocol.Field) {
	named, err := protocol.FieldNames(kind, fields)
	if err != nil { // of a newer server; without them the bot goes on
		updatesLog.Msg("cannot use what the server says of an entity: %v", err)
		return
	}
	maps.Copy(data, named)
}

func (b *Bot) respawned(e protocol.Respawn) {
	b.Inventory.CloseWindow()
	b.Inventory.Unanswered = 0 // the server ignores the clicks of the dead
	old := b.Body
	b.newSurroundings(b.dimension(e.Dimension))
	if e.KeepData { // the next position of the bot can be relative to it
		b.Body.Velocity, b.Body.Yaw, b.Body.Pitch = old.Velocity, old.Yaw, old.Pitch
	} else {
		clear(b.Status.Data)
		clear(b.Status.Cooldowns) // through a portal the server keeps them, and does not say them again
	}
	b.Status.GameMode = GameMode(e.GameMode)
	clear(b.Status.Effects) // the server sends them again
	clear(b.Status.EffectEnds)
	b.Status.LastHarm = nil
	if e.KeepAttributes { // but not these
		b.Body.Attributes = old.Attributes
	}
	b.Game.Hold(b.Inventory.ActiveSlot) // after a death the server does not say which one it is
}

// pose is what a teleport changes.
type pose struct {
	position, velocity geom.Vec
	yaw, pitch         float64
}

func added(given, current float64, isRelative bool) float64 {
	if isRelative {
		return given + current
	}
	return given
}

// after a teleport. The flags say what of the given values is an addition to the current ones.
func (p pose) after(given pose, relative protocol.Relative) pose {
	yaw := added(given.yaw, p.yaw, relative.Has(protocol.RelativeYaw))
	pitch := max(-90, min(90, added(given.pitch, p.pitch, relative.Has(protocol.RelativePitch))))
	velocity := p.velocity
	if relative.Has(protocol.RotatesVelocity) {
		velocity = velocity.Rotated(p.yaw-yaw, p.pitch-pitch)
	}
	sum := func(given, current geom.Vec, x, y, z protocol.Relative) geom.Vec {
		return geom.Vec{X: added(given.X, current.X, relative.Has(x)), Y: added(given.Y, current.Y, relative.Has(y)),
			Z: added(given.Z, current.Z, relative.Has(z))}
	}
	return pose{sum(given.position, p.position, protocol.RelativeX, protocol.RelativeY, protocol.RelativeZ),
		sum(given.velocity, velocity, protocol.RelativeVelocityX, protocol.RelativeVelocityY, protocol.RelativeVelocityZ), yaw, pitch}
}

func (b *Bot) teleported(e protocol.PlayerPosition) {
	now := pose{b.Body.Position, b.Body.Velocity, b.Body.Yaw, b.Body.Pitch}
	now = now.after(pose{e.Position, e.Velocity, e.Yaw, e.Pitch}, e.Relative)
	updatesLog.Msg("received location %v", now.position)
	b.Body.Position, b.Body.Velocity, b.Body.Yaw, b.Body.Pitch = now.position, now.velocity, now.yaw, now.pitch
	b.isPlaced = true
	b.Game.AcceptTeleport(e.Teleport, now.position, now.yaw, now.pitch)
}

// heard: what is said in other ways, such as by /say or to a team, does not come from who it seems.
func (b *Bot) heard(e protocol.PlayerChat) {
	name := b.players[e.Sender].Name
	if e.Sender == b.uuid || name == "" || e.Type != "chat" && e.Type != "msg_command_incoming" {
		return
	}
	if b.Commander.Is(name) {
		chatLog.Msg("in # <%s> %s", name, e.Message)
		b.Obey(e.Message)
	}
	b.fire(Heard{name, e.Message})
}

// taken: the count is what was left. When a player has taken a part before, the server has not said so.
func (b *Bot) taken(e protocol.TakeItemEntity) {
	entity := b.Entities.get(e.Entity)
	if entity == nil {
		return
	}
	stack, ok := entity.Item()
	if !ok {
		return
	}
	if entity.isTold && e.Taker == b.ID {
		tellOfDrop(entity, "picked up")
	} else if entity.isTold {
		tellOfDrop(entity, "somebody else takes it")
	}
	if e.Taker == b.ID {
		b.Inventory.PickedUp[stack.Name()] += e.Count
	}
	if stack.Count > e.Count {
		stack.Count -= e.Count
		entity.Data["item"] = stack
	}
}

// dimension has the name and what the bot knows of the signs there. They stay, players expect the bot to know them.
func (b *Bot) dimension(d protocol.Dimension) Dimension {
	if b.signs[d.Name] == nil {
		b.signs[d.Name] = &Signs{}
	}
	return d
}

// newSurroundings: the bot has joined, died or gone through a portal, or is not connected any more. The server sends
// again what is around.
func (b *Bot) newSurroundings(dimension Dimension) {
	b.newSight() // it keeps what it has seen in the old dimension
	b.Dimension, b.Signs, b.Entities = dimension, b.signs[dimension.Name], &Entities{}
	b.newAround()
	b.Body, b.Vehicle = physics.New(geom.Vec{}), nil
	b.isPlaced, b.IsDead, b.isLoaded, b.toldSprint, b.toldKeys = false, false, false, false, nil
	b.Jobs.restart()
	if b.LoggedIn {
		logbook.Log("WORLD").Msg("dimension %s", dimension.Name)
	}
	b.fire(NewSurroundings{})
}

func noGame() *protocol.Game {
	return protocol.NewGame(func(string, []byte) {}, func(protocol.Event, error) {})
}

// PlayerNames are those in the list of the server.
func (b *Bot) PlayerNames() (names []string) {
	for _, player := range b.players {
		names = append(names, player.Name)
	}
	slices.Sort(names)
	return names
}

func (b *Bot) player(name string) (protocol.PlayerInfo, bool) {
	for _, player := range b.players {
		if (&Commander{Name: name}).Is(player.Name) {
			return player, true
		}
	}
	return protocol.PlayerInfo{}, false
}

type players = map[wire.UUID]protocol.PlayerInfo
