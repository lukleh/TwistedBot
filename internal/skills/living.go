package skills

import (
	"context"
	"time"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/plan"
	"github.com/lukleh/TwistedBot/internal/routine"
)

// Living alone: the bot asks its planner what to do next, does it, and asks again. The night is a need, see Upkeep.

var (
	livingLog   = logbook.Log("LIVING")
	planningLog = logbook.Log("PLANNING")
)

const (
	refusedTicks = 300  // until the bot tries again what did not work, twice as long after each time
	mostRefused  = 4800 // ticks
	otherPlace   = 32   // blocks; there it is worth a new try
	mostSearches = 3    // legs of a way to another place, before the bot does something else
	restTicks    = 40   // when there is nothing at all to do
)

// living is what the bot remembers of its life.
type living struct {
	planner  *plan.Planner[facts]
	refused  map[string]refusedStep // by the key of the step
	searches map[string]int         // how often it has looked elsewhere for the step
}

type refusedStep struct {
	until, ticks int
	at           geom.Vec
}

func livingOf(b *bot.Bot) *living {
	l := bot.State[living](b)
	if l.planner == nil {
		l.planner, l.refused, l.searches = newPlanner(), map[string]refusedStep{}, map[string]int{}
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

// Living is the plugin with the command "live".
func Living(b *bot.Bot) {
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
		if _, lies := placesOf(j.Bot).find(j.Bot, whereDied); lies && !isDark(j.Bot) {
			if failed := routine.Try(func() { fetchThings(j) }); failed != nil {
				livingLog.Msg("I do not get my things: %s", failed.Detail)
			}
		}
		liveOn(j)
		j.Tick()
	}
}

// liveOn does one step.
func liveOn(j *bot.Job) {
	b, l := j.Bot, livingOf(j.Bot)
	made := makePlan(j, nil)
	step, ok := made.Next()
	if !ok {
		defer j.Doing("rest, there is nothing that I could do now")()
		j.Wait(restTicks)
		return
	}
	livingLog.Msg("next: %v, the first of %d steps", step, len(made.Steps()))
	ticks := j.Ticks
	if failed := routine.Try(func() { doStep(j, step) }); failed != nil {
		livingLog.Msg("%v: %s", step, failed.Detail)
		if !l.looksElsewhere(j, made, step, failed) {
			delete(l.searches, step.Key)
			l.refuse(b, step.Key)
		}
		return
	}
	delete(l.searches, step.Key)
	delete(l.refused, step.Key)
	livingLog.Msg("done: %v, after %d ticks", step, j.Ticks-ticks)
}

// makePlan for the goals, or for all of them when they are nil, with what the bot has now. On another thread.
func makePlan(j *bot.Job, goals []string) *plan.Plan {
	defer j.Doing("plan")()
	b := j.Bot
	planner, now, question := plannerOf(b), factsOf(b), questionOf(b, goals)
	now.refused, question.Stored = question.Refused, now.stored()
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
		Together: len(basicGoals), Stays: hasToStay(b)}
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

// looksElsewhere goes on some way when the place is what is wrong: there are no trees, or there is no room for a table.
// After each part of the way the bot plans again, because it may have found something better, or got it from a player.
func (l *living) looksElsewhere(j *bot.Job, made *plan.Plan, step plan.Step, failed *routine.Failed) bool {
	isPlace := failed.Reason == routine.NotFound || failed.Reason == routine.NoPath
	// It does not leave for a few more logs in its stock. When there is nothing else to do it looks for new land anyway.
	if !isPlace || !step.Elsewhere || made.For[0] == "stock" || l.searches[step.Key] == mostSearches || hasToStay(j.Bot) {
		return false
	}
	l.searches[step.Key]++
	return routine.Try(func() { explore(j) }) == nil
}
