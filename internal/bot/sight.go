package bot

import (
	"fmt"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/sight"
)

// The bot knows what a player would know. The server sends more: ore in the rock, caves, mobs behind a wall. All that is
// in Bot.sent and in Entities.all, and only the physics of the body may use it. Bot.Grid has what the bot has seen, and
// how it was when it saw it last. Everybody else uses only that.

const (
	ticksOfLook   = 5   // between two looks, when the bot has moved
	ticksOfChange = 10  // when it stands and a block has changed, which it may not even see
	ticksOfStare  = 20  // when nothing has; each look finds a little more
	longestStare  = 160 // twice as long after each look that has found nothing
	stepsAhead    = 3   // blocks
	closeBlocks   = 20  // where the bot notices at once what a broken block has hidden
	movedALittle  = 0.3
	rememberMob   = 100  // ticks after it has gone out of sight
	rememberItem  = 6000 // it stays where it lies, for as long as it exists
	ticksOfFall   = 40   // then it has come to rest
	carriedAway   = 1.0  // blocks
	nameTagRange  = 64   // blocks, one sees the name of a player through a wall
	sneakingFlag  = 2
	mobLookPeriod = 4 // ticks between two looks at the same entity
)

// eyesight is what belongs to looking around.
type eyesight struct {
	sent     *grid.Grid
	known    *grid.Grid // Bot.Grid; a test can put another one there, and then the bot sees all of that
	seen     map[string]map[grid.Column]grid.Seen
	news     chan []geom.Cell // from the look that is under way, or nil
	from     geom.Vec         // where the eyes were
	lookedAt int              // tick
	stare    int              // ticks until the next look, when nothing happens
	changed  bool
	count    uint64
	done     int        // looks
	breaks   *geom.Cell // the block that the bot breaks, or has broken last
}

func (b *Bot) newSight() {
	b.keepSeen()
	b.eyesight = eyesight{sent: grid.New(), known: grid.New(), seen: b.eyesight.seen, count: b.eyesight.count}
	b.Grid = b.known
}

func (b *Bot) seenHere() map[grid.Column]grid.Seen {
	if b.seen == nil {
		b.seen = map[string]map[grid.Column]grid.Seen{}
	}
	if b.seen[b.Dimension.Name] == nil {
		b.seen[b.Dimension.Name] = map[grid.Column]grid.Seen{}
	}
	return b.seen[b.Dimension.Name]
}

// keepSeen before the dimension changes: the bot comes back to what it knows.
func (b *Bot) keepSeen() {
	if b.known != nil {
		for _, column := range b.known.Columns() {
			b.seenHere()[column] = grid.SeenOf(b.known.Chunk(column))
		}
	}
}

// world is what stops the body.
func (b *Bot) world() *grid.View {
	if b.Grid != b.known {
		return &b.Grid.View
	}
	return &b.sent.View
}

func (b *Bot) loadChunk(chunk *grid.Chunk) {
	if old := b.known.Chunk(chunk.Column); old != nil {
		b.seenHere()[chunk.Column] = grid.SeenOf(old)
	}
	b.sent.Load(chunk)
	b.known.Load(grid.Hide(chunk, b.seenHere()[chunk.Column]))
	b.changed = true
}

func (b *Bot) unloadChunk(column grid.Column) {
	if old := b.known.Chunk(column); old != nil {
		b.seenHere()[column] = grid.SeenOf(old)
	}
	if b.Grid.Chunk(column) != nil {
		b.Signs.forget(b.Grid, column)
	}
	b.sent.Unload(column)
	b.known.Unload(column)
}

