package skills

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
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
	aside        string // why it takes a step of its own and not one of the way that it has
	dropped      string // why it has no use for its way any more
	harm, unease float64
	wayHarm      float64
	wayUnease    float64
	hasWay       bool
	shooting     float64 // what it would cost to draw the bow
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
	r.Bool("has_shield", canBlock(b)).Bool("shield_up", c.raisedAt > 0)
	if c.shot != nil {
		r.Int("shot_at", c.shot.foe.ID).Num("shot_worth", c.shot.worth()).Num("shooting", n.shooting).Int("drawn", c.drawnTicks())
	}
	r.Num("harm", n.harm).Num("unease", n.unease)
	if n.hasWay {
		r.Num("way_harm", n.wayHarm).Num("way_unease", n.wayUnease).Known("aside", n.aside)
	}
	r.Known("dropped", n.dropped)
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
		m.describe(b, r)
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
		if loaded := b.Ticks - known.loadedSince; known.loadedSince > 0 && loaded > 0 {
			r.Int("loaded", loaded)
		}
	})
}

func (m *judged) describe(b *bot.Bot, r *logbook.Record) {
	r.Int("id", m.ID).Text("name", m.Name).Point("at", m.Position()).Num("distance", m.distance)
	if health, ok := m.Data["health"].(float64); ok { // the server does not say it as long as it is whole
		r.Num("health", health)
	}
	r.Bool("seen", sees(&b.Grid.View, b.Body.Eyes(), m.Position(), m.kind)).Bool("danger", m.isDanger).Text("why", m.why)
}

const (
	watchTicks = 20 // between two records of the watch when nothing has changed
	watchNear  = 24 // blocks; those farther away are not worth it
)

// watching is what the last record of the watch was.
type watching struct {
	key string
	at  int // tick
}

// describeWatch is for the time without a fight: whom the alarm has looked at, and why it was quiet about them.
func describeWatch(b *bot.Bot) {
	if !logbook.IsDebugging() {
		return
	}
	var all []judged
	key := ""
	for _, e := range b.Entities.All() {
		if e.Position().Distance(b.Body.Position) > watchNear || len(all) == mostWatched {
			continue
		}
		if f, isDanger, why := judge(b, e, 0, nil); why != "" {
			all = append(all, judged{f, isDanger, why})
			key += strconv.Itoa(e.ID) + why
		}
	}
	w := bot.State[watching](b)
	if len(all) == 0 || key == w.key && b.Ticks-w.at < watchTicks {
		return
	}
	*w = watching{key, b.Ticks}
	logbook.Debug("watch").Point("at", b.Body.Position).Num("health", healthOf(b)).
		Each("mobs", len(all), func(i int, r *logbook.Record) { all[i].describe(b, r) }).End()
}

