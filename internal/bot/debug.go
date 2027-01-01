package bot

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

// What the bot writes to the debug log about itself: how it is, and the blocks around it when something has ended badly.
// Nothing here changes what it does.

const (
	stateTicks   = 20 // between two states when nothing has changed
	nearBy       = 16 // blocks, whom it lists
	mostNear     = 8
	placesInCode = 6

	sceneRadius   = 8    // blocks
	sceneTicks    = 20   // between two scenes
	sameSceneTick = 1200 // between two for the same reason at the same place
	mostScenes    = 500  // that it remembers
	longStanding  = 400  // ticks, then it is worth a scene

	slowTick = 20 * time.Millisecond // of the 50 that there are
	lateTick = 50 * time.Millisecond // after the one before should have ended
)

// debugging is what the last records were.
type debugging struct {
	state    state
	wholeAt  int // the tick of the last record with everything
	hasBegun bool
	isBroken bool   // there was a bug in what writes the state
	items    uint64 // the sum of the inventory
	doingAt  int    // the tick since when it does that
	scenes   map[scene]int
	sceneAt  int
	hurtBy   string // the last time

	worst     time.Duration
	worstAt   int // tick
	began     time.Time
	partBegan time.Time
	parts     []partOfTick
}

// partOfTick is how long something took in this tick.
type partOfTick struct {
	name string
	took time.Duration
}

// begins the tick.
func (d *debugging) begins(now time.Time) {
	if late := now.Sub(d.began) - timeStep; !d.began.IsZero() && late > lateTick {
		logbook.Debug("slow").Num("late_ms", late.Seconds()*1000).End()
	}
	d.began, d.partBegan, d.parts = now, now, d.parts[:0]
}

// ends the part of the tick since the one before.
func (d *debugging) ends(part string) {
	if logbook.IsDebugging() {
		now := time.Now()
		d.parts, d.partBegan = append(d.parts, partOfTick{part, now.Sub(d.partBegan)}), now
	}
}

// writeSlow says what of the tick took so long, and whether the garbage collection has run meanwhile.
func (d *debugging) writeSlow(took time.Duration) {
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	r := logbook.Debug("slow").Num("ms", took.Seconds()*1000).Each("parts", len(d.parts), func(i int, r *logbook.Record) {
		r.Text("part", d.parts[i].name).Num("ms", d.parts[i].took.Seconds()*1000)
	})
	r.Int("goroutines", runtime.NumGoroutine()).Int("heap_mb", int(memory.HeapAlloc>>20)).Int("collections", int(memory.NumGC))
	if memory.NumGC > 0 && time.Unix(0, int64(memory.LastGC)).After(d.began) {
		r.Bool("collected", true)
	}
	r.End()
}

// state is what makes a new record at once when it changes.
type state struct {
	cell             geom.Cell
	health           float64
	food             int
	held             string
	jump, sneak, run bool
	isMoving         bool
	doing, waits     string
	still            string // why it cannot move at all
}

// scene is a reason and where it was.
type scene struct {
	why string
	at  geom.Cell
}

// whyStill is why the bot does nothing in this tick, whatever it was told, or "".
func (b *Bot) whyStill() string {
	switch {
	case b.IsDead:
		return "dead"
	case !b.isPlaced:
		return "the server has not said where it is"
	case !b.CanMove():
		return "the blocks around it have not come"
	case b.Jobs.sleepUntil > b.Ticks:
		return "waits before the next start"
	}
	return ""
}

// describe is at the end of each tick. It is only called when there is a debug log. A bug in it must not end the bot.
func (b *Bot) describe(took time.Duration) {
	d := &b.debugging
	if d.isBroken {
		return
	}
	defer func() {
		if p := recover(); p != nil {
			d.isBroken = true
			jobsLog.Msg("bug in the debug log, no more states: %v\n%s", p, debug.Stack())
		}
	}()
	b.describeState(took)
}

