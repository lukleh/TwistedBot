package skills

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// A field near the home. The bot makes it once, goes on with its other work, and takes what is ripe when it is around. It
// never stays for it nor comes back for it: what is far from the bot does not grow, and goes on when it is near again.
//
// It knows each of its plants, and takes only those: what somebody else has planted is left alone, also in its own field.
//
// The numbers were measured on the official server. Water wets four blocks to each side. Every second row stays empty, which
// halves the time to ripen. A plant takes about 37,000 ticks, but they ripen one by one over a long time.

var growingLog = logbook.Log("GROWING")

// crop is something to plant.
type crop struct {
	seed  string // the item, which is also what the field is planted again with
	block string // that comes of it
	on    string // the block that it needs
	ripe  string // age
	gives string
	from  []string // plants that drop the first seed, by luck
	makes string   // what the bot eats in the end
	of    int      // so many that it is made of
}

// crops, the best one first. Another one needs only its line here.
var crops = []crop{
	{"wheat_seeds", "wheat", "farmland", "7", "wheat", []string{"short_grass", "tall_grass", "fern", "large_fern"}, "bread", 3},
	{"carrot", "carrots", "farmland", "7", "carrot", nil, "carrot", 1},
	{"potato", "potatoes", "farmland", "7", "potato", nil, "potato", 1},
	{"beetroot_seeds", "beetroots", "farmland", "3", "beetroot", nil, "beetroot", 1},
}

const (
	wetted      = 4  // blocks to each side of the water, also to the corners
	fieldWay    = 20 // blocks from the home to the water of the field
	upOrDown    = 5  // blocks from the home
	besideField = 2  // blocks around it where nobody else may have built
	leastField  = 12 // places for plants, or it is not worth it
	firstSeeds  = 10 // from grass at most. The rest comes with the harvest
	fewSeeds    = 4  // that are worth going to the field for

	siteTicks      = 1200 // until it looks again for a place
	nearField      = 24   // blocks; the bot is around. From farther away it goes there only when it is hungry
	ticksToMake    = 200  // the first time
	ticksToPlant   = 12
	ticksForSeed   = 200 // 150 to 450 in grass as it grows in most lands
	ticksForPlant  = 10  // to take it, and plant again
	worthOfPlant   = 50  // ticks; to get as much food from animals takes longer
	worthOfSeed    = 200 // ticks; it is more plants with each harvest until the field is full
	ticksToHarvest = 200
	seedsOfTen     = 17 // that ten ripe plants give besides those to plant them again
	ticksToGrow    = 37000
	soonRipe       = 12000 // ticks; the bot counts on it
	grassAround    = 32    // blocks of the way
	cellsToGrass   = 6000
	plantsForSeed  = 8  // of grass
	besideGrass    = 3  // blocks, where the bot takes the next plants almost without a way
	leavesOnField  = 12 // blocks from the water, where the bot picks up what has fallen
	sparesTorches  = 6
	muchFood       = 8 // pieces that the bot does not need to carry, worth the way to the chest
)

// ownField is where the bot grows something.
type ownField struct {
	dimension string
	water     geom.Cell          // in its middle
	places    []geom.Cell        // the earth for the plants, row by row
	between   []geom.Cell        // the earth of the rows that stay empty
	planted   map[geom.Cell]bool // those with a plant of the bot
}

// growing is what the planner knows about it.
type growing struct {
	free      int  // places for a plant, also in the field that the bot would make
	plants    int  // that stand there
	needsHoe  bool // for the next ones
	needsPour bool // there is no water yet
	// needsBucket is whether there could be a field, or there is one, with water that the bot brings, and it has nothing for that.
	needsBucket bool
	way         int // ticks, over the water when it fetches that
	spareFood   int // that the bot does not need to carry
}

func isSeed(item string) bool { return strings.HasSuffix(item, "_seeds") && cropOf(item) != nil }

// cropOf a seed, nil when it is none.
func cropOf(item string) *crop {
	if i := slices.IndexFunc(crops, func(c crop) bool { return c.seed == item }); i >= 0 {
		return &crops[i]
	}
	return nil
}

// cropAt is what grows there, nil when it is none of them.
func cropAt(state *blocks.State) *crop {
	if i := slices.IndexFunc(crops, func(c crop) bool { return c.block == state.Name }); i >= 0 {
		return &crops[i]
	}
	return nil
}

func (c *crop) isRipe(state *blocks.State) bool {
	return state.Name == c.block && state.Property("age") == c.ripe
}

// isGrownFood is whether the field gives it. The bot has more of that than it needs to carry.
func isGrownFood(item string) bool {
	return slices.ContainsFunc(crops, func(c crop) bool { return c.makes == item })
}

// isRawCrop is what the bot makes its food of.
func isRawCrop(item string) bool {
	return slices.ContainsFunc(crops, func(c crop) bool { return c.gives == item && c.makes != item })
}

// seedOf what the bot has is the first one of which it has any.
func seedOf(has map[string]int) *crop {
	for i := range crops {
		if has[crops[i].seed] > 0 {
			return &crops[i]
		}
	}
	return nil
}

// ---- what is there

// isTillable is whether it can become farmland, or is that already.
func isTillable(state *blocks.State) bool {
	return slices.Contains([]string{"farmland", "dirt", "grass_block", "dirt_path"}, state.Name)
}

