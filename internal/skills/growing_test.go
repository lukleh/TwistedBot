package skills

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// homestead is a lot with a home on grass. The server tills, plants and gives what the official one does for a click, see
// cmd/record/using.txt: a hoe needs air above, seeds need farmland, and ripe wheat gives one wheat and here two seeds.
type homestead struct {
	*lot
	home home
}

func grassland() *grid.Grid {
	world := testworld.New(5, "grass_block")
	fill(world, -80, -3, -80, 79, -1, 79, "dirt")
	return world
}

func onField(t *testing.T, world *grid.Grid, items map[string]int) *homestead {
	y := onLot(t, world, origin, forHome)
	addGroundTags(y)
	y.setTime(1000)
	y.wantsEnd(BuildHome(), "", "")
	mine, ok := homeOf(y.Bot)
	if !ok {
		t.Fatal("it has no home")
	}
	y.usesItem = func(cell geom.Cell) {
		held := &y.Inventory.Slots[bot.FirstRowSlot+y.Inventory.ActiveSlot]
		above := cell.Offset(0, 1, 0)
		c := cropOf(held.Name())
		switch state := y.Grid.At(cell); {
		case !y.Grid.At(above).IsAir:
		case leavesToShield(held.Name()) && !y.Inventory.Slots[bot.OffhandSlot].IsEmpty() && !y.isSneaking: // as the server does
		case slices.Contains(itemsEnding("_hoe"), held.Name()) && (state.Name == "dirt" || state.Name == "grass_block"):
			testworld.Put(y.Grid, cell, "farmland")
		case c != nil && state.Name == "farmland":
			testworld.Put(y.Grid, above, c.block+"[age=0]")
			if held.Count--; held.Count == 0 {
				*held = protocol.Stack{}
			}
		}
	}
	y.dropsFrom = func(state *blocks.State) []string {
		c := cropAt(state)
		switch {
		case c != nil && c.isRipe(state):
			return []string{c.gives, c.seed, c.seed}
		case c != nil:
			return []string{c.seed}
		}
		return nil
	}
	for name, count := range items {
		for range count {
			y.gets(name)
		}
	}
	return &homestead{y, mine}
}

// pond of one source beside the home, with its water as high as the ground.
func (y *homestead) pond() geom.Cell {
	water := geom.Cell{X: y.home.Entrance.X + 12, Z: y.home.Entrance.Z}
	testworld.Put(y.Grid, water, "water")
	return water
}

func (y *homestead) does(what func(*bot.Job)) bot.Outcome {
	return y.ends(bot.Order{Skill: "homestead", Title: "homestead", Run: what}, 20000)
}

func (y *homestead) plan(goals ...string) []string {
	has := y.Inventory.Counts()
	now := factsOf(y.Bot)
	return textsOf(newPlanner().Make(context.Background(), now, plan.Question{Has: has, Goals: goals, Stored: now.stored()}))
}

func (y *homestead) grows(earth geom.Cell, age int) {
	testworld.Put(y.Grid, earth.Offset(0, 1, 0), "wheat[age="+strconv.Itoa(age)+"]")
}

func (y *homestead) plants() (count int) { return len(placesOf(y.Bot).field.planted) }

// With a shield in the other hand the server lets only a player who sneaks use a hoe.
func TestMakesAFieldWithAShieldInTheOtherHand(t *testing.T) {
	y := onField(t, grassland(), map[string]int{"stone_hoe": 1, "wheat_seeds": 10})
	y.Inventory.Slots[bot.OffhandSlot] = some(1, aShield)
	y.pond()
	if outcome := y.does(plantField); outcome.Reason != "" {
		t.Fatal(outcome)
	}
	y.wants("planted", y.placed("wheat"), 10)
}

