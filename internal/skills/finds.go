package skills

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Finds are what the bot has seen and could use, whether or not a goal wants it now: ore, each vein with the way there and
// what it is worth. Only from its own view of the world, so nothing that only the server knows gets in here. It goes for one
// when that is quicker now than it usually is later: once it walked on to some logs with diamonds 3 blocks beside it. In the
// dark the danger counts as time, so a weak bot leaves what a strong one takes.

const (
	nextFinds     = 100 // ticks between two looks when nothing new has come into sight
	soonestFinds  = 10  // the same when something has: on the way past a cliff with coal that is in each look around
	farFind       = 48  // blocks; the look at the ways ends at about 35
	ticksToPickUp = 15  // what has fallen can be picked up so long after
	mostFindsSaid = 16
	ticksForEarth = 40 // one block, as in the plans
	muchMore      = 2  // times
)

// usual is what one of a kind costs at another time, in ticks, and about how many a day uses. Iron is measured, the others are
// guesses. A new kind is one line.
type usual struct {
	item  string
	names []string // that count together with it
	price float64
	aDay  float64
}

var usuals = []usual{{"diamond", []string{"diamond"}, 1500, 3}, {"raw_iron", []string{"raw_iron", "iron_ingot"}, 450, 8},
	{"coal", []string{"coal", "charcoal"}, 200, 8}}

// worth of so many more when it has some, in ticks. The more it has the later the next one is of use. That gets small, and
// never nothing.
func (u usual) worth(has, more int) float64 {
	return u.price * u.aDay * math.Log((u.aDay+float64(has+more))/(u.aDay+float64(has)))
}

// itemsOfOre are those of usuals, by the number of the block.
var itemsOfOre = sync.OnceValue(func() []string {
	out := make([]string, len(gamedata.Blocks))
	for number := range gamedata.Blocks {
		for _, u := range usuals {
			if slices.Contains(minedOf(u.item).from, gamedata.Blocks[number].Name) {
				out[number] = u.item
			}
		}
	}
	return out
})

// oreAt is the item that comes from the block there, empty when it is none of them.
func oreAt(view *grid.View, cell geom.Cell) string {
	if number := view.At(cell).BlockID; number >= 0 {
		return itemsOfOre()[number]
	}
	return ""
}

// find is a vein.
type find struct {
	item  string
	cells []geom.Cell // that it may dig; the first one is always the same as long as it is there
	count int         // of the item
	seen  int         // tick when the first of it came into sight
	worth float64     // ticks
	why   string      // it does not get it, empty when it does
	plan  *groundPlan // for the block with the shortest way, nil when it does not get there
	ticks int         // there, the digging, and back

	isInDark bool // where it stands for it, so the danger counts
	isOnWay  bool // the step that the bot did in the last look leads there too
	danger   int  // of the bot then, see condition
}

// gain is what it saves to get it now, in ticks.
func (f *find) gain() float64 { return f.gainWith(f.danger) }

func (f *find) gainWith(danger int) float64 { return f.worth - float64(f.ticks+f.priceOf(danger)) }

// priceOf the danger, in ticks: the same as for a step of a plan that leads there. When the bot is on such a way anyway, only
// the time that it stays longer counts.
func (f *find) priceOf(danger int) int {
	switch {
	case !f.isInDark:
		return 0
	case f.isOnWay:
		return danger * min(f.ticks, usualWay) / usualWay
	}
	return danger
}

func (f *find) isWorthIt() bool { return f.plan != nil && f.gain() > 0 }

func (f *find) key() string { return fmt.Sprintf("take %s at %v", f.item, f.cells[0]) }

func (f *find) String() string { return fmt.Sprintf("%d %s at %v", f.count, f.item, f.cells[0]) }

// finds are all that it knows of near it. The grid says in the tick what is new and what is gone, the ways are looked for on
// another thread.
type finds struct {
	grid     *grid.Grid
	ore      map[geom.Cell]int    // tick when it came into sight
	unread   map[grid.Column]bool // that came with something that it has seen before
	isNew    bool
	lookedAt int
	all      []find // the last look

	looks   *routine.Computation[foundOre] // that is under way, or nil
	by      *bot.Job                       // whose it is
	reading []grid.Column

	best     *find // that is worth it for the step that it does now, or nil
	chosen   *find // for which it has left its step
	chosenAt int
}

