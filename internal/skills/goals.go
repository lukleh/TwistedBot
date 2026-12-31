package skills

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/plan"
)

// What the bot lives for, and the ways to that which are not recipes. All of this only reads facts, so it runs on another
// thread and is tested without a world.

const (
	planksForHut   = 10
	enoughFood     = 24 // what it fills, of the 20 that a player has
	meatAtOnce     = 3
	wantedTorches  = 16
	stockOfLogs    = 32
	stockOfStone   = 64
	stockOfFood    = 60
	mostStocks     = 8 // times the stock, as long as there is nothing better to do
	freeForStock   = 4 // slots; with fewer it gets no more than it needs
	nearHome       = 64
	ticksToBuild   = 2000 // guesses from here on
	ticksAtChest   = 60
	ticksAtFurnace = 60
	ticksForLog    = 80
	ticksForAnimal = 200
	ticksToExplore = 600
	ticksForBlock  = 5 // on the way
	waitingCosts   = 4 // it is a fourth of the same time at work
	ticksWayHome   = 7 // for a block of the way home, which is not straight
)

// facts are what the bot knows when it begins to plan.
type facts struct {
	food      int
	freeSlots int
	hasHome   bool
	toHome    int  // ticks
	isAtHome  bool // near enough to make things there
	isBurning bool // the furnace at home is in use
	canBuild  bool // a home, before the night comes
	chest     map[string]int
	hasChest  bool
	isTooFull bool           // there is something to put away
	bed       string         // that the bot has placed somewhere, empty for none
	toBed     int            // ticks
	sheep     map[string]int // that it sees, by the wool
	has       map[string]int // all that it carries, also what is damaged
	forRoom   []string       // what a room or a hut can be made of
	forHome   []string
	underWay  []arriving
	refused   map[string]bool // steps, by the key
}

// arriving is something under way as the planner sees it.
type arriving struct {
	key   string
	gives []plan.Amount
	way   int // ticks
	wait  int // ticks that are left when the bot is there
	fetch func(int) bot.Order
}

// How long it takes to get one of what is dug, and what the pickaxe has to be made of: others get nothing.
type miningTime struct {
	item  string
	ticks int
	needs []string
}

var (
	stoneOrBetter = []string{"stone", "copper", "iron", "diamond", "netherite"}
	ironOrBetter  = []string{"iron", "diamond", "netherite"}
	anyMaterial   = append([]string{"wooden", "golden"}, stoneOrBetter...)

	miningTimes = []miningTime{{"cobblestone", 60, anyMaterial}, {"coal", 200, anyMaterial}, {"raw_iron", 200, stoneOrBetter}}

	// What the bot gets more of when all is done: a part of a stock, the smallest one that is worth the way.
	stocks = []struct {
		names []string // that count together
		get   string
		count int
	}{{logNames, "logs", 16}, {[]string{"cobblestone"}, "cobblestone", 32}, {[]string{"coal", "charcoal"}, "coal", 8},
		{[]string{"raw_iron", "iron_ingot"}, "raw_iron", 8}}

	basicGoals = []string{"hut", "tools", "food", "bed"} // planned together, so that it gets the wood for all of them at once
	armors     = []string{"chestplate", "leggings", "helmet", "boots"}
)

// itemsEnding are the items with one of these endings.
func itemsEnding(ends ...string) []string {
	return itemsNamed(func(name string) bool {
		return slices.ContainsFunc(ends, func(end string) bool { return strings.HasSuffix(name, end) })
	})
}

func toolOf(kind string, materials []string) plan.Have {
	var names []string
	for _, material := range materials {
		if name := material + "_" + kind; gamedata.ItemIDs[name] > 0 {
			names = append(names, name)
		}
	}
	return plan.Tool(names...)
}

// addTools: the pickaxe first, it gets the stone for the others. What they need is planned for all at once; when there is
// no way to that, the bot makes those that it can.
func addTools(p *plan.Planner[facts], name string, materials []string) {
	kinds := []string{"pickaxe", "sword", "axe"}
	var all plan.Way
	for _, kind := range kinds {
		all = append(all, toolOf(kind, materials))
	}
	p.Goal(name+" tools", func(facts) []plan.Way { return []plan.Way{all} })
	for _, kind := range kinds {
		p.Goal(name+" "+kind, func(facts) []plan.Way { return []plan.Way{{toolOf(kind, materials)}} })
	}
}

func newPlanner() *plan.Planner[facts] {
	p := plan.New[facts](func(item string, count int, atTable bool) bot.Order {
		if atTable {
			return craftAtTable(item, count)
		}
		return Craft(item, count, nil)
	})
	addGoals(p)
	addSources(p)
	return p
}

