package know

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

// Now is what the asker knows about its own world. The zero value is somebody with empty hands who knows nothing.
type Now struct {
	Has    map[Thing]float64 // the bag, and the stations that are near
	Uses   map[Thing]float64 // what is left of the most worn tool of a kind, for those that are not new
	Stores []Store
	Seen   map[Thing]float64 // ticks to the nearest one that it has seen: then nobody has to look for it
	Can    func(*Way) bool   // whether the asker can do this; nil for all of the game. Asked once for each way
	Risk   float64           // ticks that one health is worth; 80 when it is 0
}

// Store is where things lie for the asker: its chest, or a furnace at work. To go there costs once.
type Store struct {
	Name  string
	Ticks float64 // to go there
	Wait  float64 // until it is ready
	Has   map[Thing]float64
}

// Plan is how to get what was wished for: first take things from the stores, then the steps one after the other.
type Plan struct {
	Takes  []Take
	Steps  []Step
	Ticks  float64 // what it costs: all work, a quarter of the waiting, and the danger as if it were time
	Danger float64 // health that it is expected to cost, without armour. What the bot finds on its way is not in it
}

// Take is something from a store, by its index in Now.
type Take struct {
	Store int
	Thing Thing
	Count float64
}

// Step is some runs of a way, for one of the things that it gives.
type Step struct {
	Way         *Way
	Gives       Thing
	Count, Runs float64 // so many of it, in so many runs. Both are expected numbers
	Ticks, Wait float64 // for all runs
	Picks       []Pick  // which things it takes, one for each need of the way
	Danger      float64 // for all runs
	After       []int   // the steps before it that give something that it takes
}

// Pick is what was chosen for a need.
type Pick struct {
	Thing Thing
	Count float64
	Stays bool
}

const rounding = 1e-6

// Check does the plan on paper, and says where it takes something that is not there.
func (p *Plan) Check(now *Now, wish []Need) error {
	has := maps.Clone(now.Has)
	if has == nil {
		has = map[Thing]float64{}
	}
	taken := map[Take]float64{}
	for _, t := range p.Takes {
		key := Take{Store: t.Store, Thing: t.Thing}
		if taken[key] += t.Count; taken[key] > now.Stores[t.Store].Has[t.Thing]+rounding {
			return fmt.Errorf("%s has no %v of %s", now.Stores[t.Store].Name, taken[key], t.Thing)
		}
		has[t.Thing] += t.Count
	}
	used := map[Thing]float64{} // how often each tool
	for i := range p.Steps {
		if err := p.Steps[i].do(has, used, now); err != nil {
			return fmt.Errorf("step %d: %w", i+1, err)
		}
	}
	for _, n := range wish {
		at := slices.IndexFunc(n.Of, func(t Thing) bool { return has[t] >= n.Count-rounding })
		if at < 0 {
			return fmt.Errorf("in the end there is no %s", n)
		}
		if !n.Stays {
			has[n.Of[at]] -= n.Count
		}
	}
	return nil
}

func (s *Step) do(has, used map[Thing]float64, now *Now) error {
	if has[s.Gives] < s.Way.Itself-rounding {
		return fmt.Errorf("%s needs %v of itself first", s.Gives, s.Way.Itself)
	}
	if len(s.Picks) != len(s.Way.Needs) {
		return fmt.Errorf("%s has %d needs and %d are there", s.Gives, len(s.Way.Needs), len(s.Picks))
	}
	for i, pick := range s.Picks {
		n := &s.Way.Needs[i]
		count := n.needed(s.Runs)
		if n.Work != nil {
			used[pick.Thing] += s.Runs
			count = lasting(pick.Thing, used[pick.Thing], now)
		}
		if !slices.Contains(n.Of, pick.Thing) || has[pick.Thing] < count-rounding {
			return fmt.Errorf("%s needs %v of %s, and there are %v", s.Gives, count, pick.Thing, has[pick.Thing])
		}
	}
	for _, pick := range s.Picks { // after all are looked at: two needs of a way must not count the same thing
		if !pick.Stays {
			if has[pick.Thing] -= pick.Count; has[pick.Thing] < -rounding {
				return fmt.Errorf("%s takes more %s than there is", s.Gives, pick.Thing)
			}
		}
	}
	has[s.Gives] += s.Count
	return nil
}

// lasting is how many of a tool it takes for so many uses.
func lasting(tool Thing, uses float64, now *Now) float64 {
	each := books().lasts[tool]
	if each == 0 {
		return 1
	}
	if left, worn := now.Uses[tool]; worn && now.Has[tool] > 0 {
		uses += each - left
	}
	return max(1, math.Ceil(uses/each-1e-9))
}

// follow says for each step which ones have to be done before it, and how dangerous it all is.
func (p *Plan) follow() {
	by := map[Thing][]int{}
	p.Danger = 0
	for i := range p.Steps {
		s := &p.Steps[i]
		s.Danger = s.Runs * s.Way.Danger
		p.Danger += s.Danger
		for _, pick := range s.Picks {
			s.After = append(s.After, by[pick.Thing]...)
		}
		if s.Way.Itself > 0 {
			s.After = append(s.After, by[s.Gives]...)
		}
		slices.Sort(s.After)
		s.After = slices.Compact(s.After)
		by[s.Gives] = append(by[s.Gives], i)
	}
}

func (p *Plan) String() string {
	var out strings.Builder
	for i := range p.Steps {
		fmt.Fprintf(&out, "%d. %s\n", i+1, &p.Steps[i])
	}
	return out.String()
}

func (s *Step) String() string {
	var out strings.Builder
	action := s.Way.Action.String()
	if s.Way.Action == 0 {
		action = "is"
	}
	fmt.Fprintf(&out, "%s %s %s", action, amount(s.Count), s.Gives)
	for i, pick := range s.Picks {
		out.WriteString(joined(i, pick.Stays))
		if pick.Stays {
			out.WriteString("with ")
		}
		if !pick.Stays || pick.Count != 1 {
			out.WriteString(amount(pick.Count) + " ")
		}
		out.WriteString(pick.Thing.String())
	}
	if s.Ticks >= 0.5 {
		fmt.Fprintf(&out, "; %.0f ticks", s.Ticks)
	}
	if s.Wait >= 0.5 {
		fmt.Fprintf(&out, "; wait %.0f", s.Wait)
	}
	if s.Danger >= 0.5 {
		fmt.Fprintf(&out, "; danger %.0f", s.Danger)
	}
	for _, c := range s.Way.When {
		out.WriteString("; " + c.String())
	}
	return out.String()
}

// amount without digits that nobody needs.
func amount(n float64) string { return number(math.Round(n*100) / 100) }