func TestMakesAFieldBesideItsHome(t *testing.T) {
	y := onField(t, grassland(), map[string]int{"stone_hoe": 1, "wheat_seeds": 10})
	if got := y.plan("field"); len(got) > 0 {
		t.Error("without water:", got)
	}
	water := y.pond()
	bot.State[sites](y.Bot).isDone = false
	if got := y.plan("field"); !slices.Equal(got, []string{"plant my field"}) {
		t.Fatal(got)
	}
	if outcome := y.does(plantField); outcome.Reason != "" {
		t.Fatal(outcome)
	}
	f := placesOf(y.Bot).field
	y.wants("water", f.water, water)
	y.wants("places", len(f.places), 44)
	y.wants("planted", y.placed("wheat"), 10)
	y.wants("seeds", y.held("wheat_seeds"), 0)
	for earth := range f.planted {
		if c := earth.Sub(water); max(abs(c.X), abs(c.Z)) > wetted || y.Grid.At(earth).Name != "farmland" {
			t.Error("not in the wet", earth)
		}
		if y.home.standsOn(earth) {
			t.Error("before its door", earth)
		}
	}
	if n := y.placed("farmland"); n < 20 || n > 30 { // the ten and the rows beside them, and not the whole field yet
		t.Error("tilled", n)
	}
	// It goes on with what it has, and gets no more from the grass.
	if got := y.plan("field"); len(got) > 0 {
		t.Error("it has no seeds:", got)
	}
	for range 40 {
		y.gets("wheat_seeds")
	}
	if got := y.plan("field"); !slices.Equal(got, []string{"plant my field"}) {
		t.Error(got)
	}
	if outcome := y.does(plantField); outcome.Reason != "" || y.plants() != 44 || y.held("wheat_seeds") != 6 {
		t.Error(outcome, y.plants(), y.held("wheat_seeds"))
	}
	if got := y.plan("field"); len(got) > 0 {
		t.Error("it is full:", got)
	}
}

func TestTakesOnlyWhatIsRipeAndItsOwn(t *testing.T) {
	y := onField(t, grassland(), map[string]int{"stone_hoe": 1, "wheat_seeds": 12})
	y.pond()
	if outcome := y.does(plantField); outcome.Reason != "" {
		t.Fatal(outcome)
	}
	f := placesOf(y.Bot).field
	own := f.free(&y.Grid.View, replaceableBlocks(y.Bot))
	strange := own[0] // a player has planted in the field of the bot
	testworld.Put(y.Grid, strange, "farmland")
	y.grows(strange, 7)
	players := f.water.Offset(0, 0, 9) // and has a field of their own
	testworld.Put(y.Grid, players, "farmland")
	y.grows(players, 7)
	for earth := range f.planted {
		y.grows(earth, 6)
	}
	if ripe := grownAt(y.Bot); len(ripe) != 1 || ripe[0].wait == 0 {
		t.Error("nothing is ripe", ripe)
	}
	if outcome := y.does(harvest); outcome.Reason != routine.NotFound || len(y.broken) > 1 {
		t.Error(outcome, y.broken)
	}
	var ripe []geom.Cell
	for _, earth := range f.places {
		if f.planted[earth] && len(ripe) < 8 {
			ripe = append(ripe, earth)
			y.grows(earth, 7)
		}
	}
	y.broken = nil
	if got := y.plan("fetch"); !slices.Equal(got, []string{"harvest my field"}) {
		t.Error(got)
	}
	if outcome := y.does(harvest); outcome.Reason != "" {
		t.Fatal(outcome)
	}
	y.wants("wheat", y.held("wheat"), 8)
	y.wants("broken", len(y.broken), 8)
	for _, earth := range ripe {
		if state := y.Grid.At(earth.Offset(0, 1, 0)); state.Property("age") != "0" {
			t.Error("not planted again", earth, state)
		}
	}
	for _, earth := range []geom.Cell{strange, players} {
		y.wants("what a player has planted", y.Grid.At(earth.Offset(0, 1, 0)).Property("age"), "7")
	}
	if got := y.plan("bread"); !slices.Equal(got, []string{"craft at my table bread 2"}) {
		t.Error(got)
	}
}

func TestNoFieldWhereSomebodyHasBuilt(t *testing.T) {
	for block, want := range map[string]bool{"farmland": false, "oak_fence": false, "oak_planks": false, "short_grass": true,
		"wheat[age=7]": false, "torch": true} {
		y := onField(t, grassland(), nil)
		water := y.pond()
		testworld.Put(y.Grid, water.Offset(5, 1, 2), block)
		if _, ok := homeOf(y.Bot); !ok {
			t.Fatal("no home")
		}
		if got := siteNear(y.Bot, y.home) != nil; got != want {
			t.Error(block, got)
		}
	}
}

