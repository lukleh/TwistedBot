package bot

import (
	"fmt"
	"reflect"
	"runtime/debug"
	"slices"

	"github.com/lukleh/TwistedBot/internal/logbook"
)

var pluginLog = logbook.Log("PLUGINS")

// Plugin adds something to the bot when the program starts: commands, needs, alarms, or handlers of events. The list of
// plugins is in cmd/twistedbot.
type Plugin func(*Bot)

// Command is something that the commander can write in the chat or in the terminal.
type Command struct {
	Verb    string
	Aliases []string
	Help    []string // lines
	Do      func(args []string)
}

// Command registers it. Two with the same verb are a mistake in the program.
func (b *Bot) Command(c Command) {
	for _, verb := range append([]string{c.Verb}, c.Aliases...) {
		if b.verbs[verb] != nil {
			panic("there are two commands " + verb)
		}
		b.verbs[verb] = &c
	}
	b.commands = append(b.commands, &c)
}

// Commands are all of them in the order of their verbs.
func (b *Bot) Commands() []*Command {
	return slices.SortedFunc(slices.Values(b.commands), func(a, c *Command) int {
		if a.Verb < c.Verb {
			return -1
		}
		return 1
	})
}

// On calls the function for every event of its type, after the bot itself knows it. Events are the packets of the
// server, see package protocol, and what this package adds, such as Heard. They belong to all, so do not change them.
//
//	bot.On(b, func(e bot.Heard) { ... })
func On[E any](b *Bot, handle func(E)) {
	kind := reflect.TypeFor[E]()
	b.handlers[kind] = append(b.handlers[kind], func(event any) { handle(event.(E)) })
}

func (b *Bot) fire(event any) {
	for _, handle := range b.handlers[reflect.TypeOf(event)] {
		protect(b, "handler of an event", func() { handle(event) })
	}
}

// protect keeps a bug in one plugin from the others. It returns whether there was one.
func protect(b *Bot, what string, do func()) (failed bool) {
	defer func() {
		if p := recover(); p != nil {
			pluginLog.Msg("bug in a %s: %v\n%s", what, p, debug.Stack())
			b.Scene("bug", fmt.Sprintf("%s: %v", what, p))
			failed = true
		}
	}()
	do()
	return false
}

// Heard is what a player has written to the public chat or whispered to the bot.
type Heard struct{ Sender, Message string }

// Died is the death of the bot.
type Died struct{}

// NewSurroundings means that the bot is somewhere else: it has joined, died, gone through a portal or lost the connection.
type NewSurroundings struct{}

// Ending is the end of the program. What has to be kept is written now.
type Ending struct{}

// Obey does what stands on a line from the commander or from the terminal.
func (b *Bot) Obey(line string) {
	words := words(line)
	if len(words) == 0 {
		return
	}
	command := b.verbs[words[0]]
	if command == nil {
		b.Chat.Say("Unknown command: " + words[0])
		return
	}
	if !b.LoggedIn {
		chatLog.Msg("not connected to the server")
		return
	}
	if protect(b, "command", func() { command.Do(words[1:]) }) {
		b.Chat.Say("code error in this command")
	}
}
