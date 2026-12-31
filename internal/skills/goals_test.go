package skills

import (
	"context"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/plan"
)

// life is a bot without a world: it has things, and each step of a plan gives what it would give in the game.
type life struct {
	facts
	t       *testing.T
	refused map[string]bool
	done    []string
}

type itemCounts = map[string]int

func newLife(t *testing.T, has itemCounts) *life {
	return &life{t: t, refused: map[string]bool{}, facts: facts{has: withItems(has), freeSlots: 20,
		sheep: itemCounts{}, forRoom: append([]string{"dirt", "cobblestone"}, plankNames...),
		forHome: append([]string{"cobblestone"}, plankNames...)}}
}

func (l *life) look() facts {
	f := l.facts
	f.has = maps.Clone(l.has)
	f.food = 3*l.has["beef"] + l.food
	f.refused = l.refused
	return f
}

func (l *life) plan(goals ...string) *plan.Plan {
	return l.ask(plan.Question{Goals: goals, Together: 99})
}

func (l *life) ask(q plan.Question) *plan.Plan {
	l.t.Helper()
	q.Has, q.Refused, q.Stored = maps.Clone(l.has), l.refused, l.stored()
	made := newPlanner().Make(context.Background(), l.look(), q)
	if len(made.Bugs) > 0 {
		l.t.Fatal(made.Bugs)
	}
	return made
}

func textsOf(made *plan.Plan) (out []string) {
	for _, step := range made.Steps() {
		out = append(out, step.String())
	}
	return out
}

func nextOf(made *plan.Plan) string {
	step, ok := made.Next()
	if !ok {
		return ""
	}
	return step.String()
}

// do it as the game would: with the code that chooses what the bot puts to which place, on a world with birches only.
func (l *life) do(step plan.Step) {
	l.t.Helper()
	l.done = append(l.done, step.String())
	what := step.Key[strings.LastIndex(step.Key, " ")+1:]
	switch {
	case strings.HasPrefix(step.Key, "craft at my table"):
		if l.has[plan.Table] == 0 && !l.isAtHome {
			l.t.Fatalf("no table for %v", step)
		}
		l.craft(what, step.Count, true)
	case strings.HasPrefix(step.Key, "craft"):
		l.craft(what, step.Count, false)
	case step.Key == "get more logs":
		l.has["birch_log"] += step.Count
	case step.Key == "get more meat":
		l.has["beef"] += step.Count
	case step.Key == "explore":
		l.sheep["white_wool"] = 3
	case strings.HasPrefix(step.Key, "get more"):
		l.has[what] += step.Count
	default:
		l.t.Fatalf("what is %v?", step)
	}
}

func (l *life) craft(item string, count int, hasTable bool) {
	l.t.Helper()
	for made := 0; made < count; {
		best, ok := chooseMaking(plan.Recipes(item, hasTable), count-made, 640, l.has)
		if !ok {
			l.t.Fatalf("cannot craft %s, it has %v and did %q", item, l.has, l.done)
		}
		for _, goes := range best.goes {
			l.has[goes.item] -= best.times
		}
		l.has[item] += best.each * best.times
		made += best.each * best.times
	}
	maps.DeleteFunc(l.has, func(_ string, count int) bool { return count == 0 })
}

func (l *life) live(goals ...string) {
	l.t.Helper()
	for range 60 {
		step, ok := l.plan(goals...).Next()
		if !ok {
			return
		}
		l.do(step)
	}
	l.t.Fatalf("it never ends: %q", l.done)
}

func (l *life) count(names []string) (count int) {
	for _, name := range names {
		count += l.has[name]
	}
	return count
}

func (l *life) hasAll() bool {
	return l.count(plankNames) >= planksForHut && l.count(itemsEnding("_sword")) > 0 && l.count(itemsEnding("_axe")) > 0
}

var hasTools = itemCounts{"oak_planks": 10, "wooden_sword": 1, "wooden_axe": 1}

func withItems(all ...itemCounts) itemCounts {
	out := itemCounts{}
	for _, some := range all {
		maps.Copy(out, some)
	}
	return out
}

