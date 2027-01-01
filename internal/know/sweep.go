package know

import (
	"container/heap"
	"maps"
	"math"
	"slices"
)

// sweep makes a plan with given prices, from the wishes down. It meets each thing once, with the number that all need
// together, because what a thing needs always has a lower rank.
type sweep struct {
	*asked
	*prices
	h       hint
	left    map[Thing]float64 // of the bag, not yet used
	used    map[Thing]float64 // to be made, and used up
	stays   map[Thing]float64 // so many have to be there and stay
	kept    map[Thing]float64 // of these, so many are there already. They are taken out of left, or a pickaxe would burn
	worn    map[Thing]float64 // uses of a tool
	planned map[Thing]bool    // made by the last sweep, so the first one is paid for
	todo    ranks
	stored  []map[Thing]float64
	open    []bool // stores that it goes to
	plan    *Plan
}

// ranks are things to be made, the highest rank first.
type ranks struct {
	things []Thing
	rank   []int32
}

func (q ranks) Len() int           { return len(q.things) }
func (q ranks) Less(a, b int) bool { return q.rank[q.things[a]] > q.rank[q.things[b]] }
func (q ranks) Swap(a, b int)      { q.things[a], q.things[b] = q.things[b], q.things[a] }
func (q *ranks) Push(x any)        { q.things = append(q.things, x.(Thing)) }
func (q *ranks) Pop() any {
	last := q.things[len(q.things)-1]
	q.things = q.things[:len(q.things)-1]
	return last
}

// top is the rank of the wishes: all things can help them.
const top = math.MaxInt32

const mostSweeps = 4

// best of some sweeps, each of which knows what the one before has made.
func (a *asked) sweep(p *prices, h hint, wish []Need) (best *Plan) {
	s := &sweep{asked: a, prices: p, h: h}
	for range mostSweeps {
		plan := s.run(wish)
		if plan == nil || best != nil && plan.Ticks >= best.Ticks {
			break
		}
		best = plan
		s.planned = map[Thing]bool{}
		for i := range plan.Steps {
			s.planned[plan.Steps[i].Gives] = true
		}
	}
	return best
}

// run is one sweep, nil when something cannot be had.
func (s *sweep) run(wish []Need) *Plan {
	s.left, s.used, s.stays = maps.Clone(s.now.Has), map[Thing]float64{}, map[Thing]float64{}
	if s.left == nil {
		s.left = map[Thing]float64{}
	}
	s.kept, s.worn, s.plan = map[Thing]float64{}, map[Thing]float64{}, &Plan{}
	s.todo, s.stored, s.open = ranks{rank: s.rank}, nil, make([]bool, len(s.now.Stores))
	for _, store := range s.now.Stores {
		s.stored = append(s.stored, maps.Clone(store.Has))
	}
	for i := range wish {
		t, _ := s.choose(&wish[i], wish[i].Count, 1, top)
		if t < 0 {
			return nil
		}
		s.need(t, wish[i].Count, wish[i].Stays, top)
	}
	for s.todo.Len() > 0 {
		t := heap.Pop(&s.todo).(Thing)
		if !s.get(t, s.used[t]+s.stays[t]-s.kept[t]) {
			return nil
		}
	}
	slices.Reverse(s.plan.Steps)
	return s.plan
}

// get so many by the cheapest way. When it doubles itself, only the first ones, and the rest from them.
func (s *sweep) get(t Thing, count float64) bool {
	usual, cost := s.road(t, count, false)
	more, _ := s.road(t, count, true)
	if more >= 0 {
		first := max(0, s.way(more).Itself-s.now.Has[t])
		if count > first {
			doubling, all := s.road(t, count-first, true)
			begin := int32(-1)
			if first > 0 {
				var c float64
				if begin, c = s.road(t, first, false); begin < 0 {
					return false
				}
				all += c
			}
			if doubling >= 0 && all < cost {
				return s.take(doubling, t, count-first) && (begin < 0 || s.take(begin, t, first))
			}
		}
	}
	return usual >= 0 && s.take(usual, t, count)
}

func (s *sweep) way(road int32) *Way { return &s.l.ways[s.l.roads[road].way] }

// road that is the cheapest for so many, -1 for none.
func (s *sweep) road(t Thing, count float64, itself bool) (best int32, least float64) {
	best, least = -1, math.Inf(1)
	for _, i := range s.l.roadsTo[t] {
		r := &s.l.roads[i]
		w := &s.l.ways[r.way]
		if !s.can[r.way] || s.banned[r.way] || (w.Itself > 0) != itself {
			continue
		}
		n := runs(count, r.mean)
		cost := s.once(w, t) + n*s.each(w)
		for k := range w.Needs {
			_, c := s.choose(&w.Needs[k], w.Needs[k].needed(n), n, s.rank[t])
			if cost += c; cost >= least {
				break
			}
		}
		if cost < least {
			best, least = i, cost
		}
	}
	return best, least
}

