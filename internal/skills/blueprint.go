package skills

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
)

// A building as data: which cell gets what. Whoever designs one, a hut, a room or a home, the same checks tell before the
// first block whether it can stand there, and the same builder makes it, see building.go. The world is the only memory of
// how far it has got: what comes next follows from what is there.

const (
	jumpRise        = 1.2  // of the eyes, a little less than at the top of a jump
	crouchingEyes   = 1.27 // the bot sneaks when it clicks
	aboutTheMiddle  = 0.1
	mostHelp        = 12 // blocks that only hold others
	lightOfATorch   = 14 // one less with each block
	mostAround      = 4  // blocks from a cell in it
	mostCellsBeside = 600
)

// stuff is what a part of a building is made of.
type stuff struct {
	name    string   // for messages
	items   []string // the best one first
	isRight func(*blocks.State) bool
	state   func(facing geom.Cell, isSecond bool) *blocks.State // how it will look, to think ahead
}

// part of a building. A bed and a door take two cells, of which this is the foot, or the lower one.
type part struct {
	cell      geom.Cell
	of        *stuff
	facing    geom.Cell // where the bot has to look when it places a bed or a door
	isInner   bool      // comes when the walls are there
	isExtra   bool      // the building is good without it
	isOutside bool      // the bot places it when the rest is done, from wherever it can
	isHelp    bool      // only there to hold something else, when there is nothing for that
}

func (p part) cells() []geom.Cell {
	switch p.of {
	case bedStuff:
		return []geom.Cell{p.cell, p.cell.Add(p.facing)}
	case doorStuff:
		return []geom.Cell{p.cell, p.cell.Offset(0, 1, 0)}
	}
	return []geom.Cell{p.cell}
}

func (p part) isThere(view *grid.View) bool { return p.of.isRight(view.At(p.cell)) }

// finder is what to click on to get this part. The way of a bed and a door depends on where the bot looks.
func (p part) finder(item string, replaces replaceable) finder {
	if p.facing == (geom.Cell{}) {
		return toPlace(p.cell, item, replaces)
	}
	return toPlaceFrom(p.cell, item, replaces, func(way geom.Vec) bool { return mainDirection(way) == p.facing })
}

// mainDirection is the side of the world to which somebody looks.
func mainDirection(way geom.Vec) (side geom.Cell) {
	most := 0.0
	for _, s := range sidesOfCell {
		if along := way.X*float64(s.X) + way.Z*float64(s.Z); along > most {
			side, most = s, along
		}
	}
	return side
}

// blueprint is a whole building. The bot builds it from the inside.
type blueprint struct {
	name   string      // for messages
	inside []geom.Cell // where the feet of the bot can be; it begins in the first one
	parts  []part
	front  *geom.Cell // where one has to be able to stand to come in, if there is a door
}

// ---- in the world

// building rules are what the plan has to know of the bot. They do not change, so other threads can use them.
type buildingRules struct {
	replaces replaceable
	clears   map[int]bool // blocks that the bot digs when they are in the way
	// fromOutside is whether it also goes around the building for what it cannot do from the inside: in a home that is
	// furnished, things stand before a third of the walls.
	fromOutside bool
}

// rulesFor a new building: only plants are cleared for it.
func rulesFor(b *bot.Bot) buildingRules {
	rules := buildingRules{replaces: replaceableBlocks(b), clears: map[int]bool{}}
	for _, tag := range []string{"small_flowers", "flowers"} {
		for _, number := range b.Tags["block"][tag] {
			rules.clears[number] = true
		}
	}
	for i := range gamedata.Blocks {
		if name := gamedata.Blocks[i].Name; name == "lily_pad" || name == "brown_mushroom" || name == "red_mushroom" || name == "snow" {
			rules.clears[i] = true
		}
	}
	return rules
}

