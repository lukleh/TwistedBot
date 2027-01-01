package bot

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
	"github.com/lukleh/TwistedBot/internal/routine"
)

const (
	arrivalTicks = 20 // until the bot has also received the players and signs around it
	maxDeaths    = 3  // who dies so many times in five minutes does not try it again
	deathsTicks  = 6000
	history      = 50
	quietTicks   = 600
	patience     = 200 // ticks after a need that could not be met
	afterBug     = 100 // ticks, so that a bug that comes at once each time does not fill the log
)

var jobsLog = logbook.Log("JOBS")

// Order is something for the bot to do. A skill is a function that makes one:
//
//	func Wave(name string) bot.Order {
//		return bot.Order{Skill: "wave", Args: map[string]any{"name": name}, Title: "wave at " + name,
//			Run: func(j *bot.Job) { ... }}
//	}
//
// Run does it from the start to the end, see package routine. It may be run more than once: after the bot has died or
// was not connected, it starts again.
type Order struct {
	Skill          string // its name
	Args           any    // for the file with the attempts
	Title          string // what the bot is doing, such as "follow"
	Run            func(*Job)
	NeedsCommander bool // nothing to do when they are not around
	Patience       int  // ticks to wait for them when it starts again, 0 for ever
	GoesOn         bool // after any number of deaths
}

// given is an order and what has happened with it.
type given struct {
	Order
	isCommand  bool
	isResuming bool // it was given before the bot has died, reconnected...
	hasStarted bool
	waited     int // ticks for the commander
	deaths     []int
	walked     map[geom.Cell]bool // for the way back
}

// Outcome is what the bot can learn from later: what it has tried, how long it took and how it ended.
type Outcome struct {
	Order
	Reason routine.Reason // empty when it was done
	Detail string
	Ticks  int
}

// Job is one run of an order. Only the job that runs may move the bot, look around or use its hands.
type Job struct {
	*routine.Routine
	Bot           *Bot
	Interruptions int // by what goes before everything else; the bot is somewhere else after each

	order          *given
	isUrgent       bool // because of an alarm
	busyWithItself bool
	dimension      string // in the last tick
	position       geom.Vec
}

// Walked are the cells where the bot was while it had this order.
func (j *Job) Walked() map[geom.Cell]bool { return j.order.walked }

// Say tells it the commander.
func (j *Job) Say(lines ...string) { j.Bot.Chat.Say(lines...) }

// LookAfterItself does what the bot needs, whatever it is doing: before every way and while it has nothing to do. What
// cannot be done now is tried again later. It does not end the job.
//
// A danger that came meanwhile can have hurt the bot, so then it asks again: once it was hit while it opened the hut in
// which it had got well, and went on with 7 health.
func (j *Job) LookAfterItself() {
	for {
		interruptions := j.Interruptions
		j.meetNeeds()
		if j.busyWithItself || j.Interruptions == interruptions {
			return
		}
	}
}

func (j *Job) meetNeeds() {
	wasBusy := j.busyWithItself // because of another need, and that can make the bot walk somewhere
	for _, n := range j.Bot.needs {
		if wasBusy && !n.stays || n.unmetUntil > j.Bot.Ticks {
			continue
		}
		act := n.check(j.Bot)
		if act == nil {
			continue
		}
		func() {
			j.busyWithItself = true
			defer func() { j.busyWithItself = wasBusy }()
			began := j.Ticks
			logbook.Debug("job").Text("event", "start").Text("type", "need").Text("name", n.name).End()
			result, detail := "ended with the job", ""
			defer func() {
				logbook.Debug("job").Text("event", "end").Text("type", "need").Text("name", n.name).Text("result", result).
					Text("detail", detail).Int("ticks", j.Ticks-began).End()
			}()
			failed := routine.Try(func() { act(j) })
			if result = "done"; failed != nil {
				result, detail = string(failed.Reason), failed.Detail
				jobsLog.Msg("%s: %s", n.name, failed.Detail)
				n.unmetUntil = j.Bot.Ticks + patience
			}
		}()
	}
}

