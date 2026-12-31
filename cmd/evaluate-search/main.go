// Evaluate-search measures how well the bot finds its way, on the ground of a saved world and without a server.
//
//	go run ./cmd/evaluate-search --world /path/to/save --save now.json
//	go run ./cmd/evaluate-search --world /path/to/save --compare before.json
//
// At each place of tools/scenarios the same ways are searched each time, of these kinds:
//
//	near    to somewhere that it can get to, up to 24 blocks away
//	far     to somewhere that it can get to, farther than 40 blocks away, over at most 200
//	closed  to somewhere that it cannot get to, such as a cave without an entrance
//	ore     to one of the places from which it could dig the nearest coal, whether it can get there or not
//
// What is right does not come from the search. This walks through all cells that the bot can get to, as far as the
// ground is loaded, and takes the best way there. The table says for each kind:
//
//	right     how many of the answers are right: a way where there is one, and none where there is none. To give up is
//	          wrong, and so is a way with a step that the bot cannot take
//	longer    how much longer than the best way those are that it has found, on average, in percent
//	median    seconds for a way, in which the bot stands; 95% and most are for the slow ones
//	cells     how many the search has looked at, at most
//
// The results of tools/evaluate/search.py can be compared too: the ways are the same.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
	"github.com/lukleh/TwistedBot/internal/path"
)

type spot struct {
	name string
	x, z int
}

// places are those of tools/scenarios.
var places = []spot{{"forest", 0, 0}, {"village", 336, 1456}, {"dark_forest", -192, 192}, {"swamp", -448, -96},
	{"hills", -416, -416}, {"snow_slope", 640, -704}}

const (
	radius       = 3 // chunks to each side
	starts, ways = 3, 4
	seed         = 1
	farthest     = 200 // as long as the way there may be, with what water costs
	reach        = 4   // blocks from the feet to an ore
)

type cellJSON [3]int

type result struct {
	Place   string   `json:"place"`
	Kind    string   `json:"kind"`
	Start   cellJSON `json:"start"`
	Goal    cellJSON `json:"goal"`
	Goals   int      `json:"goals"`
	Seconds float64  `json:"seconds"`
	Best    *float64 `json:"best"` // nil when there is no way
	Cost    *float64 `json:"cost"` // nil when it has found none
	Outcome string   `json:"outcome,omitempty"`
	Cells   int      `json:"cells,omitempty"`
}

func (r *result) isRight() bool {
	return (r.Cost == nil) == (r.Best == nil) && (r.Outcome == "" || r.Cost != nil || r.Outcome == path.NoWay.String())
}

// ---- what is right

// truth has all places where the bot can be, and the steps between them.
type truth struct {
	space  *path.Space
	places []*path.Place // in the order of the chunks, and by y, z and x in each
	number map[geom.Cell]int32
	steps  [][]int32
}

func newTruth(g *grid.Grid) *truth {
	t := &truth{space: path.NewSpace(&g.View), number: map[geom.Cell]int32{}}
	for _, column := range g.Columns() {
		chunk := g.Chunk(column)
		for y := chunk.MinY; y < chunk.MinY+16*len(chunk.Sections); y++ {
			for i := range 256 {
				c := geom.Cell{X: column.X*16 + i&15, Y: y, Z: column.Z*16 + i>>4}
				state, below := g.At(c), chunk.Get(c.X, y-1, c.Z)
				if state.IsFull || state == blocks.Air && below == 0 {
					continue
				}
				if place := t.space.At(c); place.IsReachable() {
					t.number[c] = int32(len(t.places))
					t.places = append(t.places, place)
				}
			}
		}
	}
	for _, place := range t.places {
		var steps []int32
		for _, to := range t.space.Next(place) {
			steps = append(steps, t.number[to.Cell])
		}
		t.steps = append(t.steps, steps)
	}
	return t
}

// costOf a step as path.Query describes it, once more so that a mistake there shows here.
func costOf(from, to *path.Place) float64 {
	cost := math.Hypot(float64(from.Cell.X-to.Cell.X), float64(from.Cell.Z-to.Cell.Z))
	if from.Cell.Y < to.Cell.Y {
		cost += 0.5
	} else if from.Cell.Y > to.Cell.Y {
		cost += 0.3
	}
	if to.Block.IsWater {
		cost += 4
	}
	if to.Block.Name == "farmland" && from.FloorY-to.FloorY > 0.5 {
		cost += 20
	}
	return cost
}

