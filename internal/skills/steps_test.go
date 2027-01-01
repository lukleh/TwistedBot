package skills

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/routine"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// The search says between which cells the bot can go, from the shapes of the blocks alone. Here the body does it, with
// the keys that the bot presses and the physics of the official server, among blocks of all kinds.

const (
	stepWorlds  = 500 / slower
	leastSteps  = 40  // in a world, on average
	stepReach   = 3   // blocks from the origin, with something on them; the steps begin at most 1 from it
	filledPart  = 28  // of 100 cells
	mostMissed  = 1.8 // of 1000 steps. Lower it when the bot gets better at them, and do not raise it
	shownScenes = 5
)

// scene is a world as a list, so that it can be printed, and made again without some of its blocks.
type scene []placed

type placed struct {
	cell  geom.Cell
	state int
}

// randomScene has a few kinds of blocks, mixed. The same number gives the same one.
func randomScene(number int) (out scene) {
	r := rand.New(rand.NewPCG(7, uint64(number)))
	var palette []int
	for len(palette) < 1+number%4 {
		first := r.IntN(len(gamedata.Blocks)) // the kind first, some have a thousand states
		last := gamedata.StateCount
		if first+1 < len(gamedata.Blocks) {
			last = gamedata.Blocks[first+1].FirstState
		}
		id := gamedata.Blocks[first].FirstState + r.IntN(last-gamedata.Blocks[first].FirstState)
		if !blocks.Of(id).IsClosedDoor { // nobody opens it here
			palette = append(palette, id)
		}
	}
	for x := -stepReach; x <= stepReach; x++ {
		for z := -stepReach; z <= stepReach; z++ {
			for y := 1; y <= 3; y++ {
				if r.IntN(100) < filledPart {
					out = append(out, placed{geom.Cell{X: x, Y: y, Z: z}, palette[r.IntN(len(palette))]})
				}
			}
		}
	}
	return out
}

func (s scene) build() *grid.Grid {
	g := testworld.New(1, "stone")
	for _, b := range s {
		g.Change(b.cell, b.state)
	}
	return g
}

// String is what a test needs to make it again.
func (s scene) String() string {
	var out strings.Builder
	for _, b := range s {
		state := blocks.Of(b.state)
		var properties []string
		for _, p := range state.Block.Properties {
			properties = append(properties, p.Name+"="+state.Property(p.Name))
		}
		fmt.Fprintf(&out, "\ttestworld.Put(g, geom.Cell{X: %d, Y: %d, Z: %d}, %q)\n", b.cell.X, b.cell.Y, b.cell.Z,
			state.Name+"["+strings.Join(properties, ",")+"]")
	}
	return out.String()
}

// missed is a step that the search allows and the body does not make.
type missed struct {
	world    int
	from, to *path.Place
	end      geom.Vec
}

func (m missed) String() string {
	return fmt.Sprintf("world %d: from %v at height %v to %v at height %v the body gets to %v", m.world, m.from.Cell,
		m.from.FloorY, m.to.Cell, m.to.FloorY, m.end)
}

func (m missed) distance() float64 { return m.end.Distance(m.to.Middle()) }

// makes is whether the body gets from the middle of one place to the other, and where it is then.
func makes(view *grid.View, from, to *path.Place) (bool, geom.Vec) {
	body, isThere := physics.New(from.Middle()), false
	body.OnGround = from.CanStand
	s := stride{from: from.Cell, to: to.Cell}
	routine.Try(func() {
		for range mostStepTicks {
			keys, there, ok := s.keys(view, &body)
			if isThere = there; there || !ok {
				return
			}
			body.Tick(view, keys)
		}
	})
	return isThere, body.Position
}

// eachStep that the search allows in the middle of the world.
func eachStep(view *grid.View, do func(from, to *path.Place)) {
	space := path.NewSpace(view)
	for x := -1; x <= 1; x++ {
		for z := -1; z <= 1; z++ {
			for y := 1; y <= 4; y++ {
				if from := space.At(geom.Cell{X: x, Y: y, Z: z}); from.CanStand {
					for _, to := range space.Next(from) {
						if to.CanStand && (to.Cell.X != x || to.Cell.Z != z) {
							do(from, to)
						}
					}
				}
			}
		}
	}
}

