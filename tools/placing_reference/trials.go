package main

import (
	"fmt"
	"math"
	"strings"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

var trials = []trial{{"jump", jump}, {"room", room}, {"delay", delayed}, {"pillar", pillar}, {"float", float},
	{"rise", rise}, {"sink", sink}, {"stand", stand}, {"bridge", bridge}, {"step", step}, {"reach", reaches},
	{"fluids", fluids}, {"open", open}, {"dig", dig}, {"stop", stop}, {"air", air}, {"out", out}, {"sides", sides},
	{"slow", slow}, {"guests", guests}, {"swim", swim}}

const item = "cobblestone"

var (
	up      = physics.Keys{Jump: true}
	nothing = physics.Keys{}
)

// ---- on land

// placeInJump clicks on the block under the feet so many ticks after the jump has begun.
func (r *recorder) placeInJump(after int, predicts bool) (y float64, sequence, start int) {
	r.lookAt(at(0, -1, 0), protocol.Up)
	r.hold(nothing, 2)
	start = r.tick
	r.hold(up, min(after, 1))
	r.hold(nothing, after-1)
	y = r.up()
	sequence = r.use(at(0, -1, 0), protocol.Up)
	if predicts {
		r.predict(at(0, 0, 0))
	}
	r.hold(nothing, 25)
	return y, sequence, start
}

// predict puts the block to the bot's own world at once, as the official client does.
func (r *recorder) predict(cell geom.Cell) {
	r.Bot.Apply(protocol.BlocksChanged{Changes: []protocol.BlockChange{{Cell: cell, State: testworld.State(item)}}})
}

func jump(r *recorder) {
	title("Jump on land, one click on the top of the block below, by the tick of the click")
	header("click at tick", "feet above the ground", "placed", "ack at", "block at", "feet at the end", "server says",
		"corrections")
	for after := range 14 {
		r.arena(0.5, 0, 0.5)
		y, sequence, start := r.placeInJump(after, false)
		corrections := r.corrections
		row(after, y, yes(r.is(at(0, 0, 0), item)), r.acked(sequence, start), r.arrived(at(0, 0, 0), item, start), r.up(),
			r.serverY(), corrections)
	}
}

func room(r *recorder) {
	title("The same with a ceiling, one click at the highest point")
	header("free cells above the ground", "highest feet", "placed", "corrections")
	for _, free := range []int{2, 3, 4} {
		r.arena(0.5, 0, 0.5, set(at(0, free, 0), "stone"))
		best, tick := 0.0, 0
		r.lookAt(at(0, -1, 0), protocol.Up)
		r.hold(nothing, 2)
		r.press(up)
		for i := range 14 {
			if y := r.up(); y > best {
				best, tick = y, i
			}
			r.press(nothing)
		}
		r.placeInJump(tick+1, false)
		corrections := r.corrections
		row(free, best, yes(r.is(at(0, 0, 0), item)), corrections)
	}
}

func delayed(r *recorder) {
	title("A slow connection: the answers come later by so many ticks")
	header("ticks later", "click at tick", "with prediction", "placed", "block at", "lowest feet after the click",
		"feet at the end", "server says", "corrections")
	for _, predicts := range []bool{false, true} {
		for _, late := range []int{0, 2, 4, 6, 10} {
			for _, after := range []int{4, 6} {
				r.arena(0.5, 0, 0.5)
				r.lookAt(at(0, -1, 0), protocol.Up)
				r.hold(nothing, 2)
				r.delay = late
				start := r.tick
				r.press(up)
				r.hold(nothing, after-1)
				r.use(at(0, -1, 0), protocol.Up)
				if predicts {
					r.predict(at(0, 0, 0))
				}
				lowest := math.Inf(1)
				for range 30 {
					r.press(nothing)
					lowest = min(lowest, r.up())
				}
				corrections, end := r.corrections, r.up()
				r.delay = 0
				r.Wait(12)
				row(late, after, yes(predicts), yes(r.is(at(0, 0, 0), item)), r.arrived(at(0, 0, 0), item, start), lowest, end,
					r.serverY(), corrections)
			}
		}
	}
}

func pillar(r *recorder) {
	title("Five blocks under the feet, the jump key held, a click as soon as the feet are high enough")
	header("prediction", "ticks later", "clicks at", "ticks until it stands on the fifth", "feet", "corrections")
	for _, predicts := range []bool{false, true} {
		for _, late := range []int{0, 3} {
			r.arena(0.5, 0, 0.5)
			r.lookAt(at(0, -1, 0), protocol.Up)
			r.hold(nothing, 2)
			r.delay = late
			start, clicks, placed := r.tick, []string{}, 0
			for r.tick-start < 200 && !(placed == 5 && r.Bot.Body.OnGround && r.up() >= 5) {
				if placed < 5 && r.up() >= float64(placed+1) {
					r.use(at(0, placed-1, 0), protocol.Up)
					if predicts {
						r.predict(at(0, placed, 0))
					}
					clicks = append(clicks, fmt.Sprint(r.tick-start))
					placed++
				}
				if placed < 5 || !r.Bot.Body.OnGround {
					r.press(up)
				} else {
					r.press(nothing)
				}
			}
			ticks, y, corrections := r.tick-start, r.up(), r.corrections
			row(yes(predicts), late, strings.Join(clicks, " "), ticks, y, corrections)
		}
	}
}

// ---- in water

// sinks to the bottom. While the commands were done, the bot has kept itself at the surface.
func (r *recorder) sinks() {
	for i := 0; i < 400 && !r.Bot.Body.OnGround; i++ {
		r.press(nothing)
	}
}

// pool of water from the bottom, so many blocks deep, with its surface so far below the ground.
func pool(half, deep, below int) string {
	return fill(at(-half, -deep-below, -half), at(half, -1-below, half), "water")
}

func hollow(half, below int) string {
	if below == 0 {
		return fill(at(0, 0, 0), at(0, 0, 0), "air")
	}
	return fill(at(-half, -below, -half), at(half, -1, half), "air")
}

func (r *recorder) eyesUnder() bool {
	eyes := r.Bot.Body.Eyes()
	view := &r.Bot.Grid.View
	state := view.At(eyes.Cell())
	if !state.IsWater {
		return false
	}
	return view.At(eyes.Cell().Offset(0, 1, 0)).IsWater || eyes.Y < float64(eyes.Cell().Y)+state.FluidHeight
}

func float(r *recorder) {
	title("Holding the jump key in water for 160 ticks. Heights are of the feet, from the bottom")
	header("water deep", "room", "at tick 5", "10", "20", "40", "highest in the first 40", "lowest and highest after 60",
		"ticks of 100 with the eyes under water", "ticks on the ground", "corrections")
	for _, half := range []int{1, 0} {
		for deep := 1; deep <= 4; deep++ {
			r.arena(0.5, float64(-deep), 0.5, pool(half, deep, 0))
			r.sinks()
			base := float64(deep)
			heights, under, ground := []float64{r.up() + base}, 0, 0
			for i := range 160 {
				r.press(up)
				heights = append(heights, r.up()+base)
				if i >= 60 && r.eyesUnder() {
					under++
				}
				if i >= 60 && r.Bot.Body.OnGround {
					ground++
				}
			}
			highest := 0.0
			for _, h := range heights[:41] {
				highest = max(highest, h)
			}
			low, high := math.Inf(1), 0.0
			for _, h := range heights[60:] {
				low, high = min(low, h), max(high, h)
			}
			row(deep, fmt.Sprintf("%dx%d", 2*half+1, 2*half+1), heights[5], heights[10], heights[20], heights[40], highest,
				fmt.Sprintf("%.3f to %.3f", low, high), under, ground, r.corrections)
		}
	}
	title("Tick by tick from the bottom of water three deep, with the jump key held, and then sinking without it")
	r.arena(0.5, -3, 0.5, pool(1, 3, 0))
	r.sinks()
	var rising, sinking []string
	for range 30 {
		r.press(up)
		rising = append(rising, fmt.Sprintf("%.2f", r.up()+3))
	}
	r.hold(up, 40)
	for range 130 {
		r.press(nothing)
		sinking = append(sinking, fmt.Sprintf("%.2f", r.up()+3))
	}
	fmt.Println("rising: " + strings.Join(rising, " "))
	fmt.Println("\nsinking: " + strings.Join(sinking, " "))
}

// rise clicks on the ground below while the body goes up through the cell.
func rise(r *recorder) {
	title("Rising from the bottom of water three deep (one cell wide), one click on the bottom, by the tick of the click")
	header("click at tick", "feet above the bottom", "placed", "ack at", "block at", "corrections", "cobblestone left")
	for after := 0; after <= 16; after++ {
		r.arena(0.5, -3, 0.5, pool(0, 3, 0))
		r.lookAt(at(0, -4, 0), protocol.Up)
		r.sinks()
		start := r.tick
		r.hold(up, after)
		y := r.up() + 3
		sequence := r.use(at(0, -4, 0), protocol.Up)
		r.hold(up, 15)
		corrections := r.corrections
		row(after, y, yes(r.is(at(0, -3, 0), item)), r.acked(sequence, start), r.arrived(at(0, -3, 0), item, start),
			corrections, r.Bot.Inventory.Counts()[item])
	}
}

// sink is the same on the way down.
func sink(r *recorder) {
	title("Floating at the surface of water two deep, the key let go, one click on the bottom")
	header("click at tick", "feet above the bottom", "placed", "block at", "feet at the end", "corrections")
	for after := 0; after <= 24; after += 3 {
		r.arena(0.5, -2, 0.5, pool(1, 2, 0))
		r.lookAt(at(0, -3, 0), protocol.Up)
		r.hold(up, 60)
		start := r.tick
		r.hold(nothing, after)
		y := r.up() + 2
		r.use(at(0, -3, 0), protocol.Up)
		r.hold(nothing, 20)
		corrections := r.corrections
		row(after, y, yes(r.is(at(0, -2, 0), item)), r.arrived(at(0, -2, 0), item, start), r.up()+2, corrections)
	}
}

// stand tries under the feet until the water is behind the bot.
func stand(r *recorder) {
	title("Blocks under the feet until the feet are over the water: jump held, a click whenever the feet are over the cell")
	header("water deep", "surface below the rim", "room", "clicks at (feet above the cell)", "stands over the water at tick",
		"corrections")
	for _, half := range []int{1, 0} {
		for _, below := range []int{0, 1, 3} {
			for deep := 1; deep <= 4; deep++ {
				r.arena(0.5, float64(-deep-below), 0.5, pool(half, deep, below), hollow(half, below))
				r.sinks()
				start, placed, clicks := r.tick, 0, []string{}
				done := "never"
				for r.tick-start < 240 {
					cell := at(0, placed-deep-below, 0)
					y := r.Bot.Body.Position.Y - float64(cell.Y)
					if placed == deep && r.Bot.Body.OnGround {
						done = fmt.Sprint(r.tick - start)
						break
					}
					if placed < deep {
						r.lookAt(cell.Offset(0, -1, 0), protocol.Up)
						if y >= 1 {
							r.use(cell.Offset(0, -1, 0), protocol.Up)
							clicks = append(clicks, fmt.Sprintf("%d (%.2f)", r.tick-start, y))
							placed++
						}
						r.press(up)
					} else {
						r.press(nothing)
					}
				}
				row(deep, below, fmt.Sprintf("%dx%d", 2*half+1, 2*half+1), strings.Join(clicks, ", "), done,
					r.corrections)
			}
		}
	}
}

// out of the water over the edge, by the wall alone.
func out(r *recorder) {
	title("Out of the water over the edge: jump held and pressed against the wall, 3x3 pool")
	header("water deep", "surface below the rim", "highest feet over the surface block", "out at tick", "corrections")
	for _, below := range []int{0, 1, 2} {
		for _, deep := range []int{1, 2, 4} {
			r.arena(0.5, float64(-deep-below), 0.5, pool(1, deep, below), hollow(1, below))
			r.hold(up, 60)
			start, highest, at := r.tick, -9.0, "never"
			for r.tick-start < 120 {
				r.press(physics.Keys{Jump: true, Direction: geom.Vec2{X: 1}})
				highest = max(highest, r.up()+float64(below))
				if r.east() > 2 && r.up() >= 0 {
					at = fmt.Sprint(r.tick - start)
					break
				}
			}
			row(deep, below, highest, at, r.corrections)
		}
	}
}

// sides places against a wall of the pool instead of its bottom.
func sides(r *recorder) {
	title("Floating in water six deep, against the wall of a pool one cell wide, and against nothing")
	header("click on", "cell", "feet above the cell", "placed", "corrections")
	try := func(half int, on geom.Cell, face protocol.Face, what string, cell geom.Cell) {
		r.arena(0.5, -2, 0.5, pool(half, 6, 0))
		r.lookAt(on, face)
		r.hold(up, 60)
		y := r.Bot.Body.Position.Y - float64(cell.Y) - 1
		r.use(on, face)
		r.hold(up, 15)
		corrections := r.corrections
		row(what, cell.Offset(-origin.X, -origin.Y, -origin.Z), y, yes(r.is(cell, item)), corrections)
	}
	try(0, at(-1, -2, 0), protocol.East, "the wall", at(0, -2, 0))
	try(0, at(-1, -1, 0), protocol.East, "the wall", at(0, -1, 0))
	try(1, at(1, -2, 0), protocol.West, "the water beside the cell", at(1, -2, 0))
	try(1, at(0, -2, 0), protocol.Up, "the water in the cell itself", at(0, -2, 0))
}

// slow is stand in water two deep with a slow connection. Each block is awaited before the next click.
func slow(r *recorder) {
	title("Two blocks under the feet in water two deep, the answers come later by so many ticks, no prediction")
	header("ticks later", "clicks at (feet above the cell)", "stands over the water at tick", "corrections")
	for _, ticks := range []int{0, 2, 4, 6, 10} {
		r.arena(0.5, -3, 0.5, pool(1, 2, 1), hollow(1, 1))
		r.sinks()
		r.delay = ticks
		start, placed, clicks, done := r.tick, 0, []string{}, "never"
		isThere := func(n int) bool { return r.arrived(at(0, n-3, 0), item, 0) != "-" }
		for r.tick-start < 300 {
			y := r.up() + 3 - float64(placed)
			if placed == 2 && isThere(1) && r.Bot.Body.OnGround {
				done = fmt.Sprint(r.tick - start)
				break
			}
			if placed < 2 && y >= 1 && (placed == 0 || isThere(placed-1)) {
				r.lookAt(at(0, placed-4, 0), protocol.Up)
				r.use(at(0, placed-4, 0), protocol.Up)
				clicks = append(clicks, fmt.Sprintf("%d (%.2f)", r.tick-start, y))
				placed++
			}
			r.press(physics.Keys{Jump: placed < 2 || !isThere(1)})
		}
		r.delay = 0
		row(ticks, strings.Join(clicks, ", "), done, r.corrections)
	}
}

// guests are others in the cell.
func guests(r *recorder) {
	title("Somebody or something else in the cell, a click from beside it")
	header("what", "placed")
	cell := at(2, 0, 0)
	middle := fmt.Sprintf("%.1f %d %.1f", float64(cell.X)+0.5, cell.Y, float64(cell.Z)+0.5)
	for _, summon := range []string{"item %s {Item:{id:\"minecraft:dirt\",count:1}}", "pig %s {NoAI:1b}", "squid %s {NoAI:1b}",
		"armor_stand %s", "experience_orb %s {Value:1}"} {
		r.arena(0.5, 0, 0.5)
		r.do("summon " + fmt.Sprintf(summon, middle))
		r.lookAt(cell.Offset(0, -1, 0), protocol.Up)
		r.hold(nothing, 5)
		r.use(cell.Offset(0, -1, 0), protocol.Up)
		r.hold(nothing, 10)
		row(strings.Fields(summon)[0], yes(r.is(cell, item)))
	}
}

// swim is how fast the body gets on.
func swim(r *recorder) {
	title("Ticks for six blocks to the side, after two to get faster")
	header("how", "ticks", "ticks a block", "corrections")
	east := geom.Vec2{X: 1}
	for _, p := range []struct {
		name string
		deep int
		keys physics.Keys
	}{{"walking on land", 0, physics.Keys{Direction: east}}, {"sneaking on land", 0, sneakEast},
		{"floating with the jump key", 3, physics.Keys{Direction: east, Jump: true}},
		{"on the bottom of water three deep", 3, physics.Keys{Direction: east}},
		{"through water one deep", 1, physics.Keys{Direction: east}}} {
		commands := []string{}
		if p.deep > 0 {
			commands = append(commands, pool(6, p.deep, 0))
		}
		r.arena(-4.5, float64(-p.deep), 0.5, commands...)
		if p.keys.Jump {
			r.hold(up, 40)
		} else {
			r.sinks()
		}
		first := 0
		for range 300 {
			r.press(p.keys)
			if first == 0 && r.east() >= -2.5 {
				first = r.tick
			}
			if r.east() >= 3.5 {
				break
			}
		}
		row(p.name, r.tick-first, float64(r.tick-first)/6, r.corrections)
	}
}

// ---- over an edge

var sneakEast = physics.Keys{Direction: geom.Vec2{X: 1}, Sneak: true}

// edge is a place where the ground ends at x 1.
func edge() string { return fill(at(1, -8, -3), at(8, -1, 3), "air") }

func bridge(r *recorder) {
	title("Sneaking over the edge at x 1, from the middle of the cell before it")
	header("tick", "x of the feet", "the side is in sight from the eyes")
	r.arena(0.5, 0, 0.5, edge())
	last := -1.0
	for tick := range 40 {
		eyes := r.Bot.Body.Eyes()
		point := at(0, -1, 0).Vec().Add(middleOf(protocol.East))
		hit, ok := r.Bot.Grid.View.Ray(eyes, point.Sub(eyes), 1.01, false)
		if x := r.east(); tick%3 == 0 || x == last {
			row(tick, x, yes(ok && hit.Cell == at(0, -1, 0) && eyes.X > float64(origin.X)+1))
			if x == last {
				break
			}
		}
		last = r.east()
		r.press(sneakEast)
	}

	title("One click on the side of the last block, by where the feet are. The bot sneaks")
	header("x of the feet", "looks at the side", "placed", "block after ticks", "corrections")
	for _, x := range []float64{0.5, 0.9, 1.05, 1.2, 1.29} {
		for _, looks := range []bool{true, false} {
			r.arena(x, 0, 0.5, edge())
			if looks {
				r.lookAt(at(0, -1, 0), protocol.East)
			} else {
				r.Bot.LookAlong(geom.Vec{X: -1, Y: 1})
			}
			r.hold(physics.Keys{Sneak: true}, 3)
			start := r.tick
			r.use(at(0, -1, 0), protocol.East)
			r.hold(physics.Keys{Sneak: true}, 15)
			corrections := r.corrections
			row(x, yes(looks), yes(r.is(at(1, -1, 0), item)), r.arrived(at(1, -1, 0), item, start), corrections)
		}
	}

	title("A bridge of five, sneaking all the time, a click as soon as the side is in sight")
	header("prediction", "ticks later", "clicks at", "x at the clicks", "ticks until the middle of the fifth", "corrections")
	for _, predicts := range []bool{false, true} {
		for _, late := range []int{0, 3} {
			r.arena(0.5, 0, 0.5, edge())
			r.lookAt(at(0, -1, 0), protocol.East)
			r.hold(physics.Keys{Sneak: true}, 2)
			r.delay = late
			start, placed, clicks, places := r.tick, 0, []string{}, []string{}
			for r.tick-start < 400 && r.east() < 5.5 {
				if x := r.east(); placed < 5 && x > float64(placed)+1.05 && x < float64(placed)+1.6 {
					r.lookAt(at(placed, -1, 0), protocol.East)
					r.use(at(placed, -1, 0), protocol.East)
					if predicts {
						r.predict(at(placed+1, -1, 0))
					}
					clicks, places = append(clicks, fmt.Sprint(r.tick-start)), append(places, fmt.Sprintf("%.2f", x))
					placed++
				}
				r.press(sneakEast)
			}
			ticks, corrections := r.tick-start, r.corrections
			row(yes(predicts), late, strings.Join(clicks, " "), strings.Join(places, " "), ticks, corrections)
		}
	}
}

func step(r *recorder) {
	title("A block on the ground beside the feet, in the cell from x 1, by where the feet are")
	header("x of the feet", "the body reaches to", "placed", "corrections")
	for _, x := range []float64{0.5, 0.69, 0.7, 0.701, 0.71, 0.75, 0.9} {
		r.arena(x, 0, 0.5)
		r.lookAt(at(1, -1, 0), protocol.Up)
		r.hold(nothing, 2)
		at0 := r.east()
		r.use(at(1, -1, 0), protocol.Up)
		r.hold(nothing, 10)
		corrections := r.corrections
		row(at0, at0+r.Bot.Body.Radius(), yes(r.is(at(1, 0, 0), item)), corrections)
	}
}

func reaches(r *recorder) {
	title("How far: a click on the ground, by the distance from the eyes to the nearest point of the block")
	header("cells away", "distance to the block", "to the clicked point", "placed")
	for away := 3; away <= 7; away++ {
		r.arena(0.5, 0, 0.5)
		r.lookAt(at(away, -1, 0), protocol.Up)
		r.hold(nothing, 2)
		eyes, cell := r.Bot.Body.Eyes(), at(away, -1, 0)
		nearest := math.Hypot(float64(cell.X)-eyes.X, eyes.Y-float64(cell.Y)-1)
		r.use(cell, protocol.Up)
		r.hold(nothing, 10)
		row(away, nearest, eyes.Distance(cell.Vec().Add(middleOf(protocol.Up))), yes(r.is(at(away, 0, 0), item)))
	}
}

// ---- fluids

// after is what the server has in the cells when everything has flown where it goes.
func (r *recorder) after(ticks int, cells ...geom.Cell) string {
	r.hold(nothing, ticks)
	out := []string{}
	for _, cell := range cells {
		list := []string{}
		for _, c := range r.changes[cell] {
			list = append(list, fmt.Sprintf("%s@%d", c.name, c.tick))
		}
		if len(list) == 0 {
			list = append(list, "same")
		}
		out = append(out, strings.Join(list, " "))
	}
	return strings.Join(out, " / ")
}

// since makes the ticks of the notes count from now.
func (r *recorder) since() {
	r.tick = 0
	clear(r.changes)
}

func fluids(r *recorder) {
	title("A block into fluids. The bot stands on the ground beside. What becomes of the cells, name and level @ tick")
	header("place", "placed", "the cell", "the one beside it", "the one above it")
	try := func(what string, on geom.Cell, face protocol.Face, cell, beside geom.Cell, commands ...string) {
		r.arena(-0.5, 0, 0.5, commands...)
		r.hold(nothing, 60)
		r.lookAt(on, face)
		r.hold(nothing, 2)
		r.since()
		r.use(on, face)
		cells := strings.Split(r.after(140, cell, beside, cell.Offset(0, 1, 0)), " / ")
		row(what, yes(r.is(cell, item)), cells[0], cells[1], cells[2])
	}
	trench := fill(at(1, -1, -1), at(5, -1, 1), "air")
	deep := func(fluid string) string { return fill(at(1, -3, -1), at(5, -1, 1), fluid) }
	for _, fluid := range []string{"water", "lava"} {
		try("into still "+fluid+", from the rim", at(0, -1, 0), protocol.East, at(1, -1, 0), at(2, -1, 0), deep(fluid))
		try("into "+fluid+" that flows from one source, one cell from it", at(3, -2, 0), protocol.Up, at(3, -1, 0),
			at(4, -1, 0), trench, set(at(2, -1, 0), fluid))
		try("on the only source of "+fluid, at(2, -2, 0), protocol.Up, at(2, -1, 0), at(3, -1, 0), trench,
			set(at(2, -1, 0), fluid))
		try("beside still "+fluid+", into air", at(1, -1, 0), protocol.Up, at(1, 0, 0), at(2, -1, 0),
			fill(at(2, -2, -1), at(4, -1, 1), fluid))
	}
}

func open(r *recorder) {
	title("A stone taken away beside fluids (set to air by the server, with the updates). The cell: name and level @ tick")
	header("fluid", "where the fluid is", "the cell", "the fluid beside it")
	cell := at(3, -4, 0)
	for _, fluid := range []string{"water", "lava"} {
		for _, where := range []struct {
			name string
			at   geom.Cell
		}{{"below", cell.Offset(0, -1, 0)}, {"at the side", cell.Offset(1, 0, 0)}, {"above", cell.Offset(0, 1, 0)},
			{"below and one aside", cell.Offset(1, -1, 0)}} {
			r.arena(-0.5, 0, 0.5, set(where.at, fluid), fill(at(3, -2, 0), at(3, -1, 0), "air"))
			r.hold(nothing, 20)
			r.since()
			r.do(set(cell, "air"))
			cells := strings.Split(r.after(100, cell, where.at), " / ")
			row(fluid, where.name, cells[0], cells[1])
		}
	}
}

// ---- digging

// expected progress in one tick by the rules of the game, with the hand.
func progress(name string, eyesUnder, onGround bool) float64 {
	state := blocks.Of(testworld.State(name))
	part := 1 / state.Hardness / 30
	if state.NeedsTool {
		part = 1 / state.Hardness / 100
	}
	if eyesUnder {
		part /= 5
	}
	if !onGround {
		part /= 5
	}
	return part
}

type place struct {
	name                string
	deep                int // water
	keys                physics.Keys
	wall                int  // y of the block to dig
	eyesUnder, onGround bool // what it should be
	prepare             int  // ticks with the keys before
}

var places = []place{
	{"dry, on the ground", 0, nothing, 0, false, true, 2},
	{"water one deep, on the ground", 1, nothing, 0, false, true, 10},
	{"water three deep, on the bottom", 3, nothing, 0, true, true, 10},
	{"water two deep, floating at the surface", 2, up, 1, false, false, 60},
	{"in the middle of water eight deep", 0, nothing, 0, true, false, 0},
}

// steady keeps the height in the middle of the water.
func (r *recorder) steady(y float64) physics.Keys { return physics.Keys{Jump: r.up() < y} }

func dig(r *recorder) {
	title("Dirt with the hand: how many ticks after the start the server accepts the end")
	header("where", "eyes under water", "on the ground", "part in a tick by the rules", "full at", "0.7 at",
		"end sent at: broken after so many more ticks")
	for i, p := range places {
		isDeep := i == len(places)-1
		part := progress("dirt", p.eyesUnder, p.onGround)
		full := int(math.Ceil(1/part - 1e-9))
		enough := int(math.Ceil(0.7/part - 1e-9))
		answers, under, ground, count := []string{}, 0, 0, 0
		for _, ticks := range []int{enough - 3, enough - 2, enough - 1, enough, enough + 1, full - 1, full} {
			if ticks < 1 {
				continue
			}
			var cell geom.Cell
			keys := func() physics.Keys { return p.keys }
			if isDeep {
				cell = at(1, -3, 0)
				r.arena(0.5, -4, 0.5, pool(0, 8, 0), set(cell, "dirt"))
				keys = func() physics.Keys { return r.steady(-4) }
				r.hold(nothing, 1)
			} else {
				cell = at(1, p.wall-max(p.deep, 0), 0)
				commands := []string{set(cell, "dirt")}
				if p.deep > 0 {
					commands = append(commands, pool(0, p.deep, 0))
				}
				r.arena(0.5, float64(-p.deep), 0.5, commands...)
			}
			r.lookAt(cell, protocol.West)
			if p.onGround {
				r.sinks()
			}
			for range p.prepare {
				r.press(keys())
			}
			sequence := r.Bot.NextSequence()
			start := r.tick
			r.Bot.Game.Dig(protocol.DigStart, cell, protocol.West, sequence)
			r.Bot.Game.Punch()
			for range ticks {
				r.lookAt(cell, protocol.West)
				r.press(keys())
				r.Bot.Game.Punch()
				count++
				if r.eyesUnder() {
					under++
				}
				if r.Bot.Body.OnGround {
					ground++
				}
			}
			r.Bot.Game.Dig(protocol.DigStop, cell, protocol.West, r.Bot.NextSequence())
			ended := r.tick
			broken := "never"
			for range 300 {
				r.press(keys())
				if n := r.changes[cell]; len(n) > 0 && n[len(n)-1].tick >= start && n[len(n)-1].name != "dirt" {
					broken = fmt.Sprint(n[len(n)-1].tick - ended)
					break
				}
			}
			answers = append(answers, fmt.Sprintf("%d: %s", ticks, broken))
		}
		row(p.name, fmt.Sprintf("%d of %d", under, count), fmt.Sprintf("%d of %d", ground, count), part, full, enough,
			strings.Join(answers, "; "))
	}
}

// stop is about the last tick: the server counts the whole time with the speed that it finds at the end.
func stop(r *recorder) {
	title("The state changes while it digs dirt with the hand (15 ticks on dry ground, 75 when it floats)")
	header("what", "end sent at", "sum of the ticks by the rules", "broken after so many more ticks")
	try := func(what string, commands []string, y float64, cell geom.Cell, prepare func(), keys func(tick int) physics.Keys,
		ticks int) {
		r.arena(0.5, y, 0.5, append(commands, set(cell, "dirt"))...)
		r.lookAt(cell, protocol.West)
		prepare()
		sum := 0.0
		r.Bot.Game.Dig(protocol.DigStart, cell, protocol.West, r.Bot.NextSequence())
		for i := range ticks {
			r.lookAt(cell, protocol.West)
			r.press(keys(i))
			sum += progress("dirt", r.eyesUnder(), r.Bot.Body.OnGround)
			r.Bot.Game.Punch()
		}
		r.Bot.Game.Dig(protocol.DigStop, cell, protocol.West, r.Bot.NextSequence())
		ended, broken := r.tick, "never"
		for i := range 300 {
			r.press(keys(ticks + i))
			if n := r.changes[cell]; len(n) > 0 && n[len(n)-1].name != "dirt" {
				broken = fmt.Sprint(n[len(n)-1].tick - ended)
				break
			}
		}
		row(what, ticks, sum, broken)
	}
	still := func() { r.hold(nothing, 2) }
	jumpAt := func(first, last int) func(int) physics.Keys {
		return func(tick int) physics.Keys { return physics.Keys{Jump: tick == first || tick == last} }
	}
	try("on the ground, a jump two ticks before the end", nil, 0, at(1, 1, 0), still, jumpAt(13, 13), 15)
	try("a jump at the start, on the ground at the end", nil, 0, at(1, 1, 0), still, jumpAt(0, 0), 15)
	try("the same, until the sum is 1", nil, 0, at(1, 1, 0), still, jumpAt(0, 0), 25)
	try("floating, then sinking to the bottom of water two deep", []string{pool(0, 2, 0)}, -2, at(1, -1, 0),
		func() { r.hold(up, 60) }, func(int) physics.Keys { return nothing }, 40)
}

func air(r *recorder) {
	title("Air: on the bottom of water three deep, then up. Every hundredth, and each time it hurts")
	r.arena(0.5, -3, 0.5, pool(1, 3, 0), "effect give "+name+" instant_health 1 5 true")
	r.sinks()
	start, last, health := r.tick, 999, r.Bot.Status.Health
	header("tick", "what", "air", "health")
	first := r.Bot.Status.Air()
	row(0, "at the start", first, health)
	for r.tick-start < 400 {
		r.press(nothing)
		if air := r.Bot.Status.Air(); air != last && (air%100 == 0 || air > last) {
			row(r.tick-start, "", air, r.Bot.Status.Health)
			last = air
		} else {
			last = air
		}
		if r.Bot.Status.Health < health {
			health = r.Bot.Status.Health
			row(r.tick-start, "it hurts", r.Bot.Status.Air(), health)
		}
	}
	from := r.tick
	row(r.tick-start, "goes up", r.Bot.Status.Air(), r.Bot.Status.Health)
	isOut := false
	for r.tick-from < 200 && r.Bot.Status.Air() < 300 {
		r.press(up)
		if !isOut && !r.eyesUnder() {
			isOut = true
			row(r.tick-start, "the eyes are out", r.Bot.Status.Air(), r.Bot.Status.Health)
		}
	}
	row(r.tick-start, "full, or it does not get more", r.Bot.Status.Air(), r.Bot.Status.Health)
}
