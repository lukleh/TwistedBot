package skills

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// The ground as a source: stone, ore and earth. The bot takes what it sees and gets to, the nearest first. When it gets
// to nothing it digs: to ore that it sees, or stairs down.
//
// Before each block it looks once, on another thread, at all that it can get to and come back from. Every block is
// judged by that, so a hundred that it cannot get to cost no more than one.

var miningLog = logbook.Log("MINING")

const (
	nearGround     = 6    // blocks, in which the bot looks for what is everywhere
	cellsNear      = 4000 // that the first look takes, about 35 blocks to each side
	mostStairs     = 60   // steps
	seedsOfStairs  = 200  // cells where they could begin
	wayToMine      = 128  // blocks
	lookAgainAfter = 48   // blocks from where the bot has looked for ore everywhere
	farTunnel      = 16   // blocks to the ore
	mostTargets    = 12   // to which it looks for a tunnel at once
	aLittleMore    = 2    // blocks of the way; places to stand in that are as good
	mostTries      = 2
	refusedFor     = 12000 // ticks
	sameRegion     = 24    // blocks
	farBelow       = 16    // blocks
	cheapHere      = 20    // blocks of a way that take as long; for more than that the bot does not stay longer
)

func isMined(item string) bool { _, ok := minedItems[item]; return ok }

func newGround(b *bot.Bot, item string) (wanted, source) {
	g := &groundSource{bot: b, item: item, mined: minedOf(item), trip: Trip{CanLeave: true}, direction: stairDirections[0],
		badSteps: map[digStep]bool{}, useless: map[standing]bool{}, tries: map[geom.Cell]int{}}
	return wanted{item, "blocks", func(s protocol.Stack) bool { return slices.Contains(itemsOf(item), s.Name()) }}, g
}

// groundSource is for one order.
type groundSource struct {
	bot  *bot.Bot
	item string
	mined

	next *groundPlan // what get does; nil when it has to be found out
	trip Trip        // it knows between which cells the bot has got stuck

	ore       []geom.Cell // all that it has seen from lookedAt
	lookedAt  *geom.Cell
	seesMore  bool // that it cannot get to
	hasNoRoom bool

	begun     *groundPlan // steps of a tunnel or of stairs, still to dig
	bottom    *geom.Cell  // of its stairs
	steps     int
	goesUp    bool
	direction geom.Cell
	badSteps  map[digStep]bool // that did not work
	hasBeenIn bool             // or on its way to an old mine

	looks bool // with level tunnels for what it does not see, see levels.go
	vain  int  // steps since the last ore
	gains int  // steps of level tunnels, and ore
	level *level

	useless map[standing]bool
	tries   map[geom.Cell]int // that failed
}

// standing in a cell the bot has turned out not to reach the block.
type standing struct{ stand, block geom.Cell }

// groundPlan is the next thing to do: go to one of the stands and dig the block, or dig the steps, or go to the old mine.
type groundPlan struct {
	block    geom.Cell
	stands   []geom.Cell
	way      float64 // to the first of the stands or steps
	steps    []digStep
	isStairs bool
	isUp     bool
	isLevel  bool
	mine     *geom.Cell

	out    *geom.Cell // of the hole of the block, where the bot needs its own blocks for that, see hole.go
	inHole float64    // what that costs
	hole   *hole      // in which the bot is already
}

// cost of a block or a tunnel in blocks of a way. Stairs and level tunnels lead to nothing that the bot knows of.
func (p *groundPlan) cost() float64 {
	switch {
	case p.isStairs || p.isLevel || p.mine != nil:
		return math.Inf(1)
	case p.steps != nil:
		return p.way + float64(len(p.steps))*(1+2*digPrice)
	}
	return p.way + digPrice + p.inHole
}

// ---- what was refused

// refusal of ore, which the bot remembers also in the next orders. Otherwise it goes to the same ore again and again.
type refusal struct {
	until   int       // tick
	from    geom.Cell // where the bot was
	isNoWay bool      // from there; from elsewhere there may be one
	isDear  bool      // from there it costs more than it is worth, and a few blocks farther on perhaps not
}

type refusals struct {
	of map[string]map[geom.Cell]refusal
} // by the dimension

func refusalsOf(b *bot.Bot) map[geom.Cell]refusal {
	all := bot.State[refusals](b)
	if all.of == nil {
		all.of = map[string]map[geom.Cell]refusal{}
	}
	here := all.of[b.Dimension.Name]
	if here == nil {
		here = map[geom.Cell]refusal{}
		all.of[b.Dimension.Name] = here
	}
	maps.DeleteFunc(here, func(_ geom.Cell, r refusal) bool { return r.until <= b.Ticks })
	return here
}