// forRepair also takes out what the bot itself builds from, or what lies around in nature.
func (r buildingRules) forRepair() buildingRules {
	clears := map[int]bool{}
	for i := range gamedata.Blocks {
		if name := gamedata.Blocks[i].Name; r.clears[i] || isBuildingMaterial(name) || isEarthOrStone(name) {
			clears[i] = true
		}
	}
	return buildingRules{r.replaces, clears, true}
}

// wants is what has to be done with the cell before the part can come there.
func (r buildingRules) wants(state *blocks.State) (dig, ok bool) {
	switch {
	case state == blocks.Unknown || state.IsLava || state.IsHarmful:
		return false, false
	case r.replaces.isFor(state, ""):
		return false, true
	}
	return true, r.clears[state.BlockID]
}

// buildingStep is one thing to do for a building.
type buildingStep struct {
	part  part
	from  geom.Cell  // where the bot stands
	jumps bool       // it sees the place only then
	clear *geom.Cell // to dig this block, not to place something yet
}

// next is what to do now, when the bot is here. Without a step it is done, or it cannot go on when something is left.
//
// The lower ones come first, and of these the far ones: a wall that stands would hide what is behind it.
func (p *blueprint) next(view *grid.View, rules buildingRules, here geom.Cell) (step *buildingStep, left *part) {
	stands := [][]*path.Place{placesAt(view, p.stands(view, here))}
	for _, isInner := range []bool{false, true} {
		missing, help := p.missing(view, isInner)
		if len(missing) == 0 {
			continue
		}
		for i := 0; i < len(stands) || i == 1 && rules.fromOutside; i++ {
			if i == len(stands) {
				stands = append(stands, placesAt(view, p.standsOutside(view, here)))
			}
			for _, jumps := range []bool{false, true} {
				for _, parts := range [][]part{missing, help} {
					if step := chooseStep(view, rules, parts, stands[i], jumps); step != nil {
						return step, nil
					}
				}
			}
		}
		for i := range missing {
			if !missing[i].isExtra {
				return nil, &missing[i]
			}
		}
	}
	return nil, nil
}

// missing parts in the order in which they are best placed.
func (p *blueprint) missing(view *grid.View, isInner bool) (missing, help []part) {
	for _, part := range p.parts {
		if part.isInner != isInner || part.isOutside || part.isThere(view) || p.isCovered(view, part.cell) {
			continue
		}
		if part.isHelp {
			help = append(help, part)
		} else {
			missing = append(missing, part)
		}
	}
	far := func(c geom.Cell) float64 { return c.Distance(p.inside[0].Offset(0, c.Y-p.inside[0].Y, 0)) }
	for _, parts := range [][]part{missing, help} {
		slices.SortStableFunc(parts, func(a, b part) int {
			return cmp.Or(cmp.Compare(a.cell.Y, b.cell.Y), cmp.Compare(far(b.cell), far(a.cell)))
		})
	}
	return missing, help
}

// stands are the cells inside to which the bot can go now, the nearest first. All of them when it is outside.
func (p *blueprint) stands(view *grid.View, here geom.Cell) (out []geom.Cell) {
	space := path.NewSpace(view)
	if !slices.Contains(p.inside, here) {
		for _, cell := range p.inside {
			if space.At(cell).CanStand {
				out = append(out, cell)
			}
		}
	} else {
		out = append(out, here)
		for i := 0; i < len(out); i++ {
			for _, to := range space.Next(space.At(out[i])) {
				if slices.Contains(p.inside, to.Cell) && !slices.Contains(out, to.Cell) {
					out = append(out, to.Cell)
				}
			}
		}
	}
	slices.SortStableFunc(out, func(a, b geom.Cell) int { return cmp.Compare(a.Distance(here), b.Distance(here)) })
	return out
}

