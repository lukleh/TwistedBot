package skills

import (
	"maps"
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
	"github.com/lukleh/TwistedBot/internal/wire"
)

func one(name string) protocol.Stack { return protocol.Stack{Item: protocol.ItemNamed(name), Count: 1} }

func nothing() bot.Order {
	return bot.Order{Skill: "wait", Title: "wait", Run: func(j *bot.Job) {
		for {
			j.LookAfterItself()
			j.Tick()
		}
	}}
}

// ---- eating: the times and answers are those of the official server

func TestWhatItEats(t *testing.T) {
	for _, c := range []struct {
		food   int
		health float64
		has    []string
		eats   string
	}{
		{18, 1, []string{"bread"}, "bread"},  // it heals without, but eight times slower
		{17, 20, []string{"bread"}, "bread"}, // two of eleven points are wasted, and from 18 on it heals and runs
		{18, 20, []string{"bread", "cookie"}, ""},
		{20, 1, []string{"bread"}, ""}, // the server does not let it
		{19, 8, []string{"cooked_beef"}, "cooked_beef"},
		{19, 19, []string{"cooked_beef"}, ""},
		{19, 20, []string{"cooked_beef"}, ""},
		{17, 20, []string{"cooked_beef", "beef"}, "beef"}, // that fits in
		{17, 8, []string{"cooked_beef", "beef"}, "cooked_beef"},
		{13, 20, []string{"cooked_beef", "beef"}, "cooked_beef"},
		{19, 8, []string{"cookie"}, ""}, // it brings less than the time to eat it
		{18, 8, []string{"chicken"}, ""},
		{17, 20, []string{"chicken"}, ""},
		{17, 8, []string{"chicken"}, "chicken"},
		{17, 8, []string{"chicken", "beef"}, "beef"},
		{17, 8, []string{"chicken", "cooked_chicken"}, "cooked_chicken"},
		{17, 19.5, []string{"bread"}, "bread"},
		{17, 20, []string{"bread", "cookie"}, "cookie"},
		{15, 20, []string{"bread", "cookie"}, "bread"},
		{15, 20, []string{"cookie", "bread"}, "bread"},
		{12, 20, []string{"cooked_beef", "pumpkin_pie"}, "cooked_beef"}, // as much, but for longer
		{17, 10, []string{"cooked_beef", "bread"}, "cooked_beef"},       // twice as much saturation
		{6, 20, []string{"rotten_flesh"}, "rotten_flesh"},
		{6, 20, []string{"rotten_flesh", "cookie"}, "cookie"},
		{7, 20, []string{"rotten_flesh", "chicken"}, ""},
		{7, 16, []string{"rotten_flesh"}, ""}, // well enough to go on
		{17, 15.5, []string{"rotten_flesh"}, "rotten_flesh"},
		{18, 1, []string{"rotten_flesh"}, ""},
		{12, 8, []string{"rotten_flesh", "chicken"}, "rotten_flesh"},
		{12, 8, []string{"rotten_flesh", "cookie"}, "cookie"},
		{12, 8, []string{"rotten_flesh", "spider_eye"}, "rotten_flesh"},
		{12, 8, []string{"spider_eye"}, ""},
		{0, 1, []string{"spider_eye", "poisonous_potato", "pufferfish", "suspicious_stew", "chorus_fruit", "golden_apple",
			"enchanted_golden_apple", "honey_bottle", "salmon_bucket", "oak_log"}, ""},
		{0, 1, nil, ""},
	} {
		var items []protocol.Stack
		for _, name := range c.has {
			items = append(items, one(name))
		}
		status := bot.Status{IsKnown: true, Food: c.food, Health: c.health}
		if eats := chooseFood(&status, items); eats != c.eats {
			t.Errorf("%d %g %v: %q instead of %q", c.food, c.health, c.has, eats, c.eats)
		}
		status.IsKnown = false
		if eats := chooseFood(&status, items); eats != "" {
			t.Error("the server has not said how hungry it is")
		}
	}
}