// OnlyStaying until the returned function is called: only needs that do not move the bot are met. For what must not turn
// into something else on the way, for example into going to bed.
func (j *Job) OnlyStaying() (done func()) {
	before := j.busyWithItself
	j.busyWithItself = true
	return func() { j.busyWithItself = before }
}

// AtWork until the returned function is called: a need does here what the bot also does without one, so all needs are met.
func (j *Job) AtWork() (done func()) {
	before := j.busyWithItself
	j.busyWithItself = false
	return func() { j.busyWithItself = before }
}

// IsAtWork is whether the bot does what it was told or has chosen, and not what a need or an alarm wants.
func (j *Job) IsAtWork() bool { return !j.busyWithItself && !j.isUrgent }

type need struct {
	name       string
	stays      bool
	check      func(*Bot) func(*Job)
	unmetUntil int
}

type alarm struct {
	name       string
	urgency    int
	check      func(*Bot) *Order
	quietUntil int // after a bug
}

// Need registers what the bot looks after itself for. The function returns what to do now, or nil. A need that stays
// does not move the bot, so it is also met in the middle of another one, such as a night in a hut.
func (b *Bot) Need(name string, stays bool, check func(*Bot) func(*Job)) {
	b.needs = append(b.needs, &need{name: name, stays: stays, check: check})
}

// Alarm registers what goes before everything else. The function is called in every tick, so it has to be quick. The
// job that runs waits until what it returns has ended, and then goes on from another place, as after a push. One with a
// greater urgency goes before the others, also when something because of another one runs already.
func (b *Bot) Alarm(name string, urgency int, check func(*Bot) *Order) {
	b.alarms = append(b.alarms, &alarm{name: name, urgency: urgency, check: check})
	slices.SortStableFunc(b.alarms, func(a, c *alarm) int { return c.urgency - a.urgency })
}

// Jobs decides which job runs. A command goes before what the bot does on its own.
type Jobs struct {
	Attempts io.Writer    // for the result of every command, one JSON object on a line
	Default  func() Order // what the bot does on its own while there is no order, or nil

	bot            *Bot
	command        *given // the order that has not ended yet
	isToldToWait   bool   // until the next order
	job            *Job
	urgent         *Job // that runs before it
	urgentAlarm    *alarm
	quietUntil     int // it does not say each time that something goes before the order
	cancelReason   routine.Reason
	sleepUntil     int
	isDeathCounted bool // the server says again after every connection that the bot is dead
	history        []Outcome
	standing       standing
}

// ---- from outside, between two ticks; it takes effect in the next one

// Give makes the bot do it instead of what it does now.
func (js *Jobs) Give(order Order) {
	js.forgetCommand()
	js.command, js.isToldToWait = newGiven(order, true), false
}

func newGiven(order Order, isCommand bool) *given {
	return &given{Order: order, isCommand: isCommand, walked: map[geom.Cell]bool{}}
}

// kind of it, for the debug log.
func (g *given) kind() string {
	if g.isCommand {
		return "order"
	}
	return "idle"
}

// Command is the order that the bot has now.
func (js *Jobs) Command() (Order, bool) {
	if js.command == nil {
		return Order{}, false
	}
	return js.command.Order, true
}

// Current is what the bot does now. Not ok when there is nothing.
func (js *Jobs) Current() (Order, bool) {
	if js.job == nil {
		return Order{}, false
	}
	return js.job.order.Order, true
}

// History are the last outcomes, the newest at the end.
func (js *Jobs) History() []Outcome { return js.history }

// A job that runs is recorded when it ends. A command that has not started has no job.
func (js *Jobs) forgetCommand() {
	if js.command != nil && !js.command.hasStarted {
		js.record(js.command, &routine.Failed{Reason: routine.Cancelled}, nil)
	}
	js.command = nil
}

func (js *Jobs) cancelLater(reason routine.Reason) {
	if js.cancelReason == "" {
		js.cancelReason = reason
	}
}

// Stop ends the order. The bot waits for the next one.
func (js *Jobs) Stop() {
	js.forgetCommand()
	js.isToldToWait = true
	js.cancelLater(routine.Cancelled)
}

