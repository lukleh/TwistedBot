package skills

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

// Who is a danger. The numbers are those of the official server: how far a mob gets to hit, how much it does on normal
// difficulty, how fast it is, and when a creeper explodes. A player is faster than nearly all of them.

var dangerLog = logbook.Log("DANGER")

const (
	usesItem = 1 // bit of the flags: it draws a bow

	harmlessTicks    = 100 // so long a mob is left out that has no way to the bot
	comingCheckTicks = 20  // between two looks whether it has one
	afraidTicks      = 100 // of who has hit the bot
	remembersTicks   = 60  // so long the bot knows that a danger is still there, when something hides it
	goneFromThere    = 2   // blocks: then there may be a way to it
	stuckTicks       = 40  // who stands for so long does not come. In the logs of a night 313 zombies stood for 10 ticks, and 2 came after 40
	staysWithin      = 0.5 // blocks: one that is stuck moves a little
	angryTicks       = 200 // so long a mob goes for the bot that has hit it
	hitFrom          = 16  // blocks: who has hit the bot is a danger at least from there
	shotFrom         = 24  // the same for who shoots
	bearNotice       = 12  // two more than its own, to be away before it comes
	nearCub          = 9   // blocks to each side, with half of both bodies
	boldTicks        = 1200
	mostFlights      = 3 // from one archer; after that the bot goes on under its arrows, as long as it is well
	boldHealth       = 14
	boldDistance     = 6
	keepsOff         = 7.5  // blocks: an archer that sees somebody so near goes back from them [RangedBowAttackGoal]
	goesBack         = 0.06 // blocks in a tick, as in the logs of a night
)

// mobKind says how dangerous a mob is. From notice on it is a danger, and safe is how far the bot goes away from it.
// Most forget who is more than 16 blocks away.
type mobKind struct {
	damage        float64
	health        float64
	height, width float64
	notice, safe  float64
	speed         float64 // the attribute, with what it adds when it is after somebody
	fromAfar      float64 // what cannot come nearer than this to the bot is harmless
	canFight      bool
	isNeutral     bool // until somebody hits it
	huntsInDark   bool // and is neutral only where it is light
	shoots        bool
	explodes      bool // the bot steps back after each blow
	passesShield  bool // what it throws is magic
	followsFar    bool // the bot has to go on when it is further away than it would notice it
}

// aCrossbow is loaded first, and shot later.
const aCrossbow = "crossbow"

// crossbowOf is what it holds, when that is a crossbow. A player sees too whether it is loaded.
func crossbowOf(e *bot.Entity) (item protocol.Stack, ok bool) {
	for _, hand := range [...]string{"mainhand", "offhand"} {
		if item = e.Equipment[hand]; !item.IsEmpty() && item.Name() == aCrossbow {
			return item, true
		}
	}
	return item, false
}

// shootsNext is in how many ticks it can shoot, and that it does so within so many more. -1 when it has not begun to draw or load.
func (a *acquaintance) shootsNext(e *bot.Entity, now int) (in, within int) {
	_, hasCrossbow := crossbowOf(e)
	switch {
	case a.loadedSince > 0 && a.loadedSince < now:
		switch left := a.loadedSince + holdsLoaded - now; {
		case left > 0:
			return left, shootsWithin
		case left > -shootsWithin:
			return 0, shootsWithin + left
		}
		return 0, max(shootsOnSight, a.spares) // the longer it has not shot at the bot, the less it is about to
	case a.drawsSince >= now:
		return -1, 0
	case hasCrossbow:
		return max(0, a.drawsSince+loadTicks-now) + holdsLoaded, shootsWithin
	}
	return max(0, a.drawsSince+drawTicks-now), 1
}

// pace is how many blocks it comes nearer in a tick. The speed of a mob counts twice, as its strength and as the key
// that it presses, and the ground takes 0.454 of it. [Mob.setSpeed, LivingEntity.travelInAir]
func (k *mobKind) pace(e *bot.Entity) float64 {
	speed := k.speed
	if e.Data["baby"] == true {
		speed *= 1.5
	}
	return speed * speed * 0.98 / 0.454
}