func (g *groundSource) refuse(isNoWay bool, cells ...geom.Cell) {
	if !g.isOre() { // of the others there is enough
		return
	}
	b := g.bot
	known, from, ticks := refusalsOf(b), b.Body.Position.Cell(), refusedFor
	if now, ok := timeOfDay(b); ok && isNoWay && isAlone(b) && isTimeToGoIn(b) && isUnderGround(&b.Grid.View, feetOf(b)) {
		ticks = min(ticks, lightTicks-now) // by day there can be a way over the open ground, see staysUnder
	}
	for _, cell := range cells {
		known[cell] = refusal{until: b.Ticks + ticks, from: from, isNoWay: isNoWay}
	}
}

func (g *groundSource) refused() map[geom.Cell]bool {
	out, here := map[geom.Cell]bool{}, g.bot.Body.Position.Cell()
	for cell, r := range refusalsOf(g.bot) {
		if region := map[bool]float64{true: nearHole, false: sameRegion}[r.isDear]; !r.isNoWay || r.from.Distance(here) <= region {
			out[cell] = true
		}
	}
	return out
}

// moved keeps what was refused: whether there can be a way now depends on how far away the bot is, see refused.
func (g *groundSource) moved() { g.next, g.begun = nil, nil }

// ---- the interface

func (g *groundSource) nearest(j *bot.Job, lying map[string]int) (at geom.Vec, ok bool) {
	b := j.Bot
	g.next, g.hasNoRoom = nil, !g.hasRoom(lying)
	if g.hasNoRoom || !g.hasTool() {
		return at, false
	}
	if g.next = g.find(j, false); g.next == nil {
		return at, false
	}
	switch {
	case g.next.mine != nil:
		return middle(*g.next.mine), true
	case g.next.steps != nil: // what it looks for is somewhere down there, so what lies around goes first
		return b.Body.Position.Offset(0, -farBelow, 0), true
	}
	return g.next.block.Vec().Offset(0.5, 0.5, 0.5), true
}

func (g *groundSource) get(j *bot.Job) (falls int, ok bool) {
	if g.next == nil {
		if g.next = g.find(j, false); g.next == nil {
			return 0, false
		}
	}
	now := g.next
	g.next = nil
	switch {
	case now.mine != nil:
		g.goToMine(j, *now.mine)
		return 0, true
	case now.steps != nil:
		return g.dig(j, now), true
	}
	return g.mine(j, now)
}

// hasMoreHere is whether the next ore is right beside the bot, so that it costs less now than on a way of its own. Of
// the others there is enough everywhere.
func (g *groundSource) hasMoreHere(j *bot.Job) bool {
	if !g.isOre() || !g.hasRoom(nil) || !g.hasTool() {
		return false
	}
	g.next = g.find(j, true)
	return g.next != nil && g.next.cost() <= cheapHere
}

func (g *groundSource) pickUp(j *bot.Job, drop *bot.Entity) { pickUp(j, drop, g.withWayBack(j)) }

// withWayBack chooses one of the cells, to which the bot gets and from which it comes back to where it is now.
func (g *groundSource) withWayBack(j *bot.Job) func([]geom.Cell) []geom.Cell {
	return func(cells []geom.Cell) []geom.Cell {
		result := Search(j, path.Query{Start: lands(j), Goals: cells, Return: path.ByEachStep, MaxCells: cellsNear})
		if result.Outcome != path.Found {
			return nil
		}
		return result.Way[len(result.Way)-1:]
	}
}

func (g *groundSource) whyNoMore() (routine.Reason, string) {
	switch {
	case !g.hasTool():
		return routine.Missing, "no tool that gets " + g.item
	case g.hasNoRoom:
		return routine.Refused, "no room for the other " + g.item + " that I see"
	case g.looks && g.vain > 0: // it has done what it can here
		return routine.NotFound, fmt.Sprintf("have dug %d steps without any more %s", g.vain, g.item)
	case g.seesMore:
		return routine.NoPath, "cannot get to the other " + g.item + " that I see, or not back"
	}
	return routine.NotFound, "see no more blocks with " + g.item
}

// hasTool that gets something from one of the blocks.
func (g *groundSource) hasTool() bool {
	for number := range gamedata.Blocks {
		if block := &gamedata.Blocks[number]; slices.Contains(g.from, block.Name) &&
			isDroppedWith(g.bot, blocks.Of(block.FirstState)) {
			return true
		}
	}
	return false
}

// hasRoom for what drops from one more block, when all that lies there is picked up too.
func (g *groundSource) hasRoom(lying map[string]int) bool {
	empty, room := 0, map[string]int{}
	for _, stack := range g.bot.Inventory.Slots[bot.MainSlot:bot.OffhandSlot] {
		if stack.IsEmpty() {
			empty++
		} else if stack.Changes == "" {
			room[stack.Name()] += stack.MaxStack() - stack.Count
		}
	}
	for name, count := range lying {
		if more := count - room[name]; !slices.Contains(itemsOf(g.item), name) && more > 0 {
			size := max(1, protocol.ItemNamed(name).MaxStack())
			empty -= (more + size - 1) / size
		}
	}
	// Of a new stack only the first one: until the bot has it, something else can take the slot.
	return !slices.ContainsFunc(itemsOf(g.item), func(name string) bool { // any of them can be the next
		return lying[name] >= room[name] && (empty <= 0 || lying[name] > room[name])
	})
}

