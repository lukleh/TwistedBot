package skills

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// The order "bring": the bot gets something, goes to the commander and throws it to them.

const (
	mostToBring      = 640
	waitForCommander = 1200 // ticks
	handOverDistance = 4
	tooNearToThrow   = 2   // the bot would pick up again what it throws
	mostMisses       = 20  // times in a row that the commander has moved before the bot could throw
	aimTolerance     = 0.1 // blocks that the bot may slide after it has aimed
	thrownAtOnce     = 8   // before the bot looks again whether the commander is there
	comesNearer      = 4   // blocks that the bot has to come nearer to a place that it does not see, to go on
)

// Gathering is the plugin with the command "bring".
func Gathering(b *bot.Bot) {
	watchDeliveries(b)
	b.Command(bot.Command{Verb: "bring", Help: []string{"bring you logs from trees, what is in the ground, what " +
		"falls out of other blocks, or what animals drop, for example 'bring 10 logs', 'bring 5 birch logs', " +
		"'bring 20 cobblestone', 'bring 2 poppy', 'bring 5 beef' or 'bring 5 meat'"}, Do: func(args []string) {
		count, ok := 0, false
		if len(args) >= 2 {
			count, ok = countOf(args[0])
		}
		if !ok || count > mostToBring {
			b.Chat.Say(fmt.Sprintf("bring how many of what? From 1 to %d, for example 'bring 10 logs'", mostToBring))
			return
		}
		what, ok := whatToBring(b, args[1:])
		if !ok {
			b.Chat.Say("I can only bring logs so far, what is in the ground, like cobblestone, what falls out of other blocks, " +
				"like flowers, and what animals drop, like beef")
			return
		}
		b.Jobs.Give(Bring(what, count))
	}})
}

// whatToBring by the words, also when they are of more than one.
func whatToBring(b *bot.Bot, words []string) (what string, ok bool) {
	name := strings.TrimPrefix(strings.Join(words, "_"), "minecraft:")
	for _, what := range []string{name, strings.TrimSuffix(name, "s")} {
		if what == "log" {
			what = "logs"
		}
		if _, isItem := gamedata.ItemIDs[what]; what == "logs" || isPlainLog(what) && isItem || isMined(what) || isCaught(what) || growsOn(b, what) {
			return what, true
		}
	}
	return name, false
}

// growsOn is whether the item falls out of a block that there is in the open country.
func growsOn(b *bot.Bot, item string) bool {
	return isDugOut(item) && slices.ContainsFunc(know.To(named("item:"+item)), func(w *know.Way) bool {
		return canDigFor(w) && slices.ContainsFunc(dugBlocks(w), func(block string) bool {
			block, _, _ = strings.Cut(block, "{")
			return growsWild()[block] || b.IsInTag("block", "flowers", firstStates()[block].BlockID)
		})
	})
}

func inWords(name string) string { return strings.ReplaceAll(name, "_", " ") }

// Bring so many to the commander, also from what the bot has already. When it starts again, it knows how many it has
// given them.
func Bring(what string, count int) bot.Order {
	d := &delivery{}
	return bot.Order{Skill: "bring", Args: map[string]any{"what": what, "count": count},
		Title: "bring " + strconv.Itoa(count) + " " + inWords(what), NeedsCommander: true, Patience: waitForCommander,
		Run: func(j *bot.Job) { bring(j, what, count, d) }}
}

func bring(j *bot.Job, what string, count int, d *delivery) {
	b := j.Bot
	w, from, ok := sourceOf(b, what)
	if !ok {
		routine.Fail(routine.NotFound, "I do not know where %s comes from", what)
	}
	if left := count - d.given; left > 0 {
		position, _, _ := placeOf(b, commander(j))
		meetingPlace, _ := path.CellBelow(&b.Grid.View, position)
		failed := routine.Try(func() {
			collectFor(j, w, left, from, meetingPlace)
			handOver(j, w, left, d, meetingPlace)
		})
		if failed != nil {
			said := []string{failed.Detail}
			if confirmed := d.given - d.unconfirmed; confirmed > 0 {
				said = append(said, fmt.Sprintf("I have thrown %d %s", confirmed, w.name))
			}
			routine.Fail(failed.Reason, "%s", strings.Join(append(said, d.problems(w.name)...), ", "))
		}
	}
	defer j.WaitingFor(mostPickUpTicks, "the commander to pick up what I have thrown")()
	for waited := 0; waited < mostPickUpTicks && d.isOnItsWay(b.Ticks); waited++ {
		j.Tick()
	}
	if problems := d.problems(w.name); len(problems) > 0 {
		routine.Fail(routine.Refused, "%s", strings.Join(problems, ", "))
	}
}