var (
	zombieKind = mobKind{damage: 3, health: 20, height: 1.95, width: 0.6, notice: 6, safe: 40, speed: 0.23, fromAfar: 2,
		canFight: true, followsFar: true} // it follows from 35
	// An archer shoots from 15, and the bot has to get further away than that to be safe from one that cannot come.
	archerKind = mobKind{damage: 4, health: 20, height: 1.99, width: 0.6, notice: 15, safe: 20, speed: 0.25, fromAfar: 17,
		canFight: true, shoots: true}
	pillagerKind = mobKind{damage: 4, health: 24, height: 1.95, width: 0.6, notice: 15, safe: 20, speed: 0.35, fromAfar: 17,
		canFight: true, shoots: true}
	// strangerKind is for others that have hit the bot, such as a polar bear, or a blaze that shoots. And the other one for those
	// who hold a crossbow, such as a piglin.
	strangerKind = mobKind{damage: 7, health: 30, height: 1.4, width: 1.4, notice: 22, safe: 22, speed: 0.31, fromAfar: 2,
		isNeutral: true}
	strangerWithCrossbow = mobKind{damage: 4, health: 24, height: 1.95, width: 0.6, notice: 22, safe: 22, speed: 0.35, fromAfar: 17,
		isNeutral: true, shoots: true}

	mobKinds = kindsByType(map[string]mobKind{
		"zombie": zombieKind, "husk": zombieKind, "zombie_villager": zombieKind, "drowned": zombieKind,
		"skeleton": archerKind, "stray": archerKind, "bogged": archerKind, "pillager": pillagerKind,
		"spider": {damage: 2, health: 16, height: 0.9, width: 1.4, notice: 6, safe: 12, speed: 0.3, fromAfar: 2,
			canFight: true, isNeutral: true, huntsInDark: true},
		"cave_spider": {damage: 5, health: 12, height: 0.5, width: 0.7, notice: 6, safe: 12, speed: 0.3, fromAfar: 2,
			canFight: true},
		"silverfish": {damage: 1, health: 8, height: 0.3, width: 0.4, notice: 6, safe: 12, speed: 0.25, fromAfar: 2,
			canFight: true},
		"creeper": {damage: 43, health: 20, height: 1.7, width: 0.6, notice: 7, safe: 18, speed: 0.25, fromAfar: 5,
			explodes: true},
		"witch": {damage: 6, health: 26, height: 1.95, width: 0.6, notice: 11, safe: 16, speed: 0.25, fromAfar: 11,
			shoots: true, passesShield: true},
		"vindicator": {damage: 13, health: 24, height: 1.95, width: 0.6, notice: 14, safe: 20, speed: 0.35, fromAfar: 2},
		"wither_skeleton": {damage: 8, health: 20, height: 2.4, width: 0.7, notice: 10, safe: 16, speed: 0.25,
			fromAfar: 2},
		"enderman": {damage: 7, health: 40, height: 2.9, width: 0.6, notice: 6, safe: 12, speed: 0.45, fromAfar: 2,
			isNeutral: true},
	})
	polarBear = gamedata.EntityIDs["polar_bear"]
	isAlive   = livingTypes()
)

// kindsByType is a list by the number of the entity type, because the alarm asks for each entity in every tick.
func kindsByType(byName map[string]mobKind) []*mobKind {
	out := make([]*mobKind, len(gamedata.Entities))
	for name, kind := range byName {
		out[gamedata.EntityIDs[name]] = &kind
	}
	return out
}

func livingTypes() []bool {
	out := make([]bool, len(gamedata.Entities))
	for i, fields := range gamedata.EntityFields {
		out[i] = slices.Contains(fields, "health")
	}
	return out
}

// isDying is whether it only lies there for a second. The server does not send what is usual for the kind.
func isDying(e *bot.Entity) bool {
	health, ok := e.Data["health"].(float64)
	return ok && health <= 0
}

// ---- what the bot remembers

// acquaintance is what the bot remembers about somebody. The first of it are ticks until which something is so.
type acquaintance struct {
	hasHitUntil        int // the bot
	isAngryUntil       int // because the bot has hit it
	harmlessUntil      int // it has no way to the bot
	checkedUntil       int
	outOfReachUntil    int // the bot has no way to it, as long as it stays at outOfReachAt
	shutOutUntil       int // by the door at shutOutBy, as long as it is closed
	inVainUntil        int // the bot has hunted it and lost it
	inVain             int // so many times
	inVainAt           int // tick of the last time
	flights            int // of the bot from it
	flightsUntil       int
	at                 geom.Vec
	shutOutBy          geom.Cell
	outOfReachAt       geom.Vec
	staysWithCommander bool     // a creeper, whatever the bot does
	drawsSince         int      // tick; the bow, or the crossbow to load it
	loadedSince        int      // tick; the crossbow
	spares             int      // ticks in which it could have shot that at the bot, and has not
	stillSince         int      // tick
	goes               geom.Vec // blocks in a tick, as it has gone last
	stays              geom.Vec // where it was at staysSince, and near which it has been since then
	staysSince         int      // tick
	seenUntil          int      // as a danger, and a little longer
	swelling           int      // ticks that a creeper has swollen, as far as the bot has seen it
}

