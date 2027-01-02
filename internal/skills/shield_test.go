package skills

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// ring is the server of a fight: monsters that do what the official ones do, and a shield that does what was recorded
// there. It is down for the first 5 ticks, it blocks what comes from the front, and what it has blocked does nothing.
type ring struct {
	*field
	random *rand.Rand
	mobs   []*fighter
	shots  []arrow
	tick   int

	raisedFor int     // ticks that the shield is up
	yaw       float64 // of the tick before, the server does not always have the last one
	safeUntil int     // after a blow nothing hurts the bot for 10 ticks
	lastBlow  int
	lost      float64
	blocked   int
	hits      int

	own       []arrow // of the bot
	shot      int
	hasHit    int
	hitOthers int
	others    []*bot.Entity // whom it must not hit
	late      bool          // the bot hears of a place every third tick, as from a server
	wasAt     geom.Vec

	arrowsAtFirst int
	player        *bot.Entity // for whom they go first, or nil
	playerLost    float64
}

// fighter is one of the monsters.
type fighter struct {
	*bot.Entity
	at             geom.Vec
	kind           *mobKind
	health         float64
	thrown         geom.Vec
	hitAt          int
	waits          int // ticks until it can hit or draw its bow
	draws          int // ticks
	swell          int
	isSwell        bool
	side           float64 // to which an archer walks
	wasAfterPlayer bool
	isAngry        bool // the bot has hit it, and it leaves the player alone
	crossbow       *crossbow
}

// crossbow in the hands of a mob, as in the logs: it takes 25 ticks to load, and the bolt hits 21 to 40 ticks after that.
// Who does not see the bot waits with it until they do. The next loading begins right after the shot.
type crossbow struct {
	*bot.Entity
	loads, holds int // ticks
}

var loaded = protocol.ItemNamed("crossbow").With("charged_projectiles", append(binary.AppendUvarint([]byte{1}, uint64(gamedata.ItemIDs["arrow"])), 1, 0, 0))

// armed is the crossbow of the mob, nil when it has none.
func armed(e *bot.Entity) *crossbow {
	if e.Name != "pillager" {
		return nil
	}
	e.Equipment["mainhand"] = protocol.Stack{Item: protocol.ItemNamed("crossbow"), Count: 1}
	return &crossbow{Entity: e}
}

// next tick, and whether it shoots in that.
func (c *crossbow) next(seesBot bool, random *rand.Rand) bool {
	held := loaded
	switch {
	case c.loads == 0 && !seesBot:
		return false
	case c.loads < 25:
		if c.loads++; c.loads < 25 {
			c.Data["living_entity_flags"] = usesItem
			return false
		}
		c.holds = 20 + random.IntN(20)
	case c.holds > 1 || !seesBot:
		c.holds--
	default:
		c.loads, held = 0, protocol.ItemNamed("crossbow")
	}
	c.Data["living_entity_flags"] = 0
	c.Equipment["mainhand"] = protocol.Stack{Item: held, Count: 1}
	return c.loads == 0
}

const (
	archersStray = 0.1 // of the direction, at most and seldom; on normal difficulty
	lifeOfBot    = 20.0
)

func newRing(t *testing.T, seed uint64, hasShield, isTunnel bool, names ...string) *ring {
	a := &ring{field: newField(t), random: rand.New(rand.NewPCG(seed, 11)), lastBlow: -100}
	a.has(bot.FirstRowSlot, "iron_sword")
	if hasShield {
		a.has(bot.OffhandSlot, aShield)
	}
	if isTunnel { // it ends behind the bot
		testworld.Fill(a.Grid, geom.Cell{X: -12, Y: 1, Z: -12}, geom.Cell{X: 20, Y: 4, Z: 12}, "stone")
		testworld.Fill(a.Grid, geom.Cell{X: -a.random.IntN(4), Y: 1}, geom.Cell{X: 18, Y: 2}, "air")
	}
	for range a.random.IntN(50) { // trunks
		if isTunnel {
			break
		}
		at := geom.Cell{X: a.random.IntN(30) - 15, Y: 1, Z: a.random.IntN(30) - 15}
		if at.Distance(geom.Cell{Y: 1}) > 1.5 {
			testworld.Fill(a.Grid, at, at.Offset(0, 3, 0), "stone")
		}
	}
	for i, name := range names {
		for {
			angle, far := a.random.Float64()*2*math.Pi, 5+a.random.Float64()*7
			at := geom.Vec{X: 0.5 + far*math.Cos(angle), Y: 1, Z: 0.5 + far*math.Sin(angle)}
			if kind := mobKinds[gamedata.EntityIDs[name]]; a.Grid.IsFree(geom.BodyBox(at, kind.height, kind.width/2)) {
				m := &fighter{Entity: a.mobAt(20+i, name, at), at: at, kind: kind, health: kind.health, hitAt: -20,
					waits: a.random.IntN(20), side: float64(2*a.random.IntN(2) - 1)}
				m.crossbow = armed(m.Entity)
				a.mobs = append(a.mobs, m)
				break
			}
		}
	}
	return a
}

// hurt the bot, or its shield, from there.
func (a *ring) hurt(from geom.Vec, damage float64, by *bot.Entity, throws bool) {
	way := geom.Vec2{X: from.X - a.Body.Position.X, Z: from.Z - a.Body.Position.Z}.Normalized()
	looks := geom.Direction(a.yaw, 0)
	if a.raisedFor > 5 && way.X*looks.X+way.Z*looks.Z > 0.01 {
		a.blocked++
		return
	}
	if a.tick < a.safeUntil {
		return
	}
	a.safeUntil = a.tick + mobCooldown
	a.hits++
	a.lost += damage
	a.hitBy(by.ID)
	a.Apply(protocol.SetHealth{Health: max(0, lifeOfBot-a.lost), Food: 20})
	if throws {
		a.Apply(protocol.SetEntityMotion{Entity: a.ID, Velocity: geom.Vec{X: -way.X * 0.4, Y: 0.36, Z: -way.Z * 0.4}})
	}
}

