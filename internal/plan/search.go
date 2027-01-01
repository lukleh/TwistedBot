package plan

import (
	"context"
	"fmt"
	"math"
	"slices"
)

type search[W any] struct {
	*Planner[W]
	ctx     context.Context
	facts   W
	asked   Question
	special map[int32]int
	canGet  []bool
	trials  int // for the goal: wool can be dyed in endless ways
	all     int
	bugs    []string
	tried   []Tried
}

func newSearch[W any](ctx context.Context, p *Planner[W], w W, q Question) *search[W] {
	s := &search[W]{Planner: p, ctx: ctx, facts: w, asked: q, special: map[int32]int{}, canGet: known(p.gathers, q)}
	for item, count := range q.Special {
		s.special[numberOf(item)] = count
	}
	return s
}

// goals are the items for which something is planned, so that nothing is made from itself, such as a block of iron from
// ingots and those from the block.
type goals struct {
	item  int32
	outer *goals
	depth int
	// instead are the items that would have done as well as this one. To make it from one of those is a detour, such as a
	// wool that is dyed twice. Nil when more than one comes from each.
	instead []int32
}

func (g *goals) has(item int32) bool {
	for ; g != nil; g = g.outer {
		if g.item == item {
			return true
		}
	}
	return false
}

func (g *goals) size() int {
	if g == nil {
		return 0
	}
	return g.depth
}

// reach the goal in the quickest way. Of an endless one each way is a part of it, so one that does not have to wait, such as
// for the morning, goes before a quicker one that does. At night it takes only what it can do to the end: no goal needs the
// rest in the morning, and in its hut it made its logs into planks for a furnace outside.
func (s *search[W]) reach(d *Draft, name string) *Draft {
	at := slices.IndexFunc(s.goals, func(g goal[W]) bool { return g.name == name })
	if at < 0 {
		return nil
	}
	s.trials = 0
	var best *Draft
	limit, waits := math.MaxInt, true
	for _, way := range s.ask(name, func() []Way { return s.goals[at].ways(s.facts) }) {
		ticks := -1
		if trial := s.follow(d.copy(), way, nil, limit); trial != nil {
			ticks = trial.ticks
			if !s.goals[at].endless || s.canBegin(trial, len(d.steps)) {
				best, limit, waits = trial, trial.ticks, false
			} else if s.asked.Dark == 0 && (best == nil || waits && ticks < best.ticks) {
				best = trial
			}
		}
		s.tried = append(s.tried, Tried{name, way, ticks})
	}
	return best
}

// canBegin is whether one of the steps can be done now, and at night none from there on is under the open sky or has to be looked for.
func (s *search[W]) canBegin(d *Draft, from int) bool {
	isDark := s.asked.Dark > 0
	first, _ := (&Plan{steps: d.steps, stays: s.asked.Stays, isDark: isDark}).ready()
	return first >= 0 && !(isDark && slices.ContainsFunc(d.steps[from:], func(s planned) bool { return !s.Inside || s.Search > 0 }))
}

// ask a method. A bug in it is one of a plugin and does not stop the others.
func (s *search[W]) ask(what string, method func() []Way) (ways []Way) {
	defer func() {
		if p := recover(); p != nil {
			s.bugs = append(s.bugs, fmt.Sprintf("in the method for %s: %v", what, p))
			ways = nil
		}
	}()
	return method()
}

// follow a way to its end. It returns nil when that is not possible, or when it takes as long as the limit.
func (s *search[W]) follow(d *Draft, way Way, inner *goals, limit int) *Draft {
	if s.trials++; s.trials > mostTrials || s.ctx.Err() != nil {
		return nil
	}
	s.all++
	for _, part := range way {
		if step, ok := part.(Step); ok {
			step = s.asked.priced(step)
			if s.asked.Refused[step.Key] || s.asked.avoids && step.Danger > 0 {
				return nil
			}
			limit -= step.Ticks // what still comes counts from the beginning, so that a bad way ends soon
		}
	}
	if d.ticks >= limit {
		return nil
	}
	from, uses := len(d.steps), d.uses
	d.uses = nil
	for _, part := range way {
		switch part := part.(type) {
		case Have:
			d = s.have(d, need{numbersOf(part.Items), part.Count, part.Stays}, inner, limit)
		case needs:
			d = s.have(d, need(part), inner, limit)
		case More:
			d = s.more(d, part, inner, limit)
		case There:
			d.give(part, 0)
		case Step:
			step := s.asked.priced(part)
			limit += step.Ticks
			d.add(step, from)
		}
		if d == nil {
			return nil
		}
	}
	d.uses = append(slices.Clip(uses), d.uses...)
	return d
}

func (s *search[W]) have(d *Draft, n need, inner *goals, limit int) *Draft {
	if n.stays {
		for _, item := range n.items {
			n.count -= s.special[item]
		}
	}
	if n.count <= 0 {
		return d
	}
	d, taken := s.supply(d, n, inner, limit)
	if d != nil && n.stays {
		for _, a := range taken {
			d.items[a.item].count += a.count
			d.items[a.item].given += a.given
		}
	}
	return d
}

// supply takes what is there, and gets the rest of the one kind that is the easiest to get.
func (s *search[W]) supply(d *Draft, n need, inner *goals, limit int) (*Draft, []amount) {
	taken, missing := d.take(n.items, n.count)
	if missing == 0 {
		return d, taken
	}
	if inner.size() >= mostDepth {
		return nil, nil
	}
	var best *Draft
	var rest []amount
	for _, item := range n.items {
		if !s.canGet[item] || inner.has(item) || inner != nil && slices.Contains(inner.instead, item) {
			continue
		}
		for _, way := range s.waysTo(d, item, missing) {
			this := &goals{item, inner, inner.size() + 1, nil}
			if way.givesOneByOne(missing) {
				this.instead = n.items
			}
			trial := s.follow(d.copy(), way, this, limit)
			if trial == nil || trial.items[item].count <= 0 {
				continue
			}
			trial, more := s.supply(trial, need{items: n.items, count: missing}, inner, limit)
			if trial != nil && trial.ticks < limit {
				best, rest, limit = trial, more, trial.ticks
			}
		}
	}
	return best, append(taken, rest...)
}

// more new ones, with the recipe that is the quickest now.
func (s *search[W]) more(d *Draft, n More, inner *goals, limit int) (best *Draft) {
	item := numberOf(n.Item)
	this := &goals{item, inner, inner.size() + 1, nil}
	for _, m := range makings()[item] {
		times := (n.Count + m.each - 1) / m.each
		if !s.hasOrGets(d, m, times) {
			continue
		}
		if trial := s.follow(d.copy(), s.crafting(n.Item, n.Count, times, m), this, limit); trial != nil {
			best, limit = trial, trial.ticks
		}
	}
	return best
}

// givesOneByOne is whether each piece needs a whole piece of what it is made of.
func (w Way) givesOneByOne(count int) bool {
	if len(w) == 0 {
		return false
	}
	step, ok := w[len(w)-1].(Step)
	return ok && len(step.Gives) > 0 && step.Gives[0].Count == count && !slices.ContainsFunc(w[:len(w)-1], func(p Part) bool {
		n, ok := p.(needs)
		return ok && !n.stays && n.count < count
	})
}
