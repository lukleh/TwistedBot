// Package plan decides what to do next to reach goals. A goal is taken apart by methods into things to have and steps, as
// in a hierarchical task network. The recipes of the game are a method that is built in, so nobody has to write down what
// a tool needs.
//
// Only one step of a plan is ever done, then the bot plans again with what it has by then. So a plan may guess, and
// nothing has to be repaired when something goes wrong. A goal gets only what the goals before it do not need.
//
// Nothing here knows about trees or huts, nor asks the world. A method is a function of W, which is a value with all that
// the bot knows when it begins to plan. So a plan can be made on another thread, and tested without a world.
package plan

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/gamedata"
)

const (
	ticksToCraft = 20 // guesses
	ticksAtTable = 60
	ticksToRoom  = 600   // until there is room for a table
	legsToLook   = 8     // of a way are one search: a single one of about 35 blocks finds little
	mostSearch   = 28800 // ticks; the price of a search does not double beyond that
	partAtLeast  = 8     // of the price stays
	ShortWait    = 100   // ticks; for so long the bot just waits
	quickly      = 200   // ticks
	mostDepth    = 12    // items that are made for each other, an axe from a stick from planks
	mostTrials   = 4000
)

// Way is one way to do something: parts that are done one after another.
type Way []Part

// Part of a way: Have, More, Step or There.
type Part interface{ isPart() }

// Have so many of any of these items. They are used up then, except for those that only have to be there, such as a tool.
type Have struct {
	Items []string
	Count int
	Stays bool
}

// More is to make so many more of the item by a recipe, also when there are some.
type More Amount

// There is something that the bot can use without a step, such as the crafting table at home.
type There []Amount

type Amount struct {
	Item  string
	Count int
}

// Step is one thing that the bot does.
type Step struct {
	Key       string // what it does, without how many: when 3 did not work, 2 are not a new idea
	Count     int    // 0 when that has no meaning
	Gives     []Amount
	Ticks     int                       // how long it takes, with the time to wait
	Wait      int                       // how much of that the bot would only wait for something that goes on without it
	Leaves    bool                      // goes far away from what is under way
	Elsewhere int                       // how long the bot looks for a place for it when this is none; 0 when all are the same
	Unseen    bool                      // the bot sees nothing here for which it could do it
	Search    int                       // the price of looking for it now, in Ticks too; the planner sets it, 0 when it is here
	Danger    int                       // what the place can cost the bot in its state, in ticks. No part of Ticks, see Question.Safer
	Urgent    bool                      // the bot looks for it also when it would have to stay for what is under way
	LooksFor  []string                  // when it is the way to look for something: the keys of the steps that need it
	Inside    bool                      // the bot can do it without going under the open sky
	Adds      bool                      // later steps of the same kind can be done at once with it
	Do        func(count int) bot.Order // what to run; nil for what will come of a step that has not begun yet
}

func (Have) isPart()  {}
func (More) isPart()  {}
func (There) isPart() {}
func (Step) isPart()  {}

func (s Step) String() string {
	if s.Count == 0 {
		return s.Key
	}
	return fmt.Sprintf("%s %d", s.Key, s.Count)
}

// Tool is one of these items, which is not used up.
func Tool(items ...string) Have { return Have{Items: items, Count: 1, Stays: true} }

// Planner has the goals and methods. Others may add to it, all before the first plan.
type Planner[W any] struct {
	goals   []goal[W]
	sources []func(w W, d *Draft, item string, count int) []Way
	gathers map[string]bool
	craft   func(item string, count int, atTable bool) bot.Order
	looks   Step
}

type goal[W any] struct {
	name    string
	ways    func(W) []Way
	endless bool
}

// New planner. Craft makes the order for what comes from a recipe.
func New[W any](craft func(item string, count int, atTable bool) bot.Order) *Planner[W] {
	return &Planner[W]{gathers: map[string]bool{}, craft: craft}
}

// Goal adds one that is less important than those before. Its method returns the ways to reach it, one empty Way when it
// is reached, and nothing when it does not know any now.
func (p *Planner[W]) Goal(name string, ways func(W) []Way) {
	p.goals = append(p.goals, goal[W]{name: name, ways: ways})
}

