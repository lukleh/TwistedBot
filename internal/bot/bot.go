// Package bot is the bot in its world: what it knows, what it is told to do, and what happens in every tick.
//
// Everything here belongs to one goroutine, the tick. See GO.md.
package bot

import (
	"reflect"

	"github.com/lukleh/TwistedBot/internal/geom"
)

// GameMode of a player, with the numbers of the server.
type GameMode int

const (
	Unknown GameMode = iota - 1 // the server has not said it
	Survival
	Creative
	Adventure
	Spectator
)

// Status is how the bot is, as the server says.
type Status struct {
	GameMode GameMode
}

// Commander is the player who gives the orders.
type Commander struct {
	Name string
	bot  *Bot
}

// InGame says whether they are near the bot.
func (c *Commander) InGame() bool { return c.bot.commanderIsHere }

// Bot is the whole bot.
type Bot struct {
	Ticks     int // of the game since the program has started
	LoggedIn  bool
	Position  geom.Vec
	Dimension string
	Status    Status
	Commander *Commander
	Chat      *Chat
	Jobs      *Jobs
	Idle      func(commanderIsHere bool) Order // what it does without an order

	commanderIsHere bool
	needs           []*need
	alarms          []*alarm
	commands        []*Command
	verbs           map[string]*Command
	handlers        map[reflect.Type][]func(any)
}

// New makes a bot that is not connected yet.
func New(commander string, plugins ...Plugin) *Bot {
	b := &Bot{Status: Status{GameMode: Unknown}, verbs: map[string]*Command{}, handlers: map[reflect.Type][]func(any){}}
	b.Commander = &Commander{Name: commander, bot: b}
	b.Chat = &Chat{commander: func() (string, bool) { return commander, b.Commander.InGame() }}
	b.Jobs = &Jobs{bot: b}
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

func (b *Bot) place() (dimension string, position geom.Vec) { return b.Dimension, b.Position }