// ---- what to do next

// find is nil when there is nothing that the bot could get. OnlyHere is for what it sees right beside it.
func (g *groundSource) find(j *bot.Job, onlyHere bool) *groundPlan {
	defer j.Doing("look for %s", g.item)()
	b := j.Bot
	standStill(j)
	start := lands(j)
	if g.begun != nil && !g.isStillGood(g.begun.steps[0]) {
		if g.begun.isLevel {
			placesOf(b).endLevel(b, g.begun.steps[0].from, "it cannot go on")
		}
		g.begun = nil
	}
	view := b.Grid.Freeze()
	l := look{
		soil: g.soilToDig(view), mined: g.mined, start: start, refused: g.refused(),
		useless: maps.Clone(g.useless), ore: g.ore, looksEverywhere: g.isOre() &&
			(g.lookedAt == nil || g.lookedAt.Distance(start) > lookAgainAfter), begun: g.begun, onlyHere: onlyHere, perils: perilsOf(b, view)}
	isForMore := !g.isOre() || !isAlone(b) || g.looks // alone it looks for ore at the height where that is common
	most := mostStairs
	if g.looks {
		most = mostToLevel
	}
	if isDown := g.isDeep && g.steps < most && (isForMore || leadsToMore(g.item, start.Y)); isDown && l.perils.has(start) {
		placesOf(b).sayLeftOut(b, "digging down for "+g.item, start)
	} else if isDown {
		l.down = &digSearch{direction: g.direction, bad: maps.Clone(g.badSteps)}
		l.bottom = g.bottom
		if mine, ok := placesOf(b).mineNear(b, wayToMine); ok && isAlone(b) && g.steps == 0 &&
			(isForMore || leadsToMore(g.item, mine.Y)) {
			if mine.Distance(start) <= nearGround {
				l.bottom = &mine
			} else if !g.hasBeenIn {
				l.mine = &mine
			}
		}
	}
	if g.looks {
		l.levels = &levelSearch{item: g.item, old: placesOf(b).levelsHere(b), work: rockWorkOf(b), bad: maps.Clone(g.badSteps),
			highest: highestLevel(b), perils: l.perils}
		if g.steps > 0 {
			l.levels.goesUp = &g.goesUp
		}
		l.isVain = g.vain >= mostInVain
	}
	l.worth = worthOfOre(b, g.item, l.down != nil || g.looks)
	found := routine.Compute(j.Routine, func(ctx context.Context) found { return l.look(ctx) }).Result()
	if l.looksEverywhere {
		g.lookedAt, g.ore = &start, found.ore
	}
	g.seesMore = found.seesMore
	if found.leftOut != nil {
		placesOf(b).sayLeftOut(b, "the "+g.item+" there", *found.leftOut)
	}
	g.refuse(true, found.noWay...)
	for _, cell := range found.tooDear {
		refusalsOf(b)[cell] = refusal{b.Ticks + refusedFor, start, true, true}
	}
	if found.isDeepest {
		placesOf(b).forgetMine(b, *l.bottom)
	}
	return found.plan
}

// look is what a look around needs, and what it does on another thread.
type look struct {
	soil *soil
	mined
	start           geom.Cell
	refused         map[geom.Cell]bool
	useless         map[standing]bool
	ore             []geom.Cell
	looksEverywhere bool
	onlyHere        bool    // nothing farther than nearGround, and no stairs
	worth           float64 // ticks, of one of the ore
	hole            *hole   // in which it looks for more, nil when there is none
	begun           *groundPlan
	down            *digSearch // for new stairs, nil when it must not dig any
	bottom          *geom.Cell // of its stairs, where they have to go on
	mine            *geom.Cell // to go to before it digs new ones
	perils          perils

	levels *levelSearch // nil when it does not look for ore with them
	isVain bool         // it has looked long enough

	notes *groundNotes // nil when there is no debug log
}

type found struct {
	plan     *groundPlan
	ore      []geom.Cell // everywhere, when it has looked
	noWay    []geom.Cell // ore that it gets to in no way
	tooDear  []geom.Cell // ore that is not worth the steps from here
	seesMore bool
	leftOut  *geom.Cell // one of what it wants and where it does not go, because it has died there
	// isDeepest says that the stairs do not get deeper.
	isDeepest bool
}