// The body heals fast only with a full stomach, and then it uses the saturation that is left from before.
func TestCountsTheSaturationThatIsLeft(t *testing.T) {
	for _, c := range []struct {
		saturation, health float64
		has, eats          string
	}{
		{0, 8, "cookie", ""}, {6, 8, "cookie", "cookie"}, {19, 19, "cooked_beef", ""}, {0, 12, "cooked_beef", "cooked_beef"},
	} {
		status := bot.Status{IsKnown: true, Food: 19, Health: c.health, Saturation: c.saturation}
		if got := chooseFood(&status, []protocol.Stack{one(c.has)}); got != c.eats {
			t.Errorf("%v: %q", c, got)
		}
	}
}

// Hurt and with a stomach that is nearly full it eats one after another, until the server says that it is full.
func TestEatsUntilItIsFullWhenItIsHurt(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"cooked_beef": 3})
	y.Apply(protocol.SetHealth{Health: 8, Food: 19})
	y.Jobs.Give(nothing())
	y.ticks(30)
	y.wants("bites", y.bites, 1)
	y.Inventory.Slots[bot.FirstRowSlot+y.Inventory.ActiveSlot].Count--
	y.Apply(protocol.SetHealth{Health: 9, Food: 20, Saturation: 12.8})
	y.ticks(300)
	y.wants("bites", y.bites, 1)
	y.Apply(protocol.SetHealth{Health: 16, Food: 19})
	y.ticks(30)
	y.wants("bites", y.bites, 2)
}

func (y *lot) isHungry(food int) { y.Apply(protocol.SetHealth{Health: 20, Food: food}) }

// Bread takes 32 ticks.
func TestEatsOnce(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"oak_log": 1, "bread": 2})
	y.isHungry(10)
	y.Jobs.Give(nothing())
	y.ticks(30)
	y.wants("bites", y.bites, 1)
	y.wants("in the hand", y.Inventory.Held().Name(), "bread")
	y.Inventory.Slots[bot.FirstRowSlot+y.Inventory.ActiveSlot].Count--
	y.isHungry(20)
	y.ticks(300)
	y.wants("bites", y.bites, 1)
}

// It does not try all the time, and goes on with what it does.
func TestServerDoesNotLetItEat(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"bread": 1})
	y.isHungry(10)
	y.Jobs.Give(nothing())
	y.ticks(32 + 40 + 190)
	y.wants("bites", y.bites, 1)
	y.ticks(30)
	y.wants("bites", y.bites, 2)
	y.wantsEnd(Eat("bread"), routine.Refused, "does not let me")
}

func TestEatsOnlyWhereItCanStarve(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"bread": 1})
	y.Status.GameMode = bot.Creative
	y.isHungry(2)
	y.Jobs.Give(nothing())
	y.ticks(50)
	y.wants("bites", y.bites, 0)
	y.gets("stick")
	y.wantsEnd(Eat("stick"), routine.Refused, "cannot eat stick")
}

// It sat in its hut hurt, with meat in its pockets, and was as weak in the morning.
func TestEatsInItsHut(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"dirt": 12, "porkchop": 3})
	y.setTime(midnight)
	y.Jobs.Give(alone())
	y.ticks(800)
	y.wants("safe", y.isSafe(), true)
	y.isHungry(10)
	y.ticks(50)
	y.wants("bites", y.bites, 1)
	y.wants("safe", y.isSafe(), true)
}

// ---- armor

func TestWearsTheBest(t *testing.T) {
	for _, c := range []struct {
		worn, has, wears string
	}{
		{"", "iron_boots", "iron_boots"}, {"iron_boots", "leather_boots", "iron_boots"},
		{"iron_boots", "diamond_boots", "diamond_boots"}, {"golden_boots", "copper_boots", "golden_boots"},
	} {
		// every other slot is full, and that does not matter
		y := onLot(t, testworld.Flat(), origin, map[string]int{"iron_sword": 35, c.has: 1})
		if c.worn != "" {
			y.Inventory.Slots[8] = one(c.worn)
		}
		y.Jobs.Give(nothing())
		y.ticks(100)
		y.wants(c.has, y.Inventory.Slots[8].Name(), c.wears)
		y.wants("swords", y.held("iron_sword"), 35)
	}
	y := onLot(t, testworld.Flat(), origin, map[string]int{"leather_boots": 1, "iron_boots": 1, "golden_helmet": 1,
		"chainmail_leggings": 1})
	y.Jobs.Give(nothing())
	y.ticks(200)
	for slot, name := range map[int]string{5: "golden_helmet", 7: "chainmail_leggings", 8: "iron_boots"} {
		y.wants("worn", y.Inventory.Slots[slot].Name(), name)
	}
	y.wants("nothing there", y.Inventory.Slots[6].IsEmpty(), true)
}