// take a way into the plan, and what it needs into the list of what is to be done.
func (s *sweep) take(road int32, t Thing, count float64) bool {
	w := s.way(road)
	mean := s.l.roads[road].mean
	n := runs(count, mean)
	step := Step{Way: w, Gives: t, Count: n * mean, Runs: n, Ticks: s.once(w, t) + n*w.Ticks, Wait: n*w.Wait + w.Grows}
	for i := range w.Needs {
		need := &w.Needs[i]
		k := need.needed(n)
		pick, _ := s.choose(need, k, n, s.rank[t])
		if pick < 0 {
			return false
		}
		if need.Work != nil {
			s.worn[pick] += n
			k = lasting(pick, s.worn[pick], s.now)
			step.Ticks += need.Work[slices.Index(need.Of, pick)] * n
		}
		step.Picks = append(step.Picks, Pick{pick, k, need.Stays})
		s.need(pick, k, need.Stays, s.rank[t])
	}
	s.plan.Steps = append(s.plan.Steps, step)
	s.plan.Ticks += step.Ticks + partOfWait*step.Wait + s.risk*w.Danger*n
	return true
}

// choose the cheapest that a need allows, -1 for none. `below` is the rank of what it is for.
func (s *sweep) choose(n *Need, count, runs float64, below int32) (best Thing, least float64) {
	best, least = -1, math.Inf(1)
	for i, t := range n.Of {
		work := 0.0
		if n.Work != nil {
			count, work = lasting(t, s.worn[t]+runs, s.now), n.Work[i]*runs
		}
		if cost := s.costs(t, count, n.Stays, below) + work; cost < least {
			best, least = t, cost
		}
	}
	return best, least
}

// costs of so many more, for something of this rank.
func (s *sweep) costs(t Thing, count float64, stays bool, below int32) float64 {
	if stays {
		count -= s.staying(t, below)
		if count <= 0 || count <= s.left[t] {
			return 0
		}
		if s.planned[t] && 0 < s.rank[t] && s.rank[t] < below { // it will be there, and was paid by others
			return 0
		}
	}
	if count -= s.left[t]; count <= 0 {
		return 0
	}
	making := s.making(t, count, below)
	if i := s.store(t, count, making); i >= 0 {
		return s.going(i)
	}
	return making
}

// making so many costs as much as its price says. What has a higher rank comes too late.
func (s *sweep) making(t Thing, count float64, below int32) float64 {
	if s.rank[t] == 0 || s.rank[t] >= below || len(s.l.roadsTo[t]) == 0 {
		return math.Inf(1)
	}
	first := s.first[t]
	if s.used[t] > 0 || s.planned[t] {
		first = s.unit[t]
	}
	return first + max(0, count-1)*s.unit[t]
}

// staying are those that something of this rank can count on: what is still to be made may come too late for it.
func (s *sweep) staying(t Thing, below int32) float64 {
	if s.rank[t] == 0 || s.rank[t] >= below {
		return s.kept[t]
	}
	return s.stays[t]
}

func (s *sweep) going(store int) float64 {
	if s.open[store] {
		return 0
	}
	return s.now.Stores[store].Ticks + partOfWait*s.now.Stores[store].Wait
}

// store that has so many, where going there is not dearer than making them; -1 for none.
func (s *sweep) store(t Thing, count, making float64) int {
	best := -1
	for i := range s.stored {
		if cost := s.going(i); s.stored[i][t] >= count && cost <= making {
			best, making = i, cost
		}
	}
	return best
}

func (s *sweep) takeOut(t Thing, count float64, below int32) bool {
	i := s.store(t, count, s.making(t, count, below))
	if i < 0 {
		return false
	}
	s.plan.Ticks += s.going(i)
	s.open[i] = true
	s.stored[i][t] -= count
	s.plan.Takes = append(s.plan.Takes, Take{i, t, count})
	return true
}

// need so many: from the bag, from a store, or to be made.
func (s *sweep) need(t Thing, count float64, stays bool, below int32) {
	if stays {
		count -= s.staying(t, below)
		if count <= 0 {
			return
		}
	}
	waits := s.used[t] > 0 || s.stays[t] > s.kept[t] // it is in the list already
	there := min(count, s.left[t])
	s.left[t] -= there
	if stays {
		s.stays[t] += count
		s.kept[t] += there
	}
	if count -= there; count <= rounding {
		return
	}
	if s.takeOut(t, count, below) {
		if stays {
			s.kept[t] += count
		}
		return
	}
	if !stays {
		s.used[t] += count
	}
	if !waits {
		heap.Push(&s.todo, t)
	}
}
