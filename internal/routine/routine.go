// Package routine runs what a skill does as a coroutine: a function that is written from its start to its end, and that
// the game steps once in each tick.
//
// Between two steps nothing of it runs, so a routine may use the world without locks. It waits only through Tick, Wait,
// Until and the Result of a computation. What cannot be done ends with Fail, which goes up through the functions, and
// Try stops it. It is a panic, because a skill waits and fails in nearly every line, and an error that somebody forgets
// to look at would let the bot go on as if it had worked. It never leaves this package: Step returns it as a value. Any
// other panic is a bug, and Step returns that one too, with the place where it comes from.
package routine

import (
	"context"
	"fmt"
	"iter"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/lukleh/TwistedBot/internal/logbook"
)

// Reason says why something has not been done. What decides about the next step reads this and not the text.
type Reason string

const (
	NotFound  Reason = "not found" // the player, sign, block... is not there or not known
	Missing   Reason = "missing"   // the bot does not have an item that it needs
	NoPath    Reason = "no path"
	Blocked   Reason = "blocked" // the way has changed
	Stuck     Reason = "stuck"   // the way looks free, but the bot does not get there
	Moved     Reason = "moved"   // the bot is not where it was when it has decided
	Refused   Reason = "refused" // the server has not done it, or has not answered
	Danger    Reason = "danger"  // something dangerous has driven the bot off, again and again
	Died      Reason = "died"
	Cancelled Reason = "cancelled" // by another command, or because the bot is somewhere else
	Bug       Reason = "bug"
)

// Failed is what comes out of something that could not be done.
type Failed struct {
	Reason Reason
	Detail string
}

func (f *Failed) Error() string { return f.Detail }

// Fail ends what the bot does now, up to the next Try.
func Fail(reason Reason, format string, args ...any) {
	panic(&Failed{reason, fmt.Sprintf(format, args...)})
}

// Try returns why the function has failed, or nil. The end of the routine and a bug go on through it.
func Try(do func()) (failed *Failed) {
	defer func() {
		switch p := recover().(type) {
		case nil:
		case *Failed:
			failed = p
		default:
			panic(p)
		}
	}()
	do()
	return nil
}

// left is what ends a part of the work that is not worth it any more. Nothing has failed, so it goes on through Try.
type left struct{ why string }

// Leave ends what the bot does now, up to Leaving. Without that it is a bug.
func Leave(why string) { panic(left{why}) }

// Leaving returns why the function has been left in its middle, or not ok when it has come to its end.
func Leaving(do func()) (why string, ok bool) {
	defer func() {
		switch p := recover().(type) {
		case nil:
		case left:
			why, ok = p.why, true
		default:
			panic(p)
		}
	}()
	do()
	return "", false
}

type closed struct{}

// bug keeps the place, which would be lost on the way to another goroutine.
type bug struct {
	what  any
	stack []byte
}

func asBug(p any) *bug {
	if b, ok := p.(*bug); ok {
		return b
	}
	return &bug{p, debug.Stack()}
}

// Routine is one run of a skill.
type Routine struct {
	Ticks int // that it has waited for

	ctx     context.Context
	cancel  context.CancelFunc
	next    func() (struct{}, bool)
	stop    func()
	yield   func(struct{}) bool
	closing bool
	ended   bool
	result  *Failed
	doing   []activity

	waits []wait           // the whole one first, then the parts of it
	calls [deepest]uintptr // where in the code it waits, only for the debug log
	depth int
}

const deepest = 24 // calls

// New makes a routine that begins with its first Step.
func New(run func(*Routine)) *Routine {
	r := &Routine{}
	r.ctx, r.cancel = context.WithCancel(context.Background())
	r.next, r.stop = iter.Pull(func(yield func(struct{}) bool) {
		r.yield = yield
		defer func() {
			switch p := recover().(type) {
			case nil, closed:
			case *Failed:
				r.result = p
			default:
				b := asBug(p)
				r.result = &Failed{Bug, fmt.Sprintf("%v\n%s", b.what, b.stack)}
			}
		}()
		run(r)
	})
	return r
}

// Step runs it until it waits for the next tick. It returns whether it has ended, and why when it has failed.
func (r *Routine) Step() (ended bool, failed *Failed) {
	if r.ended {
		return true, r.result
	}
	if _, waits := r.next(); waits {
		r.Ticks++
		return false, nil
	}
	r.ended = true
	r.cancel()
	return true, r.result
}

// Close ends it where it waits. What it has deferred runs before Close returns, but cannot wait any more. A bug in that
// is returned.
func (r *Routine) Close() *Failed {
	if r.ended {
		return nil
	}
	r.closing, r.ended = true, true
	r.cancel()
	r.stop()
	if r.result != nil && r.result.Reason == Bug {
		return r.result
	}
	return nil
}

// Tick waits for the next tick. The keys pressed before it have moved the bot.
func (r *Routine) Tick() {
	if logbook.IsDebugging() {
		r.depth = runtime.Callers(2, r.calls[:])
	}
	if r.closing || !r.yield(struct{}{}) {
		panic(closed{})
	}
}

// Wait waits for so many ticks.
func (r *Routine) Wait(ticks int) {
	defer r.waiting(wait{kind: pause, most: ticks})()
	for range ticks {
		r.Tick()
	}
}