// EndlessGoal is one that is never reached for long, such as more of a stock. The bot does not work for it while it could
// look for what a goal with an end needs: it would never go.
func (p *Planner[W]) EndlessGoal(name string, ways func(W) []Way) {
	p.goals = append(p.goals, goal[W]{name, ways, true})
}

// LooksWith the step: that is what the bot does for a step for which there is nothing here.
func (p *Planner[W]) LooksWith(step Step) { p.looks = step }

// GoalBefore adds one that is more important than the other.
func (p *Planner[W]) GoalBefore(other, name string, ways func(W) []Way) {
	at := slices.IndexFunc(p.goals, func(g goal[W]) bool { return g.name == other })
	if at < 0 {
		panic("no goal " + other)
	}
	p.goals = slices.Insert(p.goals, at, goal[W]{name: name, ways: ways})
}

// Goals are their names, the most important one first.
func (p *Planner[W]) Goals() (names []string) {
	for _, g := range p.goals {
		names = append(names, g.name)
	}
	return names
}

// Source adds a method to get an item that is not made by a recipe. It is asked for every item, and returns nothing for
// those that it does not know. A way may give less than the count, then the rest is planned after it; but not again and
// again, see Draft.Planned. Gathers are the items that it can get from the world.
func (p *Planner[W]) Source(gathers []string, ways func(w W, d *Draft, item string, count int) []Way) {
	p.sources = append(p.sources, ways)
	for _, item := range gathers {
		p.gathers[item] = true
	}
}

// Question is what the bot has when it plans.
type Question struct {
	Has      map[string]int  // plain things that can be used up
	Special  map[string]int  // with damage or a name: they are tools, but no material
	Stored   []string        // items that a source can get now, besides those that it always can, such as from a chest
	Refused  map[string]bool // keys of steps that did not work just now
	Searches map[string]Search
	Goals    []string // all of the planner when it is nil
	Together int      // the first ones that are planned at once
	Stays    bool     // the bot does not go far away now when a goal with an end still needs something
	Late     bool     // it goes to look for something only when nothing else can be done, such as in the evening
	Dark     int      // ticks until the morning when it is night, otherwise 0. What is under the open sky waits so long
	Table    bool     // it can make something at a table without going under the open sky
	HasTable bool     // one stands here that it can use, so it needs none in its bag
	// Safer is by how much the danger of later steps falls with each of these goals, in ticks. Empty when there is none.
	Safer  map[string]int
	avoids bool // the steps into danger, until one of those goals is reached
}

// Search is what the bot knows of looking for a step, by the key.
type Search struct {
	Missing bool // it has tried here, and there was nothing
	Failed  int  // legs of a way that it has gone to look, and has not found it
	Rested  int  // ticks since then, or since the bot has wanted it for the first time
}

// priced is the step with what it costs now. At night that is also the time until the morning for all that is under the open
// sky, and for all that has to be looked for, so another way to the same is better when it is under a roof or under the ground.
//
// What is not here has the price of looking for it: so long the bot does other things first. The
// price falls with the time, or many short ones would put the search off for ever. A search is some legs one after another,
// and only what takes a moment comes between them. After each whole search in vain the price is twice as high, so that the
// rest gets its turn.
func (q *Question) priced(step Step) Step {
	about := q.Searches[step.Key]
	isHere := step.Elsewhere == 0 || !step.Unseen && !about.Missing
	if q.Dark > 0 && !(step.Inside && isHere) {
		step.Ticks += q.Dark
	}
	if isHere {
		return step
	}
	step.Danger = 0 // it looks for it over the land, and knows the place only then
	step.Search = step.Elsewhere / partAtLeast
	if about.Failed%legsToLook == 0 {
		step.Search = max(step.Search, min(mostSearch, step.Elsewhere<<min(about.Failed/legsToLook, 9))-about.Rested)
	}
	step.Ticks += step.Search
	return step
}

