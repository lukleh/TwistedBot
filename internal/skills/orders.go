package skills

import (
	"fmt"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/routine"
)

var skillsLog = logbook.Log("SKILLS")

const (
	pauseAfterFailure = 20 // ticks
	answerTicks       = 5  // in which the server usually answers a click
	farAway           = 4  // blocks from who the bot follows
	cursorDistance    = 40
)

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func commander(j *bot.Job) *bot.Entity {
	entity := j.Bot.Commander.Entity()
	if entity == nil {
		routine.Fail(routine.NotFound, "cannot see %s", j.Bot.Commander.Name)
	}
	return entity
}

// Idle is what the bot does without an order.
func Idle(b *bot.Bot) func(commanderIsHere bool) bot.Order {
	nothing := bot.Order{Skill: "nothing", Title: "doing nothing", Run: func(j *bot.Job) {
		for {
			j.LookAfterItself()
			j.Tick()
		}
	}}
	look := LookAtCommander(b)
	return func(commanderIsHere bool) bot.Order {
		if commanderIsHere {
			return look
		}
		return nothing
	}
}

func LookAtCommander(b *bot.Bot) bot.Order {
	return bot.Order{Skill: "look at player", Title: "look at player " + b.Commander.Name, NeedsCommander: true,
		Run: func(j *bot.Job) {
			for {
				j.LookAfterItself()
				lookAtCommander(j)
			}
		}}
}

func lookAtCommander(j *bot.Job) {
	j.Bot.LookTowards(commander(j).Eyes())
	j.Tick()
}

// ShowCursor says which block the commander looks at.
func ShowCursor(b *bot.Bot) bot.Order {
	return bot.Order{Skill: "show cursor", Title: "show player " + b.Commander.Name + " cursor", NeedsCommander: true,
		Run: func(j *bot.Job) {
			last := ""
			for ; ; j.Tick() {
				j.LookAfterItself()
				player := commander(j)
				direction := geom.Direction(player.Yaw, player.Pitch)
				block, ok := j.Bot.Grid.Ray(player.Eyes(), direction, cursorDistance, false)
				text := "cursor too far"
				if ok {
					text = "cursor at " + block.String()
				}
				if text == last {
					continue
				}
				last = text
				j.Bot.Chat.SayInstead("cursor", text)
				if ok {
					j.Bot.LookAt(block.Cell.Vec().Offset(0.5, 0.5, 0.5))
				} else {
					j.Bot.LookAlong(direction)
				}
			}
		}}
}

// placeOf a player, or of what they ride, and the cell to go to if they are not in the air.
func placeOf(b *bot.Bot, e *bot.Entity) (position geom.Vec, cell geom.Cell, ok bool) {
	if e.Vehicle == nil {
		cell, ok = b.Grid.StandingOn(e.Box())
		return e.Position(), cell, ok
	}
	cell, ok = path.CellOfVehicle(&b.Grid.View, e.Vehicle.Position())
	return e.Vehicle.Position(), cell, ok
}

func Follow(b *bot.Bot) bot.Order {
	return bot.Order{Skill: "follow", Title: "following " + b.Commander.Name, NeedsCommander: true, Run: func(j *bot.Job) {
		trip := &Trip{}
		var reached *geom.Cell
		for {
			position, cell, ok := placeOf(j.Bot, commander(j))
			if ok && (reached == nil || cell != *reached || position.Distance(j.Bot.Body.Position) > farAway) {
				trip.Goals, trip.Near = []geom.Cell{cell}, &position
				if failed := routine.Try(func() { trip.Go(j) }); failed != nil {
					skillsLog.Msg("%s", failed.Detail)
					reached = nil
					j.WaitAfter(pauseAfterFailure, "%s", failed.Detail)
				} else {
					reached = &cell
				}
			}
			j.LookAfterItself()
			lookAtCommander(j)
		}
	}}
}

