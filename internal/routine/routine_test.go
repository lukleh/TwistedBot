package routine

import (
	"context"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSteps(t *testing.T) {
	var did []string
	r := New(func(r *Routine) {
		did = append(did, "first")
		r.Tick()
		did = append(did, "second")
		r.Wait(2)
		did = append(did, "end")
	})
	if len(did) != 0 {
		t.Fatal("it has begun without a step")
	}
	for i, want := range []string{"first", "first second", "first second", "first second end"} {
		ended, failed := r.Step()
		if got := strings.Join(did, " "); got != want || failed != nil || ended != (i == 3) {
			t.Error(i, got, ended, failed)
		}
	}
	if ended, _ := r.Step(); !ended || len(did) != 3 || r.Ticks != 3 {
		t.Error("it has ended", did, r.Ticks)
	}
}

func TestFailed(t *testing.T) {
	cleaned := false
	r := New(func(r *Routine) {
		defer func() { cleaned = true }()
		if failed := Try(func() { r.Tick(); Fail(Stuck, "at %d", 5) }); failed == nil || failed.Detail != "at 5" {
			t.Error(failed)
		}
		if failed := Try(r.Tick); failed != nil {
			t.Error(failed)
		}
		Fail(Missing, "no wood")
	})
	r.Step()
	r.Step()
	if ended, failed := r.Step(); !ended || failed == nil || failed.Reason != Missing || failed.Detail != "no wood" || !cleaned {
		t.Error(ended, failed, cleaned)
	}
}

func TestUntil(t *testing.T) {
	for limit, reason := range map[int]Reason{3: "", 2: Refused} {
		ticks := 0
		r := New(func(r *Routine) { r.Until(func() bool { return ticks == 3 }, limit, Refused, "no answer") })
		for {
			ended, failed := r.Step()
			if ended {
				if reason == "" && failed != nil || reason != "" && (failed == nil || failed.Reason != reason) {
					t.Error(limit, failed)
				}
				break
			}
			ticks++
		}
	}
}

// A bug in one skill must not end the bot, and the log has to say where it was.
func TestBug(t *testing.T) {
	r := New(func(r *Routine) {
		Try(func() { var empty []int; _ = empty[len(r.doing)] })
		t.Error("a bug is not a failure that a skill expects")
	})
	if ended, failed := r.Step(); !ended || failed == nil || failed.Reason != Bug || !strings.Contains(failed.Detail, "TestBug") {
		t.Error(ended, failed)
	}
}

func TestClose(t *testing.T) {
	var did []string
	r := New(func(r *Routine) {
		defer func() { did = append(did, "cleaned") }()
		defer func() {
			defer func() { did = append(did, "inner") }()
			r.Tick() // it cannot wait any more
			did = append(did, "wrong")
		}()
		for {
			Try(func() { r.Tick() }) // it must not catch the end
		}
	})
	r.Step()
	if failed := r.Close(); failed != nil || strings.Join(did, " ") != "inner cleaned" {
		t.Error(failed, did)
	}
	if ended, _ := r.Step(); !ended {
		t.Error("it has ended")
	}
	New(func(*Routine) { t.Error("closed before it has begun") }).Close()
	r = New(func(r *Routine) {
		defer func() { panic("in the end") }()
		r.Tick()
	})
	r.Step()
	if failed := r.Close(); failed == nil || !strings.Contains(failed.Detail, "in the end") {
		t.Error(failed)
	}
}

func TestDoing(t *testing.T) {
	r := New(func(r *Routine) {
		defer r.Doing("bring %d logs", 3)()
		Try(func() {
			defer r.Doing("walk")()
			r.Tick()
			Fail(Stuck, "")
		})
		r.Tick()
	})
	for _, want := range []string{"bring 3 logs > walk", "bring 3 logs", ""} {
		r.Step()
		if got := r.Activity(); got != want {
			t.Errorf("%q instead of %q", got, want)
		}
	}
}

func stepUntilEnd(t *testing.T, r *Routine) *Failed {
	t.Helper()
	for range 5000 {
		if ended, failed := r.Step(); ended {
			return failed
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("it does not end")
	return nil
}

func TestComputation(t *testing.T) {
	free, walked, got := make(chan struct{}), 0, 0
	r := New(func(r *Routine) {
		search := Compute(r, func(context.Context) int { <-free; return 42 })
		for !search.Ready() {
			if walked++; walked == 3 {
				close(free)
			}
			r.Tick()
		}
		got = search.Result()
	})
	if failed := stepUntilEnd(t, r); failed != nil || got != 42 || walked < 3 {
		t.Error(failed, got, walked)
	}
	r = New(func(r *Routine) { Compute(r, func(context.Context) int { panic("wrong") }).Result() })
	if failed := stepUntilEnd(t, r); failed == nil || failed.Reason != Bug || !strings.Contains(failed.Detail, "TestComputation") {
		t.Error(failed)
	}
}

func TestNothingRunsAfterTheEnd(t *testing.T) {
	before := runtime.NumGoroutine()
	for i := range 50 {
		r := New(func(r *Routine) {
			search := Compute(r, func(ctx context.Context) int { <-ctx.Done(); return 1 })
			if i%2 == 0 {
				return // without waiting for it
			}
			search.Result()
		})
		r.Step()
		r.Close()
	}
	for range 2000 {
		if runtime.NumGoroutine() <= before {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Error(runtime.NumGoroutine()-before, "are still there")
}

func BenchmarkTick(b *testing.B) {
	r := New(func(r *Routine) {
		for {
			r.Tick()
		}
	})
	for b.Loop() {
		r.Step()
	}
}

// The debug log asks a routine from outside what it waits for. Tests of the skills show that it also knows where in the
// code; here it leaves out this package.
func TestSaysWhatItWaitsFor(t *testing.T) {
	isOpen := false
	r := New(func(r *Routine) {
		r.Until(func() bool { return isOpen }, 5, Refused, "the %s does not open", "door")
		r.Wait(1)
		r.Tick()
		left := 2
		func() {
			defer r.WaitingFor(7, "%v more", Changing(func() string { return strconv.Itoa(left) }))()
			r.Wait(1)
			left--
			r.Until(func() bool { return !isOpen }, 1, Refused, "it does not close")
		}()
		r.WaitAfter(9, "it has not worked: %s", "too far")
	})
	for _, want := range []struct {
		what         string
		most, waited int
	}{{"the end of this: the door does not open", 5, 1}, {"1 ticks", 1, 1}, {"", 0, 0}, {"2 more", 7, 1},
		{"1 more > the end of this: it does not close", 7, 2}, {"9 ticks, after: it has not worked: too far", 9, 1}} {
		if ended, failed := r.Step(); ended {
			t.Fatal(failed)
		}
		if what, most, waited := r.WaitsFor(); what != want.what || most != want.most || waited != want.waited {
			t.Errorf("%q %d %d instead of %+v", what, most, waited, want)
		}
		isOpen = !strings.HasPrefix(want.what, "1 more")
	}
}

// To leave is no failure: a function that tries again what has failed must not do so, but what it has deferred runs.
func TestLeavingGoesThroughTry(t *testing.T) {
	tries, closed, why, ok := 0, false, "", false
	r := New(func(r *Routine) {
		why, ok = Leaving(func() {
			for range 3 {
				Try(func() {
					defer func() { r.Tick(); closed = true }()
					tries++
					r.Tick()
					Leave("it is not worth it")
				})
			}
		})
		if _, again := Leaving(func() {}); again {
			t.Error("nobody has left it")
		}
	})
	for range 10 {
		if ended, failed := r.Step(); ended {
			if failed != nil || tries != 1 || !closed || why != "it is not worth it" || !ok {
				t.Error(failed, tries, closed, why, ok)
			}
			return
		}
	}
	t.Error("it has not ended")
}
