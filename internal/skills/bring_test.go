package skills

import (
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

func TestWhatCanBeBrought(t *testing.T) {
	y := newYard(t, testworld.Flat(), home0, boss0)
	for words, want := range map[string]string{
		"logs": "logs", "log": "logs", "oak logs": "oak_log", "oak log": "oak_log", "dark oak logs": "dark_oak_log",
		"minecraft:birch_log": "birch_log", "stripped oak log": "", "oak wood": "", "chairs": "", "oak planks": "",
		"poppy": "poppy", "flint": "flint", "wheat seeds": "wheat_seeds", "glass": "", "chest": "",
	} {
		what, ok := whatToBring(y.Bot, strings.Fields(words))
		if ok != (want != "") || ok && what != want {
			t.Errorf("%s: %q %v", words, what, ok)
		}
	}
	for _, line := range []string{"bring", "bring logs", "bring 0 logs", "bring 641 logs", "bring ٣ logs", "bring -2 logs"} {
		y.said = nil
		y.Obey(line)
		for range 60 {
			y.tick()
		}
		if len(y.said) != 1 || !strings.HasPrefix(y.said[0], "bring how many of what? From 1 to 640") {
			t.Error(line, y.said)
		}
	}
}

// What the server says when things lie together, as in ItemEntity.tryToMerge: one of them is gone and the other grows.
func TestDeliveryKnowsWhereThingsAre(t *testing.T) {
	setup := func(count int) (*yard, *delivery, []*thing) {
		y := newYard(t, testworld.Flat(), home0, at(-9.5, 1, 0.5))
		d := &delivery{given: count}
		d.begin(y.Bot)
		d.hands = func() []geom.Vec { return []geom.Vec{handOf(y.Body.Eyes())} }
		var things []*thing
		for range count {
			things = append(things, y.drop(protocol.Stack{Item: protocol.ItemNamed("oak_log"), Count: 1}, handOf(y.Body.Eyes()), 9999))
		}
		d.hands = nil
		return y, d, things
	}
	grows := func(y *yard, one *thing, size int) {
		y.Apply(protocol.SetEntityData{Entity: one.id, Fields: []protocol.Field{{Index: itemField,
			Value: protocol.Stack{Item: one.stack.Item, Count: size}}}})
	}
	takes := func(y *yard, one *thing, who int) {
		y.Apply(protocol.TakeItemEntity{Entity: one.id, Taker: who, Count: 1}, protocol.RemoveEntities{Entities: []int{one.id}})
	}
	y, d, things := setup(3)
	y.Apply(protocol.RemoveEntities{Entities: []int{things[0].id, things[1].id}})
	if !d.isOnItsWay(y.Ticks) {
		t.Error("they can be in another stack in a moment")
	}
	grows(y, things[2], 3)
	takes(y, things[2], bossID)
	if d.arrived != 3 || len(d.problems("logs")) > 0 {
		t.Errorf("joined: %+v", d)
	}
	y, d, things = setup(3)
	takes(y, things[0], y.ID)
	y.Apply(protocol.RemoveEntities{Entities: []int{things[1].id}})
	for range mostGap + 2 {
		y.tick()
	}
	said := strings.Join(d.problems("logs"), "; ")
	for _, want := range []string{"1 logs did not get to you, they lie at", "I have picked up 1 logs again",
		"1 logs may not have got to you, I do not know where they are"} {
		if !strings.Contains(said, want) {
			t.Errorf("%q does not say %q", said, want)
		}
	}
	// They come together and are taken in the same tick: the server does not say that the stack has grown.
	y, d, things = setup(3)
	y.Apply(protocol.RemoveEntities{Entities: []int{things[0].id, things[1].id}},
		protocol.TakeItemEntity{Entity: things[2].id, Taker: bossID, Count: 3}, protocol.RemoveEntities{Entities: []int{things[2].id}})
	if d.arrived != 3 || len(d.problems("logs")) > 0 {
		t.Errorf("joined and taken at once: %+v", d)
	}
	// A stack of somebody else, far away, that grows at the same time.
	y, d, things = setup(1)
	other := y.dropLog("oak_log", at(20.5, 1, 0.5))
	y.Apply(protocol.RemoveEntities{Entities: []int{things[0].id}})
	grows(y, other, 2)
	if len(d.stillLying()) > 0 || d.notFound() != 1 {
		t.Errorf("another stack: %+v", d)
	}
	// Something that another player throws is not from the bot.
	y.dropLog("oak_log", handOf(y.Body.Eyes()))
	if len(d.lying) > 0 {
		t.Error("the bot has not thrown that")
	}
}

func TestSaysWhatDidNotArrive(t *testing.T) {
	y := newYard(t, testworld.Flat(), home0, boss0)
	y.has(20, "oak_log", 9)
	y.throws = func(number int) (geom.Vec, bool) { return at(-3.5, 1, 9.5), number == 2 }
	y.wants(y.orders("bring 5 logs", 3000), routine.Refused, "1 logs did not get to you, they lie at")
	if y.got != 4 || y.held() != 4 {
		t.Error(y)
	}
}

func TestSaysWhatTheServerMayNotHaveThrown(t *testing.T) {
	y := newYard(t, testworld.Flat(), home0, boss0)
	y.has(20, "oak_log", 9)
	y.refuses = func() bool { return y.thrown >= 3 }
	y.wants(y.orders("bring 5 logs", 3000), routine.Refused, "2 logs may be missing, I am not sure that I have thrown them")
	if y.got != 3 {
		t.Error("never more, never again", y)
	}
}

func TestHandsOverManyFromSomeSlots(t *testing.T) {
	y := newYard(t, testworld.Flat(), home0, boss0)
	y.has(20, "oak_log", 30)
	y.has(38, "birch_log", 30)
	y.wants(y.orders("bring 50 logs", 5000), "")
	if y.got != 50 || y.held() != 10 {
		t.Error(y)
	}
}

func TestStepsBackBeforeItThrows(t *testing.T) {
	y := newYard(t, testworld.Flat(), home0, at(1.2, 1, 0.5))
	y.has(20, "oak_log", 3)
	y.wants(y.orders("bring 3 logs", 3000), "")
	if distance := y.Body.Position.Distance(at(1.2, 1, 0.5)); distance < tooNearToThrow || y.got != 3 {
		t.Error(distance, y)
	}
}

func TestWaitsForTheCommander(t *testing.T) {
	for _, comesBack := range []bool{true, false} {
		y := newYard(t, trees2([2]int{8, 5}), home0, boss0)
		y.Obey("bring 2 logs")
		y.until(func() bool { return len(y.cut) == 1 }, 9000)
		y.bossLeaves()
		y.until(func() bool { return y.held() == 2 }, 5000)
		if comesBack {
			for range 300 {
				y.tick()
			}
			y.bossComes(at(-12.5, 1, -6.5))
			y.wants(y.ends(0, "bring 2 logs", 5000), "")
			continue
		}
		y.wants(y.ends(0, "bring 2 logs", 9000), routine.NotFound, "I have 2 logs but cannot see Boss")
		if y.Body.Position.Distance(boss0) > 2 {
			t.Error("it waits where they were", y.Body.Position)
		}
	}
}

func TestGivesOnlyTheRestWhenItStartsAgain(t *testing.T) {
	y := newYard(t, testworld.Flat(), home0, boss0)
	y.has(20, "oak_log", 40)
	order := Bring("logs", 20)
	y.Jobs.Give(order)
	y.until(func() bool { return y.thrown == 8 }, 2000)
	y.Obey("stop") // as a death or a new connection does
	for range 60 {
		y.tick()
	}
	y.Jobs.Give(order)
	y.until(func() bool { return y.got == 20 }, 3000)
	for range 200 {
		y.tick()
	}
	if y.got != 20 {
		t.Error(y)
	}
}

func TestWhereThrownThingsLand(t *testing.T) {
	eyes, target := at(0.5, 1+eyeLevel, 0.5), at(3.5, 1, 0.5)
	flat := testworld.Flat()
	if !throwComesTo(&flat.View, eyes, target) {
		t.Error("on flat ground")
	}
	wall := testworld.Flat()
	box(wall, 2, 1, -1, 2, 3, 1, "stone")
	hole := testworld.Flat()
	box(hole, 2, 0, -2, 5, 0, 3, "air")
	testworld.Put(hole, geom.Cell{X: 3}, "stone")
	for name, view := range map[string]bool{"wall": throwComesTo(&wall.View, eyes, target), "hole": throwComesTo(&hole.View, eyes, target)} {
		if view {
			t.Error(name)
		}
	}
}

// ---- out of the leaves

func (y *yard) comesOut(to geom.Vec) bot.Outcome {
	before := len(y.Jobs.History())
	y.Jobs.Give(bot.Order{Skill: "walk", Title: "walk", Run: func(j *bot.Job) {
		cell, _ := path.CellBelow(&y.Grid.View, to)
		(&Trip{Goals: []geom.Cell{cell}}).Go(j)
	}})
	return y.ends(before, "walk", 6000)
}

func TestGetsOutOfTheLeaves(t *testing.T) {
	for _, c := range []struct {
		block string
		isOut bool
	}{{grownLeaves("oak"), true}, {"oak_leaves[persistent=true]", false}, {"stone", false}} {
		world := testworld.Flat()
		box(world, -2, 3, -2, 2, 7, 2, c.block)
		box(world, 0, 5, 0, 0, 6, 0, "air")
		before := world.At(geom.Cell{X: 1, Y: 5})
		y := newYard(t, world, at(0.5, 5, 0.5), at(9.5, 1, 0.5))
		outcome := y.comesOut(at(9.5, 1, 0.5))
		if (outcome.Reason == "") != c.isOut {
			t.Errorf("%s: %+v at %v", c.block, outcome, y.Body.Position)
		}
		if c.isOut && y.Body.Position.Y != 1 || !c.isOut && (y.Body.Position.Y != 5 || world.At(geom.Cell{X: 1, Y: 5}) != before) {
			t.Error(c.block, y.Body.Position)
		}
	}
}

func TestGetsDownFromTheRestOfATrunk(t *testing.T) {
	for _, isKnown := range []bool{true, false} {
		world := testworld.Flat()
		growTree(world, 0, 0, 7, "oak")
		y := newYard(t, world, at(0.5, 1, 5.5), at(9.5, 1, 0.5))
		if isKnown {
			rememberTrees(y.Bot, []grownTree{{logs: func() (out []geom.Cell) {
				for up := 1; up <= 5; up++ {
					out = append(out, geom.Cell{Y: up})
				}
				return out
			}(), states: slices.Repeat([]int{world.State(0, 1, 0).ID}, 5)}})
		}
		box(world, -1, 6, -1, 1, 9, 1, "air")
		y.Apply(protocol.PlayerPosition{Position: at(0.5, 6, 0.5)})
		y.tick()
		outcome := y.comesOut(at(9.5, 1, 0.5))
		if (outcome.Reason == "") != isKnown {
			t.Errorf("known %v: %+v", isKnown, outcome)
		}
	}
}

// Only a bot that lives alone digs in the ground: a commander can have built the pit.
func TestGetsOutOfAPit(t *testing.T) {
	for _, alone := range []bool{true, false} {
		world := testworld.Flat()
		box(world, -6, 1, -6, 6, 4, 6, "dirt")
		box(world, 0, 1, 0, 0, 4, 0, "air")
		y := newYard(t, world, home0, at(9.5, 1, 0.5))
		skill := map[bool]string{true: liveAlone, false: "walk"}[alone]
		y.Jobs.Give(bot.Order{Skill: skill, Title: skill, Run: func(j *bot.Job) {
			(&Trip{Goals: []geom.Cell{{X: 9, Y: 1}}}).Go(j)
		}})
		if alone {
			y.until(func() bool { return y.Body.Position.X > 9 && y.Body.Position.Y == 1 }, 6000)
			continue
		}
		y.wants(y.ends(0, "walk", 6000), routine.NoPath)
		if y.Body.Position != home0 {
			t.Error(y.Body.Position)
		}
	}
}

// Five blocks up on something that it does not dig: it jumps when it lives alone and can bear it.
func TestJumpsDownWhenThereIsNoOtherWay(t *testing.T) {
	for _, c := range []struct {
		skill  string
		health float64
		jumps  bool
	}{{liveAlone, 20, true}, {liveAlone, 3, false}, {"walk", 20, false}} {
		world := testworld.Flat()
		box(world, 0, 1, 0, 0, 5, 0, "obsidian")
		y := newYard(t, world, at(0.5, 6, 0.5), at(9.5, 1, 0.5))
		y.Status.IsKnown, y.Status.Health = true, c.health
		y.Jobs.Give(bot.Order{Skill: c.skill, Title: c.skill, Run: func(j *bot.Job) {
			(&Trip{Goals: []geom.Cell{{X: 9, Y: 1}}}).Go(j)
		}})
		for range 600 {
			if y.tick(); y.Body.Position.X > 9 {
				break
			}
		}
		if (y.Body.Position.Y == 1) != c.jumps || c.jumps && y.Body.Position.X <= 9 {
			t.Errorf("%+v: %v", c, y.Body.Position)
		}
	}
}

// A pit with steep sides, large enough to walk about in. When the bot has been everywhere there, it digs itself out.
func TestDigsItselfOutOfALargePit(t *testing.T) {
	world := testworld.Flat()
	box(world, -47, 1, -47, 47, 6, 47, "dirt")
	box(world, -12, 1, -12, 12, 6, 12, "air")
	y := newYard(t, world, at(0.5, 1, 0.5), at(60.5, 1, 0.5))
	y.Jobs.Give(bot.Order{Skill: liveAlone, Title: liveAlone, Run: func(j *bot.Job) {
		for {
			explore(j)
			j.Tick()
		}
	}})
	y.until(func() bool { return y.Body.Position.Y >= 7 }, 6000)
}