// close is for when the program ends.
func (js *Jobs) close(detail string) {
	js.forgetCommand()
	js.cancelLater(routine.Cancelled)
	js.cancel(js.cancelReason, detail)
}

// restart is for when the bot is somewhere else, so that paths are not valid any more. Whatever it was told to do starts again.
func (js *Jobs) restart() {
	if js.command != nil {
		js.command.isResuming = true
	}
	js.cancelLater(routine.Cancelled)
	js.sleepUntil = js.bot.Ticks + arrivalTicks
}

// onDeath is also for when the command waits for its next start: the bot can be killed where it comes back to life.
func (js *Jobs) onDeath() {
	if js.isDeathCounted {
		return
	}
	js.isDeathCounted = true
	order := js.command
	if order == nil {
		return
	}
	now := js.bot.Ticks
	order.deaths = append(slices.DeleteFunc(order.deaths, func(tick int) bool { return now-tick >= deathsTicks }), now)
	if len(order.deaths) >= maxDeaths && !order.GoesOn {
		if js.job == nil || js.job.order != order {
			js.record(order, &routine.Failed{Reason: routine.Died}, nil)
		}
		js.command = nil
		js.cancelReason = routine.Died
		js.bot.Chat.Say("I have died 3 times, no more " + order.Title)
	}
}

func (js *Jobs) onAlive() { js.isDeathCounted = false }

// ---- in every tick

func (js *Jobs) step() {
	if js.cancelReason != "" {
		js.cancel(js.cancelReason, "")
		js.cancelReason = ""
	}
	if js.sleepUntil > js.bot.Ticks || js.runUrgent() {
		return
	}
	js.choose()
	if ended, failed := js.run(js.job); ended {
		js.end(failed)
	}
}

func (js *Jobs) run(job *Job) (ended bool, failed *routine.Failed) {
	job.dimension, job.position = js.bot.place()
	if ended, failed = job.Step(); !ended && (job.order.isCommand || job == js.urgent) {
		js.standing.look(js.bot, job)
	}
	return ended, failed
}

// findAlarm is the greatest danger, when it is greater than the one because of which something runs now.
func (js *Jobs) findAlarm() (*alarm, *Order) {
	defer js.bot.debugging.ends("alarms")
	for _, a := range js.bot.alarms {
		if js.urgent != nil && a.urgency <= js.urgentAlarm.urgency {
			break
		}
		if a.quietUntil > js.bot.Ticks {
			continue
		}
		if order := js.check(a); order != nil {
			return a, order
		}
	}
	return nil, nil
}

func (js *Jobs) check(a *alarm) (order *Order) {
	defer func() {
		if p := recover(); p != nil {
			jobsLog.Msg("bug in the alarm %s: %v\n%s", a.name, p, debug.Stack())
			js.bot.Scene("bug", fmt.Sprintf("alarm %s: %v", a.name, p))
			a.quietUntil = js.bot.Ticks + afterBug
		}
	}()
	return a.check(js.bot)
}

// runUrgent returns whether it took this tick.
func (js *Jobs) runUrgent() bool {
	if a, order := js.findAlarm(); order != nil {
		if js.urgent != nil {
			js.closeUrgent("a greater danger: " + a.name)
		}
		js.urgent, js.urgentAlarm = js.newJob(newGiven(*order, false)), a
		js.urgent.isUrgent = true
		if logbook.IsDebugging() {
			r := logbook.Debug("job").Text("event", "start").Text("type", "alarm").Text("name", a.name).Text("skill", order.Skill).
				Text("title", order.Title).Int("urgency", a.urgency)
			if js.job != nil {
				r.Text("interrupted", js.job.text())
			}
			r.End()
		}
		jobsLog.Msg("before everything else: %s", order.Title)
		if js.job != nil && js.job.order.isCommand && js.bot.Ticks >= js.quietUntil {
			js.urgent.Say("first I " + order.Title)
			js.quietUntil = js.bot.Ticks + quietTicks
		}
	}
	if js.urgent == nil {
		return false
	}
	ended, failed := js.run(js.urgent)
	if ended {
		job := js.urgent
		js.urgent = nil
		if js.job != nil {
			js.job.Interruptions++
		}
		if failed != nil && failed.Reason == routine.Bug {
			js.urgentAlarm.quietUntil = js.bot.Ticks + afterBug
		}
		js.record(job.order, failed, job)
	}
	return true
}