// costsFrom the start of the best way to each cell that the bot can get to; infinite for the others.
func (t *truth) costsFrom(start int32) (costs []float64, count int) {
	costs = make([]float64, len(t.places))
	for i := range costs {
		costs[i] = math.Inf(1)
	}
	costs[start] = 0
	// Costs have few different values below the next whole number, so buckets of that size settle soon.
	buckets := [][]int32{{start}}
	for i := 0; i < len(buckets); i++ {
		for n := 0; n < len(buckets[i]); n++ {
			from := buckets[i][n]
			if int(costs[from]) != i {
				continue // it has got a better one
			}
			for _, to := range t.steps[from] {
				total := costs[from] + costOf(t.places[from], t.places[to])
				if total >= costs[to] {
					continue
				}
				costs[to] = total
				for int(total) >= len(buckets) {
					buckets = append(buckets, nil)
				}
				buckets[int(total)] = append(buckets[int(total)], to)
			}
		}
	}
	for _, cost := range costs {
		if !math.IsInf(cost, 1) {
			count++
		}
	}
	return costs, count
}

// costOf a way that the search has found, nil when the bot cannot go there like that.
func (t *truth) costOf(way []geom.Cell, start geom.Cell, goals []geom.Cell) *float64 {
	if len(way) == 0 || way[0] != start || !slices.Contains(goals, way[len(way)-1]) {
		return nil
	}
	sum := 0.0
	for i := 1; i < len(way); i++ {
		from, to := t.number[way[i-1]], t.number[way[i]]
		if t.places[to].Cell != way[i] || !slices.Contains(t.steps[from], to) {
			return nil
		}
		sum += costOf(t.places[from], t.places[to])
	}
	return &sum
}

// ---- the ways

type task struct {
	kind  string
	start geom.Cell
	goals []geom.Cell
	best  *float64
}

// tasksOf a place. The starts are on the ground, where nothing is above.
func tasksOf(g *grid.Grid, t *truth, at spot) (out []task) {
	r := newRandom(fmt.Sprintf("%d %s", seed, at.name))
	var cells []geom.Cell
	for _, place := range t.places {
		cells = append(cells, place.Cell)
	}
	slices.SortFunc(cells, func(a, b geom.Cell) int { return cmp.Or(a.X-b.X, a.Y-b.Y, a.Z-b.Z) })
	tops, order := map[[2]int]geom.Cell{}, [][2]int{}
	for _, c := range cells { // of a column the higher ones come later
		if g.At(c).IsWater {
			continue
		}
		key := [2]int{c.X, c.Z}
		if _, ok := tops[key]; !ok {
			order = append(order, key)
		}
		tops[key] = c
	}
	var nearMiddle []geom.Cell
	for _, key := range order {
		if math.Hypot(float64(key[0]-at.x), float64(key[1]-at.z)) < 32 {
			nearMiddle = append(nearMiddle, tops[key])
		}
	}
	coal, ores := map[int]bool{}, []geom.Cell{}
	for id := range gamedata.StateCount {
		if name := blocks.Of(id).Name; name == "coal_ore" || name == "deepslate_coal_ore" {
			coal[id] = true
		}
	}
	for _, column := range g.Columns() {
		ores = append(ores, g.Chunk(column).Find(coal)...)
	}
	tried := 0
	for range starts {
		if len(nearMiddle) == 0 || tried == 200 {
			break
		}
		var start geom.Cell
		var costs []float64
		for count := 0; count < 500 && tried < 200; tried++ { // not from the top of a tree
			start = choice(r, nearMiddle)
			costs, count = t.costsFrom(t.number[start])
		}
		costTo := func(c geom.Cell) float64 { return costs[t.number[c]] }
		for _, kind := range []struct {
			name string
			fits func(distance, cost float64) bool
		}{
			{"near", func(distance, cost float64) bool { return !math.IsInf(cost, 1) && 4 < distance && distance <= 24 }},
			{"far", func(distance, cost float64) bool { return distance > 40 && cost < farthest }},
			{"closed", func(distance, cost float64) bool { return math.IsInf(cost, 1) && distance < 64 }},
		} {
			var found []geom.Cell
			for _, c := range cells {
				if kind.fits(c.Distance(start), costTo(c)) {
					found = append(found, c)
				}
			}
			for _, c := range sample(r, found, min(ways, len(found))) {
				out = append(out, task{kind.name, start, []geom.Cell{c}, lowest(costTo(c))})
			}
		}
		slices.SortFunc(ores, func(a, b geom.Cell) int {
			return cmp.Or(cmp.Compare(a.Distance(start), b.Distance(start)), a.X-b.X, a.Y-b.Y, a.Z-b.Z)
		})
		for number := range ways {
			goals, best := map[geom.Cell]bool{}, math.Inf(1)
			for _, ore := range ores[min(4*number, len(ores)):min(4*number+4, len(ores))] {
				for _, c := range around(ore) {
					if _, ok := t.number[c]; ok {
						goals[c] = true
						best = min(best, costTo(c))
					}
				}
			}
			if len(goals) > 0 {
				sorted := []geom.Cell{}
				for _, c := range cells {
					if goals[c] {
						sorted = append(sorted, c)
					}
				}
				out = append(out, task{"ore", start, sorted, lowest(best)})
			}
		}
	}
	return out
}