func BenchmarkPlan(b *testing.B) {
	planner := newPlanner()
	for name, has := range map[string]itemCounts{"nothing": {}, "wood": withItems(hasTools, itemCounts{"beef": 10, "white_bed": 1, "crafting_table": 1})} {
		for _, together := range []int{4, 99} {
			b.Run(fmt.Sprint(name, together), func(b *testing.B) {
				l := newLife(nil, has)
				trials := 0
				for b.Loop() {
					made := planner.Make(context.Background(), l.look(), plan.Question{Has: has, Together: together})
					trials = made.Trials
				}
				b.ReportMetric(float64(trials), "ways")
			})
		}
	}
}

func (l *life) wants(got, wanted string) {
	l.t.Helper()
	if got != wanted {
		l.t.Errorf("%q instead of %q, with %v", got, wanted, l.has)
	}
}

// 10 planks for the hut, and 11 for a table, 4 sticks, a sword and an axe: 6 logs, all of them at once.
func TestPlansANewWorld(t *testing.T) {
	l := newLife(t, nil)
	l.wants(nextOf(l.plan("hut", "tools")), "get more logs 6")
	l.live("hut", "tools")
	if !l.hasAll() || strings.Count(strings.Join(l.done, ","), "get more") != 1 {
		t.Error(l.has, l.done)
	}
}

func TestPlansOnlyWhatIsMissing(t *testing.T) {
	stone := itemCounts{"stone_sword": 1, "stick": 2, "crafting_table": 1}
	for _, test := range []struct {
		has  itemCounts
		want string
	}{
		{itemCounts{"birch_log": 6}, "craft birch_planks 10"}, // oak stands for all trees only while it has none
		{hasTools, ""}, {withItems(hasTools, itemCounts{"oak_planks": 9}), "get more logs 1"},
		{withItems(hasTools, itemCounts{"oak_planks": 6, "oak_log": 1}), "craft oak_planks 4"},
		{withItems(stone, itemCounts{"oak_planks": 10}), "get more logs 1"},
		{withItems(stone, itemCounts{"oak_planks": 13}), "craft at my table wooden_axe 1"},
	} {
		l := newLife(t, test.has)
		l.wants(nextOf(l.plan("hut", "tools")), test.want)
	}
}

func TestToolsDoNotUseThePlanksOfTheHut(t *testing.T) {
	l := newLife(t, itemCounts{"oak_planks": 10, "crafting_table": 1, "stick": 4})
	l.live("hut", "tools")
	if !l.hasAll() || l.done[0] != "get more logs 2" {
		t.Error(l.has, l.done)
	}
	l = newLife(t, itemCounts{"oak_planks": 10, "crafting_table": 1, "white_wool": 3})
	l.wants(nextOf(l.plan("hut", "bed")), "get more logs 1")
}

func TestDamagedToolIsAToolButNoMaterial(t *testing.T) {
	l := newLife(t, itemCounts{"oak_planks": 10, "wooden_sword": 1})
	axe := itemCounts{"iron_axe": 1}
	l.wants(nextOf(l.ask(plan.Question{Goals: []string{"hut", "tools"}, Special: axe})), "")
	p := newPlanner()
	p.Goal("melts it", func(facts) []plan.Way { return []plan.Way{{plan.Have{Items: []string{"iron_axe"}, Count: 1}}} })
	q := plan.Question{Has: l.has, Special: axe, Refused: map[string]bool{"craft at my table iron_axe": true},
		Goals: []string{"melts it"}, Together: 1}
	if made := p.Make(context.Background(), l.look(), q); len(made.NoWay) != 1 {
		t.Error(made)
	}
}

// Each wool can be dyed from each other one.
func TestDoesNotGoInCirclesWithDyes(t *testing.T) {
	l := newLife(t, withItems(hasTools, itemCounts{"crafting_table": 1, "white_dye": 3, "red_wool": 2, "blue_wool": 1}))
	if got := textsOf(l.plan("bed")); !slices.Equal(got, []string{"craft white_wool 3", "craft at my table white_bed 1"}) {
		t.Error(got)
	}
	for _, name := range itemsEnding("_dye") {
		l.has[name] = 64
	}
	l.has = withItems(l.has, itemCounts{"red_wool": 1})
	delete(l.has, "blue_wool")
	l.refused["explore"] = true
	if made := l.plan("bed"); made.Trials > 3000 || len(made.Steps()) > 0 {
		t.Error(made, made.Trials)
	}
}