// step is one tick of the server.
func (a *ring) step() {
	attacks := len(a.attacks)
	sprints := a.Body.IsSprinting
	a.yaw = a.Body.Yaw
	wasUp := a.holdsShield
	eyes, looks, moves := a.Body.Eyes(), geom.Direction(a.yaw, a.Body.Pitch), a.Body.Position.Sub(a.wasAt)
	if a.wasAt = a.Body.Position; a.Body.OnGround { // the arrow of who is in the air goes up or down with them
		moves.Y = 0
	}
	a.run(1)
	a.tick++
	a.shoots(eyes, looks, moves)
	if wasUp && a.holdsShield {
		a.raisedFor++
	} else {
		a.raisedFor = 0
	}
	a.Status.Data["living_entity_flags"] = 0
	if a.holdsShield {
		a.Status.Data["living_entity_flags"] = 3
	} else if a.drawnFor > 0 {
		a.Status.Data["living_entity_flags"] = usesItem
	}
	for _, id := range a.attacks[attacks:] {
		i := slices.IndexFunc(a.mobs, func(m *fighter) bool { return m.ID == id })
		if a.holdsShield && a.raisedFor > 0 {
			a.t.Error("it hits with its shield up")
		}
		if i < 0 {
			continue
		}
		m, strength := a.mobs[i], min(1, float64(a.tick-a.lastBlow)/13)
		if a.tick-m.hitAt < mobCooldown {
			continue
		}
		m.hitAt = a.tick
		away := m.at.Sub(a.Body.Position)
		m.thrown = geom.Vec{X: away.X, Z: away.Z}.Normalized().Mul(0.25)
		if sprints && strength > 0.9 {
			m.thrown = m.thrown.Mul(1.8)
		}
		a.damages(m, 6*(0.2+0.8*strength*strength))
	}
	if len(a.attacks) > attacks {
		a.lastBlow = a.tick
	}
	for _, m := range slices.Clone(a.mobs) {
		a.act(m)
	}
	a.shots = slices.DeleteFunc(a.shots, func(shot arrow) bool {
		if shot.hitsNow(a.Body.Box(), 0) {
			a.hurt(shot.at.Sub(shot.velocity), 4, a.Entities.Get(shot.id), true)
			return true
		}
		_, isStopped := a.Grid.Ray(shot.at, shot.velocity, 1, true)
		return isStopped || shot.age > mostFlight
	})
	for i := range a.shots {
		a.shots[i] = a.shots[i].next()
	}
	a.shots = slices.DeleteFunc(a.shots, func(shot arrow) bool { return a.Entities.Get(shot.id) == nil })
}

// shoots what the bot has let go, and its arrows fly on. As recorded: where it looked in the tick before, with its own speed,
// and with a spread of half a degree.
func (a *ring) shoots(eyes, looks, moves geom.Vec) {
	if a.drawnFor > 0 {
		a.drawnFor++
	}
	for _, ticks := range a.looses {
		part := float64(ticks) / 20
		stray := func() float64 { return a.random.NormFloat64() * 0.008 }
		way := looks.Offset(stray(), stray(), stray()).Mul(3 * min(1, (part*part+2*part)/3)).Add(moves)
		a.own = append(a.own, arrow{id: 5000 + a.tick, at: eyes.Offset(0, -0.1, 0), velocity: way})
		a.Apply(protocol.AddEntity{Entity: 5000 + a.tick, Type: gamedata.EntityIDs["arrow"], Position: eyes, Velocity: way, Extra: a.ID})
		if a.shot++; a.shot >= a.arrowsAtFirst {
			a.Inventory.Slots[20] = protocol.Stack{}
		}
	}
	a.looses = nil
	a.own = slices.DeleteFunc(a.own, func(shot arrow) bool {
		_, isStopped := a.Grid.Ray(shot.at, shot.velocity, 1, true)
		hits := func(at geom.Vec, height, width float64) bool {
			part, _, ok := geom.BodyBox(at, height, width/2).Expand(arrowWidth, arrowWidth, arrowWidth).Entry(shot.at, shot.velocity)
			return ok && part <= 1
		}
		for _, e := range a.others {
			if hits(e.Position(), 1.8, 0.6) {
				a.hitOthers++
				return true
			}
		}
		for _, m := range a.mobs {
			if !hits(m.at, m.kind.height, m.kind.width) {
				continue
			}
			if a.tick-m.hitAt >= mobCooldown {
				a.hasHit++
				a.damages(m, math.Ceil(2*shot.velocity.Size())+float64(a.random.IntN(5)))
				m.hitAt = a.tick
				m.thrown = geom.Vec{X: shot.velocity.X, Z: shot.velocity.Z}.Normalized().Mul(0.2)
			}
			return true
		}
		return isStopped || shot.age > mostFlight
	})
	for i := range a.own {
		a.own[i] = a.own[i].next()
	}
}

// damages one of them, and it is gone when it dies.
func (a *ring) damages(m *fighter, harm float64) {
	m.health -= harm
	m.isAngry = true
	if m.health <= 0 {
		a.Apply(protocol.RemoveEntities{Entities: []int{m.ID}})
		a.mobs = slices.DeleteFunc(a.mobs, func(o *fighter) bool { return o == m })
	}
}