func (f *finds) BlockChanged(cell geom.Cell) {
	if oreAt(&f.grid.View, cell) == "" {
		delete(f.ore, cell)
	} else if _, ok := f.ore[cell]; !ok {
		f.ore[cell], f.isNew = -1, true
	}
}

func (f *finds) ColumnReplaced(column grid.Column) { f.unread[column] = true }

// watch the grid that the bot has now. It has another one in each dimension.
func (f *finds) watch(b *bot.Bot) {
	if f.grid == b.Grid {
		return
	}
	*f = finds{grid: b.Grid, ore: map[geom.Cell]int{}, unread: map[grid.Column]bool{}, lookedAt: -nextFinds}
	for _, column := range b.Grid.Columns() {
		f.unread[column] = true
	}
	b.Grid.Observe(f)
}

// look is called where the bot could do something else. It returns whether there is a new list, and does not wait for that.
func (f *finds) look(j *bot.Job) bool {
	f.watch(j.Bot)
	if f.looks != nil && f.by == j {
		if !f.looks.Ready() {
			return false
		}
		f.end(j)
		return true
	}
	if ago := j.Bot.Ticks - f.lookedAt; ago >= nextFinds || f.isNew && ago >= soonestFinds {
		f.begin(j)
	}
	return false
}

// begin is false when it does not stand anywhere.
func (f *finds) begin(j *bot.Job) bool {
	b, here := j.Bot, standsOn(j.Bot)
	if !here.found {
		return false
	}
	if f.looks != nil { // of a job that has ended
		for _, column := range f.reading {
			f.unread[column] = true
		}
	}
	view := b.Grid.Freeze()
	_, ground := newGround(b, usuals[0].item)
	l := lookForOre{soil: ground.(*groundSource).soilToDig(view), perils: perilsOf(b, view), danger: dangerFor(b), start: here.cell, unread: slices.Collect(maps.Keys(f.unread)),
		seen: map[geom.Cell]int{}, refused: map[geom.Cell]bool{}, ticks: map[int]float64{}}
	for cell, tick := range f.ore {
		if tick < 0 {
			tick = b.Ticks
			f.ore[cell] = tick
		}
		if f.unread[grid.ColumnOf(cell.X, cell.Z)] {
			delete(f.ore, cell)
		} else if cell.Distance(here.cell) <= farFind {
			l.seen[cell] = tick
		}
	}
	for number, item := range itemsOfOre() { // one soil for all of them
		if item != "" && l.soil.traits[number]&isDiggable != 0 {
			l.soil.traits[number] |= isWanted
			l.ticks[number] = ticksWithBest(b, firstState(gamedata.Blocks[number].Name))
		}
	}
	has, chest := b.Inventory.Counts(), inChests(b)
	for _, u := range usuals {
		_, from := newGround(b, u.item)
		k := kindNow{usual: u, hasRoom: from.(*groundSource).hasRoom(nil)}
		for _, name := range u.names {
			k.has += has[name] + chest[name]
		}
		l.kinds = append(l.kinds, k)
		maps.Copy(l.refused, from.(*groundSource).refused())
	}
	if step := livingOf(b).step; step != nil {
		l.isOnWay = step.leadsToDanger
	}
	l.price, l.forbids = priceOfDangers(b, l.soil.View)
	f.by, f.reading, f.isNew, f.lookedAt = j, l.unread, false, b.Ticks
	clear(f.unread)
	f.looks = routine.Compute(j.Routine, l.look)
	return true
}

func (f *finds) end(j *bot.Job) {
	found, b := f.looks.Result(), j.Bot
	f.looks, f.reading = nil, nil
	for _, cell := range found.read {
		if _, ok := f.ore[cell]; !ok && oreAt(&b.Grid.View, cell) != "" { // it can be gone meanwhile
			f.ore[cell] = b.Ticks
		}
	}
	if f.all = found.all; len(f.all) > 0 {
		describeFinds(f.all, standsOn(b).cell, found.took)
	}
}

