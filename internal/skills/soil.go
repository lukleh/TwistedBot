package skills

import (
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
)

// One rule is for every block that the bot takes out of the ground: it is there by nature, and so is everything that
// touches it; nothing flows or falls when it is gone; no way leads only over it; and the tool gets what it drops.
//
// What the bot has not seen it takes for stone, as a player does who digs down. Each block that it digs shows it the ones
// behind, and it judges the next one by those.

// mined is an item that comes from blocks with other names.
type mined struct {
	from   []string // the blocks that drop it without the enchantment that keeps the block, by the loot tables of the game
	atOnce int      // how many a block drops at least; 0 when it can also be none
	isDeep bool     // worth digging stairs for. The others lie on the ground or in water
}

var minedItems = map[string]mined{
	"cobblestone": {[]string{"stone"}, 1, true}, "cobbled_deepslate": {[]string{"deepslate"}, 1, true},
	"dirt": {[]string{"dirt", "grass_block"}, 1, true}, "coal": {[]string{"coal_ore", "deepslate_coal_ore"}, 1, true},
	"raw_iron":     {[]string{"iron_ore", "deepslate_iron_ore"}, 1, true},
	"raw_copper":   {[]string{"copper_ore", "deepslate_copper_ore"}, 2, true},
	"raw_gold":     {[]string{"gold_ore", "deepslate_gold_ore"}, 1, true},
	"diamond":      {[]string{"diamond_ore", "deepslate_diamond_ore"}, 1, true},
	"emerald":      {[]string{"emerald_ore", "deepslate_emerald_ore"}, 1, true},
	"redstone":     {[]string{"redstone_ore", "deepslate_redstone_ore"}, 4, true},
	"lapis_lazuli": {[]string{"lapis_ore", "deepslate_lapis_ore"}, 4, true},
	"sand":         {[]string{"sand"}, 1, false}, "red_sand": {[]string{"red_sand"}, 1, false},
	"gravel": {[]string{"gravel"}, 0, false}, "clay_ball": {[]string{"clay"}, 4, false},
	"granite": {[]string{"granite"}, 1, true}, "diorite": {[]string{"diorite"}, 1, true},
	"andesite": {[]string{"andesite"}, 1, true}, "tuff": {[]string{"tuff"}, 1, true},
}

// stones are as good as each other for tools, a furnace and walls. Which of them there is depends on how deep the bot is.
var stones = []string{"cobblestone", "cobbled_deepslate"}

// anyStone is what the bot digs for when it needs stones for itself. Who asks for one of them gets that one.
const anyStone = "stones"

// itemsOf what it digs for, and minedOf where that comes from.
func itemsOf(what string) []string {
	if what == anyStone {
		return stones
	}
	return []string{what}
}

func minedOf(what string) (all mined) {
	for i, item := range itemsOf(what) {
		if m := minedItems[item]; i == 0 {
			all = m
		} else {
			all.from = append(slices.Clone(all.from), m.from...)
		}
	}
	return all
}

func (m mined) isOre() bool { return strings.HasSuffix(m.from[0], "_ore") }

var (
	fallingBlocks = []string{"sand", "red_sand", "suspicious_sand", "gravel", "suspicious_gravel"}

	// inTheGround are blocks that the bot digs away when they are in its way, besides those in minedItems.
	inTheGround = []string{"coarse_dirt", "rooted_dirt", "podzol", "mycelium", "mud", "sandstone", "red_sandstone",
		"calcite", "snow_block", "terracotta", "white_terracotta", "orange_terracotta", "yellow_terracotta",
		"brown_terracotta", "red_terracotta", "light_gray_terracotta", "dripstone_block", "smooth_basalt", "moss_block"}

	// ofNature are those that it does not dig, but where nobody has built anything.
	ofNature = []string{"snow", "bedrock", "obsidian", "magma_block", "ice", "packed_ice", "blue_ice", "powder_snow",
		"glow_lichen", "pointed_dripstone", "amethyst_block", "budding_amethyst", "amethyst_cluster",
		"large_amethyst_bud", "medium_amethyst_bud", "small_amethyst_bud", "sculk", "sculk_vein", "brown_mushroom",
		"red_mushroom", "moss_carpet", "azalea", "flowering_azalea", "hanging_roots", "big_dripleaf",
		"big_dripleaf_stem", "small_dripleaf", "spore_blossom", "cave_vines", "cave_vines_plant", "sugar_cane",
		"cactus", "infested_stone", "infested_deepslate"}
)