// act is what one monster does in a tick.
func (a *ring) act(m *fighter) {
	at := m.at
	prey, eyes, hurt := a.Body.Position, a.Body.Eyes(), a.hurt
	if a.player != nil && (!m.isAngry || m.kind.explodes && m.wasAfterPlayer) {
		prey, eyes = a.player.Position(), a.player.Eyes()
		m.wasAfterPlayer = true
		hurt = func(_ geom.Vec, damage float64, _ *bot.Entity, _ bool) { a.playerLost += damage }
	}
	way := prey.Sub(at)
	far, isSeen := way.Size(), sees(&a.Grid.View, eyes, at, m.kind)
	goes := geom.Vec{}
	if far < 16 {
		goes = geom.Vec{X: way.X, Z: way.Z}.Normalized().Mul(m.kind.pace(m.Entity))
	}
	m.waits--
	switch {
	case m.crossbow != nil: // it comes until it sees the bot, and stands then
		if isSeen = isSeen && far < 15; isSeen {
			goes = geom.Vec{}
		}
		if m.waits <= 0 && m.crossbow.next(isSeen, a.random) {
			a.shoot(m)
		}
	case m.kind.shoots: // it comes until it sees the bot, and walks to a side then
		if isSeen && far < 15 {
			if goes = (geom.Vec{X: -way.Z, Z: way.X}).Normalized().Mul(0.06 * m.side); far < 7.5 {
				goes = goes.Add(geom.Vec{X: -way.X, Z: -way.Z}.Normalized().Mul(0.06))
			}
			if a.random.IntN(40) == 0 {
				m.side = -m.side
			}
		}
		m.Data["living_entity_flags"] = 0
		if m.draws == 0 && m.waits <= 0 && isSeen && far < 15 {
			m.draws = 1
		}
		if m.draws > 0 {
			m.draws++ // it waits with its bow drawn until it sees the bot
			m.Data["living_entity_flags"] = usesItem
			if m.draws > drawTicks+1 && isSeen && far < 15 {
				if prey != a.Body.Position {
					m.draws, m.waits = 0, 40
					if a.random.Float64() < 0.7 {
						hurt(at, 4, nil, false)
					}
				} else {
					a.shoot(m)
				}
			}
		}
	case m.kind.explodes:
		if m.isSwell = isSeen && (far < 3 || m.isSwell && far <= 7); m.isSwell {
			m.swell++
			m.Data["swell_dir"] = 1
			goes = geom.Vec{}
		} else {
			m.swell = max(0, m.swell-1)
			m.Data["swell_dir"] = -1
		}
		if m.swell >= fuseTicks {
			if damage := 43 * max(0, 1-a.Body.Position.Distance(at)/6); damage > 0 {
				a.safeUntil = 0
				a.hurt(at, damage, m.Entity, true)
			}
			if a.player != nil {
				a.playerLost += 43 * max(0, 1-a.player.Position().Distance(at)/6)
			}
			a.Apply(protocol.RemoveEntities{Entities: []int{m.ID}})
			a.mobs = slices.DeleteFunc(a.mobs, func(o *fighter) bool { return o == m })
			return
		}
	default:
		gap := max(math.Abs(way.X), math.Abs(way.Z)) - m.kind.width/2 - geom.PlayerRadius
		if gap < clawReach && math.Abs(way.Y) < 1.5 {
			if m.waits <= 0 {
				m.waits = mobAttackTicks
				hurt(at, m.kind.damage, m.Entity, true)
			}
		}
		if gap < 0 {
			goes = geom.Vec{}
		}
	}
	if m.thrown.Size() > 0.1 {
		goes, m.thrown = m.thrown, m.thrown.Mul(0.85)
	}
	for _, step := range []geom.Vec{goes, {X: goes.X}, {Z: goes.Z}, {X: goes.Z, Z: goes.X}} { // along what is in its way
		if to := at.Add(step); a.Grid.IsFree(geom.BodyBox(to, m.kind.height, m.kind.width/2)) {
			m.at = to
			break
		}
	}
	if !a.late || (a.tick+m.ID)%3 == 0 {
		if m.at != m.Position() {
			a.put(m.Entity, m.at)
		}
	}
}

func (a *ring) shoot(m *fighter) {
	m.draws, m.waits = 0, 40
	at := m.at.Offset(0, 1.64, 0)
	way := a.Body.Position.Offset(0, 0.6, 0).Sub(at)
	stray := func() float64 { return archersStray * (a.random.Float64() - a.random.Float64()) }
	to := way.Offset(0, math.Hypot(way.X, way.Z)*0.2, 0).Normalized().Add(geom.Vec{X: stray(), Y: stray(), Z: stray()})
	shot := arrow{id: 100 + a.tick*10 + m.ID%10, at: at, velocity: to.Mul(arrowSpeed)}
	a.shots = append(a.shots, shot)
	a.Apply(protocol.AddEntity{Entity: shot.id, Type: gamedata.EntityIDs["arrow"], Position: shot.at, Velocity: shot.velocity})
}

// tally of many fights.
type tally struct {
	fights, deaths, won, hits, blocked int
	lost, ticks                        float64
	up, longest                        int // ticks with the shield up, in all and without a break
}

func (r tally) String() string {
	n := float64(r.fights)
	return fmt.Sprintf("%3d fights, %3d deaths, %3d won, %5.2f health lost, %4.2f hits, %4.2f blocked, %4.0f ticks until all are dead, shield up in %3.0f, %d without a break",
		r.fights, r.deaths, r.won, r.lost/n, float64(r.hits)/n, float64(r.blocked)/n, r.ticks/float64(max(1, r.won)), float64(r.up)/n, r.longest)
}