// smallest leaves out all the blocks without which the step is missed too.
func (m missed) smallest() scene {
	s := randomScene(m.world)
	for i := 0; i < len(s); {
		without := slices.Delete(slices.Clone(s), i, i+1)
		view := &without.build().View
		space := path.NewSpace(view)
		from, to := space.At(m.from.Cell), space.At(m.to.Cell)
		if from.CanStand && to.CanStand && space.CanGo(from, to) {
			if isThere, _ := makes(view, from, to); !isThere {
				s, i = without, 0
				continue
			}
		}
		i++
	}
	return s
}

// TestBodyMakesTheStepsOfTheSearch counts the steps that the body does not make: over the gap between thin tops, such as
// two panes at an angle, up to a top that begins far from the edge of its cell, under a ceiling that cuts the jump, or down
// through water that takes too long. In other places the body makes steps of the same shape, so the search allows them.
func TestBodyMakesTheStepsOfTheSearch(t *testing.T) {
	type found struct {
		steps  int
		missed []missed
	}
	worlds := make([]found, stepWorlds)
	next := make(chan int)
	var working sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		working.Go(func() {
			for number := range next {
				view, here := &randomScene(number).build().View, &worlds[number]
				eachStep(view, func(from, to *path.Place) {
					here.steps++
					if isThere, end := makes(view, from, to); !isThere {
						here.missed = append(here.missed, missed{number, from, to, end})
					}
				})
			}
		})
	}
	for number := range worlds {
		next <- number
	}
	close(next)
	working.Wait()

	steps, all := 0, []missed(nil)
	for _, world := range worlds {
		steps, all = steps+world.steps, append(all, world.missed...)
	}
	if steps < leastSteps*stepWorlds {
		t.Errorf("%d steps, these worlds show nothing", steps)
	}
	share := 1000 * float64(len(all)) / float64(steps)
	t.Logf("the body misses %d of %d steps, %.2f of 1000", len(all), steps, share)
	if share > mostMissed {
		t.Errorf("more than %v of 1000", mostMissed)
	}
	if !t.Failed() && !testing.Verbose() {
		return
	}
	for _, m := range all {
		t.Log(m)
	}
	slices.SortStableFunc(all, func(a, b missed) int { return cmp.Compare(b.distance(), a.distance()) })
	shown := map[int]bool{}
	for _, m := range all {
		if shown[m.world] || len(shown) == shownScenes {
			continue
		}
		shown[m.world] = true
		t.Logf("one of the worst, %v, also with these blocks alone on testworld.New(1, \"stone\"):\n%v", m, m.smallest())
	}
}

// It died like this on 2027-01-01: it came from the leaves onto a vine with speed, waited to slide down, and drifted out.
func TestStaysInTheVineWhileItSlides(t *testing.T) {
	g := testworld.New(2, "stone")
	testworld.Fill(g, geom.Cell{Y: 2}, geom.Cell{Y: 13}, "vine[north=true]")
	testworld.Fill(g, geom.Cell{X: 1, Y: 2}, geom.Cell{X: 1, Y: 13}, "vine[east=true]")
	body := physics.New(geom.Vec{X: 0.5, Y: 13.77, Z: 0.76})
	body.Velocity = geom.Vec{Y: -0.225, Z: 0.107}
	s := stride{from: geom.Cell{Y: 13}, to: geom.Cell{X: 1, Y: 13}}
	for range mostStepTicks {
		keys, isThere, ok := s.keys(&g.View, &body)
		if isThere {
			return
		}
		if !ok || !body.OnLadder(&g.View) {
			break
		}
		body.Tick(&g.View, keys)
	}
	t.Errorf("it is at %v", body.Position)
}
