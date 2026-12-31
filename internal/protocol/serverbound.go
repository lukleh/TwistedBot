package protocol

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// Game is what the bot can tell the server, from GameStarted to GameEnded or Disconnected. Later the methods do nothing:
// the bot may not know yet that the game has ended, and what it wanted there must not get to the next one.
type Game struct {
	write func(name string, body []byte)
	fail  func(event Event, err error)

	mutex  sync.Mutex
	isOver bool
	unsaid int // signed messages received since the server heard about them

	moves   int // of the hands
	touched geom.Cell
}

// Hands is how many times the bot has moved its hands, whatever for, and the last block on which they were. While it digs
// they move in every tick.
func (g *Game) Hands() (moves int, touched geom.Cell) { return g.moves, g.touched }

// NewGame gives what the bot tells to the functions. For tests; a real one comes with GameStarted.
func NewGame(write func(name string, body []byte), fail func(event Event, err error)) *Game {
	return &Game{write: write, fail: fail}
}

func (g *Game) end() {
	g.mutex.Lock()
	defer g.mutex.Unlock()
	g.isOver = true
}

func (g *Game) send(name string, body *wire.Writer) {
	g.mutex.Lock()
	defer g.mutex.Unlock()
	if !g.isOver {
		g.write(name, body.Done())
	}
}

// Fail says that an event could not be used, so what the bot knows about the world is wrong. The bot connects again, but
// only once for each kind of event.
func (g *Game) Fail(event Event, err error) { g.fail(event, err) }

func (g *Game) chunksTaken() { g.send("chunk_batch_received", wire.Write().F32(chunksPerTick)) }

// unreportedMessages are the signed messages received, after which the server wants to know about them.
const unreportedMessages = 64

func (g *Game) signedMessage() {
	g.mutex.Lock()
	defer g.mutex.Unlock()
	if g.unsaid++; g.unsaid > unreportedMessages && !g.isOver {
		g.write("chat_ack", wire.Write().VarInt(g.unsaid).Done())
		g.unsaid = 0
	}
}

// Chat writes to the public chat, without a signature, which servers in offline mode accept.
func (g *Game) Chat(message string) {
	g.mutex.Lock()
	defer g.mutex.Unlock()
	if g.isOver {
		return
	}
	w := wire.Write().String(printable(message)).I64(time.Now().UnixMilli()).I64(0).Bool(false) // salt, no signature
	w.VarInt(g.unsaid).Bytes(0, 0, 0, 1)                                                        // which of the last messages it has seen: none, and a checksum of that
	g.write("chat", w.Done())
	g.unsaid = 0
}

// Command of the server, given without the slash.
func (g *Game) Command(command string) {
	g.send("chat_command", wire.Write().String(printable(command)))
}

// printable is without the characters for which the server disconnects.
func printable(text string) string {
	return strings.Map(func(c rune) rune {
		if c < ' ' || c == 0x7f || c == '§' {
			return -1
		}
		return c
	}, text)
}

// Loaded says that the bot has the blocks around. The server ignores moves and keys before that.
func (g *Game) Loaded() { g.send("player_loaded", wire.Write()) }

// TickEnd comes after all the rest in every tick.
func (g *Game) TickEnd() { g.send("client_tick_end", wire.Write()) }

// Respawn after a death.
func (g *Game) Respawn() { g.send("client_command", wire.Write().VarInt(0)) }

// place panics when a number is not finite: the server would disconnect and the bug is in who has computed it.
func place(w *wire.Writer, position geom.Vec, yaw, pitch float64) *wire.Writer {
	for _, value := range []float64{position.X, position.Y, position.Z, float64(float32(yaw)), float64(float32(pitch))} {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			panic(fmt.Sprintf("cannot be at %v %v %v", position, yaw, pitch))
		}
	}
	return w.F64(position.X).F64(position.Y).F64(position.Z).F32(float32(yaw)).F32(float32(pitch))
}