const (
	longestFight = 1200 // ticks
	longestUp    = 40   // for the next blow that comes, and not for all of them
)

func shieldFights(t *testing.T, count int, hasShield, isTunnel bool, names ...string) (sum tally) {
	for seed := range count {
		a := newRing(t, uint64(seed), hasShield, isTunnel, names...)
		for up := 0; a.tick < longestFight && len(a.mobs) > 0 && a.lost < lifeOfBot; {
			if a.step(); a.holdsShield {
				up++
				sum.up, sum.longest = sum.up+1, max(sum.longest, up)
			} else {
				up = 0
			}
		}
		sum.fights++
		sum.lost += min(a.lost, lifeOfBot)
		sum.hits, sum.blocked = sum.hits+a.hits, sum.blocked+a.blocked
		if a.lost >= lifeOfBot {
			sum.deaths++
		} else if len(a.mobs) == 0 {
			sum.won++
			sum.ticks += float64(a.tick)
		}
	}
	return sum
}

// worldsOfFights is set to more by hand, to measure a change.
func worldsOfFights() int {
	if count, err := strconv.Atoi(os.Getenv("TWISTEDBOT_FIGHTS")); err == nil {
		return count
	}
	return 8
}

var fightsToTry = []struct {
	names    []string
	isTunnel bool
}{{[]string{"skeleton"}, false}, {[]string{"skeleton", "skeleton"}, false}, {[]string{"zombie"}, false},
	{[]string{"zombie", "zombie"}, false}, {[]string{"creeper"}, false}, {[]string{"zombie", "skeleton"}, false},
	{[]string{"zombie", "creeper", "skeleton"}, false}, {[]string{"skeleton"}, true}, {[]string{"zombie"}, true},
	{[]string{"creeper"}, true}, {[]string{"zombie", "skeleton"}, true}, {[]string{"zombie", "zombie"}, true},
	{[]string{"zombie", "zombie", "zombie"}, true}, {[]string{"pillager"}, false}, {[]string{"pillager", "pillager"}, true},
	{[]string{"pillager", "zombie"}, false}}

// With a shield it loses much less to archers and explosions, and the others are dead as soon.
func TestShieldInFights(t *testing.T) {
	for _, c := range fightsToTry {
		without := shieldFights(t, worldsOfFights(), false, c.isTunnel, c.names...)
		with := shieldFights(t, worldsOfFights(), true, c.isTunnel, c.names...)
		t.Logf("%v, in a tunnel %v\n  without %v\n  with    %v", c.names, c.isTunnel, without, with)
		isShot := slices.Contains(c.names, "skeleton") || slices.Contains(c.names, "pillager") || c.isTunnel && slices.Contains(c.names, "creeper")
		switch {
		case isShot && with.lost > 0.6*without.lost:
			t.Errorf("%v: it loses %.0f health with a shield, and %.0f without", c.names, with.lost, without.lost)
		case with.deaths > without.deaths, with.lost > without.lost:
			t.Errorf("%v: the shield does harm: %v", c.names, with)
		case with.won < without.won-max(1, worldsOfFights()/10): // in one of them a zombie gets stuck behind a trunk, far away
			t.Errorf("%v: it waits behind its shield: %v", c.names, with)
		case with.longest > longestUp:
			t.Errorf("%v: it stands behind its shield for %d ticks", c.names, with.longest)
		case !isShot && !c.isTunnel && with.up > without.fights:
			t.Errorf("%v: its shield is up in %d ticks, and nothing can hurt it", c.names, with.up)
		}
	}
}

// guarded is a bot with a sword and a shield in the other hand.
func guarded(t *testing.T) *field {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	f.has(bot.OffhandSlot, aShield)
	return f
}

// shotAt is an arrow on its way to the bot, which it reaches in so many ticks, from the east.
func (f *field) shotAt(ticks int) {
	at := f.Body.Position.Offset(float64(ticks)*arrowSpeed*0.95, 1+float64(ticks*ticks)*0.01, 0)
	f.Apply(protocol.AddEntity{Entity: 30, Type: gamedata.EntityIDs["arrow"], Position: at, Velocity: geom.Vec{X: -arrowSpeed}})
}

// boxedIn has nowhere to go to, so only the shield can help.
func (f *field) boxedIn() {
	testworld.Fill(f.Grid, geom.Cell{X: -2, Y: 1, Z: -2}, geom.Cell{X: 30, Y: 4, Z: 2}, "stone")
	testworld.Fill(f.Grid, geom.Cell{Y: 1}, geom.Cell{X: 29, Y: 2}, "air")
}

// isUp at any time in the next ticks.
func (f *field) isUp(ticks int) (is bool) {
	for range ticks {
		f.run(1)
		is = is || f.holdsShield
	}
	return is
}

// The skeleton has its bow drawn for some ticks, and the arrow would come in the next ones.
func TestRaisesItsShieldOnlyWhenSomethingComes(t *testing.T) {
	for name, c := range map[string]struct {
		change func(f *field, skeleton *bot.Entity)
		isUp   bool
	}{
		"it draws its bow":     {func(*field, *bot.Entity) {}, true},
		"it does not draw it":  {func(_ *field, e *bot.Entity) { e.Data["living_entity_flags"] = 0 }, false},
		"no shield":            {func(f *field, _ *bot.Entity) { f.Inventory.Slots[bot.OffhandSlot] = protocol.Stack{} }, false},
		"something else there": {func(f *field, _ *bot.Entity) { f.has(bot.OffhandSlot, "torch") }, false},
		"an axe has hit it":    {func(f *field, _ *bot.Entity) { f.Apply(protocol.Cooldown{Group: aShield, Ticks: 100}) }, false},
		"a wall between": {func(f *field, _ *bot.Entity) {
			testworld.Fill(f.Grid, geom.Cell{X: 3, Y: 1}, geom.Cell{X: 3, Y: 2}, "stone")
		}, false},
	} {
		f := guarded(t)
		f.boxedIn()
		e := f.mob(20, "skeleton", 7.5, 0.5)
		e.Data["living_entity_flags"] = usesItem
		c.change(f, e)
		if got := f.isUp(18); got != c.isUp {
			t.Errorf("%s: the shield is up: %v", name, got)
		}
	}
}