// Plan is the answer.
type Plan struct {
	For    []string // goals that need something
	NoWay  []string // goals for which there is no way now
	Bugs   []string // of methods
	Ticks  int
	Trials int // how many ways it has looked at
	Tried  []Tried
	quick  string // the goal that it is for, when that comes before the others because it takes a moment
	steps  []planned
	stays  bool
	isDark bool
	looks  Step
}

// Tried is one of the ways to a goal, and how many ticks the plan has with it, -1 when that is not possible or the way
// takes as long as another one.
type Tried struct {
	Goal  string
	Way   Way
	Ticks int
}

func (w Way) String() string {
	var out []string
	for _, part := range w {
		switch part := part.(type) {
		case Have:
			items := strings.Join(part.Items[:min(len(part.Items), 3)], " or ")
			if len(part.Items) > 3 {
				items += fmt.Sprintf(" or %d others", len(part.Items)-3)
			}
			out = append(out, fmt.Sprintf("have %d %s", part.Count, items))
		case More:
			out = append(out, fmt.Sprintf("make %d %s", part.Count, part.Item))
		case Step:
			out = append(out, part.String())
		case There:
			out = append(out, "use what is there")
		}
	}
	if len(out) == 0 {
		return "nothing to do"
	}
	return strings.Join(out, ", ")
}

// Steps are all of them, in the order in which they are needed.
func (p *Plan) Steps() []Step {
	out := make([]Step, len(p.steps))
	for i, s := range p.steps {
		out[i] = s.Step
	}
	return out
}

func (p *Plan) String() string {
	var out strings.Builder
	for i, s := range p.Steps() {
		if i > 0 {
			out.WriteString(", ")
		}
		if s.Search > 0 {
			out.WriteString("look for ")
		}
		out.WriteString(s.String())
	}
	if out.Len() == 0 {
		out.WriteString("nothing to do")
	}
	fmt.Fprintf(&out, "; %d ticks", p.Ticks)
	if len(p.NoWay) > 0 {
		out.WriteString("; no way now to " + strings.Join(p.NoWay, ", "))
	}
	return out.String()
}

// Next is the first step that can be done here and does not have to wait for something, with what later steps get of the
// same. When there is none, the bot looks for the one that is the cheapest to look for, or takes the one with the shortest
// time to wait. Not ok when there is nothing to do. At night it neither looks for anything nor waits: it can sleep.
func (p *Plan) Next() (next Step, ok bool) {
	at, looks := p.ready()
	if at < 0 && looks >= 0 {
		return p.looking(), true
	}
	if at < 0 && !p.isDark {
		for i, s := range p.steps {
			if s.Do != nil && s.Wait > ShortWait && (at < 0 || s.Wait < p.steps[at].Wait) {
				at = i
			}
		}
	}
	if at < 0 {
		return next, false
	}
	next = p.steps[at].Step
	if next.Adds {
		next.Gives = slices.Clone(next.Gives)
		for _, s := range p.steps[at+1:] {
			if s.Key == next.Key && s.Search == 0 {
				next.Count += s.Count
				next.Ticks += s.Ticks
				next.Gives = append(next.Gives, s.Gives...)
			}
		}
	}
	return next, true
}

// ready is the first step that can be done now, and the one that is the cheapest to look for. Each is -1 when there is none.
func (p *Plan) ready() (first, looks int) {
	looks = -1
	waits := make([]bool, len(p.steps))
	for i, s := range p.steps {
		waits[i] = p.waits(s, waits[:i])
		if waits[i] {
			continue
		}
		if s.Search == 0 {
			return i, looks
		}
		if waits[i] = true; !p.isDark && (s.Urgent || !p.stays) && (looks < 0 || s.Search < p.steps[looks].Search) {
			looks = i
		}
	}
	return -1, looks
}

// looking is one step for all that is missing: whatever the bot goes for, it sees the rest too.
func (p *Plan) looking() Step {
	step := p.looks
	for _, s := range p.steps {
		if s.Search > 0 && !slices.Contains(step.LooksFor, s.Key) {
			step.LooksFor = append(slices.Clip(step.LooksFor), s.Key)
		}
	}
	return step
}