// isOpenAbove the earth: nothing is there but what the bot may cut.
func isOpenAbove(view *grid.View, earth geom.Cell, replaces replaceable) bool {
	above := view.At(earth.Offset(0, 1, 0))
	return replaces.isFor(above, "") && above.FluidAmount == 0 && !above.IsHarmful
}

// look at the plants: one that is gone is not its own any more, whatever comes there.
func (f *ownField) look(view *grid.View) {
	for earth := range f.planted {
		if above := view.At(earth.Offset(0, 1, 0)); above.IsKnown() && cropAt(above) == nil {
			delete(f.planted, earth)
		}
	}
}

// free places for another plant.
func (f *ownField) free(view *grid.View, replaces replaceable) (free []geom.Cell) {
	for _, earth := range f.places {
		if !f.planted[earth] && isTillable(view.At(earth)) && isOpenAbove(view, earth, replaces) {
			free = append(free, earth)
		}
	}
	return free
}

// toTill before something is planted at these places: they, and the earth beside them, which makes the plants grow faster.
func (f *ownField) toTill(view *grid.View, replaces replaceable, places []geom.Cell) (out []geom.Cell) {
	for _, earth := range append(slices.Clone(places), f.between...) {
		isNear := slices.ContainsFunc(places, func(c geom.Cell) bool { return max(abs(c.X-earth.X), abs(c.Z-earth.Z)) <= 1 })
		if state := view.At(earth); isNear && isTillable(state) && state.Name != "farmland" && isOpenAbove(view, earth, replaces) {
			out = append(out, earth)
		}
	}
	return out
}

func isWaterSource(state *blocks.State) bool { return state.IsSource() && state.IsWater }

// ripe plants of the bot, and how many of each item they give at least.
func (f *ownField) ripe(view *grid.View) (ripe []geom.Cell, gives []plan.Amount) {
	counts := map[string]int{}
	for _, earth := range f.places { // always in the same order
		if state := view.At(earth.Offset(0, 1, 0)); f.planted[earth] {
			if c := cropAt(state); c != nil && c.isRipe(state) {
				ripe = append(ripe, earth)
				counts[c.gives]++
			}
		}
	}
	return ripe, amountsOf(counts)
}

func amountsOf(counts map[string]int) (out []plan.Amount) {
	for _, c := range crops {
		if n := counts[c.gives]; n > 0 {
			out = append(out, plan.Amount{Item: c.gives, Count: n})
		}
	}
	return out
}

// whenRipe is what will be ripe soon, and how long the first of it still takes, as far as the bot has seen it.
func (f *ownField) whenRipe(view *grid.View) (ticks int, gives []plan.Amount) {
	counts, ticks := map[string]int{}, ticksToGrow
	for earth := range f.planted {
		state := view.At(earth.Offset(0, 1, 0))
		if c := cropAt(state); c != nil && !c.isRipe(state) {
			if left := ticksToGrow * (numberIn(c.ripe) - numberIn(state.Property("age"))) / numberIn(c.ripe); left <= soonRipe {
				counts[c.gives]++
				ticks = min(ticks, left)
			}
		}
	}
	return ticks, amountsOf(counts)
}

func numberIn(digit string) int { return int(digit[0] - '0') }

// fieldOf the bot when it is near enough, and nil otherwise.
func fieldOf(b *bot.Bot) *ownField {
	f := placesOf(b).field
	if f == nil || f.dimension != b.Dimension.Name || f.water.Vec().Distance(b.Body.Position) > nearHome {
		return nil
	}
	f.look(&b.Grid.View)
	return f
}

// grownAt is the field for the planner, as what is under way. What is ripe can be fetched now, and the rest later.
func grownAt(b *bot.Bot) (out []arriving) {
	f := fieldOf(b)
	if f == nil {
		return nil
	}
	way := ticksToWalk(b, f.water)
	if ripe, gives := f.ripe(&b.Grid.View); len(ripe) > 0 {
		more := min(len(f.free(&b.Grid.View, replaceableBlocks(b))), len(ripe)*seedsOfTen/10) // that it plants with their seeds
		out = append(out, arriving{key: "harvest my field", gives: gives, way: way, work: ticksForPlant * len(ripe), grows: true,
			isLittle: !isWorthTheWay(way, len(ripe)+more),
			fetch: func(int) bot.Order {
				return bot.Order{Skill: "harvest my field", Title: "harvest my field", Run: harvest}
			}})
	}
	if ticks, gives := f.whenRipe(&b.Grid.View); len(gives) > 0 {
		out = append(out, arriving{key: "wait for my field", gives: gives, way: way, wait: ticks, grows: true,
			fetch: func(int) bot.Order {
				return bot.Order{Skill: "harvest my field", Title: "harvest my field", Run: harvest}
			}})
	}
	return out
}

// isWorthTheWay is whether the bot goes there for so many plants when it needs none of them now: only when it is around.
func isWorthTheWay(way, plants int) bool {
	return way <= nearField*ticksForBlock && plants*worthOfPlant >= ticksToHarvest+2*way
}