// It faces what comes, and only the last ticks before it. Afterwards the shield goes down and the bot goes on.
func TestHoldsItsShieldToWhereTheArrowComesFrom(t *testing.T) {
	f := guarded(t)
	f.boxedIn()
	e := f.mob(20, "skeleton", 9.5, 0.5)
	f.run(2) // it sees when that begins
	began := f.Ticks
	for tick := range drawTicks + 1 {
		e.Data["living_entity_flags"] = usesItem
		f.run(1)
		if f.holdsShield && tick < drawTicks-raisingTicks-raisedSooner-2 {
			t.Error("its shield is up after", tick, "ticks, and it only waits behind it")
		}
	}
	if looks := geom.Direction(f.Body.Yaw, 0); !f.holdsShield || looks.X < 0.9 {
		t.Fatal(f.holdsShield, looks)
	}
	e.Data["living_entity_flags"] = 0
	at, goes := f.Body.Position, 0.0
	if f.run(3); f.holdsShield {
		t.Error("nothing comes any more, and its shield is up after", f.Ticks-began)
	}
	f.run(10)
	if goes = f.Body.Position.X - at.X; goes < 0.8 {
		t.Error("it has gone on for", goes)
	}
}

// It held its shield up while the crossbow was loaded, and had it down when the bolt came, 1 to 2 seconds later.
func TestBlocksTheBoltOfACrossbow(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 11))
	const flight = 5
	for _, holds := range []int{20, 30, 39} {
		f := guarded(t)
		f.boxedIn()
		bow := armed(f.mob(20, "pillager", 9.5, 0.5))
		f.run(2) // it sees when that begins
		wasUp := true
		for tick, shot := 1, 0; shot == 0 || tick <= shot+flight; tick++ {
			if shot == 0 && bow.next(true, random) {
				shot = tick
				f.shotAt(flight)
			}
			if tick == loadTicks {
				bow.holds = holds
			}
			f.run(1)
			f.Status.Data["living_entity_flags"] = 0
			if f.holdsShield {
				f.Status.Data["living_entity_flags"] = 3
			}
			switch {
			case f.holdsShield && tick < loadTicks+holdsLoaded-raisingTicks-raisedSooner-2:
				t.Fatalf("its shield is up after %d ticks, and nothing can come yet", tick)
			case !f.holdsShield && !wasUp && tick >= loadTicks+holdsLoaded+flight-raisedSooner: // for longer than a blow
				t.Errorf("a bolt after %d ticks: its shield is down in tick %d", holds, tick)
			}
			wasUp = f.holdsShield
		}
		bow.Data["living_entity_flags"] = 0
		if f.run(4); f.holdsShield {
			t.Errorf("a bolt after %d ticks: nothing comes any more, and its shield is up", holds)
		}
	}
}

// Somebody has loaded out of its sight, and waits until they see the bot. In the logs such bolts came 4 to 13 ticks after that.
func TestSeesThatACrossbowIsLoaded(t *testing.T) {
	for _, c := range []struct {
		name             string
		isLoaded, hasHit bool
	}{{"pillager", true, false}, {"pillager", false, false}, {"piglin", true, true}, {"piglin", false, true}} {
		f := guarded(t)
		f.boxedIn()
		e := f.mob(20, c.name, 7.5, 0.5)
		item := protocol.ItemNamed(aCrossbow)
		if c.isLoaded {
			item = loaded
		}
		f.Apply(protocol.SetEquipment{Entity: 20, Equipment: []protocol.Equipment{{Slot: "mainhand", Stack: protocol.Stack{Item: item, Count: 1}}}})
		if c.hasHit { // otherwise a piglin is no danger
			f.hitBy(e.ID)
		}
		if got := f.isUp(3); got != c.isLoaded {
			t.Errorf("a %s, loaded %v: its shield is up: %v", c.name, c.isLoaded, got)
		}
	}
}

// The chance is the same in each tick of the time in which a crossbow is shot. What would have been shot behind a wall comes as soon as
// the bot is in sight again.
func TestForeseesTheBoltInItsTime(t *testing.T) {
	f := newField(t)
	stands := func(*physics.Body) physics.Keys { return physics.Keys{} }
	archer := ghost{kind: mobKinds[gamedata.EntityIDs["pillager"]], at: geom.Vec{X: 4.5, Y: 1, Z: 0.5}}
	harm := func(in, within int) float64 {
		archer.shootsIn, archer.within = in, within
		o := outlook{view: &f.Grid.View, food: 20, target: -1, hasShield: true, foes: []ghost{archer}}
		return o.cost(f.Body, stands, stance{}).harm
	}
	for _, c := range []struct {
		in, within int
		harm       float64
	}{{-1, 0, 0}, {20, 20, 0}, {0, 1, 4}, {0, 20, 12 * 4.0 / 20}, {6, 20, 6 * 4.0 / 20}, {0, 5, 4}} { // it flies for 2 of the 14 ticks
		if got := harm(c.in, c.within); math.Abs(got-c.harm) > 0.01 {
			t.Errorf("in %d ticks, within %d: %.2f instead of %.2f", c.in, c.within, got, c.harm)
		}
	}
	testworld.Fill(f.Grid, geom.Cell{X: 2, Y: 1, Z: -3}, geom.Cell{X: 2, Y: 3, Z: 3}, "stone")
	if got := harm(0, 20); got > 0 {
		t.Error("through a wall:", got)
	}
	archer.isSeen = true // the bot has just gone behind that, and the server may not know it yet
	if one, many := harm(0, 1), harm(0, 20); one == 0 || math.Abs(many-one/20) > 0.01 {
		t.Errorf("just behind a wall: %.2f, and %.2f when it is sure to shoot", many, one)
	}
}