func (l *look) look(ctx context.Context) (out found) {
	if logbook.IsDebugging() {
		l.notes = &groundNotes{}
		defer func() { l.describe(out) }()
	}
	if l.looksEverywhere {
		l.ore = l.everywhere(ctx)
		out.ore = l.ore
	}
	wanted, isMore := l.candidates(&out)
	if l.onlyHere {
		wanted = slices.DeleteFunc(wanted, func(c geom.Cell) bool { return c.Distance(l.start) > nearGround })
	}
	l.notes.sees(wanted)
	out.seesMore = isMore || len(wanted) > 0
	query := path.Query{Start: l.start, Return: path.ByEachStep, MaxCells: cellsNear, For: "where to dig"}
	query.Price, query.Forbids = l.soil.staysUnder(l.start)
	near := path.Flood(ctx, l.soil.View, query)
	reached := standsIn(near)
	l.notes.gets(near)
	if out.plan = l.block(ctx, wanted, reached); out.plan != nil && (!l.isOre() || out.plan.cost() <= cheapHere) {
		return out
	}
	isCheaper := func(p *groundPlan) bool { return out.plan == nil || p.cost() < out.plan.cost() } // than to walk to other ore
	goesOn := l.begun != nil && near.Has(l.begun.steps[0].from) && !l.leadsToPeril(l.begun.steps[:1], &out)
	if goesOn && isCheaper(l.begun) && !l.begun.isStairs && !l.begun.isLevel {
		out.plan = l.begun
		return out
	}
	if l.isOre() && len(wanted) > 0 {
		if out.plan == nil && !near.IsWhole && !l.onlyHere {
			query.MaxCells, query.For = 0, "where to dig, farther away"
			reached = standsIn(path.Flood(ctx, l.soil.View, query))
			out.plan = l.block(ctx, wanted, reached)
		}
		tunnel, isDear := l.tunnel(ctx, wanted, reached)
		if tunnel != nil && isCheaper(tunnel) && !l.leadsToPeril(tunnel.steps, &out) {
			out.plan = tunnel
		}
		if out.plan != nil {
			return out
		}
		if ctx.Err() == nil && !l.onlyHere {
			for _, cell := range wanted {
				if isDear && cell.Distance(l.start) <= farTunnel {
					out.tooDear = append(out.tooDear, cell)
				} else {
					out.noWay = append(out.noWay, cell)
				}
			}
		}
	}
	stairs := -1
	if l.levels != nil && !l.isVain && !l.onlyHere && !goesOn {
		out.plan, stairs = l.levels.next(l, reached)
	}
	switch {
	case l.isVain:
	case goesOn:
		out.plan = l.begun
	case stairs == 0 || l.levels != nil && l.levels.goesUp != nil && *l.levels.goesUp != (stairs > 0): // not up and down again
	case l.down == nil || l.onlyHere:
	case l.mine != nil && stairs < 0:
		out.plan = &groundPlan{mine: l.mine}
	default:
		l.down.seeds, l.down.isUp = l.seedsOfStairs(near, reached), stairs > 0
		switch steps := l.levels.toHeight(l.down.search(ctx, l.soil)); {
		case l.leadsToPeril(steps, &out):
		case len(steps) > 0:
			out.plan = &groundPlan{steps: steps, isStairs: true, isUp: l.down.isUp}
		case !l.down.isUp:
			out.isDeepest = l.bottom != nil && ctx.Err() == nil
		}
	}
	return out
}

// leadsToPeril is whether it would dig its way to where it has died.
func (l *look) leadsToPeril(steps []digStep, found *found) bool {
	for _, step := range steps {
		if l.perils.leadsIn(step.from, step.to) {
			found.leftOut = &step.to
			return true
		}
	}
	return false
}

// everywhere are the open blocks with the ore in all that the server shows.
func (l *look) everywhere(ctx context.Context) (out []geom.Cell) {
	states := map[int]bool{}
	for id := range gamedata.StateCount {
		if slices.Contains(l.from, blocks.Of(id).Name) {
			states[id] = true
		}
	}
	for _, column := range l.soil.Columns() {
		if ctx.Err() != nil {
			return nil
		}
		for _, cell := range l.soil.Chunk(column).Find(states) {
			if l.soil.isOpen(cell) {
				out = append(out, cell)
			}
		}
	}
	return out
}

// candidates are the blocks that the bot may take, without those that were refused before. IsMore says that there are
// such.
func (l *look) candidates(found *found) (out []geom.Cell, isMore bool) {
	seen := map[geom.Cell]bool{}
	add := func(cell geom.Cell) {
		if seen[cell] || !l.soil.has(l.soil.At(cell), isWanted) || !l.soil.isOpen(cell) {
			return
		}
		seen[cell] = true
		if no := l.soil.whyNotMine(cell); !no.isAllowed() {
			l.notes.leavesOut(l.soil.View, cell, no)
			return
		}
		if l.perils.leavesOut(l.start, cell) {
			l.notes.leavesOut(l.soil.View, cell, noDig{why: "it has died around there", at: cell})
			found.leftOut = &cell
			return
		}
		if l.refused[cell] {
			l.notes.leavesOut(l.soil.View, cell, noDig{why: "it has not got it before", at: cell})
			isMore = true
		} else {
			out = append(out, cell)
		}
	}
	for x := -nearGround; x <= nearGround; x++ {
		for y := -nearGround; y <= nearGround; y++ {
			for z := -nearGround; z <= nearGround; z++ {
				add(l.start.Offset(x, y, z))
			}
		}
	}
	for _, cell := range l.ore {
		add(cell)
	}
	return out, isMore
}