func GoToSign(name string) bot.Order {
	const mostSearches = 2 // without a way
	return bot.Order{Skill: "go to sign", Args: map[string]any{"sign_name": name}, Title: "go to " + name,
		Run: func(j *bot.Job) {
			trip, withoutWay := &Trip{}, 0
			for attempt := 0; ; attempt++ {
				sign, ok := j.Bot.Signs.Find(j.Bot.Grid, name)
				if !ok {
					routine.Fail(routine.NotFound, "cannot identify sign with name %s", name)
				}
				cell := path.CellAtSign(&j.Bot.Grid.View, sign.Cell)
				if standsOn(j.Bot) == (spot{cell, true}) {
					return
				}
				if attempt == mostAttempts {
					routine.Fail(routine.Stuck, "cannot get to %s", name)
				}
				trip.Goals = []geom.Cell{cell}
				if failed := routine.Try(func() { trip.Go(j) }); failed != nil {
					skillsLog.Msg("%s", failed.Detail)
					if failed.Reason == routine.Danger { // it has tried for long enough
						panic(failed)
					}
					if failed.Reason == routine.NoPath {
						if withoutWay++; withoutWay == mostSearches {
							routine.Fail(routine.NoPath, "cannot get to %s", name)
						}
					}
					j.WaitAfter(pauseAfterFailure, "%s", failed.Detail)
				}
			}
		}}
}

// WalkSigns of the group in their order. Rotate goes from the last sign to the first one again, circulate goes back in
// the opposite order. A sign that the bot cannot get to is left out. The tour ends when there is only one.
func WalkSigns(group string, circulates bool) bot.Order {
	verb := "rotate"
	if circulates {
		verb = "circulate"
	}
	return bot.Order{Skill: "walk signs", Args: map[string]any{"group": group, "walk_type": verb},
		Title: fmt.Sprintf("%s signs in group \"%s\"", verb, group), Run: func(j *bot.Job) {
			tour, trip := bot.Tour{Group: group, GoesBack: circulates}, &Trip{}
			var failed *routine.Failed
			for {
				sign, isOther, ok := tour.Next(j.Bot.Signs, j.Bot.Grid)
				if !ok {
					routine.Fail(routine.NotFound, "no group named '%s'", group)
				}
				if !isOther {
					if failed != nil {
						panic(failed)
					}
					return
				}
				skillsLog.Msg("go to sign %v", sign)
				ticks := j.Ticks
				trip.Goals = []geom.Cell{path.CellAtSign(&j.Bot.Grid.View, sign.Cell)}
				if failed = routine.Try(func() { trip.Go(j) }); failed != nil {
					skillsLog.Msg("%s", failed.Detail)
					j.WaitAfter(pauseAfterFailure, "%s", failed.Detail)
				}
				if j.Ticks == ticks { // more signs may belong to the place where the bot is
					j.Tick()
				}
			}
		}}
}

// DropInventory: the server answers each click with the new content of the slots, so the result is checked there.
func DropInventory() bot.Order {
	return bot.Order{Skill: "drop inventory", Title: "drop inventory", Run: func(j *bot.Job) {
		inventory := j.Bot.Inventory
		for range mostAnswerTicks / answerTicks {
			for _, slot := range inventory.Occupied() {
				inventory.Drop(slot)
			}
			j.Wait(answerTicks)
			if len(inventory.Occupied()) == 0 {
				return
			}
		}
		routine.Fail(routine.Refused, "drop inventory failed, the server did not accept it")
	}}
}

func HoldItem(name string) bot.Order {
	return bot.Order{Skill: "hold item", Args: map[string]any{"item_name": name}, Title: "hold item " + name,
		Run: func(j *bot.Job) { hold(j, name) }}
}

func hold(j *bot.Job, name string) {
	inventory := j.Bot.Inventory
	holds := func() bool { s := inventory.Held(); return !s.IsEmpty() && s.Name() == name }
	if holds() {
		return
	}
	slot, ok := inventory.Find(name)
	if !ok {
		routine.Fail(routine.Missing, "don't have %s in my inventory", name)
	}
	inventory.Hold(slot)
	if !bot.IsInRow(slot) { // once: before the answer comes, another click would undo it
		var found int
		j.Until(func() bool { found, ok = inventory.Find(name); return ok && bot.IsInRow(found) }, mostAnswerTicks,
			routine.Refused, "hold item %s failed, the server did not accept it", name)
		if !holds() {
			inventory.Hold(found)
		}
	}
}
