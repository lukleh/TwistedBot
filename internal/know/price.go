package know

import (
	"container/heap"
	"maps"
	"math"
	"slices"
)

// partOfWait is how much a tick of waiting counts: the bot does something else in most of it.
const partOfWait = 0.25

// usualRisk is how many ticks one health is worth when the asker does not say it.
const usualRisk = 80

// prices of all things for one question. First is the cost of the first one, unit of each further one. What a way needs
// for a thing always has a lower rank than the thing, so no plan goes in a circle. Rank 0 is for what cannot be had.
type prices struct {
	first, unit []float64
	rank        []int32
}

// hint is what is known from the plan before: how many of each it makes, and what it has to have anyway.
type hint struct {
	many  map[Thing]float64
	paid  map[Thing]bool
	found bool // what that plan looks for is not looked for again
}

// asked is one question, with what stays the same in all its rounds.
type asked struct {
	l      *library
	now    *Now
	can    []bool // for each way
	banned []bool // for each way, tried without it
	risk   float64
	all    map[Thing]float64 // the bag and all stores
}

func ask(now *Now) *asked {
	l := books()
	a := &asked{l: l, now: now, can: make([]bool, len(l.ways)), banned: make([]bool, len(l.ways)), risk: now.Risk}
	for i := range l.ways {
		a.can[i] = now.Can == nil || now.Can(&l.ways[i])
	}
	if a.risk == 0 {
		a.risk = usualRisk
	}
	a.all = maps.Clone(now.Has)
	if a.all == nil {
		a.all = map[Thing]float64{}
	}
	for _, s := range now.Stores {
		for t, n := range s.Has {
			a.all[t] += n
		}
	}
	return a
}

// runs that are needed for so many. What comes by chance takes as many as are expected, which need not be whole.
func runs(count, mean float64) float64 {
	if mean < 1 {
		return count / mean
	}
	return math.Ceil(count/mean - 1e-9)
}

// each is what one run costs beside its needs and the work with a tool.
func (a *asked) each(w *Way) float64 { return w.Ticks + partOfWait*w.Wait + a.risk*w.Danger }

// once is what it costs to find the first one, before the first run. Who has seen one has no need to look for it: the
// first run then takes as long as the way there.
func (a *asked) once(w *Way, gives Thing) float64 {
	if seen, ok := a.now.Seen[gives]; ok && a.l.search[w.Action] {
		return min(w.Once, seen-w.Ticks)
	}
	return w.Once
}

// needed is how many it has to have for so many runs.
func (n *Need) needed(runs float64) float64 {
	switch {
	case n.Share:
		return math.Ceil(n.Count*runs - 1e-9)
	case n.Stays:
		return n.Count
	}
	return n.Count * runs
}

type entry struct {
	cost float64 // with what its needs cost at least, for the order
	real float64
	t    Thing
	road int32 // -1 for what is there already
}

type queue []entry

func (q queue) Len() int { return len(q) }
func (q queue) Less(a, b int) bool {
	return q[a].cost < q[b].cost || q[a].cost == q[b].cost && q[a].t < q[b].t
}
func (q queue) Swap(a, b int) { q[a], q[b] = q[b], q[a] }
func (q *queue) Push(x any)   { *q = append(*q, x.(entry)) }
func (q *queue) Pop() any {
	last := (*q)[len(*q)-1]
	*q = (*q)[:len(*q)-1]
	return last
}

// pricing is the work on the prices. All slices are by road, but the last three.
type pricing struct {
	*asked
	*prices
	h                 hint
	bag               bool // what is there costs nothing
	missing           []int8
	cost, unitOf, run []float64
	least             []float64 // by thing
	setDone           []bool    // by set
	met               map[use]bool
	q                 queue
	at                float64
	last              int32 // rank
}

// price everything, the cheapest first. A way is ready when each of its needs has a price.
func (a *asked) price(h hint, bag bool) *prices {
	l := a.l
	p := &pricing{asked: a, h: h, bag: bag, missing: make([]int8, len(l.roads)), cost: make([]float64, len(l.roads)),
		unitOf: make([]float64, len(l.roads)), run: make([]float64, len(l.roads)), least: make([]float64, len(l.names)),
		setDone: make([]bool, len(l.sets)), met: map[use]bool{},
		prices: &prices{make([]float64, len(l.names)), make([]float64, len(l.names)), make([]int32, len(l.names))}}
	for i := range p.least {
		p.least[i], p.first[i], p.unit[i] = math.Inf(1), math.Inf(1), math.Inf(1)
	}
	for i := range l.roads {
		r := &l.roads[i]
		w := &l.ways[r.way]
		p.missing[i], p.run[i] = int8(len(w.Needs)), runs(p.wanted(r.gives), r.mean)
		p.cost[i], p.unitOf[i] = a.each(w)*p.run[i], a.each(w)
		if _, planned := h.many[r.gives]; !planned || !h.found {
			p.cost[i] += a.once(w, r.gives)
		}
		p.cost[i] += partOfWait * w.Grows
	}
	if bag {
		for t, n := range a.all {
			p.useStock(t, n)
		}
	}
	for i := range l.roads {
		p.push(int32(i))
	}
	p.settle(false)
	p.at = 0
	for t, n := range a.all { // these cannot be got again, and help only where there are enough of them
		if n > 0 && p.rank[t] == 0 {
			heap.Push(&p.q, entry{0, 0, t, -1})
		}
	}
	p.settle(true)
	return p.prices
}

