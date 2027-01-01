package skills

import (
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// Something dangerous is where the bot has to go. On the server a creeper stood in its tunnel. The bot ran from it, came
// back the same way, saw it and ran, every five seconds for minutes.

// tunnel of 1 by 2 blocks along x, from one cell to the other.
func (f *field) tunnel(from, to int) {
	testworld.Fill(f.Grid, geom.Cell{X: from - 1, Y: 1, Z: -1}, geom.Cell{X: to + 1, Y: 3, Z: 1}, "stone")
	testworld.Fill(f.Grid, geom.Cell{X: from, Y: 1}, geom.Cell{X: to, Y: 2}, "air")
}

// farBoss is a player who is too far away for the mobs.
func (f *field) farBoss() *bot.Entity { return f.boss(0.5, 70.5) }

// It goes for the creeper at once, and steps back from each explosion.
func TestKillsACreeperInItsWay(t *testing.T) {
	for _, inTunnel := range []bool{true, false} {
		for _, x := range []float64{4.5, 5.2, 6.3, 6.9} {
			f := newField(t)
			if inTunnel {
				f.tunnel(-70, 20)
			}
			f.has(bot.FirstRowSlot, "iron_sword")
			_, toBot, left := f.creepers(300, f.farBoss(), geom.Vec{X: x, Y: 1, Z: 0.5})
			if left > 0 || toBot > 0 || len(f.attacks) < 4 {
				t.Errorf("tunnel %v, %.1f: %d left, %.0f to the bot, %d blows", inTunnel, x, left, toBot, len(f.attacks))
			}
		}
	}
}

// One that only stands there does not come to the bot, so the bot goes to it.
func TestGoesToACreeper(t *testing.T) {
	f := newField(t)
	f.tunnel(-30, 20)
	f.has(bot.FirstRowSlot, "iron_sword")
	f.mob(20, "creeper", 6.5, 0.5)
	for range 60 {
		if f.run(1); len(f.attacks) > 0 {
			return
		}
	}
	t.Error("it did not get to it:", f.Body.Position)
}

// Who is not fit gets away, as long as there is a way out of the reach of the creeper. In a corner it exploded beside the
// bot, which only stood there.
func TestWhenItFightsACreeper(t *testing.T) {
	const iron, wood, nothing = "iron_sword", "wooden_sword", "oak_log"
	for name, c := range map[string]struct {
		item     string
		health   float64
		creepers int
		wall     int // where the tunnel ends behind the bot
		wins     bool
	}{
		"well and with a sword":           {iron, 20, 1, -30, true},
		"a weak sword":                    {wood, 20, 1, -30, true},
		"two of them":                     {iron, 20, 2, -30, true},
		"its blows make room":             {iron, 20, 1, 0, true},
		"nothing to fight with":           {nothing, 20, 1, -30, false},
		"not well":                        {iron, 10, 1, -30, false},
		"just enough to get away":         {nothing, 20, 1, -4, false},
		"nothing to fight with, cornered": {nothing, 20, 1, -3, true},
		"not well, cornered":              {iron, 5, 1, -2, true},
	} {
		f := newField(t)
		f.tunnel(c.wall, 20)
		f.has(bot.FirstRowSlot, c.item)
		f.Status.Health = c.health
		for i := range c.creepers {
			f.mob(20+i, "creeper", 4.5+float64(i), 0.5)
		}
		if got := chanceOf(f.Bot, threats(f.Bot, 0, nil)); got.wins != c.wins || got.wins != (got.why == "") {
			t.Error(name, got)
		}
	}
}

// It stands on a ledge, and the bot finds no way up. It does not wait below for it to come down.
func TestLeavesACreeperToWhichThereIsNoWay(t *testing.T) {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	testworld.Fill(f.Grid, geom.Cell{X: 4, Y: 1}, geom.Cell{X: 4, Y: 3}, "stone")
	e := f.mobAt(20, "creeper", geom.Vec{X: 4.5, Y: 4, Z: 0.5})
	f.run(80)
	if away := f.Body.Position.Distance(e.Position()); away < 10 {
		t.Error("it is still", away, "away")
	}
}

// It presses itself against the other side of a fence, where its body is over the cell of the fence too. The bot found no way
// there, ran, came back to its work and ran again.
func TestHitsACreeperOverAFence(t *testing.T) {
	f := newField(t)
	f.has(bot.FirstRowSlot, "iron_sword")
	testworld.Fill(f.Grid, geom.Cell{X: 2, Y: 1, Z: -70}, geom.Cell{X: 2, Y: 1, Z: 70}, "oak_fence[north=true,south=true]")
	f.mob(20, "creeper", 2.93, 3.5)
	if f.run(40); len(f.attacks) == 0 {
		t.Error("no blow from", f.Body.Position)
	}
}

// It swells already, right beside the bot, which has nowhere to go. A blow throws it out of there.
func TestHitsACreeperThatSwellsBesideIt(t *testing.T) {
	f := newField(t)
	f.tunnel(0, 20)
	f.has(bot.FirstRowSlot, "iron_sword")
	f.mob(20, "creeper", 2.9, 0.5).Data["swell_dir"] = 1
	f.run(10)
	if len(f.attacks) != 1 {
		t.Error(f.attacks, f.Body.Position)
	}
}

// It is after the bot, but the commander stands beside it. It follows the bot away from there and explodes beside nobody.
func TestLeadsACreeperAwayFromTheCommander(t *testing.T) {
	for _, isNear := range []bool{true, false} {
		f := newField(t)
		f.has(bot.FirstRowSlot, "iron_sword")
		if f.boss(0.5, 70.5); isNear {
			f.boss(5.5, 0.5)
		}
		e := f.mob(20, "creeper", 2.9, 0.5)
		e.Data["swell_dir"] = 1
		dangersOf(f.Bot).of(e).isAngryUntil = 1000
		before := f.Body.Position.Distance(e.Position())
		f.run(10)
		away := f.Body.Position.Distance(e.Position()) - before
		if hits := len(f.attacks) > 0; hits == isNear || isNear && away < 1 {
			t.Errorf("commander near %v: %d blows, %.1f farther away", isNear, len(f.attacks), away)
		}
	}
}

// The zombie is nearer, but it takes 3 health and the creeper all. While the bot hit only the zombie, the creeper swelled.
func TestHitsTheCreeperBeforeTheZombieBesideIt(t *testing.T) {
	for _, x := range []float64{3.3, 5.5} { // in reach, and not
		f := newField(t)
		f.has(bot.FirstRowSlot, "iron_sword")
		f.mob(20, "zombie", -1.2, 0.5)
		f.mob(21, "creeper", x, 0.5)
		first := 21
		if x > 4 {
			first = 20
		}
		if f.run(5); len(f.attacks) == 0 || f.attacks[0] != first {
			t.Errorf("%.1f: %v", x, f.attacks)
		}
	}
}

// At the commander it needs room on all sides.
func TestNeedsRoomForACreeperAtTheCommander(t *testing.T) {
	f := newField(t)
	f.tunnel(-30, 20)
	f.has(bot.FirstRowSlot, "iron_sword")
	f.boss(8.5, 0.5)
	f.mob(20, "creeper", 4.5, 0.5)
	if got := chanceOf(f.Bot, threats(f.Bot, 0, nil)); got.wins {
		t.Error(got)
	}
}

// along is a trip in the tunnel past what stands at 4.5. Each time that the bot has run, between is called.
func (f *field) along(skill string, ticks int, between func(flights int)) (out *bot.Outcome, flights int) {
	f.Jobs.Give(bot.Order{Skill: skill, Title: skill, Run: func(j *bot.Job) { (&Trip{Goals: []geom.Cell{{X: 38, Y: 1}}}).Go(j) }})
	seen := 0
	for range ticks {
		f.tick()
		for _, o := range f.Jobs.History()[seen:] {
			if seen++; o.Skill == skill {
				return &o, flights
			}
			if o.Skill == "defend" {
				flights++
				between(flights)
			}
		}
	}
	return nil, flights
}

// What the bot does on its own can wait, so it soon does something else. An order of the player is worth more.
func TestGivesUpAWayOffWhichItIsDrivenEachTime(t *testing.T) {
	for skill, most := range map[string]int{liveAlone: 3, "trip": 8} {
		f := newField(t)
		f.tunnel(-60, 40)
		f.mob(20, "creeper", 9.5, 0.5)
		out, flights := f.along(skill, 3000, func(int) {})
		if out == nil || out.Reason != routine.Danger || flights != most {
			t.Errorf("%s: %+v after %d flights", skill, out, flights)
		}
	}
}

// The mob goes away before the bot, which so gets nearer to its goal each time.
func TestGoesOnWhenItGetsNearerEachTime(t *testing.T) {
	for _, far := range []float64{3, 0.7} { // also with many small steps
		f := newField(t)
		f.tunnel(-60, 40)
		e := f.mob(20, "creeper", 9.5, 0.5)
		out, flights := f.along(liveAlone, 4000, func(flights int) {
			if flights == 6 {
				f.Apply(protocol.RemoveEntities{Entities: []int{20}})
			} else {
				f.put(e, e.Position().Offset(far, 0, 0))
			}
		})
		if out == nil || out.Reason != "" || flights != 6 {
			t.Errorf("%.1f: %+v after %d flights", far, out, flights)
		}
	}
}

// One zombie after the other stands at the same place, and the bot kills each of them there. That is no reason to give up.
func TestFightsThatItWinsDoNotDriveItOff(t *testing.T) {
	f := newField(t)
	f.tunnel(-60, 40)
	f.has(bot.FirstRowSlot, "iron_sword")
	out, fights, isThere := (*bot.Outcome)(nil), 0, false
	f.Jobs.Give(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) { (&Trip{Goals: []geom.Cell{{X: 38, Y: 1}}}).Go(j) }})
	for seen := 0; f.Ticks < 4000 && out == nil; {
		if !isThere && fights < 5 && f.Body.Position.X > 2 {
			f.mob(20+fights, "zombie", 4.5, 0.5)
			isThere = true
		}
		blows := len(f.attacks)
		f.tick()
		if isThere && len(f.attacks) > blows {
			f.Apply(protocol.RemoveEntities{Entities: []int{20 + fights}})
			fights, isThere = fights+1, false
			f.Body.Position.X = -4 // as after many steps back
		}
		for _, o := range f.Jobs.History()[seen:] {
			if seen++; o.Skill == liveAlone {
				out = &o
			}
		}
	}
	if out == nil || out.Reason != "" || fights != 5 {
		t.Errorf("%+v after %d fights", out, fights)
	}
}

