// Command record does one thing on a real server, such as a click with a bucket, and writes down every packet that comes
// after it. It is for finding out what tells safely that something has worked, before code for it is written.
//
//	go run ./cmd/record -port 25572 -rcon 25582 -password test cmd/record/using.txt
//	go run ./cmd/record -only "bucket, a source" cmd/record/using.txt
//
// The server has to be one for tests, with RCON: each trial starts in an empty room of stone, made with commands. A file
// has trials, each with a line "== name" and then one line for each of these, in this order of time. Places count from the
// cell in which the bot stands; the floor is y -1. Lines that begin with # are for people.
//
//	run COMMAND          of the server, as the bot and from its cell, so ~2 ~-1 ~ is a block of the floor and @s the bot
//	look X Y Z           turns the head to the point
//	sneak                until the end of the trial
//	click X Y Z FACE     with what it holds on the block, in the middle of the side: down, up, north, south, west, east
//	click X Y Z FACE x y z   the same at this point of the block
//	use                  what it holds, along the look
//	release              what it was using
//	hit TYPE             the nearest entity of the type
//	interact TYPE        a click on it with what it holds
//	mark                 asks for an answer that comes after all that was done before, see bot.Bot.Mark
//	dig X Y Z FACE       starts to dig, and stop X Y Z FACE says that it is done
//	wait N               ticks between two of these
//	ticks N              how long to write, 40 without it
//	times N              how many times to do the whole trial
//
// The time is in ticks and counts from the first thing that the bot does. What the bot says all the time (where it is, the
// end of its tick) and what the server says all the time (clocks, chunks) is only counted.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/protocol"
	"github.com/lukleh/TwistedBot/internal/routine"
)

const timeStep = 50 * time.Millisecond

type settings struct {
	port, rcon               int
	password, name, only, at string
	registries               string
}

func main() {
	var s settings
	flag.IntVar(&s.port, "port", 25565, "of the server")
	flag.IntVar(&s.rcon, "rcon", 25575, "`port` of its RCON")
	flag.StringVar(&s.password, "password", "test", "of its RCON")
	flag.StringVar(&s.name, "name", "recorder", "`name` of the bot")
	flag.StringVar(&s.only, "only", "", "trials with this `text` in their name")
	flag.StringVar(&s.at, "at", "7000,100,-7000", "`x,y,z` of the cell in which the bot stands")
	flag.StringVar(&s.registries, "registries", "", "`registries.json` of the official data generator, for the names of sounds")
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	if err := record(s, flag.Arg(0)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func record(s settings, file string) error {
	text, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	trials, err := parse(string(text))
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	r := &recorder{name: s.name}
	if _, err := fmt.Sscanf(s.at, "%d,%d,%d", &r.origin.X, &r.origin.Y, &r.origin.Z); err != nil {
		return fmt.Errorf("-at %s: %w", s.at, err)
	}
	if s.registries != "" {
		if r.sounds, err = soundsIn(s.registries); err != nil {
			return err
		}
	}
	if r.console, err = dial(fmt.Sprintf("127.0.0.1:%d", s.rcon), s.password); err != nil {
		return err
	}
	defer r.console.Close()
	door, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer door.Close()

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	client := protocol.NewClient(protocol.Options{Host: "127.0.0.1", Port: door.Addr().(*net.TCPAddr).Port, Name: s.name,
		Locale: "en_gb", ViewDistance: 4, Log: slog.New(slog.NewTextHandler(os.Stderr, nil))})
	b := bot.New("")
	var failed error
	b.Idle = func(bool) bot.Order {
		return bot.Order{Skill: "record", Title: "record", Run: func(j *bot.Job) {
			r.Job = j
			if f := routine.Try(func() { r.all(trials, s.only) }); f != nil {
				failed = fmt.Errorf("%s", f.Detail)
			}
			stop()
			j.Wait(1)
		}}
	}
	var running sync.WaitGroup
	running.Go(func() {
		from, err := door.Accept()
		if err != nil {
			return
		}
		to, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", s.port))
		if err != nil {
			from.Close()
			return
		}
		door.Close() // when this connection is lost, the recording has failed
		protocol.Tap(from, to, r.hear)
	})
	running.Go(func() { client.Run(ctx) })
	b.Run(ctx, client.Events(), nil)
	stop()
	for range client.Events() {
	}
	door.Close()
	running.Wait()
	return failed
}

// heard is a packet and when it went by.
type heard struct {
	protocol.Packet
	at time.Time
}

type recorder struct {
	*bot.Job
	console *console
	name    string
	origin  geom.Cell
	sounds  []string

	mutex  sync.Mutex
	isOn   bool
	heard  []heard
	sneaks bool
}

// hear is called from the goroutines of the connection.
func (r *recorder) hear(packet protocol.Packet) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if r.isOn {
		r.heard = append(r.heard, heard{packet, time.Now()})
	}
}

func (r *recorder) listen(isOn bool) (all []heard) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	all, r.heard, r.isOn = r.heard, nil, isOn
	return all
}