// describeBlow of the bot. Whether it has done anything is in the health of the mob, and in a record "hurt".
func describeBlow(b *bot.Bot, e *bot.Entity, kind *mobKind, since int) {
	if !logbook.IsDebugging() {
		return
	}
	r := logbook.Debug("blow").Int("id", e.ID).Text("name", e.Name).Num("distance", distanceBetween(b.Body.Eyes(), e, kind)).
		Text("with", b.Inventory.Held().String()).Int("blow_ago", since)
	if health, ok := e.Data["health"].(float64); ok {
		r.Num("health", health)
	}
	r.End()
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

// describe that a danger has driven the bot off its way, and whether it had got nearer to the goal than before.
func (d *drivenOff) describe(most int, failed *routine.Failed) {
	if !logbook.IsDebugging() {
		return
	}
	r := logbook.Debug("driven_off").Int("times", d.times).Int("most", most).Num("nearest", d.nearest)
	if !math.IsInf(d.before, 1) {
		r.Num("before", d.before)
	}
	r.Text("why", failed.Detail).End()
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

// describeClick on a block. The returned function is for defer: it also says when the server has not answered, or when the
// block and the one before it are as they were. A window that opens changes none of them.
func describeClick(j *bot.Job, on touch, sneaks bool, number int) (done func()) {
	if !logbook.IsDebugging() {
		return func() {}
	}
	b, began, before := j.Bot, j.Bot.Ticks, on.cell.Add(normals[on.face])
	was, wasBefore, with := b.Grid.At(on.cell), b.Grid.At(before), b.Inventory.Held().String()
	return func() {
		now, nowBefore, result := b.Grid.At(on.cell), b.Grid.At(before), "nothing has changed at the block"
		switch {
		case b.Acknowledged < number:
			result = "no answer"
		case now != was:
			result = "the block has changed"
		case nowBefore != wasBefore:
			result = "the block before it has changed"
		}
		logbook.Debug("click").Cell("cell", on.cell).Text("was", was.String()).Text("now", now.String()).
			Cell("before", before).Text("before_was", wasBefore.String()).Text("before_now", nowBefore.String()).
			Text("with", with).Bool("sneaks", sneaks).Text("result", result).Int("began", began).Int("ticks", b.Ticks-began).End()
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

const (
	mostDigNotes   = 60
	mostWantedSaid = 30
	wouldClose     = "a way would be closed"
)

// digNotes are the steps that a search for something to dig has refused, those near its start first.
type digNotes struct {
	refused []refusedDig
	count   int
}

type refusedDig struct {
	from, to geom.Cell
	no       noDig
	block    string
}

func newDigNotes() *digNotes {
	if !logbook.IsDebugging() {
		return nil
	}
	return &digNotes{}
}

func (n *digNotes) add(view *grid.View, from, to geom.Cell, no noDig) {
	if n == nil {
		return
	}
	if n.count++; len(n.refused) < mostDigNotes {
		n.refused = append(n.refused, refusedDig{from, to, no, view.At(no.at).String()})
	}
}

// write them with the result. More adds other fields, or is nil.
func (n *digNotes) write(what string, start geom.Cell, result string, looked int, more func(r *logbook.Record)) {
	if n == nil {
		return
	}
	r := logbook.Debug("dig_plan").Text("what", what).Cell("start", start).Text("result", result).Int("looked", looked)
	if more != nil && r != nil {
		more(r)
	}
	r.Each("refused", len(n.refused), func(i int, r *logbook.Record) {
		d := &n.refused[i]
		r.Cell("from", d.from).Cell("to", d.to).Text("why", d.no.String()).Cell("at", d.no.at).Text("block", d.block)
	}).Int("refused_count", n.count).End()
}

func (n *digNotes) writeWayOut(what string, start geom.Cell, looked, room int, way []dugStep) {
	result := "found"
	if len(way) == 0 {
		result = "none"
	}
	n.write(what, start, result, looked, func(r *logbook.Record) {
		r.Int("room", room).Each("steps", len(way), func(i int, r *logbook.Record) {
			r.Cell("to", way[i].to).Cells("dig", way[i].dig)
		})
	})
}

// describe a search for steps to dig.
func (q digSearch) describe(s *soil, way []digStep, looked int) {
	if q.notes == nil {
		return
	}
	what, result, start := "stairs down", "none", geom.Cell{}
	if q.targets != nil {
		what = "a tunnel"
	}
	switch {
	case q.targets == nil && len(way) > 0 && way[0].from.Y-way[len(way)-1].to.Y < enoughDeeper:
		result = "they end soon, but there are no better ones"
	case len(way) > 0:
		result = "found"
	case looked >= mostTunnels:
		result = "none among as many as it looks at"
	}
	if len(q.seeds) > 0 {
		start = q.seeds[0].cell
	}
	q.notes.write(what, start, result, looked, func(r *logbook.Record) {
		r.Int("seeds", len(q.seeds)).Cells("targets", slices.SortedFunc(maps.Keys(q.targets), func(a, b geom.Cell) int {
			return cmp.Or(cmp.Compare(a.Distance(start), b.Distance(start)), cmp.Compare(a.X, b.X), cmp.Compare(a.Y, b.Y), cmp.Compare(a.Z, b.Z))
		})).Each("steps", len(way), func(i int, r *logbook.Record) {
			r.Cell("from", way[i].from).Cell("to", way[i].to).Text("below", s.At(way[i].to.Offset(0, -1, 0)).String())
		})
	})
}

// groundNotes are what a look for something in the ground has found out.
type groundNotes struct {
	wanted  []geom.Cell
	left    []refusedDig
	count   int
	reached int
	isWhole bool
}

func (n *groundNotes) sees(wanted []geom.Cell) {
	if n != nil {
		n.wanted = wanted
	}
}

func (n *groundNotes) gets(near *path.Reach) {
	if n != nil {
		n.reached, n.isWhole = near.Len(), near.IsWhole
	}
}

// leavesOut a block that would have what the bot wants.
func (n *groundNotes) leavesOut(view *grid.View, cell geom.Cell, no noDig) {
	if n == nil {
		return
	}
	if n.count++; len(n.left) < mostDigNotes {
		n.left = append(n.left, refusedDig{to: cell, no: no, block: view.At(no.at).String()})
	}
}

// describe what the look has decided, and which blocks it has left out.
func (l *look) describe(out found) {
	n, decides := l.notes, "nothing, there is nothing that it could dig"
	switch p := out.plan; {
	case p == nil && l.down == nil:
		decides = "nothing, and it digs no stairs for this, or has dug enough"
	case p == nil:
	case p.mine != nil:
		decides = "go to the old mine at " + p.mine.String()
	case p.steps != nil && p == l.begun:
		decides = "go on with the steps to " + p.steps[len(p.steps)-1].to.String()
	case p.isStairs:
		decides = "dig stairs from " + p.steps[0].from.String()
	case p.isLevel:
		decides = "dig a level tunnel to look for it, from " + p.steps[0].from.String()
	case p.steps != nil:
		decides = "dig a tunnel from " + p.steps[0].from.String()
	default:
		decides = "dig " + l.soil.At(p.block).Name + " at " + p.block.String()
	}
	r := logbook.Debug("ground").Texts("for", l.from).Cell("start", l.start).Text("decides", decides)
	if out.plan != nil {
		r.Cells("stands", out.plan.stands)
	}
	r.Int("reached", n.reached).Bool("whole", n.isWhole).Int("wanted_count", len(n.wanted)).
		Cells("wanted", n.wanted[:min(len(n.wanted), mostWantedSaid)]).
		Each("left_out", len(n.left), func(i int, r *logbook.Record) {
			d := &n.left[i]
			r.Cell("cell", d.to).Text("why", d.no.String()).Cell("at", d.no.at).Text("block", d.block)
		}).Int("left_out_count", n.count).End()
}

// describeFinds with what each is worth, and why the bot does not get it.
func describeFinds(all []find, from geom.Cell, took time.Duration) {
	if !logbook.IsDebugging() {
		return
	}
	logbook.Debug("finds").Cell("from", from).Num("ms", took.Seconds()*1000).Int("count", len(all)).
		Each("all", min(len(all), mostFindsSaid), func(i int, r *logbook.Record) {
			f := &all[i]
			r.Text("item", f.item).Int("count", f.count).Cell("at", f.cells[0]).Int("seen", f.seen)
			if f.count > 0 {
				r.Int("worth", int(f.worth)).Int("ticks", f.ticks)
			}
			if f.plan != nil {
				r.Cell("block", f.plan.block).Num("way", f.plan.way)
			}
			if f.isInDark && f.danger > 0 {
				r.Int("danger", f.priceOf(f.danger))
			}
			r.Known("why_not", f.why)
		}).End()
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
		Num("ms", took.Seconds()*1000).Bool("stays", question.Stays).Int("dark", question.Dark)
	if next, ok := made.Next(); ok {
		r.Text("next", next.String())
	}
	steps := made.Steps()
	r.Each("steps", len(steps), func(i int, r *logbook.Record) {
		r.Text("step", steps[i].String()).Int("ticks", steps[i].Ticks)
		if steps[i].Wait > 0 {
			r.Int("wait", steps[i].Wait)
		}
		if steps[i].Danger > 0 {
			r.Int("danger", steps[i].Danger)
		}
		if question.Dark > 0 {
			r.Bool("inside", steps[i].Inside)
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