func TestLeavesOutWhatDidNotWork(t *testing.T) {
	l := newLife(t, itemCounts{"oak_log": 9, "crafting_table": 1})
	if got := strings.Join(textsOf(l.plan("hut", "tools")), ","); !strings.Contains(got, "craft stick 1") {
		t.Error(got)
	}
	l.refused["craft stick"] = true
	if got := textsOf(l.plan("hut", "tools")); !slices.Equal(got, []string{"craft oak_planks 10"}) {
		t.Error(got)
	}
}

// What it plans can always be crafted, from anything, and it is quick with everything.
func TestGetsThereFromAnything(t *testing.T) {
	for seed := range 200 {
		r := rand.New(rand.NewPCG(uint64(seed), 1))
		has := itemCounts{}
		names := append([]string{"stick", "birch_planks", "oak_log", "red_dye", "white_dye", "red_wool"}, gamedata.Items...)
		for range 9 {
			has[names[r.IntN(6+r.IntN(len(names)-6))]] = 1 + r.IntN(5)
		}
		l := newLife(t, has)
		if made := l.plan(); made.Trials > 1500 || len(made.Steps()) == 0 {
			t.Error(seed, made, made.Trials)
		}
		l.live("hut", "tools", "bed")
		if !l.hasAll() || l.count(itemsEnding("_bed")) == 0 {
			t.Error(seed, l.has, l.done)
		}
	}
}

func TestColourOfTheBed(t *testing.T) {
	for _, test := range []struct {
		held, sheep itemCounts
		want        string
	}{
		{nil, itemCounts{"white_wool": 1, "red_wool": 3}, "get more red_wool 3"}, {nil, itemCounts{"white_wool": 1, "red_wool": 2}, "explore"},
		{nil, nil, "explore"}, {itemCounts{"white_wool": 1}, itemCounts{"white_wool": 2}, "get more white_wool 2"},
		{itemCounts{"red_wool": 3}, nil, "craft at my table red_bed 1"},
		{itemCounts{"red_wool": 2, "white_wool": 1}, itemCounts{"white_wool": 2, "red_wool": 1}, "get more red_wool 1"},
		{itemCounts{"red_wool": 1}, itemCounts{"white_wool": 1, "red_wool": 1}, "explore"},
		{itemCounts{"blue_bed": 1}, itemCounts{"white_wool": 3}, ""},
	} {
		l := newLife(t, withItems(itemCounts{"oak_planks": 13, "crafting_table": 1}, test.held))
		l.sheep = test.sheep
		l.wants(nextOf(l.plan("hut", "bed")), test.want)
	}
}

func TestGoesBackForItsBed(t *testing.T) {
	l := newLife(t, itemCounts{"oak_planks": 13, "crafting_table": 1})
	l.bed, l.toBed = "red_bed", 45
	l.wants(nextOf(l.plan("bed")), "take my bed")
}

func TestPlansFood(t *testing.T) {
	for beef, want := range map[int]string{8: "", 7: "get more meat 3"} {
		l := newLife(t, itemCounts{"beef": beef})
		l.wants(nextOf(l.plan("food")), want)
	}
}

func isInOrder(all []string, wanted ...string) bool {
	last := -1
	for _, text := range wanted {
		at := slices.Index(all, text)
		if at <= last {
			return false
		}
		last = at
	}
	return true
}

var settled = withItems(hasTools, itemCounts{"beef": 20, "white_bed": 1, "crafting_table": 1, "dirt": 20})

// What the game needs for each: stone does not come without a pickaxe, nor iron without one of stone.
func TestPlansFromAWoodenPickaxeToArmor(t *testing.T) {
	l := newLife(t, settled)
	if got := textsOf(l.plan()); !isInOrder(got, "craft at my table wooden_pickaxe 1", "get more cobblestone 3",
		"craft at my table stone_pickaxe 1", "craft at my table stone_axe 1", "craft torch 16", "craft at my table furnace 1",
		"get more raw_iron 3", "smelt at my furnace iron_ingot 3", "fetch iron_ingot", "craft at my table iron_pickaxe 1",
		"craft at my table iron_chestplate 1", "craft at my table iron_boots 1") {
		t.Errorf("%q", got)
	}
	for _, pickaxe := range []string{"wooden_pickaxe", "golden_pickaxe"} { // with these the ore breaks and drops nothing
		l := newLife(t, itemCounts{pickaxe: 1, "crafting_table": 1, "stick": 9, "oak_planks": 9})
		if got := textsOf(l.plan("iron tools")); !isInOrder(got, "craft at my table stone_pickaxe 1", "get more raw_iron 3") {
			t.Errorf("%q", got)
		}
	}
}