func TestServerDoesNotLetItWear(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"iron_boots": 1})
	y.allows = func() bool { return false }
	y.Jobs.Give(nothing())
	y.ticks(100)
	if y.changes == 0 || y.changes > 2 {
		t.Error(y.changes, "clicks")
	}
}

// ---- light

func (y *lot) commanderAt(position geom.Vec, mode int) {
	y.Apply(protocol.PlayerInfoUpdate{Players: []protocol.PlayerInfo{{UUID: wire.UUID{1}, Name: "Boss", GameMode: mode}}})
	y.Apply(protocol.AddEntity{Entity: 5, UUID: wire.UUID{1}, Type: slices.Index(gamedata.Entities, "player"), Position: position})
}

func TestTorchBesideTheCommander(t *testing.T) {
	boss := geom.Vec{X: 10.5, Y: 1, Z: 0.5}
	for _, c := range []struct {
		name   string
		change func(*lot)
		wants  int
	}{
		{"evening", func(*lot) {}, 1},
		{"noon", func(y *lot) { y.setTime(noon) }, 0},
		{"creative", func(y *lot) { y.commanderAt(boss, int(bot.Creative)) }, 0},
		{"a lantern", func(y *lot) { testworld.Put(y.Grid, geom.Cell{X: 13, Y: 1, Z: 3}, "lantern") }, 0},
		{"gone", func(y *lot) { y.Apply(protocol.RemoveEntities{Entities: []int{5}}) }, 0},
		{"far", func(y *lot) { y.commanderAt(geom.Vec{X: 30.5, Y: 1, Z: 0.5}, 0) }, 0},
	} {
		y := onLot(t, testworld.Flat(), origin, map[string]int{"torch": 3})
		y.setTime(13000)
		y.commanderAt(boss, 0)
		c.change(y)
		y.Jobs.Give(nothing())
		y.ticks(400)
		y.wants(c.name, y.placed("torch", "wall_torch"), c.wants)
	}
}

func TestNoTrailBehindACommanderWhoWalks(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"torch": 3})
	y.setTime(13000)
	y.Jobs.Give(nothing())
	y.commanderAt(geom.Vec{X: 5, Y: 1, Z: 0.5}, 0)
	for i := range 150 {
		y.Apply(protocol.EntityPositionSync{Entity: 5, Position: geom.Vec{X: 5 + 0.1*float64(i), Y: 1, Z: 0.5}})
		y.Tick()
	}
	y.wants("torches", y.placed("torch"), 0)
}

func TestWhatGivesLight(t *testing.T) {
	for name, wants := range map[string]bool{"redstone_lamp[lit=true]": true, "redstone_lamp[lit=false]": false,
		"redstone_wall_torch": false, "copper_lantern": true, "campfire[lit=false]": false, "stone": false} {
		if is := isLight(blocks.Of(testworld.State(name))); is != wants {
			t.Error(name, is)
		}
	}
}

// ---- sleeping

// bedroom is a lot at night in which the server lets the bot sleep, or says why not. It wakes it after 100 ticks.
type bedroom struct {
	*lot
	answer string
	nights []geom.Cell
	left   int
}