func (b *Bot) describeState(took time.Duration) {
	d, js := &b.debugging, b.Jobs
	if took > d.worst {
		d.worst, d.worstAt = took, b.Ticks
	}
	if took > slowTick {
		d.writeSlow(took)
	}
	if sum := b.Inventory.sum(); sum != d.items {
		d.items = sum
		logbook.Debug("items").Texts("items", b.itemsText()).End()
	}
	now := state{cell: b.Body.Position.Cell(), health: b.Status.Health, food: b.Status.Food, held: nameOf(b.Inventory),
		jump: b.keys.Jump, sneak: b.keys.Sneak, run: b.keys.Sprint, isMoving: b.moves && b.keys.Direction != (geom.Vec2{}),
		still: b.whyStill()}
	job, most, waited := js.running(), 0, 0
	if job != nil {
		now.doing = job.text()
		now.waits, most, waited = job.WaitsFor()
	}
	if now.doing != d.state.doing {
		d.doingAt = b.Ticks
	}
	isTime := !d.hasBegun || b.Ticks-d.wholeAt >= stateTicks
	if !isTime && now == d.state {
		return
	}
	d.state = now
	r := logbook.Debug("state").Point("at", b.Body.Position).Point("velocity", b.Body.Velocity).
		Num("yaw", b.Body.Yaw).Num("pitch", b.Body.Pitch).Bool("ground", b.Body.OnGround).
		Num("health", now.health).Int("food", now.food).Text("held", now.held).
		Text("keys", b.keysText()).Known("still", now.still).Text("doing", now.doing).Int("doing_for", b.Ticks-d.doingAt)
	if now.waits != "" {
		r.Text("waits", now.waits).Int("waited", waited).Int("waits_most", most)
	}
	if job != nil {
		r.Known("code", job.Place(placesInCode))
	}
	if js.urgent != nil && js.job != nil {
		r.Text("interrupted", js.job.text())
	}
	if js.standing.lookedAt == b.Ticks {
		r.Int("stands", b.Ticks-js.standing.since)
	}
	if isTime { // what changes slowly, or all the time
		r.Num("saturation", b.Status.Saturation).Int("air", b.Status.Air()).Text("mode", b.Status.GameMode.String()).
			Text("dimension", b.Dimension.Name).Num("worst_ms", d.worst.Seconds()*1000).Int("worst_tick", d.worstAt)
		if ticks, ok := b.Clock.Ticks(); ok {
			r.Int("day_ticks", ticks)
		}
		near, hidden := b.near()
		r.Texts("near", near).Texts("hidden", hidden)
		d.worst, d.wholeAt, d.hasBegun = 0, b.Ticks, true
	}
	r.End()
}

// running is the job that has the bot now, or nil.
func (js *Jobs) running() *Job {
	if js.urgent != nil {
		return js.urgent
	}
	return js.job
}

// text is all that it does, from the order down to the last detail.
func (j *Job) text() string {
	if activity := j.Activity(); activity != "" {
		return j.order.Title + ": " + activity
	}
	return j.order.Title
}

func nameOf(v *Inventory) string {
	if held := v.Held(); !held.IsEmpty() {
		return held.Name()
	}
	return ""
}

// keysText such as "sprint jump 0.71 -0.71", with the direction.
func (b *Bot) keysText() string {
	var out []string
	if b.keys.Sprint {
		out = append(out, "sprint")
	}
	if b.keys.Jump {
		out = append(out, "jump")
	}
	if b.keys.Sneak {
		out = append(out, "sneak")
	}
	if b.moves && b.keys.Direction != (geom.Vec2{}) {
		out = append(out, fmt.Sprintf("%.2f %.2f", b.keys.Direction.X, b.keys.Direction.Z))
	}
	return strings.Join(out, " ")
}

// itemsText is what it carries, such as "36: 12 cobblestone" with the slot.
func (b *Bot) itemsText() (out []string) {
	for _, slot := range b.Inventory.Occupied() {
		out = append(out, fmt.Sprintf("%d: %d %s", slot, b.Inventory.Slots[slot].Count, b.Inventory.Slots[slot].Name()))
	}
	return out
}

// near are those around that the bot knows of, such as "zombie 7.3", and those that only the server knows of.
func (b *Bot) near() (known, hidden []string) {
	add := func(out []string, e *Entity) []string {
		if _, isItem := e.Data["item"]; isItem || e.Name == "experience_orb" || len(out) == mostNear {
			return out
		}
		return append(out, fmt.Sprintf("%s %.1f", e.Name, e.Position().Distance(b.Body.Position)))
	}
	for _, e := range b.Entities.Near(b.Body.Position, nearBy) {
		known = add(known, e)
	}
	for _, e := range b.Entities.all {
		if b.Entities.Get(e.ID) == nil && e.Position().Distance(b.Body.Position) <= nearBy {
			hidden = add(hidden, e)
		}
	}
	return known, hidden
}

// hurt is for the bot and those near it. It keeps the last time for the scene of a death.
func (b *Bot) hurt(e protocol.DamageEvent) {
	if !logbook.IsDebugging() {
		return
	}
	who, by, health := "the bot", "nobody", b.Status.Health
	if e.Entity != b.ID {
		entity := b.Entities.get(e.Entity)
		if entity == nil || entity.Position().Distance(b.Body.Position) > nearBy {
			return
		}
		who = entity.Name
		health, _ = entity.Data["health"].(float64)
	}
	r := logbook.Debug("hurt").Text("who", who).Int("id", e.Entity).Text("how", e.Kind).Num("health", health)
	switch attacker := b.Entities.get(e.Attacker); {
	case e.Attacker == b.ID:
		by = "the bot"
	case attacker != nil:
		by = fmt.Sprintf("%s %d at %v", attacker.Name, attacker.ID, attacker.Position())
		r.Int("by_id", attacker.ID).Num("distance", attacker.Position().Distance(b.Body.Position)).
			Bool("known", b.Entities.Get(attacker.ID) != nil)
	}
	r.Text("by", by).End()
	if e.Entity == b.ID {
		b.debugging.hurtBy = fmt.Sprintf("%s by %s in tick %d, health was %.1f", e.Kind, by, b.Ticks, health)
	}
}