// stand is a cell from which the bot could dig, and what the way there costs.
type stand struct {
	place *path.Place
	cost  float64
}

// stands that the bot can get to and come back from.
type stands struct {
	of            map[geom.Cell]stand
	lowest, most  geom.Cell // corners of the box with all of them
	inOrderOfCost []geom.Cell
}

func standsIn(reach *path.Reach) stands {
	out := stands{of: map[geom.Cell]stand{}}
	for place, cost := range reach.All() {
		c := place.Cell
		if len(out.of) == 0 {
			out.lowest, out.most = c, c
		}
		out.lowest = geom.Cell{X: min(out.lowest.X, c.X), Y: min(out.lowest.Y, c.Y), Z: min(out.lowest.Z, c.Z)}
		out.most = geom.Cell{X: max(out.most.X, c.X), Y: max(out.most.Y, c.Y), Z: max(out.most.Z, c.Z)}
		if place.CanStand && !place.CanHold { // in water it swims up and down
			out.of[c] = stand{place, cost}
			out.inOrderOfCost = append(out.inOrderOfCost, c)
		}
	}
	return out
}

func (s stands) isAwayFrom(cell geom.Cell, blocks int) bool {
	return cell.X < s.lowest.X-blocks || cell.X > s.most.X+blocks || cell.Y < s.lowest.Y-blocks ||
		cell.Y > s.most.Y+blocks || cell.Z < s.lowest.Z-blocks || cell.Z > s.most.Z+blocks
}

// around the block are those from which the bot could reach it, the cheapest first.
func (s stands) around(block geom.Cell) (out []stand) {
	const side, up = 5, 7
	for x := -side; x <= side; x++ {
		for z := -side; z <= side; z++ {
			for y := -up; y <= side; y++ {
				at, ok := s.of[block.Offset(x, y, z)]
				if ok && distanceToBlock(at.place.Middle().Offset(0, eyeLevel, 0), block) <= reachDistance {
					out = append(out, at)
				}
			}
		}
	}
	slices.SortStableFunc(out, func(a, b stand) int { return cmp.Compare(a.cost, b.cost) })
	return out
}

// isGoodFor digging: not what is lower than the feet, the bot would get into a hole. One block is not too much for ore, and
// with blocks to come up again as many as it may fall.
func (l *look) isGoodFor(at *path.Place, block geom.Cell) bool {
	lowest := at.Cell.Y
	if l.isOre() {
		lowest--
		if l.soil.mayLay != nil {
			lowest = at.Cell.Y - path.MaxFall
		}
	}
	if block.Y < lowest || block == at.Cell.Offset(0, -1, 0) || l.useless[standing{at.Cell, block}] {
		return false
	}
	hit, _, ok := aimAt(l.soil.View, at.Middle().Offset(0, eyeLevel, 0), block, l.mayCut)
	return ok && hit.Cell != at.Cell.Offset(0, -1, 0)
}

// mayCut is what the bot digs when it is before the block that it wants.
func (l *look) mayCut(block grid.Block) bool {
	return l.soil.mayCutThrough(block.Cell) || l.soil.mayMine(block.Cell)
}

// block is the one with the shortest way, of which the bot also gets what falls.
func (l *look) block(ctx context.Context, wanted []geom.Cell, reached stands) *groundPlan {
	type choice struct {
		block  geom.Cell
		stands []stand
		first  int
	}
	var choices []choice
	eyes := middle(l.start).Offset(0, eyeLevel, 0)
	for _, block := range wanted {
		if reached.isAwayFrom(block, nearGround) {
			l.notes.leavesOut(l.soil.View, block, noDig{why: "it is too far from where the bot gets", at: block})
			continue
		}
		around := reached.around(block)
		first := slices.IndexFunc(around, func(s stand) bool { return l.isGoodFor(s.place, block) })
		if first >= 0 {
			choices = append(choices, choice{block, around, first})
		} else if len(around) == 0 {
			l.notes.leavesOut(l.soil.View, block, noDig{why: "no place to stand in is near enough", at: block})
		} else {
			l.notes.leavesOut(l.soil.View, block, noDig{why: "from none of the places near it can the bot dig it: something is " +
				"before it, or it is too low", at: around[0].place.Cell})
		}
	}
	slices.SortStableFunc(choices, func(a, b choice) int {
		return cmp.Or(cmp.Compare(a.stands[a.first].cost, b.stands[b.first].cost),
			cmp.Compare(distanceToBlock(eyes, a.block), distanceToBlock(eyes, b.block)))
	})
	var best *groundPlan
	for _, c := range choices {
		out := &groundPlan{block: c.block, way: c.stands[c.first].cost, hole: l.hole}
		if best != nil && best.cost() <= out.cost() {
			break
		}
		carries := closesAWay(l.hole.left(l.soil.View), []geom.Cell{c.block})
		if l.hole != nil && carries {
			l.notes.leavesOut(l.soil.View, c.block, noDig{why: wouldClose, at: c.block})
			continue
		}
		why := ""
		switch {
		case !l.getsWhatFalls(c.block, reached):
			why = "it would not get what falls from it"
		case carries:
			why = wouldClose
		}
		if why != "" || l.hole != nil {
			exit, cost, ok := l.outOf(ctx, c.block, c.stands[c.first].place.Cell)
			if !ok {
				l.notes.leavesOut(l.soil.View, c.block, noDig{why: cmp.Or(why, "the bot would not come out of its hole"), at: c.block})
				continue
			}
			out.out, out.inHole = &exit, cost
			if !l.isWorth(out.cost(), c.block, wanted) {
				l.notes.leavesOut(l.soil.View, c.block, noDig{why: "it is not worth the time", at: c.block})
				continue
			}
			if best != nil && best.cost() <= out.cost() {
				continue
			}
		}
		for _, s := range c.stands[c.first:] {
			if s.cost > c.stands[c.first].cost+aLittleMore {
				break
			}
			if l.isGoodFor(s.place, c.block) {
				out.stands = append(out.stands, s.place.Cell)
			}
		}
		best = out
	}
	return best
}