func lowest(cost float64) *float64 {
	if math.IsInf(cost, 1) {
		return nil
	}
	return &cost
}

func around(c geom.Cell) (out []geom.Cell) {
	for x := -reach; x <= reach; x++ {
		for y := -reach; y <= reach; y++ {
			for z := -reach; z <= reach; z++ {
				if x*x+y*y+z*z <= reach*reach {
					out = append(out, c.Offset(x, y, z))
				}
			}
		}
	}
	return out
}

// measure the ways at one place.
func measure(world string, at spot, maxCells int) (results []result, cells int, err error) {
	g, err := readGrid(world, at.x, at.z)
	if err != nil {
		return nil, 0, err
	}
	t := newTruth(g)
	view := g.Freeze()
	for _, task := range tasksOf(g, t, at) {
		begin := time.Now()
		found := path.Find(context.Background(), view, path.Query{Start: task.start, Goals: task.goals, MaxCells: maxCells})
		seconds := time.Since(begin).Seconds()
		results = append(results, result{
			Place: at.name, Kind: task.kind, Start: asJSON(task.start), Goal: asJSON(task.goals[0]), Goals: len(task.goals),
			Seconds: math.Round(seconds*1e6) / 1e6, Best: task.best, Cost: t.costOf(found.Way, task.start, task.goals),
			Outcome: found.Outcome.String(), Cells: found.Reached.Len()})
	}
	return results, len(t.places), nil
}

func asJSON(c geom.Cell) cellJSON { return cellJSON{c.X, c.Y, c.Z} }

// ---- the table

var scores = []string{"right", "longer", "median", "95%", "most", "cells"}

func scoresOf(results []result) []string {
	if len(results) == 0 {
		return nil
	}
	var seconds []float64
	right, longer, both, cells := 0, 0.0, 0, 0
	for _, r := range results {
		seconds = append(seconds, r.Seconds)
		if r.isRight() {
			right++
		}
		if r.Cost != nil && r.Best != nil && *r.Best > 0 {
			longer, both = longer + *r.Cost / *r.Best - 1, both+1
		}
		cells = max(cells, r.Cells)
	}
	slices.Sort(seconds)
	n := len(seconds)
	out := []string{fmt.Sprintf("%d/%d", right, n), "-", fmt.Sprintf("%.4f", (seconds[(n-1)/2]+seconds[n/2])/2),
		fmt.Sprintf("%.3f", seconds[int(0.95*float64(n))]), fmt.Sprintf("%.3f", seconds[n-1]), "-"}
	if both > 0 {
		out[1] = fmt.Sprintf("%.1f%%", max(0, 100*longer/float64(both)))
	}
	if cells > 0 {
		out[5] = fmt.Sprint(cells)
	}
	return out
}