// Living alone it ran twice from a creeper, killed it, and the first flight from the next one was the third. So it gave up
// a way that was free. Here it gets well after two flights from each. Only a kill begins to count again, not each mob that is gone.
func TestCountsFromTheBeginningAfterAKill(t *testing.T) {
	health := slices.Index(gamedata.EntityFields[gamedata.EntityIDs["creeper"]], "health")
	for _, kills := range []bool{true, false} {
		f := newField(t)
		f.tunnel(-60, 40)
		f.has(bot.FirstRowSlot, "iron_sword")
		f.mob(20, "creeper", 9.5, 0.5)
		out, gone, flights := (*bot.Outcome)(nil), 0, 0
		f.Status.Health = wellHealth
		f.Jobs.Give(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) { (&Trip{Goals: []geom.Cell{{X: 38, Y: 1}}}).Go(j) }})
		for seen := 0; f.Ticks < 6000 && out == nil; {
			blows := len(f.attacks)
			if f.tick(); len(f.attacks) > blows {
				if kills {
					f.Apply(protocol.SetEntityData{Entity: 20 + gone, Fields: []protocol.Field{{Index: health, Value: 0.0}}})
				}
				f.Apply(protocol.RemoveEntities{Entities: []int{20 + gone}})
				if gone++; gone < 3 {
					f.mob(20+gone, "creeper", 9.5, 0.5)
				}
				f.Status.Health, flights = wellHealth, 0 // the fight becomes the first flight from the next one
			}
			for _, o := range f.Jobs.History()[seen:] {
				if seen++; o.Skill == liveAlone {
					out = &o
				} else if flights++; flights == 2 {
					f.Status.Health = 20
				}
			}
		}
		if kills && (out == nil || out.Reason != "" || gone != 3) ||
			!kills && (out == nil || out.Reason != routine.Danger || gone != 1) {
			t.Errorf("kills %v: %+v after %d creepers", kills, out, gone)
		}
	}
}