// standsOutside are the cells around it to which the bot can go, the nearest first.
func (p *blueprint) standsOutside(view *grid.View, here geom.Cell) (out []geom.Cell) {
	for place := range path.Flood(context.Background(), view, path.Query{Start: here, MaxCells: mostCellsBeside, For: "a place beside my " + p.name}).All() {
		isNear := slices.ContainsFunc(p.inside, func(c geom.Cell) bool { return c.Distance(place.Cell) <= mostAround })
		isOfPlan := slices.ContainsFunc(p.parts, func(part part) bool { return slices.Contains(part.cells(), place.Cell) })
		if place.CanStand && isNear && !isOfPlan && !p.isInterior(place.Cell) {
			out = append(out, place.Cell)
		}
	}
	slices.SortStableFunc(out, func(a, b geom.Cell) int {
		if da, db := a.Distance(here), b.Distance(here); da != db {
			return cmp.Compare(da, db)
		}
		if a.Less(b) {
			return -1
		}
		return 1
	})
	return out
}

// isCovered is whether it is a piece of the floor with a thing on it. Nobody comes in there, or gets to it.
func (p *blueprint) isCovered(view *grid.View, cell geom.Cell) bool {
	above := cell.Offset(0, 1, 0)
	return slices.Contains(p.inside, above) && len(view.At(above).Collision) > 0
}