// ---- going for one

// comes returns the one for which the bot should leave its step. What the step gets anyway is no reason, so it does not go to
// and fro between two veins. While it goes for a find, another kind has to be worth much more: it goes for coal and
// sees diamonds.
func (f *finds) comes(j *bot.Job, step *underway) *find {
	if f.look(j) {
		f.best = nil
		if best := f.bestFor(j.Bot, step.gives); best != nil && best.gain() > muchMore*step.gain && mayTake(j.Bot, factsOf(j.Bot), best) {
			f.best = best
		}
	}
	return f.best
}

// bestFor the bot, except for what it gets anyway. Nil when none is worth it.
func (f *finds) bestFor(b *bot.Bot, gives []plan.Amount) (best *find) {
	refused := livingOf(b).refusedNow(b)
	for i := range f.all {
		v := &f.all[i]
		if v.isWorthIt() && !refused[v.key()] && oreAt(&b.Grid.View, v.plan.block) == v.item &&
			!slices.ContainsFunc(gives, func(g plan.Amount) bool { return g.Item == v.item }) &&
			(best == nil || v.gain() > best.gain()) {
			best = v
		}
	}
	return best
}

// mayTake is false when something else goes first: hunger that is due, and the night with what the bot still has to get for it.
// It can be weaker than in the last look, too.
func mayTake(b *bot.Bot, now facts, v *find) bool {
	return v.gainWith(now.danger) > 0 && !now.isShortOfFood() && !now.isShutIn && !now.hasLid && (now.isInMine || v.ticks < ticksUntilNight(b)-ticksForHut(b, now))
}

// ticksForHut is the time for the blocks that are missing for a night without a home. Twice, as some are not right here.
func ticksForHut(b *bot.Bot, now facts) int {
	if now.hasHome {
		return 0
	}
	return 2 * ticksForEarth * max(0, blocksForRoom-amountOf(b, hutStuff))
}

// ticksUntilNight is the time that is left for work under the open sky.
func ticksUntilNight(b *bot.Bot) int {
	now, isKnown := timeOfDay(b)
	if b.Dimension.Name != overworld || !isKnown {
		return math.MaxInt
	}
	until := float64(duskTicks)
	if mine, ok := homeForNight(b); ok {
		until = comesHome - ticksTo(b, mine)
	}
	if now >= lightTicks { // the next one
		now -= dayTicks
	}
	return int(until) - now
}

// take the find that is worth it, as the next step: that for which the bot has left the last one, or the best of a new look.
// The gain is 0 when there is none.
func (f *finds) take(j *bot.Job) (step plan.Step, gain float64) {
	b, v := j.Bot, f.chosen
	f.best, f.chosen = nil, nil
	if v == nil || b.Ticks-f.chosenAt > nextFinds {
		if f.watch(b); f.looks == nil || f.by != j {
			if !f.begin(j) {
				return step, 0
			}
		}
		f.end(j)
		v = f.bestFor(b, nil)
	}
	if v == nil || !mayTake(b, factsOf(b), v) {
		return step, 0
	}
	return plan.Step{Key: v.key(), Count: v.count, Ticks: v.ticks, Inside: true, Gives: []plan.Amount{{Item: v.item, Count: v.count}},
		Do: func(int) bot.Order {
			return bot.Order{Skill: "take a find", Title: "take " + v.String(), Run: func(j *bot.Job) { takeFind(j, v) }}
		}}, v.gain()
}