// growingNear the home, or where it could. Nothing when the bot is somewhere else.
func growingNear(b *bot.Bot, h home) (g growing) {
	for name, count := range notNeeded(b) {
		if isGrownFood(name) {
			g.spareFood += count
		}
	}
	replaces := replaceableBlocks(b)
	f := fieldOf(b)
	if f == nil {
		f = siteNear(b, h)
	}
	if f == nil {
		g.needsBucket = bot.State[sites](b).lacksBucket
		return g
	}
	free := f.free(&b.Grid.View, replaces)
	next := free[:min(len(free), firstSeeds)]
	g.free, g.plants, g.way = len(free), len(f.planted), ticksToWalk(b, f.water)
	g.needsHoe = len(f.toTill(&b.Grid.View, replaces, next)) > 0
	if g.needsPour = !isWaterSource(b.Grid.At(f.water)); g.needsPour && !itemNamed("water_bucket").has(b.Inventory) {
		g.needsBucket = !itemNamed("bucket").has(b.Inventory)
		if s := bot.State[sites](b); s.hasWater {
			g.way = ticksToWalk(b, s.water) + int(s.water.Distance(f.water)*ticksForBlock)
		}
	}
	return g
}

// ---- where it could be

// sites is what the bot has found out about places for a field.
type sites struct {
	best   *ownField
	later  *ownField // with a bucket
	looked int       // tick
	from   geom.Cell
	isDone bool
	bad    map[geom.Cell]bool // by the water

	hadBucket   bool      // when it looked
	lacksBucket bool      // with one there would be a place
	water       geom.Cell // where it can fill it
	hasWater    bool
	said        string // why there is no place
}

// siteNear the home for a field, nil when there is none. It looks only now and then.
func siteNear(b *bot.Bot, h home) *ownField {
	if old := placesOf(b).field; old != nil && old.dimension == h.Dimension && old.water.Distance(h.Entrance) <= 2*fieldWay {
		return nil // one is enough
	}
	s, hasFull := bot.State[sites](b), itemNamed("water_bucket").has(b.Inventory)
	hasBucket := hasFull || itemNamed("bucket").has(b.Inventory)
	if !s.isDone || s.from != h.Entrance || s.hadBucket != hasBucket || b.Ticks-s.looked >= siteTicks {
		s.isDone, s.looked, s.from, s.hadBucket = true, b.Ticks, h.Entrance, hasBucket
		s.look(b, h, hasFull, hasBucket)
	}
	return s.best
}

// look for a place, and say why there is none, once for each reason.
func (s *sites) look(b *bot.Bot, h home, hasFull, hasBucket bool) {
	l, view := layerOf(b, tradeOf(b)), &b.Grid.View
	s.water, s.hasWater = sourceNear(b, h)
	brings := hasFull || hasBucket && s.hasWater
	s.best, s.later, s.lacksBucket = bestSite(l, view, h, brings, s.bad), nil, false
	if s.best == nil && !brings {
		s.later = bestSite(l, view, h, true, s.bad)
	}
	why := ""
	switch {
	case s.best != nil:
	case s.later == nil:
		why = fmt.Sprintf("there is no level earth for %d plants near my home", leastField)
	case !s.hasWater:
		why = "I have seen no water near my home"
	default:
		s.lacksBucket = true
		why = "there is no water beside level earth near my home, and I have no bucket to bring some"
	}
	if why != "" && why != s.said {
		growingLog.Msg("I make no field: %s", why)
	}
	s.said = why
}

// sourceNear the home is the nearest source under the open sky where the bot can fill a bucket. It may be in a field or beside
// a house only when that is its own.
func sourceNear(b *bot.Bot, h home) (nearest geom.Cell, ok bool) {
	wanted, spares, view := map[int]bool{}, sparingOf(b), &b.Grid.View
	for id := range gamedata.StateCount {
		if isWaterSource(blocks.Of(id)) {
			wanted[id] = true
		}
	}
	var found []geom.Cell
	for _, column := range b.Grid.Columns() {
		if max(abs(column.X*16+8-h.Entrance.X), abs(column.Z*16+8-h.Entrance.Z)) > farthestTarget+8 {
			continue
		}
		for _, cell := range b.Grid.Chunk(column).Find(wanted) {
			if cell.Distance(h.Entrance) <= farthestTarget && isOpen(view, cell) {
				found = append(found, cell)
			}
		}
	}
	slices.SortFunc(found, func(a, b geom.Cell) int {
		return cmp.Or(cmp.Compare(a.Distance(h.Entrance), b.Distance(h.Entrance)), compareCells(a, b))
	})
	i := slices.IndexFunc(found, func(c geom.Cell) bool { return !isUnderGround(view, c) && !spares.spares(view, c) })
	if i < 0 {
		return nearest, false
	}
	return found[i], true
}

const (
	siteReach = fieldWay + wetted + besideField
	siteSize  = 2*siteReach + 1
)

// siteMap has the ground around the home, by the columns.
type siteMap struct {
	earth   [siteSize][siteSize]int // height of the earth that is good for it, or noEarth
	water   [siteSize][siteSize]int // height of a source with air above
	isTaken [siteSize][siteSize]bool
}

const noEarth = math.MinInt