const (
	aboveTheBottom = 6 // blocks above the lowest one of the world, there is bedrock below
	mostDetour     = 300
	mostItemFall   = 8 // blocks
)

var stone, deepslate = firstState("stone"), firstState("deepslate")

func firstState(block string) *blocks.State {
	return blocks.Of(gamedata.Blocks[slices.IndexFunc(gamedata.Blocks[:], func(b gamedata.Block) bool { return b.Name == block })].FirstState)
}

var touching = [...]geom.Cell{{X: 1}, {X: -1}, {Y: 1}, {Y: -1}, {Z: 1}, {Z: -1}}

// traits of a kind of block.
type traits uint8

const (
	isNatural  traits = 1 << iota
	isWanted          // it drops what the bot looks for, with a tool that it has
	isDiggable        // it may be dug away, and is not wasted
	isPlant           // it can go away when nothing of it stops anybody
	isFalling
	isGround // it may be dug away with the right tool
)

// soil is what the bot knows about the ground, for any thread. The rest is not changed after it is made.
type soil struct {
	*grid.View
	traits  []traits // by the number of the block
	hanging map[geom.Cell]bool
	lowest  int // the lowest floor for the bot
	home    *home
	isNight bool               // for a bot that lives alone: it digs only under the ground
	laid    map[geom.Cell]bool // blocks that the bot has placed on its ways
	stands  map[geom.Cell]bool // tables and furnaces that it has placed outside of its home

	// For who may place the floor of a step where there is none, see whyNotLay.
	mayLay func(view *grid.View, cell geom.Cell) bool // nil when it must not, or has nothing for that
	blocks int                                        // that it has
}

func soilOf(b *bot.Bot, view *grid.View, item string) *soil {
	s := &soil{View: view, traits: make([]traits, len(gamedata.Blocks)), hanging: hungOn(b.Entities),
		lowest: b.Dimension.MinY + aboveTheBottom, laid: placesOf(b).laidIn(b.Dimension.Name), stands: map[geom.Cell]bool{}}
	if mine := placesOf(b).home; mine != nil && mine.Dimension == b.Dimension.Name {
		s.home = mine
	}
	s.isNight = isAlone(b) && isTimeToGoIn(b)
	for at, t := range placesOf(b).things {
		if t.isOwn && materials[t.kind].get != "" && at.Dimension == b.Dimension.Name && !(s.home != nil && s.home.isPartOf(at.Cell)) {
			s.stands[at.Cell] = true
		}
	}
	replaceable, flowers := numbersIn(b.Tags["block"]["replaceable"]), numbersIn(b.Tags["block"]["flowers"])
	ground, from := map[string]bool{}, minedOf(item).from
	for _, m := range minedItems {
		for _, name := range m.from {
			ground[name] = true
		}
	}
	for _, name := range inTheGround {
		ground[name] = true
	}
	for number := range gamedata.Blocks {
		name, t := gamedata.Blocks[number].Name, traits(0)
		if ground[name] || slices.Contains(ofNature, name) || slices.Contains(fallingBlocks, name) ||
			replaceable[number] || flowers[number] || isPlainLog(name) {
			t |= isNatural
		}
		if ground[name] {
			t |= isGround
		}
		if ground[name] && isDroppedWith(b, blocks.Of(gamedata.Blocks[number].FirstState)) {
			t |= isDiggable
			if slices.Contains(from, name) {
				t |= isWanted
			}
		}
		if replaceable[number] || name == "snow" { // a layer of snow may be wasted
			t |= isPlant
		}
		if slices.Contains(fallingBlocks, name) {
			t |= isFalling
		}
		s.traits[number] = t
	}
	return s
}

func numbersIn(tag []int) map[int]bool {
	out := map[int]bool{}
	for _, number := range tag {
		out[number] = true
	}
	return out
}

// isDroppedWith is whether the block drops something with one of the things that the bot has, or with its hand.
func isDroppedWith(b *bot.Bot, state *blocks.State) bool {
	if _, drops := toolFor(b, state, protocol.Stack{}); drops {
		return true
	}
	return slices.ContainsFunc(b.Inventory.Occupied(), func(slot int) bool {
		_, drops := toolFor(b, state, b.Inventory.Slots[slot])
		return drops
	})
}

