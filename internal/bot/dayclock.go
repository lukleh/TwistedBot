package bot

import "math"

// DayClock is the time of the day. The server sends it only when it changes, for example after somebody has slept. In
// between it runs with the game time, which comes every second.
type DayClock struct {
	known    bool
	ticks    int     // since the first morning, a day has 24000
	part     float64 // of the next tick
	rate     float64 // 0 when it stands
	gameTime int
}

// Ticks since the first morning. Not ok until the server has said it.
func (c *DayClock) Ticks() (ticks int, ok bool) { return c.ticks, c.known }

func (c *DayClock) advance(gameTime int) {
	passed := gameTime - c.gameTime
	c.gameTime = gameTime
	if c.known {
		moved := c.part + float64(float64(passed)*c.rate)
		whole := math.Floor(moved)
		c.ticks += int(whole)
		c.part = moved - whole
	}
}

func (c *DayClock) set(ticks int, part, rate float64) {
	c.known, c.ticks, c.part, c.rate = true, ticks, part, rate
}
