package skills

import (
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// BenchmarkAlarms with 100 entities around. They run in every tick, before everything else.
func BenchmarkAlarms(b *testing.B) {
	f := newField(&testing.T{})
	f.boss(10, 1)
	for i := range 100 {
		f.mob(20+i, []string{"zombie", "cow", "skeleton", "item", "spider"}[i%5], 20+float64(i%7), float64(i%11))
	}
	for b.Loop() {
		f.Ticks++
		f.isBusy()
	}
}

func (f *field) hazard() string {
	if order := findHazard(f.Bot); order != nil {
		return order.Skill
	}
	return ""
}

func TestWhatHurts(t *testing.T) {
	for _, c := range []struct {
		block, change, order string
	}{
		{"lava", "", "get out"}, {"fire", "", "get out"}, {"soul_fire", "", "get out"}, {"sweet_berry_bush", "", "get out"},
		{"short_grass", "", ""}, {"water", "", ""}, {"lava", "creative", ""}, {"lava", "resists", ""},
		{"fire", "resists", ""}, {"sweet_berry_bush", "resists", "get out"},
	} {
		f := newField(t)
		testworld.Put(f.Grid, geom.Cell{Y: 1}, c.block)
		switch c.change {
		case "creative":
			f.Status.GameMode = bot.Creative
		case "resists":
			f.Apply(protocol.UpdateMobEffect{Entity: f.ID, Effect: "fire_resistance", Duration: 1000})
		}
		if got := f.hazard(); got != c.order {
			t.Errorf("%v: %q", c, got)
		}
	}
}

// It takes the way that hurts the least: not over the edge, and not deeper into it.
func TestGetsOutOfFireOnTheRightSide(t *testing.T) {
	world := testworld.New(3, "")
	testworld.Fill(world, geom.Cell{X: 0}, geom.Cell{X: 6}, "stone")
	testworld.Fill(world, geom.Cell{X: 0, Y: 1}, geom.Cell{X: 1, Y: 1}, "fire")
	f := fieldAt(t, world, geom.Cell{Y: 1})
	f.run(30)
	if f.hazard() != "" || f.Body.Position.Y != 1 || f.Body.Position.X < 2 {
		t.Error(f.Body.Position)
	}
}

func TestGetsOutOfLava(t *testing.T) {
	f := newField(t)
	testworld.Fill(f.Grid, geom.Cell{X: -1, Y: 0, Z: -9}, geom.Cell{X: 9, Y: 0, Z: 9}, "lava")
	testworld.Fill(f.Grid, geom.Cell{X: -9, Y: -1, Z: -9}, geom.Cell{X: 9, Y: -1, Z: 9}, "stone")
	f.Body.Position = geom.Vec{X: 0.5, Y: 0, Z: 0.5}
	f.run(50) // in which lava takes all of the health
	if f.hazard() != "" || f.Body.Position.Y != 1 {
		t.Error(f.Body.Position)
	}
}

// On a pillar the fall is worse. One blow puts the fire out.
func TestHitsOutTheFireOnAPillar(t *testing.T) {
	for _, height := range []int{40, 8} { // it would survive a fall of 8 blocks
		world := testworld.New(3, "stone")
		testworld.Fill(world, geom.Cell{Y: 1}, geom.Cell{Y: height}, "stone")
		testworld.Put(world, geom.Cell{Y: height + 1}, "fire")
		f := fieldAt(t, world, geom.Cell{Y: height + 1})
		f.run(20)
		if f.digs == 0 || f.Body.Position.Y != float64(height+1) {
			t.Error(f.digs, f.Body.Position)
		}
	}
}

func TestLavaThatComes(t *testing.T) {
	f := newField(t)
	testworld.Put(f.Grid, geom.Cell{X: 1, Y: 1}, "lava")
	f.run(5)
	if f.hazard() != "" || f.Body.Position.X != 0.5 {
		t.Fatal("it was there before")
	}
	testworld.Put(f.Grid, geom.Cell{Y: 1, Z: 1}, "lava")
	f.run(40)
	if here := f.Body.Position.Cell(); here.X > -2 && here.Z > -2 {
		t.Error("lava gets there:", here)
	}
}

// It had dug into lava that it could not see, had 23 stones, and nowhere to go. Also with a way out it shuts it, or the lava
// fills what it has dug.
func TestShutsOutTheLavaThatComes(t *testing.T) {
	for _, c := range []struct {
		name, item   string
		length       int // of the tunnel behind the bot
		isShut, runs bool
	}{
		{"in a dead end", "cobblestone", 0, true, false}, {"in a tunnel", "cobblestone", 9, true, false},
		{"planks burn", "oak_planks", 9, false, true}, {"with nothing", "", 9, false, true},
	} {
		world := testworld.New(2, "stone")
		testworld.Fill(world, geom.Cell{X: -12, Y: 1, Z: -12}, geom.Cell{X: 12, Y: 9, Z: 12}, "stone")
		testworld.Fill(world, geom.Cell{X: -c.length, Y: 1}, geom.Cell{X: 1, Y: 2}, "air")
		items := map[string]int{}
		if c.item != "" {
			items[c.item] = 3
		}
		y := onLot(t, world, geom.Cell{Y: 1}, items)
		Safety(y.Bot)
		y.ticks(5)
		testworld.Put(world, geom.Cell{X: 1, Y: 1}, "lava[level=2]")
		y.ticks(30) // then it would come to the bot
		if isShut := world.At(geom.Cell{X: 1, Y: 1}).Name == c.item; isShut != c.isShut || (y.Body.Position.X < -1) != c.runs {
			t.Errorf("%s: %s there, the bot is at %v", c.name, world.At(geom.Cell{X: 1, Y: 1}).Name, y.Body.Position)
		}
	}
}

// It comes down 30 ticks for each block, and only what was beside the feet and the head counted. In the open it steps aside,
// in a shaft it shuts it, where its own stairs go up.
func TestLavaFromAbove(t *testing.T) {
	for _, c := range []struct {
		name  string
		shaft bool
		item  string
		shuts bool
	}{{"in the open", false, "cobblestone", false}, {"in a shaft", true, "cobblestone", true}, {"in a shaft, with planks", true, "oak_planks", false}} {
		world := testworld.New(2, "stone")
		if c.shaft {
			testworld.Fill(world, geom.Cell{X: -9, Y: 1, Z: -9}, geom.Cell{X: 9, Y: 9, Z: 9}, "stone")
			testworld.Fill(world, geom.Cell{Y: 1}, geom.Cell{Y: 9}, "air")
		}
		y := onLot(t, world, geom.Cell{Y: 1}, map[string]int{c.item: 3})
		Safety(y.Bot)
		y.ticks(5)
		isShut, touched := false, false
		for ticks := range 200 {
			at := geom.Cell{Y: 6 - ticks/30}
			isShut = isShut || world.At(at).Name == c.item || world.At(at.Offset(0, 1, 0)).Name == c.item
			if ticks%30 == 0 && at.Y > 0 && !isShut {
				testworld.Put(world, at, "lava[level=8]")
			}
			y.ticks(1)
			touched = touched || harmAt(&world.View, y.Body.Box(), true) > 0
		}
		if touched == (c.shaft && !c.shuts) && isShut == c.shuts {
			continue
		}
		t.Errorf("%s: touched %v, shut %v, the bot is at %v", c.name, touched, isShut, y.Body.Position)
	}
}

// Its body is over the next cell too, so the lava that comes beside that one is the last warning.
func TestLavaThatComesBesideItsBody(t *testing.T) {
	for _, c := range []struct {
		x, z  float64 // in its cell
		lava  geom.Cell
		order string
	}{
		{0.5, 0.5, geom.Cell{X: 2, Y: 1}, ""}, {0.9, 0.5, geom.Cell{X: 2, Y: 1}, "get out"}, {0.9, 0.5, geom.Cell{X: 1, Y: 1, Z: 1}, "get out"},
		{0.9, 0.5, geom.Cell{X: -2, Y: 1}, ""}, {0.5, 0.1, geom.Cell{Y: 2, Z: -2}, "get out"}, {0.5, 0.5, geom.Cell{Y: 3}, "get out"},
		{0.5, 0.5, geom.Cell{Y: 4}, "get out"}, {0.5, 0.5, geom.Cell{Y: 5}, ""},
	} {
		f := newField(t)
		f.Body.Position = geom.Vec{X: c.x, Y: 1, Z: c.z}
		f.hazard()
		testworld.Put(f.Grid, c.lava, "lava")
		if got := f.hazard(); got != c.order {
			t.Errorf("%v: %q", c, got)
		}
	}
}

func (f *field) burns() {
	f.Status.Data["shared_flags"] = onFire
}

func TestPutsOutTheFlames(t *testing.T) {
	f := newField(t)
	testworld.Put(f.Grid, geom.Cell{X: 5}, "water")
	testworld.Put(f.Grid, geom.Cell{X: 5, Y: -1}, "stone")
	f.burns()
	f.run(40)
	if f.Body.Position.Cell() != (geom.Cell{X: 5}) {
		t.Error(f.Body.Position)
	}
	f = newField(t)
	f.burns()
	if f.run(5); f.hazard() != "" {
		t.Error("there is no water, but it goes on trying")
	}
}

// pool has water from the floor up, as deep as said, with a wall around.
func pool(t *testing.T, depth int) *field {
	world := testworld.New(2, "stone")
	testworld.Fill(world, geom.Cell{X: -4, Y: 1, Z: -4}, geom.Cell{X: 4, Y: depth, Z: 4}, "stone")
	testworld.Fill(world, geom.Cell{X: -3, Y: 1, Z: -3}, geom.Cell{X: 3, Y: depth, Z: 3}, "water")
	f := fieldAt(t, world, geom.Cell{Y: 1})
	f.Body.Position.Y = 1 // it has swum up meanwhile
	return f
}

// The bot rises a block in 6 ticks. In shallow water it can work long, deep down it has to go early.
func TestGoesUpInTime(t *testing.T) {
	for _, c := range []struct {
		depth, air int
		order      string
	}{{3, 150, ""}, {3, 50, "come up"}, {20, 250, ""}, {20, 180, "come up"}} {
		f := pool(t, c.depth)
		f.Status.Data["air_supply"] = c.air
		if got := f.hazard(); got != c.order {
			t.Errorf("%v: %q", c, got)
		}
	}
	f := pool(t, 20)
	f.Status.Data["air_supply"] = 180
	for ticks := range 180 {
		if f.run(1); !isUnderWater(f.Bot) {
			return
		} else if ticks == 179 {
			t.Error("it has drowned at", f.Body.Position)
		}
	}
}

func TestWayToAirGoesAroundTheRoof(t *testing.T) {
	f := pool(t, 5)
	testworld.Fill(f.Grid, geom.Cell{X: -3, Y: 4, Z: -3}, geom.Cell{X: 2, Y: 4, Z: 3}, "stone")
	f.Status.Data["air_supply"] = 100
	f.run(100)
	if isUnderWater(f.Bot) {
		t.Error(f.Body.Position)
	}
}

// Down a deep shaft and back for air again and again never ends. So no way leads there, but it may go up.
func TestNoWayIntoDeepWater(t *testing.T) {
	for _, c := range []struct {
		depth, from, to int
		isPossible      bool
	}{{4, 4, 1, true}, {12, 12, 1, false}, {12, 1, 12, true}} {
		f := pool(t, c.depth)
		f.Body.Position.Y = float64(c.from)
		found := path.Result{}
		f.Jobs.Give(bot.Order{Skill: "look", Title: "look", Run: func(j *bot.Job) {
			found = Search(j, path.Query{Start: geom.Cell{Y: c.from}, Goals: []geom.Cell{{Y: c.to}}})
		}})
		if f.run(5); (found.Outcome == path.Found) != c.isPossible {
			t.Error(c, found.Outcome)
		}
	}
}

// Under the ceiling of a flooded cave the air is not above. The bot had dived again and again from the only hole with air,
// to look for a way, until it drowned. It goes through where there is air soon enough on the other side.
func TestNoWayFarFromTheAirInAFloodedCave(t *testing.T) {
	for _, c := range []struct {
		long       int
		isPossible bool
	}{{6, true}, {30, false}} {
		world := testworld.Flat()
		testworld.Fill(world, geom.Cell{X: -3, Y: 1, Z: -1}, geom.Cell{X: c.long + 3, Y: 4, Z: 1}, "stone")
		testworld.Fill(world, geom.Cell{X: -2, Y: 1}, geom.Cell{X: c.long + 2, Y: 2}, "air")
		testworld.Fill(world, geom.Cell{X: 1, Y: 1}, geom.Cell{X: c.long, Y: 2}, "water")
		f := start(t, world, geom.Cell{Y: 1})
		found := path.Result{}
		f.Jobs.Give(bot.Order{Skill: "look", Title: "look", Run: func(j *bot.Job) {
			found = Search(j, path.Query{Start: geom.Cell{Y: 1}, Goals: []geom.Cell{{X: c.long + 1, Y: 1}}})
		}})
		for range 5 {
			f.tick()
		}
		if (found.Outcome == path.Found) != c.isPossible {
			t.Error(c, found.Outcome)
		}
	}
}

func TestLooksForAirWhenItKnowsOfNone(t *testing.T) {
	world := testworld.Flat()
	testworld.Fill(world, geom.Cell{X: -1, Y: 1, Z: -1}, geom.Cell{X: 12, Y: 4, Z: 1}, "stone")
	testworld.Fill(world, geom.Cell{Y: 1}, geom.Cell{X: 11, Y: 2}, "water")
	f := start(t, world, geom.Cell{Y: 1})
	price, _ := priceOfDangers(f.Bot, &f.Grid.View)
	space := path.NewSpace(&f.Grid.View)
	if from := space.At(geom.Cell{Y: 1}); price(from, space.At(geom.Cell{X: 1, Y: 1})) != 0 {
		t.Error("it must not move")
	}
}

// As recorded on the official server: the sand is a block at once, in the feet and the head, and takes 1 of health at once
// and every 10 ticks. What lies above comes 8 ticks after the head is free.
func TestGetsOutOfSandThatFallsOnIt(t *testing.T) {
	for _, c := range []struct {
		name   string
		more   int // blocks of sand above
		around string
		digs   bool
		most   int // ticks; 200 of them kill it
	}{
		{"in the open", 1, "air", false, 20}, {"in a shaft", 1, "stone", true, 50}, {"in a shaft, much of it", 4, "stone", true, 170},
		{"over an abyss", 0, "abyss", true, 50}, {"beside lava", 0, "lava", true, 50},
	} {
		world := testworld.New(2, "stone")
		switch c.around {
		case "abyss":
			testworld.Fill(world, geom.Cell{X: -9, Z: -9}, geom.Cell{X: 9, Z: 9}, "air")
			testworld.Put(world, geom.Cell{}, "stone")
		default:
			testworld.Fill(world, geom.Cell{X: -1, Y: 1, Z: -1}, geom.Cell{X: 1, Y: 9, Z: 1}, c.around)
			testworld.Fill(world, geom.Cell{Y: 1}, geom.Cell{Y: 9}, "air")
		}
		y := onLot(t, world, geom.Cell{Y: 1}, nil)
		Safety(y.Bot)
		y.Status.GameMode = bot.Survival
		y.ticks(5)
		testworld.Fill(world, geom.Cell{Y: 1}, geom.Cell{Y: 2}, "sand")
		head, buried, empty := geom.Cell{Y: 2}, 0, 0
		for range 300 {
			if y.ticks(1); isBuried(y.Bot) {
				buried++
			}
			if empty++; !world.At(head).IsAir {
				empty = 0
			}
			if empty == 8 && c.more > 0 {
				c.more--
				testworld.Put(world, head, "sand")
			}
		}
		if len(blocksInside(y.Bot)) > 0 || buried > c.most || (len(y.broken) > 0) != c.digs || slices.Contains(y.broken, "stone") ||
			y.Body.Position.Y != 1 {
			t.Errorf("%s: buried for %d ticks, has broken %v, is at %v", c.name, buried, y.broken, y.Body.Position)
		}
	}
}

// Or where no way begins, because its feet are in a block.
func TestIsBuriedOnlyWhereItSuffocates(t *testing.T) {
	for _, c := range []struct {
		block, change, order string
	}{
		{"sand", "", "dig free"}, {"stone", "", "dig free"}, {"oak_leaves", "", ""}, {"glass", "", ""}, {"red_stained_glass", "", ""},
		{"tinted_glass", "", ""}, {"weathered_copper_grate", "", ""}, {"muddy_mangrove_roots", "", "dig free"}, {"mangrove_roots", "", ""}, {"short_grass", "", ""},
		{"oak_slab[type=bottom]", "", ""}, {"sand", "creative", ""}, {"sand", "at the feet", "dig free"}, {"oak_slab[type=bottom]", "at the feet", ""}, {"short_grass", "at the feet", ""},
	} {
		f := newField(t)
		cell := geom.Cell{Y: 2}
		if c.change == "at the feet" {
			cell.Y = 1
		}
		testworld.Put(f.Grid, cell, c.block)
		if c.change == "creative" {
			f.Status.GameMode = bot.Creative
		}
		if got := f.hazard(); got != c.order {
			t.Errorf("%v: %q", c, got)
		}
	}
	f := newField(t)
	testworld.Fill(f.Grid, geom.Cell{X: -1, Y: 1, Z: -1}, geom.Cell{X: 1, Y: 3, Z: 1}, "bedrock")
	if f.run(5); f.hazard() != "" {
		t.Error("it cannot break that, and goes on trying in every tick")
	}
}