// blocksChanged: the bot notices at once what it sees, also what was behind. The rest it notices when it looks there.
func (b *Bot) blocksChanged(changes []protocol.BlockChange) {
	for _, change := range changes {
		b.forgetData(change)
		b.sent.Change(change.Cell, change.State)
	}
	if b.Grid != b.known {
		for _, change := range changes {
			b.Grid.Change(change.Cell, change.State)
		}
		return
	}
	b.changed = true
	eyes := b.Body.Eyes()
	for _, change := range changes {
		if !sight.CanSee(&b.sent.View, eyes, change.Cell) {
			continue
		}
		b.learn(change.Cell)
		if !blocks.Of(change.State).IsSeeThrough || eyes.Distance(change.Cell.Vec()) > closeBlocks {
			continue
		}
		for _, side := range [...]geom.Cell{{X: 1}, {X: -1}, {Y: 1}, {Y: -1}, {Z: 1}, {Z: -1}} {
			if next := change.Cell.Offset(side.X, side.Y, side.Z); sight.CanSee(&b.sent.View, eyes, next) {
				b.learn(next)
			}
		}
	}
}

// watchItsStep: a whole look comes too late for what has changed out of view, such as a field behind a wall that was
// grass before. When the bot comes round the corner, it sees at once where it is about to step.
func (b *Bot) watchItsStep() {
	feet, eyes := b.Body.Position.Cell(), b.Body.Eyes()
	for x := feet.X - stepsAhead; x <= feet.X+stepsAhead; x++ {
		for z := feet.Z - stepsAhead; z <= feet.Z+stepsAhead; z++ {
			for y := feet.Y - 4; y <= feet.Y+3; y++ {
				cell := geom.Cell{X: x, Y: y, Z: z}
				if state := b.sent.At(cell); state != b.known.At(cell) && sight.CanSee(&b.sent.View, eyes, cell) {
					b.learn(cell)
				}
			}
		}
	}
}

func (b *Bot) learn(cell geom.Cell) {
	if state := b.sent.At(cell); state.ID >= 0 {
		b.known.Change(cell, state.ID)
		if facts := b.facts(cell); facts != nil {
			facts.learn(cell)
		}
	}
}

// lookAround in every tick. The look itself takes some milliseconds and has a thread of its own.
func (b *Bot) lookAround() {
	b.lookAtEntities()
	if b.Grid != b.known {
		return
	}
	x0, x1 := geom.Span(b.Body.Box().MinX-0.1, b.Body.Box().MaxX+0.1)
	z0, z1 := geom.Span(b.Body.Box().MinZ-0.1, b.Body.Box().MaxZ+0.1)
	for x := x0; x < x1; x++ { // what it touches
		for z := z0; z < z1; z++ {
			for y := geom.Floor(b.Body.Position.Y - 0.6); y <= geom.Floor(b.Body.Eyes().Y); y++ {
				b.learn(geom.Cell{X: x, Y: y, Z: z})
			}
		}
	}
	b.watchItsStep()
	if b.Ticks%ticksOfChange == 0 {
		b.noticeData()
	}
	if b.news != nil {
		select {
		case cells := <-b.news:
			for _, cell := range cells {
				b.learn(cell)
			}
			b.news = nil
			b.done++
			if len(cells) > 0 {
				b.stare = ticksOfStare
			} else {
				b.stare = min(max(2*b.stare, ticksOfStare), longestStare)
			}
		default:
		}
		return
	}
	if b.done > 0 && b.Ticks < b.nextLook() {
		return
	}
	eyes := b.Body.Eyes()
	news, world, known := make(chan []geom.Cell, 1), b.sent.Freeze(), b.known.Freeze()
	b.count++
	seed := b.count
	b.news, b.from, b.changed, b.lookedAt = news, eyes, false, b.Ticks
	go func() { news <- sight.Look(world, known, eyes, seed) }()
}

// nextLook is the tick in which it begins, as long as nothing changes.
func (b *Bot) nextLook() int {
	wait := b.stare
	if b.changed {
		wait = min(wait, ticksOfChange)
	}
	if b.Body.Eyes().Distance(b.from) > movedALittle {
		wait = min(wait, ticksOfLook)
	}
	return b.eyesight.lookedAt + wait
}

