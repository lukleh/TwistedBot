package skills

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/know"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

// What the bot lives for, and the ways to that which are not recipes. All of this only reads facts, so it runs on another
// thread and is tested without a world.

const (
	planksForHut   = 10
	scarceFood     = 18 // with what is in its stomach. With 6 it cannot run any more, and in a day it uses about 10
	enoughFood     = 24 // what it fills, of the 20 that a player has
	meatAtOnce     = 3
	woolForBed     = 3
	wantedTorches  = 16
	stringInBow    = 3
	arrowsAtOnce   = 4
	wantedArrows   = 16 // when fewer than half of them are left
	stockOfLogs    = 32
	stockOfStone   = 64
	stockOfFood    = 60
	nearHome       = 64
	ticksToBuild   = 2000 // guesses from here on
	ticksAtChest   = 60
	ticksAtFurnace = 60
	ticksForLog    = 80
	ticksForAnimal = 200
	ticksForFlint  = 400 // one of ten blocks of gravel has one
	ticksToExplore = 600
	ticksToFind    = 3600 // a search, until there are animals, trees or ore
	ticksToFindNow = 60   // the same when it cannot wait: only what takes a moment comes first
	ticksForBlock  = 5    // on the way
	waitingCosts   = 4    // it is a fourth of the same time at work
	atTheDoor      = 70   // when it has put things away it often stands before its house and plans there
	ticksWayHome   = 7    // for a block of the way home, which is not straight
	ironForPickaxe = 3
	farDown        = 1000 // ticks of digging
	wayPickaxe     = "stone_pickaxe"
	mostForWay     = 3
	mostDiamonds   = 8 // for a chestplate
)

// facts are what the bot knows when it begins to plan.
type facts struct {
	food      int             // that it carries
	stomach   int             // 20 is full
	isWeak    bool            // hurt, and without food to get well with
	danger    int             // what a way to where monsters are costs it as it is now, in ticks
	safer     map[string]int  // how much of that goes away with each of these goals, for all the ways that it has ahead
	outside   map[string]bool // ores that it can take under the open sky
	freeSlots int
	hasHome   bool
	lacksBed  bool // that home
	bedFits   bool // its place there is free
	toHome    int  // ticks
	isAtHome  bool // near enough to make things there
	isBurning bool // the furnace at home is in use
	isInHome  bool // in the house
	isInMine  bool // so deep under the ground that the night changes nothing
	isShutIn  bool // in its hut or room, where it has only its hands
	isLate    bool // it does not go out any more before the morning
	hasLid    bool // it is under its hut, which it takes along in the morning
	canBuild  bool // a home, before the night comes
	chest     map[string]int
	farChests map[string]int // what is in those to which it does not go now
	hasChest  bool
	isTooFull bool // there is something to put away
	throws    bool // and the chest here does not want all of it
	hasRubble bool // that is earth and stone, and few other things
	stoneRoom int  // how much more of it the chest wants to which the bot goes
	chests    chestWays
	needsHalf bool           // the chest is full, and there is room to make a double chest of it
	bed       string         // that the bot has placed somewhere, empty for none
	toBed     int            // ticks
	sheep     map[string]int // that it sees, by the wool
	seesMeat  bool
	seesFowl  bool           // that has feathers
	has       map[string]int // all that it carries, also what is damaged
	forRoom   []string       // what a room or a hut can be made of
	forHome   []string
	underWay  []arriving
	stands    map[string]bool // a table or a furnace of its own that it can use here, not at home
	field     growing
	trees     forTrees
	refused   map[string]bool // steps, by the key
	searches  map[string]plan.Search
	repair    plan.Way // of the home that it has had, empty for none
	canRepair bool     // not when it has failed again and again
	inTime    bool     // the repair, before the night
	// hasBedThere is whether the bed stands in the home that it can repair. It went to look for wool instead, away from there.
	hasBedThere bool
	// wayBack is how many ticks away its home is when that is whole, but too far to live there now. 0 for none.
	wayBack int
	stairs  int                     // steps on its ways where a stair would pay, and it had none
	walks   float64                 // that are to come over them
	below   map[string]lookingBelow // how long it would dig for an ore that it does not see
}

