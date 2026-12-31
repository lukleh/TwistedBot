package path

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/logbook"
)

// Why there is no way. Nothing of this decides anything: the rules are those of WhyNot and of the search, which give
// their reason here.

// Refusal is the rule by which the bot cannot be in a place or do a step.
type Refusal uint8

const (
	Allowed Refusal = iota
	NoFloor
	UnseenFloor
	Unseen
	Harmful
	NoRoom
	TooFar
	TooHigh
	TooDeep
	HarmfulCorner
	DoorFromAbove
	HarmfulAbove
	NoRoomToRise
	NoRoomToFall
	NoRoomBetween
	NothingToHold
	NotAmong
	Avoided
	NoWayBack
	Forbidden
)

func (r Refusal) String() string {
	return [...]string{"allowed", "nothing to stand on", "it has not seen what is below", "it has not seen what is there",
		"something harmful is there", "no room for the body",
		"not a neighbour", "too high to jump", "too deep to fall", "something harmful or unseen beside the diagonal",
		"a closed door, too far below the hand", "something harmful or unseen where the head gets", "no room to rise",
		"no room to fall", "no room between the two", "nothing to hold on to above", "not among the cells to use",
		"the bot has not got through there", "it could not take this step back",
		"the price forbids it"}[r]
}

const (
	mostGoals     = 3 // that are explained
	mostNearest   = 5
	mostRefused   = 30
	mostWritten   = 200 // cells of a way or goals in the log
	nearestBefore = 3   // reached cells from which it says why it does not go on

	cellsToExplain = 1000
)

// Explanation says why the search has not got to its goals.
type Explanation struct {
	Goals   []PlaceReport // those that are the nearest to the start
	Nearest []Reached     // where the bot can get to, the nearest to a goal first
	Refused []RefusedStep // steps to the goals and from the nearest cells towards them
}

// PlaceReport is what is in a cell and whether the bot could be there.
type PlaceReport struct {
	Cell              geom.Cell
	Head, Feet, Below string // the blocks
	Why               Refusal
}

type Reached struct {
	Cell           geom.Cell
	Cost, Distance float64 // to the nearest goal
}

type RefusedStep struct {
	Step
	Why               Refusal
	Detail            string // of the price that forbids it
	IsReached         bool   // whether the bot can get to where it begins
	Head, Feet, Below string // the blocks where it ends
}

func (e Explanation) String() string {
	var out strings.Builder
	for _, g := range e.Goals {
		fmt.Fprintf(&out, "goal %v: %v; head %s, feet %s, below %s\n", g.Cell, g.Why, g.Head, g.Feet, g.Below)
	}
	for _, r := range e.Nearest {
		fmt.Fprintf(&out, "gets to %v, %.1f from the goal, for %.1f\n", r.Cell, r.Distance, r.Cost)
	}
	for _, r := range e.Refused {
		reached := ""
		if !r.IsReached {
			reached = " (where the bot does not get to)"
		}
		fmt.Fprintf(&out, "not from %v%s to %v: %v; head %s, feet %s, below %s\n", r.From, reached, r.To, r.why(), r.Head, r.Feet, r.Below)
	}
	return out.String()
}

func (r RefusedStep) why() string {
	if r.Detail == "" {
		return r.Why.String()
	}
	return r.Why.String() + ": " + r.Detail
}

// ReportOf the cell, as the bot sees it.
func ReportOf(view *grid.View, c geom.Cell) PlaceReport { return reportOf(NewSpace(view), c) }

func reportOf(space *Space, c geom.Cell) PlaceReport {
	return PlaceReport{c, space.view.At(c.Offset(0, 1, 0)).String(), space.view.At(c).String(),
		space.view.At(c.Offset(0, -1, 0)).String(), space.At(c).Why}
}

