package skills

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// duel is a fight as on a server: monsters with a body that walks, falls, jumps up a step and flies when it is hit, in any
// world. The numbers of a blow are those of 101 recorded ones on creepers: 0.4 blocks a tick, 0.7 out of a sprint, and as
// fast upwards. That makes 2 to 3 blocks, or 3.5 to 4.5. The bot hears of a place every third tick, as from a server.
type duel struct {
	*field
	random   *rand.Rand
	mobs     []*rival
	arrows   []arrow
	arm      weapon
	blowAt   int // tick of the last blow
	hurtAt   int
	tick     int
	struck   int  // of its blows, those that the server knows of: each needs a tick to get there
	sprints  bool // when it gave the next ones
	loss     float64
	explodes int
}

// rival is one monster.
type rival struct {
	*bot.Entity
	kind   *mobKind
	body   physics.Body
	health float64
	swell  int
	hitAt  int
	waits  int // ticks until it can hit or shoot
	way    []geom.Cell
	isGone bool

	crossbow *crossbow
}

// newDuel: the bot works in that cell, and comes back to it after each flight.
func newDuel(t *testing.T, world *grid.Grid, cell geom.Cell, item string, random *rand.Rand) *duel {
	d := &duel{field: fieldAt(t, world, cell), random: random, blowAt: -100, hurtAt: -100}
	d.arm = weapon{"", fistDamage, 5}
	if item != "" {
		d.has(bot.FirstRowSlot, item)
		d.arm = bestWeapon(itemsCarried(d.Bot))
	}
	d.Jobs.Give(bot.Order{Skill: "work", Title: "work", Run: func(j *bot.Job) {
		for {
			routine.Try(func() { (&Trip{Goals: []geom.Cell{cell}}).Go(j) })
			j.Tick()
		}
	}})
	return d
}

func (d *duel) add(name string, at geom.Vec) *rival {
	e := d.mobAt(20+len(d.mobs), name, at)
	m := &rival{Entity: e, kind: mobKinds[e.Type], body: physics.New(at), hitAt: -100, waits: 20 + d.random.IntN(20)}
	m.health, m.body.Attributes.MovementSpeed = m.kind.health, m.kind.speed*m.kind.speed
	m.crossbow = armed(e)
	d.mobs = append(d.mobs, m)
	return m
}

func (d *duel) isOver() bool {
	return d.Status.Health <= 0 || !slices.ContainsFunc(d.mobs, func(m *rival) bool { return !m.isGone })
}

// next is one tick of the bot and then of the others.
func (d *duel) next() {
	coming, sprints := d.attacks[d.struck:], d.sprints
	d.struck, d.sprints = len(d.attacks), d.Body.IsSprinting
	d.run(1)
	d.tick++
	for _, id := range coming {
		if m := d.mobs[id-20]; !m.isGone {
			d.strikes(m, sprints)
		}
		d.blowAt = d.tick
	}
	d.fly()
	for _, m := range d.mobs {
		if !m.isGone {
			d.turnOf(m)
		}
	}
}

// strikes as the official server counts it. [Player.attack, LivingEntity.knockback]
func (d *duel) strikes(m *rival, sprints bool) {
	part := min(1, (float64(d.tick-d.blowAt)+0.5)/float64(d.arm.ticks))
	if d.tick-m.hitAt < mobCooldown {
		return
	}
	m.hitAt = d.tick
	m.health -= d.arm.damage * (0.2 + 0.8*part*part)
	m.Data["health"] = m.health
	if m.health <= 0 {
		d.leaves(m)
		return
	}
	throw(&m.body, d.Body.Position, 0.4)
	if sprints && part > 0.9 {
		throw(&m.body, d.Body.Position, 0.5)
	}
}

func throw(body *physics.Body, from geom.Vec, by float64) {
	away := geom.Vec2{X: body.Position.X - from.X, Z: body.Position.Z - from.Z}.Normalized()
	v := &body.Velocity
	v.X, v.Z = v.X/2+away.X*by, v.Z/2+away.Z*by
	if body.OnGround {
		v.Y = min(0.4, v.Y/2+by)
	}
}

