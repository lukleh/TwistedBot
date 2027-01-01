// Debuglog reads the debug log of the bot, bot_debug.<time>.jsonl.gz, which it writes with -log2file.
//
//	go run ./cmd/debuglog explain -at 21:21:36 FILE            what it did around then, and why
//	go run ./cmd/debuglog show -from 21:21:30 -to 21:21:40 -kind search,fight FILE
//	go run ./cmd/debuglog show -ticks 1200-1300 -json FILE     the lines as they are, for another program
//	go run ./cmd/debuglog scenes FILE                          what has ended badly
//	go run ./cmd/debuglog scene -at 21:21:36 FILE              draws the blocks around the bot, layer by layer
//	go run ./cmd/debuglog test -at 21:21:36 FILE               writes that scene as a unit test
//
// Each line of the file is a JSON object with t (the time), tick, kind, and fields of its own. The kinds:
//
//	start    the program: arguments, source, which part of the log this is
//	text     a line of the readable log
//	state    how the bot is, once in a second and when it changes: what it does (doing, doing_for), what it waits for and
//	         for how long already and at most (waits, waited, waits_most), where in the code (code), for how many ticks it
//	         has got nowhere (stands), why it cannot move at all (still), mobs that it knows of (near) and those that only
//	         the server knows of (hidden), the slowest tick since the last one (worst_ms, worst_tick)
//	items    what it carries, when that changes
//	job      start and end of an order, a need, an alarm, with the reason
//	plan     the steps with their prices, the ways to each goal that were compared, what is put off
//	search   a search for a way: the question, the answer, and why there is none: the steps that were refused, by which
//	         rule, with the blocks there
//	ground   a look for something in the ground: what it has decided, and why the blocks that it leaves out are no good
//	finds    the coal, iron and diamonds near it that it has seen: what each vein is worth, the way, why it does not get it
//	left_out a step or a thing that the bot leaves out because it has died around there, once after each death
//	dig_plan the search for a tunnel, for stairs, for a way out: the steps that it must not dig, by which rule and block
//	look     where it goes to see more when it knows no way, and why there
//	refuge   where it runs to
//	fight    each tick of a fight or a flight: the mobs, who of them counts and why, what the bot does, why not along its
//	         way (aside), why it has no way any more (dropped)
//	watch    the same mobs when there is no fight: why none of them is a danger
//	hurt     who was hurt, by whom and how, the bot and the mobs near it
//	blow     a blow of the bot
//	dig, place, click    work on a block: what was there, what came of it
//	scene    the blocks, mobs and items around when something has ended badly
//	no_scene the same without the blocks, because there is a scene of it already
//	slow     a tick that took long, and which part of it; or one that came late
//	lost     so many lines were lost from then until then, because the disk was too slow
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

const usage = "debuglog explain|show|scenes|scene|test [flags] FILE...; 'debuglog show -h' lists the flags, the source what is in the file"

type settings struct {
	at, from, to moment
	around       time.Duration
	ticks, kinds string
	json, real   bool
	number       int
	files        []string
}

func main() {
	out := bufio.NewWriter(os.Stdout)
	err := run(os.Args[1:], out)
	out.Flush()
	if err == flag.ErrHelp {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", usage)
	}
	var s settings
	flags := flag.NewFlagSet("debuglog "+args[0], flag.ContinueOnError)
	switch args[0] {
	case "explain":
		flags.Var(&s.at, "at", "the `time` to explain, such as 21:21:36")
		flags.DurationVar(&s.around, "around", 5*time.Second, "so long before and after it")
	case "show":
		flags.Var(&s.from, "from", "first `time`, such as 21:21:36")
		flags.Var(&s.to, "to", "last `time`")
		flags.StringVar(&s.ticks, "ticks", "", "only these `ticks`, such as 1200-1300")
		flags.StringVar(&s.kinds, "kind", "", "only these `kinds`, with commas between them")
		flags.BoolVar(&s.json, "json", false, "the lines as they are")
	case "scenes":
	case "scene", "test":
		flags.Var(&s.at, "at", "the `time` of the scene, or of the first one after it")
		flags.IntVar(&s.number, "number", 0, "the `number` of the scene, as the command scenes lists them")
		flags.BoolVar(&s.real, "real", false, "what was really there, not what the bot had seen")
	default:
		return fmt.Errorf("%s", usage)
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if s.files = flags.Args(); len(s.files) == 0 {
		return fmt.Errorf("which file?")
	}
	switch args[0] {
	case "explain":
		if s.at.at.IsZero() && !s.at.isClock {
			return fmt.Errorf("explain needs -at")
		}
		return explain(s, out)
	case "show":
		return show(s, out)
	case "scenes":
		return listScenes(s, out)
	}
	found, err := findScene(s)
	if err != nil {
		return err
	}
	if args[0] == "scene" {
		found.draw(out, s.real)
		return nil
	}
	return found.writeTest(out, s.real)
}

// ---- show

func show(s settings, out io.Writer) error {
	first, last := 0, int(^uint(0)>>1)
	if s.ticks != "" {
		from, to, isRange := strings.Cut(s.ticks, "-")
		var err error
		if first, err = strconv.Atoi(from); err != nil {
			return fmt.Errorf("ticks are such as 1200-1300")
		}
		if last = first; isRange {
			if last, err = strconv.Atoi(to); err != nil {
				return fmt.Errorf("ticks are such as 1200-1300")
			}
		}
	}
	kinds := strings.FieldsFunc(s.kinds, func(c rune) bool { return c == ',' })
	var from, to time.Time
	isFirst := true
	return readAll(s.files, func(r *record) bool {
		if isFirst {
			isFirst = false
			if s.from != (moment{}) {
				from = s.from.after(r.time)
			}
			if s.to != (moment{}) {
				to = s.to.after(r.time)
			}
		}
		if !to.IsZero() && r.time.After(to) {
			return !r.isOver(to)
		}
		if r.time.Before(from) || r.tick < first || r.tick > last || len(kinds) > 0 && !slices.Contains(kinds, r.kind) {
			return true
		}
		if s.json {
			out.Write(r.line)
			return true
		}
		fmt.Fprintf(out, "%s %d %s", r.time.Format("15:04:05.000"), r.tick, r.kind)
		for _, f := range r.fields[min(3, len(r.fields)):] {
			fmt.Fprintf(out, " %s=%s", f.name, f.value)
		}
		fmt.Fprintln(out)
		return true
	})
}
