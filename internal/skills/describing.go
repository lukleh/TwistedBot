package skills

import (
	"maps"
	"slices"
	"time"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// What the skills write to the debug log. It only says what they have decided, with the same functions that decide.

const (
	watchedFrom  = 40 // blocks, the mobs that a fight lists
	mostWatched  = 16
	cellsShown   = 12 // of the way of a runner
	closeToGoal  = 8  // blocks; that there is no way to something so near is worth a scene
	placesInCode = 5
)

// noted is what a combat has decided in this tick.
type noted struct {
	step         string // what the bot does and why
	target       int    // entity, 0 for none
	chance       chance
	isAside      bool // it takes a step of its own and not one of the way
	harm, unease float64
	wayHarm      float64
	wayUnease    float64
	hasWay       bool
}

// describe one tick of the combat: whom the bot sees, who of them counts and why, and what it does about that.
func (c *combat) describe(keys physics.Keys) {
	if !logbook.IsDebugging() {
		return
	}
	b, n := c.j.Bot, &c.noted
	r := logbook.Debug("fight").Text("what", c.what).Text("step", n.step).Point("at", b.Body.Position).Num("health", healthOf(b))
	if n.target != 0 {
		r.Int("target", n.target)
	}
	c.listMobs(r)
	r.Bool("can_win", n.chance.wins).Known("chance", n.chance.why).Num("loses", n.chance.loss).Num("reserve", n.chance.reserve)
	r.Num("direction_x", keys.Direction.X).Num("direction_z", keys.Direction.Z).Bool("sprint", keys.Sprint).Bool("jump", keys.Jump)
	r.Num("harm", n.harm).Num("unease", n.unease)
	if n.hasWay {
		r.Num("way_harm", n.wayHarm).Num("way_unease", n.wayUnease).Bool("aside", n.isAside)
	}
	if c.run != nil {
		ahead := c.run.way[min(c.run.next, len(c.run.way)):]
		r.Cells("way", ahead[:min(len(ahead), cellsShown)]).Int("way_left", len(ahead))
	}
	r.Bool("searches", c.search != nil).Int("arrows", len(c.d.arrows)).Int("blow_ago", b.Ticks-c.d.lastBlow).End()
	c.noted = noted{chance: n.chance}
}

// judged is a mob, whether it counts, and why.
type judged struct {
	foe
	isDanger bool
	why      string
}

// judgeAll right when the bot decides: what it does then can change the reasons.
func (c *combat) judgeAll() {
	c.judged = c.judged[:0]
	if !logbook.IsDebugging() {
		return
	}
	b := c.j.Bot
	for _, e := range b.Entities.Near(b.Body.Position, watchedFrom) {
		if f, isDanger, why := c.judge(e); why != "" && len(c.judged) < mostWatched {
			c.judged = append(c.judged, judged{f, isDanger, why})
		}
	}
}

// listMobs also those that do not count, with the reason.
func (c *combat) listMobs(r *logbook.Record) {
	b, all := c.j.Bot, c.judged
	r.Each("mobs", len(all), func(i int, r *logbook.Record) {
		m := &all[i]
		known := c.d.about(m.Entity)
		r.Int("id", m.ID).Text("name", m.Name).Point("at", m.Position()).Num("distance", m.distance).
			Bool("seen", sees(&b.Grid.View, b.Body.Eyes(), m.Position(), m.kind)).Bool("danger", m.isDanger).Text("why", m.why)
		if left := known.harmlessUntil - b.Ticks; left > 0 {
			r.Int("harmless_for", left)
		}
		if known.flightsUntil > b.Ticks {
			r.Int("flights", known.flights)
		}
		if c.followers[m.ID] {
			r.Bool("follows", true)
		}
		if known.swelling > 0 {
			r.Int("swelling", known.swelling)
		}
		if draws := b.Ticks - known.drawsSince; m.kind.shoots && known.drawsSince > 0 && draws > 0 {
			r.Int("draws", draws)
		}
	})
}

// describeEnd of the combat, with the mobs for which it does not go on.
func (c *combat) describeEnd(why string) {
	if !logbook.IsDebugging() {
		return
	}
	b := c.j.Bot
	r := logbook.Debug("fight").Text("what", c.what).Text("step", "ends: "+why).Point("at", b.Body.Position).Num("health", healthOf(b))
	c.listMobs(r)
	r.End()
}

// describeWork is for work with the hands on a block. The returned function is for defer.
func describeWork(j *bot.Job, kind string, cell geom.Cell, item string) (done func(failed *routine.Failed)) {
	if !logbook.IsDebugging() {
		return func(*routine.Failed) {}
	}
	b, began := j.Bot, j.Bot.Ticks
	was, held, from := b.Grid.At(cell).String(), "", b.Body.Position
	return func(failed *routine.Failed) {
		if stack := b.Inventory.Held(); !stack.IsEmpty() {
			held = stack.Name()
		}
		result, detail := "done", ""
		if failed != nil {
			result, detail = string(failed.Reason), failed.Detail
		}
		logbook.Debug(kind).Cell("cell", cell).Text("was", was).Text("now", b.Grid.At(cell).String()).Known("item", item).
			Text("with", held).Text("result", result).Known("detail", detail).Int("began", began).Int("ticks", b.Ticks-began).
			Point("from", from).Text("code", j.Place(placesInCode)).End()
	}
}

// described runs the work and writes how it has ended, also when the job is closed in the middle.
func described(j *bot.Job, kind string, cell geom.Cell, item string, work func()) {
	done, failed := describeWork(j, kind, cell, item), &routine.Failed{Reason: routine.Cancelled, Detail: "the job has ended"}
	defer func() { done(failed) }()
	if failed = routine.Try(work); failed != nil {
		panic(failed)
	}
}

// lookedFor is what wayToLook has found out.
type lookedFor struct {
	couldHide bool
	beside    geom.Cell // the cell that leads to a goal and has something unseen beside it
	reached   int
	places    int     // to look from, each of them better than those before
	best      float64 // price of the way there and on to the goal
	most      float64
}

func (l *lookedFor) describe(from geom.Cell, goals, looked, way []geom.Cell) {
	if !logbook.IsDebugging() {
		return
	}
	r := logbook.Debug("look").Cell("from", from).Cells("goals", goals[:min(len(goals), mostWatched)]).Cells("looked", looked)
	switch {
	case !l.couldHide:
		r.Text("why", "all around the goals has been seen, there is no way")
	case way == nil && l.places == 0:
		r.Text("why", "there is no place that it has not looked from and where something unseen is near")
	case way == nil:
		r.Text("why", "the nearest place to look from is too far")
	default:
		r.Text("why", "something that leads to the goal is beside what it has not seen").Cell("to", way[len(way)-1]).Int("length", len(way))
	}
	if l.couldHide {
		r.Cell("unseen_beside", l.beside).Int("reached", l.reached).Int("places", l.places).Num("price", l.best).Num("most", l.most)
	}
	r.End()
}

// describePlan with what each step costs, the other ways to each goal, and what it has not tried because it did not work
// just now.
func describePlan(made *plan.Plan, question plan.Question, took time.Duration) {
	if !logbook.IsDebugging() {
		return
	}
	r := logbook.Debug("plan").Texts("for", made.For).Int("ticks", made.Ticks).Int("trials", made.Trials).
		Num("ms", took.Seconds()*1000).Bool("stays", question.Stays)
	if next, ok := made.Next(); ok {
		r.Text("next", next.String())
	}
	steps := made.Steps()
	r.Each("steps", len(steps), func(i int, r *logbook.Record) {
		r.Text("step", steps[i].String()).Int("ticks", steps[i].Ticks)
		if steps[i].Wait > 0 {
			r.Int("wait", steps[i].Wait)
		}
	})
	r.Each("ways", len(made.Tried), func(i int, r *logbook.Record) {
		t := &made.Tried[i]
		r.Text("goal", t.Goal).Text("way", t.Way.String())
		if t.Ticks >= 0 {
			r.Int("ticks", t.Ticks)
		} else {
			r.Text("why", "not possible now, or not shorter than the one before")
		}
	})
	r.Texts("no_way", made.NoWay).Texts("refused", slices.Sorted(maps.Keys(question.Refused))).End()
}

// sceneWithoutWay is for a goal so near that the bot should have got there.
func sceneWithoutWay(j *bot.Job, query *path.Query, result path.Result) {
	if result.Outcome != path.NoWay && result.Outcome != path.GaveUp || !logbook.IsDebugging() {
		return
	}
	nearest := geom.Cell{}
	for i, goal := range query.Goals {
		if i == 0 || goal.Distance(query.Start) < nearest.Distance(query.Start) {
			nearest = goal
		}
	}
	if len(query.Goals) > 0 && nearest.Distance(query.Start) <= closeToGoal {
		j.Bot.Scene("no way", result.Outcome.String()+" from "+query.Start.String()+" to "+nearest.String(), nearest)
	}
}