func mapAround(l *layer, view *grid.View, h home) *siteMap {
	m := &siteMap{}
	for x := range siteSize {
		for z := range siteSize {
			m.earth[x][z], m.water[x][z] = noEarth, noEarth
			for y := upOrDown; y >= -upOrDown; y-- {
				cell := h.Entrance.Offset(x-siteReach, y, z-siteReach)
				if h.isPartOf(cell) {
					continue
				}
				state := view.At(cell)
				if l.isBuilt(view, cell) && !isLight(state) {
					m.isTaken[x][z] = true
				}
				if m.earth[x][z] != noEarth || m.water[x][z] != noEarth {
					continue
				}
				switch {
				case isWaterSource(state) && view.At(cell.Offset(0, 1, 0)).IsAir:
					m.water[x][z] = cell.Y
				case isTillable(state) && state.Name != "farmland" && isOpenAbove(view, cell, l.replaces):
					m.earth[x][z] = cell.Y
				}
			}
		}
	}
	return m
}

// bestSite is the one with the most places, where nobody else has built anything. With a bucket the water can be anywhere.
func bestSite(l *layer, view *grid.View, h home, hasBucket bool, bad map[geom.Cell]bool) (best *ownField) {
	m, most := mapAround(l, view, h), 0.0
	for x := wetted + besideField; x < siteSize-wetted-besideField; x++ {
		for z := wetted + besideField; z < siteSize-wetted-besideField; z++ {
			y := m.water[x][z]
			needsPour := y == noEarth
			if needsPour {
				y = m.earth[x][z]
			}
			middle := geom.Cell{X: h.Entrance.X + x - siteReach, Y: y, Z: h.Entrance.Z + z - siteReach}
			if y == noEarth || needsPour && !(hasBucket && holdsIt(view, middle)) || bad[middle] || m.isTakenAround(x, z) {
				continue
			}
			for _, alongX := range []bool{true, false} {
				for odd := range 2 {
					f := m.fieldAt(middle, x, z, alongX, odd)
					worth := float64(len(f.places)) - middle.Distance(h.Entrance)/4
					if needsPour {
						worth -= leastField
					}
					if len(f.places) >= leastField && worth > most && !isUnderGround(view, middle.Offset(0, 1, 0)) {
						best, most = f, worth
						f.dimension = h.Dimension
					}
				}
			}
		}
	}
	return best
}

// holdsIt is whether water would stay in the cell when the block there is gone. What the bot has not seen is most likely
// earth: it sees that when it has dug there.
func holdsIt(view *grid.View, cell geom.Cell) bool {
	return !slices.ContainsFunc(touching[:], func(side geom.Cell) bool {
		state := view.At(cell.Add(side))
		return side.Y <= 0 && state != blocks.Unseen && !state.IsFull
	})
}

func (m *siteMap) isTakenAround(x, z int) bool {
	const far = wetted + besideField
	for dx := -far; dx <= far; dx++ {
		for dz := -far; dz <= far; dz++ {
			if m.isTaken[x+dx][z+dz] {
				return true
			}
		}
	}
	return false
}

func (m *siteMap) fieldAt(water geom.Cell, x, z int, alongX bool, odd int) *ownField {
	f := &ownField{water: water, planted: map[geom.Cell]bool{}}
	for row := -wetted; row <= wetted; row++ {
		for along := -wetted; along <= wetted; along++ {
			dx, dz := row, along
			if alongX {
				dx, dz = along, row
			}
			if dx == 0 && dz == 0 || m.earth[x+dx][z+dz] != water.Y {
				continue
			}
			if earth := water.Offset(dx, 0, dz); abs(row)%2 == odd {
				f.places = append(f.places, earth)
			} else {
				f.between = append(f.between, earth)
			}
		}
	}
	return f
}

// ---- for the planner

// addGrowing are the goals of the field. They come after all that the bot needs to live, and only while it is around: it does not
// turn back for them, neither to make the field nor to plant more.
func addGrowing(p *plan.Planner[facts]) {
	p.Goal("bread", func(f facts) []plan.Way { // also in the night, when it is in its house
		way := plan.Way{}
		for _, c := range crops {
			if count := f.has[c.gives] / c.of; c.makes != c.gives && count > 0 && f.isAroundHome() {
				way = append(way, plan.Have{Items: []string{c.makes}, Count: f.has[c.makes] + count, Stays: true})
			}
		}
		return []plan.Way{way}
	})
	p.Goal("put away food", func(f facts) []plan.Way {
		if f.field.spareFood < muchFood || !f.isAroundHome() || !f.hasChest || !f.chests.hasRoom {
			return isReached
		}
		return []plan.Way{{f.atChest(simpleStep("put away", 0, putAway))}}
	})
	p.Goal("field", func(f facts) []plan.Way {
		if !f.isAroundHome() || f.isShortOfFood() || f.field.free == 0 {
			return isReached
		}
		has, wants := 0, max(0, firstSeeds-f.field.plants)
		if f.field.plants >= fewSeeds {
			wants = 0 // the harvest gives more
		}
		if seed := seedOf(f.has); seed != nil {
			has = f.has[seed.seed]
		}
		way := plan.Way{}
		switch wants = min(wants, f.field.free); {
		case has < min(fewSeeds, wants): // with those it begins, as it has got from the grass what is worth the time
			way = append(way, plan.Have{Items: []string{crops[0].seed}, Count: wants, Stays: true})
		case has < min(fewSeeds, f.field.free):
			return isReached
		}
		if f.field.needsPour && f.carries([]string{"water_bucket", "bucket"}) == 0 {
			return isReached // it gets one later, see the goal "bucket"
		}
		if f.field.needsHoe {
			way = append(way, hoeFor(f))
		}
		count := min(f.field.free, max(has, wants))
		if f.field.plants > 0 && !isWorthTheWay(f.field.way, count) {
			return isReached // the next harvest fills the free places too
		}
		ticks := f.field.way + count*ticksToPlant
		if f.field.plants == 0 {
			ticks += ticksToMake
		}
		return []plan.Way{append(way, simpleStep("plant my field", ticks, plantField))}
	})
	p.Source([]string{crops[0].seed}, func(_ facts, _ *plan.Draft, item string, count int) []plan.Way {
		if item != crops[0].seed {
			return nil
		}
		// It does not go to look for grass elsewhere: that would be a way for the field.
		step := gettingStep(item, item, count, ticksForSeed)
		step.Elsewhere, step.Do = 0, func(count int) bot.Order {
			return bot.Order{Skill: "get seeds", Title: "get seeds", Run: func(j *bot.Job) { getSeeds(j, &crops[0], count) }}
		}
		return []plan.Way{{step}}
	})
}