func (l *life) nextGoals() *plan.Plan { return l.ask(plan.Question{Together: len(basicGoals)}) }

// The wood for the first tools, not that for all it will ever need. Each goal waits for those before it.
func TestASwordBeforeAStock(t *testing.T) {
	l := newLife(t, nil)
	l.wants(nextOf(l.nextGoals()), nextOf(l.plan(basicGoals...)))
	l = newLife(t, withItems(settled, itemCounts{"dirt": 0}))
	if got := textsOf(l.nextGoals()); !slices.Equal(got, []string{"get more logs 5", "craft oak_planks 20"}) { // quicker than earth
		t.Errorf("%q", got)
	}
	l = newLife(t, settled)
	got := strings.Join(textsOf(l.nextGoals()), ", ")
	if !strings.Contains(got, "craft at my table stone_pickaxe 1") || strings.Contains(got, "torch") || strings.Contains(got, "iron") {
		t.Error(got)
	}
}

// The blocks for the night are not used up for the tools, so that it does not go for two or three new ones each time.
func TestKeepsTheBlocksForItsShelter(t *testing.T) {
	l := newLife(t, withItems(settled, itemCounts{"dirt": 0, "oak_planks": 30}))
	l.wants(nextOf(l.nextGoals()), "get more logs 2")
	l.live("hut", "tools", "bed", "shelter", "stone tools")
	if l.count(plankNames) < planksForHut+blocksForRoom {
		t.Error(l.has)
	}
}

// A chestplate needs 8 ingots, all four pieces 24.
func TestMakesArmorAsSoonAsThereIsIronForAPiece(t *testing.T) {
	l := newLife(t, itemCounts{"iron_ingot": 10, "crafting_table": 1})
	armor := plan.Question{Goals: armors}
	l.wants(l.ask(armor).String(), "craft at my table iron_chestplate 1; 60 ticks")
	l = newLife(t, itemCounts{"iron_ingot": 2, "iron_chestplate": 1, "crafting_table": 1, "stone_pickaxe": 1, "furnace": 1, "coal": 9})
	l.wants(nextOf(l.ask(armor)), "get more raw_iron 5") // for the leggings only
}

func TestMakesCharcoalWhenThereIsNoCoal(t *testing.T) {
	l := newLife(t, itemCounts{"wooden_pickaxe": 1, "stick": 4, "oak_planks": 4, "crafting_table": 1})
	if got := textsOf(l.plan("torches")); !slices.Contains(got, "get more coal 4") {
		t.Errorf("%q", got)
	}
	l.refused["get more coal"] = true
	if got := textsOf(l.plan("torches")); !isInOrder(got, "smelt at my furnace charcoal 4", "fetch charcoal", "craft torch 16") {
		t.Errorf("%q", got)
	}
}

// ---- while something is under way

func (l *life) smelts(count, way, wait int) {
	l.underWay = []arriving{{key: "fetch iron_ingot at <9 64 0>", way: way, wait: wait,
		gives: []plan.Amount{{Item: "iron_ingot", Count: count}, {Item: "furnace", Count: 1}}}}
}

var forIron = withItems(settled, itemCounts{"stone_pickaxe": 1, "stone_sword": 1, "stone_axe": 1, "torch": 16, "oak_log": 40,
	"cobblestone": 90, "coal": 5, "stick": 9})

// It counts on the iron and does not get other iron. Meanwhile it does what does not need it, but does not go far away.
func TestDoesOtherThingsWhileIronIsSmelted(t *testing.T) {
	l := newLife(t, forIron)
	l.smelts(8, 50, 1500)
	made := l.ask(plan.Question{Together: len(basicGoals), Stays: true})
	if got := textsOf(made); got[0] != "fetch iron_ingot at <9 64 0>" || got[1] != "craft at my table iron_pickaxe 1" {
		t.Errorf("%q", got)
	}
	l.wants(nextOf(made), "get more raw_iron 8") // for the chestplate
	l.smelts(8, 50, 0)
	l.wants(nextOf(l.nextGoals()), "fetch iron_ingot at <9 64 0>")
	l.smelts(8, 50, plan.ShortWait)
	l.wants(nextOf(l.nextGoals()), "fetch iron_ingot at <9 64 0>")
}

