package bot

import "testing"

// It counts ticks + part + passed * rate, as the official client. In many small steps the parts must not be lost.
func TestDayClock(t *testing.T) {
	var c DayClock
	c.advance(1000)
	if _, ok := c.Ticks(); ok {
		t.Error("the server has not said it")
	}
	for _, x := range []struct {
		rate, part float64
		ticks      int
	}{{0, 0, 100}, {0, 0.9, 100}, {0.5, 0, 130}, {0.5, 0.75, 130}, {2, 0.5, 220}, {0.25, 0.5, 115}, {1, 0, 160}} {
		c := DayClock{gameTime: 1000}
		c.set(100, x.part, x.rate)
		for time := 1001; time <= 1060; time++ {
			c.advance(time)
		}
		if ticks, ok := c.Ticks(); !ok || ticks != x.ticks {
			t.Error(x, ticks)
		}
	}
}