func (js *Jobs) choose() {
	if js.command == nil && js.Default != nil && !js.isToldToWait && js.bot.Status.GameMode == Survival {
		js.Give(js.Default())
	}
	inGame := js.bot.Commander.InGame()
	if order := js.command; order != nil && (js.job == nil || js.job.order != order) {
		if !order.isResuming || !order.NeedsCommander || inGame {
			js.start(order)
			return
		}
		order.waited++
		if order.Patience > 0 && order.waited > order.Patience {
			js.command = nil
			js.record(order, &routine.Failed{Reason: routine.NotFound,
				Detail: order.Title + ": cannot see " + js.bot.Commander.Name}, nil)
		}
	}
	if js.job == nil || !js.job.order.isCommand {
		order := js.bot.Idle(inGame)
		if js.job == nil || js.job.order.Skill != order.Skill {
			js.start(newGiven(order, false))
		}
	}
}

func (js *Jobs) newJob(order *given) *Job {
	job := &Job{Bot: js.bot, order: order}
	job.Routine = routine.New(func(*routine.Routine) { order.Run(job) })
	return job
}

func (js *Jobs) start(order *given) {
	js.cancel(routine.Cancelled, "")
	order.hasStarted, order.waited = true, 0
	js.job = js.newJob(order)
	jobsLog.Msg("start: %s", order.Title)
	logbook.Debug("job").Text("event", "start").Text("type", order.kind()).Text("name", order.Skill).Text("title", order.Title).
		Bool("again", order.isResuming).Int("deaths", len(order.deaths)).End()
	js.job.Say("new goal behavior is " + order.Title)
}

func (js *Jobs) closeJob(job *Job) {
	if bug := job.Close(); bug != nil {
		jobsLog.Msg("bug at the end of %s: %s", job.order.Title, bug.Detail)
	}
}

// closeUrgent when it has not come to its end.
func (js *Jobs) closeUrgent(why string) {
	job := js.urgent
	js.closeJob(job)
	js.urgent = nil
	logbook.Debug("job").Text("event", "end").Text("type", "alarm").Text("name", js.urgentAlarm.name).Text("skill", job.order.Skill).
		Text("title", job.order.Title).Text("result", why).Text("detail", "").Int("ticks", job.Ticks).End()
}

func (js *Jobs) cancel(reason routine.Reason, detail string) {
	if js.urgent != nil {
		js.closeUrgent(strings.TrimSuffix(string(reason)+": "+detail, ": "))
	}
	if js.job != nil {
		js.closeJob(js.job)
		js.end(&routine.Failed{Reason: reason, Detail: detail})
	}
}

func (js *Jobs) end(failed *routine.Failed) {
	job := js.job
	js.job = nil
	js.record(job.order, failed, job)
	text := job.order.Title + " finished"
	if failed != nil {
		switch failed.Reason {
		case routine.Cancelled, routine.Died:
			return
		case routine.Bug:
			js.sleepUntil = js.bot.Ticks + afterBug
			text = "code error in " + job.order.Title
		default:
			text = failed.Detail
		}
	}
	if job.order == js.command {
		js.command = nil
		job.Say(text)
	}
}