// collectFor the commander. The bot does not go for things where it cannot get back. When it stands on a ledge above the
// commander, there is no way back from anywhere else, so it goes to them first and then tries again.
func collectFor(j *bot.Job, w wanted, count int, from source, meetingPlace geom.Cell) {
	failed := routine.Try(func() { collect(j, w, count, from) })
	if failed == nil {
		return
	}
	if !w.hasRoom(j.Bot) || !comeDown(j, meetingPlace) {
		panic(failed)
	}
	from.moved()
	collect(j, w, count, from)
}

// comeDown to the place when there is no way back from there. It returns whether that was so.
func comeDown(j *bot.Job, place geom.Cell) bool {
	start := standsOn(j.Bot)
	if !start.found || start.cell == place ||
		Search(j, path.Query{Start: start.cell, Goals: []geom.Cell{place}, Return: path.ByAnyWay}).Outcome == path.Found {
		return false
	}
	failed := routine.Try(func() { (&Trip{Goals: []geom.Cell{place}}).Go(j) })
	if failed != nil && failed.Reason != routine.NoPath {
		panic(failed)
	}
	return failed == nil
}

// ---- to the commander

// handOver throws them to the commander, a few at once, and goes to them again when they have moved. What does not get
// to them is not thrown again.
func handOver(j *bot.Job, w wanted, count int, d *delivery, meetingPlace geom.Cell) {
	defer j.Doing("hand over %d %s", count, w.name)()
	for misses := 0; count > 0; {
		meet(j, w, meetingPlace)
		thrown := throwSome(j, w, count, d)
		count -= thrown
		if misses++; thrown > 0 {
			misses = 0
		}
		if misses == mostMisses {
			routine.Fail(routine.NoPath, "I have %d %s but %s moves too much", w.held(j.Bot), w.name, j.Bot.Commander.Name)
		}
	}
}

// canHandOver is whether the commander is where the bot can throw something to them, now.
func canHandOver(b *bot.Bot) bool {
	entity := b.Commander.Entity()
	if entity == nil {
		return false
	}
	position, cell, ok := placeOf(b, entity)
	return position.Distance(b.Body.Position) <= handOverDistance &&
		(ok && standsOn(b) == spot{cell, true} || throwComesTo(&b.Grid.View, b.Body.Eyes(), entity.Position()))
}

// meet goes where the bot can throw something to the commander, or waits for them. They can go away again at once.
func meet(j *bot.Job, w wanted, meetingPlace geom.Cell) {
	b := j.Bot
	for attempt := 0; ; attempt++ {
		if !b.Commander.InGame() {
			goBack(j, meetingPlace)
			j.Until(b.Commander.InGame, waitForCommander, routine.NotFound, "I have %d %s but cannot see %s", w.held(b),
				w.name, b.Commander.Name)
		}
		if canHandOver(b) {
			if commander(j).Position().Distance(b.Body.Position) < tooNearToThrow {
				stepBack(j)
			}
			return
		}
		if attempt == mostFailures {
			routine.Fail(routine.NoPath, "I have %d %s but cannot get to %s", w.held(b), w.name, b.Commander.Name)
		}
		failed := routine.Try(func() {
			position, cell, ok := placeOf(b, commander(j))
			if !ok {
				routine.Fail(routine.Moved, "%s is in the air", b.Commander.Name)
			}
			trip := &Trip{Goals: []geom.Cell{cell}}
			if position.Distance(b.Body.Position) > handOverDistance { // near but behind a wall: go all the way
				trip.Near = &position
			}
			trip.Go(j)
		})
		if failed != nil {
			collectingLog.Msg("%s", failed.Detail)
			j.WaitAfter(pauseAfterFailure, "%s", failed.Detail)
		}
	}
}

// goBack to where the commander was, as near as the bot can, also when the place is so far that the server does not send
// it.
func goBack(j *bot.Job, place geom.Cell) {
	b := j.Bot
	try := func(cell geom.Cell) bool {
		failed := routine.Try(func() { (&Trip{Goals: []geom.Cell{cell}}).Go(j) })
		if failed != nil {
			collectingLog.Msg("%s", failed.Detail)
		}
		return failed == nil
	}
	for failures := 0; !b.Commander.InGame() && failures < mostFailures; {
		if try(place) {
			return
		}
		if start := standsOn(b); start.found {
			view, nearest := b.Grid.Freeze(), start.cell
			for _, cell := range routine.Compute(j.Routine, func(ctx context.Context) []geom.Cell {
				return path.Flood(ctx, view, path.Query{Start: start.cell, For: "where the commander could be reached"}).Cells()
			}).Result() {
				if cell.Distance(place) < nearest.Distance(place) {
					nearest = cell
				}
			}
			if start.cell.Distance(place)-nearest.Distance(place) > comesNearer && try(nearest) {
				continue
			}
		}
		failures++
		j.WaitAfter(pauseAfterFailure, "no way to where %s was, %d times", b.Commander.Name, failures)
	}
}

