// Package bot is the bot in its world: what it knows, what it is told to do, and what happens in every tick.
//
// Everything here belongs to one goroutine, the tick. See ARCHITECTURE.md.
package bot

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// GameMode of a player, with the numbers of the server.
type GameMode int

const (
	UnknownMode GameMode = iota - 1 // the server has not said it
	Survival
	Creative
	Adventure
	Spectator
)

func (m GameMode) String() string {
	if m < Survival || m > Spectator {
		return "unknown game mode"
	}
	return [...]string{"survival", "creative", "adventure", "spectator"}[m]
}

const fullAir = 300

var playerType = slices.Index(gamedata.Entities, "player")

// Status is how the bot is, as the server says.
type Status struct {
	IsKnown       bool    // whether the server has said the next three
	Health        float64 // 20 is full, one heart has two
	Food          int     // 20 is full
	Saturation    float64
	Level         int
	LevelProgress float64 // from 0 to 1
	GameMode      GameMode
	Effects       map[string]int // name -> strength from 0, for example "haste": 1 for haste II
	EffectEnds    map[string]int // name -> tick, not for one without an end; see Bot.EffectTicks
	Cooldowns     map[string]int // group of items -> tick when it is over; see Bot.CooldownTicks
	LastHarm      *Harm          // nil when nothing has hurt it since it lives
	Overlay       string         // the last text over the hotbar, such as why the bot cannot sleep
	Data          map[string]any // fields of the entity, see gamedata.EntityFields
}

func newStatus() Status {
	return Status{GameMode: UnknownMode, Effects: map[string]int{}, EffectEnds: map[string]int{},
		Cooldowns: map[string]int{}, Data: map[string]any{}}
}

// Air is how many ticks it takes until the bot starts to drown.
func (s *Status) Air() int {
	if air, ok := s.Data["air_supply"].(int); ok {
		return air
	}
	return fullAir
}

// Commander is the player who gives the orders.
type Commander struct {
	Name string
	bot  *Bot
}

func (c *Commander) Is(name string) bool { return strings.EqualFold(name, c.Name) }

// Entity is nil when they are not near the bot.
func (c *Commander) Entity() *Entity { return c.bot.Entities.Player(c.Name) }

func (c *Commander) InGame() bool { return c.Entity() != nil }

// GameMode of the commander, also when they are far.
func (c *Commander) GameMode() GameMode {
	if player, ok := c.bot.player(c.Name); ok {
		return GameMode(player.GameMode)
	}
	return UnknownMode
}

type Dimension = protocol.Dimension

// Bot is the whole bot.
type Bot struct {
	Ticks      int // of the game since the program has started
	ID         int // of its entity
	LoggedIn   bool
	Game       *protocol.Game // to tell the server something; never nil
	Tags       protocol.Tags
	Registries protocol.Registries // what the numbers of biomes, enchantments and so on mean
	Status     Status
	Body       physics.Body
	IsDead     bool
	Inventory  *Inventory

	Dimension Dimension
	Grid      *grid.Grid // what the bot has seen, see sight.go
	Entities  *Entities
	Vehicle   *Entity // what the bot rides, or nil
	Signs     *Signs
	Clock     DayClock
	GameTime  int // ticks since the world began, by the last message of the server

	Commander *Commander
	Chat      *Chat
	Jobs      *Jobs
	Idle      func(commanderIsHere bool) Order // what it does without an order

	Acknowledged int // the last click on a block that the server has done
	sequence     int // of the last one

	uuid       wire.UUID
	players    players
	signs      map[string]*Signs // by the dimension
	keys       physics.Keys      // in this tick
	moves      bool              // whether the job has pressed some
	isPlaced   bool              // the server has said where the bot is
	isLoaded   bool
	respawnAt  int
	toldSprint bool
	toldKeys   *protocol.Input
	turning    [2]float64 // degrees in a tick, of yaw and pitch
	lookedAt   int        // tick

	needs    []*need
	alarms   []*alarm
	commands []*Command
	verbs    map[string]*Command
	handlers map[reflect.Type][]func(any)
	watchers []func()
	states   map[reflect.Type]any
	eyesight
	Around
	debugging debugging
}

// New makes a bot that is not connected yet.
func New(commander string, plugins ...Plugin) *Bot {
	b := &Bot{Game: noGame(), Status: newStatus(), players: players{}, signs: map[string]*Signs{},
		verbs: map[string]*Command{}, handlers: map[reflect.Type][]func(any){}}
	b.Commander = &Commander{Name: commander, bot: b}
	b.Chat = &Chat{commander: func() (string, bool) { return commander, b.Commander.InGame() },
		send: func(to, text string) {
			if to != "" {
				b.Game.Command("tell " + to + " " + text)
			} else {
				b.Game.Chat(text)
			}
		}}
	b.Jobs = &Jobs{bot: b}
	b.Inventory = newInventory(b)
	b.newSurroundings(b.dimension(protocol.Dimension{Name: "overworld"}))
	b.Jobs.sleepUntil = 0
	b.Idle = func(bool) Order {
		return Order{Skill: "nothing", Title: "doing nothing", Run: func(j *Job) {
			for {
				j.LookAfterItself()
				j.Tick()
			}
		}}
	}
	for _, plugin := range plugins {
		plugin(b)
	}
	return b
}

// EachTick calls the function in every tick in which the bot moves by itself, before the job runs.
func (b *Bot) EachTick(look func()) { b.watchers = append(b.watchers, look) }

// NextSequence is the number for a click on a block. The server answers with Acknowledged.
func (b *Bot) NextSequence() int {
	b.sequence++
	return b.sequence
}

// Mark asks the server for an answer that comes when everything before it is done, because it gives none to a click on
// an entity. It stops digging a block that is too far away to be dug, so nothing else comes of it. The number is the
// one to wait for. [ServerGamePacketListenerImpl.handlePlayerAction, ServerPlayerGameMode.handleBlockBreakAction]
func (b *Bot) Mark() (number int) {
	number = b.NextSequence()
	b.Game.Dig(protocol.DigAbort, b.Body.Position.Cell().Offset(0, outOfReach, 0), protocol.Up, number)
	return number
}

// IsInTag says whether the server counts the block, item... among those with the tag, for example logs.
func (b *Bot) IsInTag(registry, tag string, number int) bool {
	return b.Tags.Has(registry, tag, number)
}

func (b *Bot) place() (dimension string, position geom.Vec) { return b.Dimension.Name, b.Body.Position }

const (
	timeStep   = 50 * time.Millisecond
	outOfReach = 64           // blocks
	mostLate   = 5 * timeStep // a later tick is not caught up with, the server would not accept so many at once
)

// Run is the bot from now on, until the context or the events end. Lines are commands from the terminal.
func (b *Bot) Run(ctx context.Context, events <-chan []protocol.Event, lines <-chan string) {
	defer b.fire(Ending{})
	defer b.Jobs.close("the bot has ended")
	next := time.Now()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case batch, ok := <-events:
			if !ok {
				return
			}
			b.Apply(batch...)
		case line, ok := <-lines:
			if !ok {
				lines = nil
			} else {
				b.Obey(line)
			}
		case now := <-timer.C:
			b.Tick()
			next = next.Add(timeStep)
			if earliest := now.Add(-mostLate); next.Before(earliest) {
				next = earliest
			}
			timer.Reset(time.Until(next))
		}
	}
}