// Looks is how many times it has looked around in this dimension.
func (b *Bot) Looks() int { return b.done }

// LookAround waits until the bot knows what it sees from where it stands.
func (b *Bot) LookAround(j *Job) {
	b.changed = true
	end := b.done + 2 // one can have begun elsewhere
	defer j.WaitingFor(0, "%v", routine.Changing(func() string {
		if b.news != nil {
			return fmt.Sprintf("%d looks around, the next one is under way since tick %d", end-b.done, b.eyesight.lookedAt)
		}
		return fmt.Sprintf("%d looks around, the next one begins in tick %d", end-b.done, b.nextLook())
	}))()
	for b.done < end && b.Grid == b.known {
		j.Wait(1)
	}
}

// ---- entities

func (b *Bot) lookAtEntities() {
	es := b.Entities
	for _, e := range es.all {
		if b.Grid != b.known || (b.Ticks+e.ID)%mobLookPeriod == 0 && b.sees(e) {
			if e.fallsTill > 0 && e.isTold {
				tellOfDrop(e, "seen")
			}
			e.isSeen(b.Ticks)
			e.fallsTill = 0
		} else if b.Ticks <= e.fallsTill {
			e.isSeen(b.Ticks)
		}
	}
	es.refresh(b.Ticks)
	for _, e := range es.seen {
		if _, ok := e.Item(); ok && e.Name == "item" && !e.isTold {
			e.isTold = true
			if e.fallsTill > 0 {
				tellOfDrop(e, "falls out of sight")
			} else {
				tellOfDrop(e, "seen")
			}
		}
	}
}

// Breaks is for who breaks a block: the bot knows then that something falls out of it and where that comes to rest, also
// when it does not see it, such as behind a trunk.
func (b *Bot) Breaks(cell geom.Cell) { b.breaks = &cell }

// fallsOutOfMine is whether it has come out of the block that the bot breaks. The server sends it before it says that the
// block is gone, and the bot breaks no other one until then.
func (b *Bot) fallsOutOfMine(e *Entity) bool {
	return e.Name == "item" && b.breaks != nil && e.Position().Cell() == *b.breaks
}

// tellOfDrop to the debug log what the bot knows of a thing on the ground.
func tellOfDrop(e *Entity, what string) {
	if logbook.IsDebugging() {
		stack, _ := e.Item()
		logbook.Debug("drop").Text("what", what).Int("id", e.ID).Text("item", stack.Name()).Int("count", stack.Count).
			Point("at", e.Position()).End()
	}
}

// noticed: it has just appeared, or it has hit the bot.
func (b *Bot) noticed(e *Entity, isCertain bool) {
	if isCertain || b.Grid != b.known || b.sees(e) {
		e.isSeen(b.Ticks)
		b.Entities.refresh(b.Ticks)
	}
}

func (b *Bot) sees(e *Entity) bool {
	at, eyes := e.Position(), b.Body.Eyes()
	if e.IsPlayer() && at.Distance(eyes) <= nameTagRange {
		if flags, _ := e.Data["shared_flags"].(int); flags&sneakingFlag == 0 {
			return true
		}
	}
	heights := []float64{0.2, 0.8, 1.5}
	if e.Name == "item" {
		heights = heights[:1]
	}
	return slices.ContainsFunc(heights, func(up float64) bool {
		return sight.IsInSight(&b.sent.View, eyes, at.Offset(0, up, 0))
	})
}

const never = math.MinInt / 2

// refresh the list of those that the bot knows of.
func (es *Entities) refresh(now int) {
	es.seen = es.seen[:0:0] // somebody can still go over the old one
	for _, e := range es.all {
		most := rememberMob
		if e.Name == "item" {
			most = rememberItem
		}
		isAway := e.fallsTill > 0 && now > e.fallsTill && e.Position().Distance(e.seenIn) > carriedAway // nobody has seen where
		if now-e.seenAt <= most && !isAway {
			es.seen = append(es.seen, e)
		}
	}
}