func (d *duel) leaves(m *rival) {
	m.isGone = true
	d.Apply(protocol.RemoveEntities{Entities: []int{m.ID}})
}

func (d *duel) hurt(damage float64, from geom.Vec) {
	d.loss += damage
	d.hurtAt = d.tick
	d.Status.Health -= damage
	throw(&d.Body, from, 0.4)
}

// sight is how far it sees somebody. [Attributes.FOLLOW_RANGE]
func (k *mobKind) sight() float64 {
	if k.followsFar {
		return 35
	}
	return 16
}

// turnOf a monster.
func (d *duel) turnOf(m *rival) {
	at, view := m.body.Position, &d.Grid.View
	distance := at.Distance(d.Body.Position)
	seesBot := sees(view, d.Body.Eyes(), at, m.kind)
	stands := distance > m.kind.sight()
	switch {
	case m.kind.explodes:
		// [SwellGoal, Creeper.tick] Who is out of its sight is safe too.
		if isSwelling(m.Entity) {
			m.Data["swell_dir"] = -1
			if distance <= swellEnds && seesBot {
				m.Data["swell_dir"] = 1
			}
		} else if distance < swellFrom {
			m.Data["swell_dir"] = 1
		}
		if isSwelling(m.Entity) {
			stands = true
			m.swell++
		} else {
			m.swell = max(0, m.swell-1)
		}
		if m.swell >= fuseTicks {
			d.explodesAt(at)
			d.leaves(m)
			return
		}
	case m.crossbow != nil:
		canShoot := seesBot && distance < 15
		stands = stands || canShoot
		if m.waits--; m.waits <= 0 && m.crossbow.next(canShoot, d.random) {
			d.shoots(m)
		}
	case m.kind.shoots:
		canShoot := seesBot && distance < 15
		stands = stands || canShoot
		m.Data["living_entity_flags"] = 0
		if m.waits--; canShoot && m.waits <= drawTicks {
			m.Data["living_entity_flags"] = usesItem
		}
		if canShoot && m.waits <= 0 {
			m.waits = shotTicks
			d.shoots(m)
		}
	default:
		gap := max(math.Abs(at.X-d.Body.Position.X), math.Abs(at.Z-d.Body.Position.Z)) - m.kind.width/2 - geom.PlayerRadius
		if m.waits--; m.waits <= 0 && gap < clawReach && math.Abs(at.Y-d.Body.Position.Y) < 1.5 {
			m.waits = mobAttackTicks
			if d.tick-d.hurtAt >= mobCooldown {
				d.hurt(m.kind.damage, at)
			}
		}
	}
	m.body.Tick(view, d.keysOf(m, stands))
	if d.tick%3 == m.ID%3 {
		d.put(m.Entity, m.body.Position)
	}
}

// keysOf a monster that goes for the bot, along a way that it looks for again and again.
func (d *duel) keysOf(m *rival, stands bool) (keys physics.Keys) {
	if stands {
		return keys
	}
	view := &d.Grid.View
	if (d.tick+m.ID)%10 == 0 {
		start, ok := view.StandingOn(m.body.Box())
		if here := standsOn(d.Bot); ok && here.found {
			m.way = path.Find(d.t.Context(), view, path.Query{Start: start, Goals: []geom.Cell{here.cell}, MaxCells: comingCells,
				Price: asAnAnimal, Forbids: because(noAnimalOpens), For: "a monster"}).Way
		}
	}
	to := d.Body.Position
	for len(m.way) > 1 && math.Hypot(middle(m.way[0]).X-m.body.Position.X, middle(m.way[0]).Z-m.body.Position.Z) < 0.5 {
		m.way = m.way[1:]
	}
	if len(m.way) > 1 {
		to = middle(m.way[0])
	}
	keys.Direction = geom.Vec2{X: to.X - m.body.Position.X, Z: to.Z - m.body.Position.Z}.Normalized()
	keys.Jump = m.body.HitsWall && to.Y > m.body.Position.Y+path.StepHeight
	return keys
}

