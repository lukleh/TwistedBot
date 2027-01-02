package skills

import (
	"context"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Fighting and running away. It goes before every order: the job that runs waits until the danger is over.
//
// The bot decides again in every tick whether it can win. The way to a mob or away from all of them comes from a search
// on another thread, and each step from footwork, which can leave the way when something is in it.

// Urgency of the alarms. What the player has to fear goes before every order, only the life of the bot is more.
const (
	urgencyOfCommander = -1
	urgencyOfMobs      = 0
	urgencyOfHazards   = 9
)

const (
	mostDefendTicks = 600
	lookAgainTicks  = 15   // after which the bot looks for a better way
	pathsAhead      = 2    // cells: from there on the next way begins, the bot runs on meanwhile
	comingCells     = 400  // in which a mob has to find its way to the bot
	beginsToStep    = 5    // blocks to the target, from which the bot looks for the right distance
	lastFuseTicks   = 18   // of a creeper that swells: until then the bot can hit it and still get away
	sprintPace      = 0.25 // blocks in a tick, with the first ones that are slower
	waitsTicks      = 10   // without a step, then the bot does not think that the mob comes
	worthLeaving    = 1    // health, that another step has to spare the bot to leave the way
	sidesBehind     = 2    // of the directions it tries every second one with the shield up, they differ little then
	mostRaiseAnswer = 10   // ticks until the server says that the shield is up
)

func defendMyself(b *bot.Bot) *bot.Order {
	if !isMortal(b) {
		return nil
	}
	foes := threats(b, 0, nil)
	describeWatch(b)
	if len(foes) == 0 {
		return nil
	}
	return &bot.Order{Skill: "defend", Title: "defend myself", Run: defend}
}

func defend(j *bot.Job) {
	getUp(j.Bot)
	c, followers := newCombat(j, "defend myself"), map[int]bool{}
	defer c.lowerHands()
	c.followers = followers
	blows, flees := c.d.blows, false
	c.judge = func(e *bot.Entity) (foe, bool, string) { return judge(j.Bot, e, 2, followers) }
	ending := "it has fought for long enough"
	for range mostDefendTicks {
		foes := c.whoCanCome(threats(j.Bot, 2, followers))
		c.judgeAll()
		if len(foes) == 0 {
			ending = "nobody counts as a danger any more"
			break
		}
		if c.shutOut(foes) {
			continue
		}
		if c.noted.chance = chanceOf(j.Bot, foes); c.noted.chance.wins {
			target := c.firstToHit(foes)
			if c.fight(target, foes) {
				continue
			}
			c.d.of(target.Entity).putOutOfReach(j.Bot, target.Entity)
			if !target.kind.explodes && !target.kind.shoots { // it waits until the others come
				c.noted.step = "wait until they come, there is no way to them"
				c.tick(c.footwork(foes, -1, 0, false))
				continue
			}
		}
		for _, f := range foes {
			if !f.kind.canFight || f.kind.followsFar || f.kind.shoots {
				followers[f.ID] = true
			}
		}
		flees = true
		c.flee(foes)
	}
	c.describeEnd(ending)
	d := dangersOf(j.Bot)
	if d.blows > blows && !flees {
		d.fought++
	}
	for _, e := range j.Bot.Entities.All() { // so that it does not run from the same archer for ever
		if kind := mobKinds[e.Type]; followers[e.ID] && kind != nil && kind.shoots {
			known := d.of(e)
			if known.flightsUntil <= j.Bot.Ticks {
				known.flights = 0
			}
			known.flights, known.flightsUntil = known.flights+1, j.Bot.Ticks+boldTicks
		}
	}
}

// combat is one fight or one flight, until the danger is over.
type combat struct {
	j *bot.Job
	d *dangers

	run       *runner // nil when there is no way
	isFlight  bool    // whether that leads away
	goal      int     // the mob to which it leads
	search    *routine.Computation[[]geom.Cell]
	from      int // index in the way where the search begins, -1 when it is where the bot was
	place     geom.Cell
	lookAgain int // tick
	hits      int
	shutAgain int    // tick at which it looks for a door again
	leftOpen  string // why it has left one open

	runsFrom   map[int]bool // all so far
	hasSeen    map[int]bool // the others that it has seen meanwhile
	isUnderWay bool         // whether the last step was one of the way, and not one aside
	hands      stance       // for this tick
	raisedAt   int          // tick, 0 when the shield is down
	heldBack   int          // ticks since the last blow in which it could have hit, and held its shield
	shot       *shot        // that it could do in this tick, or nil
	spares     []geom.Box   // whom the arrow must not hit
	drawnAt    int          // tick, 0 when the bow is down
	wasAt      geom.Vec     // in the tick before

	// for the debug log
	what      string
	judge     func(*bot.Entity) (f foe, isDanger bool, why string)
	followers map[int]bool
	judged    []judged
	noted     noted
}

func newCombat(j *bot.Job, what string) *combat {
	d := dangersOf(j.Bot)
	return &combat{j: j, d: d, hits: d.hits, what: what, runsFrom: map[int]bool{}, hasSeen: map[int]bool{}}
}

// whoCanCome leaves out who is behind a fence or has a long way. It looks at one of them in a tick. A spider climbs
// over everything.
func (c *combat) whoCanCome(foes []foe) []foe {
	b := c.j.Bot
	for i, f := range foes {
		known := c.d.of(f.Entity)
		if f.distance <= f.kind.fromAfar || climbsWalls(f.Entity) || known.checkedUntil > b.Ticks || known.hasHitUntil > b.Ticks {
			continue
		}
		known.checkedUntil = b.Ticks + comingCheckTicks
		start, ok := cellOfMob(&b.Grid.View, f.Entity, f.kind)
		here := standsOn(b)
		if !ok || !here.found {
			return foes
		}
		// So few cells do not need another thread.
		way := path.Find(context.Background(), &b.Grid.View,
			path.Query{Start: start, Goals: []geom.Cell{here.cell}, MaxCells: comingCells, Price: asAnAnimal, Forbids: because(noAnimalOpens),
				For: "whether " + f.Name + " can come to the bot"})
		if way.Outcome == path.Found {
			return foes
		}
		known.harmlessUntil = b.Ticks + harmlessTicks
		dangerLog.Msg("%s at %v cannot come to me", f.Name, start)
		return append(append([]foe{}, foes[:i]...), foes[i+1:]...)
	}
	return foes
}

// firstToHit: a mob goes for who has hit it. So each one that is near the commander gets a blow first, and after that
// the bot kills them one after another. A creeper stays with the commander, so the nearest one to them is thrown back.
// Otherwise a creeper in reach goes before who is nearer: a zombie takes 3 health, and while the bot hits that one it swells.
func (c *combat) firstToHit(foes []foe) foe {
	b := c.j.Bot
	first, least := foes[0], math.Inf(1)
	if i := slices.IndexFunc(foes, func(f foe) bool {
		return f.kind.explodes && distanceBetween(b.Body.Eyes(), f.Entity, f.kind) <= swordReach
	}); i > 0 {
		first = foes[i]
	}
	for i, f := range foes {
		if !isNearCommander(b, f.Entity) || c.isAngry(f) {
			continue
		}
		order := float64(100 + i)
		if f.kind.explodes {
			order = f.Position().Distance(b.Commander.Entity().Position())
		} else if distanceBetween(b.Body.Eyes(), f.Entity, f.kind) <= swordReach {
			order = 50 + float64(i)
		}
		if order < least {
			first, least = f, order
		}
	}
	return first
}

// isAngry is whether it goes for the bot and leaves the commander alone. A blow makes every monster do that, but a creeper
// that has seen the commander first stays with them. [HurtByTargetGoal comes before the choice of the nearest player, and
// for a creeper after it]
func (c *combat) isAngry(f foe) bool {
	known := c.d.about(f.Entity)
	return known.isAngryUntil > c.j.Bot.Ticks && !known.staysWithCommander
}

// watch what a mob does, in every tick of the combat.
func (c *combat) watch(f foe) *acquaintance {
	known, tick, at := c.d.of(f.Entity), c.j.Bot.Ticks, f.Position()
	if at != known.at {
		known.goes = geom.Vec{}
		if ticks := tick - known.stillSince; ticks <= oldPlace {
			known.goes = geom.Vec{X: at.X - known.at.X, Z: at.Z - known.at.Z}.Mul(1 / float64(max(1, ticks)))
		}
		known.at, known.stillSince = at, tick
	}
	if known.staysFor(c.j.Bot, at) == 0 {
		known.stays, known.staysSince = at, tick
	}
	if f.kind.explodes && isSwelling(f.Entity) {
		if known.swelling == 0 {
			known.staysWithCommander = f.distance > swellFrom+0.5 // it is not the bot that it swells at
		}
		known.swelling = min(known.swelling+1, fuseTicks-1)
	} else {
		known.swelling = max(0, known.swelling-1)
	}
	if flags, _ := f.Data["living_entity_flags"].(int); flags&usesItem == 0 {
		known.drawsSince = tick
	} else if known.drawsSince == 0 && canBlock(c.j.Bot) { // it has begun before the bot has seen it: there is time for the shield
		known.drawsSince = tick - drawTicks/2
	}
	if item, _ := crossbowOf(f.Entity); len(item.Loaded()) == 0 {
		known.loadedSince, known.spares = tick, 0
	} else if known.loadedSince == 0 { // it has waited with that until it sees the bot
		known.loadedSince = max(1, tick-holdsLoaded-shootsWithin)
	}
	return known
}

// ---- fight

// fight is one tick of it, or one blow. The bot looks for a way only to those who shoot, to creepers, and to those near the
// commander, because they may go there. The others come, and it steps towards them. False when it should go nearer and there is
// no way; nothing is done then.
func (c *combat) fight(target foe, foes []foe) bool {
	b := c.j.Bot
	target, isTooLate := c.fuses(target, foes)
	c.noted.target = target.ID
	if isTooLate { // first away from there
		c.dropWay("a creeper is about to explode")
		c.noted.step = "away from a creeper that is about to explode"
		c.tick(c.footwork(foes, -1, 0, true))
		return true
	}
	isNear := isNearCommander(b, target.Entity)
	mayGo := target.kind.shoots || target.kind.explodes && !isNear || isNear && !c.isAngry(target)
	distance := distanceBetween(b.Body.Eyes(), target.Entity, target.kind)
	if c.shot = c.findShot(c.targets(target, foes), foes); c.shot == nil {
		c.lowerBow()
		takeWeapon(c.j, nil)
	}
	readyIn := c.readyIn()
	if isNear && !c.isAngry(target) && !target.kind.explodes { // a weak blow makes it go for the bot too
		readyIn = 0
		if c.shot != nil {
			c.shot.isLess = true
		}
	}
	if distance <= swordReach && readyIn == 0 && sees(&b.Grid.View, b.Body.Eyes(), target.Position(), target.kind) {
		c.dropWay("it is near enough to hit")
		keys := c.footwork(foes, target.ID, 0, false)
		if c.hands.waits {
			c.heldBack++
			c.noted.step = "first block what comes, and hit then"
			b.LookTowards(chestOf(b, target.Entity, target.kind))
			c.tick(keys)
			return true
		}
		if c.hands.draws {
			c.noted.step = "shoot, it is not worth a blow"
			c.tick(keys)
			return true
		}
		c.hands, c.heldBack = stance{}, 0                  // down, for the blow
		if target.kind.explodes && c.isOpenWayTo(target) { // out of a sprint a blow throws it back twice as far
			way := target.Position().Sub(b.Body.Position)
			keys = physics.Keys{Direction: geom.Vec2{X: way.X, Z: way.Z}.Normalized(), Sprint: true}
		}
		c.noted.step = "hit"
		b.LookAt(chestOf(b, target.Entity, target.kind))
		c.tick(keys)
		blow(b, target.Entity, target.kind)
		return true
	}
	if mayGo && distance > swordReach && !c.goTo(target) && c.shot == nil {
		return false
	}
	if mayGo && c.run != nil {
		if door, ok := c.doorAhead(); ok && isBarred(b, door) {
			c.dropWay("a danger is right behind the door")
			return false
		}
		if c.opensAhead() {
			return true
		}
	}
	keys := c.footwork(foes, target.ID, readyIn, false)
	switch {
	case c.hands.draws:
		c.noted.step = "shoot at it"
	case distance > swordReach && mayGo:
		c.noted.step = "go to it"
	case distance > swordReach:
		c.noted.step = "go to meet it"
	case readyIn > 0:
		c.noted.step = "keep the right distance until the blow has its strength"
	default:
		c.noted.step = "it is in reach, but the bot does not see it"
	}
	b.LookTowards(chestOf(b, target.Entity, target.kind))
	c.tick(keys)
	return true
}

// fuses looks at the creepers that swell. One that swells at the commander is the next to hit: blows throw it back
// until it is too far away from them. The bot hits first only when it still gets away after it: one that swells in its reach
// gets a blow too, which throws it out of there. But beside the commander the bot goes away from one that is after itself, so
// that it does not explode there.
func (c *combat) fuses(target foe, foes []foe) (next foe, isTooLate bool) {
	b, most := c.j.Bot, -1
	isAtCommander := func(f foe) bool { return isNearCommander(b, f.Entity) && !c.isAngry(f) }
	for _, f := range foes {
		if !f.kind.explodes || !isSwelling(f.Entity) {
			continue
		}
		if isAtCommander(f) && !(isAtCommander(target) && isSwelling(target.Entity)) {
			target = f
		}
		if f.distance < swellEnds+0.5 {
			most = max(most, c.d.of(f.Entity).swelling)
		}
	}
	if most < 0 {
		return target, false
	}
	way := max(0, distanceBetween(b.Body.Eyes(), target.Entity, target.kind)-swordReach)
	drawsOff := isNearCommander(b, target.Entity) && !isAtCommander(target) // it comes after the bot, away from them
	return target, drawsOff || most+int(way/sprintPace) >= lastFuseTicks
}

// isOpenWayTo is whether the bot can run straight at it.
func (c *combat) isOpenWayTo(f foe) bool {
	b := c.j.Bot
	cell, ok := cellOfMob(&b.Grid.View, f.Entity, f.kind)
	here := standsOn(b)
	return ok && here.found && here.cell.Y == cell.Y &&
		path.NewSpace(&b.Grid.View).IsOpenWay(b.Body.Position, cell, path.Touched)
}

// dropWay and the search for one. Why is for the debug log.
func (c *combat) dropWay(why string) {
	if c.run != nil || c.search != nil {
		c.noted.dropped = why
	}
	c.run = nil
	if c.search != nil {
		c.search.Cancel()
		c.search = nil
	}
}

// goTo keeps up the way to the mob. False when there is none.
func (c *combat) goTo(target foe) bool {
	b := c.j.Bot
	if c.isFlight || c.goal != target.ID {
		c.dropWay("it goes to another one now")
		c.isFlight, c.goal, c.lookAgain = false, target.ID, 0
	}
	if c.search != nil {
		if !c.search.Ready() {
			return true
		}
		way := c.search.Result()
		c.search = nil
		if len(way) == 0 {
			c.run, c.noted.dropped = nil, "there is no way to it"
			return false
		}
		if here := standsOn(b); here.found && here.cell == c.place {
			c.run = newRunner(&b.Grid.View, &b.Body, way, true)
		} else {
			c.lookAgain = 0
		}
	}
	if c.run != nil && c.lookAgain > b.Ticks {
		return true
	}
	here := standsOn(b)
	goal, ok := cellOfMob(&b.Grid.View, target.Entity, target.kind)
	if !here.found || !ok { // one of them is in the air, for example after a blow
		return true
	}
	c.place, c.lookAgain = here.cell, b.Ticks+lookAgainTicks
	goals := []geom.Cell{goal}
	if !isNearCommander(b, target.Entity) { // or beside it: one that presses itself against a fence is hit over that
		for _, side := range [...]geom.Cell{{X: 1}, {X: -1}, {Z: 1}, {Z: -1}} {
			goals = append(goals, goal.Offset(side.X, 0, side.Z))
		}
	}
	view, query := b.Grid.Freeze(), path.Query{Start: here.cell, Goals: goals, For: "to hit " + target.Name}
	c.search = routine.Compute(c.j.Routine, func(ctx context.Context) []geom.Cell { return path.Find(ctx, view, query).Way })
	return true
}

// ---- flight

// flee is one tick of it. The bot does not stop to look for the way: who is right behind it would have it then.
func (c *combat) flee(foes []foe) {
	b := c.j.Bot
	if isNew := c.isNew(foes); isNew || !c.isFlight || c.hits != c.d.hits { // a blow has thrown it off the way, or that leads to the new one
		c.dropWay("it was hit, somebody else comes, or it begins to run")
		c.isFlight, c.hits, c.lookAgain = true, c.d.hits, 0
	}
	c.planFlight(foes)
	if c.run != nil {
		c.openDoor()
	}
	if !c.getsAway() && c.hasTimeToShoot(foes) {
		c.shot = c.findShot(foes[:min(len(foes), mostFoes)], foes)
	}
	near, isNear := inReach(b, foes)
	target, readyIn := -1, c.readyIn()
	if isNear && (c.shot != nil || readyIn == 0 && canBlock(b)) { // then the blow is weighed against the shot and the shield
		target = near.ID
	}
	keys := c.footwork(foes, target, readyIn, true)
	if c.hands.waits {
		c.heldBack++
	} else if isNear && !c.hands.draws && c.hitsBack(near, keys) {
		return
	}
	if c.getsAway() {
		c.d.lastAway = b.Ticks
	}
	if c.run != nil && !c.run.isAtEnd() {
		lookAhead(b, ahead(c.run.way, c.run.next))
	}
	switch {
	case c.hands.draws:
		c.noted.step = "shoot, it does not get away"
	case c.run == nil && c.search != nil:
		c.noted.step = "run, and look for a way meanwhile"
	case c.run == nil:
		c.noted.step = "run without a way, there is none"
	case c.run.isAtEnd():
		c.noted.step = "stay at the end of the way, it is the safest place"
	default:
		c.noted.step = "run along the way"
	}
	c.tick(keys)
}

// getsAway is whether it has a way, or looks for one. With its bow drawn it does not wait for that, and its own cell is no way.
func (c *combat) getsAway() bool {
	if c.run == nil {
		return c.search != nil && c.drawnTicks() == 0
	}
	return !c.run.isAtEnd() && len(c.run.way) > 1
}

// isNew is whether the bot has not run from one of them before.
func (c *combat) isNew(foes []foe) (is bool) {
	for _, f := range foes {
		if !c.runsFrom[f.ID] {
			c.runsFrom[f.ID], is = true, true
		}
	}
	return is
}

// withOthers are the foes and the monsters that are still too far away to be one. A way past a skeleton once led right up
// to a creeper that the bot had seen all the time. It remembers them when they are out of sight, or it would turn back.
func (c *combat) withOthers(foes []foe) []foe {
	b, all := c.j.Bot, slices.Clone(foes)
	for _, e := range b.Entities.All() {
		kind, distance := mobKinds[e.Type], e.Position().Distance(b.Body.Position)
		if kind == nil || isCalm(b, e, kind) || isDying(e) || distance > watchedRadius ||
			slices.ContainsFunc(foes, func(f foe) bool { return f.ID == e.ID }) {
			continue
		}
		known := c.d.about(e)
		c.hasSeen[e.ID] = c.hasSeen[e.ID] || sees(&b.Grid.View, b.Body.Eyes(), e.Position(), kind)
		if c.hasSeen[e.ID] && known.harmlessUntil <= b.Ticks && !known.isShutOut(b) {
			all = append(all, foe{Entity: e, kind: kind, distance: distance})
		}
	}
	return all
}

// inReach is the nearest one that the bot can hit from where it is, or a creeper.
func inReach(b *bot.Bot, foes []foe) (near foe, ok bool) {
	for _, f := range foes {
		if (!ok || f.kind.explodes && !near.kind.explodes) && isInReach(b, f.Entity, f.kind) {
			near, ok = f, true
		}
	}
	return near, ok
}

// readyIn so many ticks the next blow has its full strength. With something else in the hand, such as the bow, the bot has to
// take its weapon first, and then that begins from nothing.
func (c *combat) readyIn() int {
	b, arm := c.j.Bot, bestWeapon(itemsCarried(c.j.Bot))
	full, held := max(arm.ticks, mobCooldown), b.Inventory.Held()
	if arm.name != "" && (held.IsEmpty() || held.Name() != arm.name) {
		return full
	}
	return max(0, c.d.lastBlow+full-b.Ticks)
}

// hitsBack who is beside the bot. Its feet do what they would do anyway: a blow costs nothing, and throws back who is after
// it. When it does not get away it looks at them also until the next blow has its strength.
func (c *combat) hitsBack(f foe, keys physics.Keys) bool {
	b := c.j.Bot
	arm := takeWeapon(c.j, nil)
	isReady := b.Ticks-c.d.lastBlow >= max(arm.ticks, mobCooldown)
	if !isReady && c.isUnderWay {
		return false
	}
	b.LookAt(chestOf(b, f.Entity, f.kind))
	c.noted.step, c.noted.target = "hit back who is beside it", f.ID
	if isReady {
		c.hands, c.heldBack = stance{}, 0
	}
	c.tick(keys) // the server has to know where the bot looks
	if isReady {
		blow(b, f.Entity, f.kind)
	}
	return true
}

// planFlight looks for the best place again and again, because the mobs move. The next way begins some cells further on
// the way that the bot runs already.
func (c *combat) planFlight(foes []foe) {
	b := c.j.Bot
	here := standsOn(b)
	if c.search != nil {
		if !c.search.Ready() {
			return
		}
		way := c.search.Result()
		c.search = nil
		switch {
		case len(way) == 0:
		case c.from < 0:
			if here.found && here.cell == c.place {
				c.run = newRunner(&b.Grid.View, &b.Body, way, true)
			} else if i := indexOf(way, here); i >= 0 {
				c.run = &runner{way: way, next: i, sprints: true}
			} else {
				c.lookAgain = 0
			}
		case c.run != nil && c.run.next <= c.from:
			c.run.way = append(append([]geom.Cell{}, c.run.way[:c.from]...), way...)
		}
	}
	if c.lookAgain > b.Ticks {
		return
	}
	var body *geom.Vec
	if c.run != nil && !c.run.isAtEnd() {
		c.from = min(c.run.next+pathsAhead, len(c.run.way)-1)
		c.place = c.run.way[c.from]
	} else if here.found {
		at := b.Body.Position
		c.from, c.place, body = -1, here.cell, &at
	} else {
		return
	}
	c.lookAgain = b.Ticks + lookAgainTicks
	view, start, lurkers := b.Grid.Freeze(), c.place, lurkersOf(c.withOthers(foes))
	c.search = routine.Compute(c.j.Routine,
		func(ctx context.Context) []geom.Cell { return refuge(ctx, view, start, body, lurkers) })
}

func indexOf(way []geom.Cell, here spot) int {
	for i, cell := range way {
		if here.found && cell == here.cell {
			return i
		}
	}
	return -1
}

// tryDoor drops the way when the door does not do it.
func (c *combat) tryDoor(cell geom.Cell, opens bool) {
	c.lowerShield() // who uses one hand cannot use the other one
	if failed := routine.Try(func() { setOpen(c.j, cell, opens) }); failed != nil {
		dangerLog.Msg("%s", failed.Detail)
		c.dropWay(failed.Detail)
	}
}

// doorAhead is the closed one that is the next on the way.
func (c *combat) doorAhead() (door geom.Cell, ok bool) {
	r := c.run
	if r.isAtEnd() || !c.j.Bot.Grid.At(r.way[r.next]).IsClosedDoor {
		return door, false
	}
	return r.way[r.next], true
}

// opensAhead that door. False when there is none.
func (c *combat) opensAhead() bool {
	door, ok := c.doorAhead()
	if ok {
		c.tryDoor(door, true)
	}
	return ok
}

// openDoor before the bot, and close it behind it: a zombie opens none.
func (c *combat) openDoor() {
	b, r := c.j.Bot, c.run
	if c.opensAhead() || r.next < 2 {
		return
	}
	behind := r.way[r.next-2]
	if state := b.Grid.At(behind); state.Property("open") == "true" && state.Property("hinge") != "" &&
		!b.Body.Box().Collides(geom.CellBox(behind)) {
		c.tryDoor(behind, false)
	}
}

// ---- both

// footwork chooses the keys for this tick: those of the way, if there is one, or a step that spares the bot something. And
// with them what the hands do: the shield is one more thing that can spare it something.
func (c *combat) footwork(foes []foe, target, readyIn int, flees bool) physics.Keys {
	b := c.j.Bot
	o := outlook{view: &b.Grid.View, food: b.Status.Food, isHot: isHot(b), arrows: c.d.arrows, target: -1, readyIn: readyIn,
		flees: flees, hasShield: canBlock(b), raised: c.shieldTicks(), heldBack: c.heldBack, drawn: c.drawnTicks()}
	if c.shot != nil {
		if o.shot, o.blowDoes = c.shot.worth(), min(1, bestWeapon(itemsCarried(b)).damage/shotDamage); c.shot.isLess {
			o.blowDoes = 1
		}
	}
	if commander := b.Commander.Entity(); commander != nil && !flees {
		at := commander.Position()
		o.commander = &at
	}
	sprints := flees
	for _, f := range foes[:min(len(foes), mostFoes)] {
		if f.ID == target {
			o.target, o.shields = len(o.foes), f.kind.explodes && isNearCommander(b, f.Entity) && !c.isAngry(f)
		}
		known := c.watch(f)
		_, hasCrossbow := crossbowOf(f.Entity)
		seesBot := f.kind.shoots && sees(o.view, b.Body.Eyes(), f.Position(), f.kind)
		g := ghost{kind: f.kind, at: f.Position(), pace: f.kind.pace(f.Entity), swelling: known.swelling,
			isSwell: f.kind.explodes && isSwelling(f.Entity)}
		if seesBot && f.distance < keepsOff {
			if g.pace = -goesBack; hasCrossbow { // it stands
				g.pace = 0
			}
		} else if known.staysFor(b, g.at) > waitsTicks { // not every one comes
			g.pace = 0
		}
		sprints = sprints || g.isSwell || f.kind.shoots && f.distance > beginsToStep
		if g.shootsIn, g.within = known.shootsNext(f.Entity, b.Ticks); seesBot && g.shootsIn >= 0 {
			if g.isSeen = o.hasShield; g.shootsIn == 0 {
				known.spares++
			}
		}
		o.foes = append(o.foes, g)
	}
	c.isUnderWay, c.hands = false, stance{}
	free, aside := o.bestStep(b.Body, sprints, stance{}, 1)
	along, isOpen, why := outcome{}, true, ""
	if c.run != nil {
		if along, isOpen, why = c.costOfWay(&o, stance{}); !isOpen {
			c.dropWay(why)
			c.lookAgain, c.noted.aside = 0, "it does not get on along the way"
		}
	}
	down := aside
	if c.run != nil {
		down = along
	}
	var ofFree, ofWay stance
	for _, hands := range o.stances(down) {
		if step, cost := o.bestStep(b.Body, false, hands, sidesBehind); cost.sum() < aside.sum() {
			free, aside, ofFree = step, cost, hands
		}
		if c.run == nil {
			continue
		}
		if cost, isOpen, _ := c.costOfWay(&o, hands); isOpen && cost.sum() < along.sum() {
			along, ofWay = cost, hands
		}
	}
	shoots, shooting, ofBow := press(nil), outcome{unease: math.Inf(1)}, stance{}
	for _, hands := range o.shots(down) {
		if step, cost := o.bestStep(b.Body, false, hands, sidesBehind); cost.sum() < shooting.sum() {
			shoots, shooting, ofBow = step, cost, hands
		}
	}
	c.noted.harm, c.noted.unease, c.noted.shooting = aside.harm, aside.unease, shooting.sum()
	c.hands = ofFree
	if c.run == nil {
		if shooting.sum() < aside.standing() {
			c.hands = ofBow
			return shoots(&b.Body)
		}
		return free(&b.Body)
	}
	c.noted.wayHarm, c.noted.wayUnease, c.noted.hasWay = along.harm, along.unease, true
	switch {
	case shooting.sum() < along.standing() && shooting.sum() < aside.standing():
		c.noted.aside, c.hands = "a shot is worth more than the way", ofBow
		return shoots(&b.Body)
	case along.harm > aside.harm+worthLeaving:
		c.noted.aside = "the way would cost more health"
		return free(&b.Body)
	case c.run.isAtEnd() && along.sum() > aside.sum():
		c.noted.aside = "it is at the end of the way, and another place is better"
		return free(&b.Body)
	}
	c.isUnderWay, c.hands = !c.run.isAtEnd(), ofWay
	keys, _ := c.run.keys(o.view, &b.Body)
	return keys
}

// costOfWay is what it would cost to go on along it. Not open when it does not get on there, and why.
func (c *combat) costOfWay(o *outlook, hands stance) (cost outcome, isOpen bool, why string) {
	copied := *c.run
	isOpen = true
	cost = o.cost(c.j.Bot.Body, func(body *physics.Body) physics.Keys {
		keys, ok := copied.keys(o.view, body)
		if !ok && isOpen && logbook.IsDebugging() {
			why = copied.whyNot(o.view, body)
		}
		isOpen = isOpen && ok
		return keys
	}, hands)
	return cost, isOpen, why
}

func (c *combat) tick(keys physics.Keys) {
	switch {
	case c.hands.draws:
		keys = slowedDown(keys)
		c.lowerShield()
		c.drawBow()
	case c.hands.raises && c.hands.from == 0:
		keys = slowedDown(keys)
		c.takeSword()
		c.raiseShield()
	default:
		c.takeSword()
		c.lowerShield()
	}
	c.describe(keys)
	c.shot, c.wasAt = nil, c.j.Bot.Body.Position
	c.j.Bot.Press(keys)
	c.j.Tick()
}

func (c *combat) lowerHands() {
	c.lowerShield()
	c.lowerBow()
}

// takeSword, or what else it fights with, when it could have shot or still holds its bow.
func (c *combat) takeSword() {
	held := c.j.Bot.Inventory.Held()
	if c.shot == nil && (held.IsEmpty() || held.Name() != aBow) {
		return
	}
	c.lowerBow()
	takeWeapon(c.j, nil)
}

// ---- the shield

// canBlock is whether the bot has a shield in its other hand that it can use. A blow with an axe stops it for 5 seconds.
func canBlock(b *bot.Bot) bool {
	item := b.Inventory.Slots[bot.OffhandSlot]
	return !item.IsEmpty() && item.Name() == aShield && b.CooldownTicks(item.Item) == 0
}

// shieldTicks is how long it is up, 0 when it is down. The server takes it down for an axe or when it breaks, and can
// refuse to raise it.
func (c *combat) shieldTicks() int {
	b := c.j.Bot
	flags, _ := b.Status.Data["living_entity_flags"].(int)
	if !canBlock(b) || c.raisedAt > 0 && b.Ticks-c.raisedAt > mostRaiseAnswer && flags&usesItem == 0 {
		c.raisedAt = 0
	}
	if c.raisedAt == 0 {
		return 0
	}
	return b.Ticks - c.raisedAt
}

// raiseShield, and hold it to where the blow comes from.
func (c *combat) raiseShield() {
	b := c.j.Bot
	b.LookAlong(geom.Vec{X: c.hands.facing.X, Z: c.hands.facing.Z})
	if c.raisedAt == 0 {
		b.Game.UseItemWith(protocol.OffHand, b.NextSequence(), b.Body.Yaw, b.Body.Pitch)
		c.raisedAt = b.Ticks
	}
}

func (c *combat) lowerShield() {
	if c.raisedAt > 0 {
		c.j.Bot.Game.LetGo()
		c.raisedAt = 0
	}
}

// ---- blows

func chestOf(b *bot.Bot, e *bot.Entity, kind *mobKind) geom.Vec {
	at := e.Position()
	return at.Offset(0, max(0.1, min(kind.height*0.7, b.Body.Eyes().Y-at.Y)), 0)
}

// takeWeapon into the hand, the best one of those that the bot may use, or nothing. MayHold is nil for any.
func takeWeapon(j *bot.Job, mayHold func(protocol.Stack) bool) weapon {
	b, d := j.Bot, dangersOf(j.Bot)
	items := itemsCarried(b)
	if mayHold != nil {
		allowed := items[:0]
		for _, item := range items {
			if mayHold(item) {
				allowed = append(allowed, item)
			}
		}
		items = allowed
	}
	arm := bestWeapon(items)
	held := b.Inventory.Held()
	switch {
	case arm.name != "" && (held.IsEmpty() || held.Name() != arm.name):
		hold(j, arm.name)
		d.lastBlow = b.Ticks // the strength begins from nothing again [ServerPlayer.detectEquipmentUpdates]
	case arm.name == "" && mayHold != nil && !mayHold(held):
		freeHand(j, mayHold)
		d.lastBlow = b.Ticks
	}
	return arm
}

// blow at who is near enough. The bot has to look there since the last tick.
func blow(b *bot.Bot, e *bot.Entity, kind *mobKind) bool {
	if b.Entities.Get(e.ID) != e || distanceBetween(b.Body.Eyes(), e, kind) > swordReach {
		return false
	}
	b.Game.Attack(e.ID)
	b.Game.Punch() // after it: a blow starts from nothing again
	if b.Body.IsSprinting {
		b.SprintEnds()
	}
	d := dangersOf(b)
	describeBlow(b, e, kind, b.Ticks-d.lastBlow)
	d.lastBlow = b.Ticks
	d.blows++
	d.of(e).isAngryUntil = b.Ticks + angryTicks
	return true
}

// strike with the best weapon as soon as the blow has its full strength. It returns whether the animal or mob is near
// enough; a tick has passed then. MayHold leaves out some of the weapons, and mayHit is asked right before the blow. Both
// can be nil.
func strike(j *bot.Job, e *bot.Entity, kind *mobKind, mayHold func(protocol.Stack) bool, mayHit func() bool) bool {
	b := j.Bot
	arm := takeWeapon(j, mayHold)
	b.LookAt(chestOf(b, e, kind))
	if distanceBetween(b.Body.Eyes(), e, kind) > swordReach {
		return false
	}
	isReady := b.Ticks-dangersOf(b).lastBlow >= max(arm.ticks, mobCooldown)
	j.Tick() // the server has to know where the bot looks
	if isReady && (mayHit == nil || mayHit()) {
		blow(b, e, kind)
	}
	return true
}

// runAlong a way until the function says that it is enough, which it is asked in every tick, or to the end. False when
// that is not possible any more.
func runAlong(j *bot.Job, way []geom.Cell, sprints bool, isEnough func() bool) bool {
	b := j.Bot
	r := newRunner(&b.Grid.View, &b.Body, way, sprints)
	for !isEnough() {
		keys, ok := r.keys(&b.Grid.View, &b.Body)
		if !ok {
			return false
		}
		if r.isAtEnd() {
			break
		}
		if cell := r.way[r.next]; b.Grid.At(cell).IsClosedDoor {
			setOpen(j, cell, true)
			continue
		}
		b.Press(keys)
		lookAhead(b, ahead(r.way, r.next))
		j.Tick()
	}
	return true
}

func isInReach(b *bot.Bot, e *bot.Entity, kind *mobKind) bool {
	return distanceBetween(b.Body.Eyes(), e, kind) < swordReach-0.2 &&
		sees(&b.Grid.View, b.Body.Eyes(), e.Position(), kind)
}

func isHot(b *bot.Bot) bool {
	_, resists := b.Status.Effects["fire_resistance"]
	return !resists
}

// getUp from the bed, when the bot is in one.
func getUp(b *bot.Bot) {
	if _, sleeps := b.Status.Data["sleeping_pos"].(geom.Cell); sleeps {
		b.Game.LeaveBed(b.ID)
	}
}