var isReached = []plan.Way{{}}

// addGoals, the most important one first.
func addGoals(p *plan.Planner[facts]) {
	swords, axes, beds, doors := itemsEnding("_sword"), itemsEnding("_axe"), itemsNamed(isBed), itemsEnding("_door")
	wants := func(name string, parts ...plan.Part) {
		p.Goal(name, func(facts) []plan.Way { return []plan.Way{parts} })
	}
	wants("hut", plan.Have{Items: plankNames, Count: planksForHut})
	wants("tools", plan.Tool(swords...), plan.Tool(axes...))
	p.Goal("food", func(f facts) []plan.Way {
		// Nothing is put aside for it: how much the bot needs is in what the food fills, and not in how many.
		if f.food >= enoughFood {
			return isReached
		}
		return []plan.Way{{moreMeat()}}
	})
	p.Goal("bed", func(f facts) []plan.Way {
		if f.hasHome {
			return isReached
		}
		return []plan.Way{{plan.Tool(beds...)}}
	})
	p.Goal("fetch", func(f facts) []plan.Way { // what is ready and near, before the bot goes away from there
		way := plan.Way{}
		for _, a := range f.underWay {
			if a.wait <= 0 && a.way <= nearHome*ticksForBlock {
				way = append(way, a.step())
			}
		}
		return []plan.Way{way}
	})
	p.Goal("shelter", func(f facts) []plan.Way {
		if f.hasHome {
			return isReached
		}
		// It keeps them from the goals that follow, otherwise it would get two or three new ones after each tool. Earth
		// first, which is of no use for anything else.
		return []plan.Way{{plan.Have{Items: []string{"dirt"}, Count: blocksForRoom}},
			{plan.Have{Items: f.forRoom, Count: blocksForRoom}}}
	})
	addTools(p, "stone", stoneOrBetter)
	wants("torches", plan.Have{Items: []string{"torch"}, Count: wantedTorches, Stays: true})
	p.Goal("home", func(f facts) []plan.Way { // with all that is in it, before it begins
		if f.hasHome || !f.canBuild {
			return isReached
		}
		return []plan.Way{{plan.Have{Items: f.forHome, Count: blocksForHome}, plan.Have{Items: doors, Count: 1},
			plan.Have{Items: []string{plan.Table}, Count: 1}, plan.Have{Items: []string{"furnace"}, Count: 1}, plan.Tool(beds...),
			plan.Have{Items: []string{"torch"}, Count: torchesInHome},
			simpleStep("build my home", ticksToBuild, buildHome)}}
	})
	p.Goal("chest", func(f facts) []plan.Way {
		if !f.hasHome || f.hasChest {
			return isReached
		}
		return []plan.Way{{plan.Have{Items: []string{"chest"}, Count: 1},
			simpleStep("place my chest", ticksAtChest+f.toHome, placeChest)}}
	})
	p.Goal("order", func(f facts) []plan.Way { // in the bag
		if !f.hasChest || !f.isTooFull {
			return isReached
		}
		return []plan.Way{{simpleStep("put away", ticksAtChest+f.toHome, putAway)}}
	})
	p.Goal("stock", func(f facts) []plan.Way { // something to do and something to build with
		way := plan.Way{}
		if f.food < stockOfFood {
			way = append(way, moreMeat())
		}
		return []plan.Way{append(way, plan.Have{Items: logNames, Count: stockOfLogs, Stays: true},
			plan.Have{Items: []string{"cobblestone"}, Count: stockOfStone, Stays: true})}
	})
	addTools(p, "iron", ironOrBetter)
	for _, piece := range armors { // a goal for each: it wears one before it has iron for all
		wants(piece, toolOf(piece, ironOrBetter))
	}
	p.Goal("more stock", moreStock) // it is never idle, and more of this is always of use
	p.Goal("what comes", func(f facts) []plan.Way {
		way := plan.Way{}
		for _, a := range f.underWay {
			if a.way <= nearHome*ticksForBlock {
				way = append(way, a.step())
			}
		}
		return []plan.Way{way}
	})
	p.Goal("new land", func(facts) []plan.Way { return []plan.Way{{exploringStep()}} })
}

// moreStock are the ways to get a part of what is missing to the stock, then to twice the stock, and so on. What is in
// the chest counts, and what did not work just now is left out.
func moreStock(f facts) (ways []plan.Way) {
	if f.freeSlots < freeForStock {
		return isReached
	}
	for times := 1; times <= mostStocks && ways == nil; times++ {
		for _, stock := range stocks {
			there := 0
			for _, name := range stock.names {
				there += f.has[name] + f.chest[name]
			}
			switch {
			case there >= stock.count*times || f.refused["get more "+stock.get]:
			case stock.get == "logs":
				ways = append(ways, plan.Way{gettingStep("logs", "", stock.count, ticksForLog)})
			default:
				ways = append(ways, diggingWay(stock.get, stock.count))
			}
		}
	}
	if ways == nil {
		return isReached
	}
	return ways
}