func inBedroom(t *testing.T, items map[string]int, beds ...geom.Cell) *bedroom {
	r := &bedroom{lot: onLot(t, testworld.Flat(), origin, items)}
	r.setTime(midnight)
	for _, cell := range beds {
		r.putBed(cell)
	}
	r.useBed = func(cell geom.Cell) {
		if r.answer != "" {
			r.Apply(protocol.SystemChat{Message: "block.minecraft.bed." + r.answer, IsOverlay: true})
			return
		}
		r.nights, r.left = append(r.nights, cell), 100
		r.Status.Data["sleeping_pos"] = cell
	}
	r.getUp = func() { r.Status.Data["sleeping_pos"] = nil }
	return r
}

func (r *bedroom) putBed(cell geom.Cell) {
	testworld.Put(r.Grid, cell, "white_bed[part=foot,facing=south,occupied=false]")
	testworld.Put(r.Grid, cell.Offset(0, 0, 1), "white_bed[part=head,facing=south,occupied=false]")
}

func (r *bedroom) sleeps() bot.Outcome {
	r.t.Helper()
	r.Jobs.Give(Sleep())
	before := len(r.Jobs.History())
	for range 3000 {
		r.Tick()
		if _, lies := bedOf(r.Bot); lies {
			if r.left--; r.left == 0 {
				r.getUp()
			}
		}
		for _, outcome := range r.Jobs.History()[before:] {
			if outcome.Skill == "sleep" {
				return outcome
			}
		}
	}
	r.t.Fatal("it does not end")
	return bot.Outcome{}
}

func TestSleepsInTheNearestBed(t *testing.T) {
	r := inBedroom(t, nil, geom.Cell{X: 9, Y: 1, Z: 4}, geom.Cell{X: -4, Y: 1, Z: 2})
	if outcome := r.sleeps(); outcome.Reason != "" || len(r.nights) != 1 || r.nights[0].X != -4 {
		t.Error(outcome.Detail, r.nights)
	}
}

func TestStaysInBedUntilAnOrder(t *testing.T) {
	r := inBedroom(t, map[string]int{"stick": 1}, geom.Cell{X: 2, Y: 1})
	r.ticks(500)
	if _, lies := bedOf(r.Bot); !lies || r.gotUp != 0 {
		t.Error("it does not sleep")
	}
	r.Jobs.Give(HoldItem("stick"))
	r.ticks(3)
	r.wants("got up", r.gotUp, 1)
}

func TestGoesToBedByItself(t *testing.T) {
	for now, wants := range map[int]bool{noon: false, 12500: false, 12542: true, midnight + 24000*5: true, 23000: true, 23460: false} {
		r := inBedroom(t, nil, geom.Cell{X: 2, Y: 1})
		r.setTime(now)
		r.ticks(40)
		_, lies := bedOf(r.Bot)
		r.wants("sleeps", lies, wants)
	}
}

func TestSaysWhyItCannotSleep(t *testing.T) {
	for answer, wants := range map[string]string{"no_sleep": "not night", "too_far_away": "too far", "obstructed": "above the bed",
		"occupied": "somebody else", "not_safe": "monsters", "something_new": "something_new"} {
		r := inBedroom(t, nil, geom.Cell{X: 3, Y: 1})
		r.answer = answer
		r.wantsEnd(Sleep(), routine.Refused, wants)
	}
}

// Its own one only when that can help.
func TestItsOwnBedAfterARefusal(t *testing.T) {
	for answer, places := range map[string]bool{"obstructed": true, "occupied": true, "not_safe": false, "no_sleep": false} {
		r := inBedroom(t, map[string]int{"white_bed": 1}, geom.Cell{X: 3, Y: 1})
		r.answer = answer
		r.wantsEnd(Sleep(), routine.Refused, "")
		r.wants(answer, r.held("white_bed") == 0, places)
	}
}

// It does not look for a way there again the whole night.
func TestItsOwnBedWhenTheOtherOneIsWalledIn(t *testing.T) {
	r := inBedroom(t, map[string]int{"red_bed": 1})
	testworld.Fill(r.Grid, geom.Cell{X: 5, Y: 1, Z: -1}, geom.Cell{X: 7, Y: 3, Z: 2}, "stone")
	r.putBed(geom.Cell{X: 6, Y: 1})
	for range 2 {
		if outcome := r.sleeps(); outcome.Reason != "" {
			t.Error(outcome.Detail)
		}
	}
	if len(r.nights) != 2 || r.nights[0].X == 6 || len(housingOf(r.Bot).badBeds) != 1 {
		t.Error(r.nights, housingOf(r.Bot).badBeds)
	}
}