func TestBringsTheWaterWithABucket(t *testing.T) {
	y := onField(t, grassland(), map[string]int{"stone_hoe": 1, "wheat_seeds": 10})
	if siteNear(y.Bot, y.home) != nil {
		t.Error("without water")
	}
	for x := -40; x <= 40; x++ { // it sees only the grass, and not the earth below
		for z := -40; z <= 40; z++ {
			y.Grid.Change(geom.Cell{X: x, Y: -1, Z: z}, blocks.UnseenID)
		}
	}
	y.gets("water_bucket")
	bot.State[sites](y.Bot).isDone = false
	f := siteNear(y.Bot, y.home)
	if f == nil || len(f.places) != 44 {
		t.Fatal(f)
	}
	if now := factsOf(y.Bot); !now.field.needsPour {
		t.Error("there is no water yet")
	}
	below := f.water.Offset(0, -1, 0)
	testworld.Put(y.Grid, below, "air")
	if holdsIt(&y.Grid.View, f.water) {
		t.Error("the water would flow into the cave")
	}
}

// What grows is under way, but the bot neither stays for it nor waits for it, and far away it does not think of it.
func TestDoesNotStayForItsField(t *testing.T) {
	y := onField(t, grassland(), map[string]int{"stone_hoe": 1, "wheat_seeds": 12})
	y.pond()
	y.does(plantField)
	y.wants("it counts on what has just been planted", factsOf(y.Bot).growsSoon(), 0)
	for earth := range placesOf(y.Bot).field.planted {
		y.grows(earth, 5)
	}
	now := factsOf(y.Bot)
	y.wants("under way", len(now.underWay), 1)
	y.wants("it stays", hasToStay(y.Bot), false)
	if got := y.plan("what comes", "fetch"); len(got) > 0 {
		t.Error("it waits for it", got)
	}
	y.wants("it counts on it", now.growsSoon(), 4*5)
	for earth := range placesOf(y.Bot).field.planted {
		y.grows(earth, 7)
	}
	if got := y.plan("fetch"); len(got) != 1 {
		t.Error(got)
	}
	y.Body.Position = middle(geom.Cell{X: 12, Y: 1, Z: 32})
	if got := y.plan("fetch"); len(got) > 0 {
		t.Error("it turns back for it", got)
	}
	y.Status.GameMode, y.Status.IsKnown, y.Status.Health, y.Status.Food = bot.Survival, true, 20, 6
	if got := y.plan("hunger"); len(got) == 0 || got[0] != "harvest my field" {
		t.Error("hungry, it goes there", got)
	}
	y.Status.Food = 20
	y.Body.Position = middle(geom.Cell{X: 75, Y: 1, Z: 75})
	for _, goal := range []string{"fetch", "field", "bread"} {
		if got := y.plan(goal); len(got) > 0 {
			t.Error("from far away", goal, got)
		}
	}
	y.wants("counts from afar", factsOf(y.Bot).growsSoon(), 0)
}

func TestRemembersItsField(t *testing.T) {
	y := onField(t, grassland(), map[string]int{"stone_hoe": 1, "wheat_seeds": 10})
	y.pond()
	y.does(plantField)
	p := placesOf(y.Bot)
	text, err := p.toJSON()
	if err != nil {
		t.Fatal(err)
	}
	again := &places{}
	if err := again.fromJSON(text); err != nil {
		t.Fatal(err)
	}
	if other, _ := json.Marshal(again.field.toFile()); again.field == nil || string(other) != string(mustBe(json.Marshal(p.field.toFile()))) {
		t.Error(string(other))
	}
	if len(again.field.planted) != 10 || len(again.field.places) != 44 {
		t.Error(again.field)
	}
}