func TestWaitsOnlyWhenNothingElseCanBeDone(t *testing.T) {
	l := newLife(t, forIron)
	l.smelts(8, 50, 1500)
	for _, what := range []string{"logs", "cobblestone", "coal", "raw_iron", "meat"} {
		l.refused["get more "+what] = true
	}
	l.wants(nextOf(l.ask(plan.Question{Together: 4, Stays: true})), "fetch iron_ingot at <9 64 0>") // and not new land
	l.underWay = nil
	l.wants(nextOf(l.nextGoals()), "explore")
}

// The iron that comes is enough for one of the three tools, and there is no other now.
func TestMakesTheToolsThatItCan(t *testing.T) {
	l := newLife(t, forIron)
	l.smelts(3, 50, 1500)
	l.refused["get more raw_iron"] = true
	if got := textsOf(l.nextGoals())[:2]; !slices.Equal(got, []string{"fetch iron_ingot at <9 64 0>", "craft at my table iron_pickaxe 1"}) {
		t.Errorf("%q", got)
	}
}

// Three pieces are coming and eight are needed: only the rest is new.
func TestCountsOnAPartThatIsComing(t *testing.T) {
	l := newLife(t, forIron)
	l.smelts(3, 50, 300)
	got := textsOf(l.plan("chestplate"))
	if !slices.Contains(got, "get more raw_iron 5") || !slices.Contains(got, "fetch iron_ingot at <9 64 0>") {
		t.Errorf("%q", got)
	}
}

func TestFetchesWhatIsReadyBeforeItGoesAway(t *testing.T) {
	l := newLife(t, forIron)
	l.has = withItems(l.has, itemCounts{"iron_pickaxe": 1, "iron_sword": 1, "iron_axe": 1, "iron_chestplate": 1, "iron_leggings": 1,
		"iron_helmet": 1, "iron_boots": 1})
	l.smelts(3, 50, 0)
	l.wants(nextOf(l.nextGoals()), "fetch iron_ingot at <9 64 0>")
	l.smelts(3, 5000, 0) // too far for what nobody needs
	if got := nextOf(l.nextGoals()); strings.HasPrefix(got, "fetch") {
		t.Error(got)
	}
}

// ---- never idle

// With all that it wants it gets more, a little of each, and then looks at new land.
func TestIsNeverIdle(t *testing.T) {
	l := newLife(t, withItems(forIron, itemCounts{"iron_pickaxe": 1, "iron_sword": 1, "iron_axe": 1, "iron_chestplate": 1,
		"iron_leggings": 1, "iron_helmet": 1, "iron_boots": 1}))
	l.has["coal"] = 7
	for _, want := range []string{"get more raw_iron 8", "get more coal 8", "get more logs 16"} {
		got := nextOf(l.nextGoals())
		if want == "get more raw_iron 8" && got == "get more coal 8" { // they take the same time
			want = got
		}
		if !strings.HasPrefix(got, "get more") {
			t.Fatal(got, want)
		}
		l.do(mustNext(l.nextGoals()))
	}
	l.freeSlots = 2
	l.wants(nextOf(l.nextGoals()), "explore")
}

// It has its first stock of all but the coal, and there is no coal. So it gets a second stock of the rest.
func TestGetsMoreOfTheRest(t *testing.T) {
	l := newLife(t, itemCounts{"oak_log": 32, "cobblestone": 64, "raw_iron": 16})
	l.refused["get more coal"] = true
	var got []string
	for _, way := range moreStock(l.look()) {
		got = append(got, way[len(way)-1].(plan.Step).Key)
	}
	if !slices.Contains(got, "get more logs") || slices.Contains(got, "get more coal") {
		t.Error(got)
	}
}

func mustNext(made *plan.Plan) plan.Step { step, _ := made.Next(); return step }

// ---- at home

func (l *life) livesAt(ticks int) { l.hasHome, l.isAtHome, l.toHome = true, true, ticks }

func (l *life) hasInChest(has itemCounts) { l.hasChest, l.chest = true, has }