// arriving is something under way as the planner sees it. Fetch gets so many of it, 0 for all.
type arriving struct {
	key      string
	gives    []plan.Amount
	isIn     bool // the bot does not have to go under the open sky for it
	isHere   bool // it reaches it from where it is
	way      int  // ticks
	wait     int  // ticks that are left when the bot is there
	work     int  // ticks that it takes there
	grows    bool // for days, so the bot does not wait for it
	isLittle bool // not worth the way when the bot needs nothing of it now
	fetch    func(int) bot.Order
}

// How long it takes to get one of what is dug.
type miningTime struct {
	item  string
	ticks int
}

const onlyBelow = 0 // it is hardly ever in sight, so the bot digs for it where it is, see levels.go

var (
	stoneOrBetter   = []string{"stone", "copper", "iron", "diamond", "netherite"}
	ironOrBetter    = []string{"iron", "diamond", "netherite"}
	diamondOrBetter = []string{"diamond", "netherite"}
	anyMaterial     = append([]string{"wooden", "golden"}, stoneOrBetter...)
	toolMaterials   = anyMaterial // the best one last

	miningTimes = []miningTime{{"cobblestone", 60}, {"coal", 200}, {"raw_iron", 200}, {"diamond", onlyBelow}}

	// Planned together, so that it gets the wood for all of them at once.
	basicGoals = []string{"hunger", "pickaxe", "hut", "bed in sight", "tools", "food"}
	toolKinds  = []string{"pickaxe", "sword", "axe"}
	armors     = []string{"chestplate", "leggings", "helmet", "boots"}

	// What the bot makes of diamonds, one after another, so that it has few of them in its bag. The pickaxe of 3 comes first: it
	// lasts for 1561 blocks and not for 250, and is quicker. Then what makes a fight cheaper, by what each diamond does. The sword
	// of 2 kills a zombie, a skeleton or a creeper with 3 blows and not with 4, so it takes a quarter less. Of a blow of 5 in full
	// iron the boots take away 12 % for 4 diamonds, the chestplate 20 % for 8, the helmet 12 % for 5, the leggings 12 % for 7.
	// An axe of diamonds hits no harder than one of iron, and is hardly quicker.
	ofDiamonds = []string{"pickaxe", "sword", "boots", "chestplate", "helmet", "leggings"}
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
	var all plan.Way
	for _, kind := range toolKinds {
		all = append(all, toolOf(kind, materials))
	}
	p.Goal(name+" tools", func(facts) []plan.Way { return []plan.Way{all} })
	for _, kind := range toolKinds {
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
	p.LooksWith(exploringStep())
	addGoals(p)
	addSources(p)
	return p
}

var isReached = []plan.Way{{}}

// addGoals, the most important one first.
func addGoals(p *plan.Planner[facts]) {
	swords, axes, beds := itemsEnding("_sword"), itemsEnding("_axe"), itemsNamed(isBed)
	wants := func(name string, parts ...plan.Part) {
		p.Goal(name, func(facts) []plan.Way { return []plan.Way{parts} })
	}
	p.Goal("hunger", func(f facts) []plan.Way { // this cannot wait, but a reserve can
		if !f.isShortOfFood() {
			return isReached
		}
		step := moreMeat(f)
		step.Elsewhere, step.Urgent = ticksToFindNow, true
		if f.isWeak && f.refused[step.Key] { // those here it does not get, so it looks for others
			look := exploringStep()
			look.LooksFor = []string{step.Key}
			step = look
		}
		return append(grownWays(f, enoughFood-f.goodFood()), f.moreFood(step)...)
	})
	// Before the planks of the hut: with a pickaxe it gets the rest also where there are no more trees, and it can work under
	// the ground at night. One bot kept its only planks for the hut, and had no pickaxe for 76 minutes.
	wants("pickaxe", toolOf("pickaxe", append(slices.Clone(stoneOrBetter), "wooden", "golden")))
	p.Goal("hut", func(f facts) []plan.Way {
		if f.isShutIn || f.hasLid { // it is made of them
			return isReached
		}
		return []plan.Way{{plan.Have{Items: plankNames, Count: planksForHut}}, {plan.Have{Items: stones, Count: planksForHut}}}
	})
	bed := func(f facts) []plan.Way {
		if f.hasHome && !f.lacksBed || f.hasBedThere || f.goesBack() {
			return isReached
		}
		way := plan.Way{plan.Tool(beds...)}
		if f.lacksBed && f.bedFits && f.isAtHome { // from farther away it takes it along when it comes home anyway
			step := simpleStep("put my bed into my home", f.toHome+ticksForPart, putBedIn)
			step.Inside = f.isInHome
			way = append(way, step)
		}
		return []plan.Way{way}
	}
	p.Goal("bed in sight", func(f facts) []plan.Way { // the sheep would be gone later; to look for some can wait
		if !f.seesWoolForBed() {
			return isReached
		}
		return bed(f)
	})
	wants("tools", plan.Tool(swords...), plan.Tool(axes...))
	p.Goal("food", func(f facts) []plan.Way {
		// Nothing is put aside for it: how much the bot needs is in what the food fills, and not in how many.
		if f.goodFood() >= enoughFood || f.isShortOfFood() { // then it is planned already
			return isReached
		}
		return append(grownWays(f.around(), stockOfFood-f.goodFood()), f.moreFood(moreMeat(f))...)
	})
	p.Goal("fetch", func(f facts) []plan.Way { // what is ready and near, before the bot goes away from there
		way := plan.Way{}
		for _, a := range readyNear(f.underWay) {
			way = append(way, a.step(f))
		}
		return []plan.Way{way}
	})
	saplingGoal(p)
	p.Goal("shelter", func(f facts) []plan.Way {
		if f.hasHome || f.isShutIn || f.hasLid {
			return isReached
		}
		// It keeps them from the goals that follow, otherwise it would get two or three new ones after each tool. Earth
		// first, which is of no use for anything else.
		return []plan.Way{{plan.Have{Items: []string{"dirt"}, Count: blocksForRoom}},
			{plan.Have{Items: f.forRoom, Count: blocksForRoom}}}
	})
	addTools(p, "stone", stoneOrBetter)
	p.Goal("torches", func(f facts) []plan.Way {
		if f.isInMine && f.has["torch"] >= leastTorches { // not a way to the trees for each one that it places in a tunnel
			return isReached
		}
		return []plan.Way{{plan.Have{Items: []string{"torch"}, Count: wantedTorches, Stays: true}}}
	})
	p.Goal("home", func(f facts) []plan.Way { // with all that is in it, before it begins
		if f.hasHome {
			return isReached
		}
		if f.goesBack() {
			return []plan.Way{goingHome(f)}
		}
		if len(f.repair) > 0 && f.canRepair {
			if f.refused[repairKey] || !f.inTime {
				return isReached // later: it has a house with all that is in it, and would leave that for one block
			}
			return []plan.Way{f.repair}
		}
		if !f.canBuild {
			return isReached
		}
		return []plan.Way{{plan.Have{Items: f.forHome, Count: blocksForHome}, plan.Have{Items: doorStuff.items, Count: 1},
			plan.Have{Items: []string{plan.Table}, Count: 1}, plan.Have{Items: []string{"furnace"}, Count: 1},
			plan.Have{Items: []string{"torch"}, Count: torchesInHome},
			simpleStep("build my home", ticksToBuild, buildHome)}}
	})
	p.Goal("bed", bed)
	p.Goal("chest", func(f facts) []plan.Way {
		if !f.hasHome || f.hasChest && !f.needsHalf {
			return isReached
		}
		return []plan.Way{{plan.Have{Items: []string{"chest"}, Count: 1},
			f.atChest(simpleStep("place my chest", 0, placeChest))}}
	})
	p.Goal("order", func(f facts) []plan.Way { // in the bag
		if !f.hasChest || !f.isTooFull {
			return isReached
		}
		var ways []plan.Way
		if f.chests.hasRoom || f.isInHome {
			step := f.atChest(simpleStep("put away", 0, putAway))
			if f.chests.hasRoom {
				step.Ticks = ticksAtChest + f.chests.toRoom
			}
			step.Inside = step.Inside && !f.throws // that goes before the house
			ways = append(ways, plan.Way{step})
		}
		keeps := f.hasRubble && f.stoneRoom > 0 && f.freeSlots >= freeForStock // until the morning, it would get them again
		if f.isInHome || !f.makesRoomHere() || keeps {
			return ways
		}
		here, way := simpleStep("throw away earth and stone", ticksAtChest, throwAwayHere), plan.Way{}
		if !f.hasRubble {
			here = simpleStep("put away in a new chest here", 2*ticksAtChest, putAwayHere)
			way = plan.Way{plan.Have{Items: []string{aChest}, Count: 1}}
		}
		here.Inside = f.canDig() // in its mine also at night
		return append(ways, append(way, here))
	})
	addGrowing(p)
	p.Goal("trees", treeGoal)
	// Something to do and something to build with. It fills up what is half gone: once it went out for more than 4 minutes at
	// night, through caves with monsters, for one log that it had made into planks.
	p.Goal("stock", func(f facts) []plan.Way {
		// It does not come up from the diamonds for what it can do without for a while, but then it fills up all of it.
		way, missing, part := plan.Way{}, stockOfFood-f.goodFood(), 1
		if f.isInMine && f.digsForDiamonds() {
			part = 2
		}
		if f.goodFood() >= stockOfFood/part {
			missing = 0
		}
		for _, kept := range []plan.Have{{Items: logNames, Count: stockOfLogs, Stays: true}, {Items: stones, Count: stockOfStone, Stays: true}} {
			if f.carries(kept.Items) < kept.Count/(2*part) {
				way = append(way, kept)
			}
		}
		ways := grownWays(f.around(), missing)
		if missing > f.growsSoon() {
			ways = append(ways, f.moreFood(moreMeat(f))...)
		}
		if len(ways) == 0 {
			return []plan.Way{way}
		}
		for i := range ways {
			ways[i] = append(ways[i], way...)
		}
		return ways
	})
	p.Goal("shield", func(f facts) []plan.Way { // as soon as there is iron left from the pickaxe, which gets more of it
		if f.carries(toolOf("pickaxe", ironOrBetter).Items) == 0 {
			return isReached
		}
		return []plan.Way{{plan.Tool(aShield)}}
	})
	p.Goal("bow", func(f facts) []plan.Way { // as soon as there is string for it. That comes from spiders, and it does not go for them
		if f.has[aBow]+f.chest[aBow] == 0 && f.has["string"]+f.chest["string"] < stringInBow {
			return isReached
		}
		return []plan.Way{{plan.Tool(aBow)}}
	})
	// Before the next ways to the mine, for iron. It lays them when it comes along there, so there is no step for that. Only
	// with stone that it has anyway, so that it does not go for more.
	p.Goal("stairs", func(f facts) []plan.Way {
		count := stairsToMake(f.stairs, f.has["cobblestone"], f.walks, 0)
		if count == 0 || f.has[stairBlock] >= fewestStairs || f.has[plan.Table] == 0 && !f.stands[aTable] && !(f.hasHome && f.toHome <= atTheDoor) {
			return isReached
		}
		return []plan.Way{{plan.Have{Items: []string{stairBlock}, Count: count}}}
	})
	addTools(p, "iron", ironOrBetter)
	for _, piece := range armors { // a goal for each: it wears one before it has iron for all
		wants(piece, toolOf(piece, ironOrBetter))
	}
	p.Goal("bucket", bucketGoal)
	p.Goal("arrows", func(f facts) []plan.Way {
		there, isKnown := f.below["diamond"]
		isThere := isKnown && f.digsForDiamonds() && there.start < farDown // and the chickens are far above
		if f.has[aBow] == 0 || f.carries(shotFromBow) >= wantedArrows/2 || isThere {
			return isReached
		}
		count := wantedArrows
		if begun := max(f.has["flint"], f.has["feather"]); begun > 0 { // once it looked for a fourth flint and made none of three
			count = min(count, f.carries(shotFromBow)+arrowsAtOnce*begun)
		}
		return []plan.Way{{plan.Have{Items: shotFromBow, Count: count}}}
	})
	p.Goal("iron to take along", func(f facts) []plan.Way {
		// The way down and the first diamonds wear out more than one iron pickaxe, and down there is little iron. There it
		// smelts what it has for the next one, while the old one still digs. It does not go up again for it.
		there, iron := f.below["diamond"], plan.Have{Items: []string{"iron_ingot", "raw_iron"}, Count: ironForPickaxe, Stays: true}
		if isThere := there.start < farDown; isThere && f.carries(iron.Items) >= iron.Count {
			iron.Items = iron.Items[:1]
		} else if isThere {
			return isReached
		}
		if !f.digsForDiamonds() || there.uses >= there.blocks {
			return isReached
		}
		return []plan.Way{{iron}}
	})
	p.Goal("pickaxes for the way", func(f facts) []plan.Way { // down to the diamonds it digs with stone, see spares
		there, one := f.below["diamond"], protocol.Stack{Item: protocol.ItemNamed(wayPickaxe), Count: 1}.MaxDamage()
		if !f.digsForDiamonds() || there.start < farDown || there.uses > manyUses || there.others >= there.way {
			return isReached
		}
		more := min((there.way-there.others+one-1)/one, mostForWay-f.has[wayPickaxe])
		if more <= 0 {
			return isReached
		}
		return []plan.Way{{plan.Have{Items: []string{wayPickaxe}, Count: f.has[wayPickaxe] + more, Stays: true}}}
	})
	for i, kind := range ofDiamonds {
		p.Goal("diamond "+kind, func(f facts) []plan.Way {
			// At night there can be no way to iron, but to diamonds. And two diamonds are not for the sword when it has no pickaxe.
			if !f.hasAllOfIron() || slices.ContainsFunc(ofDiamonds[:i], func(before string) bool {
				return f.carries(toolOf(before, diamondOrBetter).Items) == 0
			}) {
				return isReached
			}
			return []plan.Way{{toolOf(kind, diamondOrBetter)}}
		})
	}
	addMoreStock(p, 0, mostAhead) // it is never idle, and more of this is always of use
	p.EndlessGoal("what comes", func(f facts) []plan.Way {
		way := plan.Way{}
		for _, a := range f.underWay {
			if a.way <= nearHome*ticksForBlock && !a.grows {
				way = append(way, a.step(f))
			}
		}
		return []plan.Way{way}
	})
	p.EndlessGoal("stock that is not here", func(f facts) []plan.Way {
		return []plan.Way{lookingForStock(f)}
	})
	addMoreStock(p, mostAhead, mostDoubling)
	p.EndlessGoal("new land", func(f facts) []plan.Way {
		if lookingForStock(f) != nil { // it does that already
			return isReached
		}
		if home := goingHome(f); home != nil && f.isFarOut() {
			return []plan.Way{home}
		}
		return []plan.Way{{exploringStep()}}
	})
}

// hasAllOfIron is whether it has all tools and armor of iron or better.
func (f facts) hasAllOfIron() bool {
	return !slices.ContainsFunc(append(slices.Clip(armors), toolKinds...), func(kind string) bool {
		return f.carries(toolOf(kind, ironOrBetter).Items) == 0
	})
}

// digsForDiamonds is whether it still makes something of them.
func (f facts) digsForDiamonds() bool {
	return f.hasAllOfIron() && slices.ContainsFunc(ofDiamonds, func(kind string) bool {
		return f.carries(toolOf(kind, diamondOrBetter).Items) == 0
	})
}

func (f facts) carries(items []string) (count int) {
	for _, item := range items {
		count += f.has[item]
	}
	return count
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
	step := plan.Step{Key: "get more " + what, Count: count, Ticks: ticksForOne * count, Adds: true, Elsewhere: ticksToFind,
		Do: func(count int) bot.Order { return getMore(what, count) }}
	if item != "" {
		step.Gives = []plan.Amount{{Item: item, Count: count}}
	}
	return step
}

func moreMeat(f facts) plan.Step {
	step := gettingStep("meat", "", meatAtOnce, ticksForAnimal)
	step.Unseen = !f.seesMeat
	return step
}

// canDig without going under the open sky. When the ore is where the way leads over the ground, the bot does not go there,
// see leavesTheGroundAtNight.
func (f facts) canDig() bool { return f.isInMine && !f.isShutIn }

// hasWorkshop is whether it can use a table and a furnace where it is. When its home is near it goes to those there.
func (f facts) hasWorkshop() bool {
	return !f.isShutIn && (f.isInHome || f.isInMine && !(f.hasHome && f.isAtHome))
}

// makesRoomHere is whether it does not go to a chest for that. One near its mine is as good as far away at night: it waited
// for the morning with a full bag.
func (f facts) makesRoomHere() bool { return f.chests.isFar() || f.isLate && f.canDig() }

func (f facts) atChest(step plan.Step) plan.Step {
	step.Ticks, step.Inside = ticksAtChest+f.toHome, f.isInHome
	return step
}

func (f facts) isShortOfFood() bool { return f.isWeak || f.stomach+f.goodFood() < scarceFood }

func exploringStep() plan.Step {
	step := simpleStep("explore", ticksToExplore, explore)
	step.Leaves = true
	return step
}

// step to get it. The time to wait has only a part of its price, because the bot does something else meanwhile. So it does
// not start the same again while that is on its way, unless it would take very long. In its hut it takes only what it
// reaches: once it dug itself out with 6 health for what was 17 blocks away.
func (a arriving) step(f facts) plan.Step {
	return plan.Step{Key: a.key, Gives: a.gives, Ticks: ticksAtFurnace + a.way + a.work + a.wait/waitingCosts, Wait: a.wait,
		Inside: a.isIn && (a.isHere || !f.isShutIn), Do: a.fetch}
}

func diggingWay(f facts, item string, count int) plan.Way {
	for _, m := range miningTimes {
		if m.item == item && m.ticks != onlyBelow {
			step := gettingStep(item, item, count, m.ticks)
			step.Inside, step.Danger = f.canDig(), f.dangerAt(item)
			return plan.Way{toolOf("pickaxe", pickaxesFor(item)), step}
		}
	}
	return nil
}

// dangerAt the place where it digs for this. Ore is in caves, or deep down; stone is everywhere, so it takes that beside it.
func (f facts) dangerAt(item string) int {
	if !minedOf(item).isOre() || f.outside[item] {
		return 0
	}
	return f.danger
}

const lookBelowFor = "look under the ground for "

// needsIron is whether the bot gets it only with a pickaxe of iron or better.
func needsIron(item string) bool { return !slices.Contains(pickaxesFor(item), "stone") }

// belowWay is to dig where the bot sees none, nil when that makes no sense now.
func belowWay(f facts, item string, count int) plan.Way {
	found, ok := f.below[item]
	if !ok || f.isShortOfFood() || needsIron(item) && !f.hasAllOfIron() {
		return nil // such ore lies deep, so it goes there in iron
	}
	pickaxe := toolOf("pickaxe", pickaxesFor(item))
	pickaxe.Stays = !found.needsNew
	return plan.Way{pickaxe, plan.Step{Key: lookBelowFor + item, Count: count, Ticks: found.start + found.each*count, Adds: true,
		Gives: []plan.Amount{{Item: item, Count: count}}, Inside: f.canDig(), Danger: f.danger,
		Do: func(count int) bot.Order { return lookUnderGround(item, count) }}}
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
	p.Source(names, func(f facts, _ *plan.Draft, item string, count int) []plan.Way {
		var ways []plan.Way
		for _, way := range []plan.Way{diggingWay(f, item, count), belowWay(f, item, count)} {
			if way != nil {
				ways = append(ways, way)
			}
		}
		return ways
	})
	p.Source([]string{"flint", "feather"}, func(f facts, _ *plan.Draft, item string, count int) []plan.Way {
		switch item {
		case "flint":
			step := gettingStep(item, item, count, ticksForFlint)
			step.Inside = f.canDig()
			return []plan.Way{{step}}
		case "feather":
			step := gettingStep(item, item, count, ticksForAnimal)
			step.Unseen = !f.seesFowl
			return []plan.Way{{step}}
		}
		return nil
	})
	p.Source(smeltedForGoals, smelting)
	p.Source(itemsEnding("_wool"), wool)
	p.Source(nil, bedAgain)
	p.Source(nil, atHome)
	p.Source(nil, fromChest)
	p.Source(nil, fetching)
}

// wool of a colour of which the bot sees enough sheep. White ones are the most common: of those it takes what is there, and
// looks for the rest.
func wool(f facts, d *plan.Draft, item string, count int) []plan.Way {
	if !strings.HasSuffix(item, "_wool") {
		return nil
	}
	_, planned := d.Planned("get more " + item)
	left := f.sheep[item] - planned
	if left < count && item != "white_wool" {
		return nil
	}
	if 0 < left && left < count {
		count = left
	}
	step := gettingStep(item, item, count, ticksForAnimal)
	step.Unseen = left <= 0
	return []plan.Way{{step}}
}

// seesWoolForBed is whether there is enough of one colour, or some of the most common one.
func (f facts) seesWoolForBed() bool {
	for name, count := range f.sheep {
		if (name == "white_wool" || count+f.has[name] >= woolForBed) && !f.searches["get more "+name].Missing {
			return true
		}
	}
	return false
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
	way, ok := f.chests.toItem[item]
	if !ok {
		way = f.toHome
	}
	step := f.atChest(plan.Step{Key: key, Count: count, Gives: []plan.Amount{{Item: item, Count: count}},
		Adds: true, Do: func(count int) bot.Order {
			return bot.Order{Skill: "take out", Title: fmt.Sprintf("take %d %s out of my chest", count, item),
				Run: func(j *bot.Job) { takeOut(j, item, count) }}
		}})
	step.Ticks = ticksAtChest + way
	return []plan.Way{{step}}
}

// fetching from where it is the soonest: of some furnaces that are alike the order does not matter. One under the open sky
// can be of no use now, so the soonest of the others is another way.
func fetching(f facts, d *plan.Draft, item string, count int) []plan.Way {
	var best, inside *plan.Step
	for _, a := range f.underWay {
		at := slices.IndexFunc(a.gives, func(g plan.Amount) bool { return g.Item == item && g.Count > 0 })
		if again, _ := d.Planned(a.key); at < 0 || again > 0 || f.refused[a.key] || a.grows && a.wait > 0 {
			continue
		}
		step := a.part(at, count).step(f)
		if best == nil || step.Ticks < best.Ticks {
			best = &step
		}
		if step.Inside && (inside == nil || step.Ticks < inside.Ticks) {
			inside = &step
		}
	}
	if best == nil {
		return nil
	}
	ways := []plan.Way{{*best}}
	if inside != nil && !best.Inside {
		ways = append(ways, plan.Way{*inside})
	}
	return ways
}

// part of it is ready sooner than all: three ingots for a pickaxe do not wait for the other ones in the furnace. On those
// the plan still counts for later.
func (a arriving) part(at, count int) arriving {
	there, fetch := a.gives[at], a.fetch
	if a.wait == 0 || count >= there.Count {
		return a
	}
	a.wait = max(0, a.wait-(there.Count-count)*smeltingTicks)
	a.fetch = func(int) bot.Order { return fetch(count) }
	return a
}

// ---- the furnace

// smeltedForGoals are the results that a goal can need. With all of the game the search here takes too long.
var smeltedForGoals = []string{"charcoal", "iron_ingot"}

type fuel struct {
	names []string
	ticks int // how long one burns
}

// fuels for the furnace, the first ones are taken first. Planks of the nether do not burn.
var fuels = sync.OnceValue(func() []fuel {
	burn := func(names []string, ticks int) fuel {
		return fuel{slices.DeleteFunc(slices.Clone(names), func(name string) bool {
			return know.FactsOf(named("item:"+name)).Fuel != ticks
		}), ticks}
	}
	return []fuel{burn([]string{"coal", "charcoal"}, 1600), burn(plankNames, 300)}
})

// smelting is two steps: the bot puts it to the furnace, and gets it from there later. The furnace is in use meanwhile.
func smelting(f facts, _ *plan.Draft, item string, count int) []plan.Way {
	if !slices.Contains(smeltedForGoals, item) {
		return nil
	}
	return smeltingWays(f, item, count)
}

// smeltingWays are one for each fuel.
func smeltingWays(f facts, item string, count int) (ways []plan.Way) {
	from := smelted()[item]
	for _, fuel := range fuels() {
		load := plan.Step{Key: "smelt at my furnace " + item, Count: count, Ticks: ticksAtFurnace, Adds: true,
			Elsewhere: ticksToExplore, Inside: f.hasWorkshop(), Do: func(count int) bot.Order { return smeltAtFurnace(item, count) }}
		later := arriving{key: "fetch " + item, isIn: f.hasWorkshop(), wait: count * smeltingTicks,
			gives: []plan.Amount{{Item: item, Count: count}, {Item: "furnace", Count: 1}}}.step(f)
		later.Ticks = ticksAtFurnace + later.Wait // nothing is won yet, other ways can be quicker
		way := plan.Way{plan.Have{Items: []string{aFurnace}, Count: 1}}
		if f.stands[aFurnace] {
			way, later.Gives = nil, later.Gives[:1]
		}
		ways = append(ways, append(way, plan.Have{Items: from, Count: count},
			plan.Have{Items: fuel.names, Count: (count*smeltingTicks + fuel.ticks - 1) / fuel.ticks}, load, later))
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
	f := facts{food: foodOf(b), stomach: fullFood, isWeak: needsFoodToHeal(b),
		has: b.Inventory.Counts(), sheep: map[string]int{}, canBuild: !isTooLateToBuild(b),
		forRoom: itemsNamed(isBuildingMaterial), forHome: itemsNamed(isHomeMaterial),
		isInHome: isInHome(b), isInMine: isUnderGround(&b.Grid.View, feetOf(b)), isShutIn: housingOf(b).isClosedIn(b), isLate: isTimeToGoIn(b),
		hasLid: housingOf(b).lid != nil}
	for _, stack := range b.Inventory.Slots[bot.MainSlot:bot.OffhandSlot] {
		if stack.IsEmpty() {
			f.freeSlots++
		}
	}
	if canStarve(b) && b.Status.IsKnown {
		f.stomach = b.Status.Food
	}
	for _, animal := range animalsNear(b) { // the same that it hunts
		f.seesMeat = true // all of them have some
		f.seesFowl = f.seesFowl || animal.Name == "chicken"
		if name, ok := woolOf(animal); ok {
			f.sheep[name]++
		}
	}
	if cell, ok := placedBed(b); ok && isBed(b.Grid.At(cell).Name) {
		f.bed, f.toBed = b.Grid.At(cell).Name, ticksToWalk(b, cell)
	}
	if home, ok := homeOf(b); ok {
		distance := home.Entrance.Vec().Distance(b.Body.Position)
		f.hasHome, f.toHome, f.isAtHome = true, int(distance*ticksWayHome), distance <= nearHome
		f.isBurning, f.lacksBed = isInUse(b, home.furnace()), !hasBedIn(b, home)
		f.bedFits = f.lacksBed && hasPlaceForBed(b, home)
		if f.isAtHome {
			f.field, f.trees = growingNear(b, home), treesNear(b, home)
		}
		if atHome, ok := chestAtHome(b); ok {
			more := surplus(b)
			f.hasChest, f.chest, f.isTooFull, f.hasRubble = true, inChests(b), len(more) > 0, hasRubbleToThrow(b, more)
			f.chests = chestWaysOf(b)
			f.needsHalf = needsHalf(b, atHome)
			into, _ := chestToFill(b)
			if f.isInHome && isTimeToGoIn(b) { // it does not go out to the others
				f.chest, f.throws = maps.Clone(atHome.store.content), into != atHome
				f.chests = onlyChest(b, atHome)
			}
			f.farChests = inFarChests(b, f.chest)
			f.stoneRoom = max(0, roomForRubble(into.store.content, stones[0]))
			for name, count := range notNeeded(b) {
				f.throws = f.throws || isPlenty(name) && count > roomForRubble(into.store.content, name)
			}
		}
	} else {
		f.repair, f.canRepair = toRepair(b), livingOf(b).refused[repairKey].ticks < refusedTicks<<(mostRepairs-1)
		f.inTime = isInTimeToRepair(b, f.repair)
		f.hasBedThere = f.canRepair && len(f.repair) > 0 && hasBedIn(b, *placesOf(b).home)
	}
	if f.danger = dangerFor(b); f.danger > 0 {
		f.safer, f.outside = saferWith(b), oresOutside(b)
	}
	f.trees.lying = len(lyingSaplings(b)) > 0
	f.wayBack = wayBackHome(b)
	f.underWay, f.stands = arrivals(b), standingHere(b)
	f.below = looksBelow(b)
	f.stairs, f.walks = stairsLacking(b), walksToCome(b, feetOf(b))
	return f
}

func ticksToWalk(b *bot.Bot, cell geom.Cell) int {
	return int(cell.Vec().Distance(b.Body.Position) * ticksForBlock)
}
