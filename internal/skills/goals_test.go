package skills

import (
	"context"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/plan"
)

// life is a bot without a world: it has things, and each step of a plan gives what it would give in the game.
type life struct {
	facts
	t       *testing.T
	refused map[string]bool
	done    []string
	meets   func(leg int) // what comes into sight when it explores, three sheep if this is nil
	legs    int
}

type itemCounts = map[string]int

func newLife(t *testing.T, has itemCounts) *life {
	return &life{t: t, refused: map[string]bool{}, has: withItems(has), freeSlots: 20, stomach: fullFood, seesMeat: true, searches: map[string]plan.Search{},
		sheep: itemCounts{}, forRoom: append([]string{"dirt", "cobblestone"}, plankNames...),
		forHome: append([]string{"cobblestone"}, plankNames...)}
}

func (l *life) look() facts {
	f := l.facts
	f.has = maps.Clone(l.has)
	f.food = l.food
	for item, count := range l.has {
		f.food += count * know.FactsOf(named("item:"+item)).Food
	}
	f.refused = l.refused
	return f
}

func (l *life) plan(goals ...string) *plan.Plan {
	return l.ask(plan.Question{Goals: goals, Together: 99})
}

func (l *life) ask(q plan.Question) *plan.Plan {
	l.t.Helper()
	q.Has, q.Refused, q.Searches, q.Stored, q.HasTable = maps.Clone(l.has), l.refused, l.searches, l.stored(), l.stands[aTable]
	made := newPlanner().Make(context.Background(), l.look(), q)
	if len(made.Bugs) > 0 {
		l.t.Fatal(made.Bugs)
	}
	for _, step := range made.Steps() { // the time counts from the first wish
		if _, ok := l.searches[step.Key]; !ok && step.Search > 0 {
			l.searches[step.Key] = plan.Search{}
		}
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
	for key, s := range l.searches {
		s.Rested += step.Ticks
		l.searches[key] = s
	}
	what := step.Key[strings.LastIndex(step.Key, " ")+1:]
	switch {
	case strings.HasPrefix(step.Key, "craft at my table"):
		if l.has[plan.Table] == 0 && !l.isAtHome && !l.stands[aTable] {
			l.t.Fatalf("no table for %v", step)
		}
		l.craft(what, step.Count, true)
	case strings.HasPrefix(step.Key, "craft"):
		l.craft(what, step.Count, false)
	case step.Key == "build my home":
		l.hasHome, l.isAtHome, l.lacksBed = true, true, l.count(itemsEnding("_bed")) == 0
		l.bedFits = l.lacksBed
		for _, item := range []string{"white_bed", plan.Table, "furnace", "oak_door"} {
			delete(l.has, item)
		}
	case step.Key == "place my chest":
		l.hasChest = true
		delete(l.has, "chest")
	case step.Key == "put my bed into my home":
		l.lacksBed = false
		delete(l.has, "white_bed")
	case step.Key == "get more logs":
		l.has["birch_log"] += step.Count
	case step.Key == "get more meat":
		if !l.seesMeat {
			l.t.Fatal("there are no animals", l.done)
		}
		l.has["beef"] += step.Count
	case step.Key == "explore":
		for _, key := range step.LooksFor {
			l.searches[key] = plan.Search{Failed: l.searches[key].Failed + 1}
		}
		l.legs++
		if l.meets != nil {
			l.meets(l.legs)
		} else {
			l.sheep["white_wool"] = 3
		}
	case strings.HasSuffix(what, "_wool"):
		if l.sheep[what] < step.Count {
			l.t.Fatal("there are not so many sheep", l.done)
		}
		l.sheep[what] -= step.Count
		l.has[what] += step.Count
	case strings.HasPrefix(step.Key, "smelt at my furnace"): // it is ready at once
		l.has[smelted()[what][0]] -= step.Count
		l.has["coal"] -= (step.Count*smeltingTicks + 1599) / 1600
		l.has[what] += step.Count
	case strings.HasPrefix(step.Key, "get more"):
		l.has[what] += step.Count
	case strings.HasPrefix(step.Key, "take out"):
		l.chest[what] -= step.Count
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
	l.refused[forWool] = true // there are no sheep to look for either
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
		{nil, itemCounts{"white_wool": 1, "red_wool": 3}, "get more red_wool 3"},
		{nil, itemCounts{"white_wool": 1, "red_wool": 2}, "get more white_wool 1"}, {nil, itemCounts{"red_wool": 2}, "explore"},
		{nil, nil, "explore"}, {itemCounts{"white_wool": 1}, itemCounts{"white_wool": 2}, "get more white_wool 2"},
		{itemCounts{"red_wool": 3}, nil, "craft at my table red_bed 1"},
		{itemCounts{"red_wool": 2, "white_wool": 1}, itemCounts{"white_wool": 2, "red_wool": 1}, "get more red_wool 1"},
		{itemCounts{"red_wool": 1}, itemCounts{"white_wool": 1, "red_wool": 1}, "get more white_wool 1"}, // and looks for the rest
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
	l = newLife(t, withItems(settled, itemCounts{"wooden_pickaxe": 1, "dirt": 0}))
	if got := textsOf(l.nextGoals()); !slices.Equal(got, []string{"get more logs 5", "craft oak_planks 20"}) { // quicker than earth
		t.Errorf("%q", got)
	}
	l = newLife(t, withItems(settled, itemCounts{"wooden_pickaxe": 1}))
	got := strings.Join(textsOf(l.nextGoals()), ", ")
	if !strings.Contains(got, "craft at my table stone_pickaxe 1") || strings.Contains(got, "torch") || strings.Contains(got, "iron") {
		t.Error(got)
	}
}

// The blocks for the night are not used up for the tools, so that it does not go for two or three new ones each time.
func TestKeepsTheBlocksForItsShelter(t *testing.T) {
	l := newLife(t, withItems(settled, itemCounts{"wooden_pickaxe": 1, "dirt": 0, "oak_planks": 30}))
	l.wants(nextOf(l.nextGoals()), "get more logs 1")
	l.live("hut", "tools", "bed", "shelter", "stone tools")
	if l.count(plankNames) < planksForHut+blocksForRoom {
		t.Error(l.has)
	}
}

// From the log of a bot in a closed cave: it went for two logs for the stock for many minutes, with all that an iron pickaxe
// needs in its bag.
func TestMakesItsPickaxeBeforeItGoesForMoreLogs(t *testing.T) {
	l := newLife(t, itemCounts{"oak_log": 14, "stick": 3, "crafting_table": 1, "iron_ingot": 3, "raw_iron": 12, "stone_pickaxe": 1,
		"iron_sword": 1, "stone_axe": 1, "stone_shovel": 1, "torch": 17, "cobblestone": 84, "oak_planks": 20, "furnace": 1})
	l.hasHome, l.hasChest, l.food = true, true, 99
	l.wants(nextOf(l.nextGoals()), "craft at my table iron_pickaxe 1")
	l.has["iron_ingot"] = 2
	l.wants(nextOf(l.nextGoals()), "get more logs 18")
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
	l.underWay = []arriving{{key: "fetch iron_ingot at <9 64 0>", way: way, wait: wait, fetch: func(int) bot.Order { return bot.Order{} },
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
	l.refused["smelt at my furnace cooked_beef"] = true
	l.wants(nextOf(l.ask(plan.Question{Together: 4, Stays: true})), "fetch iron_ingot at <9 64 0>") // and not new land
	l.underWay = nil
	l.wants(nextOf(l.nextGoals()), "explore")
}

// Closed in, it takes the iron only when it reaches it from there. It does not dig itself out for it.
func TestTakesInItsHutOnlyWhatItReaches(t *testing.T) {
	for isHere, want := range map[bool]string{false: "", true: "fetch iron_ingot at <9 64 0>"} {
		l := newLife(t, withItems(forIron, itemCounts{"oak_log": 5, "oak_planks": 0, "dirt": 0}))
		l.smelts(8, 50, 0)
		l.underWay[0].isIn, l.underWay[0].isHere, l.isInMine, l.isShutIn = true, isHere, true, true
		l.wants(l.nightGoals(), want)
		if l.isShutIn = false; !l.underWay[0].step(l.facts).Inside {
			t.Error("it does not go there through its mine")
		}
	}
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

// ---- what it has to look for

const forMeat, forWool = "get more meat", "get more white_wool"

// untilItHas the item it does one step after another.
func (l *life) untilItHas(item string) {
	l.t.Helper()
	for range 200 {
		if l.has[item] > 0 {
			return
		}
		l.do(mustNext(l.nextGoals()))
	}
	l.t.Fatalf("it never gets %s: %q", item, l.done)
}

func meetsNothing(int) {} // however far it goes

// Eight bots alone: without sheep or animals in sight three had no pickaxe for 49 minutes and more.
func TestMakesItsToolsBeforeItLooksForAnimals(t *testing.T) {
	l := newLife(t, nil)
	l.seesMeat, l.meets = false, meetsNothing
	l.untilItHas("stone_axe")
	l.untilItHas("torch")
	if l.legs > 0 {
		t.Errorf("it went to look first: %q", l.done)
	}
	for l.legs == 0 {
		l.do(mustNext(l.nextGoals()))
	}
	if l.has["iron_pickaxe"] > 0 {
		t.Errorf("it needs a bed before the night, and looks for sheep only after hours of work: %q", l.done)
	}
	if at := mustNext(l.nextGoals()).LooksFor; len(at) > 0 && !slices.Equal(at, []string{forMeat, forWool}) {
		t.Error("one way is for all that is missing", at)
	}
}

// Two bots lived for more than 75 minutes where there are no sheep, and had no house: it waited for the bed.
func TestBuildsItsHomeBeforeItLooksForWool(t *testing.T) {
	l := newLife(t, nil)
	l.canBuild, l.meets = true, meetsNothing
	for range 200 {
		if l.hasHome {
			break
		}
		l.do(mustNext(l.nextGoals()))
	}
	if !l.hasHome || l.legs > 0 {
		t.Fatalf("a home: %v, and it went to look %d times: %q", l.hasHome, l.legs, l.done)
	}
	for range 200 {
		if l.legs > 0 {
			break
		}
		l.do(mustNext(l.nextGoals()))
	}
	if l.legs == 0 {
		t.Fatalf("it never looks for sheep: %q", l.done)
	}
	l.sheep["white_wool"] = 3
	for range 9 {
		if !l.lacksBed {
			return
		}
		l.do(mustNext(l.nextGoals()))
	}
	t.Errorf("its home has no bed: %q", l.done)
}

// Sheep that it sees would be gone later, so the bed comes before the stone tools, and into the house with the rest.
func TestTakesTheWoolInSightFirst(t *testing.T) {
	l := newLife(t, nil)
	l.canBuild, l.sheep["white_wool"] = true, 3
	l.untilItHas("white_bed")
	if l.has["stone_pickaxe"] > 0 || l.legs > 0 {
		t.Errorf("%q", l.done)
	}
	for range 200 {
		if l.hasHome {
			break
		}
		l.do(mustNext(l.nextGoals()))
	}
	if !l.hasHome || l.lacksBed {
		t.Errorf("no home with a bed: %q", l.done)
	}
}

// Where it goes along with its bed far from home it does not go back for that.
func TestPutsItsBedInWhenItIsAtHome(t *testing.T) {
	for isAtHome, want := range map[bool]string{true: "put my bed into my home", false: ""} {
		l := newLife(t, settled)
		l.hasHome, l.lacksBed, l.bedFits, l.isAtHome = true, true, true, isAtHome
		l.wants(nextOf(l.plan("bed")), want)
		l.isInHome = true
		if step, ok := l.ask(plan.Question{Goals: []string{"bed"}, Dark: 9000}).Next(); isAtHome != (ok && step.Inside) {
			t.Error("in its house it does that also at night:", step)
		}
		l.bedFits = false // somebody has put something there
		l.wants(nextOf(l.plan("bed")), "")
		l.lacksBed = false
		l.wants(nextOf(l.plan("bed")), "")
	}
}

// Spiders drop it. Four make one wool, and the recipe is all that the planner needs.
func TestMakesABedOfString(t *testing.T) {
	l := newLife(t, withItems(hasTools, itemCounts{"oak_planks": 13, "crafting_table": 1, "string": 12}))
	if got := textsOf(l.plan("bed")); !slices.Equal(got, []string{"craft white_wool 3", "craft at my table white_bed 1"}) {
		t.Errorf("%q", got)
	}
}

// From the log of a bot with five logs and no more trees: ten planks for the hut, a table and a sword, and then no pickaxe for
// 76 minutes. With one it gets the rest from the stone.
func TestMakesAPickaxeOfItsOnlyWood(t *testing.T) {
	l := newLife(t, itemCounts{"oak_log": 5})
	l.seesMeat, l.meets, l.searches["get more logs"] = false, meetsNothing, plan.Search{Missing: true}
	l.untilItHas("stone_sword")
	l.untilItHas("furnace")
	if l.legs > 0 {
		t.Errorf("it went to look for trees first: %q", l.done)
	}
}

// Each time that it finds nothing the rest gets a longer turn. It does not leave a goal in the middle and come back.
func TestDoesNotGoBackAndForthBetweenLookingAndWork(t *testing.T) {
	l := newLife(t, nil)
	l.seesMeat, l.meets = false, meetsNothing
	l.untilItHas("iron_boots")
	turns := 0
	for i, step := range l.done[1:] {
		if step == "explore" && l.done[i] != "explore" {
			turns++
		}
	}
	if l.legs < 6 || l.legs > 24 || turns > 4 {
		t.Errorf("%d legs in %d turns: %q", l.legs, turns, l.done)
	}
}

// More of a stock is always possible. That does not keep it from what it still needs.
func TestGoesToLookWhenAllIsDoneHere(t *testing.T) {
	l := newLife(t, withItems(forIron, itemCounts{"iron_pickaxe": 1, "iron_sword": 1, "iron_axe": 1, "iron_chestplate": 1,
		"iron_leggings": 1, "iron_helmet": 1, "iron_boots": 1, "shield": 1}))
	delete(l.has, "white_bed")
	l.has["oak_planks"] = 13 // three are for the bed
	l.meets = func(leg int) { l.sheep["white_wool"] = max(0, leg-19) }
	l.untilItHas("white_bed")
	if l.legs != 21 || l.done[20] != "get more white_wool 1" {
		t.Errorf("%d: %q", l.legs, l.done)
	}
}

func TestTakesWhatItSeesOnTheWay(t *testing.T) {
	l := newLife(t, forIron)
	delete(l.has, "white_bed")
	l.has["oak_planks"] = 13 // three are for the bed
	l.has["beef"], l.seesMeat = 5, false
	l.searches[forWool], l.searches[forMeat] = plan.Search{Failed: 8}, plan.Search{Failed: 8}
	if got := nextOf(l.nextGoals()); got == "explore" || strings.Contains(got, "wool") {
		t.Fatal(got)
	}
	l.sheep["white_wool"] = 2
	l.wants(nextOf(l.nextGoals()), "get more white_wool 2")
	l.do(mustNext(l.nextGoals()))
	if got := nextOf(l.nextGoals()); got == "explore" || strings.Contains(got, "wool") {
		t.Error("it leaves its work for the last sheep", got)
	}
	l.seesMeat = true
	l.wants(nextOf(l.nextGoals()), "get more meat 3")
}

// A reserve that is not full can wait. When it soon cannot run any more nothing else is as important.
func TestLooksForFoodFirstOnlyWhenItNeedsIt(t *testing.T) {
	for _, test := range []struct {
		stomach, beef int
		seesMeat      bool
		failed        int
		want          string
	}{
		{20, 0, false, 0, "get more logs 6"}, {20, 1, true, 0, "get more logs 6"}, {15, 1, false, 0, "get more logs 6"},
		{15, 0, false, 0, "explore"}, {15, 0, true, 0, "get more meat 3"}, {3, 4, false, 0, "explore"}, {3, 5, false, 0, "get more logs 6"},
		{3, 0, false, 1, "explore"}, {3, 0, false, 24, "get more logs 3"}, // it hunts better with a sword, so this gets a turn too
	} {
		l := newLife(t, itemCounts{"beef": test.beef})
		l.stomach, l.seesMeat, l.sheep = test.stomach, test.seesMeat, itemCounts{"white_wool": 3}
		l.searches[forMeat] = plan.Search{Failed: test.failed}
		got := nextOf(l.nextGoals())
		if want := test.want; got != want && !(strings.HasPrefix(want, "get more logs") && strings.HasPrefix(got, "get more logs")) {
			t.Error(test, got)
		}
	}
	l := newLife(t, nil)
	l.stomach, l.seesMeat, l.meets = 10, false, meetsNothing
	l.untilItHas("stone_axe") // where there are no animals at all it does not only walk
	if l.legs < 3 {
		t.Errorf("it does not look for food: %q", l.done)
	}
}

// It is hungry with nothing to eat, and iron is in the furnace. That goes on when it comes back.
func TestGoesToLookForFoodWhileIronIsSmelted(t *testing.T) {
	l := newLife(t, forIron)
	delete(l.has, "beef")
	l.stomach, l.seesMeat = 8, false
	l.smelts(8, 50, 1500)
	stays := plan.Question{Together: len(basicGoals), Stays: true}
	l.wants(nextOf(l.ask(stays)), "explore")
	l.refused["explore"] = true // new land did not work
	l.wants(nextOf(l.ask(stays)), "explore")
	l.stomach = 20
	if got := nextOf(l.ask(stays)); !strings.HasPrefix(got, "get more") {
		t.Error("a reserve can wait", got)
	}
}

func TestDoesNotGoToLookInTheDark(t *testing.T) {
	l := newLife(t, withItems(forIron, itemCounts{"iron_pickaxe": 1, "iron_sword": 1, "iron_axe": 1, "iron_chestplate": 1,
		"iron_leggings": 1, "iron_helmet": 1, "iron_boots": 1, "shield": 1}))
	delete(l.has, "white_bed")
	l.has["oak_planks"] = 13 // three are for the bed
	ask := func(isLate bool) string { return nextOf(l.ask(plan.Question{Together: len(basicGoals), Late: isLate})) }
	l.wants(ask(false), "explore")
	if got := ask(true); !strings.HasPrefix(got, "get more") {
		t.Error(got)
	}
	l.freeSlots = 0
	l.wants(ask(true), "explore") // it is never idle
}

// The same for what it does not see before it tries, such as trees.
func TestDoesTheRestWhenThereAreNoTrees(t *testing.T) {
	l := newLife(t, withItems(settled, itemCounts{"wooden_pickaxe": 1, "stick": 9}))
	l.searches["get more logs"] = plan.Search{Missing: true, Failed: 8}
	l.has["oak_planks"] = 9
	if got := nextOf(l.nextGoals()); !strings.HasPrefix(got, "get more cobblestone") { // for its hut and its tools
		t.Error(got)
	}
	for _, way := range allMoreStock(l.look()) {
		if keyOf(way) == "get more logs" {
			t.Error("there is other stock to get")
		}
	}
	l.untilItHas("stone_pickaxe")
	l.untilItHas("stone_axe")
	if strings.Contains(strings.Join(l.done, ", "), "logs") {
		t.Errorf("there are none: %q", l.done)
	}
}

// ---- never idle

// keyOf the step that the way is for, empty when that is a recipe.
func keyOf(way plan.Way) string {
	step, _ := way[len(way)-1].(plan.Step)
	return step.Key
}

// allMoreStock is what it gets before it goes to new land.
func allMoreStock(f facts) (ways []plan.Way) {
	for ahead := range mostAhead {
		for _, way := range moreStock(f, ahead) {
			if len(way) > 0 {
				ways = append(ways, way)
			}
		}
	}
	return ways
}

// With all that it wants it gets more, a little of each, and then looks at new land.
func TestIsNeverIdle(t *testing.T) {
	l := newLife(t, withItems(forIron, itemCounts{"iron_pickaxe": 1, "iron_sword": 1, "iron_axe": 1, "iron_chestplate": 1,
		"iron_leggings": 1, "iron_helmet": 1, "iron_boots": 1, "shield": 1}))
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
// It was short of 8 cobblestone with a stack of cobbled deepslate in its bag.
func TestBothKindsOfStoneAreOneStock(t *testing.T) {
	for _, c := range []struct {
		stones itemCounts
		more   string
	}{
		{itemCounts{"cobblestone": 56, "cobbled_deepslate": 8}, ""},
		{itemCounts{"cobbled_deepslate": 64}, ""},
		{itemCounts{"cobblestone": 16, "cobbled_deepslate": 16}, ""},
		{itemCounts{"cobblestone": 15, "cobbled_deepslate": 15}, "get more cobblestone 34"},
	} {
		l := newLife(t, withItems(settled, itemCounts{"oak_log": 32, "beef": 30, "stone_pickaxe": 1}, c.stones))
		if got := nextOf(l.plan("stock")); got != c.more {
			t.Errorf("%v: %q instead of %q", c.stones, got, c.more)
		}
	}
	l := newLife(t, withItems(settled, itemCounts{"wooden_pickaxe": 1, "stick": 9, "cobblestone": 4, "cobbled_deepslate": 7}))
	if got := textsOf(l.plan("stone tools")); slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "get more") }) {
		t.Errorf("it has enough stones of both kinds: %q", got)
	}
}

func TestGetsMoreOfTheRest(t *testing.T) {
	l := newLife(t, itemCounts{"oak_log": 32, "cobblestone": 64, "raw_iron": 16})
	l.refused["get more coal"] = true
	var got []string
	for _, way := range allMoreStock(l.look()) {
		got = append(got, keyOf(way))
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
	l.isTooFull, l.chests.hasRoom = true, true
	l.wants(nextOf(l.plan("chest", "order")), "put away")
	l.needsHalf = true // it is full
	if got := textsOf(l.plan("chest")); len(got) == 0 || got[len(got)-1] != "place my chest" {
		t.Error("it makes no second one", got)
	}
}

// On a server it went out 7 times for a single log, as it had made one into planks. Once that took more than 4 minutes.
func TestFillsItsStockOnlyWhenHalfOfItIsGone(t *testing.T) {
	for logs, want := range map[int]string{31: "", 16: "", 15: "get more logs 17", 0: "get more logs 32"} {
		l := newLife(t, withItems(settled, itemCounts{"oak_log": logs, "cobblestone": 64, "beef": 30, "stone_pickaxe": 1}))
		if got := nextOf(l.plan("stock")); got != want {
			t.Errorf("with %d logs: %q instead of %q", logs, got, want)
		}
	}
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

// A door of iron or copper is none for it: it cannot open the first, and does not build with the second.
func TestMakesADoorThatItCanUse(t *testing.T) {
	l := newLife(t, withItems(settled, itemCounts{"oak_planks": 250, "torch": 9, "furnace": 1, "iron_ingot": 20, "copper_ingot": 20,
		"iron_door": 1, "copper_door": 1}))
	l.canBuild = true
	if got := textsOf(l.plan("home")); !slices.Contains(got, "craft at my table oak_door 1") {
		t.Errorf("%q", got)
	}
}

// ---- of others

func TestPluginAddsToThePlanner(t *testing.T) {
	p := newPlanner()
	p.GoalBefore("pickaxe", "a star", func(facts) []plan.Way { return []plan.Way{{plan.Tool("nether_star")}} })
	p.GoalBefore("pickaxe", "broken", func(facts) []plan.Way { panic("a bug") })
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

// ---- at night

func (l *life) nightGoals() string {
	return nextOf(l.ask(plan.Question{Together: len(basicGoals), Dark: 9000, Table: l.hasWorkshop()}))
}

// What can be done depends on where it is: in its mine, at home, in its hut, or in none of them.
func TestWhatItDoesAtNight(t *testing.T) {
	has := withItems(settled, itemCounts{"stone_pickaxe": 1, "stone_sword": 1, "stone_axe": 1, "raw_iron": 3, "coal": 20, "stick": 9})
	for _, test := range []struct {
		name  string
		has   itemCounts
		place func(*life)
		want  string
	}{
		{"in the open", itemCounts{}, func(*life) {}, "craft torch 16"},
		{"no table there", itemCounts{"torch": 16, "stone_sword": 0, "cobblestone": 60}, func(*life) {}, ""},
		{"a table in its mine", itemCounts{"torch": 16, "stone_sword": 0, "cobblestone": 60},
			func(l *life) { l.isInMine = true }, "craft at my table stone_sword"},
		{"in its mine", itemCounts{"torch": 16, "cobblestone": 30}, func(l *life) { l.isInMine = true }, "get more cobblestone 34"},
		{"far from home it has a furnace with it", itemCounts{"torch": 16, "cobblestone": 90, "oak_log": 40, "furnace": 1},
			func(l *life) { l.isInMine = true }, "smelt at my furnace iron_ingot"},
		{"near home that waits", itemCounts{"torch": 16, "cobblestone": 90, "oak_log": 40, "furnace": 1},
			func(l *life) { l.isInMine = true; l.livesAt(200); l.hasInChest(nil) }, "get more raw_iron"},
		{"at home", itemCounts{"torch": 16, "cobblestone": 90, "oak_log": 40},
			func(l *life) { l.isInHome = true; l.livesAt(0); l.hasInChest(nil) }, "smelt at my furnace iron_ingot"},
		{"to the chest", itemCounts{"torch": 16}, func(l *life) { l.isInHome, l.isTooFull = true, true; l.livesAt(0); l.hasInChest(nil) }, "put away"},
		{"not to throw the rest away", itemCounts{"torch": 16}, func(l *life) {
			l.isInHome, l.isTooFull, l.throws = true, true, true
			l.livesAt(0)
			l.hasInChest(nil)
		}, "smelt at my furnace iron_ingot"},
		{"under its hut, which it gets back", itemCounts{"torch": 16, "dirt": 0, "oak_planks": 3, "oak_log": 0, "stone_pickaxe": 0,
			plan.Table: 1}, func(l *life) { l.isInMine, l.hasLid = true, true }, "craft at my table wooden_pickaxe"},
		{"in its hut", itemCounts{"torch": 16, "dirt": 0, "oak_planks": 0, "oak_log": 5}, func(l *life) { l.isInMine, l.isShutIn = true, true }, ""},
	} {
		l := newLife(t, withItems(has, test.has))
		if test.place(l); !strings.HasPrefix(l.nightGoals(), test.want) || test.want == "" && l.nightGoals() != "" {
			t.Errorf("%s: %q instead of %q", test.name, l.nightGoals(), test.want)
		}
	}
}
