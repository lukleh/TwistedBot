package skills

import (
	"slices"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// saplings are the cells where they stand.
func (y *homestead) saplings(name string) (out []geom.Cell) {
	for x := -40; x <= 40; x++ {
		for z := -40; z <= 40; z++ {
			for up := -3; up <= 8; up++ {
				if cell := (geom.Cell{X: x, Y: up, Z: z}); y.Grid.At(cell).Name == name {
					out = append(out, cell)
				}
			}
		}
	}
	return out
}

func apart(a, b geom.Cell) int { return max(abs(a.X-b.X), abs(a.Z-b.Z)) }

func TestPlantsTreesAroundItsHome(t *testing.T) {
	y := onField(t, grassland(), map[string]int{"oak_sapling": 5})
	water := y.pond()
	fence := y.home.Entrance.Offset(-9, 0, 2)
	testworld.Put(y.Grid, fence, "oak_fence")
	if got := y.plan("trees"); !slices.Equal(got, []string{"plant trees"}) {
		t.Fatal(got)
	}
	if outcome := y.does(plantTrees); outcome.Reason != "" {
		t.Fatal(outcome)
	}
	planted := y.saplings("oak_sapling")
	y.wants("planted", len(planted), 5)
	y.wants("left", y.held("oak_sapling"), 0)
	for i, cell := range planted {
		for _, other := range planted[:i] {
			if apart(cell, other) < 5 {
				t.Error("too near to each other", cell, other)
			}
		}
		for dx := -2; dx <= 2; dx++ { // where its leaves come
			for dz := -2; dz <= 2; dz++ {
				if y.home.isPartOf(cell.Offset(dx, 0, dz)) {
					t.Error("at its home", cell)
				}
			}
		}
		if apart(cell, water) <= wetted+2 || apart(cell, fence) <= 2 {
			t.Error("in the way of the field or of a fence", cell)
		}
	}
	if got := y.plan("trees"); len(got) > 0 {
		t.Error("it has no more", got)
	}
}

func TestDoesNotPlantForEver(t *testing.T) {
	y := onField(t, grassland(), map[string]int{"birch_sapling": 64})
	strange := y.home.Entrance.Offset(0, 0, 14)
	testworld.Put(y.Grid, strange, "birch_sapling")
	y.does(plantTrees)
	y.wants("with the one of a player", len(y.saplings("birch_sapling")), enoughTrees)
	if got := y.plan("trees"); len(got) > 0 {
		t.Error(got)
	}
	// One has grown and is cut. That place is as good as before.
	gone := y.saplings("birch_sapling")[0]
	if gone == strange {
		gone = y.saplings("birch_sapling")[1]
	}
	testworld.Put(y.Grid, gone, "birch_log[axis=y]")
	testworld.Put(y.Grid, gone.Offset(0, 1, 0), grownLeaves("birch"))
	bot.State[grove](y.Bot).looked = 0
	y.wants("one has grown", factsOf(y.Bot).trees.count, 0)
	testworld.Put(y.Grid, gone, "air")
	bot.State[grove](y.Bot).looked = 0
	y.wants("one is cut", factsOf(y.Bot).trees.count, 1)
	y.Body.Position = middle(geom.Cell{X: 75, Y: 1, Z: 75})
	if got := y.plan("trees"); len(got) > 0 {
		t.Error("from far away", got)
	}
}

// Dark oaks grow only as four.
func TestPlantsFourOrNone(t *testing.T) {
	y := onField(t, grassland(), map[string]int{"dark_oak_sapling": 3})
	if got := y.plan("trees"); len(got) > 0 {
		t.Error(got)
	}
	y.gets("dark_oak_sapling")
	if outcome := y.does(plantTrees); outcome.Reason != "" {
		t.Fatal(outcome)
	}
	planted := y.saplings("dark_oak_sapling")
	y.wants("planted", len(planted), 4)
	for _, cell := range planted {
		if apart(cell, planted[0]) > 1 || cell.Y != planted[0].Y {
			t.Error("not together", planted)
		}
	}
	// It was called away after the first two.
	for _, cell := range planted[2:] {
		testworld.Put(y.Grid, cell, "air")
	}
	y.gets("dark_oak_sapling")
	y.wants("with one more", factsOf(y.Bot).trees.count, 0)
	y.gets("dark_oak_sapling")
	y.does(plantTrees)
	if again := y.saplings("dark_oak_sapling"); !slices.Equal(again, planted) {
		t.Error(again, planted)
	}
}

func TestWhereNoTreeCanGrow(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*grid.Grid)
		can    bool
	}{
		"open grass":     {func(*grid.Grid) {}, true},
		"under a roof":   {func(g *grid.Grid) { fill(g, -60, 9, -60, 60, 9, 60, "stone") }, false},
		"on stone":       {func(g *grid.Grid) { fill(g, -60, 0, -60, 60, 0, 60, "stone") }, false},
		"on a farm":      {func(g *grid.Grid) { fill(g, -60, 0, -60, 60, 0, 60, "farmland") }, false},
		"between fences": {func(g *grid.Grid) { eachFence(g, 6) }, false},
	} {
		y := onField(t, grassland(), map[string]int{"oak_sapling": 5})
		kept := map[geom.Cell]string{}
		for x := -8; x <= 8; x++ { // the home stays
			for z := -8; z <= 8; z++ {
				for up := -1; up <= 6; up++ {
					if cell := y.home.Entrance.Offset(x, up, z); y.home.isPartOf(cell) {
						kept[cell] = y.Grid.At(cell).String()
					}
				}
			}
		}
		c.change(y.Grid)
		for cell, state := range kept {
			testworld.Put(y.Grid, cell, state)
		}
		if _, ok := homeOf(y.Bot); !ok {
			t.Fatal(name, "no home")
		}
		y.wants(name, factsOf(y.Bot).trees.count > 0, c.can)
	}
}