// tick with the keys of the trial.
func (r *recorder) tick(count int) {
	for range count {
		keys := r.Bot.Body.Hold(&r.Bot.Grid.View)
		keys.Sneak = keys.Sneak || r.sneaks
		r.Bot.Press(keys)
		r.Tick()
	}
}

// do the commands while the game goes on.
func (r *recorder) do(commands ...string) {
	done := make(chan error, 1)
	go func() {
		for _, command := range commands {
			answer, err := r.console.ask(commandKind, command)
			if err == nil && strings.Contains(answer, "<--[HERE]") {
				err = fmt.Errorf("%s: %s", command, answer)
			}
			if err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for {
		select {
		case err := <-done:
			if err != nil {
				routine.Fail(routine.Refused, "%v", err)
			}
			return
		default:
			r.tick(1)
		}
	}
}

const roomSize = 8 // to each side; water does not get out of it

func (r *recorder) all(trials []trial, only string) {
	o, n := r.origin, roomSize+1
	r.do(fmt.Sprintf("gamemode survival %s", r.name), fmt.Sprintf("tp %s %d %d %d", r.name, o.X, o.Y, o.Z))
	r.tick(20)
	area := func(a, b geom.Cell) string { return fmt.Sprintf("%d %d %d %d %d %d", a.X, a.Y, a.Z, b.X, b.Y, b.Z) }
	for _, t := range trials {
		if !strings.Contains(t.name, only) {
			continue
		}
		for number := range t.times {
			r.sneaks = false
			r.do("fill "+area(o.Offset(-n, -4, -n), o.Offset(n, 6, n))+" stone strict",
				"fill "+area(o.Offset(-n+1, 0, -n+1), o.Offset(n-1, 5, n-1))+" air strict",
				fmt.Sprintf("tp %s %.1f %d %.1f -90 0", r.name, float64(o.X)+0.5, o.Y, float64(o.Z)+0.5),
				fmt.Sprintf("kill @e[type=!player,x=%d,y=%d,z=%d,distance=..20]", o.X, o.Y, o.Z),
				"clear "+r.name, "effect clear "+r.name, "effect give "+r.name+" instant_health",
				"item replace entity "+r.name+" weapon.offhand with air")
			fmt.Printf("\n## %s", t.name)
			if t.times > 1 {
				fmt.Printf(", %d of %d", number+1, t.times)
			}
			fmt.Println()
			r.try(t)
		}
	}
	r.do("fill "+area(o.Offset(-n, -4, -n), o.Offset(n, 6, n))+" air strict", "clear "+r.name)
}

func (r *recorder) try(t trial) {
	isOn := false
	var start time.Time
	before := r.Bot.Grid.Freeze()
	for _, s := range t.steps {
		if s.acts() && !isOn {
			r.tick(20) // what the commands have changed is settled, and a wait after an earlier trial is over
			fmt.Printf("holds %s, looks at %s\n\n", stackText(r.Bot.Inventory.Held()), r.looksAt())
			before = r.Bot.Grid.Freeze()
			isOn, start = true, time.Now()
			r.listen(true)
		}
		s.do(r, s)
	}
	r.tick(t.ticks)
	r.tell(r.listen(false), start, before)
	fmt.Printf("\nholds %s\n", stackText(r.Bot.Inventory.Held()))
}