func (p *pricing) wanted(t Thing) float64 { return max(1, p.h.many[t]) }

// push a road that is ready, when it is the cheapest one so far.
func (p *pricing) push(i int32) {
	r := &p.l.roads[i]
	if p.missing[i] > 0 || p.rank[r.gives] != 0 || !p.can[r.way] || p.banned[r.way] || p.l.ways[r.way].Itself > 0 {
		return
	}
	if c := max(p.at, p.cost[i]); c < p.least[r.gives] {
		p.least[r.gives] = c
		heap.Push(&p.q, entry{c, p.cost[i], r.gives, i})
	}
}

// useStock meets all needs for which there are enough of it already.
func (p *pricing) useStock(t Thing, there float64) {
	for _, set := range p.l.in[t] {
		for _, u := range p.l.uses[set] {
			w := &p.l.ways[u.way]
			n := &w.Needs[u.need]
			most := 0.0
			for g := range w.Gives {
				most = max(most, n.needed(p.run[p.l.first[u.way]+int32(g)]))
			}
			if there < most || p.met[u] {
				continue
			}
			p.met[u] = true
			for g := range w.Gives {
				i := p.l.first[u.way] + int32(g)
				p.missing[i]--
				if n.Work != nil {
					work := n.Work[slices.Index(n.Of, t)]
					p.unitOf[i] += work
					p.cost[i] += work * p.run[i]
				}
			}
		}
	}
}

// settle gives a price to one thing after the other. With `stock`, those that are only there and cannot be got.
func (p *pricing) settle(stock bool) {
	for len(p.q) > 0 {
		x := heap.Pop(&p.q).(entry)
		if p.rank[x.t] != 0 {
			continue
		}
		p.last++
		p.at = x.cost
		p.rank[x.t] = p.last
		p.unit[x.t] = p.unitPrice(x)
		p.first[x.t] = max(0, x.real-(p.wanted(x.t)-1)*p.unit[x.t])
		for _, set := range p.l.in[x.t] {
			if p.setDone[set] { // something cheaper is in it
				continue
			}
			p.setDone[set] = !stock
			for _, u := range p.l.uses[set] {
				if !p.met[u] {
					p.meet(u, x)
				}
			}
		}
	}
}

func (p *pricing) unitPrice(x entry) float64 {
	if x.road < 0 {
		return 0
	}
	unit := p.unitOf[x.road] / p.l.roads[x.road].mean
	for _, i := range p.l.roadsTo[x.t] {
		if r := &p.l.roads[i]; p.missing[i] == 0 && p.can[r.way] && !p.banned[r.way] {
			unit = min(unit, p.unitOf[i]/r.mean)
		}
	}
	return unit
}

// meet one need of a way with a thing that has a price now.
func (p *pricing) meet(u use, x entry) {
	w := &p.l.ways[u.way]
	n := &w.Needs[u.need]
	if x.road < 0 {
		for g := range w.Gives {
			if p.all[x.t] < n.needed(p.run[p.l.first[u.way]+int32(g)]) {
				return
			}
		}
		p.met[u] = true
	}
	for g := range w.Gives {
		i := p.l.first[u.way] + int32(g)
		count := n.needed(p.run[i])
		p.missing[i]--
		if n.Work != nil {
			work := n.Work[slices.Index(n.Of, x.t)]
			p.unitOf[i] += work
			p.cost[i] += work * p.run[i]
			if uses := p.l.lasts[x.t]; uses > 0 {
				p.unitOf[i] += p.unit[x.t] / uses
			}
		}
		if n.Stays {
			if p.now.Has[x.t] < count && !p.h.paid[x.t] {
				p.cost[i] += p.first[x.t] + (count-1)*p.unit[x.t]
			}
			if n.Share {
				p.unitOf[i] += n.Count * p.unit[x.t]
			}
		} else {
			if p.bag {
				count -= p.all[x.t]
			}
			if count > 0 {
				p.cost[i] += p.first[x.t] + max(0, count-1)*p.unit[x.t]
			}
			p.unitOf[i] += n.Count * p.unit[x.t]
		}
		p.push(i)
	}
}