func TestNoBed(t *testing.T) {
	r := inBedroom(t, nil)
	testworld.Put(r.Grid, geom.Cell{X: 3, Y: 1}, "white_bed[part=foot,facing=south,occupied=true]")
	testworld.Put(r.Grid, geom.Cell{X: 3, Y: 1, Z: 1}, "white_bed[part=head,facing=south,occupied=true]")
	r.wantsEnd(Sleep(), routine.Missing, "no bed")
	r.gets("white_bed")
	testworld.Fill(r.Grid, geom.Cell{X: -5, Y: 1, Z: -5}, geom.Cell{X: 5, Y: 4, Z: 5}, "stone")
	testworld.Fill(r.Grid, origin, geom.Cell{Y: 4}, "air")
	r.wantsEnd(Sleep(), routine.NotFound, "no room")
	r.Dimension.Name = "the_nether"
	r.wantsEnd(Sleep(), routine.Refused, "explodes")
	r.wants("clicks", len(r.clicked), 0)
}

// ---- the chest

func TestKeepsWhatItNeeds(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, map[string]int{"oak_log": 40, "birch_log": 10, "cobblestone": 100,
		"rotten_flesh": 3, "beef": 5, "stone_axe": 1, "wheat_seeds": 2})
	if more := notNeeded(y.Bot); !maps.Equal(more, map[string]int{"birch_log": 10, "oak_log": 8, "cobblestone": 36, "wheat_seeds": 2}) {
		t.Error(more)
	}
	y.wants("worth the way", len(surplus(y.Bot)) > 0, false)
	y = onLot(t, testworld.Flat(), origin, map[string]int{"cobblestone": 20, "cobbled_deepslate": 34})
	if more := notNeeded(y.Bot); len(more) > 0 {
		t.Error("stones of two kinds are one stock", more)
	}
	y = onLot(t, testworld.Flat(), origin, map[string]int{"cobblestone": 64, "cobbled_deepslate": 34})
	if more := notNeeded(y.Bot); !maps.Equal(more, map[string]int{"cobbled_deepslate": 34}) {
		t.Error("more than the stock", more)
	}
	// Once it put the stairs away that it had made for its next way, and never laid one.
	y = onLot(t, testworld.Flat(), origin, map[string]int{stairBlock: stairsAtOnce + 3})
	if more := notNeeded(y.Bot); !maps.Equal(more, map[string]int{stairBlock: 3}) {
		t.Error("the stairs for its next way", more)
	}
	y = onLot(t, testworld.Flat(), origin, map[string]int{"cobblestone": 64*7 + 1})
	y.wants("worth the way", surplus(y.Bot)["cobblestone"], 64*6+1)
}

// How much room the way makes decides, and not that there is something that the bot does not need. It once went home for two
// cobblestone and two dirt.
func TestGoesHomeOnlyToMakeRoom(t *testing.T) {
	for _, test := range []struct {
		free   int // slots
		items  map[string]int
		isGood bool
	}{
		{5, map[string]int{"cobblestone": 66, "wheat_seeds": 2}, false}, {8, map[string]int{"andesite": 5 * 64}, false},
		{20, map[string]int{"andesite": 6 * 64}, true}, {5, map[string]int{"andesite": 5 * 64}, true},
		{2, map[string]int{"cobblestone": 66, "wheat_seeds": 2}, true}, {0, map[string]int{"wheat_seeds": 2}, true},
		{0, map[string]int{"cobblestone": 64}, false}, {1, map[string]int{"dirt": 34}, false}, // that frees nothing
	} {
		y := onLot(t, testworld.Flat(), origin, test.items)
		y.hasChest(origin.Offset(5, 0, 0), singleChest, map[string]int{})
		kept := append(itemsEnding("_bed", "bucket"), itemsEnding("netherite_sword", "netherite_axe", "netherite_pickaxe",
			"netherite_shovel", "netherite_hoe", "netherite_helmet", "netherite_chestplate", "netherite_leggings", "netherite_boots")...)
		for slot := bot.MainSlot; slot < bot.OffhandSlot-test.free; slot++ {
			if y.Inventory.Slots[slot].IsEmpty() {
				y.Inventory.Slots[slot], kept = one(kept[0]), kept[1:] // of each the bot keeps one
			}
		}
		free := 0
		for _, item := range y.Inventory.Slots[bot.MainSlot:bot.OffhandSlot] {
			if item.IsEmpty() {
				free++
			}
		}
		if got := len(surplus(y.Bot)) > 0; free != test.free || got != test.isGood {
			t.Error(test, free, got)
		}
	}
}