// hungOn are the blocks behind frames and paintings. The server sends the block where a frame or the middle of a
// painting is, and the side where it looks. A painting can cover two more blocks to each side.
func hungOn(entities *bot.Entities) map[geom.Cell]bool {
	out := map[geom.Cell]bool{}
	for _, e := range entities.All() {
		covers := map[string]int{"item_frame": 0, "glow_item_frame": 0, "painting": 2}
		most, isHanging := covers[e.Name]
		if !isHanging || e.Extra < 0 || e.Extra >= len(normals) {
			continue
		}
		side := normals[e.Extra]
		behind := e.Position().Cell().Sub(side)
		for a := -most; a <= most; a++ {
			for c := -most; c <= most; c++ {
				switch {
				case side.X != 0:
					out[behind.Offset(0, a, c)] = true
				case side.Y != 0:
					out[behind.Offset(a, 0, c)] = true
				default:
					out[behind.Offset(a, c, 0)] = true
				}
			}
		}
	}
	return out
}

// in is the same knowledge about another world.
func (s *soil) in(view *grid.View) *soil {
	other := *s
	other.View = view
	return &other
}

// without is the world when these blocks are gone.
func (s *soil) without(gone ...geom.Cell) *grid.View {
	instead := map[geom.Cell]*blocks.State{}
	for _, cell := range gone {
		instead[cell] = blocks.Air
	}
	return s.With(instead)
}

func (s *soil) has(state *blocks.State, t traits) bool {
	if state == blocks.Unseen {
		state = stone
	}
	return state.BlockID >= 0 && s.traits[state.BlockID]&t != 0
}

func isNothing(state *blocks.State) bool { return len(state.Collision) == 0 && len(state.Outline) == 0 }

// isByNature: stripped logs, bark on all sides and leaves that do not wither are only made by players.
func (s *soil) isByNature(state *blocks.State) bool {
	switch {
	case state == blocks.Unknown:
		return false
	case strings.HasSuffix(state.Name, "_leaves"):
		return isGrownLeaf(state)
	}
	return isNothing(state) || s.has(state, isNatural)
}

// noDig is why the bot must not dig: the rule, and the block because of which. Empty when it may.
type noDig struct {
	why string
	at  geom.Cell
	way path.Refusal // when there would be no step
}

func (n noDig) isAllowed() bool { return n.why == "" }

func (n noDig) String() string {
	if n.way != path.Allowed {
		return n.why + ": " + n.way.String()
	}
	return n.why
}

// whyUnsafe is something that flows or falls when the block is gone. It can also hold water itself.
func (s *soil) whyUnsafe(cell geom.Cell) noDig {
	for _, side := range touching {
		if state := s.At(cell.Add(side)); state == blocks.Unknown {
			return noDig{why: "what is beside it has not come from the server", at: cell.Add(side)}
		} else if state.FluidAmount > 0 {
			return noDig{why: "this would flow in", at: cell.Add(side)}
		}
	}
	if state := s.At(cell); state == blocks.Unknown || state.FluidAmount > 0 {
		return noDig{why: "it is or holds something that flows", at: cell}
	}
	if above := cell.Offset(0, 1, 0); s.has(s.At(above), isFalling) {
		return noDig{why: "this would fall down", at: above}
	}
	return noDig{}
}

// whyNotAlone is something that depends on the block, or that somebody has built beside it.
func (s *soil) whyNotAlone(cell geom.Cell) noDig {
	for _, side := range touching {
		if beside := cell.Add(side); !s.isByNature(s.At(beside)) && !s.hasLaid(s.View, beside) &&
			!(s.stands[beside] && kindOf(s.At(beside)) != "") {
			return noDig{why: "this is beside it and not from nature", at: cell.Add(side)}
		}
	}
	if s.hanging[cell] {
		return noDig{why: "something hangs on it", at: cell}
	}
	if s.home != nil && s.home.standsOn(cell) {
		return noDig{why: "the home of the bot stands on it", at: cell}
	}
	return s.whyUnsafe(cell)
}

// mayMine a block that the bot looks for.
func (s *soil) mayMine(cell geom.Cell) bool { return s.whyNotMine(cell).isAllowed() }

func (s *soil) whyNotMine(cell geom.Cell) noDig {
	switch state := s.At(cell); {
	case state == blocks.Unseen:
		return noDig{why: "it has not seen it", at: cell}
	case !s.has(state, isWanted):
		return noDig{why: "it does not give what the bot wants, or not with its tools", at: cell}
	}
	if s.isNight {
		for _, side := range touching { // where the bot would dig it from
			if beside := cell.Add(side); !s.At(beside).IsFull && !isUnderGround(s.View, beside) {
				return noDig{why: "it is night, and this is under the open sky", at: beside}
			}
		}
	}
	return s.whyNotAlone(cell)
}