// getsWhatFalls is whether there is a place from which the bot picks it up, to which it gets when the block is gone, and
// back. Often that is where the block was. What is below that nobody has seen is stone as far as it knows, and not more than
// the one piece is lost when there is a hole.
func (l *look) getsWhatFalls(block geom.Cell, reached stands) bool {
	after := l.soil.opened(block)
	at, ok := whereItLands(after, block)
	if !ok {
		return false
	}
	space := path.NewSpace(after)
	for _, cell := range cellsToTakeFrom(space, at) {
		if _, ok := reached.of[cell]; ok {
			return true
		}
		place := space.At(cell)
		for _, to := range space.Next(place) {
			if _, ok := reached.of[to.Cell]; ok && space.CanGo(to, place) {
				return true
			}
		}
	}
	return false
}

// cellsToTakeFrom what lies there: a player gets what is one block from its sides, half a block under the feet or above
// the head.
func cellsToTakeFrom(space *path.Space, at geom.Vec) (out []geom.Cell) {
	const aside, below, above = 1.2, 0.4, 2.2
	for dx := -1; dx <= 1; dx++ {
		for dz := -1; dz <= 1; dz++ {
			for dy := -2; dy <= 1; dy++ {
				place := space.At(at.Cell().Offset(dx, dy, dz))
				from := at.Sub(place.Middle())
				if place.CanStand && max(from.X, -from.X, from.Z, -from.Z) < aside && -below < from.Y && from.Y < above {
					out = append(out, place.Cell)
				}
			}
		}
	}
	return out
}

// tunnel to the ore that is near and worth it, nil when there is none. IsDear says that one would lead to some that is not.
func (l *look) tunnel(ctx context.Context, wanted []geom.Cell, reached stands) (out *groundPlan, isDear bool) {
	near := slices.DeleteFunc(slices.Clone(wanted), func(c geom.Cell) bool { return c.Distance(l.start) > farTunnel })
	slices.SortStableFunc(near, func(a, b geom.Cell) int {
		return cmp.Compare(a.Distance(l.start), b.Distance(l.start))
	})
	near = near[:min(len(near), mostTargets)]
	if len(near) == 0 {
		return nil, false
	}
	to := func(steps []digStep) *groundPlan {
		return &groundPlan{steps: steps, way: reached.of[steps[0].from].cost}
	}
	q := digSearch{targets: map[geom.Cell]bool{}, isWorth: func(steps []digStep) bool {
		isWorth := l.isWorth(to(steps).cost(), steps[len(steps)-1].to, wanted)
		isDear = isDear || !isWorth
		return isWorth
	}}
	if l.down != nil {
		q.direction, q.bad = l.down.direction, l.down.bad
	}
	for _, block := range near {
		q.targets[block] = true
	}
	for _, cell := range reached.inOrderOfCost {
		if cell.Distance(l.start) <= farTunnel {
			q.seeds = append(q.seeds, digSeed{cell, reached.of[cell].cost})
		}
	}
	if steps := q.search(ctx, l.soil); steps != nil {
		out = to(steps)
	}
	return out, isDear
}

// seedsOfStairs: new ones begin where it is the easiest, but once begun they go on from their end.
func (l *look) seedsOfStairs(near *path.Reach, reached stands) (out []digSeed) {
	if l.bottom != nil {
		if near.Has(*l.bottom) {
			return []digSeed{{*l.bottom, 0}}
		}
		return []digSeed{{l.start, 0}}
	}
	for _, cell := range reached.inOrderOfCost[:min(seedsOfStairs, len(reached.inOrderOfCost))] {
		out = append(out, digSeed{cell, reached.of[cell].cost})
	}
	return out
}

// ---- doing it