// At least what it builds from, or it would put away and take out the same for ever.
func TestKeepsEnoughToBuild(t *testing.T) {
	for _, group := range kept {
		if slices.Contains(group.names, "dirt") && group.most < blocksForRoom || slices.Contains(group.names, "oak_planks") && group.most < blocksForHome {
			t.Error(group.names[0], group.most)
		}
	}
}

// inNewHome is a bot that has just built its home, on deep ground.
func inNewHome(t *testing.T, items map[string]int) (*lot, home) {
	world := testworld.New(3, "stone")
	testworld.Fill(world, geom.Cell{X: -48, Y: -14, Z: -48}, geom.Cell{X: 47, Z: 47}, "stone")
	y := onLot(t, world, origin, forHome)
	y.setTime(1000)
	y.wantsEnd(BuildHome(), "", "")
	for name, count := range items {
		for range count {
			y.gets(name)
		}
	}
	mine, ok := homeOf(y.Bot)
	if !ok {
		t.Fatal("no home")
	}
	return y, mine
}

// It once dug a staircase just there, and after that it went home again and again with stone that it could not throw away.
func TestThrowsAwayBesideAHole(t *testing.T) {
	for _, long := range []int{0, 1, 3} {
		y, mine := inNewHome(t, map[string]int{"cobblestone": 256})
		for far := range long {
			testworld.Fill(y.Grid, mine.at(0, -outside-far).Offset(0, -3, 0), mine.at(0, -outside-far).Offset(0, -1, 0), "air")
		}
		thrown := map[string]int{}
		y.wantsEnd(bot.Order{Skill: "throw", Title: "throw", Run: func(j *bot.Job) { thrown = throwAway(j) }}, "", "")
		if thrown["cobblestone"] != 192 {
			t.Error(long, thrown, y.Body.Position)
		}
	}
}

// ---- when the home counts

func TestEveningAtHome(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, forHome)
	y.setTime(1000)
	y.wantsEnd(BuildHome(), "", "")
	mine, _ := homeOf(y.Bot)
	y.wantsEnd(trip(mine.at(0, -8)), "", "")
	y.Jobs.Give(alone())
	y.setTime(12000)
	y.ticks(200)
	y.wants("still outside", slices.Contains(homePlan(mine).inside, standsOn(y.Bot).cell), false)
	y.setTime(12250)
	y.ticks(400)
	y.wants("inside", slices.Contains(homePlan(mine).inside, standsOn(y.Bot).cell), true)
	y.wants("the door", y.Grid.At(mine.door()).Property("open"), "false")
	clicks := len(y.clicked)
	y.setTime(12600)
	y.ticks(200)
	y.wants("goes to bed", len(y.clicked) > clicks, true)
	y.setTime(noon)
	broken := len(y.broken)
	y.ticks(500)
	y.wants("nothing is taken away", len(y.broken), broken)
}

func TestWhenItIsTooLate(t *testing.T) {
	y := onLot(t, testworld.Flat(), origin, nil)
	y.wants("without a clock", isTooLateToBuild(y.Bot), true)
	for now, wants := range map[int]bool{1000: false, 9500: false, 9600: true, 13000: true, 23900: true} {
		y.setTime(now)
		y.wants("too late", isTooLateToBuild(y.Bot), wants)
	}
}
