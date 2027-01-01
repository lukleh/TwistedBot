package skills

import (
	"cmp"
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/geom"
)

// The server shows only what is near, so no search finds a long way. The bot remembers points of the ways that it has
// walked and how they are connected. A long way goes from point to point, and only between those it searches, with what
// it sees then.

const (
	trailSpacing = 8  // blocks between two points
	samePoint    = 5  // blocks; a point so near stands for this place too
	teleported   = 20 // blocks since the last look; the bot has not walked there
	nearTrail    = 32 // blocks from a trail to where the bot is or wants to go
	besideTrail  = 4  // a block beside the trail counts as so many on it, because the ground there is not known
)

// trails are those of one dimension. The zero value has none.
type trails struct {
	points  []geom.Cell
	links   [][]int          // for each point the numbers of those to which it is linked
	squares map[[2]int][]int // numbers of the points by where they are, to find those near a place
	here    int              // number of the last point, plus one; 0 when what comes next is not reached from it on foot
	last    geom.Cell        // where the bot was when it looked
	perils  perils           // that a route rather goes around
}

func squareOf(c geom.Cell) [2]int {
	return [2]int{geom.Floor(float64(c.X) / trailSpacing), geom.Floor(float64(c.Z) / trailSpacing)}
}

func (t *trails) add(point geom.Cell) int {
	if t.squares == nil {
		t.squares = map[[2]int][]int{}
	}
	n := len(t.points)
	t.points, t.links = append(t.points, point), append(t.links, nil)
	t.squares[squareOf(point)] = append(t.squares[squareOf(point)], n)
	return n
}

func (t *trails) link(a, b int) {
	if a != b && !slices.Contains(t.links[a], b) {
		t.links[a], t.links[b] = append(t.links[a], b), append(t.links[b], a)
	}
}

// leave is for when the bot gets somewhere else than on foot.
func (t *trails) leave() { t.here = 0 }

// step: the bot stands there.
func (t *trails) step(cell geom.Cell) {
	if t.here > 0 && cell.Distance(t.last) > teleported {
		t.leave()
	}
	t.last = cell
	if t.here > 0 && cell.Distance(t.points[t.here-1]) < trailSpacing {
		return
	}
	n, ok := t.nearest(cell, samePoint)
	if !ok {
		n = t.add(cell)
	}
	if t.here > 0 {
		t.link(t.here-1, n)
	}
	t.here = n + 1
}

// near are the numbers of the points up to so many blocks away.
func (t *trails) near(cell geom.Cell, most float64) (out []int) {
	reach, middle := int(most/trailSpacing)+1, squareOf(cell)
	for dx := -reach; dx <= reach; dx++ {
		for dz := -reach; dz <= reach; dz++ {
			for _, n := range t.squares[[2]int{middle[0] + dx, middle[1] + dz}] {
				if t.points[n].Distance(cell) <= most {
					out = append(out, n)
				}
			}
		}
	}
	return out
}

func (t *trails) nearest(cell geom.Cell, most float64) (n int, ok bool) {
	near := t.near(cell, most)
	if len(near) == 0 {
		return 0, false
	}
	return slices.MinFunc(near, func(a, b int) int {
		return cmp.Compare(t.points[a].Distance(cell), t.points[b].Distance(cell))
	}), true
}

// forget: there is no way between the two any more.
func (t *trails) forget(a, b int) {
	t.links[a] = slices.DeleteFunc(t.links[a], func(n int) bool { return n == b })
	t.links[b] = slices.DeleteFunc(t.links[b], func(n int) bool { return n == a })
}

// closedEnds are points that the bot cannot get to from where it is, and those from which it cannot get to the goal.
type closedEnds struct{ first, last map[int]bool }

// route has the numbers of the points on the shortest known way, nil when there is none. Where the bot has died it counts
// as longer. It leaves the trail as near to
// the goal as it can.
func (t *trails) route(start, goal geom.Cell, closed closedEnds) []int {
	const nowhere = -1
	type visit struct{ point, before int }
	ends := map[int]float64{}
	for _, n := range t.near(goal, nearTrail) {
		if !closed.last[n] {
			ends[n] = besideTrail * t.points[n].Distance(goal)
		}
	}
	atGoal := len(t.points) // a point of its own
	cameFrom, waiting := map[int]int{}, cheapest[visit]{}
	for _, n := range t.near(start, nearTrail) {
		if !closed.first[n] {
			waiting.push(besideTrail*t.points[n].Distance(start), visit{n, nowhere})
		}
	}
	for {
		length, now, ok := waiting.pop()
		if !ok {
			return nil
		}
		if now.point == atGoal {
			var way []int
			for n := now.before; n != nowhere; n = cameFrom[n] {
				way = append(way, n)
			}
			slices.Reverse(way)
			return way
		}
		if _, isKnown := cameFrom[now.point]; isKnown {
			continue
		}
		cameFrom[now.point] = now.before
		if more, ok := ends[now.point]; ok {
			waiting.push(length+more, visit{atGoal, now.point})
		}
		for _, n := range t.links[now.point] {
			way := t.points[now.point].Distance(t.points[n])
			if t.perils.has(t.points[n]) {
				way *= 1 + costOfPeril
			}
			waiting.push(length+way, visit{n, now.point})
		}
	}
}

// lengthOf a route in blocks.
func (t *trails) lengthOf(route []int) (length float64) {
	for i := 1; i < len(route); i++ {
		length += t.points[route[i-1]].Distance(t.points[route[i]])
	}
	return math.Round(length)
}
