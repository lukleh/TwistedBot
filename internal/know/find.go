package know

import (
	"cmp"
	"context"
	"math"
	"slices"
	"sync/atomic"
)

const (
	mostRounds = 5  // of prices with the numbers of the plan before
	mostPrices = 20 // in all, with those where the dearest way is forbidden
	better     = 0.999
)

// broken counts plans that did not work on paper. A test looks at it: each one is a mistake here.
var broken atomic.Int64

// Find makes a plan for all wishes together, so that what several need is got once. Those that nobody can fulfil are
// returned, and the plan is for the others. The plan is a good one, and not proved to be the best one. When the context
// ends, it is the best one so far.
func Find(ctx context.Context, now *Now, wish []Need) (*Plan, []Need) {
	if now == nil {
		now = &Now{}
	}
	a := ask(now)
	if plan := a.find(ctx, wish); plan != nil {
		return plan, nil
	}
	var can, cannot []Need
	for _, w := range wish { // which ones, asked alone
		if a.find(ctx, []Need{w}) == nil {
			cannot = append(cannot, w)
		} else {
			can = append(can, w)
		}
	}
	if len(cannot) == 0 { // each alone, but not together: they fight for something that cannot be got again
		return nil, wish
	}
	return a.find(ctx, can), cannot
}

// Quick is a plan without the search for a better one, nil when something cannot be had. For the tables of everything.
func Quick(now *Now, wish []Need) *Plan {
	if now == nil {
		now = &Now{}
	}
	n := 0
	plan := ask(now).withAndWithout(wish, &n)
	if plan != nil {
		plan.follow()
	}
	return plan
}

func (a *asked) find(ctx context.Context, wish []Need) *Plan {
	n := 0
	best := a.withAndWithout(wish, &n)
	for tried := best != nil; tried && n < mostPrices && ctx.Err() == nil; {
		tried = false
		steps := slices.Clone(best.Steps)
		slices.SortStableFunc(steps, func(x, y Step) int { return cmp.Compare(y.Ticks, x.Ticks) })
		for i := range steps {
			way := a.number(steps[i].Way)
			if len(a.l.roadsTo[steps[i].Gives]) < 2 || a.banned[way] {
				continue
			}
			if n >= mostPrices || ctx.Err() != nil {
				break
			}
			a.banned[way] = true
			if plan := a.withAndWithout(wish, &n); plan != nil && plan.Ticks < best.Ticks*better {
				best, tried = plan, true
				break
			}
			a.banned[way] = false
		}
	}
	clear(a.banned)
	if best != nil {
		best.follow()
	}
	return best
}

// number of a way in the library. They all lie in one slice.
func (a *asked) number(w *Way) int32 {
	for _, i := range a.l.to[w.Gives[0].Thing] {
		if &a.l.ways[i] == w {
			return i
		}
	}
	panic("a way that is not in the library")
}

// withAndWithout tries what is there as free and as dear as it is to get: both are wrong for some plans. And it tries
// it without the stores.
func (a *asked) withAndWithout(wish []Need, n *int) (best *Plan) {
	keep := func(p *Plan) {
		if p != nil && (best == nil || p.Ticks < best.Ticks) {
			best = p
		}
	}
	keep(a.rounds(wish, false, n))
	if len(a.now.Has)+len(a.now.Stores) == 0 {
		return best
	}
	keep(a.rounds(wish, true, n))
	if len(a.now.Stores) > 0 {
		now, all := a.now, a.all
		alone := *now
		alone.Stores = nil
		a.now, a.all = &alone, now.Has
		keep(a.rounds(wish, false, n))
		keep(a.rounds(wish, true, n))
		a.now, a.all = now, all
	}
	return best
}

// rounds price everything again with the numbers of the plan, until it does not get better.
func (a *asked) rounds(wish []Need, bag bool, n *int) (best *Plan) {
	var h hint
	for range mostRounds {
		*n++
		h.found = false
		plan := a.checked(a.sweep(a.price(h, bag), h, wish), wish)
		if best != nil {
			h.found = true
			if other := a.checked(a.sweep(a.price(h, bag), h, wish), wish); other != nil && (plan == nil || other.Ticks < plan.Ticks) {
				plan = other
			}
		}
		if plan == nil || best != nil && plan.Ticks >= best.Ticks*better {
			break
		}
		best, h.many, h.paid = plan, map[Thing]float64{}, map[Thing]bool{}
		for i := range plan.Steps {
			s := &plan.Steps[i]
			h.many[s.Gives] += s.Count
			for _, pick := range s.Picks {
				h.paid[pick.Thing] = h.paid[pick.Thing] || pick.Stays
			}
		}
	}
	return best
}

// checked throws a plan away that does not work on paper.
func (a *asked) checked(p *Plan, wish []Need) *Plan {
	if p == nil || math.IsInf(p.Ticks, 1) {
		return nil
	}
	if err := p.Check(a.now, wish); err != nil {
		broken.Add(1)
		return nil
	}
	return p
}

// Why something cannot be had in survival. Empty when it can, or when nobody knows how: then the knowledge is missing.
func Why(t Thing) string {
	l := books()
	return l.none[l.names[t]]
}

// Obtainable says of everything whether there is a way to it, all at once. It is quicker than a plan for each.
func Obtainable(now *Now) func(Thing) bool {
	if now == nil {
		now = &Now{}
	}
	p := ask(now).price(hint{}, false)
	return func(t Thing) bool { return p.rank[t] > 0 }
}