// Make a plan for all goals for which there is a way. The first ones are planned together, so that the bot gets the wood
// for all of them at once. Of the others it takes only the first that is not reached: otherwise it would get the wood for a
// stock before it has a sword. While what this one needs is still under way it goes on with the next ones.
//
// It does the same while something for this one has to be looked for, as long as the next goal takes less time than the
// price of the search. So the bot first does what it can do from here, and what it sees comes in its order again. A long
// goal does not put the search off for ever, nor does an endless one. What an endless one itself looks for has to wait for
// the others like it: the price rises with each search in vain, and so most of the time goes into what can be had here.
//
// At night it goes on in the same way while this one needs something from under the open sky.
//
// Before something that takes longer it does what it can finish in a moment, for any goal: with iron and a table in the bag
// it makes its pickaxe before it goes for two more logs.
//
// When the next step leads into danger, and the bot can first get something that saves more there than it takes, it does that
// and what else is safe. What goes before that all the same says keepPlace. With nothing of that the danger puts nothing off:
// it does not get less by waiting.
func (p *Planner[W]) Make(ctx context.Context, w W, q Question) *Plan {
	plan := p.makeFor(newSearch(ctx, p, w, q))
	next, ok := plan.Next()
	if !ok || next.Danger == 0 && (plan.quick == "" || len(q.Safer) == 0) {
		return plan
	}
	q.avoids = true
	s, first := newSearch(ctx, p, w, q), plan.quick
	if next.Danger > 0 {
		first = s.safer()
	}
	if first == "" {
		return plan
	}
	if q.Goals == nil {
		q.Goals = p.Goals()
	}
	before := s.keepPlace(first, q.Goals, next.Danger > 0)
	if next.Danger == 0 && len(before) == 0 {
		return plan
	}
	before = append(before, first)
	s.asked.Goals = append(before, slices.DeleteFunc(slices.Clone(q.Goals), func(name string) bool { return slices.Contains(before, name) })...)
	safe := p.makeFor(s)
	if _, ok := safe.Next(); !ok && q.Dark == 0 {
		return plan
	}
	safe.Trials += plan.Trials
	return safe
}

// safer is the goal that saves the most, less what it takes. Empty when none is worth it. A search takes its whole time here:
// that the bot has put it off for long does not make it shorter, and after one in vain the next one is hardly worth it.
func (s *search[W]) safer() (best string) {
	before, most := s.asked.Searches, 0
	defer func() { s.asked.Searches = before }()
	s.asked.Searches = maps.Clone(before)
	for key, about := range before {
		about.Rested = 0
		s.asked.Searches[key] = about
	}
	for _, goal := range s.goals {
		saves := s.asked.Safer[goal.name]
		if saves <= most {
			continue
		}
		if done := s.reach(newDraft(s.asked), goal.name); done != nil && len(done.steps) > 0 && saves-done.ticks > most {
			best, most = goal.name, saves-done.ticks
		}
	}
	return best
}

// keepPlace before this one the goals that the bot can reach safely with what it finds here, but not any more when it has
// reached this one: they need the same few things. They keep it also when they have to wait for something under way.
// Otherwise it took two of its three ingots out of the furnace for a sword, and had none for its first iron pickaxe.
//
// With quicker also those that take less time than this one. With the first ingot of a full furnace it makes its shield, and
// does not wait for the eight of its chestplate.
func (s *search[W]) keepPlace(goal string, names []string, quicker bool) (out []string) {
	kept := newDraft(s.asked)
	for _, name := range names[:max(0, slices.Index(names, goal))] {
		with := s.reach(kept, name)
		if with == nil || len(with.steps) == len(kept.steps) ||
			slices.ContainsFunc(with.steps, func(s planned) bool { return s.Search > 0 }) {
			continue
		}
		if after := s.reach(kept, goal); after != nil && (quicker && with.ticks < after.ticks || s.reach(after, name) == nil) {
			out, kept = append(out, name), with
		}
	}
	return out
}