// mine a block that the bot sees, with what is before it.
func (g *groundSource) mine(j *bot.Job, now *groundPlan) (falls int, ok bool) {
	b, block := j.Bot, now.block
	defer j.Doing("get %s at %v", g.item, block)()
	failed := routine.Try(func() {
		if now.out != nil {
			falls = g.empty(j, now)
		} else {
			falls = g.reachAndDig(j, now)
		}
	})
	if failed == nil {
		g.foundOre(falls)
		return falls, true
	}
	if failed.Reason == routine.NoPath {
		g.refuse(true, block)
		g.isUseless(now)
		miningLog.Msg("%s", failed.Detail)
		return 0, false
	}
	if g.tries[block]++; g.tries[block] >= mostTries && b.Grid.IsLoaded(block.X, block.Z) {
		g.refuse(false, block)
		g.isUseless(now)
	}
	panic(failed)
}

// foundOre counts for the tunnel from which it was seen.
func (g *groundSource) foundOre(falls int) {
	g.vain = 0
	g.gains += falls
	if g.level != nil {
		g.level.ore += falls
	}
}

// isUseless in this order, also when it is not ore.
func (g *groundSource) isUseless(p *groundPlan) {
	for _, stand := range p.stands {
		g.useless[standing{stand, p.block}] = true
	}
}

func (g *groundSource) reachAndDig(j *bot.Job, now *groundPlan) (falls int) {
	b := j.Bot
	g.trip.Goals, g.trip.Return = now.stands, path.ByEachStep
	g.trip.Go(j)
	standStill(j)
	here := standsOn(b)
	if !here.found || !slices.Contains(now.stands, here.cell) {
		routine.Fail(routine.Moved, "cannot reach the block from here")
	}
	soil := soilOf(b, &b.Grid.View, g.item)
	mayDig := func(cell geom.Cell) bool {
		return cell != here.cell.Offset(0, -1, 0) && (soil.mayCutThrough(cell) || g.mayMineNow(soil, cell))
	}
	if now.block.Y < here.cell.Y-1 {
		leanOver(j, now.block, mayDig)
	}
	for range mostBefore {
		if !g.mayMineNow(soil, now.block) {
			return falls // it is not what it was
		}
		hit, point, ok := aimAt(&b.Grid.View, b.Body.Eyes(), now.block, func(before grid.Block) bool { return mayDig(before.Cell) })
		if !ok || !mayDig(hit.Cell) {
			break
		}
		if hit.Cell != now.block && closesAWay(now.hole.left(&b.Grid.View), []geom.Cell{hit.Cell}) {
			break
		}
		isWanted := soil.has(hit.State, isWanted)
		dig(j, hit.Cell, point, func() bool { return mayDig(hit.Cell) })
		if isWanted {
			falls += g.atOnce
		}
		if why := shutsOutWhatFlows(j, hit.Cell); why != "" {
			routine.Fail(routine.Blocked, "%s", why)
		}
		if hit.Cell == now.block {
			return falls
		}
	}
	g.useless[standing{here.cell, now.block}] = true
	routine.Fail(routine.Blocked, "something is before the block at %v", now.block)
	return falls
}

// mayMineNow also asks for the tool, which can break.
func (g *groundSource) mayMineNow(s *soil, cell geom.Cell) bool {
	return s.mayMine(cell) && isDroppedWith(g.bot, s.At(cell))
}

// soilToDig also knows whether the bot may lay the floor of a step: as all that it places on its ways, only alone. Not beside
// something of its own, such as the furnace at the end of its stairs: it did not get there any more.
func (g *groundSource) soilToDig(view *grid.View) *soil {
	b := g.bot
	s := soilOf(b, view, g.item)
	if _, s.blocks = toLay(b); s.blocks > 0 && isAlone(b) {
		l := layerOf(b, &trade{soil: s, replaces: replaceableBlocks(b)})
		s.mayLay = func(view *grid.View, cell geom.Cell) bool {
			for thing := range l.things {
				if away := thing.Sub(cell); max(away.X, -away.X, away.Y, -away.Y, away.Z, -away.Z) <= 1 {
					return false
				}
			}
			return l.mayLay(view, cell)
		}
	}
	return s
}

func (g *groundSource) isStillGood(step digStep) bool {
	view := &g.bot.Grid.View
	blocks, no := g.soilToDig(view).toDig(step)
	if no.isAllowed() && closesAWay(view, blocks) {
		no = noDig{why: wouldClose, at: step.to}
	}
	if notes := newDigNotes(); !no.isAllowed() {
		notes.add(view, step.from, step.to, no)
		notes.write("the next of the steps", step.from, "not any more", 1, nil)
	}
	return no.isAllowed()
}

