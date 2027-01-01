package protocol

import (
	"fmt"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// What the server says about the world around the bot besides blocks and entities. The layouts are proven by
// testdata/packets.txt, which the official server has written.

// ---- the dimension

// Dimension with what holds in it.
type Dimension struct {
	Name string // without "minecraft:"
	MinY int

	Type            string // of its kind, several can have the same
	Height          int    // in blocks from MinY
	LogicalHeight   int    // the same for portals and for teleports by fruit
	SeaLevel        int
	Scale           float64 // one block here is so many in the overworld
	HasSky          bool    // light from it
	HasCeiling      bool
	HasFixedTime    bool
	HasDragon       bool
	AmbientLight    float64 // from 0 to 1, what one sees without any light
	SpawnLight      int     // monsters can appear with so much light of blocks
	WaterEvaporates bool
	FastLava        bool
	PiglinsZombify  bool
	gamedata.DimensionRules
}

// Top is the first block above the world.
func (d Dimension) Top() int { return d.MinY + d.Height }

// HasWeather is false where it never rains. [Level.canHaveWeather]
func (d Dimension) HasWeather() bool { return d.HasSky && !d.HasCeiling && d.Name != "the_end" }

func asFloat(value any) float64 {
	switch v := value.(type) {
	case int8:
		return float64(v)
	case int16:
		return float64(v)
	case int32:
		return float64(v)
	case int64:
		return float64(v)
	case float32:
		return float64(v)
	case float64:
		return v
	}
	return 0
}

// describe from the registry. What a server does not say is as usual.
func (d *Dimension) describe(properties map[string]any) {
	number := func(name string) float64 { return asFloat(properties[name]) }
	is := func(name string) bool { return number(name) != 0 }
	d.Height, d.LogicalHeight = int(number("height")), int(number("logical_height"))
	d.Scale, d.AmbientLight = number("coordinate_scale"), number("ambient_light")
	d.HasSky, d.HasCeiling = is("has_skylight"), is("has_ceiling")
	d.HasFixedTime, d.HasDragon = is("has_fixed_time"), is("has_ender_dragon_fight")
	d.SpawnLight = int(number("monster_spawn_block_light_limit"))
	attributes, _ := properties["attributes"].(map[string]any)
	attribute := func(name string, usually bool) bool {
		value, ok := attributes["minecraft:gameplay/"+name]
		if !ok {
			return usually
		}
		return asFloat(value) != 0
	}
	d.WaterEvaporates, d.FastLava = attribute("water_evaporates", false), attribute("fast_lava", false)
	d.PiglinsZombify = attribute("piglins_zombify", true)
	d.DimensionRules = gamedata.RulesOf(d.Type)
}

// Difficulty with the numbers of the server.
type Difficulty int

const (
	Peaceful Difficulty = iota
	Easy
	Normal
	Hard
)

func (d Difficulty) String() string {
	if d < Peaceful || d > Hard {
		return "unknown difficulty"
	}
	return [...]string{"peaceful", "easy", "normal", "hard"}[d]
}

type DifficultyChanged struct {
	Difficulty Difficulty
	IsLocked   bool // nobody can change it any more
}

// SpawnMoved is the place where new players start and where a compass points.
type SpawnMoved struct {
	Dimension string
	Cell      geom.Cell
	Yaw       float64
	Pitch     float64
}

// Kinds of GameEvent about weather. The value is from 0 to 1 and changes slowly. That rain starts or ends comes too, but
// the server itself goes by the level, see Rains.
const (
	RainLevel    = 7
	ThunderLevel = 8
)

// ---- what one hears and sees for a moment

// Sound at a place.
type Sound struct {
	Name          string // without "minecraft:", for example "entity.creeper.primed"
	Source        string // one of gamedata.SoundSources
	Position      geom.Vec
	Volume, Pitch float64
	Range         float64 // blocks, 0 when it depends on the volume
}

// EntitySound comes from an entity and moves with it.
type EntitySound struct {
	Name          string
	Source        string
	Entity        int
	Volume, Pitch float64
	Range         float64
}

func readSound(r *reader) (name string, reach float64) {
	number := r.VarInt()
	if number == 0 {
		name = plain(r.String())
		if fixed := wire.Optional(r.Reader, r.float); fixed != nil {
			reach = *fixed
		}
		return name, reach
	}
	if number < 0 || number > len(gamedata.Sounds) {
		r.Fail("unknown sound %d", number-1)
		return "", 0
	}
	return gamedata.Sounds[number-1], 0
}

func readPlaceSound(r *reader) Event {
	var out Sound
	out.Name, out.Range = readSound(r)
	out.Source = r.nameOf("source of a sound", gamedata.SoundSources)
	eighth := func() float64 { return float64(r.I32()) / 8 }
	out.Position = geom.Vec{X: eighth(), Y: eighth(), Z: eighth()}
	out.Volume, out.Pitch = r.float(), r.float()
	r.I64() // which of its variants
	return out
}

func readEntitySound(r *reader) Event {
	var out EntitySound
	out.Name, out.Range = readSound(r)
	out.Source, out.Entity = r.nameOf("source of a sound", gamedata.SoundSources), r.VarInt()
	out.Volume, out.Pitch = r.float(), r.float()
	r.I64()
	return out
}

// Explosion has already happened. What it did to blocks, to health and to the velocity of the bot comes in other events.
type Explosion struct {
	Center geom.Vec
	Radius float64
	Blocks int    // broken
	Sound  string // empty for a silent one
}

func readExplosion(r *reader) Event {
	out := Explosion{Center: r.vec(), Radius: r.float(), Blocks: int(r.I32())}
	optional(particle)(r)
	if r.Bool() {
		out.Sound, _ = readSound(r)
	}
	list(all(particle, float32s, float32s, varInt))(r) // what, scale, speed and how often
	return out
}

// EntityEvent is something short that has no number of its own on the wire, such as hearts over an animal.
type EntityEvent struct {
	Entity int
	Kind   int // one of the next, or another one; the meaning of some depends on the kind of the entity
}

const (
	EntityDies       = 3
	TamingFailed     = 6
	Tamed            = 7
	UseEnds          = 9 // the bot has eaten or drunk
	VillagerAngry    = 13
	VillagerHappy    = 14
	ZombieIsCured    = 16 // begins to turn into a villager
	InLove           = 18
	SavedByTotem     = 35
	MainHandBreaks   = 47 // what it held there
	OffHandBreaks    = 48
	HeadBreaks       = 49
	ChestBreaks      = 50
	LegsBreak        = 51
	FeetBreak        = 52
	HandsSwapped     = 55
	EntityDisappears = 60 // in smoke, after its death
	BodyArmourBreaks = 65
	SaddleBreaks     = 68
)

// LevelEvent is a sound or a sight at a place: a broken block, a door, a dispenser.
type LevelEvent struct {
	Kind     int
	Cell     geom.Cell
	Data     int  // depends on the kind
	IsGlobal bool // everybody hears it, such as the end of the dragon
}

// BlockEvent is what a block does: how many look into the chest, how a piston moves, which note plays.
type BlockEvent struct {
	Cell  geom.Cell
	Kind  int
	Value int
	Block string
}

func readBlockEvent(r *reader) Event {
	out := BlockEvent{Cell: r.Position(), Kind: int(r.U8()), Value: int(r.U8())}
	number := r.VarInt()
	if number < 0 || number >= len(gamedata.Blocks) {
		r.Fail("unknown block %d", number)
		return out
	}
	out.Block = gamedata.Blocks[number].Name
	return out
}

// ---- light

// Light of a chunk, or a change of it. The one without maps is not known. Sections are numbered from the one below the lowest of the chunk. One that is in
// neither of the maps has not been sent, or has not changed. Nobody changes the maps any more.
type Light struct{ Sky, Block map[int]LightSection }

// LightSection has half a byte for each block, ordered as in grid.Section. nil is without light.
type LightSection []byte

func (s LightSection) at(index int) int {
	if s == nil {
		return 0
	}
	return int(s[index/2]) >> (index % 2 * 4) & 15
}

const lightSize = 2048

func (l Light) IsKnown() bool { return l.Sky != nil }

func readLight(r *reader) Light {
	bitSet := func() (numbers []int) {
		for i, eight := range r.Bytes(r.VarInt()) {
			for bit := range 8 {
				if eight>>bit&1 != 0 {
					numbers = append(numbers, i*8+bit)
				}
			}
		}
		return numbers
	}
	sky, block, noSky, noBlock := bitSet(), bitSet(), bitSet(), bitSet()
	sections := func(with, without []int) map[int]LightSection {
		out := make(map[int]LightSection, len(with)+len(without))
		for _, number := range without {
			out[number] = nil
		}
		count := r.Count()
		if count != len(with) {
			r.Fail("light of %d sections instead of %d", count, len(with))
		}
		for _, number := range with {
			data := r.Bytes(r.VarInt())
			if r.Err() == nil && len(data) != lightSize {
				r.Fail("light of a section in %d bytes", len(data))
			}
			if r.Err() != nil {
				break
			}
			out[number] = slices.Clone(data)
		}
		return out
	}
	out := Light{Sky: sections(sky, noSky)}
	out.Block = sections(block, noBlock)
	return out
}

// With is the light after a change.
func (l Light) With(change Light) Light {
	merged := func(old, now map[int]LightSection) map[int]LightSection {
		out := make(map[int]LightSection, len(old)+len(now))
		for _, some := range []map[int]LightSection{old, now} {
			for number, section := range some {
				out[number] = section
			}
		}
		return out
	}
	return Light{merged(l.Sky, change.Sky), merged(l.Block, change.Block)}
}

func lightPlace(cell geom.Cell, minY int) (section, index int) {
	up := cell.Y - minY
	return up>>4 + 1, up&15<<8 | cell.Z&15<<4 | cell.X&15
}

// BlockAt is the light of torches and the like, from 0 to 15.
func (l Light) BlockAt(cell geom.Cell, minY int) int {
	section, index := lightPlace(cell, minY)
	return l.Block[section].at(index)
}

// SkyAt is the light of the sky at noon without clouds, from 0 to 15. The server does not send sections of nothing but
// air: there it is as at the bottom of the next one above, and above the last one the sky is open.
// Only for a dimension that HasSky: for another one no sections come, which looks the same as an open sky.
// [SkyLightSectionStorage.getLightValue]
func (l Light) SkyAt(cell geom.Cell, minY int) int {
	section, index := lightPlace(cell, minY)
	highest := math.MinInt
	for number := range l.Sky {
		highest = max(highest, number)
	}
	for ; section <= highest; section++ {
		if levels, ok := l.Sky[section]; ok {
			return levels.at(index)
		}
		index &= 0xff // the bottom
	}
	return 15
}

// LightChanged is for the sections that are in it. The server sends it only for the chunks at the edge of what it sends;
// for the others the official client computes the light itself.
type LightChanged struct {
	Column grid.Column
	Light  Light
}

// ---- biomes

// Biomes of the sections of a chunk, from the lowest one.
type Biomes []BiomeSection

type BiomeSection struct {
	single int      // -1 when nobody knows
	all    []uint16 // nil when all blocks are in the single one
}

// At is an index to the registry worldgen/biome, -1 out of the world and where it is not known.
func (b Biomes) At(cell geom.Cell, minY int) int {
	up := cell.Y - minY
	number := up >> 4
	if number < 0 || number >= len(b) {
		return -1
	}
	if b[number].all == nil {
		return b[number].single
	}
	return int(b[number].all[up&15<<8|cell.Z&15<<4|cell.X&15])
}

// readBiomes: they come like the blocks, one for each. (Older versions had one for 4x4x4 blocks.) The error is for
// biomes that make no sense. What comes after them can be read all the same.
func readBiomes(r *wire.Reader) (BiomeSection, error) {
	size := int(r.U8())
	if size == 0 {
		return BiomeSection{single: r.VarInt()}, nil
	}
	var palette []int
	if size <= 8 {
		palette = wire.List(r, r.VarInt)
	}
	if size > 64 {
		r.Fail("biomes with %d bits", size)
		return BiomeSection{single: -1}, r.Err()
	}
	var wrong error
	if size > 16 {
		wrong = fmt.Errorf("biomes with %d bits", size)
	}
	out := BiomeSection{all: make([]uint16, 16*16*16)}
	perLong, mask := 64/size, uint64(1)<<size-1
	for i := 0; i < len(out.all) && r.Err() == nil; i += perLong {
		long := r.U64()
		for n := i; n < min(i+perLong, len(out.all)); n++ {
			value := int(long & mask)
			long >>= size
			if size <= 8 {
				if value >= len(palette) {
					wrong = fmt.Errorf("biome %d in a section that has %d", value, len(palette))
					continue
				}
				value = palette[value]
			}
			out.all[n] = uint16(value)
		}
	}
	if wrong != nil {
		return BiomeSection{single: -1}, wrong
	}
	return out, nil
}

// BiomesChanged by a command.
type BiomesChanged struct{ Chunks []ChunkBiomes }

type ChunkBiomes struct {
	Column grid.Column
	Biomes Biomes
}

func readChunksBiomes(r *reader) Event {
	return BiomesChanged{wire.List(r.Reader, func() ChunkBiomes {
		z, x := int(r.I32()), int(r.I32())
		out := ChunkBiomes{Column: grid.Column{X: x, Z: z}}
		data := wire.NewReader(r.Bytes(r.VarInt()))
		for data.Remaining() > 0 {
			section, err := readBiomes(data)
			if err != nil {
				r.Fail("%v", err)
			}
			out.Biomes = append(out.Biomes, section)
		}
		if err := data.Err(); err != nil {
			r.Fail("%v", err)
		}
		return out
	})}
}

// ---- data of blocks

// BlockData is what a block has besides its state: the text of a sign, what a spawner makes, what lies on a campfire.
// The content of a chest does not come here.
type BlockData struct {
	Cell geom.Cell
	Kind string         // see gamedata.BlockEntities
	Data map[string]any // see wire.Reader.NBT; nobody changes it
}

// BlockDataChanged is for all but signs, for which SignChanged comes.
type BlockDataChanged struct{ BlockData }

// ---- border of the world

// Border is a square. It hurts who is behind it.
type Border struct {
	X, Z            float64 // the centre
	From, To        float64 // the length of a side changes from one to the other
	Ticks           int     // how long that takes
	WarningDistance int     // blocks from which the screen turns red
	WarningTime     int     // ticks before it gets here
}

// BorderResized starts a new change. For one at once From is To.
type BorderResized struct {
	From, To float64
	Ticks    int
}

type BorderMoved struct{ X, Z float64 }

type BorderWarningDistance struct{ Blocks int }

type BorderWarningTime struct{ Ticks int }

func readBorder(r *reader) Event {
	out := Border{X: r.finite(r.F64()), Z: r.finite(r.F64())}
	out.From, out.To, out.Ticks = r.finite(r.F64()), r.finite(r.F64()), int(r.VarLong())
	r.VarInt() // it cannot get bigger
	out.WarningDistance, out.WarningTime = r.VarInt(), r.VarInt()
	return out
}

func readBorderSize(r *reader) Event {
	size := r.finite(r.F64())
	return BorderResized{size, size, 0}
}

// ---- windows

// Cooldown means that items of the group cannot be used now. The group is the name of the item when the item does not say
// another one, see Item.UseCooldown.
type Cooldown struct {
	Group string // without "minecraft:"
	Ticks int    // 0 when it is over
}

// OpenSignEditor wants Game.WriteSign.
type OpenSignEditor struct {
	Cell    geom.Cell
	IsFront bool
}

// MerchantOffers come after the window of a trader has opened. Those of a villager come again after each trade, and when
// it restocks, learns or changes its prices. A wandering trader says them only once. [Villager.updateSpecialPrices]
type MerchantOffers struct {
	Window     int
	Offers     []Offer
	Level      int // of a villager, from 1 to 5
	Experience int
	IsVillager bool // otherwise a wandering trader, who has no level
	CanRestock bool
}

type Offer struct {
	First, Second   Stack // what it costs; the second can be empty. For the real count of the first see Cost.
	Result          Stack
	IsSoldOut       bool
	Uses, MaxUses   int
	Experience      int     // for the villager
	SpecialPrice    int     // is added, less than 0 for a friend
	PriceMultiplier float64 // how much Demand means
	Demand          int
}

// Cost is the first price with all that changes it. [MerchantOffer.getModifiedCostCount]
func (o Offer) Cost() int {
	demand := math.Floor(float64(float32(o.First.Count*o.Demand) * float32(o.PriceMultiplier)))
	return max(1, min(o.First.Count+max(0, int(demand))+o.SpecialPrice, o.First.MaxStack()))
}

// readPrice: for an item with data only those in the list have to be the same.
func readPrice(r *reader) Stack {
	id, count := readItemID(r), r.VarInt()
	var wanted []component
	for more := r.Count(); more > 0 && r.Err() == nil; more-- {
		kind := readKind(r)
		wanted = append(wanted, component{kind, true, r.raw(func(r *reader) { skipValue(r, kind) })})
	}
	if wanted == nil || r.Err() != nil {
		return Stack{Item{ID: id}, count}
	}
	return Stack{Item{id, join(wanted)}, count}
}

func readMerchantOffers(r *reader) Event {
	out := MerchantOffers{Window: r.VarInt(), Offers: wire.List(r.Reader, func() Offer {
		offer := Offer{First: readPrice(r), Result: readStack(r)}
		if r.Bool() {
			offer.Second = readPrice(r)
		}
		offer.IsSoldOut, offer.Uses, offer.MaxUses = r.Bool(), int(r.I32()), int(r.I32())
		offer.Experience, offer.SpecialPrice = int(r.I32()), int(r.I32())
		offer.PriceMultiplier, offer.Demand = r.float(), int(r.I32())
		return offer
	})}
	out.Level, out.Experience, out.IsVillager, out.CanRestock = r.VarInt(), r.VarInt(), r.Bool(), r.Bool()
	return out
}

// VehicleMoved corrects where the vehicle is that the bot steers.
type VehicleMoved struct {
	Position   geom.Vec
	Yaw, Pitch float64
}

func (DifficultyChanged) event()     {}
func (SpawnMoved) event()            {}
func (Sound) event()                 {}
func (EntitySound) event()           {}
func (Explosion) event()             {}
func (EntityEvent) event()           {}
func (LevelEvent) event()            {}
func (BlockEvent) event()            {}
func (LightChanged) event()          {}
func (BiomesChanged) event()         {}
func (BlockDataChanged) event()      {}
func (Border) event()                {}
func (BorderResized) event()         {}
func (BorderMoved) event()           {}
func (BorderWarningDistance) event() {}
func (BorderWarningTime) event()     {}
func (Cooldown) event()              {}
func (OpenSignEditor) event()        {}
func (MerchantOffers) event()        {}
func (VehicleMoved) event()          {}

func init() {
	for name, read := range map[string]func(*reader) Event{
		"change_difficulty": func(r *reader) Event { return DifficultyChanged{Difficulty(r.VarInt()), r.Bool()} },
		"set_default_spawn_position": func(r *reader) Event {
			return SpawnMoved{plain(r.String()), r.Position(), r.degrees(), r.degrees()}
		},
		"sound":        readPlaceSound,
		"sound_entity": readEntitySound,
		"explode":      readExplosion,
		"entity_event": func(r *reader) Event { return EntityEvent{int(r.I32()), int(r.I8())} },
		"level_event":  func(r *reader) Event { return LevelEvent{int(r.I32()), r.Position(), int(r.I32()), r.Bool()} },
		"block_event":  readBlockEvent,
		"light_update": func(r *reader) Event {
			return LightChanged{grid.Column{X: r.VarInt(), Z: r.VarInt()}, readLight(r)}
		},
		"chunks_biomes":               readChunksBiomes,
		"initialize_border":           readBorder,
		"set_border_center":           func(r *reader) Event { return BorderMoved{r.finite(r.F64()), r.finite(r.F64())} },
		"set_border_size":             readBorderSize,
		"set_border_warning_distance": func(r *reader) Event { return BorderWarningDistance{r.VarInt()} },
		"set_border_warning_delay":    func(r *reader) Event { return BorderWarningTime{r.VarInt()} },
		"set_border_lerp_size": func(r *reader) Event {
			return BorderResized{r.finite(r.F64()), r.finite(r.F64()), int(r.VarLong())}
		},
		"cooldown":         func(r *reader) Event { return Cooldown{plain(r.String()), r.VarInt()} },
		"open_sign_editor": func(r *reader) Event { return OpenSignEditor{r.Position(), r.VarInt() == 1} },
		"merchant_offers":  readMerchantOffers,
		"move_vehicle":     func(r *reader) Event { return VehicleMoved{r.vec(), r.degrees(), r.degrees()} },
	} {
		clientbound[name] = read
	}
}
