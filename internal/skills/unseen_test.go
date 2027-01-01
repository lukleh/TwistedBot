package skills

import (
	"math/rand/v2"
	"testing"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// Whatever is beside a block that the bot has not seen, no question about it is a bug.
func TestQuestionsAboutWhatIsNotSeen(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(3, 4))
	for range 150 {
		world := testworld.New(1, "stone")
		for x := -5; x <= 5; x++ {
			for z := -5; z <= 5; z++ {
				for y := 0; y <= 5; y++ {
					switch r.IntN(6) {
					case 0, 1:
						world.Change(cellAt(x, y, z), blocks.UnseenID)
					case 2:
						world.Change(cellAt(x, y, z), r.IntN(gamedata.StateCount))
					}
				}
			}
		}
		b := openQuarry(t, world, cellAt(0, 1, 0), "wooden_pickaxe").Bot
		view := &world.View
		s, d, space := soilOf(b, view, "cobblestone"), newDigger(b, tradeOf(b)), path.NewSpace(view)
		d.isAlone, d.hurts, d.layer = true, 5, layerOf(b, tradeOf(b))
		for x := -4; x <= 4; x++ {
			for z := -4; z <= 4; z++ {
				for y := 1; y <= 5; y++ {
					cell := cellAt(x, y, z)
					s.mayMine(cell)
					s.mayClear(cell)
					s.mayCutThrough(cell)
					s.isOpen(cell)
					whereItLands(view, cell)
					for _, step := range stepsFrom(space, cell, geom.Cell{X: 1}) {
						s.toDig(step)
					}
					space.Next(space.At(cell))
					space.Before(space.At(cell))
				}
			}
		}
		closesAWay(view, []geom.Cell{cellAt(0, 0, 0)})
		hands := d.hands(b, tradeOf(b))
		hands.Put, hands.MayPut, hands.Blocks = laidState, d.mayLay, 9
		for _, how := range []path.Return{path.Anyhow, path.ByEachStep} {
			for _, q := range []path.Query{{Out: 300}, {Goals: []geom.Cell{cellAt(3, 2, 3), cellAt(-4, 3, 1)}}} {
				q.Start, q.Return, q.Hands = cellAt(0, 1, 0), how, hands
				found := path.Find(t.Context(), view, q)
				path.Check(view, hands, found.Way, found.Work, 1, how)
			}
		}
	}
}