// takeFind goes there and digs, with what it sees then right beside it. It is no failure when a part of it is gone.
func takeFind(j *bot.Job, v *find) {
	defer j.Doing("take %v", v)()
	b := j.Bot
	w, from := newGround(b, v.item)
	g := from.(*groundSource)
	askForContent(j)
	before, ends, why := w.held(b), b.Ticks+v.ticks+mostTicksAlong, "nothing is there any more"
	g.next = v.plan
	for failures := 0; failures < mostFailures && b.Ticks < ends; {
		failed := routine.Try(func() {
			if falls, _ := g.get(j); falls > 0 {
				j.Wait(ticksToPickUp)
			}
		})
		if failed != nil { // from another place it can work, and that is what it looks for then
			if failures++; failed.Reason == routine.Danger {
				panic(failed)
			}
			why = failed.Detail
			collectingLog.Msg("%s", why)
		}
		for drops, _, _ := w.drops(b); len(drops) > 0 && drops[0].Position().Distance(b.Body.Position) <= nearDrops; drops, _, _ = w.drops(b) {
			if failed := routine.Try(func() { g.pickUp(j, drops[0]) }); failed != nil {
				giveUpDrop(b, drops[0], failed)
			}
		}
		mayLeave(j) // with nothing lying there any more
		if !g.hasMoreHere(j) {
			break
		}
	}
	if askForContent(j); w.held(b) <= before {
		routine.Fail(routine.NotFound, "I have got nothing: %s", why)
	}
}

// ---- waiting

const usualWayToWork = 35 // blocks; 37 is the median of 37 times that the bot left its furnace for iron

// waitsInstead of going to work when something is ready so soon that to come back for it would take longer. What takes
// it nowhere it does first. It left for its mine with the iron for its shield ready in 11 s, and made that ten minutes later.
// Of a full furnace it waits only for the pieces that the plan needs.
func waitsInstead(b *bot.Bot, now facts, step plan.Step, planned []plan.Step) plan.Step {
	if step.Urgent || now.isShutIn {
		return step
	}
	back := ticksThereAndBack(livingOf(b).finds.wayToWork(now, step))
	for _, a := range now.underWay {
		fetch := a.step(now)
		if i := slices.IndexFunc(planned, func(s plan.Step) bool { return s.Key == a.key }); i >= 0 {
			fetch = planned[i]
		}
		if fetch.Wait > 0 && !a.grows && a.way+fetch.Wait <= back && (a.isIn || !now.isLate) && !now.refused[a.key] {
			return fetch
		}
	}
	return step
}

// wayToWork in blocks, 0 for what it does where it is.
func (f *finds) wayToWork(now facts, step plan.Step) float64 {
	what, isGetting := strings.CutPrefix(step.Key, "get more ")
	if !isGetting && !strings.HasPrefix(step.Key, lookBelowFor) || what == "cobblestone" && now.isInMine {
		return 0
	}
	way := float64(usualWayToWork)
	for _, v := range f.all {
		if v.item == what && v.plan != nil {
			way = min(way, v.plan.way)
		}
	}
	return way
}

// ---- looking

// lookForOre is what such a look needs, and what it does on another thread.
type lookForOre struct {
	soil    *soil
	start   geom.Cell
	unread  []grid.Column
	seen    map[geom.Cell]int
	refused map[geom.Cell]bool
	ticks   map[int]float64 // to dig it, by the number of the block
	kinds   []kindNow
	price   func(from, to *path.Place) float64
	forbids func(from, to *path.Place) string
	perils  perils
	danger  int
	isOnWay bool
	near    *path.Reach // nil until it needs to know the ways
	reached stands
}

// kindNow is a kind with what the bot has of it.
type kindNow struct {
	usual
	has     int
	hasRoom bool
}

type foundOre struct {
	read []geom.Cell // in the columns that were not read
	all  []find
	took time.Duration
}

func (l *lookForOre) look(ctx context.Context) (out foundOre) {
	begin := time.Now()
	defer func() { out.took = time.Since(begin) }()
	states := map[int]bool{}
	if len(l.unread) > 0 {
		for id := range gamedata.StateCount {
			if itemsOfOre()[blocks.Of(id).BlockID] != "" {
				states[id] = true
			}
		}
	}
	for _, column := range l.unread {
		chunk := l.soil.Chunk(column)
		if chunk == nil || ctx.Err() != nil {
			continue
		}
		for _, cell := range chunk.Find(states) {
			out.read = append(out.read, cell)
			if cell.Distance(l.start) <= farFind {
				l.seen[cell] = math.MaxInt
			}
		}
	}
	for _, vein := range l.veins() {
		if ctx.Err() == nil {
			out.all = append(out.all, l.judge(ctx, vein))
		}
	}
	slices.SortStableFunc(out.all, func(a, b find) int { return cmp.Compare(b.gain(), a.gain()) })
	return out
}

