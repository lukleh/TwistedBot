package skills

import (
	"context"
	"strings"
	"time"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Living alone: the bot asks its planner what to do next, does it, and asks again. At night it does what is under a roof or
// under the ground, and only when there is nothing of that it sleeps. See night.go for how it gets there.

var (
	livingLog   = logbook.Log("LIVING")
	planningLog = logbook.Log("PLANNING")
)

const (
	refusedTicks = 300  // until the bot tries again what did not work, twice as long after each time
	mostRefused  = 4800 // ticks
	otherPlace   = 32   // blocks; there it is worth a new try
	restTicks    = 40   // when there is nothing at all to do
)

// living is what the bot remembers of its life.
type living struct {
	planner  *plan.Planner[facts]
	refused  map[string]refusedStep // by the key of the step
	searches map[string]*search     // for what was not here
	step     *underway              // nil between two of them
	driven   map[string]drivenFrom  // by the key of the step
	finds    finds
}

// search for a place where the step can be done.
type search struct {
	isMissing bool     // here
	from, at  geom.Vec // where the bot has begun to try, and where it has given up
	since     int      // ticks; when it was missing
	failed    int      // legs of a way after which it was not there, or that it has not even done
	looked    int      // when the last one has ended, or when the bot has wanted it for the first time
}

type refusedStep struct {
	until, ticks int
	at           geom.Vec
}

func livingOf(b *bot.Bot) *living {
	l := bot.State[living](b)
	if l.planner == nil {
		l.planner, l.refused, l.searches = newPlanner(), map[string]refusedStep{}, map[string]*search{}
		l.driven = map[string]drivenFrom{}
	}
	return l
}

// plannerOf the bot. Plugins add goals and sources to it.
func plannerOf(b *bot.Bot) *plan.Planner[facts] { return livingOf(b).planner }

// refuse the step for some time.
func (l *living) refuse(b *bot.Bot, key string) {
	ticks := refusedTicks
	if before, ok := l.refused[key]; ok && before.at.Distance(b.Body.Position) < otherPlace {
		ticks = min(2*before.ticks, mostRefused)
	}
	l.refused[key] = refusedStep{b.Ticks + ticks, ticks, b.Body.Position}
}

func (l *living) refusedNow(b *bot.Bot) map[string]bool {
	keys := map[string]bool{}
	for key, r := range l.refused {
		if r.until > b.Ticks {
			keys[key] = true
		}
	}
	return keys
}

func (l *living) searchFor(b *bot.Bot, key string) *search {
	if l.searches[key] == nil {
		l.searches[key] = &search{looked: b.Ticks}
	}
	return l.searches[key]
}

// misses it: the place is what is wrong. There are no trees, or there is no room for a table. The planner knows that until
// the bot has gone elsewhere, for this or for something else. Where it has begun is not elsewhere: once it gave up at the
// end of its stairs, 40 blocks below its home, and at home it tried the same again, for 7 minutes.
func (l *living) misses(b *bot.Bot, key string, from geom.Vec) {
	s := l.searchFor(b, key)
	s.isMissing, s.from, s.at, s.since = true, from, b.Body.Position, b.Ticks
}

// hasLooked for them, one leg of a way. Whether something is there now shows when the bot plans and tries again. A leg that
// it has not done counts too, so that it does not try for ever, but then what was missing still is.
func (l *living) hasLooked(b *bot.Bot, keys []string, isDone bool) {
	for _, key := range keys {
		s := l.searchFor(b, key)
		s.isMissing, s.looked = s.isMissing && !isDone, b.Ticks
		s.failed++
	}
}

// searchesNow, as the planner wants to know them.
func (l *living) searchesNow(b *bot.Bot) map[string]plan.Search {
	out := map[string]plan.Search{}
	for key, s := range l.searches {
		ticks := b.Ticks - s.since
		away := min(s.from.Distance(b.Body.Position), s.at.Distance(b.Body.Position))
		isElsewhere := away >= otherPlace && ticks >= min(refusedTicks<<min(s.failed, 4), mostRefused)
		out[key] = plan.Search{Missing: s.isMissing && !isElsewhere && ticks < mostRefused, Failed: s.failed,
			Rested: b.Ticks - s.looked}
	}
	return out
}

// Living is the plugin with the command "live".
func Living(b *bot.Bot) {
	housingOf(b).meanwhile = workInside
	b.Command(bot.Command{Verb: "live", Do: func([]string) { b.Jobs.Give(Live()) },
		Help: []string{"bot lives on its own: gets wood, tools, food and a bed, and is safe at night"}})
}

// Live on its own: goals, the most important one first, and always something to do.
func Live() bot.Order {
	return bot.Order{Skill: liveAlone, Title: liveAlone, GoesOn: true, Run: live}
}

func live(j *bot.Job) {
	for {
		j.LookAfterItself()
		if !isTimeToGoIn(j.Bot) { // then only from under the ground, and it does not go out there
			known := len(placesOf(j.Bot).losses)
			if failed := routine.Try(func() { fetchThings(j) }); failed != nil {
				livingLog.Msg("I do not get my things: %s", failed.Detail)
			}
			if len(placesOf(j.Bot).losses) < known { // the next ones are often near there, and do not lie for ever
				continue
			}
		}
		if !liveOn(j) {
			if isTimeToGoIn(j.Bot) {
				restAtNight(j)
			} else {
				rest(j)
			}
		}
		j.Tick()
	}
}

func rest(j *bot.Job) {
	defer j.Doing("rest, there is nothing that I could do now")()
	j.Wait(restTicks)
}

// restAtNight in a bed or in a hut. Without any of that it waits where it is, and tries it again.
func restAtNight(j *bot.Job) {
	failed := routine.Try(func() {
		defer j.OnlyStaying()()
		spendNight(j)
	})
	if failed != nil {
		livingLog.Msg("no rest at night: %s", failed.Detail)
		j.WaitAfter(retryTicks, "%s", failed.Detail)
	}
}

// workInside is one step while it is closed in.
func workInside(j *bot.Job) {
	if !isAlone(j.Bot) || !liveOn(j) {
		routine.Fail(routine.NotFound, "there is nothing that I could do in here")
	}
}

// hasWork is whether there is a step for it now, if it was in another place.
func hasWork(j *bot.Job, place func(*facts)) bool {
	if !isAlone(j.Bot) {
		return false
	}
	now := factsOf(j.Bot)
	place(&now)
	_, ok := makePlan(j, nil, now).Next()
	return ok
}

// liveOn does one step. False when there is none now.
func liveOn(j *bot.Job) bool {
	b, l, interruptions, begun := j.Bot, livingOf(j.Bot), j.Interruptions, newUnderway(j)
	step, gain := l.finds.take(j)
	now := factsOf(b)
	made := makePlan(j, nil, now)
	if j.Interruptions > interruptions { // it was made for how things were before
		return true
	}
	// What it makes in a moment goes before a find: with three diamonds it makes its pickaxe, and digs the others with that.
	planned, ok := made.Next()
	if makesNow := ok && planned.Ticks <= ticksToFindNow && strings.HasPrefix(planned.Key, "craft"); gain > 0 && !makesNow {
		livingLog.Msg("next: %v, the first of 1 steps, %d ticks there and back", step, step.Ticks)
	} else if !ok {
		return false
	} else {
		step, gain = waitsInstead(b, now, planned, made.Steps()), 0
		livingLog.Msg("next: %v, the first of %d steps", step, len(made.Steps()))
		for _, wanted := range made.Steps() {
			if wanted.Search > 0 {
				l.searchFor(b, wanted.Key)
			}
		}
	}
	if len(step.LooksFor) > 0 { // tools/evaluate/logs.py reads it
		livingLog.Msg("I look for %s", strings.Join(step.LooksFor, ", "))
	}
	ticks, from, fought, before, failed := j.Ticks, b.Body.Position, dangersOf(b).fought, l.step, (*routine.Failed)(nil)
	why, hasLeft := routine.Leaving(func() {
		begun.gives, begun.gain, begun.leadsToDanger = step.Gives, gain, step.Danger > 0
		l.step = begun
		defer func() { l.step = before }() // a step of the night is done within one of the day
		failed = routine.Try(func() {
			if gain == 0 && goesAway(step) { // from a find it comes back, and only that is in its price
				takeWhatItPlaced(j)
			}
			doStep(j, step)
		})
	})
	if hasLeft {
		livingLog.Msg("left: %v, after %d ticks: %s", step, j.Ticks-ticks, why)
		// Who has won is not driven off.
		if j.Interruptions-interruptions <= dangersOf(b).fought-fought || !l.countDrivenOff(b, step.Key) {
			return true
		}
		failed = &routine.Failed{Reason: routine.Danger, Detail: "a danger has driven me off it again and again"}
	}
	l.hasLooked(b, step.LooksFor, failed == nil)
	if failed != nil {
		livingLog.Msg("%v: %s", step, failed.Detail)
		if len(step.LooksFor) > 0 { // the next leg goes to another side; without any, long work would begin, also in hunger
			j.Wait(restTicks)
		} else if step.Elsewhere > 0 && (failed.Reason == routine.NotFound || failed.Reason == routine.NoPath) {
			l.misses(b, step.Key, from)
		} else {
			l.refuse(b, step.Key)
		}
		return true
	}
	delete(l.searches, step.Key)
	delete(l.refused, step.Key)
	delete(l.driven, step.Key)
	livingLog.Msg("done: %v, after %d ticks", step, j.Ticks-ticks)
	return true
}

// makePlan for the goals, or for all of them when they are nil, with what the bot has now. On another thread.
//
// When it is hurt and cannot heal, only food counts. At night that means to rest. By day it goes on with the other
// goals when there is no way to food, and does not stand there.
func makePlan(j *bot.Job, goals []string, now facts) *plan.Plan {
	defer j.Doing("plan")()
	b := j.Bot
	planner, question := plannerOf(b), questionOf(b, goals)
	if goals == nil && now.isWeak {
		made := makePlan(j, []string{"hunger"}, now)
		if _, ok := made.Next(); ok || question.Dark > 0 {
			return made
		}
	}
	question.Table, question.HasTable, question.Safer = now.hasWorkshop(), now.stands[aTable], now.safer
	now.refused, now.searches, question.Stored = question.Refused, question.Searches, now.stored()
	var took time.Duration
	made := routine.Compute(j.Routine, func(ctx context.Context) *plan.Plan {
		begin := time.Now()
		defer func() { took = time.Since(begin) }()
		return planner.Make(ctx, now, question)
	}).Result()
	for _, bug := range made.Bugs {
		planningLog.Msg("bug %s", bug)
	}
	planningLog.Msg("plan: %v; %d ways in %.1f ms", made, made.Trials, took.Seconds()*1000)
	describePlan(made, question, took)
	return made
}

func questionOf(b *bot.Bot, goals []string) plan.Question {
	q := plan.Question{Has: map[string]int{}, Special: map[string]int{}, Refused: livingOf(b).refusedNow(b), Goals: goals,
		Searches: livingOf(b).searchesNow(b), Together: len(basicGoals), Stays: hasToStay(b),
		Late: b.Dimension.Name == overworld && isEvening(b)}
	if isAlone(b) && (isTimeToGoIn(b) || housingOf(b).isInUse) { // also by day when it is closed in to get well
		now, _ := timeOfDay(b)
		q.Dark = max(1, lightTicks-now)
	}
	for _, slot := range b.Inventory.Occupied() {
		if stack := b.Inventory.Slots[slot]; isPlain(stack) {
			q.Has[stack.Name()] += stack.Count
		} else {
			q.Special[stack.Name()] += stack.Count
		}
	}
	return q
}

// doStep fails when it was of no use at all.
func doStep(j *bot.Job, step plan.Step) {
	before := heldOf(j.Bot, step.Gives)
	failed := routine.Try(func() { step.Do(step.Count).Run(j) })
	if failed == nil {
		return
	}
	if heldOf(j.Bot, step.Gives) <= before { // only that tells whether it was of use
		panic(failed)
	}
	livingLog.Msg("a part of it is done: %s", failed.Detail)
}