func (js *Jobs) record(order *given, failed *routine.Failed, job *Job) {
	outcome, result := Outcome{Order: order.Order}, "done"
	dimension, position := js.bot.place()
	if failed != nil {
		outcome.Reason, outcome.Detail, result = failed.Reason, failed.Detail, string(failed.Reason)
	}
	if job != nil {
		outcome.Ticks, dimension, position = job.Ticks, job.dimension, job.position
	}
	js.history = append(js.history[max(0, len(js.history)+1-history):], outcome)
	jobsLog.Msg("%s: %s after %d ticks. %s", result, order.Title, outcome.Ticks, outcome.Detail)
	kind, name := order.kind(), order.Skill
	if job != nil && job.isUrgent { // by the name with which it began
		kind, name = "alarm", js.urgentAlarm.name
	}
	logbook.Debug("job").Text("event", "end").Text("type", kind).Text("name", name).Text("skill", order.Skill).Text("title", order.Title).
		Text("result", result).Text("detail", outcome.Detail).Int("ticks", outcome.Ticks).End()
	if outcome.Reason == routine.Stuck || outcome.Reason == routine.Bug {
		js.bot.Scene(string(outcome.Reason), order.Title+": "+outcome.Detail)
	}
	if js.Attempts == nil || !order.isCommand {
		return
	}
	args := order.Args
	if args == nil {
		args = struct{}{}
	}
	tenth := func(v float64) float64 { return math.Round(v*10) / 10 }
	line, err := json.Marshal(map[string]any{
		"time": time.Now().Unix(), "skill": order.Skill, "args": args, "result": result, "detail": outcome.Detail,
		"ticks": outcome.Ticks, "dimension": dimension,
		"position": []float64{tenth(position.X), tenth(position.Y), tenth(position.Z)},
	})
	if err == nil {
		_, err = js.Attempts.Write(append(line, '\n'))
	}
	if err != nil {
		jobsLog.Msg("cannot write the attempt: %v", err)
	}
}

// ---- why it stands still

const (
	still           = 0.5 // blocks; it is at the same place
	firstStanding   = 40  // ticks until it says so
	againStanding   = 100 // when it is something else then
	sameStanding    = 400 // also when it is the same
	ticksPerSecond  = 20
	longestActivity = 200 // letters
	handsRest       = 20  // ticks between two moves of the hands, such as from one block to the next
	longestWork     = 400 // ticks that the hands may work without anything coming of it
)

var standingLog = logbook.Log("STANDING")

func seconds(ticks int) int { return int(math.RoundToEven(float64(ticks) / ticksPerSecond)) }

// standing says in the log why the bot gets nowhere: the way from its goal down to what it waits for.
//
// It gets on when it is at another place, when what it carries has changed, or when the block under its hands has become
// another one: when it has dug or crafted something. While its hands move, it is at work, and stands for a reason. But not
// for ever: who hits something for 20 s and nothing comes of it stands too.
type standing struct {
	begun     bool
	dimension string
	position  geom.Vec
	since     int // tick when it has got on the last time
	lookedAt  int
	said      string
	saidAt    int
	hasScene  bool

	items    uint64
	touched  geom.Cell
	block    int // there, its number in the registry
	moves    int // of the hands
	workedAt int
}

func (s *standing) look(b *Bot, j *Job) {
	now := b.Ticks
	moves, touched := b.Game.Hands()
	block, items := b.Grid.At(touched), b.Inventory.sum()
	if moves != s.moves {
		s.moves, s.workedAt = moves, now
	}
	isSame := touched != s.touched || !block.IsKnown() || block.BlockID == s.block
	s.touched, s.lookedAt = touched, now
	if block.IsKnown() {
		s.block = block.BlockID
	}
	if !s.begun || s.dimension != j.dimension || s.position.Distance(j.position) > still || !isSame || items != s.items {
		if s.said != "" {
			standingLog.Msg("goes on after %d s", seconds(now-s.since))
		}
		*s = standing{begun: true, dimension: j.dimension, position: j.position, since: now, lookedAt: now, items: items,
			touched: touched, block: s.block, moves: moves, workedAt: s.workedAt}
		return
	}
	if now-s.since >= longStanding && !s.hasScene {
		s.hasScene = true
		b.Scene("standing", j.text())
	}
	isWorking := s.moves > 0 && now-s.workedAt < handsRest && now-s.since < longestWork
	if now-s.since < firstStanding || isWorking || s.said != "" && now-s.saidAt < againStanding {
		return
	}
	text := j.order.Title
	if activity := []rune(j.Activity()); len(activity) > longestActivity {
		text += ": " + string(activity[:longestActivity]) + "..."
	} else if len(activity) > 0 {
		text += ": " + string(activity)
	}
	if text == s.said && now-s.saidAt < sameStanding {
		return
	}
	s.said, s.saidAt = text, now
	standingLog.Msg("for %d s at %v: %s", seconds(now-s.since), j.position.Cell(), text)
}