func eachFence(g *grid.Grid, every int) {
	for x := -60; x <= 60; x += every {
		for z := -60; z <= 60; z += every {
			testworld.Put(g, geom.Cell{X: x, Y: 1, Z: z}, "oak_fence")
		}
	}
}

// What has grown of its sapling is its tree, with all branches, also when it was started again in between.
func TestKnowsItsOwnTreesAfterARestart(t *testing.T) {
	y := onField(t, grassland(), map[string]int{"oak_sapling": 1})
	y.does(plantTrees)
	cell := y.saplings("oak_sapling")[0]
	text, err := placesOf(y.Bot).toJSON()
	if err != nil {
		t.Fatal(err)
	}
	again := &places{}
	if err := again.fromJSON(text); err != nil {
		t.Fatal(err)
	}
	*placesOf(y.Bot) = places{made: again.made}
	logs := logStates(y.Bot, "oak_log")
	branches := func(at geom.Cell) { // as a big oak has them, with leaves only at the ends
		testworld.Fill(y.Grid, at.Offset(-4, 7, -1), at.Offset(-4, 8, 1), grownLeaves("oak"))
		testworld.Fill(y.Grid, at, at.Offset(0, 7, 0), "oak_log[axis=y]")
		testworld.Fill(y.Grid, at.Offset(-4, 6, 0), at.Offset(-1, 6, 0), "oak_log[axis=x]")
		testworld.Put(y.Grid, at.Offset(0, 8, 0), grownLeaves("oak"))
	}
	branches(cell)
	grown := grownHere(y.Bot, logs)
	if len(grown) != 1 || len(grown[0].logs) != 12 {
		t.Fatal(grown)
	}
	testworld.Fill(y.Grid, cell.Offset(1, 0, 1), cell.Offset(3, 2, 1), "oak_log[axis=y]")
	if grown := grownHere(y.Bot, logs); len(grown) > 0 {
		t.Error("somebody has built a wall at it", grown)
	}
}

func lonely(t *testing.T, world *grid.Grid, run func(*yard, *bot.Job)) (*yard, *routine.Failed) {
	y := newYard(t, world, home0, at(60.5, 1, 60.5))
	var failed *routine.Failed
	isDone := false
	y.alone(func(j *bot.Job) { failed = routine.Try(func() { run(y, j) }); isDone = true })
	y.until(func() bool { return isDone }, 3000)
	return y, failed
}

// The bot takes what lies near on its way from tree to tree, and not what is behind a wall, far away or up in a tree.
func TestTakesTheSaplingsThatAreNear(t *testing.T) {
	world := testworld.Flat()
	growTree(world, 5, 5, 4, "oak")
	box(world, 7, 1, -2, 7, 4, 13, "stone")
	sapling := protocol.Stack{Item: protocol.ItemNamed("oak_sapling"), Count: 1}
	places := []geom.Vec{at(3.5, 1, 6.5), at(8.7, 1, 5.5), at(5.5, 1, 30.5), at(5.5, 6, 5.5)}
	y, failed := lonely(t, world, func(y *yard, j *bot.Job) {
		for _, place := range places {
			y.drop(sapling, place, 0)
		}
		collect(j, logsWanted(j.Bot, "logs"), 4, mustSource(j.Bot))
		takeSaplings(j)
	})
	if failed != nil || y.held("oak_log") != 4 || y.held("oak_sapling") != 1 {
		t.Error(failed, y.held("oak_log"), y.held("oak_sapling"))
	}
}

func mustSource(b *bot.Bot) source {
	_, from, _ := sourceOf(b, "logs")
	return from
}

// A tree can be a part of its home. It does not cut its way out through that.
func TestDigsNoWayThroughTheTreeInItsWall(t *testing.T) {
	world := testworld.Flat()
	mine := home{Dimension: "overworld", Entrance: geom.Cell{X: 7, Y: 1, Z: 9}, Inwards: geom.Cell{Z: -1}}
	growTree(world, 5, 7, 5, "oak")
	y := newYard(t, world, home0, boss0)
	log := geom.Cell{X: 5, Y: 1, Z: 7}
	rememberTrees(y.Bot, []grownTree{{[]geom.Cell{log}, []int{world.At(log).ID}}})
	if !newDigger(y.Bot, tradeOf(y.Bot)).canCut(&y.Grid.View, log) {
		t.Fatal("a tree somewhere")
	}
	placesOf(y.Bot).home = &mine
	if newDigger(y.Bot, tradeOf(y.Bot)).canCut(&y.Grid.View, log) {
		t.Error("the wall of its home")
	}
}
