package skills

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

// Basics is the plugin with what the bot does without an order, and with the commands to move it and to ask it.
func Basics(b *bot.Bot) {
	b.Idle = Idle(b)
	watchClicked(b)
	watchAnimals(b)
	give := func(verb, help string, order func() bot.Order) {
		b.Command(bot.Command{Verb: verb, Help: []string{help}, Do: func([]string) { b.Jobs.Give(order()) }})
	}
	give("follow", "bot starts following you", func() bot.Order { return Follow(b) })
	b.Command(bot.Command{Verb: "stop", Help: []string{"cancel current activity and wait for the next order"},
		Do: func([]string) { b.Jobs.Stop() }})
	b.Command(bot.Command{Verb: "go", Help: []string{"go to specific sign, can be group name and order separated with space, " +
		"or to a place that you told me to remember"},
		Do: func(args []string) {
			name := strings.Join(args, " ")
			if len(args) == 0 {
				b.Chat.Say("go where?")
			} else if _, ok := placesOf(b).find(b, name); ok {
				b.Jobs.Give(GoToPlace(name))
			} else {
				b.Jobs.Give(GoToSign(name))
			}
		}})
	b.Command(bot.Command{Verb: "look", Help: []string{"'look at me' bot keep looking at you"}, Do: func(args []string) {
		if !slices.Equal(args, []string{"at", "me"}) {
			b.Chat.Say("look at what?")
		} else {
			b.Jobs.Give(LookAtCommander(b))
		}
	}})
	for _, verb := range []string{"rotate", "circulate"} {
		b.Command(bot.Command{Verb: verb, Help: []string{"rotate/circulate sign group",
			"rotate - 'group' rotates (after the end, goes back to the beginning) between signs (see readme)",
			"circulate -'group' circulates (at the end, goes backward towards the beginning) between signs"},
			Do: func(args []string) {
				if len(args) == 0 {
					b.Chat.Say("which sign group to " + verb + "?")
				} else {
					b.Jobs.Give(WalkSigns(strings.Join(args, " "), verb == "circulate"))
				}
			}})
	}
	b.Command(bot.Command{Verb: "drop", Help: []string{"'drop inventory' drops all items from inventory"},
		Do: func(args []string) {
			switch {
			case len(args) == 0:
				b.Chat.Say("drop what?")
			case args[0] != "inventory":
				b.Chat.Say("unknown subject")
			default:
				b.Jobs.Give(DropInventory())
			}
		}})
	b.Command(bot.Command{Verb: "help", Help: []string{"without argument shows available commands or help for a specific command"},
		Do: func(args []string) { help(b, args) }})
	b.Command(bot.Command{Verb: "show", Help: []string{"show [sign, inventory, status, nearby, cursor]",
		"sign - show waypoint, group or waypoints in group",
		"inventory - prints bot inventory",
		"status - what the bot does, health, food, effects and time",
		"nearby - what is around the bot",
		"cursor - prints block you are pointing at with your cursor"},
		Do: func(args []string) { show(b, args) }})
}

func help(b *bot.Bot, args []string) {
	if len(args) == 0 {
		verbs := []string{}
		for _, command := range b.Commands() {
			verbs = append(verbs, command.Verb)
		}
		b.Chat.Say("help [COMMAND]", strings.Join(verbs, " "))
		return
	}
	for _, command := range b.Commands() {
		if command.Verb == args[0] || slices.Contains(command.Aliases, args[0]) {
			b.Chat.Say(command.Help...)
			return
		}
	}
	b.Chat.Say("unknown command " + args[0])
}

func show(b *bot.Bot, args []string) {
	if len(args) == 0 {
		b.Chat.Say("show what?")
		return
	}
	list := func(parts []string, otherwise string) {
		if len(parts) == 0 {
			parts = []string{otherwise}
		}
		b.Chat.SayList(parts)
	}
	switch args[0] {
	case "sign":
		showSign(b, strings.Join(args[1:], " "))
	case "inventory":
		var parts []string
		for _, slot := range b.Inventory.Occupied() {
			parts = append(parts, fmt.Sprintf("slot %d %v", slot, b.Inventory.Slots[slot]))
		}
		list(parts, "inventory is empty")
	case "status":
		list(describeStatus(b), "")
	case "nearby":
		list(describeNearby(b), "there is nothing")
	case "cursor":
		b.Jobs.Give(ShowCursor(b))
	default:
		b.Chat.Say("I can show sign, inventory, status, nearby and cursor")
	}
}

func showSign(b *bot.Bot, name string) {
	if name == "" {
		b.Chat.Say("show which sign?")
		return
	}
	if sign, ok := b.Signs.Find(b.Grid, name); ok {
		b.Chat.Say(sign.String())
		return
	}
	signs := b.Signs.InGroup(b.Grid, name)
	if len(signs) == 0 {
		b.Chat.Say("no group named " + name)
	}
	for _, sign := range signs {
		b.Chat.Say(sign.String())
	}
}

func describeStatus(b *bot.Bot) (parts []string) {
	if order, ok := b.Jobs.Current(); ok {
		parts = append(parts, order.Title)
	}
	status := &b.Status
	if !status.IsKnown {
		return append(parts, "I do not know yet")
	}
	parts = append(parts, fmt.Sprintf("%v, health %.6g, food %d, air %d, level %d", status.GameMode, status.Health, status.Food,
		status.Air(), status.Level))
	for _, name := range slices.Sorted(maps.Keys(status.Effects)) {
		parts = append(parts, fmt.Sprintf("%s %d", name, status.Effects[name]+1))
	}
	if ticks, ok := b.Clock.Ticks(); ok {
		parts = append(parts, fmt.Sprintf("day %d, time %d", ticks/24000, ticks%24000))
	}
	return parts
}

const (
	nearby     = 16 // blocks
	mostNearby = 20 // entities, more would fill the chat for a long time
)

func describeNearby(b *bot.Bot) (parts []string) {
	entities := b.Entities.Near(b.Body.Position, nearby)
	for _, entity := range entities[:min(mostNearby, len(entities))] {
		parts = append(parts, describe(entity))
	}
	if more := len(entities) - mostNearby; more > 0 {
		parts = append(parts, fmt.Sprintf("and %d more", more))
	}
	return parts
}

func describe(e *bot.Entity) string {
	text := e.Name
	if e.IsPlayer() {
		text = "player " + e.Username
	}
	if stack, ok := e.Data["item"].(protocol.Stack); ok && !stack.IsEmpty() {
		text += " " + stack.String()
	}
	if health, ok := e.Data["health"]; ok {
		text += fmt.Sprintf(" health %.6g", health)
	}
	if e.Data["baby"] == true {
		text += " baby"
	}
	if held := e.Equipment["mainhand"]; !held.IsEmpty() {
		text += " holding " + held.String()
	}
	return text + " at " + e.Position().Cell().String()
}