// Explain why the search has not got to the goals.
func (r *Reach) Explain(goals []geom.Cell) (out Explanation) {
	if len(goals) == 0 {
		return out
	}
	if r.Len() == 0 { // the bot could be in none of the goals, so the search has not even begun
		q := r.search.query
		q.Goals, q.NeedsAll, q.MaxCells = nil, true, cellsToExplain
		around := newSearch(r.search.ctx, r.search.space.view, q)
		around.run()
		r = &Reach{search: around}
	}
	s := r.search
	near := slices.Clone(goals)
	slices.SortStableFunc(near, func(a, b geom.Cell) int {
		return cmp.Compare(a.Distance(s.query.Start), b.Distance(s.query.Start))
	})
	near = near[:min(len(near), mostGoals)]
	for _, goal := range near {
		out.Goals = append(out.Goals, reportOf(s.space, goal))
	}
	for place, cost := range r.All() {
		nearest := math.Inf(1)
		for _, goal := range near {
			nearest = min(nearest, place.Cell.Distance(goal))
		}
		if len(out.Nearest) == mostNearest && nearest >= out.Nearest[mostNearest-1].Distance {
			continue
		}
		at, _ := slices.BinarySearchFunc(out.Nearest, nearest, func(r Reached, distance float64) int {
			if r.Distance <= distance {
				return -1
			}
			return 1
		})
		out.Nearest = slices.Insert(out.Nearest, at, Reached{place.Cell, cost, nearest})
		out.Nearest = out.Nearest[:min(len(out.Nearest), mostNearest)]
	}
	known := map[Step]bool{}
	add := func(from, to *Place) {
		step := Step{from.Cell, to.Cell}
		if why := s.whyNot(from, to); why != Allowed && !known[step] && len(out.Refused) < mostRefused {
			known[step] = true
			at := reportOf(s.space, to.Cell)
			refused := RefusedStep{Step: step, Why: why, IsReached: r.Has(from.Cell), Head: at.Head, Feet: at.Feet, Below: at.Below}
			if why == Forbidden && s.query.Forbids != nil {
				refused.Detail = s.query.Forbids(from, to)
			}
			out.Refused = append(out.Refused, refused)
		}
	}
	for _, reached := range out.Nearest[:min(len(out.Nearest), nearestBefore)] { // on from there
		from := s.space.At(reached.Cell)
		for _, side := range sides {
			for _, y := range [...]int{0, 1, -1} {
				to := reached.Cell.Offset(side[0], y, side[1])
				if slices.ContainsFunc(near, func(goal geom.Cell) bool { return to.Distance(goal) < reached.Distance }) && !r.Has(to) {
					add(from, s.space.At(to))
				}
			}
		}
	}
	for _, goal := range near { // into the goal, when the bot could be there
		to := s.space.At(goal)
		if !to.IsReachable() {
			continue
		}
		for _, side := range sides {
			for y := -highestStep; y <= MaxFall; y++ {
				if from := s.space.reachable(goal.Offset(side[0], y, side[1])); from != nil {
					add(from, to)
				}
			}
		}
	}
	return out
}

// whyNot also asks for what this query forbids.
func (s *search) whyNot(from, to *Place) Refusal {
	if why := s.space.WhyNot(from, to); why != Allowed {
		return why
	}
	q := &s.query
	switch {
	case q.Among != nil && (to.id == 0 || !s.at(to.id).isAmong):
		return NotAmong
	case s.avoid[Step{from.Cell, to.Cell}]:
		return Avoided
	case q.Return == ByEachStep && !s.space.CanGo(to, from):
		return NoWayBack
	case q.Price != nil && math.IsInf(q.Price(from, to), 1):
		return Forbidden
	}
	return Allowed
}

func (r Return) String() string { return [...]string{"anyhow", "by any way", "by each step"}[r] }

// write the search to the debug log.
func (s *search) write(result Result, asked int, began time.Time) {
	q, reach := &s.query, result.Reached
	took := time.Since(began)
	r := logbook.Debug("search").Text("for", q.For).Int("asked", asked).Cell("start", q.Start).
		Cells("goals", q.Goals[:min(len(q.Goals), mostWritten)]).Int("goal_count", len(q.Goals)).
		Text("return", q.Return.String()).Bool("priced", q.Price != nil).Int("limit", s.limit).
		Each("avoid", min(len(q.Avoid), mostRefused), func(i int, r *logbook.Record) {
			r.Cell("from", q.Avoid[i].From).Cell("to", q.Avoid[i].To)
		})
	if q.Among != nil {
		r.Int("among", len(q.Among))
	}
	outcome := result.Outcome.String()
	if q.NeedsAll && len(q.Goals) == 0 { // a Flood has no goals to find
		outcome = "looked around"
	}
	r.Text("outcome", outcome).Int("cells", reach.Len()).Bool("whole", reach.IsWhole).Num("ms", took.Seconds()*1000)
	switch {
	case result.Outcome == Found:
		r.Num("price", result.Cost).Num("extra", s.extra(result.Way)).Int("length", len(result.Way)).Cells("way", result.Way[:min(len(result.Way), mostWritten)])
	case result.Outcome != Cancelled && len(q.Goals) > 0:
		reach.Explain(q.Goals).write(r)
	}
	r.End()
}

// extra is what the way costs because of the price of the query, such as near mobs.
func (s *search) extra(way []geom.Cell) (sum float64) {
	if s.query.Price == nil {
		return 0
	}
	for i := 1; i < len(way); i++ {
		sum += s.query.Price(s.space.At(way[i-1]), s.space.At(way[i]))
	}
	return sum
}

func (e Explanation) write(r *logbook.Record) {
	r.Each("goal_places", len(e.Goals), func(i int, r *logbook.Record) {
		g := e.Goals[i]
		r.Cell("cell", g.Cell).Text("why", g.Why.String()).Text("head", g.Head).Text("feet", g.Feet).Text("below", g.Below)
	})
	r.Each("nearest", len(e.Nearest), func(i int, r *logbook.Record) {
		n := e.Nearest[i]
		r.Cell("cell", n.Cell).Num("price", n.Cost).Num("distance", n.Distance)
	})
	r.Each("refused", len(e.Refused), func(i int, r *logbook.Record) {
		n := e.Refused[i]
		r.Cell("from", n.From).Cell("to", n.To).Text("why", n.why()).Bool("reached", n.IsReached).
			Text("head", n.Head).Text("feet", n.Feet).Text("below", n.Below)
	})
}