// bucketGoal comes after the armor and the tools, which need the same iron.
func bucketGoal(f facts) []plan.Way {
	if !f.field.needsBucket {
		return isReached
	}
	return []plan.Way{{plan.Tool("water_bucket", "bucket")}}
}

// hoeFor the field: one that it has, or one of stone. Iron is too good for it.
func hoeFor(f facts) plan.Have {
	if hoes := itemsEnding("_hoe"); f.carries(hoes) > 0 {
		return plan.Tool(hoes...)
	}
	return plan.Tool("stone_hoe")
}

func (f facts) isAroundHome() bool { return f.hasHome && f.toHome <= nearField*ticksWayHome }

// grownWays are to eat what the field has given: it is in a chest, or ripe, or not made into bread yet. As much as there
// is, up to what is missing.
func grownWays(f facts, missing int) (ways []plan.Way) {
	for _, c := range crops {
		raw := f.has[c.gives] + f.chest[c.gives]
		if c.makes == c.gives {
			raw = 0
		}
		for _, a := range f.underWay {
			for _, g := range a.gives {
				if g.Item == c.gives && a.grows && a.wait <= 0 {
					raw += g.Count
				}
			}
		}
		if count := min(f.chest[c.makes]+raw/c.of, (missing+fillsOf(c.makes)-1)/fillsOf(c.makes)); count > 0 {
			ways = append(ways, plan.Way{plan.Have{Items: []string{c.makes}, Count: f.has[c.makes] + count, Stays: true}})
		}
	}
	return ways
}

func fillsOf(item string) int {
	food, _ := protocol.Stack{Item: protocol.ItemNamed(item), Count: 1}.Food()
	return max(1, food.Nutrition)
}

// around has only the food that the bot can get on its way, for a reserve. For that it does not turn back.
func (f facts) around() facts {
	near := map[string]int{}
	for item, count := range f.chest {
		way, ok := f.chests.toItem[item]
		if !ok {
			way = f.toHome
		}
		if way <= nearField*ticksWayHome {
			near[item] = count
		}
	}
	f.chest = near
	f.underWay = slices.DeleteFunc(slices.Clone(f.underWay), func(a arriving) bool { return a.isLittle })
	return f
}

// growsSoon is what the field will fill of the bot when that is around, so it does not hunt for that much of its stock.
func (f facts) growsSoon() (fills int) {
	for _, c := range crops {
		raw := 0
		for _, a := range f.underWay {
			for _, g := range a.gives {
				if a.grows && a.way <= nearField*ticksForBlock && g.Item == c.gives {
					raw += g.Count
				}
			}
		}
		fills += raw / c.of * fillsOf(c.makes)
	}
	return fills
}

// ---- the work

// eachNear does it with one after the other, the nearest to the bot first. What does not work is left out. It returns those.
func eachNear(j *bot.Job, cells []geom.Cell, do func(geom.Cell)) (failed map[geom.Cell]*routine.Failed) {
	failed = map[geom.Cell]*routine.Failed{}
	for left := slices.Clone(cells); len(left) > 0; {
		at := 0
		for i, cell := range left {
			if grid.Distance(j.Bot.Body.Eyes(), cell) < grid.Distance(j.Bot.Body.Eyes(), left[at]) {
				at = i
			}
		}
		cell := left[at]
		left = slices.Delete(left, at, at+1)
		if why := routine.Try(func() { do(cell) }); why != nil {
			if why.Reason == routine.Danger {
				panic(why)
			}
			growingLog.Msg("%s", why.Detail)
			failed[cell] = why
		}
	}
	return failed
}

// snap off a plant that breaks at the first click. What is in its place then is for the next one.
func snap(j *bot.Job, cell geom.Cell) {
	b := j.Bot
	if state := b.Grid.At(cell); !state.IsAir && digProgress(b, state, b.Inventory.Held()) < 1 { // such as a layer of snow
		breakBlock(j, cell, false)
		return
	}
	again(j, func() {
		reach(j, cell, onBlock(cell))
		lookThen(j, onBlock(cell), false, func(now touch, number int) {
			b.Game.Dig(protocol.DigStart, cell, now.face, number)
			b.Game.Punch()
		})
	})
}