// AcceptTeleport answers PlayerPosition with where the bot is after it.
func (g *Game) AcceptTeleport(teleport int, position geom.Vec, yaw, pitch float64) {
	g.send("accept_teleportation", place(wire.Write().VarInt(teleport), position, yaw, pitch))
}

func (g *Game) Move(position geom.Vec, yaw, pitch float64, onGround, collided bool) {
	g.send("move_player_pos_rot", place(wire.Write(), position, yaw, pitch).Bytes(bits(onGround, collided)))
}

// Input are the keys that are pressed. From them the server learns about sneaking.
type Input struct{ Jump, Sneak, Sprint bool }

func (g *Game) Input(keys Input) {
	g.send("player_input", wire.Write().Bytes(bits(keys.Jump, keys.Sneak, keys.Sprint)<<4))
}

func bits(flags ...bool) (out byte) {
	for i, flag := range flags {
		if flag {
			out |= 1 << i
		}
	}
	return out
}

func (g *Game) playerCommand(bot, action int) {
	g.send("player_command", wire.Write().VarInt(bot).VarInt(action).VarInt(0))
}

// LeaveBed needs the number of the bot from Login, like the next one.
func (g *Game) LeaveBed(bot int) { g.playerCommand(bot, 0) }

func (g *Game) Sprint(bot int, starts bool) {
	if starts {
		g.playerCommand(bot, 1)
	} else {
		g.playerCommand(bot, 2)
	}
}

type DigAction int

const (
	DigStart DigAction = 0
	DigAbort DigAction = 2
	DigStop  DigAction = 3 // the block is broken
)

// Face of a block.
type Face int

const (
	Down Face = iota
	Up
	North // -z
	South
	West // -x
	East
)

// Dig is answered by BlockChangedAck with the sequence.
func (g *Game) Dig(action DigAction, cell geom.Cell, face Face, sequence int) {
	g.moves, g.touched = g.moves+1, cell
	g.send("player_action", wire.Write().VarInt(int(action)).Position(cell).Bytes(byte(face)).VarInt(sequence))
}

// UseItemOn is a click with the main hand. The point is from the corner of the block. The answer is like to Dig.
func (g *Game) UseItemOn(cell geom.Cell, face Face, point geom.Vec, sequence int) {
	g.moves, g.touched = g.moves+1, cell
	g.send("use_item_on", wire.Write().VarInt(0).Position(cell).VarInt(int(face)).
		F32(float32(point.X)).F32(float32(point.Y)).F32(float32(point.Z)).
		Bool(false).Bool(false). // not inside of the block, not at the border of the world
		VarInt(sequence))
}

// UseItem in the main hand, for example to eat.
func (g *Game) UseItem(sequence int, yaw, pitch float64) {
	g.moves++
	g.send("use_item", wire.Write().VarInt(0).VarInt(sequence).F32(float32(yaw)).F32(float32(pitch)))
}

// Attack is refused when the bot is too far or something is between. Punch has to follow: a blow starts from nothing
// again.
func (g *Game) Attack(entity int) { g.send("attack", wire.Write().VarInt(entity)) }

// Punch moves the arm.
func (g *Game) Punch() {
	g.moves++
	g.send("punch", wire.Write())
}

// noState is bigger than any that the server counts to.
const noState = 1 << 15

// Click in a window. It has another state than the server and says that nothing changed and nothing is held, so the
// server answers every click with ContainerSetContent.
func (g *Game) Click(window, slot, button, mode int) {
	g.moves++
	g.send("container_click", wire.Write().VarInt(window).VarInt(noState).U16(uint16(int16(slot))).
		Bytes(byte(button)).VarInt(mode).Bytes(0, 0))
}

func (g *Game) CloseWindow(window int) { g.send("container_close", wire.Write().VarInt(window)) }

// Hold one of the slots of the bottom row, 0 to 8.
func (g *Game) Hold(slot int) { g.send("set_carried_item", wire.Write().U16(uint16(int16(slot)))) }