func (p *Planner[W]) makeFor(s *search[W]) *Plan {
	q := s.asked
	plan := &Plan{stays: q.Stays, isDark: q.Dark > 0, looks: p.looks}
	draft := newDraft(q)
	names := q.Goals
	if names == nil {
		names = p.Goals()
	}
	var before []string
	wanted := 0 // steps that are for goals with an end
	for number, name := range names {
		if wanted == 0 && p.isEndless(name) { // what is under way for a stock can wait until the bot comes back
			plan.stays, s.asked.Stays = false, false
		}
		first, looks := plan.ready()
		if number >= q.Together && first >= 0 {
			if quick, done := s.quickOne(names[number:], before, draft, plan, first); done != nil {
				plan.For, plan.quick, plan.steps, draft = []string{quick}, quick, done.steps, done
			}
			break
		}
		if first >= 0 || q.Late {
			looks = -1
		}
		if 0 <= looks && looks < wanted && p.isEndless(name) {
			continue
		}
		done := s.reach(draft, name)
		if done == nil {
			plan.NoWay = append(plan.NoWay, name)
			continue
		}
		if looks >= 0 && done.here()-draft.here() > plan.steps[looks].Search {
			continue
		}
		if len(done.steps) > len(draft.steps) {
			plan.For = append(plan.For, name)
		}
		before = append(before, name)
		draft = done
		plan.steps = draft.steps
		if !p.isEndless(name) {
			wanted = len(draft.steps)
		}
	}
	plan.Ticks, plan.Trials, plan.Bugs, plan.Tried = draft.ticks, s.all, s.bugs, s.tried
	return plan
}

// quickOne of the goals that the plan has left out is one that can be finished now, in a moment, sooner than the next step
// of the plan. What is planned must not take longer after it, nor the goals that come before it: then it has used something
// up that they need. Nil when there is none.
func (s *search[W]) quickOne(names, before []string, draft *Draft, plan *Plan, first int) (string, *Draft) {
	if plan.steps[first].Urgent {
		return "", nil
	}
	most := min(quickly, plan.steps[first].Ticks-1)
	for number, name := range names {
		if s.isEndless(name) {
			continue
		}
		done := s.reach(newDraft(s.asked), name)
		if done == nil || len(done.steps) == 0 || done.ticks > most ||
			slices.ContainsFunc(done.steps, func(s planned) bool { return s.Search > 0 }) {
			continue
		}
		alone := &Plan{steps: done.steps, stays: plan.stays, isDark: plan.isDark}
		if !alone.canAllBeDone() {
			continue
		}
		rest := done
		for _, other := range before {
			if rest = s.reach(rest, other); rest == nil {
				break
			}
		}
		if rest != nil && rest.ticks <= done.ticks+draft.ticks && !s.takesFrom(names[:number], draft, rest, done.ticks) {
			return name, done
		}
	}
	return "", nil
}

// takesFrom is whether one of the goals takes longer after the quick one than after only what is planned. The rest has both,
// and the ticks are those of the quick one.
func (s *search[W]) takesFrom(goals []string, draft, rest *Draft, ticks int) bool {
	for _, name := range goals {
		if s.isEndless(name) {
			continue
		}
		next := s.reach(draft, name)
		if next == nil { // there is no way to it now
			continue
		}
		if rest = s.reach(rest, name); rest == nil || rest.ticks > next.ticks+ticks {
			return true
		}
		draft = next
	}
	return false
}

// canAllBeDone is whether no step has to wait.
func (p *Plan) canAllBeDone() bool {
	waits := make([]bool, len(p.steps))
	for i, s := range p.steps {
		if p.waits(s, waits[:i]) {
			return false
		}
	}
	return true
}

// waits is whether the step cannot be done now, or needs one of those before that waits.
func (p *Plan) waits(s planned, before []bool) bool {
	return s.Wait > ShortWait || s.Leaves && p.stays || p.isDark && !s.Inside || s.needsOneOf(before)
}

func (p *Planner[W]) isEndless(name string) bool {
	return slices.ContainsFunc(p.goals, func(g goal[W]) bool { return g.name == name && g.endless })
}

// ---- what a plan has so far

// Draft is a plan that is being made.
type Draft struct {
	items []stock // by the number of the item: what no goal needs yet
	steps []planned
	ticks int
	uses  []int // earlier steps from which the way that is planned now takes something
}