// explodesAt as the official one counts it: half of the body behind a wall is half of the harm. [ServerExplosion]
func (d *duel) explodesAt(at geom.Vec) {
	d.explodes++
	distance, box, open, rays := at.Distance(d.Body.Position), d.Body.Box(), 0.0, 0.0
	if distance >= explosionEnds {
		return
	}
	for _, x := range []float64{0, 0.5, 1} {
		for _, y := range []float64{0, 0.33, 0.67, 1} {
			for _, z := range []float64{0, 0.5, 1} {
				from := geom.Vec{X: box.MinX + x*0.6, Y: box.MinY + y*(box.MaxY-box.MinY), Z: box.MinZ + z*0.6}
				rays++
				if _, hits := d.Grid.View.Ray(from, at.Offset(0, 0.06, 0).Sub(from), 1, true); !hits {
					open++
				}
			}
		}
	}
	part := (1 - distance/explosionEnds) * open / rays
	if part > 0 {
		d.hurt(math.Floor((part*part+part)/2*7*explosionEnds+1), at)
	}
}

func (d *duel) shoots(m *rival) {
	at := m.body.Position.Offset(0, 1.64, 0)
	way := d.Body.Position.Offset(0, 0.6, 0).Sub(at)
	way = way.Offset(0, math.Hypot(way.X, way.Z)*0.2, 0).Normalized()
	wide := func() float64 { return d.random.NormFloat64() * 0.0172275 * 6 } // [Projectile.shoot] on normal
	shot := arrow{id: 100 + d.tick*10 + m.ID%10, at: at, velocity: way.Offset(wide(), wide(), wide()).Mul(arrowSpeed)}
	d.arrows = append(d.arrows, shot)
	d.Apply(protocol.AddEntity{Entity: shot.id, Type: gamedata.EntityIDs["arrow"], Position: shot.at, Velocity: shot.velocity})
}

func (d *duel) fly() {
	d.arrows = slices.DeleteFunc(d.arrows, func(a arrow) bool {
		_, isOver := d.Grid.View.Ray(a.at, a.velocity, 1, true)
		if isHit := a.hitsNow(d.Body.Box(), 0); isHit {
			if isOver = true; d.tick-d.hurtAt >= mobCooldown {
				d.hurt(4, a.at)
			}
		}
		if isOver || a.age > mostFlight {
			d.Apply(protocol.RemoveEntities{Entities: []int{a.id}})
			return true
		}
		return false
	})
	for i := range d.arrows {
		d.arrows[i] = d.arrows[i].next()
	}
}

// fights in so many worlds of a kind. The bot works at its place and comes back to it, until all others are dead or the
// ticks are over.
func fights(t *testing.T, place, item string, health float64, worlds, ticks int, mobs ...string) (lost float64, killed, blows int) {
	for world := range worlds {
		random := rand.New(rand.NewPCG(uint64(world), 11))
		in, here, from := arenas[place](random)
		d := newDuel(t, in, here, item, random)
		d.Status.Health = health
		for _, name := range mobs {
			distance := 7 + 3*random.Float64()
			if mobKinds[gamedata.EntityIDs[name]].shoots {
				distance += 4
			}
			d.add(name, from(distance))
		}
		for d.tick < ticks && !d.isOver() {
			d.next()
		}
		lost, blows = lost+d.loss, blows+len(d.attacks)
		for _, m := range d.mobs {
			if m.health <= 0 {
				killed++
			}
		}
	}
	return lost, killed, blows
}

// It goes for the creeper, hits it as soon as it can, and steps back while the blow throws it away. So it
// needs no room behind it. Before, it ran twice first, and lost 7 health in each tunnel.
func TestKillsACreeperAnywhere(t *testing.T) {
	const worlds = 12
	for _, place := range []string{"open", "walls", "tunnel", "dead end", "bend", "slope", "bridge"} {
		if lost, killed, _ := fights(t, place, "stone_sword", 20, worlds, 300, "creeper"); lost > worlds/4 || killed < worlds-1 {
			t.Errorf("%s: %d killed in %d worlds, %.0f health lost", place, killed, worlds, lost)
		}
	}
}

