package skills

import (
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// The bow. Whether to draw it is a part of the choice of each step, see footwork.go: this is how the arrow flies, whom it
// could hit, and what the hands do. The numbers are those recorded on the server.

const (
	aBow    = "bow"
	anArrow = "arrow"

	fullDraw       = 21   // ticks: with 20 the server sometimes counted 19, and the arrow was slower
	shotSpeed      = 3    // blocks in a tick, of a full draw
	shotDamage     = 8.2  // the mean of 24 hits
	belowTheEyes   = 0.1  // there it begins
	hitsAtHeight   = 0.6  // of the body, where the bot aims
	serverLater    = 2    // ticks: the bow is let go in the next one, and the place of the mob is older than the bot hears it
	oldPlace       = 5    // ticks: one that has not moved for so long stands
	arrowStrays    = 0.03 // blocks beside the line for each block of the way, more than any of 20 shots did
	keepsClear     = 0.6  // blocks around those whom it must not hit, and so much more in each tick, because they walk
	walksAside     = 0.15
	missesFrom     = 32           // blocks, from where on it does not shoot. In between the part that hits goes down evenly
	shotIsWorth    = 1            // health: so much less the others do when they die one shot sooner
	waitsForLine   = 10           // ticks that it holds the drawn bow when something is in the way
	longestWait    = 2 * fullDraw // ticks that count: for a blow, when it could shoot
	arrowIsWorth   = 0.1          // health, or the time to get another one
	shootsFrom     = 12           // blocks: who comes so near is a danger for who can shoot
	nearSpoils     = 8            // blocks; what lies farther away after a fight is not worth the way
	spoilCells     = 200          // of the search for a way there
	spoilsTicks    = 600          // after a fight
	arrowHasLanded = 30           // ticks after the shot
)

// spoils are what the bot picks up after a fight: what it needs to shoot.
var spoils = []string{anArrow, aBow, "string"}

// shotFromBow are the arrows that it has a use for.
var shotFromBow = []string{anArrow, "spectral_arrow"}

// smallThings are what a bow and arrows are made of, and the arrows. It carries them, and does not go far for them.
var smallThings = append([]string{"string", "flint", "feather"}, shotFromBow...)

// fragile are things without a life that an arrow breaks, or moves.
var fragile = []string{"item_frame", "glow_item_frame", "painting", "leash_knot", "end_crystal"}

// bowSlot is where the bow is, in the bottom row, when the bot could shoot with it at once.
func bowSlot(b *bot.Bot) (slot int, ok bool) {
	slot, ok = b.Inventory.Find(aBow)
	return slot, ok && bot.IsInRow(slot) && arrowsOf(b) > 0
}

func canShoot(b *bot.Bot) bool { _, ok := bowSlot(b); return ok }

func arrowsOf(b *bot.Bot) (count int) {
	for _, name := range shotFromBow {
		count += b.Inventory.CountShared(name)
	}
	return count
}

// shot is what the bot could shoot at now.
type shot struct {
	foe  foe
	hits float64  // the part of the arrows that do
	aim  geom.Vec // where to look

	isLess bool // than a blow: one that goes for the commander turns to the bot with that
}

// worth of it, in health.
func (s *shot) worth() float64 { return shotIsWorth*s.hits - arrowIsWorth }

// hitsFrom so far away is the part of the arrows that hit. Who walks goes somewhere else meanwhile.
func hitsFrom(distance float64) float64 { return max(0, 1-distance/missesFrom) }

// flightOf an arrow that begins at zero without a speed, after so many ticks: how far a speed of one gets it, and how deep
// it falls. In a part of a tick it goes straight.
func flightOf(ticks float64) (reach, drop float64) {
	still, pushed := arrow{}, arrow{velocity: geom.Vec{X: 1}}
	for ; ticks >= 1; ticks-- {
		still, pushed = still.next(), pushed.next()
	}
	return pushed.at.X + ticks*pushed.velocity.X, -still.at.Y - ticks*still.velocity.Y
}

// aimFrom there at somebody who walks on, when the bot itself moves like that. It returns where to look and how many ticks
// the arrow flies. Not ok when it does not get there.
func aimFrom(from, moves, at, walks geom.Vec) (look geom.Vec, ticks float64, ok bool) {
	needs := func(ticks float64) geom.Vec { // the speed out of the bow
		reach, drop := flightOf(ticks)
		return at.Add(walks.Mul(ticks)).Sub(from).Offset(0, drop, 0).Mul(1 / reach).Sub(moves)
	}
	for ticks = 1; needs(ticks).Size() > shotSpeed; ticks++ {
		if ticks > mostFlight {
			return look, 0, false
		}
	}
	low, high := ticks-1, ticks
	for range 8 {
		if ticks = (low + high) / 2; needs(ticks).Size() > shotSpeed {
			low = ticks
		} else {
			high = ticks
		}
	}
	return needs(high), high, true
}

// bowstring is where an arrow of the bot would begin now, and how the bot has moved in the last tick, which the arrow gets too.
// [Projectile.shootFromRotation]
func (c *combat) bowstring() (from, moves geom.Vec) {
	body := &c.j.Bot.Body
	moves = body.Position.Sub(c.wasAt)
	if body.OnGround {
		moves.Y = 0
	}
	if moves.Size() > 1 { // that was no step
		moves = geom.Vec{}
	}
	return body.Eyes().Offset(0, -belowTheEyes, 0), moves
}

// walksOn is where somebody is when the bot could shoot, and how they go on. A mob that is hit flies for some ticks only, and
// one that would be in a wall when the arrow comes turns round before.
func (c *combat) walksOn(f foe) (at, walks geom.Vec) {
	known, now := c.d.about(f.Entity), c.j.Bot.Ticks
	if now-known.stillSince <= oldPlace {
		if walks = known.goes; walks.Size() > f.kind.pace(f.Entity) {
			walks = walks.Normalized().Mul(f.kind.pace(f.Entity))
		}
		ahead := f.Position().Add(walks.Mul(serverLater + f.distance/shotSpeed))
		if !c.j.Bot.Grid.IsFree(geom.BodyBox(ahead, f.kind.height, f.kind.width/2)) {
			walks = geom.Vec{}
		}
	}
	return f.Position().Add(walks.Mul(float64(now - known.stillSince + serverLater))), walks
}

// targets of its bow in a fight: the one that the bot goes for, or else the nearest one that it could hit. As long as that one
// goes for the commander, an arrow at somebody else helps nobody.
func (c *combat) targets(target foe, foes []foe) []foe {
	if isNearCommander(c.j.Bot, target.Entity) && !c.isAngry(target) {
		return []foe{target}
	}
	return append([]foe{target}, foes[:min(len(foes), mostFoes)]...)
}

// findShot at the first of the targets that it could hit. Nil when there is none.
func (c *combat) findShot(targets, foes []foe) *shot {
	if _, ok := bowSlot(c.j.Bot); !ok {
		return nil
	}
	c.spares = sparedFrom(c.j.Bot, foes)
	for _, f := range targets {
		if s := c.shotAt(f); s != nil {
			return s
		}
	}
	return nil
}

// hasTimeToShoot is whether the bow is drawn before the first of them is there to hit the bot.
func (c *combat) hasTimeToShoot(foes []foe) bool {
	ticks := float64(fullDraw - c.drawnTicks())
	return !slices.ContainsFunc(foes, func(f foe) bool {
		return !f.kind.shoots && f.distance-swordReach < ticks*f.kind.pace(f.Entity)
	})
}

// shotAt somebody from where the bot is. Nil when something is in the way, or somebody whom the arrow must not hit. With
// the bow drawn it waits a moment for a free line, and does not begin again for each step of somebody else.
func (c *combat) shotAt(f foe) *shot {
	s := &shot{foe: f, hits: hitsFrom(f.distance)}
	drawn := c.drawnTicks()
	waits := drawn > 0 && drawn < fullDraw+waitsForLine
	if s.worth() <= 0 || !waits && !sees(&c.j.Bot.Grid.View, c.j.Bot.Body.Eyes(), f.Position(), f.kind) {
		return nil
	}
	from, moves := c.bowstring()
	at, walks := c.walksOn(f)
	look, ticks, ok := aimFrom(from, moves, at.Offset(0, f.kind.height*hitsAtHeight, 0), walks)
	if !ok || !waits && !c.isFreeLine(arrow{at: from, velocity: look.Add(moves)}, ticks) {
		return nil
	}
	s.aim = look
	return s
}

// isFreeLine is whether no block stops the arrow for so many ticks, and nobody whom it must not hit is near its way, also
// not behind the one that it is for: it can miss.
func (c *combat) isFreeLine(a arrow, ticks float64) bool {
	view, flown := &c.j.Bot.Grid.View, 0.0
	for ; a.age < mostFlight; a = a.next() {
		part := 1.0
		hit, isStopped := view.Ray(a.at, a.velocity, 1, true)
		if isStopped {
			part, _, _ = geom.CellBox(hit.Cell).Entry(a.at, a.velocity)
			if float64(a.age)+part < ticks-0.5 {
				return false
			}
		}
		wide := keepsClear + walksAside*float64(a.age) + arrowStrays*flown
		for _, box := range c.spares {
			if at, _, ok := box.Expand(wide, wide, wide).Entry(a.at, a.velocity); ok && at <= part {
				return false
			}
		}
		if isStopped {
			break
		}
		flown += a.velocity.Size()
	}
	return true
}

// sparedFrom an arrow are the bodies of those whom the bot does not want to hit: players, animals, who does nothing as long as nobody
// hits it, and things that break.
func sparedFrom(b *bot.Bot, foes []foe) (boxes []geom.Box) {
	for _, e := range b.Entities.All() {
		kind := mobKinds[e.Type]
		isFoe := kind != nil && !isCalm(b, e, kind) || slices.ContainsFunc(foes, func(f foe) bool { return f.ID == e.ID })
		if isFoe || isDying(e) || !isAlive[e.Type] && !slices.Contains(fragile, e.Name) {
			continue
		}
		size := kind
		if size == nil {
			size = animalKinds[e.Type]
		}
		if size == nil {
			size = &largestKind
		}
		if e.IsPlayer() {
			boxes = append(boxes, e.Box())
		} else {
			boxes = append(boxes, geom.BodyBox(e.Position(), size.height, size.width/2))
		}
	}
	return boxes
}

// wouldHit is whether an arrow that leaves now gets there: it goes to where the bot has looked in the last tick.
func (c *combat) wouldHit(f foe) bool {
	b := c.j.Bot
	from, moves := c.bowstring()
	at, walks := c.walksOn(f)
	at = at.Sub(walks) // one tick sooner than when it aims for the next one
	a := arrow{at: from, velocity: geom.Direction(b.Body.Yaw, b.Body.Pitch).Mul(shotSpeed).Add(moves)}
	began := a
	for ; a.age < mostFlight; a = a.next() {
		box := geom.BodyBox(at.Add(walks.Mul(float64(a.age))), f.kind.height, f.kind.width/2).Expand(arrowWidth, arrowWidth, arrowWidth)
		if part, _, ok := box.Entry(a.at, a.velocity); ok && part <= 1 {
			return c.isFreeLine(began, float64(a.age)+part)
		}
	}
	return false
}

// ---- the hands

// drawnTicks is for how long the bow is drawn, 0 when it is not. The server can refuse that, or end it.
func (c *combat) drawnTicks() int {
	b := c.j.Bot
	flags, _ := b.Status.Data["living_entity_flags"].(int)
	if slot, ok := bowSlot(b); !ok || b.Inventory.Held() != b.Inventory.Slots[slot] ||
		c.drawnAt > 0 && b.Ticks-c.drawnAt > mostRaiseAnswer && flags&usesItem == 0 {
		c.drawnAt = 0
	}
	if c.drawnAt == 0 {
		return 0
	}
	return b.Ticks - c.drawnAt
}

// drawBow, or go on with that, and let it go when the arrow would hit. The next draw begins in the same tick.
func (c *combat) drawBow() {
	b := c.j.Bot
	slot, ok := bowSlot(b)
	if !ok || c.shot == nil {
		return
	}
	if c.drawnTicks() >= fullDraw && c.wouldHit(c.shot.foe) {
		b.Game.LetGo()
		c.drawnAt = 0
		c.d.shots++
		c.d.lastShot = b.Ticks
		describeShot(b, c.shot.foe)
	}
	b.LookAlong(c.shot.aim)
	if c.drawnAt > 0 {
		return
	}
	if b.Inventory.ActiveSlot != slot-bot.FirstRowSlot {
		b.Inventory.Hold(slot)
		c.d.lastBlow = b.Ticks // the strength of the next one begins from nothing again
	}
	b.Game.UseItem(b.NextSequence(), b.Body.Yaw, b.Body.Pitch)
	c.drawnAt = b.Ticks
}

// lowerBow without a shot: another slot and back does that.
func (c *combat) lowerBow() {
	if v := c.j.Bot.Inventory; c.drawnTicks() > 0 {
		slot := v.ActiveSlot
		v.Hold(bot.FirstRowSlot + (slot+1)%(bot.OffhandSlot-bot.FirstRowSlot))
		v.Hold(bot.FirstRowSlot + slot)
	}
	c.drawnAt = 0
}

// describeShot for the debug log.
func describeShot(b *bot.Bot, f foe) {
	if !logbook.IsDebugging() {
		return
	}
	logbook.Debug("shot").Int("id", f.ID).Text("name", f.Name).Num("distance", f.distance).Point("at", f.Position()).
		Num("yaw", b.Body.Yaw).Num("pitch", b.Body.Pitch).Int("arrows", arrowsOf(b)).End()
}

// ---- to have it at hand

// bowToRow is where the bow is when it is not in the bottom row, and the slot there for it: an empty one, or one without a
// tool, which the bot would take back into the row for the next block. At least not that of the best weapon. In a fight it would
// wait for the answer of the server.
func bowToRow(b *bot.Bot) (slot, row int, ok bool) {
	v := b.Inventory
	slot, ok = v.Find(aBow)
	if !ok || bot.IsInRow(slot) || slot == bot.OffhandSlot {
		return 0, 0, false
	}
	stacks := v.Slots[bot.FirstRowSlot:bot.OffhandSlot]
	if row = slices.IndexFunc(stacks, protocol.Stack.IsEmpty); row < 0 {
		row = slices.IndexFunc(stacks, func(stack protocol.Stack) bool { return stack.MaxDamage() == 0 })
	}
	if row < 0 {
		arm := bestWeapon(itemsCarried(b)).name
		row = slices.IndexFunc(stacks, func(stack protocol.Stack) bool { return stack.Name() != arm })
	}
	return slot, row, row >= 0
}

// bowAtHand is a need that does not move the bot.
func bowAtHand(b *bot.Bot) func(*bot.Job) {
	if _, _, ok := bowToRow(b); !ok || !isMortal(b) {
		return nil
	}
	return takeBow
}

func takeBow(j *bot.Job) {
	v := j.Bot.Inventory
	if slot, row, ok := bowToRow(j.Bot); ok {
		v.Click(slot, row, bot.Swap)
		j.Until(func() bool { return v.Unanswered == 0 }, eatAnswerTicks, routine.Refused, "the server does not answer")
	}
}

// ---- after a fight

// spoilsOf a fight is a need: its own arrows that have hit nobody, and what it can make a bow of. Only what is near, when
// nobody is a danger.
func spoilsOf(b *bot.Bot) func(*bot.Job) {
	d := dangersOf(b)
	if !isMortal(b) || len(d.ownArrows) == 0 && d.spoilsUntil <= b.Ticks || housingOf(b).isClosedIn(b) ||
		len(threats(b, shootsFrom, nil)) > 0 {
		return nil
	}
	drop := nextSpoil(b)
	if drop == nil {
		return nil
	}
	return func(j *bot.Job) {
		for ; drop != nil; drop = nextSpoil(b) {
			failed := routine.Try(func() { pickUp(j, drop, func(cells []geom.Cell) []geom.Cell { return nearestOf(j, cells) }) })
			if failed != nil {
				giveUpDrop(b, drop, failed)
				if failed.Reason != routine.NoPath && failed.Reason != routine.Refused {
					panic(failed)
				}
			}
		}
	}
}

// nextSpoil is the nearest one, or nil.
func nextSpoil(b *bot.Bot) *bot.Entity {
	d := dangersOf(b)
	for _, e := range b.Entities.Near(b.Body.Position, nearSpoils) {
		stack, isItem := e.Item()
		shotAt, isOwn := d.ownArrows[e.ID]
		isWanted := isOwn && b.Ticks-shotAt > arrowHasLanded ||
			isItem && e.Name == "item" && d.spoilsUntil > b.Ticks && slices.Contains(spoils, stack.Name()) && !isLitter(b, e.Position())
		if is, _ := isGivenUp(b, e); isWanted && !is && hasRoomFor(b, protocol.ItemNamed(nameOfSpoil(e)), nil) {
			return e
		}
	}
	return nil
}

func nameOfSpoil(e *bot.Entity) string {
	if stack, ok := e.Item(); ok {
		return stack.Name()
	}
	return gamedata.Entities[e.Type]
}

// nearestOf the cells by a short way that leads back too, or none.
func nearestOf(j *bot.Job, cells []geom.Cell) []geom.Cell {
	here := standsOn(j.Bot)
	if !here.found || len(cells) == 0 {
		return nil
	}
	way := Search(j, path.Query{Start: here.cell, Goals: cells, MaxCells: spoilCells, Return: path.ByAnyWay, For: "what is left of a fight"}).Way
	return way[max(0, len(way)-1):]
}
