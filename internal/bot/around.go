package bot

import (
	"math"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/sight"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// What the bot knows of the world besides blocks and entities. Nothing here decides anything. What lasts only for a
// moment is not kept: sounds, explosions, protocol.EntityEvent and the like go to the plugins, see On.

// Harm is the last thing that hurt the bot.
type Harm struct {
	Tick     int
	Kind     string    // see the registry damage_type, such as "cactus" or "mob_attack"
	Attacker *Entity   // nil when nobody did it or the bot does not know them
	Direct   *Entity   // an arrow, for example; otherwise the attacker
	Position *geom.Vec // where it came from, if from somewhere
}

// Weather by the levels from 0 to 1. They change slowly, about 5 seconds from one to the other.
type Weather struct{ Rain, Thunder float64 }

// IsRaining the same way as the server decides it. Whether it is rain, snow or nothing depends on the biome.
// [Level.isRaining]
func (w Weather) IsRaining() bool { return w.Rain > 0.2 }

func (w Weather) IsThundering() bool { return w.Thunder*w.Rain > 0.9 }

// Border of the world.
type Border struct {
	protocol.Border
	since int // tick when it started to change
	bot   *Bot
}

// usualBorder until the server says another one.
const usualBorder = 59999968

// Size is the length of a side now. [WorldBorder.MovingBorderExtent]
func (b *Border) Size() float64 {
	if passed := b.bot.Ticks - b.since; passed < b.Ticks {
		return b.From + (b.To-b.From)*float64(passed)/float64(b.Ticks)
	}
	return b.To
}

// Distance to the nearest side, less than 0 behind it.
func (b *Border) Distance(position geom.Vec) float64 {
	half := b.Size() / 2
	return min(half-math.Abs(position.X-b.X), half-math.Abs(position.Z-b.Z))
}

// SignEditor is the last sign for which the server has asked the bot to write it.
type SignEditor struct {
	protocol.OpenSignEditor
	Tick int
}

// Around is what holds in the whole dimension, and light, biomes and data of blocks.
type Around struct {
	Difficulty protocol.Difficulty
	Weather    Weather
	Border     Border
	Start      protocol.SpawnMoved // where new players come, and those without a bed
	SignEditor *SignEditor         // nil when the server has not asked in this dimension

	chunks map[grid.Column]*chunkFacts
}

type chunkFacts struct {
	light     protocol.Light
	biomes    protocol.Biomes
	sent      map[geom.Cell]protocol.BlockData
	known     map[geom.Cell]protocol.BlockData // as the bot has seen them last
	unnoticed map[geom.Cell]bool               // blocks that it knows, with data that have changed out of its sight
}

// newAround keeps what is the same in all dimensions. The server sends the rest again.
func (b *Bot) newAround() {
	b.Around = Around{Difficulty: b.Difficulty, Start: b.Start, chunks: map[grid.Column]*chunkFacts{}}
	b.Border = Border{Border: protocol.Border{From: usualBorder, To: usualBorder}, bot: b}
}

func (b *Bot) facts(cell geom.Cell) *chunkFacts { return b.chunks[grid.ColumnOf(cell.X, cell.Z)] }

// isSeen: the server says also how light it is in the rock and behind walls. The bot may know it only where it has seen,
// and that only until the block is another one.
func (b *Bot) isSeen(cell geom.Cell) bool {
	state := b.Grid.At(cell)
	return state.ID >= 0 && (b.Grid != b.known || state.ID == b.sent.At(cell).ID)
}

// SentLight is the light at the place when the server sent the chunk, from 0 to 15: of torches and the like, and of the
// sky at noon. Not ok where the bot has not seen and when the light could not be read. Later changes come only for the chunks at the edge of what the bot
// gets: for the near ones a client has to compute them from the blocks, which nothing here does. So a torch that was put
// near the bot is not in it. [ChunkHolder.broadcastChanges]
func (b *Bot) SentLight(cell geom.Cell) (blocks, sky int, ok bool) {
	facts := b.facts(cell)
	if facts == nil || !facts.light.IsKnown() || !b.isSeen(cell) {
		return 0, 0, false
	}
	if b.Dimension.HasSky {
		sky = facts.light.SkyAt(cell, b.Dimension.MinY)
	}
	return facts.light.BlockAt(cell, b.Dimension.MinY), sky, true
}

// Biome at the place, without "minecraft:". Empty where the bot has not seen.
func (b *Bot) Biome(cell geom.Cell) string {
	facts := b.facts(cell)
	if facts == nil || !b.isSeen(cell) {
		return ""
	}
	return b.Registries.Name("worldgen/biome", facts.biomes.At(cell, b.Dimension.MinY))
}

// BlockData of a block that the bot has seen, if it has some, as they were when it saw it last.
func (b *Bot) BlockData(cell geom.Cell) (protocol.BlockData, bool) {
	facts := b.facts(cell)
	if facts == nil {
		return protocol.BlockData{}, false
	}
	if b.Grid != b.known {
		data, ok := facts.sent[cell]
		return data, ok
	}
	data, ok := facts.known[cell]
	return data, ok
}

// EffectTicks is how long the effect still lasts, -1 without an end. Not ok when the bot does not have it.
func (b *Bot) EffectTicks(name string) (ticks int, ok bool) {
	if _, ok := b.Status.Effects[name]; !ok {
		return 0, false
	}
	end, ok := b.Status.EffectEnds[name]
	if !ok {
		return -1, true
	}
	return max(0, end-b.Ticks), true
}

// CooldownTicks is how long the item cannot be used, 0 when it can.
func (b *Bot) CooldownTicks(item protocol.Item) int {
	cooldown, _ := item.UseCooldown()
	return max(0, b.Status.Cooldowns[cooldown.Group]-b.Ticks)
}

// UUID is the identity of the bot, such as for what belongs to it.
func (b *Bot) UUID() wire.UUID { return b.uuid }

// Enchantments of the item by name, with their levels from 1. Those in a book count too.
func (b *Bot) Enchantments(item protocol.Item) map[string]int {
	out := map[string]int{}
	for _, some := range [][]protocol.Enchantment{item.Enchantments(), item.StoredEnchantments()} {
		for _, enchantment := range some {
			if name := b.Registries.Name("enchantment", enchantment.ID); name != "" {
				out[name] = enchantment.Level
			}
		}
	}
	return out
}

func (b *Bot) changeAround(event protocol.Event) {
	switch e := event.(type) {
	case protocol.DifficultyChanged:
		b.Difficulty = e.Difficulty
	case protocol.SpawnMoved:
		b.Start = e
	case protocol.GameEvent:
		switch e.Kind {
		case protocol.RainLevel:
			b.Weather.Rain = e.Value
		case protocol.ThunderLevel:
			b.Weather.Thunder = e.Value
		}
	case protocol.Border:
		b.Border.Border, b.Border.since = e, b.Ticks
	case protocol.BorderResized:
		b.Border.From, b.Border.To, b.Border.Ticks, b.Border.since = e.From, e.To, e.Ticks, b.Ticks
	case protocol.BorderMoved:
		b.Border.X, b.Border.Z = e.X, e.Z
	case protocol.BorderWarningDistance:
		b.Border.WarningDistance = e.Blocks
	case protocol.BorderWarningTime:
		b.Border.WarningTime = e.Ticks
	case protocol.Cooldown:
		b.Status.Cooldowns[e.Group] = b.Ticks + e.Ticks
	case protocol.OpenSignEditor:
		b.SignEditor = &SignEditor{e, b.Ticks}
	case protocol.MerchantOffers:
		if w := b.Inventory.Window; w != nil && w.ID == e.Window {
			w.Offers = &e
		}
	case protocol.LevelChunk:
		if e.Wrong != nil {
			updatesLog.Msg("the chunk at %v is not whole: %v", e.Chunk.Column, e.Wrong)
		}
		facts := &chunkFacts{light: e.Light, biomes: e.Biomes, sent: map[geom.Cell]protocol.BlockData{},
			known: map[geom.Cell]protocol.BlockData{}, unnoticed: map[geom.Cell]bool{}}
		b.chunks[e.Chunk.Column] = facts
		for _, data := range e.Data {
			facts.sent[data.Cell] = data
			if b.known.At(data.Cell).ID >= 0 { // it has been here before, and takes the blocks as they are now too
				facts.known[data.Cell] = data
			}
		}
	case protocol.ForgetLevelChunk:
		delete(b.chunks, e.Column)
	case protocol.LightChanged:
		if facts := b.chunks[e.Column]; facts != nil && facts.light.IsKnown() {
			facts.light = facts.light.With(e.Light)
		}
	case protocol.BiomesChanged:
		for _, chunk := range e.Chunks {
			if facts := b.chunks[chunk.Column]; facts != nil {
				facts.biomes = chunk.Biomes
			}
		}
	case protocol.SignChanged:
		b.dataChanged(e.Data)
	case protocol.BlockDataChanged:
		b.dataChanged(e.BlockData)
	case protocol.VehicleMoved:
		if b.Vehicle != nil {
			b.Vehicle.position, b.Vehicle.BodyYaw, b.Vehicle.Pitch = e.Position, e.Yaw, e.Pitch
		}
	}
}

func (b *Bot) dataChanged(data protocol.BlockData) {
	facts := b.facts(data.Cell)
	if facts == nil {
		return
	}
	facts.sent[data.Cell] = data
	if b.known.At(data.Cell).ID < 0 {
		return // it will learn them with the block
	}
	if sight.CanSee(&b.sent.View, b.Body.Eyes(), data.Cell) {
		facts.learn(data.Cell)
	} else {
		facts.unnoticed[data.Cell] = true
	}
}

// forgetData of a block when another one is there now. The data of the new one come after it. What the bot knows stays
// until it sees the new one.
func (b *Bot) forgetData(change protocol.BlockChange) {
	if facts := b.facts(change.Cell); facts != nil && b.sent.At(change.Cell).Name != blocks.Of(change.State).Name {
		delete(facts.sent, change.Cell)
	}
}

// learn the data of a block that the bot sees now.
func (f *chunkFacts) learn(cell geom.Cell) {
	delete(f.unnoticed, cell)
	if data, ok := f.sent[cell]; ok {
		f.known[cell] = data
	} else {
		delete(f.known, cell)
	}
}

// noticeData: a look finds only blocks that are not as the bot knows them. New data of the same block, such as what lies
// on a campfire, need a look of their own.
func (b *Bot) noticeData() {
	eyes := b.Body.Eyes()
	for _, facts := range b.chunks {
		for cell := range facts.unnoticed {
			if sight.CanSee(&b.sent.View, eyes, cell) {
				facts.learn(cell)
			}
		}
	}
}