func TestKillsACreeperWithAnother(t *testing.T) {
	const worlds = 12
	for _, mobs := range [][]string{{"creeper", "creeper"}, {"creeper", "zombie"}} {
		if lost, killed, _ := fights(t, "walls", "stone_sword", 20, worlds, 400, mobs...); lost > worlds || killed < 2*worlds-2 {
			t.Errorf("%v: %d killed in %d worlds, %.0f health lost", mobs, killed, worlds, lost)
		}
	}
}

// Without a shield that costs a bolt or so.
func TestKillsAPillager(t *testing.T) {
	const worlds = 8
	for _, place := range []string{"walls", "bend", "slope"} {
		if lost, killed, _ := fights(t, place, "iron_sword", 20, worlds, 400, "pillager"); lost > 5*worlds || killed < worlds-1 {
			t.Errorf("%s: %d killed in %d worlds, %.0f health lost", place, killed, worlds, lost)
		}
	}
}

// With nothing in its hand or little health it keeps away.
func TestRunsFromACreeperWhenItIsNotFit(t *testing.T) {
	for item, health := range map[string]float64{"": 20, "iron_sword": 8} {
		if lost, killed, blows := fights(t, "open", item, health, 5, 400, "creeper"); lost > 0 || killed > 0 || blows > 0 {
			t.Errorf("%q: %.0f health lost, %d killed, %d blows", item, lost, killed, blows)
		}
	}
}

// ---- where

// arena is a place for a duel: the world, where the bot is, and where somebody can come from.
type arena func(random *rand.Rand) (world *grid.Grid, here geom.Cell, from func(distance float64) geom.Vec)

func around360(random *rand.Rand, y float64) func(float64) geom.Vec {
	return func(distance float64) geom.Vec {
		angle := random.Float64() * 2 * math.Pi
		return geom.Vec{X: math.Floor(distance*math.Cos(angle)) + 0.5, Y: y, Z: math.Floor(distance*math.Sin(angle)) + 0.5}
	}
}