// dangers is what the bot remembers of them, by the number of the entity. It ends with the entity.
type dangers struct {
	known    map[int]*acquaintance
	arrows   []arrow
	hits     int // that the bot has got
	blows    int // of the bot
	fought   int // times that it has hit somebody and has not run
	killed   int
	lastBlow int // tick
	lastShot int // tick
	lastAway int // tick; in which it was on its way to get away
	held     string

	shots       int
	ownArrows   map[int]int // by the number, the tick in which the bot has shot it
	spoilsUntil int         // tick; what lies around comes from a fight
}

func dangersOf(b *bot.Bot) *dangers { return bot.State[dangers](b) }

// of somebody that is still there.
func (d *dangers) of(e *bot.Entity) *acquaintance {
	if d.known == nil {
		d.known = map[int]*acquaintance{}
	}
	if d.known[e.ID] == nil {
		d.known[e.ID] = &acquaintance{}
	}
	return d.known[e.ID]
}

var nobody acquaintance

// about is the same, but does not begin to remember them.
func (d *dangers) about(e *bot.Entity) *acquaintance {
	if known := d.known[e.ID]; known != nil {
		return known
	}
	return &nobody
}

// putOutOfReach remembers that the bot has found no way to it. Or it would turn round in each tick, to the mob and away from it.
func (a *acquaintance) putOutOfReach(b *bot.Bot, e *bot.Entity) {
	a.outOfReachUntil, a.outOfReachAt = b.Ticks+outOfReachTicks, e.Position()
}

// isOutOfReach is whether the bot has found no way to it, and it has not gone somewhere else since.
func (a *acquaintance) isOutOfReach(b *bot.Bot, e *bot.Entity) bool {
	return a.outOfReachUntil > b.Ticks && a.outOfReachAt.Distance(e.Position()) < goneFromThere
}

// staysFor so many ticks it has been at the same place, as far as the bot has watched it in a fight.
func (a *acquaintance) staysFor(b *bot.Bot, at geom.Vec) int {
	if a.staysSince == 0 || a.stays.Distance(at) > staysWithin {
		return 0
	}
	return b.Ticks - a.staysSince
}

// watchDangers keeps up what the bot remembers.
func watchDangers(b *bot.Bot) {
	d := dangersOf(b)
	bot.On(b, func(bot.NewSurroundings) { d.known, d.arrows, d.ownArrows = nil, nil, nil })
	bot.On(b, func(e protocol.RemoveEntities) {
		for _, id := range e.Entities {
			delete(d.known, id)
			delete(d.ownArrows, id)
		}
		forgetAtDoors(b, e.Entities)
		d.arrows = slices.DeleteFunc(d.arrows, func(a arrow) bool { return slices.Contains(e.Entities, a.id) })
	})
	bot.On(b, func(e protocol.AddEntity) {
		delete(d.known, e.Entity)
		switch name := gamedata.Entities[e.Type]; {
		case name != "arrow" && name != "spectral_arrow":
		case e.Extra == b.ID: // who has shot it [AbstractArrow.getAddEntityPacket]
			if d.ownArrows == nil {
				d.ownArrows = map[int]int{}
			}
			d.ownArrows[e.Entity] = b.Ticks
		default:
			d.arrows = append(d.arrows, arrow{id: e.Entity, at: e.Position, velocity: e.Velocity})
		}
	})
	bot.On(b, func(e protocol.SetEntityData) {
		if o := b.Entities.Get(e.Entity); o != nil && isDying(o) && d.about(o).isAngryUntil > b.Ticks {
			d.killed++
			d.spoilsUntil = b.Ticks + spoilsTicks
			d.of(o).isAngryUntil = 0 // more about the same one can come
		}
	})
	bot.On(b, func(e protocol.DamageEvent) {
		if e.Entity != b.ID {
			return
		}
		d.hits++
		if attacker := b.Entities.Get(e.Attacker); attacker != nil {
			d.of(attacker).hasHitUntil = b.Ticks + afraidTicks
		}
	})
	b.EachTick(func() { d.flyOn(&b.Grid.View) })
}