// getSeeds from the grass around, as long as they are worth their time. The first few are worth more, because without them
// there is no field. For those counts what a plant has cost so far too: luck has no memory, but how far apart they stand has.
func getSeeds(j *bot.Job, c *crop, count int) {
	defer j.Doing("get %d %s", count, c.seed)()
	b, tried, began := j.Bot, map[geom.Cell]bool{}, j.Ticks
	held := func() int { return b.Inventory.Counts()[c.seed] }
	wanted, before := held()+count, held()
	for held() < wanted {
		cell, ticks, ok := nextGrass(j, c, tried)
		worth := worthOfSeed
		if held() < fewSeeds {
			worth, ticks = 2*worthOfSeed, (j.Ticks-began+ticks)/max(plantsForSeed, len(tried)+1)
		}
		if !ok || ticks*plantsForSeed > worth {
			had := held()
			j.Wait(pauseTicks) // the last one can still fall
			if pickUpAround(j, b.Body.Position, grassAround, c.seed); held() > had {
				continue
			}
			routine.Fail(routine.NotFound, "I have got %d of %d %s, and there is no more grass that is worth the way", held()-before, count, c.seed)
		}
		tried[cell] = true
		if failed := routine.Try(func() { snap(j, cell) }); failed != nil {
			if failed.Reason == routine.Danger {
				panic(failed)
			}
			growingLog.Msg("%s", failed.Detail)
		}
		pickUpAround(j, b.Body.Position, grassAround, c.seed) // now, while it is near
	}
}

// nextGrass is the plant that takes the fewest ticks, by the way to it as the bot walks: one behind a mountain once took 1481.
// Others right beside it share that way. Not where somebody has built beside.
func nextGrass(j *bot.Job, c *crop, tried map[geom.Cell]bool) (best geom.Cell, ticks int, ok bool) {
	b := j.Bot
	view := b.Grid.Freeze()
	s := soilOf(b, view, "")
	query := path.Query{Start: lands(j), MaxCells: cellsToGrass}
	query.Price, query.Forbids = priceOfDangers(b, view)
	isGrass := func(cell geom.Cell) bool { return !tried[cell] && slices.Contains(c.from, view.At(cell).Name) }
	least := routine.Compute(j.Routine, func(ctx context.Context) float64 {
		least := math.Inf(1)
		for place, cost := range path.Flood(ctx, view, query).All() {
			way := max(0, cost-besideGrass) * ticksForBlock
			if cost > grassAround || way/plantsForSeed+ticksForPlant >= least {
				break // those that come now are farther away
			}
			if !isGrass(place.Cell) || !s.mayCutThrough(place.Cell) {
				continue
			}
			together := 0
			for x := -besideGrass; x <= besideGrass; x++ {
				for z := -besideGrass; z <= besideGrass; z++ {
					if isGrass(place.Cell.Offset(x, 0, z)) {
						together++
					}
				}
			}
			if len(tried) == 0 { // the way to where the grass is, is for all that it gets there
				together = plantsForSeed
			}
			if each := way/float64(min(together, plantsForSeed)) + ticksForPlant; each < least {
				best, least = place.Cell, each
			}
		}
		return least
	}).Result()
	if math.IsInf(least, 1) {
		return best, 0, false
	}
	return best, int(least), true
}

// pickUpAround all of these items that lie near the place.
func pickUpAround(j *bot.Job, at geom.Vec, most float64, items ...string) {
	b := j.Bot
	w := wanted{name: items[0], where: "fields", isItem: func(s protocol.Stack) bool { return !s.IsEmpty() && slices.Contains(items, s.Name()) }}
	for {
		drops, _, _ := w.drops(b)
		drops = slices.DeleteFunc(drops, func(e *bot.Entity) bool { return e.Position().Distance(at) > most })
		if len(drops) == 0 {
			return
		}
		if failed := routine.Try(func() { pickUp(j, drops[0], nil) }); failed != nil {
			giveUpDrop(b, drops[0], failed)
			if failed.Reason == routine.Danger {
				panic(failed)
			}
			growingLog.Msg("%s", failed.Detail)
		}
	}
}

// goToField, when it is so far away that one search may not find the way.
func goToField(j *bot.Job, f *ownField) {
	if f.water.Vec().Distance(j.Bot.Body.Position) > nearWay {
		goFar(j, f.water)
	}
}

// plantField with the seeds that the bot has. The first time it makes the field.
func plantField(j *bot.Job) {
	defer j.Doing("plant my field")()
	b := j.Bot
	f := fieldOf(b)
	if f == nil {
		mine, ok := homeOf(b)
		if ok {
			f = siteNear(b, mine)
		}
		if f == nil {
			routine.Fail(routine.NotFound, "there is no place for a field")
		}
		growingLog.Msg("my field is at %v, with %d places", f.water, len(f.places))
		placesOf(b).field = f
		bot.State[sites](b).isDone = false
	}
	defer func() { placesOf(b).isToSave = true }() // after a crash it would not know its own plants
	isNew := len(f.planted) == 0
	count := 0
	failed := routine.Try(func() { goToField(j, f); count = f.work(j) })
	isBegun := slices.ContainsFunc(f.places, func(c geom.Cell) bool { return b.Grid.At(c).Name == "farmland" })
	if !isBegun && len(f.planted) == 0 && (failed == nil || failed.Reason != routine.Danger && failed.Reason != routine.Missing) {
		s := bot.State[sites](b)
		if s.bad == nil {
			s.bad = map[geom.Cell]bool{}
		}
		s.bad[f.water] = true
		placesOf(b).field = nil
	}
	if failed != nil {
		panic(failed)
	}
	if count == 0 {
		routine.Fail(routine.Refused, "I could plant nothing")
	}
	growingLog.Msg("planted %d, %d of %d places are planted", count, len(f.planted), len(f.places))
	if isNew {
		f.light(j)
	}
}