// In the logs the bolt hits 21 to 40 ticks after the loading. Who has loaded out of sight shoots 4 to 13 ticks after it sees the bot.
func TestKnowsWhenACrossbowIsShot(t *testing.T) {
	f := guarded(t)
	e := f.mob(20, "pillager", 7.5, 0.5)
	armed(e)
	for _, c := range []struct {
		name       string
		known      acquaintance
		in, within int
	}{
		{"it does nothing", acquaintance{drawsSince: 100, loadedSince: 100}, -1, 0},
		{"it loads", acquaintance{drawsSince: 90, loadedSince: 100}, 35, 20},
		{"it has just loaded", acquaintance{drawsSince: 100, loadedSince: 95}, 15, 20},
		{"it can shoot", acquaintance{drawsSince: 100, loadedSince: 75, spares: 5}, 0, 15},
		{"it has waited", acquaintance{drawsSince: 100, loadedSince: 50}, 0, 10},
		{"it does not shoot at the bot", acquaintance{drawsSince: 100, loadedSince: 1, spares: 80}, 0, 80},
	} {
		if in, within := c.known.shootsNext(e, 100); in != c.in || within != c.within {
			t.Errorf("%s: in %d ticks, within %d", c.name, in, within)
		}
	}
}

// Each bolt is judged anew.
func TestForgetsThatItDidNotShootWhenItLoadsAgain(t *testing.T) {
	f := guarded(t)
	f.boxedIn()
	e := f.mob(20, "pillager", 7.5, 0.5)
	armed(e)
	known := dangersOf(f.Bot).of(e)
	for i, isLoaded := range []bool{true, false} {
		if e.Equipment["mainhand"] = (protocol.Stack{Item: protocol.ItemNamed(aCrossbow), Count: 1}); isLoaded {
			e.Equipment["mainhand"] = protocol.Stack{Item: loaded, Count: 1}
		}
		if f.run(5); known.spares > 0 != isLoaded {
			t.Errorf("step %d: it could have shot in %d ticks", i, known.spares)
		}
	}
}

// It may have its crossbow loaded for somebody else. Once the bot stood just out of its own reach for ever, with its shield up.
func TestHitsWhoDoesNotShoot(t *testing.T) {
	for seed := range 8 {
		a := newRing(t, uint64(seed), true, true, "pillager")
		m := a.mobs[0]
		m.crossbow.loads, m.crossbow.holds = 25, 2*longestFight
		m.Equipment["mainhand"] = protocol.Stack{Item: loaded, Count: 1}
		for a.tick < 300 && len(a.mobs) > 0 {
			a.step()
		}
		if len(a.mobs) > 0 || a.lost > 0 {
			t.Errorf("world %d: it has hit %d times in %d ticks, and lost %.0f health", seed, len(a.attacks), a.tick, a.lost)
		}
	}
}

// Two bolts from sides that are 88 degrees apart, as on the server: facing one of them the other one came past the shield.
func TestHoldsItsShieldBetweenTwoShots(t *testing.T) {
	f := newField(t)
	bolt := func(x, z float64) arrow {
		at := f.Body.Position.Offset(x, 1.5, z)
		way := f.Body.Position.Offset(0, 0.6, 0).Sub(at)
		return arrow{at: at, velocity: way.Offset(0, math.Hypot(way.X, way.Z)*0.2, 0).Normalized().Mul(arrowSpeed)}
	}
	o := outlook{view: &f.Grid.View, food: 20, target: -1, hasShield: true, raised: 22, arrows: []arrow{bolt(2, -2.79), bolt(3.52, 2.3)}}
	_, down := o.bestStep(f.Body, false, stance{}, 1)
	least := math.Inf(1)
	for _, hands := range o.stances(down) {
		_, cost := o.bestStep(f.Body, false, hands, sidesBehind)
		least = min(least, cost.harm)
	}
	if least > 0 {
		t.Errorf("it loses %.1f health", least)
	}
}

// The shield blocks only from the front, and not in the first ticks.
func TestWhatComesThroughTheShield(t *testing.T) {
	f := newField(t)
	kind := mobKinds[gamedata.EntityIDs["creeper"]]
	stands := func(*physics.Body) physics.Keys { return physics.Keys{} }
	east := geom.Vec2{X: 1}
	for name, c := range map[string]struct {
		raised    int
		hands     stance
		isBlocked bool
	}{
		"down":               {0, stance{}, false},
		"up":                 {20, stance{raises: true, facing: east}, true},
		"up, but turned":     {20, stance{raises: true, facing: geom.Vec2{X: -1}}, false},
		"to the side":        {20, stance{raises: true, facing: geom.Vec2{X: -0.01, Z: 1}}, false},
		"it is lowered":      {20, stance{}, false},
		"raised too late":    {0, stance{raises: true, facing: east}, false},
		"raised late enough": {5, stance{raises: true, facing: east}, true},
	} {
		// it explodes in the fifth tick from now
		o := outlook{view: &f.Grid.View, food: 20, target: -1, hasShield: true, raised: c.raised,
			foes: []ghost{{kind: kind, at: geom.Vec{X: 2.5, Y: 1, Z: 0.5}, isSwell: true, swelling: fuseTicks - 5}}}
		if harm := o.cost(f.Body, stands, c.hands).harm; harm < 5 != c.isBlocked {
			t.Error(name, harm)
		}
	}
	witch := ghost{kind: mobKinds[gamedata.EntityIDs["witch"]], at: geom.Vec{X: 5.5, Y: 1, Z: 0.5}, shootsIn: 1}
	o := outlook{view: &f.Grid.View, food: 20, target: -1, hasShield: true, raised: 20, foes: []ghost{witch}}
	if cost := o.cost(f.Body, stands, stance{raises: true, facing: east}); cost.harm < 1 || cost.blockable {
		t.Error("it thinks that a shield helps against a potion", cost)
	}
}