// ---- who it is

// foe is somebody dangerous, and how far it is from the feet of the bot to its feet.
type foe struct {
	*bot.Entity
	kind     *mobKind
	distance float64
	isSeen   bool // only when that was needed to know whether it is a danger
}

func distanceBetween(eyes geom.Vec, e *bot.Entity, kind *mobKind) float64 {
	return distanceToBody(eyes, e.Position(), kind)
}

// distanceToBody is that to the nearest point of the body of a mob.
func distanceToBody(eyes, feet geom.Vec, kind *mobKind) float64 {
	way, half := eyes.Sub(feet), kind.width/2
	return geom.Vec{X: max(0, math.Abs(way.X)-half), Y: max(0, -way.Y, way.Y-kind.height),
		Z: max(0, math.Abs(way.Z)-half)}.Size()
}

// sees is whether nothing stands between the eyes and the upper part of the body. Mobs see through plants.
func sees(view *grid.View, eyes, feet geom.Vec, kind *mobKind) bool {
	way := feet.Offset(0, kind.height*0.8, 0).Sub(eyes)
	if way == (geom.Vec{}) {
		return true
	}
	_, isHidden := view.Ray(eyes, way, 1, true)
	return !isHidden
}

func isMortal(b *bot.Bot) bool {
	return b.Status.GameMode == bot.Survival || b.Status.GameMode == bot.Adventure
}

// threats are the mobs that are dangerous now, the nearest first. Extra is how much further away they count. The
// followers are those from which the bot runs away already: they come after it further than it notices them, the worst
// ones also when it does not see them.
func threats(b *bot.Bot, extra float64, followers map[int]bool) (found []foe) {
	d := dangersOf(b)
	for _, e := range b.Entities.All() {
		if f, isDanger, _ := judge(b, e, extra, followers); isDanger {
			if f.isSeen {
				d.of(e).seenUntil = b.Ticks + remembersTicks
			}
			found = append(found, f)
		}
	}
	slices.SortStableFunc(found, func(a, c foe) int { return cmp.Compare(a.distance, c.distance) })
	return found
}

// judge whether somebody is one of the threats, and why. The reason is empty for those who are never a danger. It changes
// nothing, so that the debug log can ask it too.
func judge(b *bot.Bot, e *bot.Entity, extra float64, followers map[int]bool) (f foe, isDanger bool, why string) {
	d, eyes := dangersOf(b), b.Body.Eyes()
	kind := mobKinds[e.Type]
	known := d.about(e)
	hasHit := known.hasHitUntil > b.Ticks
	if kind == nil && !hasHit && e.Type != polarBear && !followers[e.ID] {
		return f, false, ""
	}
	isAngry := hasHit || guardsACub(b, e, extra)
	if kind == nil && isAlive[e.Type] && !e.IsPlayer() && (isAngry || followers[e.ID]) {
		kind = &strangerKind
		if _, hasCrossbow := crossbowOf(e); hasCrossbow {
			kind = &strangerWithCrossbow
		}
	}
	if kind == nil {
		return f, false, ""
	}
	at := e.Position()
	distance := at.Distance(b.Body.Position)
	f = foe{Entity: e, kind: kind, distance: distance}
	if isDying(e) {
		return f, false, "it dies"
	}
	if known.isShutOut(b) && (distance > kind.fromAfar || !sees(&b.Grid.View, eyes, at, kind)) {
		return f, false, "the bot has shut the door on it"
	}
	isHarmless := known.harmlessUntil > b.Ticks && !hasHit
	if distance > kind.fromAfar && !hasHit && min(known.staysFor(b, at), b.Ticks-max(d.lastBlow, d.lastShot, d.lastAway)) > stuckTicks {
		return f, false, "it stays where it is and does not come"
	}
	isThere := func() bool { // or was right now, and has only gone behind something
		f.isSeen = sees(&b.Grid.View, eyes, at, kind)
		return f.isSeen || known.seenUntil > b.Ticks
	}
	if followers[e.ID] && distance <= kind.safe && (!kind.canFight || !isHarmless && isThere()) {
		return f, true, "the bot runs from it and is not far enough yet"
	}
	notice := kind.notice
	if hasHit && kind.shoots {
		notice = max(notice, shotFrom)
	} else if hasHit {
		notice = max(notice, hitFrom)
	}
	if distance > notice+extra && distance <= shootsFrom+extra && (kind.canFight || kind.explodes) && canShoot(b) {
		notice = shootsFrom
	}
	switch {
	case distance > notice+extra:
		known.staysSince = 0 // when the bot comes back, it may come
		return f, false, "too far"
	case isCalm(b, e, kind) && !isAngry:
		return f, false, "it does nothing as long as nobody hits it"
	case distance > kind.fromAfar && isHarmless:
		return f, false, "it has no way to the bot"
	case kind.shoots && known.flights >= mostFlights && known.flightsUntil > b.Ticks && distance > boldDistance &&
		healthOf(b) >= boldHealth: // there is no other way
		return f, false, "the bot has run from it often enough and goes on under its arrows"
	case hasHit && !kind.shoots:
		return f, true, "it has hit the bot"
	case !isThere():
	case f.isSeen:
		return f, true, "it is near and sees the bot"
	default:
		return f, true, "it is near and was in sight a moment ago"
	}
	return f, false, "something stands between it and the bot"
}

