package skills

import (
	"math"
	"testing"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// walker in survival on open ground, with something beside its way or nothing.
func walker(t *testing.T, name string) (g *game, lies geom.Vec) {
	g = start(t, testworld.Flat(), ground(testworld.Flat(), 1, 1))
	g.Status.GameMode, g.Status.IsKnown, g.Status.Health, g.Status.Food = bot.Survival, true, 20, 20
	lies = g.Body.Position.Offset(10, 0, 0.5)
	switch name {
	case "":
	case "litter":
		litterOf(g.Bot).add(g.Bot, lies)
	default:
		g.Apply(protocol.AddEntity{Entity: 20, Type: gamedata.EntityIDs[name], Position: lies})
	}
	return g, lies
}

// The search goes around what costs something. The bot cut the corner and went right over it.
func TestTakesNoShortCutOverWhatTheSearchAvoids(t *testing.T) {
	aside := func(a, b geom.Vec) float64 { return max(math.Abs(a.X-b.X), math.Abs(a.Z-b.Z)) }
	for _, name := range []string{"", "litter", "creeper", "zombie"} {
		for _, z := range []int{-6, -3, 0, 2, 5} {
			g, lies := walker(t, name)
			to := standsOn(g.Bot).cell.Offset(20, 0, z)
			searched, walked, ticks := math.Inf(1), math.Inf(1), 0
			g.Jobs.Give(bot.Order{Skill: "test", Title: "test", Run: func(j *bot.Job) {
				way := Search(j, path.Query{Start: standsOn(g.Bot).cell, Goals: []geom.Cell{to}}).Way
				before := middle(way[0])
				for _, cell := range way {
					for part := range 5 {
						searched = min(searched, aside(before.Add(middle(cell).Sub(before).Mul(float64(part)/4)), lies))
					}
					before = middle(cell)
				}
				(&Trip{Goals: []geom.Cell{to}}).Go(j)
			}})
			for range 5000 {
				position := g.Body.Position
				g.Tick()
				walked = min(walked, aside(g.Body.Position, lies))
				if g.Body.Position != position {
					ticks++
				}
			}
			g.wantsAt(to)
			if name != "" && walked < searched-0.4 {
				t.Errorf("%s, to %d: %.2f blocks beside it, and the search had %.2f", name, z, walked, searched)
			}
			if fastest := 20 / 4.317 * 20; name == "" && float64(ticks) > math.Hypot(1, float64(z)/20)*fastest*1.1+15 {
				t.Errorf("to %d: %d ticks without anything beside the way", z, ticks)
			}
		}
	}
}

func BenchmarkWalksStraight(b *testing.B) {
	for _, name := range []string{"nothing", "mobs"} {
		b.Run(name, func(b *testing.B) {
			t := &testing.T{}
			g, _ := walker(t, "")
			if name == "mobs" {
				for i := range 8 {
					g.Apply(protocol.AddEntity{Entity: 20 + i, Type: gamedata.EntityIDs["zombie"],
						Position: g.Body.Position.Offset(float64(3*i), 0, 9)})
				}
			}
			here := standsOn(g.Bot).cell
			ends := []geom.Cell{here.Offset(25, 0, 3), here}
			g.Jobs.Give(bot.Order{Skill: "test", Title: "test", Run: func(j *bot.Job) {
				for n := 0; ; n++ {
					(&Trip{Goals: ends[n%2 : n%2+1]}).Go(j)
				}
			}})
			moved := 0.0
			for b.Loop() {
				before := g.Body.Position
				g.Tick()
				moved += before.Distance(g.Body.Position)
			}
			b.ReportMetric(moved/float64(b.N), "blocks/op")
		})
	}
}