// ---- steps

// simpleStep is a step that there is only once in a plan.
func simpleStep(key string, ticks int, do func(*bot.Job)) plan.Step {
	return plan.Step{Key: key, Ticks: ticks, Do: func(int) bot.Order {
		return bot.Order{Skill: key, Title: key, Run: do}
	}}
}

// gettingStep is to get so many more. Item is what comes from it for the plan, empty when that is nothing that it could count on.
func gettingStep(what, item string, count, ticksForOne int) plan.Step {
	step := plan.Step{Key: "get more " + what, Count: count, Ticks: ticksForOne * count, Adds: true, Elsewhere: true,
		Do: func(count int) bot.Order { return getMore(what, count) }}
	if item != "" {
		step.Gives = []plan.Amount{{Item: item, Count: count}}
	}
	return step
}

func moreMeat() plan.Step { return gettingStep("meat", "", meatAtOnce, ticksForAnimal) }

func exploringStep() plan.Step {
	step := simpleStep("explore", ticksToExplore, explore)
	step.Leaves = true
	return step
}

// step to get it. The time to wait has only a part of its price, because the bot does something else meanwhile. So it does
// not start the same again while that is on its way, unless it would take very long.
func (a arriving) step() plan.Step {
	return plan.Step{Key: a.key, Gives: a.gives, Ticks: ticksAtFurnace + a.way + a.wait/waitingCosts, Wait: a.wait, Do: a.fetch}
}

func diggingWay(item string, count int) plan.Way {
	for _, m := range miningTimes {
		if m.item == item {
			return plan.Way{toolOf("pickaxe", m.needs), gettingStep(item, item, count, m.ticks)}
		}
	}
	return nil
}

// ---- where things come from

func addSources(p *plan.Planner[facts]) {
	p.Source([]string{logNames[0]}, func(_ facts, _ *plan.Draft, item string, count int) []plan.Way {
		// Oak stands for whatever trees there are. When the bot has the logs it plans again, for the kind that they are.
		if item != logNames[0] {
			return nil
		}
		return []plan.Way{{gettingStep("logs", item, count, ticksForLog)}}
	})
	p.Source([]string{"dirt"}, func(_ facts, _ *plan.Draft, item string, count int) []plan.Way {
		if item != "dirt" { // comes without a tool
			return nil
		}
		return []plan.Way{{gettingStep(item, item, count, 40)}}
	})
	var names []string
	for _, m := range miningTimes {
		names = append(names, m.item)
	}
	p.Source(names, func(_ facts, _ *plan.Draft, item string, count int) []plan.Way {
		if way := diggingWay(item, count); way != nil {
			return []plan.Way{way}
		}
		return nil
	})
	p.Source(slices.Sorted(maps.Keys(smelted)), smelting)
	p.Source(itemsEnding("_wool"), wool)
	p.Source(nil, bedAgain)
	p.Source(nil, atHome)
	p.Source(nil, fromChest)
	p.Source(nil, fetching)
}

// wool of a colour of which the bot sees enough sheep. When there is none it goes on looking, white ones are the most
// common.
func wool(f facts, _ *plan.Draft, item string, count int) (ways []plan.Way) {
	if !strings.HasSuffix(item, "_wool") {
		return nil
	}
	if f.sheep[item] >= count {
		ways = append(ways, plan.Way{gettingStep(item, item, count, ticksForAnimal)})
	}
	if item == "white_wool" {
		step := exploringStep()
		step.Ticks += ticksForAnimal * count // it still has to get it there
		step.Gives = []plan.Amount{{Item: item, Count: count}}
		ways = append(ways, plan.Way{step})
	}
	return ways
}

// bedAgain is the one that the bot has placed, also when a mob has driven it away from there.
func bedAgain(f facts, d *plan.Draft, item string, _ int) []plan.Way {
	step := simpleStep("take my bed", f.toBed, takeBed)
	if again, _ := d.Planned(step.Key); f.bed != item || again > 0 {
		return nil
	}
	step.Gives = []plan.Amount{{Item: item, Count: 1}}
	return []plan.Way{{step}}
}

// atHome the bot makes things there when it is near, and needs no other table and furnace.
func atHome(f facts, _ *plan.Draft, item string, _ int) []plan.Way {
	if f.hasHome && f.isAtHome && (item == plan.Table || item == "furnace" && !f.isBurning) {
		return []plan.Way{{plan.There{{Item: item, Count: 1}}}}
	}
	return nil
}