// placesAt are the cells with the height of the floor in them. Those on a bed or a chest come last: there the bot stands
// higher, with its head in a hole of the roof, and when that is closed around it, it does not get down any more.
func placesAt(view *grid.View, cells []geom.Cell) (out []*path.Place) {
	space := path.NewSpace(view)
	for _, cell := range cells {
		out = append(out, space.At(cell))
	}
	isOnThing := func(p *path.Place) int {
		if geom.Gt(p.FloorY, float64(p.Cell.Y)) {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(out, func(a, b *path.Place) int { return isOnThing(a) - isOnThing(b) })
	return out
}

// chooseStep takes the first part of the lowest layer that the bot can place from where it is, or after a few steps.
func chooseStep(view *grid.View, rules buildingRules, parts []part, stands []*path.Place, jumps bool) *buildingStep {
	for len(parts) > 0 {
		end := 1
		for end < len(parts) && parts[end].cell.Y == parts[0].cell.Y {
			end++
		}
		for _, from := range stands {
			for _, part := range parts[:end] {
				if step := stepFrom(view, rules, part, from, jumps); step != nil {
					return step
				}
			}
		}
		parts = parts[end:]
	}
	return nil
}

func stepFrom(view *grid.View, rules buildingRules, p part, from *path.Place, jumps bool) *buildingStep {
	cells, feet := p.cells(), from.Middle()
	head := geom.Cell{X: from.Cell.X, Y: geom.Floor(feet.Y + geom.PlayerHeight), Z: from.Cell.Z}
	for _, cell := range cells {
		if cell.X == head.X && cell.Z == head.Z && from.Cell.Y <= cell.Y && cell.Y <= head.Y {
			return nil // the server places nothing into the bot
		}
	}
	above := head.Offset(0, 1, 0)
	if jumps && (len(view.At(above).Collision) > 0 || cells[0] == above) {
		return nil
	}
	for i, cell := range cells {
		dig, ok := rules.wants(view.At(cell))
		if !ok {
			return nil
		}
		if dig {
			if jumps || !isSeen(view, onBlock(cell), feet, eyeLevel) {
				return nil
			}
			return &buildingStep{part: p, from: from.Cell, clear: &cells[i]}
		}
	}
	find := p.finder(p.of.items[0], rules.replaces)
	if jumps && isSeen(view, find, feet, eyeLevel+jumpRise) ||
		!jumps && isSeen(view, find, feet, eyeLevel) && isSeen(view, find, feet, crouchingEyes) {
		return &buildingStep{part: p, from: from.Cell, jumps: jumps}
	}
	return nil
}

// isSeen is whether the bot sees it also when it does not stand in the middle to the millimetre: a look along an edge,
// to a cell across the corner, is one that passes from here and not from there.
func isSeen(view *grid.View, find finder, feet geom.Vec, eyesAt float64) bool {
	for _, x := range []float64{-aboutTheMiddle, aboutTheMiddle} {
		for _, z := range []float64{-aboutTheMiddle, aboutTheMiddle} {
			if _, ok := find(view, feet.Offset(x, eyesAt, z)); !ok {
				return false
			}
		}
	}
	return true
}

// ---- the checks, before the first block

// finished is the world with the building in it, as far as it can be built, and how many blocks its walls take.
func (p *blueprint) finished(ctx context.Context, view *grid.View, rules buildingRules) (after *grid.View, blocksUsed int, left *part) {
	here := p.inside[0]
	for range 4 * len(p.parts) {
		step, left := p.next(view, rules, here)
		if step == nil || ctx.Err() != nil {
			return view, blocksUsed, left
		}
		changes := map[geom.Cell]*blocks.State{}
		if step.clear != nil {
			changes[*step.clear] = blocks.Air
		} else {
			for i, cell := range step.part.cells() {
				changes[cell] = step.part.of.state(step.part.facing, i > 0)
			}
			if step.part.of == hutStuff || step.part.of == homeStuff {
				blocksUsed++
			}
		}
		view, here = view.With(changes), step.from
	}
	return view, blocksUsed, &p.parts[0]
}

// settle finds out whether the building can be built there and is one to live in. When something of it has nothing to
// hold it, it adds blocks that do. It gives back what is wrong, or "".
func (p *blueprint) settle(ctx context.Context, view *grid.View, rules buildingRules) (problem string) {
	after, _, left := p.finished(ctx, view, rules)
	for range mostHelp {
		if left == nil {
			break
		}
		isBetter := false
		for _, cell := range p.placesForHelp(after, rules, left.cell) {
			with := *p
			with.parts = append(slices.Clone(p.parts), part{cell: cell, of: p.parts[0].of, isHelp: true})
			then, _, leftThen := with.finished(ctx, view, rules)
			if leftThen == nil || leftThen.cell != left.cell {
				*p, after, left, isBetter = with, then, leftThen, true
				break
			}
		}
		if !isBetter {
			break
		}
	}
	switch {
	case left != nil:
		return "nothing holds " + left.cell.String()
	case !p.isClosed(after):
		return "it is open"
	case p.has(torchStuff) && !p.isLit(after):
		return "it is dark in it"
	case !p.isReachable(after):
		return "not everything in it can be reached"
	}
	return ""
}

func (p *blueprint) has(of *stuff) bool {
	return slices.ContainsFunc(p.parts, func(part part) bool { return part.of == of && !part.isOutside })
}

// placesForHelp are those below and beside the part. What has nothing below itself comes last, it can hardly be placed.
func (p *blueprint) placesForHelp(view *grid.View, rules buildingRules, cell geom.Cell) (out []geom.Cell) {
	places := []geom.Cell{cell.Offset(0, -1, 0)}
	for _, side := range sidesOfCell {
		places = append(places, cell.Add(side))
	}
	for _, at := range places {
		_, ok := rules.wants(view.At(at))
		isOfPlan := slices.ContainsFunc(p.parts, func(part part) bool { return slices.Contains(part.cells(), at) })
		if ok && !isOfPlan && !p.isInterior(at) {
			out = append(out, at)
		}
	}
	slices.SortStableFunc(out, func(a, b geom.Cell) int {
		hangs := func(c geom.Cell) int {
			if view.At(c.Offset(0, -1, 0)).IsFull {
				return 0
			}
			return 1
		}
		return hangs(a) - hangs(b)
	})
	return out
}

func (p *blueprint) isInterior(cell geom.Cell) bool {
	return slices.Contains(p.inside, cell) || slices.Contains(p.inside, cell.Offset(0, -1, 0))
}

// isClosed is whether nothing gets in, as far as the bot sees it. A door keeps monsters out, open or not: the bot closes
// it behind itself.
func (p *blueprint) isClosed(view *grid.View) bool {
	for _, inside := range p.inside {
		for up := range 2 {
			cell := inside.Offset(0, up, 0)
			for _, way := range normals {
				beside := cell.Add(way)
				state := view.At(beside)
				if !p.isInterior(beside) && !p.isCovered(view, beside) && !state.IsFull && state.IsKnown() && !(p.has(doorStuff) && isDoor(state)) {
					return false
				}
			}
		}
	}
	return true
}

// isLit is whether a light in it gets everywhere: monsters appear only where there is none.
func (p *blueprint) isLit(view *grid.View) bool {
	light := map[geom.Cell]int{}
	var waiting []geom.Cell
	for _, cell := range p.inside {
		if torchStuff.isRight(view.At(cell)) {
			light[cell] = lightOfATorch
			waiting = append(waiting, cell)
		}
	}
	for len(waiting) > 0 {
		cell := waiting[0]
		waiting = waiting[1:]
		for _, way := range normals {
			next := cell.Add(way)
			if p.isInterior(next) && !view.At(next).IsFull && light[next] < light[cell]-1 {
				light[next] = light[cell] - 1
				waiting = append(waiting, next)
			}
		}
	}
	return !slices.ContainsFunc(p.inside, func(cell geom.Cell) bool { return light[cell] == 0 && !view.At(cell).IsFull })
}

// isReachable is whether the bot can come to a place from which it can use each thing in it, also what may come later.
func (p *blueprint) isReachable(view *grid.View) bool {
	stands := placesAt(view, p.stands(view, p.inside[0]))
	for _, part := range p.parts {
		if !part.isInner {
			continue
		}
		canUse := func(from *path.Place) bool {
			_, ok := onBlock(part.cell)(view, from.Middle().Offset(0, eyeLevel, 0))
			return ok
		}
		if !slices.ContainsFunc(stands, canUse) {
			return false
		}
	}
	if p.front == nil {
		return true
	}
	for up := -1; up <= 1; up++ {
		if !view.At(p.front.Offset(0, up, 0)).IsKnown() {
			return true
		}
	}
	return path.NewSpace(view).At(*p.front).CanStand
}

// isWhole is whether everything is there that belongs to it, but for what the bot has not seen since it was started.
func (p *blueprint) isWhole(view *grid.View) bool {
	for _, part := range p.parts {
		if !part.isExtra && !part.isHelp && !part.isOutside && !p.isCovered(view, part.cell) && view.At(part.cell).IsKnown() && !part.isThere(view) {
			return false
		}
	}
	return p.isClosed(view)
}

// fits is a quick look at the place, before all the rest: whether there is room for it, and about how many blocks it
// would take, never too many.
func (p *blueprint) fits(view *grid.View, rules buildingRules) (count int, ok bool) {
	for _, inside := range p.inside {
		for up := range 2 {
			state := view.At(inside.Offset(0, up, 0))
			isOfPlan := slices.ContainsFunc(p.parts, func(part part) bool {
				return part.isInner && part.isThere(view) && slices.Contains(part.cells(), inside)
			})
			if !isOfPlan && (len(state.Collision) > 0 || state.FluidAmount > 0 || state.IsHarmful) {
				return 0, false
			}
		}
	}
	for _, part := range p.parts {
		if part.isThere(view) {
			continue
		}
		for _, cell := range part.cells() {
			if _, ok := rules.wants(view.At(cell)); !ok && !part.isExtra {
				return 0, false
			}
		}
		if part.of == hutStuff || part.of == homeStuff {
			count++
		}
	}
	return count, p.front == nil || path.NewSpace(view).At(*p.front).CanStand
}

// ---- what it is made of

var (
	planks    = itemsNamed(func(name string) bool { return strings.HasSuffix(name, "_planks") })
	hutStuff  = wallStuff(append(append([]string{"dirt"}, planks...), "cobblestone", "cobbled_deepslate", "netherrack"))
	homeStuff = wallStuff(append(slices.Clone(planks), "cobblestone", "cobbled_deepslate"))
	bedStuff  = &stuff{name: "bed", items: itemsNamed(isBed), isRight: func(s *blocks.State) bool { return isBed(s.Name) },
		state: func(facing geom.Cell, isSecond bool) *blocks.State {
			return stateOf("white_bed", "facing", sideName(facing), "part", choice(isSecond, "head", "foot"))
		}}
	doorStuff = &stuff{name: "door", items: itemsNamed(func(name string) bool {
		return slices.Contains(planks, strings.TrimSuffix(name, "_door")+"_planks")
	}), isRight: isDoor, state: func(facing geom.Cell, isSecond bool) *blocks.State {
		return stateOf("oak_door", "facing", sideName(facing), "half", choice(isSecond, "upper", "lower"), "open", "false")
	}}
	tableStuff   = simpleStuff("crafting_table")
	furnaceStuff = simpleStuff("furnace")
	torchStuff   = &stuff{name: "torch", items: []string{"torch"}, state: stateNamed("torch"),
		isRight: func(s *blocks.State) bool { return s.Name == "torch" || s.Name == "wall_torch" }}
)

// wallStuff is for walls and roofs. Whatever fills the whole cell is as good, so a rock or a tree can be a part of it.
func wallStuff(items []string) *stuff {
	return &stuff{name: "blocks", items: items, isRight: func(s *blocks.State) bool { return s.IsFull && !s.IsHarmful },
		state: stateNamed(items[0])}
}

func simpleStuff(name string) *stuff {
	return &stuff{name: strings.ReplaceAll(name, "_", " "), items: []string{name}, state: stateNamed(name),
		isRight: func(s *blocks.State) bool { return s.Name == name }}
}

func stateNamed(name string) func(geom.Cell, bool) *blocks.State {
	return func(geom.Cell, bool) *blocks.State { return stateOf(name) }
}

func choice(is bool, yes, no string) string {
	if is {
		return yes
	}
	return no
}

// isDoor is whether it is one that opens by hand.
func isDoor(s *blocks.State) bool { return strings.HasSuffix(s.Name, "_door") && s.Name != "iron_door" }

func sideName(way geom.Cell) string {
	switch way {
	case geom.Cell{X: 1}:
		return "east"
	case geom.Cell{X: -1}:
		return "west"
	case geom.Cell{Z: 1}:
		return "south"
	}
	return "north"
}

// stateOf is the first state of the block with these properties, given as pairs.
func stateOf(name string, properties ...string) *blocks.State {
	first := slices.IndexFunc(gamedata.Blocks, func(b gamedata.Block) bool { return b.Name == name })
	for id := gamedata.Blocks[first].FirstState; ; id++ {
		state, isIt := blocks.Of(id), true
		for i := 0; i < len(properties); i += 2 {
			isIt = isIt && state.Property(properties[i]) == properties[i+1]
		}
		if isIt {
			return state
		}
	}
}

// isBuildingMaterial is whether the bot builds a hut or a room from the item, such as earth, stone or planks. Without a
// pickaxe it does not get stone back, so that comes last.
func isBuildingMaterial(item string) bool { return slices.Contains(hutStuff.items, item) }

// isHomeMaterial is whether it builds its home from the item.
func isHomeMaterial(item string) bool { return slices.Contains(homeStuff.items, item) }

// isEarthOrStone as it is in nature. Not what would fall down, or ice, which turns into water.
func isEarthOrStone(name string) bool { return earthAndStone[name] }

var earthAndStone = func() map[string]bool {
	out := map[string]bool{}
	for name := range strings.FieldsSeq(`dirt grass_block coarse_dirt podzol rooted_dirt mud clay moss_block snow_block stone
		granite diorite andesite tuff calcite dripstone_block sandstone red_sandstone deepslate mycelium packed_ice blue_ice
		smooth_basalt terracotta white_terracotta orange_terracotta yellow_terracotta red_terracotta brown_terracotta
		light_gray_terracotta netherrack basalt blackstone crimson_nylium warped_nylium soul_soil end_stone`) {
		out[name] = true
	}
	return out
}()