func TestMakesNoTableBesideThatOfItsHome(t *testing.T) {
	for _, name := range []string{plan.Table, "furnace"} {
		l := newLife(t, itemCounts{"oak_planks": 20, "cobblestone": 20, "raw_iron": 3, "coal": 3, "stick": 4, "wooden_pickaxe": 1})
		makes := func() bool {
			return slices.ContainsFunc(textsOf(l.plan("iron tools")), func(text string) bool { return strings.HasSuffix(text, " "+name+" 1") })
		}
		if !makes() {
			t.Error("without a home it needs one", name)
		}
		l.livesAt(10)
		if makes() {
			t.Error("it makes another", name)
		}
		l.isAtHome = false
		if !makes() {
			t.Error("far from home it needs one", name)
		}
	}
}

func TestPlacesAChestWhenItHasAHome(t *testing.T) {
	l := newLife(t, itemCounts{"oak_planks": 8})
	l.wants(nextOf(l.plan("chest")), "")
	l.livesAt(10)
	if got := textsOf(l.plan("chest")); got[len(got)-1] != "place my chest" {
		t.Error(got)
	}
	l.hasInChest(nil)
	l.wants(nextOf(l.plan("chest", "order")), "")
	l.isTooFull = true
	l.wants(nextOf(l.plan("chest", "order")), "put away")
}

func TestTakesItOutRatherThanToDig(t *testing.T) {
	l := newLife(t, itemCounts{"beef": 64, "wooden_pickaxe": 1})
	l.livesAt(100)
	l.hasInChest(itemCounts{"cobblestone": 64, "oak_log": 40})
	if got := textsOf(l.plan("stock")); !slices.Equal(got, []string{"take out oak_log 32", "take out cobblestone 64"}) {
		t.Errorf("%q", got)
	}
	l.hasInChest(itemCounts{"cobblestone": 60, "oak_log": 40})
	if got := textsOf(l.plan("stock")); !slices.Contains(got, "get more cobblestone 4") || !slices.Contains(got, "take out cobblestone 60") {
		t.Errorf("%q", got)
	}
}

// Also what it could not get in any other way.
func TestTakesOutWhatItCannotMake(t *testing.T) {
	l := newLife(t, withItems(hasTools, itemCounts{"beef": 20}))
	l.livesAt(100)
	p := newPlanner()
	p.Goal("shiny", func(facts) []plan.Way { return []plan.Way{{plan.Tool("diamond")}} })
	l.hasInChest(itemCounts{"diamond": 2})
	made := p.Make(context.Background(), l.look(), plan.Question{Has: l.has, Stored: l.stored(), Goals: []string{"shiny"}})
	l.wants(nextOf(made), "take out diamond 1")
}

func TestBuildsAHomeOnlyInTime(t *testing.T) {
	l := newLife(t, withItems(settled, itemCounts{"oak_planks": 250, "torch": 9, "furnace": 1, "cobblestone": 9}))
	l.wants(nextOf(l.plan("home")), "")
	l.canBuild = true
	if got := textsOf(l.plan("home")); got[len(got)-1] != "build my home" || strings.Contains(strings.Join(got, ","), "get") {
		t.Errorf("%q", got)
	}
}

// ---- of others

func TestPluginAddsToThePlanner(t *testing.T) {
	p := newPlanner()
	p.GoalBefore("hut", "a star", func(facts) []plan.Way { return []plan.Way{{plan.Tool("nether_star")}} })
	p.GoalBefore("hut", "broken", func(facts) []plan.Way { panic("a bug") })
	l := newLife(t, nil)
	ask := func() *plan.Plan { return p.Make(context.Background(), l.look(), plan.Question{Together: 3}) }
	made := ask()
	if len(made.Bugs) != 1 || !slices.Equal(made.NoWay, []string{"a star", "broken"}) || nextOf(made) != "get more logs 3" {
		t.Error(made, made.Bugs)
	}
	p.Source([]string{"nether_star"}, func(_ facts, _ *plan.Draft, item string, count int) []plan.Way {
		if item != "nether_star" {
			return nil
		}
		return []plan.Way{{plan.Step{Key: "beat it", Gives: []plan.Amount{{Item: item, Count: count}}}}}
	})
	if got := nextOf(ask()); got != "beat it" {
		t.Error(got)
	}
}
