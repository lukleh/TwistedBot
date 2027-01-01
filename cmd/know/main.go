// Know says what there is in the game and how to get it.
//
//	go run ./cmd/know get iron_pickaxe        all ways to get it
//	go run ./cmd/know uses block:lava         what it is good for
//	go run ./cmd/know plan 2 cake, bucket     the cheapest way to have these, from empty hands
//	go run ./cmd/know why bedrock             why it cannot be had
//	go run ./cmd/know all                     a plan for everything there is, or the reason
//	go run ./cmd/know -write                  make KNOWLEDGE.md again
//
// A name without a kind is an item. Options come before the command: -json prints the same for programs, and with
// -has iron_ingot=2,block:furnace the hands are not empty.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/lukleh/TwistedBot/internal/know"
)

func main() {
	if err := run(os.Stdout, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

var errUsage = errors.New("usage: know [-json] [-has THING=COUNT,...] get|uses|why THING, plan [COUNT] THING, ..., all; or know -write")

func run(out io.Writer, args []string) error {
	flags := flag.NewFlagSet("know", flag.ContinueOnError)
	asJSON := flags.Bool("json", false, "for programs")
	has := flags.String("has", "", "what is there already, as in iron_ingot=2,block:furnace")
	write := flags.Bool("write", false, "make KNOWLEDGE.md in this directory")
	if err := flags.Parse(args); err != nil {
		return err
	}
	now := &know.Now{Has: map[know.Thing]float64{}}
	if *has != "" {
		for part := range strings.SplitSeq(*has, ",") {
			name, count, _ := strings.Cut(part, "=")
			t, n, err := counted(count, name)
			if err != nil {
				return err
			}
			now.Has[t] += n
		}
	}
	switch {
	case *write:
		return os.WriteFile("KNOWLEDGE.md", []byte(table()), 0o644)
	case flags.Arg(0) == "all" && flags.NArg() == 1:
		return printAll(out, *asJSON, now)
	case flags.Arg(0) == "plan" && flags.NArg() > 1:
		return printPlan(out, *asJSON, now, strings.Join(flags.Args()[1:], " "))
	case flags.NArg() != 2:
		return errUsage
	}
	thing, err := named(flags.Arg(1))
	if err != nil {
		return err
	}
	switch flags.Arg(0) {
	case "get":
		return printWays(out, *asJSON, thing, know.To(thing))
	case "uses":
		return printWays(out, *asJSON, thing, know.For(thing))
	case "why":
		answer := why(thing, know.Obtainable(now))
		if *asJSON {
			return printJSON(out, map[string]any{"thing": thing, "why": answer})
		}
		fmt.Fprintf(out, "%s: %s\n", thing, answer)
		return nil
	}
	return errUsage
}

func why(t know.Thing, can func(know.Thing) bool) string {
	switch reason := know.Why(t); {
	case can(t):
		return "it can be had"
	case reason != "":
		return "it cannot be had: " + reason
	}
	return "missing: nobody has written down a way to it, nor why there is none"
}

func counted(count, name string) (know.Thing, float64, error) {
	t, err := named(strings.TrimSpace(name))
	if err != nil || count == "" {
		return t, 1, err
	}
	n, err := strconv.ParseFloat(count, 64)
	if err != nil || n <= 0 {
		return t, 0, fmt.Errorf("%q is no number of things", count)
	}
	return t, n, nil
}

func printPlan(out io.Writer, asJSON bool, now *know.Now, text string) error {
	var wish []know.Need
	for part := range strings.SplitSeq(text, ",") {
		part = strings.TrimSpace(part)
		count, name, found := strings.Cut(part, " ")
		if !found {
			count, name = "", part
		}
		t, n, err := counted(count, name)
		if err != nil {
			return err
		}
		wish = append(wish, know.Need{Of: []know.Thing{t}, Count: n})
	}
	plan, cannot := know.Find(context.Background(), now, wish)
	if asJSON {
		return printJSON(out, map[string]any{"plan": plan, "cannot": cannot})
	}
	for _, n := range cannot {
		fmt.Fprintf(out, "%s: %s\n", n, why(n.Of[0], know.Obtainable(now)))
	}
	if plan != nil && len(plan.Steps) > 0 {
		fmt.Fprintf(out, "%s%.0f ticks\n", plan, plan.Ticks)
	}
	return nil
}

func printAll(out io.Writer, asJSON bool, now *know.Now) error {
	names := slices.Sorted(slices.Values(know.Things()))
	can := know.Obtainable(now)
	plans := plansFor(now, names)
	found := map[string]any{}
	for i, name := range names {
		t, _ := know.Named(name)
		if !can(t) {
			if found[name] = map[string]string{"why": why(t, can)}; !asJSON {
				fmt.Fprintf(out, "%s: %s\n\n", name, why(t, can))
			}
			continue
		}
		if found[name] = plans[i]; !asJSON {
			fmt.Fprintf(out, "%s: %.0f ticks\n%s\n", name, plans[i].Ticks, plans[i])
		}
	}
	if asJSON {
		return printJSON(out, found)
	}
	return nil
}

// plansFor each of these alone, nil where there is none. They are the same as those of "plan".
func plansFor(now *know.Now, names []string) []*know.Plan {
	plans := make([]*know.Plan, len(names))
	can := know.Obtainable(now)
	var all sync.WaitGroup
	next := make(chan int)
	for range runtime.GOMAXPROCS(0) {
		all.Go(func() {
			for i := range next {
				if t, _ := know.Named(names[i]); can(t) {
					plans[i], _ = know.Find(context.Background(), now, []know.Need{{Of: []know.Thing{t}, Count: 1}})
				}
			}
		})
	}
	for i := range names {
		next <- i
	}
	close(next)
	all.Wait()
	return plans
}

// named is the thing, or an error with some that have a name like it.
func named(name string) (know.Thing, error) {
	if !strings.Contains(name, ":") {
		name = "item:" + name
	}
	if t, ok := know.Named(name); ok {
		return t, nil
	}
	_, id, _ := strings.Cut(name, ":")
	var like []string
	for _, other := range know.Things() {
		if strings.Contains(other, id) && (strings.Contains(name, "{") || !strings.Contains(other, "{")) {
			like = append(like, other)
		}
	}
	slices.Sort(like)
	if len(like) == 0 {
		return 0, fmt.Errorf("there is no %s in the game", name)
	}
	return 0, fmt.Errorf("there is no %s, but %s", name, strings.Join(like[:min(len(like), 20)], ", "))
}

func printWays(out io.Writer, asJSON bool, thing know.Thing, ways []*know.Way) error {
	facts := know.FactsOf(thing)
	if asJSON {
		return printJSON(out, map[string]any{"thing": thing, "facts": facts, "ways": ways})
	}
	fmt.Fprintln(out, thing)
	if known := describe(facts); known != "" {
		fmt.Fprintln(out, "  "+known)
	}
	for _, w := range ways {
		fmt.Fprintln(out, "- "+w.String())
	}
	return nil
}

func printJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", " ")
	return encoder.Encode(value)
}

// describe the facts that apply.
func describe(facts know.Facts) string {
	var out []string
	v := reflect.ValueOf(facts)
	for i := range v.NumField() {
		if !v.Field(i).IsZero() {
			name, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("json"), ",")
			out = append(out, fmt.Sprintf("%s %v", name, v.Field(i).Interface()))
		}
	}
	return strings.Join(out, ", ")
}