// work is to water, till and plant. It returns how many it has planted.
func (f *ownField) work(j *bot.Job) (count int) {
	b, replaces := j.Bot, replaceableBlocks(j.Bot)
	f.pour(j)
	c := seedOf(b.Inventory.Counts())
	if c == nil {
		routine.Fail(routine.Missing, "I have no seeds")
	}
	free := f.free(&b.Grid.View, replaces)
	free = free[:min(len(free), b.Inventory.Counts()[c.seed])]
	clear := func(earth geom.Cell) {
		if above := earth.Offset(0, 1, 0); !b.Grid.At(above).IsAir {
			snap(j, above)
		}
	}
	till := f.toTill(&b.Grid.View, replaces, free)
	failed := eachNear(j, till, func(earth geom.Cell) {
		clear(earth)
		hoe := itemNamed(itemsEnding("_hoe")...).cheapest()
		useOn(j, hoe, earth, protocol.Up, nil, needsSneaking(hoe.name, b.Grid.At(earth)),
			becomes(earth, func(s *blocks.State) bool { return s.Name == c.on })).orFail("the hoe", earth)
	})
	isReady := func(earth geom.Cell) bool { return b.Grid.At(earth).Name == c.on } // the hoe can have broken before
	for earth, why := range eachNear(j, slices.DeleteFunc(free, func(earth geom.Cell) bool { return !isReady(earth) }), func(earth geom.Cell) {
		clear(earth)
		f.plant(j, c, earth)
		count++
	}) {
		failed[earth] = why
	}
	f.leaveOut(failed)
	pickUpAround(j, f.water.Vec(), leavesOnField, c.seed)
	return count
}

// leaveOut the places that are no good, or the bot would try them again and again.
func (f *ownField) leaveOut(failed map[geom.Cell]*routine.Failed) {
	isBad := func(earth geom.Cell) bool {
		why := failed[earth]
		return why != nil && (why.Reason == routine.NoPath || why.Reason == routine.Refused)
	}
	f.places = slices.DeleteFunc(f.places, func(c geom.Cell) bool { return isBad(c) && !f.planted[c] })
	f.between = slices.DeleteFunc(f.between, isBad)
}

func (f *ownField) plant(j *bot.Job, c *crop, earth geom.Cell) {
	above := earth.Offset(0, 1, 0)
	useOn(j, itemNamed(c.seed), earth, protocol.Up, nil, false,
		becomes(above, func(s *blocks.State) bool { return s.Name == c.block })).orFail(c.seed, earth)
	f.planted[earth] = true
}

// pour water into the middle, where there is none.
func (f *ownField) pour(j *bot.Job) {
	b := j.Bot
	if isWaterSource(b.Grid.At(f.water)) {
		return
	}
	if _, ok := b.Inventory.Find("water_bucket"); !ok {
		bucket := itemNamed("bucket")
		bucket.orMissing(b.Inventory)
		if s := bot.State[sites](b); s.hasWater && s.water.Vec().Distance(b.Body.Position) > nearWay {
			goFar(j, s.water)
		}
		want := blocksWanted{isRight: isWaterSource, spares: sparingOf(b).spares,
			find: func(_ *blocks.State, cell geom.Cell) finder { return toTake(cell) }}
		onNearest(j, "water", want, func(cell geom.Cell) { scoop(j, bucket, cell).orFail("the bucket", cell) })
		goToField(j, f)
	}
	if above := f.water.Offset(0, 1, 0); !b.Grid.At(above).IsAir {
		snap(j, above)
	}
	if !b.Grid.At(f.water).IsAir {
		breakBlock(j, f.water, false)
	}
	if !holdsIt(&b.Grid.View, f.water) {
		routine.Fail(routine.Refused, "the water would flow away at %v", f.water)
	}
	pour(j, "water_bucket", f.water)
}

// light at two sides, against monsters. For the plants the sky is enough.
func (f *ownField) light(j *bot.Job) {
	b := j.Bot
	for _, way := range []int{1, -1} {
		if b.Inventory.Counts()["torch"] < sparesTorches {
			return
		}
		middle := f.water.Offset(way*(wetted+1), 1, 0)
		var best geom.Cell
		found := false
		for x := -1; x <= 1; x++ {
			for z := -wetted; z <= wetted; z++ {
				for y := -1; y <= 1; y++ {
					cell := middle.Offset(x, y, z)
					if earth := cell.Offset(0, -1, 0); slices.Contains(f.places, earth) || slices.Contains(f.between, earth) || !isFree(b, cell) {
						continue
					}
					if !found || cell.Distance(middle) < best.Distance(middle) {
						best, found = cell, true
					}
				}
			}
		}
		if !found {
			continue
		}
		if failed := routine.Try(func() { place(j, "torch", best) }); failed != nil {
			growingLog.Msg("%s", failed.Detail)
		}
	}
}