func TestLogSaysWhatDrivesItOff(t *testing.T) {
	entries := openLog(t)
	f := newField(t)
	f.tunnel(-60, 40)
	f.mob(20, "creeper", 9.5, 0.5)
	f.along(liveAlone, 3000, func(int) {})
	all := entries()
	if driven := ofKind(all, "driven_off"); len(driven) != 3 || !strings.Contains(driven[2].Why, "<") {
		t.Errorf("%+v", driven)
	}
	reasons := map[string]bool{}
	for _, e := range ofKind(all, "fight") {
		reasons[e.Chance] = true
	}
	if why := "for a creeper it needs a weapon and health, and it can still get away"; !reasons[why] {
		t.Error("not there:", why, reasons)
	}
}

// A creeper had driven it down a shaft. Then it went on towards the step that it had been at, 10 blocks above it, and that led
// over an edge into lava. It got out and did the same again, until it was dead.
func TestDoesNotGoOnWithAStepFromWhichItWasDriven(t *testing.T) {
	for _, c := range []struct {
		name string
		to   geom.Vec // from the ledge on which it walks
		lava [2]geom.Cell
		off  bool
	}{
		{"far below", geom.Vec{Y: -10}, [2]geom.Cell{{X: 1, Y: -11, Z: -1}, {X: 4, Y: -11, Z: 1}}, true},
		{"beside it", geom.Vec{Z: 2}, [2]geom.Cell{{X: -3, Y: -1, Z: 1}, {X: 6, Y: -1, Z: 1}}, true},
		{"still there", geom.Vec{}, [2]geom.Cell{{X: -3, Y: -1, Z: 1}, {X: 6, Y: -1, Z: 1}}, false},
	} {
		start := cellAt(-10, 11, 0)
		world := testworld.Flat()
		fill(world, -12, 10, 0, 12, 10, 0, "stone") // a ledge one block wide
		fill(world, -12, 10, 2, 12, 10, 2, "stone")
		y := onLot(t, world, start, nil)
		flights, isInDanger, inLava := 0, false, 0
		y.Alarm("danger", 1, func(*bot.Bot) *bot.Order {
			if !isInDanger {
				return nil
			}
			isInDanger = false
			return &bot.Order{Title: "run", Run: func(*bot.Job) {
				flights++
				here := feetOf(y.Bot)
				fill(y.Grid, here.X+c.lava[0].X, here.Y+c.lava[0].Y, here.Z+c.lava[0].Z, here.X+c.lava[1].X, here.Y+c.lava[1].Y,
					here.Z+c.lava[1].Z, "lava")
				y.Body.Position = middle(here).Add(c.to)
			}}
		})
		y.Jobs.Give(bot.Order{Skill: "test", Title: "test", Run: func(j *bot.Job) { (&Trip{Goals: []geom.Cell{cellAt(10, 11, 0)}}).Go(j) }})
		y.ticks(25)
		isInDanger = true
		for range 200 {
			y.ticks(1)
			if strings.Contains(y.Grid.At(feetOf(y.Bot)).Name, "lava") {
				inLava++
			}
		}
		y.wants(c.name+": flights", flights, 1)
		y.wants(c.name+": ticks in the lava", inLava, 0)
		if !c.off {
			y.wants(c.name+": is there", standsOn(y.Bot).cell, cellAt(10, 11, 0))
		}
	}
}