// stepBack to somewhere near from where the bot can throw. When there is no such place it stays, or comes back. It does
// not stop exactly in the middle, so a place can turn out to be a bad one.
func stepBack(j *bot.Job) {
	b := j.Bot
	entity := commander(j)
	at, view := entity.Position(), b.Grid.Freeze()
	cells := routine.Compute(j.Routine, func(context.Context) (cells []geom.Cell) {
		space := path.NewSpace(view)
		for x := -3; x <= 3; x++ {
			for y := -1; y <= 1; y++ {
				for z := -3; z <= 3; z++ {
					place := space.At(at.Cell().Offset(x, y, z))
					distance := place.Middle().Distance(at)
					if place.CanStand && distance > tooNearToThrow+0.3 && distance < handOverDistance-0.3 &&
						throwComesTo(view, place.Middle().Offset(0, eyeLevel, 0), at) {
						cells = append(cells, place.Cell)
					}
				}
			}
		}
		return cells
	}).Result()
	failed := routine.Try(func() {
		for len(cells) > 0 && entity.Position().Cell() == at.Cell() {
			(&Trip{Goals: cells}).Go(j)
			standStill(j)
			here := standsOn(b)
			if !here.found || !slices.Contains(cells, here.cell) || throwComesTo(&b.Grid.View, b.Body.Eyes(), entity.Position()) {
				return
			}
			cells = slices.DeleteFunc(slices.Clone(cells), func(cell geom.Cell) bool { return cell == here.cell })
			if _, cell, ok := placeOf(b, entity); len(cells) == 0 && ok {
				(&Trip{Goals: []geom.Cell{cell}}).Go(j)
			}
		}
	})
	if failed != nil {
		collectingLog.Msg("%s", failed.Detail)
	}
}

// ---- throwing

// throwSome of them from one slot. It returns how many were thrown, or could have been.
//
// One by one: a whole stack could have grown on the server by what the bot has just picked up. What the server may have
// thrown is never thrown again. So the commander rather gets less than more, and hears how many may be missing. Nothing
// is thrown when anything that matters has changed while the bot turned; then the bot tries it again.
func throwSome(j *bot.Job, w wanted, count int, d *delivery) int {
	b, inventory := j.Bot, j.Bot.Inventory
	askForContent(j)
	if !inventory.Cursor.IsEmpty() { // the first click would throw it
		inventory.PutAwayCursor()
		askForContent(j)
		if !inventory.Cursor.IsEmpty() {
			routine.Fail(routine.Refused, "I hold %v and have no room for it", inventory.Cursor)
		}
	}
	before, _ := inventory.Answer()
	if !canHandOver(b) {
		return 0
	}
	target := commander(j).Position()
	if way := target.Sub(b.Body.Position); way.X != 0 || way.Z != 0 {
		b.Body.Yaw, _ = way.Angles()
	}
	b.Body.Pitch = throwingPitch(b.Body.Eyes(), target)
	position, yaw, pitch := b.Body.Position, b.Body.Yaw, b.Body.Pitch
	j.Tick() // the server has to know where the bot looks
	if !inventory.Cursor.IsEmpty() || !canHandOver(b) || commander(j).Position().Distance(target) > 1 ||
		b.Body.Position.Distance(position) > aimTolerance || b.Body.Yaw != yaw || b.Body.Pitch != pitch {
		return 0
	}
	slots := inventory.Occupied()
	i := slices.IndexFunc(slots, func(slot int) bool { return w.isItem(inventory.Slots[slot]) })
	if i < 0 {
		routine.Fail(routine.Missing, "%d %s are missing, I do not have them any more", count, w.name)
	}
	stack := inventory.Slots[slots[i]]
	name := stack.Name()
	count = min(count, stack.Count, thrownAtOnce)
	d.begin(b)
	d.given += count
	d.unconfirmed += count
	// What somebody gives the bot raises it. What the bot picks up can lower it, before the new slots come.
	had := max(before[name], inventory.Counts()[name]-inventory.PickedUp[name])
	hand := handOf(b.Body.Eyes())
	d.hands = func() []geom.Vec { return []geom.Vec{hand, handOf(b.Body.Eyes())} } // the server can move the bot before it throws
	defer func() { d.hands = nil }()
	for range count {
		inventory.ThrowOne(slots[i])
	}
	askForContent(j)
	// Less when the server has refused some, or when somebody has given the bot some. It cannot tell which.
	after, _ := inventory.Answer()
	d.unconfirmed -= max(0, min(count, had-after[name]))
	return count
}
