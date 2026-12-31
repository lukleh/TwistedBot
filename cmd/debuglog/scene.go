package main

import (
	"fmt"
	"go/format"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/geom"
)

// scene is what was around the bot. See Bot.Scene.
type scene struct {
	*record
	file    string
	here    geom.Cell
	places  []geom.Cell
	palette []string
	boxes   []box
}

type box struct {
	Low, High   [3]int
	Known, Real []int // pairs: a number of the palette and how many follow each other
}

func (r *record) isScene() bool { return r.kind == "scene" }

func listScenes(s settings, out io.Writer) error {
	number := 0
	return readAll(s.files, func(r *record) bool {
		if r.isScene() {
			number++
			fmt.Fprintf(out, "%3d  %s %6d  %s at %v: %s\n", number, r.time.Format("2006-01-02 15:04:05"), r.tick, r.text("why"), r.cell("cell"),
				r.text("detail"))
		}
		return true
	})
}

func findScene(s settings) (*scene, error) {
	var found *record
	number, isFirst := 0, true
	at := s.at.at
	err := readAll(s.files, func(r *record) bool {
		if isFirst && s.at != (moment{}) {
			at = s.at.after(r.time)
		}
		isFirst = false
		if !r.isScene() {
			return true
		}
		number++
		if s.number > 0 && number != s.number || s.number == 0 && r.time.Before(at) {
			return true
		}
		found = r
		return false
	})
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, fmt.Errorf("there is no such scene")
	}
	return newScene(found, s.files[0])
}

func newScene(r *record, file string) (*scene, error) {
	s := &scene{record: r, file: filepath.Base(file), palette: r.texts("palette")}
	if here := r.cell("cell"); here != nil {
		s.here = *here
	}
	var places [][3]int
	r.get("places", &places)
	for _, p := range places {
		s.places = append(s.places, geom.Cell{X: p[0], Y: p[1], Z: p[2]})
	}
	if !r.get("boxes", &s.boxes) || len(s.boxes) == 0 {
		return nil, fmt.Errorf("the scene has no blocks")
	}
	return s, nil
}

func (b *box) low() geom.Cell { return geom.Cell{X: b.Low[0], Y: b.Low[1], Z: b.Low[2]} }

// blocks of the box by their cells.
func (s *scene) blocks(b *box, isReal bool) map[geom.Cell]string {
	runs := b.Known
	if isReal {
		runs = b.Real
	}
	out, at := map[geom.Cell]string{}, 0
	wide, long := b.High[0]-b.Low[0]+1, b.High[2]-b.Low[2]+1
	for i := 0; i+1 < len(runs); i += 2 {
		for range runs[i+1] {
			out[b.low().Offset(at%wide, at/(wide*long), at/wide%long)] = s.palette[runs[i]]
			at++
		}
	}
	return out
}

// usual letters. The others are given in the order in which the blocks come.
var usual = map[string]rune{"air": '.', "cave_air": '.', "void_air": '.', "unseen": '?', "unknown": '?', "stone": '#', "deepslate[axis=y]": 'D',
	"dirt": 'd', "grass_block[snowy=false]": 'g', "gravel": 'v', "sand": 's', "water[level=0]": '~', "lava[level=0]": '!'}

const letters = "abcefhijklmnopqrtuwyzABCEFGHIJKLMNOPQRSTUVWYZ0123456789$%&+=*<>/|_"

// lettersFor all blocks of the scene.
func (s *scene) lettersFor(blocks map[geom.Cell]string) map[string]rune {
	out := map[string]rune{}
	left := []rune(letters)
	for c := 'α'; c <= 'ω'; c++ {
		left = append(left, c)
	}
	names := slices.Sorted(maps.Values(blocks))
	for _, name := range slices.Compact(names) {
		if letter, ok := usual[name]; ok {
			out[name] = letter
		} else if len(left) > 0 {
			out[name], left = left[0], left[1:]
		} else {
			out[name] = '¤' // too many kinds
		}
	}
	return out
}

// layer has a line for each z.
func layer(b *box, y int, letter func(geom.Cell) rune) (rows []string) {
	for z := b.Low[2]; z <= b.High[2]; z++ {
		var row strings.Builder
		for x := b.Low[0]; x <= b.High[0]; x++ {
			row.WriteRune(letter(geom.Cell{X: x, Y: y, Z: z}))
		}
		rows = append(rows, row.String())
	}
	return rows
}

const lineWidth = 120

// draw the scene from the highest layer down, some beside each other.
func (s *scene) draw(out io.Writer, isReal bool) {
	fmt.Fprintf(out, "%s, tick %d: %s, %s\n", clock(s.record), s.tick, s.text("why"), s.text("detail"))
	fmt.Fprintf(out, "bot @ at %v, health %g, food %g, holds %s\n", s.here, s.num("health"), s.num("food"), orThe(s.text("held"), "nothing"))
	fmt.Fprintf(out, "doing: %s\n", s.text("doing"))
	for _, place := range s.places {
		fmt.Fprintf(out, "goal X at %v\n", place)
	}
	for _, text := range s.texts("mobs") {
		fmt.Fprintln(out, " ", text)
	}
	fmt.Fprintf(out, "carries %s\n", strings.Join(s.texts("items"), ", "))
	for i := range s.boxes {
		s.drawBox(out, &s.boxes[i], isReal)
	}
}