func table(results, before []result) string {
	rows := [][]string{append([]string{"way"}, scores...)}
	for _, kind := range []string{"near", "far", "closed", "ore", "all"} {
		of := func(all []result) []string {
			return scoresOf(slices.DeleteFunc(slices.Clone(all), func(r result) bool { return kind != "all" && r.Kind != kind }))
		}
		now, old := of(results), of(before)
		if now == nil {
			continue
		}
		for i := range now {
			if old != nil && old[i] != now[i] {
				now[i] = old[i] + " > " + now[i]
			}
		}
		rows = append(rows, append([]string{kind}, now...))
	}
	var lines []string
	for _, row := range rows {
		var line strings.Builder
		for i, text := range row {
			width := 0
			for _, other := range rows {
				width = max(width, len(other[i]))
			}
			line.WriteString(fmt.Sprintf("%-*s  ", width, text))
		}
		lines = append(lines, strings.TrimRight(line.String(), " "))
	}
	return strings.Join(lines, "\n")
}

// warnAboutOthers when the two runs did not search the same ways: then a comparison says nothing.
func warnAboutOthers(results, before []result) {
	seen, others := map[string]bool{}, 0
	name := func(r result) string { return fmt.Sprint(r.Place, r.Kind, r.Start, r.Goal, r.Goals) }
	for _, r := range before {
		seen[name(r)] = true
	}
	for _, r := range results {
		if !seen[name(r)] {
			others++
		}
	}
	if others > 0 || len(results) != len(before) {
		fmt.Printf("\nnot the same ways: %d of %d are new, there were %d\n", others, len(results), len(before))
	}
}

func run() error {
	world := flag.String("world", "", "the save that tools/scenarios/run.py has made")
	only := flag.String("only", "", "names of places with commas between them")
	threads := flag.Int("threads", 3, "how many places it measures at the same time")
	maxCells := flag.Int("max-cells", 0, "where a search gives up, 0 for what is usual")
	save := flag.String("save", "", "file for the results")
	compare := flag.String("compare", "", "what an earlier run has saved")
	wrong := flag.Bool("wrong", false, "list the wrong answers and the slowest ways")
	flag.Parse()
	if *world == "" {
		return fmt.Errorf("--world is missing")
	}
	runtime.GOMAXPROCS(min(4, runtime.NumCPU()))
	chosen := places
	if *only != "" {
		chosen = nil
		for name := range strings.SplitSeq(*only, ",") {
			i := slices.IndexFunc(places, func(p spot) bool { return p.name == name })
			if i < 0 {
				return fmt.Errorf("unknown place %s", name)
			}
			chosen = append(chosen, places[i])
		}
	}
	var before []result
	if *compare != "" {
		data, err := os.ReadFile(*compare)
		if err == nil {
			err = json.Unmarshal(data, &before)
		}
		if err != nil {
			return err
		}
	}

	found, sizes, errs := make([][]result, len(chosen)), make([]int, len(chosen)), make([]error, len(chosen))
	var group sync.WaitGroup
	free := make(chan struct{}, max(1, *threads))
	for i, at := range chosen {
		group.Go(func() {
			free <- struct{}{}
			defer func() { <-free }()
			found[i], sizes[i], errs[i] = measure(*world, at, *maxCells)
		})
	}
	group.Wait()
	var results []result
	for i, at := range chosen {
		if errs[i] != nil {
			return fmt.Errorf("%s: %w", at.name, errs[i])
		}
		fmt.Printf("%s: %d ways among %d cells\n", at.name, len(found[i]), sizes[i])
		results = append(results, found[i]...)
	}
	if *save != "" {
		data, err := json.MarshalIndent(results, "", " ")
		if err == nil {
			err = os.WriteFile(*save, append(data, '\n'), 0o644)
		}
		if err != nil {
			return err
		}
	}
	fmt.Println("\n" + table(results, before))
	if before != nil {
		warnAboutOthers(results, before)
	}
	if *wrong {
		fmt.Println("\nwrong:")
		show(slices.DeleteFunc(slices.Clone(results), func(r result) bool { return r.isRight() }))
		fmt.Println("\nslowest:")
		slices.SortStableFunc(results, func(a, b result) int { return cmp.Compare(b.Seconds, a.Seconds) })
		show(results[:min(5, len(results))])
	}
	return nil
}

func show(results []result) {
	for _, r := range results {
		data, _ := json.Marshal(r)
		fmt.Println(string(data))
	}
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