// WaitAfter is Wait, and tells the debug log after what, such as why something has failed.
func (r *Routine) WaitAfter(ticks int, format string, args ...any) {
	defer r.waiting(wait{activity{format, args}, after, ticks, 0})()
	r.Wait(ticks)
}

// Until waits for the condition, and fails when it has not come in so many ticks.
func (r *Routine) Until(condition func() bool, limit int, reason Reason, format string, args ...any) {
	defer r.waiting(wait{activity{format, args}, until, limit, 0})()
	for range limit {
		if condition() {
			return
		}
		r.Tick()
	}
	if !condition() {
		Fail(reason, format, args...)
	}
}

// ---- what it does now

type activity struct {
	format string
	args   []any
}

// Doing says what the bot does from now on, inside of what it has been doing, until the returned function is called:
//
//	defer r.Doing("walk to %v", cell)()
//
// The log says it when the bot stands still for long.
func (r *Routine) Doing(format string, args ...any) (done func()) {
	before := len(r.doing)
	r.doing = append(r.doing, activity{format, args})
	return func() { r.doing = r.doing[:before] }
}

// Activity is all of that, from the goal down to what it waits for.
func (r *Routine) Activity() string {
	parts := make([]string, len(r.doing))
	for i, a := range r.doing {
		parts[i] = fmt.Sprintf(a.format, a.args...)
	}
	return strings.Join(parts, " > ")
}

// wait is what has to happen until the routine goes on.
type wait struct {
	activity
	kind  waitKind
	most  int // ticks, 0 when nobody knows
	since int // Ticks
}

type waitKind uint8

const (
	named waitKind = iota
	until
	after
	pause // only ticks
)

func (r *Routine) waiting(w wait) (done func()) {
	before := len(r.waits)
	w.since = r.Ticks
	r.waits = append(r.waits, w)
	return func() { r.waits = r.waits[:before] }
}

// WaitingFor says what a loop of ticks waits for, for how many at most, or 0, until the returned function is called:
//
//	defer j.WaitingFor(0, "%s to be ready", thing)()
//
// The debug log says it. Without that it only knows the last part, such as "1 ticks", again and again.
func (r *Routine) WaitingFor(most int, format string, args ...any) (done func()) {
	return r.waiting(wait{activity{format, args}, named, most, 0})
}

// Changing is for an argument of WaitingFor or Doing that is asked again each time.
type Changing func() string

func (c Changing) String() string { return c() }

// WaitsFor is what has to happen until it goes on, the whole of it first, for how many ticks it waits for that at most, 0
// when nobody knows, and for how many it has waited already. Empty when it only goes from tick to tick.
func (r *Routine) WaitsFor() (what string, most, waited int) {
	if len(r.waits) == 0 {
		return "", 0, 0
	}
	var parts []string
	for i, w := range r.waits {
		text := fmt.Sprintf(w.format, w.args...)
		switch {
		case w.kind == pause && i > 0: // a part of the wait before it
			continue
		case w.kind == pause:
			text = fmt.Sprintf("%d ticks", w.most)
		case w.kind == after:
			text = fmt.Sprintf("%d ticks, after: %s", w.most, text)
		case w.kind == until:
			text = "the end of this: " + text
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, " > "), r.waits[0].most, r.Ticks - r.waits[0].since
}

// Place is where in the code it waits: the innermost functions first. Only known when there is a debug log.
func (r *Routine) Place(most int) string {
	if r.depth == 0 {
		return ""
	}
	var parts []string
	for frames, more := runtime.CallersFrames(r.calls[:r.depth]), true; more && len(parts) < most; {
		var frame runtime.Frame
		frame, more = frames.Next()
		in, name, _ := strings.Cut(filepath.Base(frame.Function), ".")
		if in == "routine" || in == "iter" || in == "runtime" || name == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %s:%d", name, filepath.Base(frame.File), frame.Line))
	}
	return strings.Join(parts, " < ")
}

// ---- long computations

// Computation runs on a thread of its own, while the bot does something else or waits.
type Computation[T any] struct {
	routine *Routine
	cancel  context.CancelFunc
	done    chan struct{}
	value   T
	bug     *bug
}

// Compute starts one. The function gets everything it needs as copies, such as the world from Freeze, and has to end
// soon after the context does, which is at the latest when the routine ends.
func Compute[T any](r *Routine, do func(context.Context) T) *Computation[T] {
	ctx, cancel := context.WithCancel(r.ctx)
	c := &Computation[T]{routine: r, cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(c.done)
		defer func() {
			if p := recover(); p != nil {
				c.bug = asBug(p)
			}
		}()
		c.value = do(ctx)
	}()
	return c
}

// Ready says whether there is a result, so that Result does not have to wait.
func (c *Computation[T]) Ready() bool {
	if ResultsAtOnce {
		<-c.done
	}
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

// ResultsAtOnce is only for tests. Their ticks last no 50 ms, so a search would seem to take hundreds of them, and how
// many would depend on what else the computer does.
var ResultsAtOnce bool

// Result waits for it, a tick at a time.
func (c *Computation[T]) Result() T {
	defer c.routine.WaitingFor(0, "the end of a computation")()
	for !c.Ready() {
		c.routine.Tick()
	}
	c.cancel()
	if c.bug != nil {
		panic(c.bug)
	}
	return c.value
}

// Cancel is for when nobody needs the result any more.
func (c *Computation[T]) Cancel() { c.cancel() }