func mustBe[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func TestPlanOfAField(t *testing.T) {
	ready := func() *life {
		l := newLife(t, withItems(settled, itemCounts{"cobblestone": 64, "stick": 4, "oak_planks": 10}))
		l.livesAt(10)
		l.field = growing{free: 44, needsHoe: true}
		return l
	}
	l := ready()
	got := textsOf(l.plan("field"))
	if !isInOrder(got, "get more wheat_seeds 10", "plant my field") || !slices.Contains(got, "craft at my table stone_hoe 1") {
		t.Error(got)
	}
	for name, change := range map[string]func(*life){
		"no home":              func(l *life) { l.hasHome = false },
		"not around":           func(l *life) { l.livesAt(40 * ticksWayHome) },
		"food is short now":    func(l *life) { l.stomach, l.has["beef"] = 8, 0 },
		"hurt":                 func(l *life) { l.isWeak = true },
		"no place":             func(l *life) { l.field.free = 0 },
		"no bucket any more":   func(l *life) { l.field.needsPour = true },
		"all plants are there": func(l *life) { l.field.plants = 20 },
		"a few plants":         func(l *life) { l.field.plants = fewSeeds }, // their seeds fill it
	} {
		l := ready()
		change(l)
		if got := textsOf(l.plan("field")); len(got) > 0 {
			t.Error(name, got)
		}
	}
	l = ready()
	l.refused["get more wheat_seeds"] = true
	l.wants(nextOf(l.plan("field")), "")
	l.refused["get more wheat_seeds"] = false
	l.has["wheat_seeds"] = 6 // that is enough to begin with, also while there is more grass
	if got := textsOf(l.plan("field")); got[len(got)-1] != "plant my field" {
		t.Error(got)
	}
}

func TestEatsWhatItHasGrownBeforeItHunts(t *testing.T) {
	harvests := func(ripe, wait int) arriving {
		return arriving{key: "harvest my field", gives: []plan.Amount{{Item: "wheat", Count: ripe}}, way: 50, wait: wait, grows: true}
	}
	hungry := func() *life {
		l := newLife(t, itemCounts{"oak_planks": 20})
		l.livesAt(50)
		l.stomach = 6
		return l
	}
	l := hungry()
	l.wants(nextOf(l.plan("hunger")), "get more meat 3")
	l.hasInChest(itemCounts{"bread": 9})
	l.wants(nextOf(l.plan("hunger")), "take out bread 5")
	l = hungry()
	l.underWay = []arriving{harvests(9, 0)}
	if got := textsOf(l.plan("hunger")); !isInOrder(got, "harvest my field", "craft at my table bread 3") {
		t.Error(got)
	}
	l.underWay = []arriving{harvests(9, 9000)} // it hunts when food is short now
	l.wants(nextOf(l.plan("hunger")), "get more meat 3")
	for wait, want := range map[int]int{0: 1, 9000: 0} { // also for somebody who wants wheat
		l.underWay = []arriving{harvests(9, wait)}
		if got := len(fetching(l.look(), &plan.Draft{}, "wheat", 3)); got != want {
			t.Error(wait, got)
		}
	}
}

// The field and its bread are no reason to come home: the bot takes them for its reserve when it is around.
func TestDoesNotTurnBackForAReserve(t *testing.T) {
	const meat = "explore" // for animals
	for _, c := range []struct {
		blocks int // from its home
		want   string
	}{{5, "take out bread 7"}, {20, "take out bread 7"}, {40, meat}, {110, meat}, {400, meat}} {
		l := newLife(t, withItems(settled, itemCounts{"beef": 7}))
		l.livesAt(c.blocks * ticksWayHome)
		l.isAtHome = c.blocks <= nearHome
		l.seesMeat = false // so that to hunt takes long
		l.hasInChest(itemCounts{"bread": 7})
		if got := nextOf(l.plan("food")); got != c.want {
			t.Error(c.blocks, got)
		}
		l.chests.toItem = map[string]int{"bread": 10} // another chest, where it works
		l.wants(nextOf(l.plan("food")), "take out bread 7")
	}
	for isLittle, want := range map[bool]string{true: meat, false: "harvest my field"} {
		l := newLife(t, withItems(settled, itemCounts{"beef": 7}))
		l.livesAt(200)
		l.seesMeat = false
		l.underWay = []arriving{{key: "harvest my field", gives: []plan.Amount{{Item: "wheat", Count: 3}}, way: 100, grows: true, isLittle: isLittle}}
		l.wants(nextOf(l.plan("food")), want)
		l.has["beef"], l.stomach = 0, 8 // what it needs now is worth each way
		l.wants(nextOf(l.plan("hunger")), "harvest my field")
	}
}

func TestPlantsMoreOnlyWhenItIsWorthTheWay(t *testing.T) {
	for _, c := range []struct {
		blocks, free int
		isPlanted    bool
	}{{5, 1, false}, {5, 10, true}, {20, 5, false}, {20, 10, true}, {23, 30, true}, {40, 30, false}, {60, 1, false}} {
		l := newLife(t, withItems(settled, itemCounts{"wheat_seeds": 40, "stone_hoe": 1}))
		l.livesAt(c.blocks * ticksWayHome)
		l.field = growing{free: c.free, plants: 44 - c.free, way: c.blocks * ticksForBlock}
		if got := nextOf(l.plan("field")); (got == "plant my field") != c.isPlanted {
			t.Error(c, got)
		}
	}
}

func TestFillsItsStockFromTheFieldOnlyWhenThatIsAround(t *testing.T) {
	const near, far = 10 * ticksWayHome, 300 * ticksWayHome
	for _, c := range []struct {
		name             string
		home             int
		bread, soon, way int
		want             string
	}{
		{"no field", near, 0, 0, 0, "get more meat 3"},
		{"bread at home", near, 12, 0, 0, "take out bread 7"},
		{"bread far away", far, 12, 0, 0, "explore"}, // for animals
		{"a few plants", near, 0, 9, 50, "get more meat 3"},
		{"many plants", near, 0, 44, 50, ""},
		{"many plants far away", 50 * ticksWayHome, 0, 44, 50 * ticksForBlock, "get more meat 3"},
	} {
		l := newLife(t, withItems(settled, itemCounts{"beef": 9, "oak_log": 32, "cobblestone": 64}))
		l.livesAt(c.home)
		l.isAtHome = c.home <= nearHome*ticksWayHome
		l.seesMeat = c.want != "explore"
		l.isBurning = true // so it cannot cook
		l.hasInChest(itemCounts{"bread": c.bread})
		if c.soon > 0 {
			l.underWay = []arriving{{key: "wait for my field", gives: []plan.Amount{{Item: "wheat", Count: c.soon}}, way: c.way, wait: 5000, grows: true}}
		}
		if got := nextOf(l.plan("stock")); got != c.want {
			t.Error(c.name, got)
		}
	}
}

// An empty bucket is of use only when the bot knows where there is water.
func TestPlansNoFieldWithAnEmptyBucketAndNoWater(t *testing.T) {
	y := onField(t, grassland(), map[string]int{"stone_hoe": 1, "wheat_seeds": 10, "bucket": 1})
	if f := siteNear(y.Bot, y.home); f != nil {
		t.Error("there is no water", f.water)
	}
	testworld.Put(y.Grid, feetOf(y.Bot).Offset(-35, -1, 0), "water") // too far from the home for a field there
	bot.State[sites](y.Bot).isDone = false
	if f := siteNear(y.Bot, y.home); f == nil || isWaterSource(y.Grid.At(f.water)) {
		t.Error("it can bring the water", f)
	}
}

// An hour long a bot with 32 iron made no field beside a river between hills, and did not say why.
func TestKnowsThatItLacksABucket(t *testing.T) {
	y := onField(t, grassland(), map[string]int{"stone_hoe": 1, "wheat_seeds": 10, "iron_ingot": 3})
	var log bytes.Buffer
	logbook.AddOutput(&log)
	again := func() { bot.State[sites](y.Bot).isDone = false }
	y.wants("without any water", factsOf(y.Bot).field.needsBucket, false)
	river := y.home.Entrance.Offset(30, 0, 0) // too far from the home for a field there
	river.Y = 0
	testworld.Put(y.Grid, river, "water")
	for range 3 {
		again()
		y.wants("now it needs one", factsOf(y.Bot).field.needsBucket, true)
	}
	if got := strings.Count(log.String(), "and I have no bucket"); got != 1 || strings.Count(log.String(), "no water near") != 1 {
		t.Error("it says it once:", log.String())
	}
	if got := y.plan("field", "bucket"); !slices.Equal(got, []string{"craft at my table bucket 1"}) {
		t.Error(got)
	}
	y.gets("bucket") // it sees at once that it has one
	if got := y.plan("field", "bucket"); !slices.Equal(got, []string{"plant my field"}) {
		t.Error(got)
	}
	now := factsOf(y.Bot).field
	if f := siteNear(y.Bot, y.home); now.way != ticksToWalk(y.Bot, river)+int(river.Distance(f.water)*ticksForBlock) {
		t.Error("the way goes over the water", now.way)
	}
	y.Inventory.Slots = [len(y.Inventory.Slots)]protocol.Stack{}
	y.pond() // with level water it needs none
	again()
	y.wants("by the pond", factsOf(y.Bot).field.needsBucket, false)
}

// The iron is for the tools and the armor first.
func TestMakesItsBucketAfterTheArmor(t *testing.T) {
	l := newLife(t, withItems(settled, itemCounts{"cobblestone": 64, "stick": 4, "oak_log": 32, "torch": 16, "iron_ingot": 3, "coal": 8}))
	l.livesAt(10)
	l.field = growing{needsBucket: true}
	if got := textsOf(l.plan()); !isInOrder(got, "craft at my table iron_pickaxe 1", "craft at my table iron_boots 1", "craft at my table bucket 1") {
		t.Error(got)
	}
	for _, item := range []string{"iron_pickaxe", "iron_sword", "iron_axe", "iron_helmet", "iron_chestplate", "iron_leggings", "iron_boots", "shield"} {
		l.has[item] = 1
	}
	if got := textsOf(l.plan()); !slices.Contains(got, "craft at my table bucket 1") {
		t.Error(got)
	}
	l.field.needsBucket = false
	if got := textsOf(l.plan()); slices.Contains(got, "craft at my table bucket 1") {
		t.Error("nobody needs it", got)
	}
}

// A bucket is made in a moment, so it came before the logs for the iron pickaxe, out of its 3 ingots.
func TestMakesNoBucketOfTheIronForItsTools(t *testing.T) {
	iron := []string{"iron_pickaxe", "iron_sword", "iron_axe", "shield"}
	armor := []string{"iron_helmet", "iron_chestplate", "iron_leggings", "iron_boots"}
	for _, c := range []struct {
		name string
		has  []string
		logs int
		want string
	}{
		{"no pickaxe, few logs", nil, 3, "craft stick 2"}, // that is for the pickaxe
		{"no pickaxe, no logs", nil, 0, "craft stick 2"},
		{"no armor", iron, 3, "get more logs 29"},
		{"nothing else to make of iron", append(iron, armor...), 3, "craft at my table bucket 1"},
	} {
		l := newLife(t, withItems(settled, itemCounts{"cobblestone": 64, "torch": 16, "iron_ingot": 3, "coal": 8, "oak_log": c.logs}))
		for _, item := range append(c.has, "stone_pickaxe", "stone_sword", "stone_axe") {
			l.has[item] = 1
		}
		l.livesAt(10)
		l.hasChest, l.field = true, growing{needsBucket: true}
		made := l.ask(plan.Question{Together: len(basicGoals)})
		if got := nextOf(made); got != c.want {
			t.Errorf("%s: %s instead of %s; %v", c.name, got, c.want, made)
		}
	}
}

// inGrass is a homestead with grass at these cells, where each so many of it drop a seed.
func inGrass(t *testing.T, each int, grass ...geom.Cell) *homestead {
	y := onField(t, grassland(), nil)
	for _, cell := range grass {
		testworld.Put(y.Grid, cell, "short_grass")
	}
	cut := 0
	y.dropsFrom = func(state *blocks.State) []string {
		if cut++; state.Name == "short_grass" && cut%each == 0 {
			return []string{"wheat_seeds"}
		}
		return nil
	}
	return y
}

func (y *homestead) cut() (count int) {
	for _, name := range y.broken {
		if name == "short_grass" {
			count++
		}
	}
	return count
}

// Two bots walked for 2,900 and 6,500 ticks from one plant to the next, for 10 seeds.
func TestGetsOnlyTheSeedsThatAreWorthTheirTime(t *testing.T) {
	var single, sparse, dense []geom.Cell
	for x := -3; x <= 3; x++ {
		for z := 1; z <= 4; z++ {
			single = append(single, geom.Cell{X: 17 * x, Y: 1, Z: 17 * z})
		}
		for z := 3; z <= 6; z++ {
			sparse = append(sparse, geom.Cell{X: 7 * x, Y: 1, Z: 7 * z})
		}
		for z := 20; z < 40; z++ {
			dense = append(dense, geom.Cell{X: x, Y: 1, Z: z})
		}
	}
	for name, c := range map[string]struct {
		grass       []geom.Cell
		seeds, cuts int
	}{"one here and there": {single, 2, 5}, "far apart": {sparse, fewSeeds, 2 * fewSeeds}, "close together": {dense, firstSeeds, 2 * firstSeeds}} {
		y := inGrass(t, 2, c.grass...)
		outcome := y.does(func(j *bot.Job) { getSeeds(j, &crops[0], firstSeeds) })
		if (outcome.Reason == "") != (c.seeds == firstSeeds) {
			t.Error(name, outcome)
		}
		y.wants(name+": seeds", y.held("wheat_seeds"), c.seeds)
		y.wants(name+": plants", y.cut(), c.cuts)
	}
}

// One plant on the other side of a mountain took 1,481 ticks.
func TestLeavesGrassWithALongWay(t *testing.T) {
	behind, open := geom.Cell{X: 0, Y: 1, Z: 16}, geom.Cell{X: 0, Y: 1, Z: 23}
	for _, isOpen := range []bool{false, true} {
		y := inGrass(t, 1, behind)
		fill(y.Grid, -40, 1, 14, 40, 6, 14, "stone")
		if isOpen {
			testworld.Put(y.Grid, behind, "air")
			testworld.Put(y.Grid, open, "short_grass")
			fill(y.Grid, -40, 1, 14, 40, 6, 14, "air")
		}
		y.Apply(protocol.PlayerPosition{Position: middle(geom.Cell{X: 0, Y: 1, Z: 12})})
		y.does(func(j *bot.Job) { getSeeds(j, &crops[0], firstSeeds) })
		y.wants("seeds", y.held("wheat_seeds"), map[bool]int{false: 0, true: 1}[isOpen])
	}
}

// With a few plants the harvest pays by the seeds, which fill the field. Otherwise a small beginning would stay small.
func TestHarvestsASmallFieldForItsSeeds(t *testing.T) {
	y := onField(t, grassland(), map[string]int{"stone_hoe": 1, "wheat_seeds": 4})
	y.pond()
	y.does(plantField)
	f := placesOf(y.Bot).field
	for earth := range f.planted {
		y.grows(earth, 7)
	}
	y.Body.Position = middle(f.water.Offset(0, 1, 12))
	if got := y.plan("fetch"); !slices.Equal(got, []string{"harvest my field"}) {
		t.Error(got)
	}
	f.places = slices.DeleteFunc(f.places, func(c geom.Cell) bool { return !f.planted[c] }) // there is no room for more
	if got := y.plan("fetch"); len(got) > 0 {
		t.Error("it is not worth the way", got)
	}
}

// After a crash the bot would not know its own plants.
func TestSavesItsFieldAtOnce(t *testing.T) {
	y := onField(t, grassland(), map[string]int{"stone_hoe": 1, "wheat_seeds": 10})
	file := MemoryFile(t.TempDir(), "::1", 25565, "bot")
	Memory(file)(y.Bot)
	y.pond()
	y.Ticks = saveEvery // just saved
	y.does(plantField)
	if y.Ticks >= 2*saveEvery-1 {
		t.Fatal("too late to show it", y.Ticks)
	}
	y.ticks(1)
	saved := &places{}
	for range 100 { // it is written on another thread
		if text, err := os.ReadFile(file); err == nil && saved.fromJSON(text) == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if saved.field == nil || len(saved.field.planted) != 10 {
		t.Error("not saved", saved.field)
	}
}

// The table against the data of the game.
func TestCrops(t *testing.T) {
	for _, c := range crops {
		state := firstStates()[c.block]
		ages := state.Values("age")
		if ages[len(ages)-1] != c.ripe || firstStates()[c.on] == nil || c.isRipe(state) {
			t.Error(c, ages)
		}
		for _, item := range []string{c.seed, c.gives, c.makes} {
			named("item:" + item)
		}
		if !cropAt(state).isRipe(state.With("age", c.ripe)) {
			t.Error(c)
		}
		if _, ok := some(1, c.makes).Food(); !ok {
			t.Error("nobody eats", c.makes)
		}
	}
}

func BenchmarkSiteForAField(b *testing.B) {
	t := &testing.T{}
	y := onField(t, grassland(), map[string]int{"water_bucket": 1})
	for b.Loop() {
		bot.State[sites](y.Bot).isDone = false
		if siteNear(y.Bot, y.home) == nil {
			b.Fatal("no site")
		}
	}
}