var arenas = map[string]arena{
	"open": func(random *rand.Rand) (*grid.Grid, geom.Cell, func(float64) geom.Vec) {
		return testworld.New(4, "stone"), geom.Cell{Y: 1}, around360(random, 1)
	},
	// like a cave or a wood
	"walls": func(random *rand.Rand) (*grid.Grid, geom.Cell, func(float64) geom.Vec) {
		world := testworld.New(4, "stone")
		for range 150 {
			at := geom.Cell{X: random.IntN(48) - 24, Y: 1, Z: random.IntN(48) - 24}
			testworld.Fill(world, at, at.Offset(random.IntN(3), 1+random.IntN(3), random.IntN(3)), "stone")
		}
		testworld.Fill(world, geom.Cell{X: -1, Y: 1, Z: -1}, geom.Cell{X: 1, Y: 4, Z: 1}, "air")
		from := around360(random, 1)
		return world, geom.Cell{Y: 1}, func(distance float64) (at geom.Vec) {
			for range 1000 {
				if at = from(distance); world.IsFree(geom.BodyBox(at, 1.95, 0.3)) {
					break
				}
			}
			return at
		}
	},
	// one block wide
	"tunnel": func(random *rand.Rand) (*grid.Grid, geom.Cell, func(float64) geom.Vec) {
		world := testworld.New(4, "stone")
		testworld.Fill(world, geom.Cell{X: -40, Y: 1, Z: -8}, geom.Cell{X: 40, Y: 4, Z: 8}, "stone")
		testworld.Fill(world, geom.Cell{X: -6 - random.IntN(24), Y: 1}, geom.Cell{X: 30, Y: 2}, "air")
		return world, geom.Cell{Y: 1}, func(distance float64) geom.Vec { return geom.Vec{X: math.Floor(distance) + 0.5, Y: 1, Z: 0.5} }
	},
	// with 0 to 4 blocks behind the bot
	"dead end": func(random *rand.Rand) (*grid.Grid, geom.Cell, func(float64) geom.Vec) {
		world := testworld.New(4, "stone")
		testworld.Fill(world, geom.Cell{X: -40, Y: 1, Z: -8}, geom.Cell{X: 40, Y: 4, Z: 8}, "stone")
		testworld.Fill(world, geom.Cell{X: -random.IntN(5), Y: 1}, geom.Cell{X: 30, Y: 2}, "air")
		return world, geom.Cell{Y: 1}, func(distance float64) geom.Vec { return geom.Vec{X: math.Floor(distance) + 0.5, Y: 1, Z: 0.5} }
	},
	// with a bend 2 to 6 blocks behind the bot
	"bend": func(random *rand.Rand) (*grid.Grid, geom.Cell, func(float64) geom.Vec) {
		world := testworld.New(4, "stone")
		testworld.Fill(world, geom.Cell{X: -40, Y: 1, Z: -30}, geom.Cell{X: 40, Y: 4, Z: 30}, "stone")
		x := -2 - random.IntN(5)
		testworld.Fill(world, geom.Cell{X: x, Y: 1}, geom.Cell{X: 30, Y: 2}, "air")
		testworld.Fill(world, geom.Cell{X: x, Y: 1}, geom.Cell{X: x, Y: 2, Z: 20}, "air")
		return world, geom.Cell{Y: 1}, func(distance float64) geom.Vec { return geom.Vec{X: math.Floor(distance) + 0.5, Y: 1, Z: 0.5} }
	},
	// a hillside, one block up every two to four
	"slope": func(random *rand.Rand) (*grid.Grid, geom.Cell, func(float64) geom.Vec) {
		world, heights, y := testworld.New(4, "stone"), map[int]int{}, 0
		for x, next := -40, 0; x <= 40; x++ {
			if next--; next <= 0 {
				y, next = y+1, 2+random.IntN(3)
			}
			heights[x] = y
			testworld.Fill(world, geom.Cell{X: x, Y: 1, Z: -40}, geom.Cell{X: x, Y: y, Z: 40}, "stone")
		}
		from := around360(random, 0)
		return world, geom.Cell{Y: heights[0] + 1}, func(distance float64) geom.Vec {
			at := from(distance)
			at.Y = float64(heights[int(math.Floor(at.X))] + 1)
			return at
		}
	},
	// one block wide over an abyss
	"bridge": func(random *rand.Rand) (*grid.Grid, geom.Cell, func(float64) geom.Vec) {
		world := testworld.New(4, "stone")
		testworld.Fill(world, geom.Cell{X: -10 - random.IntN(20), Y: 20}, geom.Cell{X: 30, Y: 20}, "stone")
		return world, geom.Cell{Y: 21}, func(distance float64) geom.Vec { return geom.Vec{X: math.Floor(distance) + 0.5, Y: 21, Z: 0.5} }
	},
	// uneven ground with holes and ledges up to four blocks high, which not everybody gets over
	"rough": func(random *rand.Rand) (*grid.Grid, geom.Cell, func(float64) geom.Vec) {
		world := testworld.New(4, "stone")
		testworld.Fill(world, geom.Cell{X: -40, Y: 1, Z: -40}, geom.Cell{X: 40, Y: 4, Z: 40}, "stone")
		for range 260 {
			at := geom.Cell{X: random.IntN(56) - 28, Y: 1 + random.IntN(4), Z: random.IntN(56) - 28}
			testworld.Fill(world, at, geom.Cell{X: at.X + random.IntN(5), Y: 6, Z: at.Z + random.IntN(5)}, "air")
		}
		top := func(x, z int) int {
			y := 5
			for ; world.At(geom.Cell{X: x, Y: y - 1, Z: z}).Name == "air"; y-- {
			}
			return y
		}
		from := around360(random, 0)
		return world, geom.Cell{Y: top(0, 0)}, func(distance float64) geom.Vec {
			at := from(distance)
			at.Y = float64(top(int(math.Floor(at.X)), int(math.Floor(at.Z))))
			return at
		}
	},
}