func (s *scene) drawBox(out io.Writer, b *box, isReal bool) {
	blocks := s.blocks(b, isReal)
	names := s.lettersFor(blocks)
	letter := func(c geom.Cell) rune {
		switch {
		case c == s.here || c == s.here.Offset(0, 1, 0):
			return '@'
		case slices.Contains(s.places, c):
			return 'X'
		}
		return names[blocks[c]]
	}
	fmt.Fprintf(out, "\nx from %d to %d to the right, z from %d to %d downwards\n", b.Low[0], b.High[0], b.Low[2], b.High[2])
	width := b.High[0] - b.Low[0] + 1
	beside := max(1, lineWidth/(width+2))
	var toDraw []int
	for y := b.High[1]; y >= b.Low[1]; y-- {
		if all := strings.Join(layer(b, y, letter), ""); strings.Trim(all, string([]rune(all)[:1])) == "" {
			fmt.Fprintf(out, "y %d is all %c\n", y, []rune(all)[0])
		} else {
			toDraw = append(toDraw, y)
		}
	}
	for ys := range slices.Chunk(toDraw, beside) {
		var drawn [][]string
		heads := ""
		for _, y := range ys {
			drawn = append(drawn, layer(b, y, letter))
			heads += fmt.Sprintf("%-*s", width+2, fmt.Sprintf("y %d", y))
		}
		fmt.Fprintln(out, strings.TrimRight(heads, " "))
		for row := range drawn[0] {
			line := ""
			for _, rows := range drawn {
				line += rows[row] + "  "
			}
			fmt.Fprintln(out, strings.TrimRight(line, " "))
		}
		fmt.Fprintln(out)
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		fmt.Fprintf(out, "%c %s\n", names[name], name)
	}
	if isReal {
		return
	}
	really, count := s.blocks(b, true), 0
	for _, c := range slices.SortedFunc(maps.Keys(blocks), func(a, b geom.Cell) int {
		if a.Less(b) {
			return -1
		}
		return 1
	}) {
		if known := blocks[c]; known != "unseen" && known != really[c] {
			if count++; count <= 20 {
				fmt.Fprintf(out, "the bot thinks that there is %s at %v, but it is %s\n", known, c, really[c])
			}
		}
	}
	if count > 20 {
		fmt.Fprintf(out, "and %d more places like that\n", count-20)
	}
}

// writeTest has the scene as a world and asks for the way again. What is right is for who reads it.
func (s *scene) writeTest(out io.Writer, isReal bool) error {
	b := &s.boxes[0]
	blocks := s.blocks(b, isReal)
	names := s.lettersFor(blocks)
	var text strings.Builder
	fmt.Fprintf(&text, `package path_test

import (
	"testing"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/path"
	"github.com/lukleh/TwistedBot/internal/testworld"
)

// From %s, tick %d: %s.
func TestScene%d(t *testing.T) {
`, s.file, s.tick, oneLine(s.text("why")+", "+s.text("detail")), s.tick)
	fmt.Fprintf(&text, "world := testworld.Scene(%s, map[rune]string{\n", source(b.low()))
	for _, name := range slices.Sorted(maps.Keys(names)) {
		switch letter := names[name]; letter {
		case '.', '?':
		case '¤':
			return fmt.Errorf("the scene has too many kinds of blocks for a test")
		default:
			fmt.Fprintf(&text, "%q: %q,\n", letter, name)
		}
	}
	text.WriteString("},")
	for y := b.Low[1]; y <= b.High[1]; y++ {
		rows := layer(b, y, func(c geom.Cell) rune { return names[blocks[c]] })
		fmt.Fprintf(&text, "// y %d\n`\n%s`,\n", y, strings.Join(rows, "\n"))
	}
	fmt.Fprintf(&text, ")\nstart := %s\n", source(s.here))
	if len(s.places) > 0 {
		fmt.Fprintf(&text, `goals := []geom.Cell{%s}
	result := path.Find(t.Context(), &world.View, path.Query{Start: start, Goals: goals})
	if result.Outcome != path.Found { // or is that right here?
		t.Errorf("%%v\n%%v", result.Outcome, result.Reached.Explain(goals))
	}
}
`, source(s.places[0]))
	} else {
		text.WriteString(`reach := path.Flood(t.Context(), &world.View, path.Query{Start: start})
	if reach.Len() < 2 { // what should the bot have done here?
		t.Errorf("the bot gets nowhere: %v", reach.Cells())
	}
}
`)
	}
	formatted, err := format.Source([]byte(text.String()))
	if err != nil {
		return err
	}
	_, err = out.Write(formatted)
	return err
}

func source(c geom.Cell) string { return fmt.Sprintf("geom.Cell{X: %d, Y: %d, Z: %d}", c.X, c.Y, c.Z) }

func oneLine(text string) string { return strings.ReplaceAll(text, "\n", " ") }