// It lowers the shield before a blow, so an arrow that comes in the same tick is not blocked. Then it hits later.
func TestBlocksTheArrowThatComesJustWhenItCouldHit(t *testing.T) {
	f := newField(t)
	archer := ghost{kind: mobKinds[gamedata.EntityIDs["skeleton"]], at: geom.Vec{X: 2.5, Y: 1, Z: 0.5}, shootsIn: -1}
	flies := arrow{at: geom.Vec{X: 2, Y: 2.2, Z: 0.5}, velocity: geom.Vec{X: -arrowSpeed}}
	o := outlook{view: &f.Grid.View, food: 20, hasShield: true, raised: 20, foes: []ghost{archer}, arrows: []arrow{flies}}
	stands := func(*physics.Body) physics.Keys { return physics.Keys{} }
	hits, waits := stance{raises: true, facing: geom.Vec2{X: 1}}, stance{raises: true, facing: geom.Vec2{X: 1}, waits: true}
	if cost := o.cost(f.Body, stands, hits); cost.harm < 4 {
		t.Error("it thinks that its shield is up while it hits", cost)
	}
	if cost := o.cost(f.Body, stands, waits); cost.sum() > 2 {
		t.Error(cost)
	}
	o.arrows = nil
	if cost := o.cost(f.Body, stands, waits); cost.sum() <= o.cost(f.Body, stands, stance{}).sum() {
		t.Error("it waits behind its shield and nothing comes", cost)
	}
}

// Two zombies in a corner: one of them can always hit the bot while it has its shield down. So it blocks the next blow, but
// then it hits. Before, it stood there for up to 25 seconds, on the server too.
func TestHitsAlsoWhenThatCostsABlow(t *testing.T) {
	f := newField(t)
	zombie := ghost{kind: mobKinds[gamedata.EntityIDs["zombie"]], at: geom.Vec{X: 1.5, Y: 1, Z: 0.5}}
	o := outlook{view: &f.Grid.View, food: 20, hasShield: true, raised: 20, foes: []ghost{zombie, zombie}}
	stands := func(*physics.Body) physics.Keys { return physics.Keys{} }
	for heldBack, isBetter := range map[int]bool{0: false, 30: true} {
		o.heldBack = heldBack
		hits, waits := o.cost(f.Body, stands, stance{}), o.cost(f.Body, stands, stance{raises: true, facing: geom.Vec2{X: 1}, waits: true})
		if hits.sum() < waits.sum() != isBetter {
			t.Errorf("it has held back for %d ticks, and to hit costs %.1f, to wait %.1f", heldBack, hits.sum(), waits.sum())
		}
	}
}

// In live fights it lowered the shield one tick before the arrow was there.
func TestHoldsItsShieldUntilTheArrowIsThere(t *testing.T) {
	f := newField(t)
	stands := func(*physics.Body) physics.Keys { return physics.Keys{} }
	// one that has just gone through the place where the bot is
	past := arrow{at: geom.Vec{X: -0.8, Y: 2, Z: 0.5}, velocity: geom.Vec{X: -arrowSpeed}, age: 3}
	o := outlook{view: &f.Grid.View, food: 20, target: -1, hasShield: true, raised: 9, arrows: []arrow{past}}
	down, up := o.cost(f.Body, stands, stance{}), o.cost(f.Body, stands, stance{raises: true, facing: geom.Vec2{X: 1}})
	if down.harm < 4 || up.harm > 0 {
		t.Error(down, up)
	}
	for range arrivesLater {
		o.arrows[0] = o.arrows[0].next()
	}
	if down = o.cost(f.Body, stands, stance{}); down.harm > 0 {
		t.Error("it waits for an arrow that is long past", down)
	}
	// an archer so near that its arrow needs no whole tick
	archer := ghost{kind: mobKinds[gamedata.EntityIDs["skeleton"]], at: geom.Vec{X: 1.7, Y: 1, Z: 0.5}, shootsIn: 0}
	o.arrows, o.foes = nil, []ghost{archer}
	if down = o.cost(f.Body, stands, stance{}); down.harm < 3 {
		t.Error("it does not see what comes", down)
	}
}

// A creeper beside it in a corner: what it cannot get away from it blocks.
func TestBlocksAnExplosionThatItCannotGetAwayFrom(t *testing.T) {
	f := guarded(t)
	f.Inventory.Slots[bot.FirstRowSlot] = protocol.Stack{}
	f.boxedIn()
	testworld.Fill(f.Grid, geom.Cell{X: 4, Y: 1}, geom.Cell{X: 4, Y: 2}, "stone")
	e := f.mob(20, "creeper", 3.5, 0.5)
	e.Data["swell_dir"] = 1
	up := 0
	for range fuseTicks - 1 {
		if f.run(1); f.holdsShield {
			up++
		} else {
			up = 0
		}
	}
	if looks := geom.Direction(f.Body.Yaw, 0); up <= raisingTicks || looks.X < 0.9 {
		t.Error("its shield is up for", up, "ticks, and it looks to", looks)
	}
}