// Scene writes down what is around the bot and around the places, because something has ended badly there: why in a word
// or two, and the details. Not often, and not again for the same reason at the same place. It says for each block what
// the bot knows, and what is really there. The second is only for who looks for the mistake, the bot does not know it.
func (b *Bot) Scene(why, detail string, places ...geom.Cell) {
	if !logbook.IsDebugging() {
		return
	}
	d, here := &b.debugging, b.Body.Position.Cell()
	key := scene{why, here}
	if len(places) > 0 {
		key.at = places[0]
	}
	last, isSame := d.scenes[key]
	isRare := why == "death" || why == "bug"
	leaveOut := func(because string, tick int) { // so that nobody looks for it
		logbook.Debug("no_scene").Text("why", why).Text("detail", detail).Cell("cell", here).Cells("places", places).
			Text("because", because).Int("see_tick", tick).End()
	}
	if isSame && b.Ticks-last < sameSceneTick {
		leaveOut("there is one for the same reason at the same place", last)
		return
	}
	if !isRare && len(d.scenes) > 0 && b.Ticks-d.sceneAt < sceneTicks {
		leaveOut("there was one just now", d.sceneAt)
		return
	}
	if d.scenes == nil || len(d.scenes) > mostScenes {
		d.scenes = map[scene]int{}
	}
	d.scenes[key], d.sceneAt = b.Ticks, b.Ticks

	doing := ""
	if job := b.Jobs.running(); job != nil {
		doing = job.text()
	}
	var mobs []string
	for _, e := range b.Entities.all {
		how := ""
		if b.Entities.Get(e.ID) == nil {
			how = ", the bot does not know of it"
		}
		if health, ok := e.Data["health"].(float64); ok {
			how += fmt.Sprintf(", health %g", health)
		}
		mobs = append(mobs, fmt.Sprintf("%s %d at %v, %.1f from the bot%s", e.Name, e.ID, e.Position(),
			e.Position().Distance(b.Body.Position), how))
	}
	items := b.itemsText()
	position, status, held := b.Body.Position, b.Status, nameOf(b.Inventory)
	known, sent := b.Grid.Freeze(), b.sent.Freeze()
	if b.Grid != b.known {
		sent = known
	}
	boxes := boxesAround(here, places)
	logbook.DebugLater("scene", func(r *logbook.Record) {
		r.Text("why", why).Text("detail", detail).Point("at", position).Cell("cell", here).Cells("places", places).
			Num("health", status.Health).Int("food", status.Food).Text("held", held).Text("doing", doing).
			Texts("mobs", mobs).Texts("items", items)
		p := palette{numbers: map[string]int{}}
		r.Each("boxes", len(boxes), func(i int, r *logbook.Record) {
			low, high := boxes[i][0], boxes[i][1]
			r.Cell("low", low).Cell("high", high).Ints("known", p.runs(known, low, high)).Ints("real", p.runs(sent, low, high))
		})
		r.Texts("palette", p.names)
	})
}

// boxesAround the bot and the places, one for all that are near each other.
func boxesAround(here geom.Cell, places []geom.Cell) (out [][2]geom.Cell) {
	around := func(c geom.Cell) [2]geom.Cell {
		return [2]geom.Cell{c.Offset(-sceneRadius, -sceneRadius, -sceneRadius), c.Offset(sceneRadius, sceneRadius, sceneRadius)}
	}
	out = append(out, around(here))
	for _, place := range places[:min(len(places), 2)] {
		way := place.Sub(here)
		box := around(place)
		if max(way.X, -way.X, way.Y, -way.Y, way.Z, -way.Z) > 2*sceneRadius {
			out = append(out, box)
			continue
		}
		low, high := out[0][0], out[0][1]
		out[0] = [2]geom.Cell{{X: min(low.X, box[0].X), Y: min(low.Y, box[0].Y), Z: min(low.Z, box[0].Z)},
			{X: max(high.X, box[1].X), Y: max(high.Y, box[1].Y), Z: max(high.Z, box[1].Z)}}
	}
	return out
}

// palette has the names of the blocks in a scene.
type palette struct {
	names   []string
	numbers map[string]int
}

// runs are pairs: a block and how many of it follow each other, along x, then z, then y, from the lowest cell.
func (p *palette) runs(view *grid.View, low, high geom.Cell) (out []int) {
	for y := low.Y; y <= high.Y; y++ {
		for z := low.Z; z <= high.Z; z++ {
			for x := low.X; x <= high.X; x++ {
				name := view.State(x, y, z).String()
				number, ok := p.numbers[name]
				if !ok {
					number = len(p.names)
					p.numbers[name], p.names = number, append(p.names, name)
				}
				if last := len(out) - 2; last >= 0 && out[last] == number {
					out[last+1]++
				} else {
					out = append(out, number, 1)
				}
			}
		}
	}
	return out
}
