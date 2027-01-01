// Command placing_reference records what the official server does when the bot places and digs blocks where a player
// would: under its feet in a jump, in water, over an edge. It builds each place with commands, so the server has to be
// one for tests, in a flat world and with RCON.
//
//	go run ./tools/placing_reference -port 25572 -rcon 25582 -password test -only jump,float > tables.md
//
// The body moves by internal/physics and by the keys of each trial. A correction is the server saying that it is
// somewhere else. Ticks count from the first key or click of the trial.
package main

import (
	"context"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/physics"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

const (
	name     = "place_rec"
	timeStep = 50 * time.Millisecond
	reach    = 9 // of the arena, to each side
)

// The arena is solid stone up to y -1 and air from y 0. All cells in the trials count from here.
var origin = geom.Cell{X: 3000, Y: -40, Z: 3000}

func at(x, y, z int) geom.Cell { return origin.Offset(x, y, z) }

// ---- commands of the server

type rcon struct{ net.Conn }

func dial(address, password string) (rcon, error) {
	to, err := net.Dial("tcp", address)
	if err != nil {
		return rcon{}, err
	}
	r := rcon{to}
	_, err = r.ask(3, password)
	return r, err
}

func (r rcon) ask(kind int32, text string) (string, error) {
	body := binary.LittleEndian.AppendUint32(nil, uint32(len(text)+10))
	body = binary.LittleEndian.AppendUint32(body, 1)
	body = binary.LittleEndian.AppendUint32(body, uint32(kind))
	if _, err := r.Write(append(append(body, text...), 0, 0)); err != nil {
		return "", err
	}
	var size int32
	if err := binary.Read(r, binary.LittleEndian, &size); err != nil {
		return "", err
	}
	answer := make([]byte, size)
	if _, err := io.ReadFull(r, answer); err != nil {
		return "", err
	}
	if int32(binary.LittleEndian.Uint32(answer)) == -1 {
		return "", fmt.Errorf("wrong password")
	}
	return string(answer[8 : size-2]), nil
}

// ---- what is recorded

type change struct {
	tick int
	name string
}

type recorder struct {
	*bot.Job
	server      rcon
	tick        int // counts all
	corrections int
	acks        map[int]int // sequence -> tick
	changes     map[geom.Cell][]change
	delay       int // ticks that everything from the server takes more
}

// heard notes when things have come, before the bot uses them.
func (r *recorder) heard(event protocol.Event) {
	switch e := event.(type) {
	case protocol.PlayerPosition:
		r.corrections++
	case protocol.BlockChangedAck:
		r.acks[e.Sequence] = r.tick
	case protocol.BlocksChanged:
		for _, c := range e.Changes {
			r.changes[c.Cell] = append(r.changes[c.Cell], change{r.tick, describe(c.State)})
		}
	}
}

func describe(id int) string {
	state := blocks.Of(id)
	if level := state.Property("level"); level != "" {
		return state.Name + level
	}
	return state.Name
}

// do the commands while the game goes on.
func (r *recorder) do(commands ...string) (last string) {
	done := make(chan string, 1)
	go func() {
		answer := ""
		for _, command := range commands {
			var err error
			if answer, err = r.server.ask(2, command); err != nil {
				panic(err)
			}
			if strings.Contains(answer, "<--[HERE]") || strings.Contains(answer, "Unknown") {
				panic(command + ": " + answer)
			}
		}
		done <- answer
	}()
	for {
		select {
		case last = <-done:
			return last
		default:
			r.Tick()
		}
	}
}

func fill(a, b geom.Cell, block string) string {
	return fmt.Sprintf("fill %d %d %d %d %d %d %s strict", a.X, a.Y, a.Z, b.X, b.Y, b.Z, block)
}

func set(c geom.Cell, block string) string {
	return fmt.Sprintf("setblock %d %d %d %s", c.X, c.Y, c.Z, block)
}

// name of the block that the server has there.
func (r *recorder) is(c geom.Cell, block string) bool {
	return strings.Contains(r.do(fmt.Sprintf("execute if block %d %d %d %s", c.X, c.Y, c.Z, block)), "passed")
}

// where the server thinks the feet are, from the origin.
func (r *recorder) serverY() float64 {
	answer := r.do("data get entity " + name + " Pos[1]")
	y := 0.0
	fmt.Sscanf(answer[strings.LastIndex(answer, ": ")+2:], "%f", &y)
	return y - float64(origin.Y)
}

// arena is made new, with the extra commands, and the bot stands at the point.
func (r *recorder) arena(x, y, z float64, commands ...string) {
	b := r.Bot
	r.delay = 0
	all := []string{fmt.Sprintf("tp %s %d %d %d 0 0", name, origin.X, origin.Y+14, origin.Z)}
	all = append(all, fill(at(-reach, -14, -reach), at(reach, -1, reach), "stone"),
		fill(at(-reach, 0, -reach), at(reach, 11, reach), "air"),
		fill(at(-1, 13, -1), at(1, 13, 1), "stone"),
		fmt.Sprintf("kill @e[type=!player,x=%d,y=%d,z=%d,distance=..40]", origin.X, origin.Y, origin.Z),
		"clear "+name, "item replace entity "+name+" hotbar.0 with cobblestone 64",
		"effect give "+name+" fire_resistance infinite 0 true")
	all = append(all, commands...)
	r.do(all...)
	r.Wait(3)
	r.do(fmt.Sprintf("tp %s %f %f %f 0 0", name, float64(origin.X)+x, float64(origin.Y)+y, float64(origin.Z)+z))
	r.Wait(2)
	b.Inventory.Hold(bot.FirstRowSlot)
	r.Wait(8)
	r.corrections = 0
	clear(r.changes)
}

func (r *recorder) up() float64   { return r.Bot.Body.Position.Y - float64(origin.Y) }
func (r *recorder) east() float64 { return r.Bot.Body.Position.X - float64(origin.X) }

// press the keys for one tick.
func (r *recorder) press(keys physics.Keys) {
	r.Bot.Press(keys)
	r.Tick()
}

func (r *recorder) hold(keys physics.Keys, ticks int) {
	for range ticks {
		r.press(keys)
	}
}

// middleOf the face, from the corner of its block.
func middleOf(face protocol.Face) geom.Vec {
	return [...]geom.Vec{protocol.Down: {X: 0.5, Z: 0.5}, protocol.Up: {X: 0.5, Y: 1, Z: 0.5},
		protocol.North: {X: 0.5, Y: 0.5}, protocol.South: {X: 0.5, Y: 0.5, Z: 1},
		protocol.West: {Y: 0.5, Z: 0.5}, protocol.East: {X: 1, Y: 0.5, Z: 0.5}}[face]
}

// use what the bot holds on the face, in this tick, before the body moves. As the client does it.
func (r *recorder) use(cell geom.Cell, face protocol.Face) (sequence int) {
	sequence = r.Bot.NextSequence()
	r.Bot.Game.UseItemOn(cell, face, middleOf(face), sequence)
	r.Bot.Game.Punch()
	return sequence
}

func (r *recorder) lookAt(cell geom.Cell, face protocol.Face) {
	r.Bot.LookAt(cell.Vec().Add(middleOf(face)))
}

// arrived is the tick when the block became this, from the start, or "-".
func (r *recorder) arrived(cell geom.Cell, block string, start int) string {
	for _, c := range r.changes[cell] {
		if c.tick >= start && strings.HasPrefix(c.name, block) {
			return fmt.Sprint(c.tick - start)
		}
	}
	return "-"
}

func (r *recorder) acked(sequence, start int) string {
	if tick, ok := r.acks[sequence]; ok {
		return fmt.Sprint(tick - start)
	}
	return "-"
}

func title(format string, args ...any) { fmt.Printf("\n### "+format+"\n\n", args...) }

func note(format string, args ...any) { fmt.Printf("\n"+format+"\n", args...) }

func header(names ...string) {
	row(toAny(names)...)
	fmt.Println("|" + strings.Repeat("---|", len(names)))
}

func toAny(names []string) (out []any) {
	for _, n := range names {
		out = append(out, n)
	}
	return out
}

func row(values ...any) {
	parts := make([]string, len(values))
	for i, v := range values {
		if f, ok := v.(float64); ok {
			v = fmt.Sprintf("%.3f", f)
		}
		parts[i] = fmt.Sprint(v)
	}
	fmt.Println("| " + strings.Join(parts, " | ") + " |")
}

func yes(is bool) string {
	if is {
		return "yes"
	}
	return "no"
}

// ---- main

func main() {
	port := flag.Int("port", 25572, "of the server")
	rconPort := flag.Int("rcon", 25582, "of its RCON")
	password := flag.String("password", "test", "of its RCON")
	only := flag.String("only", "", "the trials to do, all when empty")
	flag.Parse()
	server, err := dial(fmt.Sprintf("127.0.0.1:%d", *rconPort), *password)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer server.Close()
	ctx, stop := context.WithCancel(context.Background())
	client := protocol.NewClient(protocol.Options{Host: "127.0.0.1", Port: *port, Name: name, Locale: "en_gb",
		ViewDistance: 6, Log: slog.New(slog.NewTextHandler(os.Stderr, nil))})
	b, r := bot.New("nobody"), &recorder{server: server, acks: map[int]int{}, changes: map[geom.Cell][]change{}}
	isDone := false
	b.Idle = func(bool) bot.Order {
		return bot.Order{Skill: "record", Title: "record", Run: func(j *bot.Job) {
			if !isDone {
				r.Job = j
				if failed := routine.Try(func() { r.all(*only) }); failed != nil {
					fmt.Fprintln(os.Stderr, failed)
				}
				isDone = true
			}
			j.Wait(1)
		}}
	}
	ended := make(chan struct{})
	go func() { _ = client.Run(ctx); close(ended) }()
	r.play(b, client.Events(), func() bool { return isDone })
	stop()
	for range client.Events() {
	}
	<-ended
}

type late struct {
	tick  int
	batch []protocol.Event
}

// play is Bot.Run, with a server that is as far as the trial wants.
func (r *recorder) play(b *bot.Bot, events <-chan []protocol.Event, isDone func() bool) {
	var waiting []late
	next := time.Now()
	timer := time.NewTimer(0)
	take := func() {
		for len(waiting) > 0 && waiting[0].tick <= r.tick {
			for _, event := range waiting[0].batch {
				r.heard(event)
				b.Apply(event)
			}
			waiting = waiting[1:]
		}
	}
	for !isDone() {
		select {
		case batch := <-events:
			waiting = append(waiting, late{r.tick + r.delay, batch})
			take()
		case <-timer.C:
			take()
			b.Tick()
			r.tick++
			next = next.Add(timeStep)
			if earliest := time.Now().Add(-timeStep); next.Before(earliest) {
				next = earliest
			}
			timer.Reset(time.Until(next))
		}
	}
}

type trial struct {
	name string
	run  func(*recorder)
}

func (r *recorder) all(only string) {
	r.do("gamemode survival "+name, fmt.Sprintf("forceload add %d %d %d %d", origin.X-reach, origin.Z-reach,
		origin.X+reach, origin.Z+reach), fill(at(-1, 13, -1), at(1, 13, 1), "stone"))
	for _, t := range trials {
		if only == "" || slices.Contains(strings.Split(only, ","), t.name) {
			t.run(r)
		}
	}
	r.do(fill(at(-reach, -14, -reach), at(reach, 13, reach), "air"), fmt.Sprintf("forceload remove %d %d %d %d", origin.X-reach, origin.Z-reach, origin.X+reach, origin.Z+reach))
}