// mayClear a block that is only in the way.
func (s *soil) mayClear(cell geom.Cell) bool { return s.whyNotClear(cell).isAllowed() }

func (s *soil) whyNotClear(cell geom.Cell) noDig {
	state := s.At(cell)
	if s.has(state, isDiggable) || s.has(state, isPlant) && len(state.Collision) == 0 || state.Name == "snow" {
		return s.whyNotAlone(cell)
	}
	return noDig{why: "the bot does not dig this away, or has no tool for it", at: cell}
}

// mayCutThrough what is before a block: leaves and grass.
func (s *soil) mayCutThrough(cell geom.Cell) bool {
	state := s.At(cell)
	return (isGrownLeaf(state) || s.has(state, isPlant) && len(state.Collision) == 0) && s.whyNotAlone(cell).isAllowed()
}

// isOpen is whether the bot could see the block from somewhere.
func (s *soil) isOpen(cell geom.Cell) bool {
	return slices.ContainsFunc(touching[:], func(side geom.Cell) bool {
		state := s.At(cell.Add(side))
		return !state.IsFull && state != blocks.Unknown && state != blocks.Unseen
	})
}

// whereItLands is what falls from the block, when that is gone. Not ok when it falls into something that flows or burns,
// or too deep.
func whereItLands(view *grid.View, cell geom.Cell) (at geom.Vec, ok bool) {
	for depth := range mostItemFall {
		here := cell.Offset(0, -depth, 0)
		if state := view.At(here); state.FluidAmount > 0 || state.IsHarmful {
			return at, false
		}
		if state := view.At(here.Offset(0, -1, 0)); len(state.Collision) > 0 {
			return here.Vec().Offset(0.5, state.Height-1, 0.5), !state.IsHarmful
		}
	}
	return at, false
}

// closesAWay is whether somebody can get from one place to another over these blocks, and not any more when they are
// gone. It asks only about the cells beside them, whoever has made the way and whether the bot has ever gone there. As
// it is asked before each block, there is always a way back from where the bot digs.
func closesAWay(view *grid.View, gone []geom.Cell) bool {
	return closesIn(view, (&soil{View: view}).without(gone...), gone)
}

// closesIn the world after a change, over these blocks.
func closesIn(view, changed *grid.View, over []geom.Cell) bool {
	before, after := path.NewSpace(view), path.NewSpace(changed)
	for _, block := range over {
		for up := range 2 { // a low block, such as mud, is in the cell itself
			over := before.At(block.Offset(0, up, 0))
			if !over.IsReachable() {
				continue
			}
			if now := after.At(over.Cell); now.IsReachable() && now.FloorY == over.FloorY {
				continue
			}
			ends, starts := map[geom.Cell]bool{}, []geom.Cell{}
			for dx := -1; dx <= 1; dx++ {
				for dz := -1; dz <= 1; dz++ {
					for dy := -path.MaxFall; dy <= path.MaxFall; dy++ {
						beside := before.At(over.Cell.Offset(dx, dy, dz))
						if beside.Cell == over.Cell || !beside.IsReachable() {
							continue
						}
						if before.CanGo(over, beside) {
							ends[beside.Cell] = true
						}
						if before.CanGo(beside, over) {
							starts = append(starts, beside.Cell)
						}
					}
				}
			}
			good := map[geom.Cell]bool{} // from where all ends can be reached
			for _, start := range starts {
				if !reachesAll(after, start, ends, good, mostDetour) {
					return true
				}
				good[start] = true
			}
		}
	}
	return false
}

// reachesAll is whether there is a way to all ends, soon found: they are near.
func reachesAll(space *path.Space, start geom.Cell, ends, good map[geom.Cell]bool, most int) bool {
	missing := len(ends)
	seen, waiting := map[geom.Cell]bool{start: true}, []geom.Cell{start}
	if ends[start] {
		missing--
	}
	for missing > 0 && len(waiting) > 0 && len(seen) < most {
		cell := waiting[0]
		waiting = waiting[1:]
		if good[cell] {
			return true
		}
		for _, to := range space.Next(space.At(cell)) {
			if !seen[to.Cell] {
				seen[to.Cell] = true
				waiting = append(waiting, to.Cell)
				if ends[to.Cell] {
					missing--
				}
			}
		}
	}
	return missing == 0
}