// calmLight is with how much light a spider looks for nobody: its brightness is half of the most then, and with 11 it is less.
// [Spider.SpiderTargetGoal, LevelReader.getLightLevelDependentMagicValue]
const calmLight = 12

// isCalm is whether it does nothing as long as nobody hits it, where it is now.
func isCalm(b *bot.Bot, e *bot.Entity, kind *mobKind) bool {
	return kind.isNeutral && !(kind.huntsInDark && isDarkAt(b, e.Position().Cell()))
}

// isDarkAt the place, for a mob there. In the night the sky gives 4 at most. The server does not say when a roof has come over it.
func isDarkAt(b *bot.Bot, cell geom.Cell) bool {
	blocks, sky, ok := b.SentLight(cell)
	if !ok {
		sky = brightest
	}
	if isDark(b) || isUnderGround(&b.Grid.View, cell) {
		sky = 0
	}
	return max(blocks, sky) < calmLight
}

// guardsACub: a grown polar bear goes for a player within 10 blocks when a cub is near it.
// [PolarBear.PolarBearAttackPlayersGoal]
func guardsACub(b *bot.Bot, e *bot.Entity, extra float64) bool {
	if e.Type != polarBear || e.Data["baby"] == true || e.Position().Distance(b.Body.Position) > bearNotice+extra {
		return false
	}
	return slices.ContainsFunc(b.Entities.All(), func(o *bot.Entity) bool {
		if o.Type != polarBear || o.Data["baby"] != true {
			return false
		}
		way := o.Position().Sub(e.Position())
		return max(math.Abs(way.X), math.Abs(way.Z)) < nearCub && math.Abs(way.Y) < nearCub/2+1
	})
}

// cellOfMob is where it stands. Not ok in the air, for example after a blow.
func cellOfMob(view *grid.View, e *bot.Entity, kind *mobKind) (geom.Cell, bool) {
	return view.StandingOn(geom.BodyBox(e.Position(), kind.height, kind.width/2))
}

// climbsWalls: there is always a way for it.
func climbsWalls(e *bot.Entity) bool { return strings.HasSuffix(e.Name, "spider") }

func isSwelling(e *bot.Entity) bool {
	direction, _ := e.Data["swell_dir"].(int)
	return direction > 0
}

// healthOf the bot, full as long as the server has not said it.
func healthOf(b *bot.Bot) float64 {
	if !b.Status.IsKnown {
		return 20
	}
	return b.Status.Health
}

// ---- arrows

// arrow that flies. The server says where it begins and then seldom, so the bot follows it by itself.
type arrow struct {
	id           int
	at, velocity geom.Vec
	age          int
}

const (
	mostFlight   = 60 // ticks
	arrowGravity = 0.05
	arrowDrag    = 0.99
)

// next tick. [AbstractArrow.tick]
func (a arrow) next() arrow {
	a.at = a.at.Add(a.velocity)
	a.velocity = a.velocity.Mul(arrowDrag).Offset(0, -arrowGravity, 0)
	a.age++
	return a
}

// flyOn until they hit a block or somebody. It is called in every tick.
func (d *dangers) flyOn(view *grid.View) {
	d.arrows = slices.DeleteFunc(d.arrows, func(a arrow) bool {
		_, hits := view.Ray(a.at, a.velocity, 1, true)
		return hits || a.age > mostFlight
	})
	for i := range d.arrows {
		d.arrows[i] = d.arrows[i].next()
	}
}
