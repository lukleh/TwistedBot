package skills

import (
	"context"
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// sizes of the trees that the bot sees, in order.
func (y *yard) sizes() (out []int) {
	for _, t := range findTrees(context.Background(), &y.Grid.View, logStates(y.Bot, "logs"), logStates(y.Bot, "logs"), knownLogs(y.Bot)) {
		out = append(out, len(t.logs))
	}
	slices.Sort(out)
	return out
}

// Scenes from real forests and from what players build. The number of logs of each thing that is a tree.
func TestWhatIsATree(t *testing.T) {
	grown := grownLeaves
	for name, scene := range map[string]struct {
		build func(*grid.Grid)
		want  []int
	}{
		"two trees, a wall, and a post with leaves that somebody has placed": {func(g *grid.Grid) {
			growTree(g, 5, 5, 5, "oak")
			growTree(g, -9, 7, 7, "birch")
			box(g, -20, 1, -20, -15, 3, -20, "oak_log[axis=y]")
			box(g, 10, 1, -10, 10, 4, -10, "oak_log[axis=y]")
			box(g, 10, 5, -10, 10, 5, -10, "oak_leaves[distance=1,persistent=true]")
		}, []int{5, 7}},
		"a beam with posts that touches a tree": {func(g *grid.Grid) {
			box(g, 2, 3, 0, 8, 3, 0, "oak_log[axis=x]")
			box(g, 2, 1, 0, 2, 2, 0, "oak_log[axis=y]")
			growTree(g, 9, 0, 5, "oak")
			growTree(g, -8, 8, 5, "oak")
		}, []int{5}},
		"a beam in the air at a tree": {func(g *grid.Grid) {
			box(g, 5, 3, 0, 8, 3, 0, "oak_log[axis=x]")
			growTree(g, 9, 0, 5, "oak")
		}, nil},
		"trunks of two by two": {func(g *grid.Grid) {
			for _, at := range [][2]int{{5, 5}, {8, 7}} {
				box(g, at[0]-1, 6, at[1]-1, at[0]+2, 7, at[1]+2, grown("dark_oak"))
				box(g, at[0], 1, at[1], at[0]+1, 5, at[1]+1, "dark_oak_log[axis=y]")
			}
		}, []int{20, 20}},
		"the same, joined": {func(g *grid.Grid) {
			for _, at := range [][2]int{{5, 5}, {8, 7}} {
				box(g, at[0]-1, 6, at[1]-1, at[0]+2, 7, at[1]+2, grown("dark_oak"))
				box(g, at[0], 1, at[1], at[0]+1, 5, at[1]+1, "dark_oak_log[axis=y]")
			}
			box(g, 7, 4, 6, 7, 5, 6, "dark_oak_log[axis=y]") // a branch
		}, []int{42}},
		"trees that touch each other": {func(g *grid.Grid) {
			growTree(g, 5, 5, 5, "oak")
			growTree(g, 6, 6, 4, "oak")
			box(g, 5, 1, 5, 5, 5, 5, "oak_log[axis=y]")
		}, []int{9}},
		"a floor of logs between two trees": {func(g *grid.Grid) {
			growTree(g, 5, 5, 6, "birch")
			growTree(g, 11, 5, 6, "birch")
			box(g, 6, 5, 4, 10, 5, 6, "birch_log[axis=x]")
		}, nil},
		"a bridge between two trees": {func(g *grid.Grid) {
			growTree(g, 5, 5, 5, "oak")
			growTree(g, 11, 5, 5, "oak")
			box(g, 6, 4, 5, 10, 4, 5, "oak_log[axis=x]")
		}, nil},
		"trees that touch a post": {func(g *grid.Grid) {
			growTree(g, 5, 5, 5, "oak")
			growTree(g, 6, 6, 4, "oak")
			box(g, 7, 1, 7, 7, 3, 7, "oak_log[axis=y]")
			box(g, 7, 4, 7, 7, 4, 7, "oak_planks")
		}, nil},
		"rafters of another wood on a tree": {func(g *grid.Grid) {
			growTree(g, 4, 5, 6, "birch")
			for i := range 7 {
				box(g, 5+i, 2+i, 5, 5+i, 2+i, 5, "oak_log[axis=x]")
			}
		}, nil},
		"a wall with bark on all sides at a tree": {func(g *grid.Grid) {
			growTree(g, 6, 0, 5, "oak")
			box(g, 7, 1, -4, 7, 3, 4, "oak_wood[axis=y]")
		}, nil},
		"a stripped trunk under leaves": {func(g *grid.Grid) {
			growTree(g, 5, 5, 5, "oak")
			box(g, 5, 1, 5, 5, 5, 5, "stripped_oak_log[axis=y]")
		}, nil},
		"a wall under the leaves of another tree": {func(g *grid.Grid) {
			box(g, 4, 1, 0, 5, 2, 0, "birch_log[axis=y]")
			box(g, 5, 3, 0, 9, 4, 2, grown("oak"))
		}, nil},
		"a wall of jungle wood under the leaves of an oak": {func(g *grid.Grid) {
			box(g, 4, 1, 0, 5, 7, 0, "jungle_log[axis=y]")
			box(g, 5, 8, 0, 9, 9, 2, grown("oak"))
		}, nil},
		"a bush in the jungle and azaleas": {func(g *grid.Grid) {
			for i, kind := range []string{"oak", "azalea", "flowering_azalea"} {
				box(g, 4+8*i, 2, 4, 6+8*i, 4, 6, grown(kind))
				if i == 0 {
					box(g, 5, 1, 5, 5, 1, 5, "jungle_log[axis=y]")
				} else {
					box(g, 5+8*i, 1, 5, 5+8*i, 3, 5, "oak_log[axis=y]")
				}
			}
		}, []int{1, 3, 3}},
		"a bent trunk, as acacias have": {func(g *grid.Grid) {
			box(g, 5, 1, 5, 5, 4, 5, "acacia_log[axis=y]")
			box(g, 6, 5, 5, 6, 6, 5, "acacia_log[axis=y]")
			box(g, 4, 7, 3, 8, 7, 7, grown("acacia"))
		}, []int{6}},
		"a trunk that lies": {func(g *grid.Grid) {
			box(g, 4, 1, 5, 8, 1, 5, "oak_log[axis=x]")
			box(g, 4, 2, 5, 8, 2, 5, grown("oak"))
		}, nil},
	} {
		world := testworld.Flat()
		scene.build(world)
		y := newYard(t, world, home0, boss0)
		if got := y.sizes(); !slices.Equal(got, scene.want) {
			t.Errorf("%s: %v instead of %v", name, got, scene.want)
		}
	}
}

// Only a part of the wall is in the chunks that the bot has.
func TestWallThatGoesOnWhereTheBotDoesNotSee(t *testing.T) {
	world := testworld.Flat()
	growTree(world, 14, 8, 5, "oak")
	box(world, 15, 1, 8, 25, 3, 8, "oak_log[axis=y]")
	for x := 1; x < 2; x++ {
		for z := -2; z < 2; z++ {
			world.Unload(grid.Column{X: x, Z: z})
		}
	}
	if got := newYard(t, world, home0, boss0).sizes(); got != nil {
		t.Error(got)
	}
}

// The rest of a tree is still one when its bottom and its leaves have gone, but not when somebody has built it again.
func TestRestOfATree(t *testing.T) {
	world := testworld.Flat()
	growTree(world, 5, 5, 6, "oak")
	y := newYard(t, world, home0, boss0)
	all := logStates(y.Bot, "logs")
	rememberTrees(y.Bot, findTrees(context.Background(), &y.Grid.View, all, all, nil))
	box(world, 4, 5, 4, 6, 7, 6, "air")
	box(world, 5, 1, 5, 5, 2, 5, "air")
	if got := y.sizes(); !slices.Equal(got, []int{2}) {
		t.Error("of the known one", got)
	}
	box(world, 5, 3, 5, 5, 3, 5, "air")
	box(world, 5, 3, 5, 5, 3, 5, "oak_log[axis=y]")
	if got := y.sizes(); got != nil {
		t.Error("built again", got)
	}
}

func TestWhatIsHeld(t *testing.T) {
	cell := geom.Cell{X: 5, Y: 3}
	for _, c := range []struct {
		block   string
		x, y    int
		isHeld  bool
		comment string
	}{
		{"oak_wall_sign", 1, 0, true, ""}, {"ladder", 1, 0, true, ""}, {"wall_torch", 1, 0, true, ""}, {"lever", 1, 0, true, ""},
		{"stone_button", 1, 0, true, ""}, {"tripwire_hook", 1, 0, true, ""}, {"lantern", 1, 0, false, "it stands on something else"},
		{"torch", 1, 0, false, ""}, {"cocoa", 1, 0, false, "it has grown there"}, {"vine", 1, 0, false, ""},
		{"torch", 0, 1, true, ""}, {"oak_sign", 0, 1, true, ""}, {"rail", 0, 1, true, ""}, {"snow", 0, 1, false, ""},
		{"moss_carpet", 0, 1, false, ""}, {"lantern", 0, -1, true, ""}, {"oak_hanging_sign", 0, -1, true, ""},
		{"torch", 0, -1, false, ""}, {"iron_chain", 0, -1, true, ""}, {"lava", 1, 0, true, ""}, {"lava", 0, 1, true, ""},
	} {
		world := testworld.Flat()
		testworld.Put(world, cell, "oak_log[axis=x]")
		testworld.Put(world, cell.Offset(c.x, c.y, 0), c.block)
		if got := holdsSomething(newYard(t, world, home0, boss0).Bot, cell); got != c.isHeld {
			t.Errorf("%s at %d %d: %v %s", c.block, c.x, c.y, got, c.comment)
		}
	}
}

// What somebody has built of logs at trees stays, also at one that has grown of a sapling of the bot. It had cut the wall on
// the higher ground and the floor below the leaves, and the one between two trees.
func TestLeavesWhatIsBuiltAtTrees(t *testing.T) {
	for name, c := range map[string]struct {
		build func(*grid.Grid)
		built int
	}{
		"a wall on ground that is one higher": {func(g *grid.Grid) {
			box(g, 6, 1, 2, 6, 1, 8, "dirt")
			box(g, 6, 2, 2, 6, 4, 8, "oak_log[axis=y]")
		}, 21},
		"a floor below the leaves": {func(g *grid.Grid) { box(g, 6, 3, 4, 10, 3, 6, "oak_log[axis=x]") }, 15},
		"a floor from tree to tree": {func(g *grid.Grid) {
			growTree(g, 11, 5, 6, "oak")
			box(g, 6, 5, 4, 10, 5, 6, "oak_log[axis=x]")
		}, 15 + 6},
	} {
		world := testworld.Flat()
		growTree(world, 5, -9, 5, "birch") // another one, for the logs
		y := newYard(t, world, home0, boss0)
		own := geom.Cell{X: 5, Y: 1, Z: 5}
		testworld.Put(world, own, "oak_sapling")
		placesOf(y.Bot).hasMade(y.Bot, own)
		growTree(world, 5, 5, 6, "oak")
		c.build(world)
		y.orders("bring 20 logs", 20000)
		if got := count(world, "oak_log"); got != c.built+6 || count(world, "birch_log") != 0 {
			t.Errorf("%s: %d logs are left of %d, and %d of the birch", name, got, c.built+6, count(world, "birch_log"))
		}
	}
}

// The server says the block where a frame or the middle of a painting is, and the number of the side where it looks.
func TestWhatHangs(t *testing.T) {
	for _, c := range []struct {
		name    string
		x, y, z float64
		looks   int
		isHeld  bool
	}{
		{"item_frame", 6, 2, 0, 5, true}, {"item_frame", 6, 2, 0, 3, false}, {"item_frame", 4, 2, 0, 4, true},
		{"glow_item_frame", 5, 2, -1, 2, true}, {"glow_item_frame", 5, 2, 1, 3, true}, {"item_frame", 5, 3, 0, 1, true},
		{"item_frame", 5, 1, 0, 0, true}, {"item_frame", 6, 3, 0, 5, false}, {"painting", 6, 4, 2, 5, true},
		{"painting", 6, 5, 0, 5, false}, {"painting", 6, 2, 0, 3, false}, {"cow", 6, 2, 0, 5, false},
	} {
		world := testworld.Flat()
		growTree(world, 5, 0, 5, "oak")
		y := newYard(t, world, home0, boss0)
		y.Apply(protocol.AddEntity{Entity: 900, Type: entityNumber(c.name), Position: at(c.x, c.y, c.z), Extra: c.looks})
		if got := holdsSomething(y.Bot, geom.Cell{X: 5, Y: 2}); got != c.isHeld {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

func TestRoom(t *testing.T) {
	item := protocol.ItemNamed
	y := newYard(t, testworld.Flat(), home0, boss0)
	set := func(stacks ...protocol.Stack) {
		y.fills()
		copy(y.slots[bot.MainSlot:], stacks)
		y.tick()
	}
	logs := func(name string, count int) protocol.Stack { return protocol.Stack{Item: item(name), Count: count} }
	has := func(name string, lying map[string]int) bool { return hasRoomFor(y.Bot, item(name), lying) }
	set(protocol.Stack{}, logs("spruce_log", 60))
	for _, c := range []struct {
		lying map[string]int
		want  bool
	}{
		{nil, true}, {map[string]int{"birch_log": 1}, false}, {map[string]int{"spruce_log": 4}, true},
		{map[string]int{"spruce_log": 5}, false}, {map[string]int{"oak_log": 1}, false}, // of a new stack only the first one
	} {
		if has("oak_log", c.lying) != c.want {
			t.Error(c)
		}
	}
	set(protocol.Stack{}, protocol.Stack{})
	if has("oak_log", map[string]int{"birch_log": 70}) || !has("oak_log", map[string]int{"birch_log": 64}) {
		t.Error("two slots")
	}
	named := protocol.Stack{Item: item("oak_log").With("custom_name", []byte{8, 0, 1, 'x'}), Count: 1}
	set(named)
	if w := logsWanted(y.Bot, "logs"); w.hasRoom(y.Bot) || has("oak_log", nil) || !hasRoomFor(y.Bot, named.Item, map[string]int{"oak_log": 64}) {
		t.Error("what has a name is a stack of its own")
	}
}

// It had built its home beside an oak, whose trunk was a piece of the wall and whose leaves were a piece of the roof. When
// it wanted logs it cut the oak, and had no whole home any more.
func TestLeavesTheTreeOfItsHome(t *testing.T) {
	mine := home{Dimension: "overworld", Entrance: geom.Cell{X: 7, Y: 1, Z: 9}, Inwards: geom.Cell{Z: -1}}
	for _, c := range []struct {
		name    string
		x       int  // of the oak, the wall is at 5
		reaches bool // its leaves come over the house
		grown   int  // blocks of the house that are of the oak
		cuts    bool
	}{
		{"its trunk is in the wall", 5, false, 2, false},
		{"its leaves are in the roof", 4, true, 1, false},
		{"it stands beside the house", 4, false, 0, true},
	} {
		world := testworld.Flat()
		growTree(world, 5, -9, 5, "birch") // another one, for the logs
		growTree(world, c.x, 7, 5, "oak")
		if c.reaches {
			box(world, c.x+1, 3, 7, c.x+2, 3, 7, grownLeaves("oak"))
		}
		y := newYard(t, world, home0, boss0)
		grown := 0
		for _, p := range homePlan(mine).parts {
			if name := world.At(p.cell).Name; name == "oak_log" || name == "oak_leaves" {
				grown++
			} else if p.of == homeStuff {
				testworld.Put(world, p.cell, "cobblestone")
			}
		}
		if grown != c.grown {
			t.Fatalf("%s: %d blocks of the house have grown", c.name, grown)
		}
		placesOf(y.Bot).home = &mine
		y.wants(y.orders("bring 3 logs", 20000), "")
		kind := world.At(geom.Cell{X: 5, Y: 1, Z: -9}).Name
		if cutsIt := count(world, "oak_log") < 5; cutsIt != c.cuts || cutsIt != (kind == "birch_log" && count(world, "birch_log") == 5) {
			t.Errorf("%s: it cuts the oak %v, wants %v; %v", c.name, cutsIt, c.cuts, y)
		}
	}
}
