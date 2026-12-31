// Know says what there is in the game and how to get it.
//
//	go run ./cmd/know get iron_pickaxe        all ways to get it
//	go run ./cmd/know uses block:lava         what it is good for
//
// A name without a kind is an item. With -json, before the command, it prints the same for programs.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/know"
)

func main() {
	if err := run(os.Stdout, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

var errUsage = errors.New("usage: know [-json] get|uses THING")

func run(out io.Writer, args []string) error {
	flags := flag.NewFlagSet("know", flag.ContinueOnError)
	asJSON := flags.Bool("json", false, "for programs")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() < 2 {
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
	}
	return errUsage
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
		if strings.Contains(other, id) {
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