// dig the first of the steps.
func (g *groundSource) dig(j *bot.Job, now *groundPlan) (falls int) {
	if now.isStairs {
		now = g.goesOver(j, now)
	}
	b, step := j.Bot, now.steps[0]
	defer j.Doing("dig a step from %v to %v", step.from, step.to)()
	g.begun = nil
	failed := routine.Try(func() { falls = g.digStep(j, step) })
	if failed != nil {
		g.badSteps[step] = true
		if now.isLevel && !g.isStillGood(step) {
			placesOf(b).endLevel(b, step.from, "it cannot go on")
		}
		panic(failed)
	}
	if len(now.steps) > 1 {
		g.begun = &groundPlan{steps: now.steps[1:], isStairs: now.isStairs, isUp: now.isUp, isLevel: now.isLevel}
	}
	if now.isLevel {
		g.vain++
		g.gains++
		if g.level = placesOf(b).dugLevel(b, g.item, step); falls > 0 {
			g.foundOre(falls)
		}
	} else if falls > 0 {
		g.foundOre(falls)
	}
	if now.isStairs {
		g.steps++
		g.direction, g.bottom, g.goesUp = step.direction(), &step.to, now.isUp
		if !now.isUp {
			placesOf(b).dugStairs(b, step.from, step.to)
		}
	}
	lightsTheWay(j, step, now.isStairs)
	return falls
}

// goesOver the first steps at once when they are open, such as those of its older stairs, and not one after another. What is
// left begins with one to dig, or is the last one.
func (g *groundSource) goesOver(j *bot.Job, now *groundPlan) *groundPlan {
	soil, open := g.soilToDig(&j.Bot.Grid.View), 0
	for ; open < len(now.steps)-1; open++ {
		if dug, no := soil.toDig(now.steps[open]); !no.isAllowed() || len(dug) > 0 || soil.lacksFloor(now.steps[open]) {
			break
		}
	}
	if open == 0 {
		return now
	}
	(&Trip{Goals: []geom.Cell{now.steps[open].from}, Return: path.ByEachStep, GoesAgain: true}).Go(j)
	g.steps += open
	return &groundPlan{steps: now.steps[open:], isStairs: now.isStairs, isUp: now.isUp, isLevel: now.isLevel}
}

func (g *groundSource) digStep(j *bot.Job, step digStep) (falls int) {
	b := j.Bot
	if !isMostlyIn(b, step.from) { // it can be the whole way down into its mine
		(&Trip{Goals: []geom.Cell{step.from}, Return: path.ByEachStep, GoesAgain: true}).Go(j)
	}
	standStill(j)
	if !isMostlyIn(b, step.from) {
		routine.Fail(routine.Moved, "not at the end of my stairs")
	}
	soil := g.soilToDig(&b.Grid.View)
	todo, no := soil.toDig(step)
	if !no.isAllowed() {
		routine.Fail(routine.Blocked, "I must not dig from %v to %v any more, because of %s at %v: %v", step.from, step.to,
			soil.At(no.at).Name, no.at, no)
	}
	isGood := func() bool {
		left, no := soil.toDig(step)
		return no.isAllowed() && !slices.ContainsFunc(left, func(c geom.Cell) bool {
			return soil.At(c) != blocks.Unseen && !isDroppedWith(b, soil.At(c)) && !soil.has(soil.At(c), isPlant)
		})
	}
	isNew := false // nobody could stand there before
	for _, cell := range todo {
		state := b.Grid.At(cell)
		if isNothing(state) { // that it did not see before
			continue
		}
		_, point, ok := aimAt(&b.Grid.View, b.Body.Eyes(), cell, nil)
		if !ok {
			routine.Fail(routine.Blocked, "I do not see %s at %v", state.Name, cell)
		}
		digWith(j, g.spares(state), cell, point, isGood)
		isNew = isNew || cell == step.to
		if soil.has(state, isWanted) {
			falls += g.atOnce
		}
		if why := shutsOutWhatFlows(j, cell); why != "" {
			routine.Fail(routine.Blocked, "%s", why)
		}
	}
	if soil.lacksFloor(step) {
		lay(j, func() *path.Hands {
			return &path.Hands{MayPut: func(*grid.View, geom.Cell) bool { _, no := soil.toDig(step); return no.isAllowed() }}
		}, step.from, step.to, step.to.Offset(0, -1, 0))
	}
	if _, no := soil.toDig(step); !no.isAllowed() { // what was hidden under it is no floor. A trip there would look for a way out
		routine.Fail(routine.Blocked, "I do not go on to %v, because of %s at %v: %v", step.to, soil.At(no.at).Name, no.at, no)
	}
	if isNew {
		if step.to.Y < step.from.Y && paysRoom(b, soil, step.to) {
			digRoomToRun(j, g.spares(b.Grid.At(step.to.Offset(0, roomToRun, 0))), step.to)
		}
	}
	(&Trip{Goals: []geom.Cell{step.to}}).Go(j)
	if isNew && step.to.Y < step.from.Y {
		laysStairBehind(j, step)
	}
	return falls
}

// goToMine: when the bot lives on its own it does not dig new stairs, but goes to the end of those that it has. Once in
// an order.
func (g *groundSource) goToMine(j *bot.Job, mine geom.Cell) {
	g.hasBeenIn = true
	if failed := routine.Try(func() { goFar(j, mine) }); failed != nil {
		miningLog.Msg("I do not get to my mine at %v: %s", mine, failed.Detail)
		if failed.Reason == routine.NoPath {
			placesOf(j.Bot).forgetMine(j.Bot, mine)
		}
	}
}