// It lowers the shield for a blow, and when the fight is over.
func TestHitsWithItsShieldDown(t *testing.T) {
	a := newRing(t, 3, true, true, "skeleton")
	for a.tick < 400 && len(a.mobs) > 0 {
		a.step() // it says when a blow comes with the shield up
	}
	if a.run(5); len(a.mobs) > 0 || a.blocked == 0 || a.holdsShield {
		t.Error(len(a.mobs), a.blocked, a.holdsShield)
	}
}

// The server can refuse the shield. Then it is not up for the bot for ever.
func TestRaisesItAgainWhenTheServerHasTakenItDown(t *testing.T) {
	f, c := guarded(t), &combat{}
	f.Jobs.Give(bot.Order{Skill: "test", Title: "test", Run: func(j *bot.Job) { c = newCombat(j, "test") }})
	f.run(2)
	c.raisedAt = f.Ticks
	f.Ticks += mostRaiseAnswer
	if c.shieldTicks() != mostRaiseAnswer {
		t.Error("the answer may still come")
	}
	if f.Ticks++; c.shieldTicks() != 0 {
		t.Error("the server has never said that it is up")
	}
	c.raisedAt, f.Status.Data["living_entity_flags"] = f.Ticks-50, 3
	if c.shieldTicks() != 50 {
		t.Error("it is up")
	}
	f.Apply(protocol.Cooldown{Group: aShield, Ticks: 100})
	if c.shieldTicks() != 0 {
		t.Error("an axe has hit it")
	}
}

// With a shield it goes for more archers than without.
func TestReckonsWithItsShield(t *testing.T) {
	for hasShield, wins := range map[bool]bool{false: false, true: true} {
		f := newField(t)
		f.has(bot.FirstRowSlot, "iron_sword")
		if hasShield {
			f.has(bot.OffhandSlot, aShield)
		}
		f.Status.Health = 14
		f.mob(20, "skeleton", 8.5, 0.5)
		f.mob(21, "skeleton", 8.5, 3.5)
		if got := chanceOf(f.Bot, threats(f.Bot, 0, nil)); got.wins != wins {
			t.Errorf("shield %v: %+v", hasShield, got)
		}
		f.Apply(protocol.Cooldown{Group: aShield, Ticks: 100})
		if chanceOf(f.Bot, threats(f.Bot, 0, nil)).wins {
			t.Error("an axe has hit the shield")
		}
	}
}

// ---- to have one

func TestTakesItsShieldIntoTheOtherHand(t *testing.T) {
	for name, c := range map[string]struct {
		there, bag string
		takes      bool
	}{"empty hand": {"", aShield, true}, "something else there": {"torch", aShield, true}, "it has one there": {aShield, aShield, false},
		"none": {"", "torch", false}} {
		f := newField(t)
		f.has(20, c.bag)
		if c.there != "" {
			f.has(bot.OffhandSlot, c.there)
		}
		if slot, ok := spareShield(f.Inventory); ok != c.takes || ok && slot != 20 {
			t.Error(name, slot, ok)
		}
		if got := armor(f.Bot) != nil; got != c.takes {
			t.Error(name, "the need is there:", got)
		}
	}
}

// 1 ingot and 6 planks, as soon as it has its iron pickaxe, and before the other tools and the armour.
func TestMakesAShieldAfterTheIronPickaxe(t *testing.T) {
	rich := withItems(settled, itemCounts{"stone_pickaxe": 1, "stone_sword": 1, "stone_axe": 1, "torch": 16, "oak_log": 32, "cobblestone": 64,
		"iron_ingot": 3, "stick": 9, "oak_planks": 30})
	l := newLife(t, rich)
	l.food, l.hasHome, l.hasChest = 99, true, true
	l.wants(nextOf(l.nextGoals()), "craft at my table iron_pickaxe 1")
	l.has = withItems(rich, itemCounts{"iron_pickaxe": 1, "iron_ingot": 9})
	l.wants(nextOf(l.nextGoals()), "craft at my table shield 1")
	l.has["shield"] = 1
	l.wants(nextOf(l.nextGoals()), "craft at my table iron_sword 1")
	l.has = withItems(rich, itemCounts{"iron_pickaxe": 1, "iron_sword": 1, "iron_axe": 1}) // it is worn out
	l.wants(nextOf(l.nextGoals()), "craft at my table shield 1")
}

// BenchmarkFootwork is the dearest tick: two archers that shoot, and a way.
func BenchmarkFootwork(b *testing.B) {
	for _, hasShield := range []bool{false, true} {
		b.Run(fmt.Sprint("shield ", hasShield), func(b *testing.B) {
			view := &testworld.New(5, "stone").View
			kind := mobKinds[gamedata.EntityIDs["skeleton"]]
			o := outlook{view: view, food: 20, target: 0, hasShield: hasShield, foes: []ghost{
				{kind: kind, at: geom.Vec{X: 6.5, Y: 1, Z: 0.5}, shootsIn: 7, isSeen: true},
				{kind: kind, at: geom.Vec{X: 0.5, Y: 1, Z: 7.5}, shootsIn: 9, isSeen: true}}}
			body := physics.New(geom.Vec{X: 0.5, Y: 1, Z: 0.5})
			for b.Loop() {
				_, down := o.bestStep(body, true, stance{}, 1)
				for _, hands := range o.stances(down) {
					o.bestStep(body, false, hands, sidesBehind)
				}
			}
		})
	}
}