type stock struct {
	count int32
	given int32 // so many of them come from steps, the others the bot has
	giver int32 // 1 + the last of those steps
}

type planned struct {
	Step
	from int   // it needs all steps from there on
	uses []int // and these
}

func (s planned) needsOneOf(steps []bool) bool {
	return slices.Contains(steps[s.from:], true) || slices.ContainsFunc(s.uses, func(k int) bool { return steps[k] })
}

func newDraft(q Question) *Draft {
	d := &Draft{items: make([]stock, len(gamedata.Items))}
	for item, count := range q.Has {
		d.items[numberOf(item)].count = int32(count)
	}
	return d
}

// copy that can be changed. The lists are cut, so that what is added to one does not get to the other.
func (d *Draft) copy() *Draft {
	return &Draft{slices.Clone(d.items), slices.Clip(d.steps), d.ticks, slices.Clip(d.uses)}
}

// here is the time of all that can be done before anything is looked for.
func (d *Draft) here() (ticks int) {
	waits := make([]bool, len(d.steps))
	for i, s := range d.steps {
		waits[i] = s.Search > 0 || s.needsOneOf(waits[:i])
		if !waits[i] {
			ticks += s.Ticks
		}
	}
	return ticks
}

// Planned is how many times the step is in the plan already. What is there only once, such as the things in a chest, is
// not planned again.
func (d *Draft) Planned(key string) (steps, count int) {
	for _, s := range d.steps {
		if s.Key == key {
			steps++
			count += s.Count
		}
	}
	return steps, count
}

type amount struct {
	item  int32
	count int32
	given int32 // of those
}

// take up to so many, of what there is the most, and first what the bot has: a new pickaxe that has to wait for the morning
// does not keep it from digging with the old one. It returns how many are missing.
func (d *Draft) take(items []int32, count int) (taken []amount, missing int) {
	for count > 0 {
		best := int32(-1)
		for _, item := range items {
			if d.items[item].count > 0 && (best < 0 || d.items[item].count > d.items[best].count) {
				best = item
			}
		}
		if best < 0 {
			break
		}
		from := &d.items[best]
		n := min(int32(count), from.count)
		given := max(0, n-(from.count-from.given))
		from.count -= n
		from.given -= given
		count -= int(n)
		taken = append(taken, amount{best, n, given})
		if given > 0 {
			d.uses = append(d.uses, int(from.giver)-1)
		}
	}
	return taken, count
}

func (d *Draft) give(amounts []Amount, giver int32) {
	for _, a := range amounts {
		to := &d.items[numberOf(a.Item)]
		to.count += int32(a.Count)
		if giver > 0 {
			to.given += int32(a.Count)
			to.giver = giver
		}
	}
}

func (d *Draft) add(step Step, from int) {
	d.steps = append(d.steps, planned{step, from, d.uses})
	d.ticks += step.Ticks
	d.give(step.Gives, int32(len(d.steps)))
}

// ---- what can be got at all

// known are the items that can be got from the world, or made from those and from what the bot has. The search leaves
// out the rest. Those that it only has are not among them.
func known(gathers map[string]bool, q Question) []bool {
	canGet := make([]bool, len(gamedata.Items))
	isThere := make([]bool, len(gamedata.Items))
	for item := range gathers {
		canGet[numberOf(item)], isThere[numberOf(item)] = true, true
	}
	for _, item := range q.Stored {
		canGet[numberOf(item)], isThere[numberOf(item)] = true, true
	}
	for item := range q.Has {
		isThere[numberOf(item)] = true
	}
	for isNew := true; isNew; {
		isNew = false
		for item, ways := range makings() {
			if !canGet[item] && slices.ContainsFunc(ways, func(m making) bool {
				return !slices.ContainsFunc(m.needs, func(n need) bool {
					return !slices.ContainsFunc(n.items, func(i int32) bool { return isThere[i] })
				})
			}) {
				canGet[item], isThere[item], isNew = true, true, true
			}
		}
	}
	return canGet
}

var tableNumber = sync.OnceValue(func() []int32 { return []int32{numberOf(Table)} })