func fromChest(f facts, d *plan.Draft, item string, count int) []plan.Way {
	key := "take out " + item
	_, planned := d.Planned(key)
	if count = min(count, f.chest[item]-planned); !f.hasChest || count <= 0 {
		return nil
	}
	return []plan.Way{{plan.Step{Key: key, Count: count, Gives: []plan.Amount{{Item: item, Count: count}},
		Ticks: ticksAtChest + f.toHome, Adds: true, Do: func(count int) bot.Order {
			return bot.Order{Skill: "take out", Title: fmt.Sprintf("take %d %s out of my chest", count, item),
				Run: func(j *bot.Job) { takeOut(j, item, count) }}
		}}}}
}

func fetching(f facts, d *plan.Draft, item string, _ int) (ways []plan.Way) {
	for _, a := range f.underWay {
		gives := slices.ContainsFunc(a.gives, func(g plan.Amount) bool { return g.Item == item && g.Count > 0 })
		if again, _ := d.Planned(a.key); gives && again == 0 {
			ways = append(ways, plan.Way{a.step()})
		}
	}
	return ways
}

// ---- the furnace

// smelted things and what each is made of.
var smelted = map[string][]string{"charcoal": logNames, "iron_ingot": {"raw_iron"}}

var fuels = []struct {
	names []string
	ticks int // how long one burns
}{{[]string{"coal", "charcoal"}, 1600}, {plankNames, 300}}

// smelting is two steps: the bot puts it to the furnace, and gets it from there later. The furnace is in use meanwhile.
func smelting(_ facts, _ *plan.Draft, item string, count int) (ways []plan.Way) {
	from, ok := smelted[item]
	if !ok {
		return nil
	}
	for _, fuel := range fuels {
		furnace := plan.Have{Items: []string{"furnace"}, Count: 1}
		load := plan.Step{Key: "smelt at my furnace " + item, Count: count, Ticks: ticksAtFurnace, Adds: true, Elsewhere: true,
			Do: func(count int) bot.Order { return smeltAtFurnace(item, count) }}
		later := arriving{key: "fetch " + item, wait: count * smeltingTicks,
			gives: []plan.Amount{{Item: item, Count: count}, {Item: "furnace", Count: 1}}}.step()
		later.Ticks = ticksAtFurnace + later.Wait // nothing is won yet, other ways can be quicker
		ways = append(ways, plan.Way{furnace, plan.Have{Items: from, Count: count},
			plan.Have{Items: fuel.names, Count: (count*smeltingTicks + fuel.ticks - 1) / fuel.ticks}, load, later})
	}
	return ways
}

// stored are the items that are somewhere for the bot.
func (f facts) stored() (names []string) {
	if f.bed != "" {
		names = append(names, f.bed)
	}
	for _, a := range f.underWay {
		for _, amount := range a.gives {
			names = append(names, amount.Item)
		}
	}
	if f.hasChest {
		names = slices.AppendSeq(names, maps.Keys(f.chest))
	}
	return names
}

// ---- what is true now

func factsOf(b *bot.Bot) facts {
	f := facts{food: foodOf(b), has: b.Inventory.Counts(), sheep: map[string]int{}, canBuild: !isTooLateToBuild(b),
		forRoom: itemsNamed(isBuildingMaterial), forHome: itemsNamed(isHomeMaterial)}
	for _, stack := range b.Inventory.Slots[bot.MainSlot:bot.OffhandSlot] {
		if stack.IsEmpty() {
			f.freeSlots++
		}
	}
	for _, entity := range b.Entities.All() {
		if name, ok := woolOf(entity); ok && isWild(entity) {
			f.sheep[name]++
		}
	}
	if cell, ok := placedBed(b); ok && isBed(b.Grid.At(cell).Name) {
		f.bed, f.toBed = b.Grid.At(cell).Name, ticksToWalk(b, cell)
	}
	if home, ok := homeOf(b); ok {
		distance := home.Entrance.Vec().Distance(b.Body.Position)
		f.hasHome, f.toHome, f.isAtHome = true, int(distance*ticksWayHome), distance <= nearHome
		f.isBurning = isInUse(b, home.furnace())
		if _, ok := chestAtHome(b); ok {
			f.hasChest, f.chest, f.isTooFull = true, maps.Clone(placesOf(b).chest), len(surplus(b)) > 0
		}
	}
	f.underWay = arrivals(b)
	return f
}

func ticksToWalk(b *bot.Bot, cell geom.Cell) int {
	return int(cell.Vec().Distance(b.Body.Position) * ticksForBlock)
}
