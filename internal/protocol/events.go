package protocol

import (
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// Event is something that came from the server, or that happened to the connection. Nobody changes it any more, so it
// can go to other threads. Angles are in degrees, velocities in blocks per tick.
type Event interface{ event() }

// ---- the connection

// GameStarted comes when the server has told everything that it tells before the game. Login is the next.
type GameStarted struct {
	Game       *Game // for what the bot does, until GameEnded or Disconnected
	UUID       wire.UUID
	Registries Registries
	Tags       Tags
}

// GameEnded means that the server configures the player again. The game goes on with the next GameStarted.
type GameEnded struct{}

// Disconnected ends every connection, also one in which no game has started.
type Disconnected struct{ Ending }

// TagsChanged during the game. All of them are here, also those that are the same.
type TagsChanged struct{ Tags Tags }

// chunksEnd is for the connection itself: what comes before it is in the hands of the tick, so the server can send more.
type chunksEnd struct{ game *Game }

// ---- the bot

type Login struct {
	Entity    int // the number of the bot
	Dimension Dimension
	GameMode  int
}

type Respawn struct {
	Dimension      Dimension
	GameMode       int
	KeepAttributes bool
	KeepData       bool
}

// Relative says which values of a teleport are an addition to the current ones.
type Relative int

const (
	RelativeX Relative = 1 << iota
	RelativeY
	RelativeZ
	RelativeYaw
	RelativePitch
	RelativeVelocityX
	RelativeVelocityY
	RelativeVelocityZ
	RotatesVelocity // the current one turns with the player
)

func (r Relative) Has(flag Relative) bool { return r&flag != 0 }

// PlayerPosition has to be answered by Game.AcceptTeleport.
type PlayerPosition struct {
	Teleport   int
	Position   geom.Vec
	Velocity   geom.Vec
	Yaw, Pitch float64
	Relative   Relative
}

type PlayerRotation struct {
	Yaw, Pitch                 float64
	RelativeYaw, RelativePitch bool
}

// PlayerLookAt turns the bot to a point, from its eyes or from its feet. When it is an entity, the point is where it was.
type PlayerLookAt struct {
	FromEyes bool
	Point    geom.Vec
}

type SetHealth struct {
	Health     float64
	Food       int
	Saturation float64
}

type SetExperience struct {
	Progress float64 // to the next level, up to 1
	Level    int
	Total    int
}

const (
	GameModeChanged = 3 // among the kinds of GameEvent
	gameWon         = 4
)

// GameEvent is a change of the game mode, rain and so on.
type GameEvent struct {
	Kind  int
	Value float64
}

// SetTime has the ticks since the world began, and some of the clocks.
type SetTime struct {
	GameTime int64
	Clocks   map[string]Clock // by the name without "minecraft:", "overworld" has day and night
}

// Clock runs with the game time: Ticks + Part + passed*Rate.
type Clock struct {
	Ticks      int64
	Part, Rate float64
}

type UpdateMobEffect struct {
	Entity   int
	Effect   string // see gamedata.Effects
	Strength int    // 0 is the weakest
	Duration int    // in ticks, -1 without an end
}

type RemoveMobEffect struct {
	Entity int
	Effect string
}

type UpdateAttributes struct {
	Entity     int
	Attributes []Attribute // only those that have changed
}

type Attribute struct {
	Name      string // see gamedata.Attributes
	Base      float64
	Modifiers []Modifier
}

// ---- players and chat

// PlayerInfoUpdate is about players in the list of the server, also those that the bot does not see.
type PlayerInfoUpdate struct{ Players []PlayerInfo }

type PlayerInfo struct {
	UUID     wire.UUID
	Name     string // empty when the server does not say it now
	GameMode int    // -1 when the server does not say it now
}

type PlayerInfoRemove struct{ Players []wire.UUID }

type PlayerChat struct {
	Sender   wire.UUID
	Message  string
	Type     string // without "minecraft:", for example chat; empty when it is not in the registry
	IsSigned bool
}

type SystemChat struct {
	Message   string
	IsOverlay bool // shown above the slots, not in the chat
}

// ---- blocks

type LevelChunk struct {
	Chunk  *grid.Chunk
	Signs  []Sign
	Data   []BlockData // of all blocks that have some, also of the signs
	Biomes Biomes
	Light  Light
	Wrong  error // what of data, biomes and light could not be read and is missing; the blocks are all here
}

// Sign has the text of its front.
type Sign struct {
	Cell  geom.Cell
	Lines [4]string
}

type ForgetLevelChunk struct{ Column grid.Column }

// BlocksChanged is a change of one block or of more in one tick.
type BlocksChanged struct{ Changes []BlockChange }

type BlockChange struct {
	Cell  geom.Cell
	State int
}

// SignChanged has the data of the sign too, with the text of its back. For other blocks there is BlockDataChanged.
type SignChanged struct {
	Sign
	Data BlockData
}

// BlockChangedAck says that everything that the bot did to blocks up to this number is done. The blocks came before it.
type BlockChangedAck struct{ Sequence int }

// ---- entities

type AddEntity struct {
	Entity              int
	UUID                wire.UUID
	Type                int // index to gamedata.Entities
	Position            geom.Vec
	Velocity            geom.Vec
	Yaw, Pitch, HeadYaw float64
	Extra               int // depends on the kind, for example the state of a falling block
}

type RemoveEntities struct{ Entities []int }

// MoveEntity by a part of a block, or a turn, or both. The move is in 1/4096 of a block, so that no error adds up.
type MoveEntity struct {
	Entity int
	Delta  [3]int
	Look   *Look // nil when it has not changed
}

type Look struct{ Yaw, Pitch float64 }

type RotateHead struct {
	Entity  int
	HeadYaw float64
}

type EntityPositionSync struct {
	Entity              int
	Position            geom.Vec
	Yaw, Pitch, HeadYaw float64
}

type TeleportEntity struct {
	Entity     int
	Position   geom.Vec
	Velocity   geom.Vec
	Yaw, Pitch float64
	Relative   Relative
}

type SetPassengers struct {
	Vehicle    int
	Passengers []int
}

// SetEntityLink is a lead. Holder is 0 when nobody holds it any more.
type SetEntityLink struct{ Entity, Holder int }

type SetEntityMotion struct {
	Entity   int
	Velocity geom.Vec
}

type AddEntityMotion struct {
	Entity   int
	Velocity geom.Vec
}

// SetEntityData has only the fields that have changed. See FieldNames.
type SetEntityData struct {
	Entity int
	Fields []Field
}

// SetEquipment is what the entity holds and wears now, only the slots that have changed.
type SetEquipment struct {
	Entity    int
	Equipment []Equipment
}

type Equipment struct {
	Slot  string // mainhand, offhand, feet, legs, chest, head, body or saddle
	Stack Stack
}

// TakeItemEntity means that somebody has picked up an item from the ground, or an arrow or a ball of experience.
type TakeItemEntity struct{ Entity, Taker, Count int }

// DamageEvent says who has hurt an entity. An arrow is the direct cause and who shot it the attacker.
type DamageEvent struct {
	Entity   int
	Kind     string // without "minecraft:"; empty when it is not in the registry
	Attacker int    // -1 when nobody did it
	Direct   int
	Position *geom.Vec // nil when it did not come from a place
}

// ---- inventory

type ContainerSetContent struct {
	Window  int
	State   int
	Slots   []Stack
	Carried Stack
}

type ContainerSetSlot struct {
	Window int
	State  int
	Slot   int
	Stack  Stack
}

type SetPlayerInventory struct {
	Index int
	Stack Stack
}

type SetCursorItem struct{ Stack Stack }

type SetHeldSlot struct{ Slot int }

type OpenScreen struct {
	Window int
	Menu   string // see gamedata.Menus
	Title  string
}

type MountScreenOpen struct {
	Window  int
	Columns int
	Entity  int
}

type ContainerClose struct{ Window int }

// ContainerSetData is a number that the window shows, for example how far a furnace is.
type ContainerSetData struct {
	Window int
	Index  int
	Value  int
}

func (GameStarted) event()         {}
func (GameEnded) event()           {}
func (Disconnected) event()        {}
func (TagsChanged) event()         {}
func (chunksEnd) event()           {}
func (Login) event()               {}
func (Respawn) event()             {}
func (PlayerPosition) event()      {}
func (PlayerRotation) event()      {}
func (PlayerLookAt) event()        {}
func (SetHealth) event()           {}
func (SetExperience) event()       {}
func (GameEvent) event()           {}
func (SetTime) event()             {}
func (UpdateMobEffect) event()     {}
func (RemoveMobEffect) event()     {}
func (UpdateAttributes) event()    {}
func (PlayerInfoUpdate) event()    {}
func (PlayerInfoRemove) event()    {}
func (PlayerChat) event()          {}
func (SystemChat) event()          {}
func (LevelChunk) event()          {}
func (ForgetLevelChunk) event()    {}
func (BlocksChanged) event()       {}
func (SignChanged) event()         {}
func (BlockChangedAck) event()     {}
func (AddEntity) event()           {}
func (RemoveEntities) event()      {}
func (MoveEntity) event()          {}
func (RotateHead) event()          {}
func (EntityPositionSync) event()  {}
func (TeleportEntity) event()      {}
func (SetPassengers) event()       {}
func (SetEntityLink) event()       {}
func (SetEntityMotion) event()     {}
func (AddEntityMotion) event()     {}
func (SetEntityData) event()       {}
func (SetEquipment) event()        {}
func (TakeItemEntity) event()      {}
func (DamageEvent) event()         {}
func (ContainerSetContent) event() {}
func (ContainerSetSlot) event()    {}
func (SetPlayerInventory) event()  {}
func (SetCursorItem) event()       {}
func (SetHeldSlot) event()         {}
func (OpenScreen) event()          {}
func (MountScreenOpen) event()     {}
func (ContainerClose) event()      {}
func (ContainerSetData) event()    {}