// harvest what is ripe and plant again at once.
func harvest(j *bot.Job) {
	defer j.Doing("harvest my field")()
	b := j.Bot
	f := fieldOf(b)
	if f == nil {
		routine.Fail(routine.NotFound, "I have no field here")
	}
	defer func() { placesOf(b).isToSave = true }()
	goToField(j, f)
	ripe, _ := f.ripe(&b.Grid.View)
	took, all := 0, len(f.planted)
	eachNear(j, ripe, func(earth geom.Cell) {
		if state := b.Grid.At(earth.Offset(0, 1, 0)); f.planted[earth] && cropAt(state) != nil && cropAt(state).isRipe(state) {
			f.take(j, cropAt(state), earth)
			took++
		}
	})
	var items []string
	for _, c := range crops {
		items = append(items, c.gives, c.seed)
	}
	pickUpAround(j, f.water.Vec(), leavesOnField, items...)
	growingLog.Msg("harvested %d of %d plants", took, all)
	if took == 0 {
		routine.Fail(routine.NotFound, "nothing in my field is ripe")
	}
	if empty := f.free(&b.Grid.View, replaceableBlocks(b)); len(empty) > 0 && seedOf(b.Inventory.Counts()) != nil {
		if failed := routine.Try(func() { f.work(j) }); failed != nil {
			growingLog.Msg("%s", failed.Detail)
		}
	}
}

// take a ripe plant and plant again with the same look: when the plant is gone, the earth below is what the bot looks at. So
// the place is never empty.
func (f *ownField) take(j *bot.Job, c *crop, earth geom.Cell) {
	b, plant := j.Bot, earth.Offset(0, 1, 0)
	if !itemNamed(c.seed).has(b.Inventory) {
		snap(j, plant)
		delete(f.planted, earth)
		return
	}
	find := throughPlant(c, earth)
	again(j, func() {
		reach(j, earth, find)
		hold(j, c.seed)
		second := 0
		lookThen(j, find, false, func(now touch, number int) {
			b.Game.Dig(protocol.DigStart, plant, now.face, number)
			second = b.NextSequence()
			b.Game.UseItemOn(earth, now.face, now.point.Sub(earth.Vec()), second)
			b.Game.Punch()
		})
		j.Until(func() bool { return b.Acknowledged >= second }, mostAnswerTicks, routine.Refused, "the server does not answer")
	})
	if state := b.Grid.At(plant); c.isRipe(state) {
		routine.Fail(routine.Refused, "the server did not let me harvest at %v", plant)
	} else if state.Name != c.block {
		delete(f.planted, earth)
	}
}

// throughPlant looks at the plant so that the earth under it is behind it.
func throughPlant(c *crop, earth geom.Cell) finder {
	plant := earth.Offset(0, 1, 0)
	return func(view *grid.View, eyes geom.Vec) (touch, bool) {
		if !c.isRipe(view.At(plant)) || grid.Distance(eyes, earth) > reachDistance {
			return touch{}, false
		}
		without := view.With(map[geom.Cell]*blocks.State{plant: blocks.Air})
		for _, point := range topOfEarth {
			way := earth.Vec().Add(point).Sub(eyes).Normalized()
			first, ok := view.Hit(eyes, way, mostAlong, false)
			if !ok || first.Cell != plant {
				continue
			}
			if then, ok := without.Hit(eyes, way, mostAlong, false); ok && then.Cell == earth && then.Side.Y == 1 {
				return touch{earth, protocol.Up, then.Point}, true
			}
		}
		return touch{}, false
	}
}

// topOfEarth are points on farmland, which is a little lower than a whole block.
var topOfEarth = []geom.Vec{{X: 0.5, Y: 0.93, Z: 0.5}, {X: 0.2, Y: 0.93, Z: 0.2}, {X: 0.8, Y: 0.93, Z: 0.2},
	{X: 0.2, Y: 0.93, Z: 0.8}, {X: 0.8, Y: 0.93, Z: 0.8}}

// statesOf the blocks with these names, by their numbers.
func statesOf(names []string) map[int]bool {
	out := map[int]bool{}
	for id := range gamedata.StateCount {
		if slices.Contains(names, blocks.Of(id).Name) {
			out[id] = true
		}
	}
	return out
}

// ---- over a restart

type fieldInFile struct {
	Dimension string       `json:"dimension"`
	Water     cellInFile   `json:"water"`
	Places    []cellInFile `json:"places"`
	Between   []cellInFile `json:"between"`
	Planted   []cellInFile `json:"planted"`
}

func (f *ownField) toFile() *fieldInFile {
	if f == nil {
		return nil
	}
	planted := slices.DeleteFunc(slices.Clone(f.places), func(c geom.Cell) bool { return !f.planted[c] })
	return &fieldInFile{f.dimension, cellInFile(f.water), toFile(f.places), toFile(f.between), toFile(planted)}
}

func (f *fieldInFile) toField() *ownField {
	if f == nil {
		return nil
	}
	out := &ownField{dimension: f.Dimension, water: geom.Cell(f.Water), planted: map[geom.Cell]bool{}}
	for _, c := range f.Places {
		out.places = append(out.places, geom.Cell(c))
	}
	for _, c := range f.Between {
		out.between = append(out.between, geom.Cell(c))
	}
	for _, c := range f.Planted {
		out.planted[geom.Cell(c)] = true
	}
	return out
}