// veins are cells with the same ore that touch each other, also at an edge or a corner.
func (l *lookForOre) veins() (out [][]geom.Cell) {
	byPlace := func(a, b geom.Cell) int {
		return cmp.Or(cmp.Compare(a.X, b.X), cmp.Compare(a.Y, b.Y), cmp.Compare(a.Z, b.Z))
	}
	done := map[geom.Cell]bool{}
	for _, first := range slices.SortedFunc(maps.Keys(l.seen), byPlace) {
		if done[first] {
			continue
		}
		done[first] = true
		vein, item := []geom.Cell{first}, oreAt(l.soil.View, first)
		for i := 0; i < len(vein); i++ {
			for n := range 27 {
				next := vein[i].Offset(n%3-1, n/3%3-1, n/9-1)
				if _, ok := l.seen[next]; ok && !done[next] && oreAt(l.soil.View, next) == item {
					done[next] = true
					vein = append(vein, next)
				}
			}
		}
		slices.SortFunc(vein, byPlace)
		out = append(out, vein)
	}
	return out
}

func (l *lookForOre) judge(ctx context.Context, vein []geom.Cell) find {
	f := find{item: oreAt(l.soil.View, vein[0]), cells: vein, seen: math.MaxInt, danger: l.danger, isOnWay: l.isOnWay}
	kind := l.kinds[slices.IndexFunc(l.kinds, func(k kindNow) bool { return k.item == f.item })]
	good, open := []geom.Cell(nil), []geom.Cell(nil)
	digging, nearest := 0.0, math.Inf(1)
	for _, cell := range vein {
		f.seen = min(f.seen, l.seen[cell])
		if no := l.soil.whyNotMine(cell); !no.isAllowed() {
			f.why = no.String()
		} else if l.perils.leavesOut(l.start, cell) {
			f.why = "it has died around there"
		} else if l.refused[cell] {
			f.why = "it has not got it before"
		} else {
			good = append(good, cell)
			digging += l.ticks[l.soil.At(cell).BlockID] + ticksToPickUp
			nearest = min(nearest, cell.Distance(l.start))
			if l.soil.isOpen(cell) {
				open = append(open, cell)
			}
		}
	}
	if len(good) == 0 {
		return f
	}
	f.cells, f.count = good, len(good)*minedOf(f.item).atOnce
	f.worth, f.ticks = kind.worth(kind.has, f.count), ticksThereAndBack(max(0, nearest-reachDistance))+int(digging)
	switch {
	case !kind.hasRoom:
		f.why = "no room for it"
		return f
	case f.worth <= float64(f.ticks): // also by the straight way
		f.why = "it is too far for so few"
		return f
	}
	if l.near == nil {
		l.near = path.Flood(ctx, l.soil.View, path.Query{Start: l.start, Return: path.ByEachStep, MaxCells: cellsNear,
			Price: l.price, Forbids: l.forbids, For: "to what it has seen"})
		l.reached = standsIn(l.near)
	}
	here := look{soil: l.soil, mined: minedOf(f.item), start: l.start, notes: &groundNotes{}, worth: f.worth / float64(f.count)}
	if f.plan = here.block(ctx, open, l.reached); f.plan == nil {
		f.why = "no way to it is known"
		if left := here.notes.left; len(left) > 0 {
			f.why = left[0].no.String()
		}
		return f
	}
	f.why = ""
	f.ticks = ticksThereAndBack(f.plan.way) + int(digging+f.plan.inHole*ticksForBlock)
	f.isInDark = isUnderGround(l.soil.View, f.plan.stands[0])
	if f.gain() <= 0 && f.worth > float64(f.ticks) {
		f.why = "it is too dangerous now for so few"
	}
	if l.soil.isNight && slices.ContainsFunc(l.near.WayTo(f.plan.stands[0]), func(c geom.Cell) bool { return !isUnderGround(l.soil.View, c) }) {
		f.plan, f.why = nil, "it is night, and the way leads over the open ground"
	}
	return f
}

func ticksThereAndBack(blocks float64) int { return int(2 * blocks * ticksForBlock) }
