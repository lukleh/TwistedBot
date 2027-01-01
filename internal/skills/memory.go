package skills

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lukleh/TwistedBot/internal/bot"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/logbook"
)

// What the bot remembers when it is started again: its places, the ways between them, its mines and its home. The file
// is as the bot in Python, which was before this one, has written it. What it has seen is in a file next to it.

var memoryLog = logbook.Log("MEMORY")

const (
	memoryVersion = 1
	saveEvery     = 1200 // ticks
)

// Memory is the plugin that remembers places and ways, with the command "remember"; "go" goes to such a place. The file
// is where it keeps them, or empty.
func Memory(file string) bot.Plugin {
	return func(b *bot.Bot) {
		known := placesOf(b)
		b.EachTick(func() { known.look(b) })
		bot.On(b, func(bot.Died) { known.died(b) })
		bot.On(b, func(bot.NewSurroundings) {
			for _, t := range known.trails {
				t.leave()
			}
		})
		b.Command(bot.Command{Verb: "remember", Help: []string{
			"remember where I am by a name, for example 'remember home', and 'go home' brings me there again"},
			Do: func(args []string) {
				name, here := strings.Join(args, " "), standsOn(b)
				switch {
				case name == "":
					b.Chat.Say("remember it as what?")
				case !here.found:
					b.Chat.Say("not in the air")
				default:
					known.remember(b, name, here.cell)
					b.Chat.Say("this is " + name + " now")
				}
			}})
		if file == "" {
			return
		}
		kept := &memoryFile{name: file}
		kept.load(known)
		if len(known.underWay.all) > 0 {
			known.underWay.begin(b)
		}
		seen := &memoryFile{name: strings.TrimSuffix(file, ".json") + ".seen"}
		seen.loadSeen(b)
		b.EachTick(func() {
			if known.isToSave {
				known.isToSave = false
				kept.save(known, false)
			}
			if b.Ticks%saveEvery == saveEvery-1 {
				kept.save(known, false)
				seen.write(b.Seen(), false)
			}
		})
		bot.On(b, func(bot.Ending) {
			kept.save(known, true)
			seen.write(b.Seen(), true)
		})
	}
}

// MemoryFile is the one for this server and bot. Different names have different files, also when they differ only in
// what the name of a file cannot have.
func MemoryFile(folder, host string, port int, name string) string {
	var safe strings.Builder
	for _, c := range fmt.Sprintf("%s_%d_%s", host, port, name) {
		if c < 128 && (c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || strings.ContainsRune("._-", c)) {
			safe.WriteRune(c)
		} else {
			fmt.Fprintf(&safe, "%%%x", c)
		}
	}
	return filepath.Join(folder, safe.String()+".json")
}

// memoryFile is written on another thread, because a disk can be slow.
type memoryFile struct {
	name    string
	written []byte     // what is in it, as far as the bot knows
	writing chan wrote // the result of what is being written now, or nil
}

type wrote struct {
	text []byte
	err  error
}

// read the file: one that cannot be understood is kept for somebody to look at, and the bot starts without it.
func (m *memoryFile) read(understand func([]byte) error) bool {
	text, err := os.ReadFile(m.name)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	} else if err != nil {
		memoryLog.Msg("cannot read %s: %v", m.name, err)
		return false
	}
	if err := understand(text); err != nil {
		aside := strings.TrimSuffix(m.name, ".json") + ".damaged"
		memoryLog.Msg("%s is damaged, it is %s now: %v", m.name, aside, err)
		if err := os.Rename(m.name, aside); err != nil {
			memoryLog.Msg("cannot rename it: %v", err)
		}
		return false
	}
	m.written = text
	return true
}

func (m *memoryFile) loadSeen(b *bot.Bot) {
	columns := 0
	if m.read(func(text []byte) (err error) { columns, err = b.Remember(text); return err }) {
		memoryLog.Msg("I remember what I have seen in %d columns of the world", columns)
	}
}

func (m *memoryFile) load(p *places) {
	if !m.read(p.fromJSON) {
		return
	}
	points, home := 0, ""
	for _, t := range p.trails {
		points += len(t.points)
	}
	if p.home != nil {
		home = fmt.Sprintf(" and my home at %v", p.home.Entrance)
	}
	memoryLog.Msg("I remember %d places, %d points of ways%s", len(p.named), points, home)
}

func (m *memoryFile) save(p *places, waits bool) {
	if m.written == nil && m.writing == nil && len(p.named) == 0 && len(p.trails) == 0 && p.home == nil {
		return
	}
	text, err := p.toJSON()
	m.write(func() ([]byte, error) { return text, err }, waits)
}

// write when there is something new. It waits for the end only when the program ends.
func (m *memoryFile) write(textOf func() ([]byte, error), waits bool) {
	if m.writing != nil {
		if !waits && len(m.writing) == 0 {
			return // the disk is slow, the next time then
		}
		m.finish()
	}
	name, before, done := m.name, m.written, make(chan wrote, 1)
	m.writing = done
	go func() {
		text, err := textOf()
		if err == nil && !bytes.Equal(text, before) {
			err = writeWhole(name, text)
		}
		done <- wrote{text, err}
	}()
	if waits {
		m.finish()
	}
}

func (m *memoryFile) finish() {
	if result := <-m.writing; result.err != nil {
		memoryLog.Msg("cannot write %s: %v", m.name, result.err)
	} else {
		m.written = result.text
	}
	m.writing = nil
}

// writeWhole: whatever happens meanwhile, there is always a whole file, the old one or the new one.
func writeWhole(name string, text []byte) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	file, err := os.Create(strings.TrimSuffix(name, ".json") + ".new")
	if err != nil {
		return err
	}
	_, err = file.Write(text)
	err = errors.Join(err, file.Sync(), file.Close())
	if err == nil {
		err = os.Rename(file.Name(), name)
	}
	if err != nil {
		os.Remove(file.Name())
	}
	return err
}

// ---- the format

type cellInFile geom.Cell

func (c cellInFile) MarshalJSON() ([]byte, error) { return json.Marshal([3]int{c.X, c.Y, c.Z}) }

func (c *cellInFile) UnmarshalJSON(text []byte) error {
	numbers, err := numbersOf(text, 3)
	if err == nil {
		*c = cellInFile{numbers[0], numbers[1], numbers[2]}
	}
	return err
}

// numbersOf an array that has to have exactly so many.
func numbersOf(text []byte, count int) ([]int, error) {
	var pointers []*int
	if err := json.Unmarshal(text, &pointers); err != nil {
		return nil, err
	}
	if len(pointers) != count || slices.Contains(pointers, nil) {
		return nil, fmt.Errorf("not %d numbers: %s", count, text)
	}
	numbers := make([]int, count)
	for i, p := range pointers {
		numbers[i] = *p
	}
	return numbers, nil
}

type linkInFile [2]int

func (l *linkInFile) UnmarshalJSON(text []byte) error {
	numbers, err := numbersOf(text, 2)
	if err == nil {
		*l = linkInFile(numbers)
	}
	return err
}

type trailsInFile struct {
	Points []cellInFile `json:"points"`
	Links  []linkInFile `json:"links"` // numbers of points
}

// tuple is an array with values of different types.
func tuple(text []byte, fields ...any) error {
	var parts []json.RawMessage
	if err := json.Unmarshal(text, &parts); err != nil {
		return err
	}
	if len(parts) != len(fields) {
		return fmt.Errorf("not %d values: %s", len(fields), text)
	}
	for i, part := range parts {
		if string(part) == "null" {
			return fmt.Errorf("a value is missing: %s", text)
		}
		if err := json.Unmarshal(part, fields[i]); err != nil {
			return err
		}
	}
	return nil
}

type placeInFile knownPlace

func (p placeInFile) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{p.Dimension, cellInFile(p.Cell)})
}

func (p *placeInFile) UnmarshalJSON(text []byte) error {
	return tuple(text, &p.Dimension, (*cellInFile)(&p.Cell))
}

func (m madeBlock) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{cellInFile(m.cell), m.name})
}

func (m *madeBlock) UnmarshalJSON(text []byte) error {
	return tuple(text, (*cellInFile)(&m.cell), &m.name)
}

type homeInFile home

func (h homeInFile) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{h.Dimension, cellInFile(h.Entrance), linkInFile{h.Inwards.X, h.Inwards.Z}})
}

func (h *homeInFile) UnmarshalJSON(text []byte) error {
	var inwards linkInFile
	if err := tuple(text, &h.Dimension, (*cellInFile)(&h.Entrance), &inwards); err != nil {
		return err
	}
	h.Inwards = geom.Cell{X: inwards[0], Z: inwards[1]}
	if !slices.Contains(sidesOfCell[:], h.Inwards) {
		return fmt.Errorf("not a direction: %v", inwards)
	}
	return nil
}

type remembered struct {
	Version int                      `json:"version"`
	Trails  map[string]*trailsInFile `json:"trails"`
	Named   map[string]placeInFile   `json:"named"`
	Mines   map[string][]cellInFile  `json:"mines"`
	Levels  map[string][]levelInFile `json:"levels,omitempty"`
	Laid    map[string][]cellInFile  `json:"laid,omitempty"`
	Worn    map[string][]wornInFile  `json:"worn,omitempty"`
	Made    map[string][]madeBlock   `json:"made,omitempty"`
	Open    map[string]cellInFile    `json:"open,omitempty"`
	Chest   map[string]int           `json:"chest"` // at home, for older versions; they know no others
	Things  []thingInFile            `json:"things,omitempty"`
	Home    *homeInFile              `json:"home"`
	Broken  []cellInFile             `json:"broken,omitempty"` // of the home
	Respawn *placeInFile             `json:"respawn,omitempty"`
	Burning *burningInFile           `json:"burning,omitempty"`
	Losses  []lossInFile             `json:"losses,omitempty"`
	Field   *fieldInFile             `json:"field,omitempty"`
	Deaths  []deathInFile            `json:"deaths,omitempty"`
}

// deathInFile is where the bot has died under the ground, and the game time.
type deathInFile struct {
	At   placeInFile `json:"at"`
	When int         `json:"when"`
}

// wornInFile is a step that the bot has dug, with how often it has gone over it.
type wornInFile struct {
	Low   cellInFile `json:"low"`
	High  cellInFile `json:"high"`
	Walks int        `json:"walks"`
}

// levelInFile is a level tunnel that the bot has dug to look for ore.
type levelInFile struct {
	Item    string     `json:"item"`
	From    cellInFile `json:"from"`
	To      cellInFile `json:"to"`
	Steps   int        `json:"steps"`
	Ore     int        `json:"ore"`
	IsEnded bool       `json:"ended"`
}

// lossInFile is where things of the bot lie. Only the ticks count in which the place was loaded.
type lossInFile struct {
	At     placeInFile `json:"at"`
	Loaded int         `json:"loaded"`
	Tries  int         `json:"tries"`
	Deaths int         `json:"deaths"`
}

type thingInFile struct {
	Kind  string       `json:"kind"`
	At    placeInFile  `json:"at"`
	IsOwn bool         `json:"own"`
	Work  bool         `json:"for_work,omitempty"`
	Seen  int          `json:"seen"`
	NoWay int          `json:"no_way_until,omitempty"`
	Chest *storeInFile `json:"chest,omitempty"`
}

type storeInFile struct {
	Half    *cellInFile    `json:"half,omitempty"`
	Content map[string]int `json:"content"`
	IsKnown bool           `json:"known"`
	Slots   int            `json:"slots"`
	Free    int            `json:"free"`
	Looked  int            `json:"looked"`
}

// burningInFile is what is under way in furnaces, and the game time when the bot was there last.
type burningInFile struct {
	Last     int             `json:"last"`
	Furnaces []furnaceInFile `json:"furnaces"`
}

type furnaceInFile struct {
	What      string     `json:"what"`
	Count     int        `json:"count"`
	Dimension string     `json:"dimension"`
	Cell      cellInFile `json:"cell"`
	Ready     int        `json:"ready"`
}

func (p *places) toJSON() ([]byte, error) {
	out := remembered{Version: memoryVersion, Trails: map[string]*trailsInFile{}, Named: map[string]placeInFile{},
		Mines: map[string][]cellInFile{}, Home: (*homeInFile)(p.home),
		Respawn: (*placeInFile)(p.respawn), Field: p.field.toFile(),
		Broken: toFile(slices.SortedFunc(maps.Keys(p.broken), func(a, b geom.Cell) int { return cmp.Compare(a.String(), b.String()) }))}
	for _, t := range p.all() {
		one := thingInFile{Kind: t.kind, At: placeInFile(t.knownPlace), IsOwn: t.isOwn, Work: t.forWork, Seen: t.seen, NoWay: t.noWay}
		if s := t.store; s != nil {
			one.Chest = &storeInFile{(*cellInFile)(s.half), s.content, s.isKnown, s.slots, s.free, s.looked}
			if p.home != nil && t.isOwn && t.Dimension == p.home.Dimension && slices.Contains(t.cells(), p.home.chest()) {
				out.Chest = s.content
			}
		}
		out.Things = append(out.Things, one)
	}
	for dimension, t := range p.trails {
		ways := &trailsInFile{Points: []cellInFile{}, Links: []linkInFile{}}
		for n, point := range t.points {
			ways.Points = append(ways.Points, cellInFile(point))
			for _, other := range t.links[n] {
				if n < other {
					ways.Links = append(ways.Links, linkInFile{n, other})
				}
			}
		}
		out.Trails[dimension] = ways
	}
	for name, at := range p.named {
		out.Named[name] = placeInFile(at)
	}
	for dimension, mines := range p.mines {
		out.Mines[dimension] = toFile(mines)
	}
	out.Laid, out.Made = allToFile(p.laid), p.made
	for dimension, levels := range p.levels {
		if out.Levels == nil {
			out.Levels = map[string][]levelInFile{}
		}
		for _, l := range levels {
			out.Levels[dimension] = append(out.Levels[dimension],
				levelInFile{l.item, cellInFile(l.from), cellInFile(l.to), l.steps, l.ore, l.isEnded})
		}
	}
	for dimension, steps := range p.worn {
		if out.Worn == nil {
			out.Worn = map[string][]wornInFile{}
		}
		for _, w := range steps {
			out.Worn[dimension] = append(out.Worn[dimension], wornInFile{cellInFile(w.Low), cellInFile(w.High), w.Walks})
		}
	}
	for dimension, cell := range p.open {
		if out.Open == nil {
			out.Open = map[string]cellInFile{}
		}
		out.Open[dimension] = cellInFile(cell)
	}
	for _, s := range p.underWay.all {
		if out.Burning == nil {
			out.Burning = &burningInFile{Last: p.underWay.last}
		}
		out.Burning.Furnaces = append(out.Burning.Furnaces,
			furnaceInFile{s.what, s.gives[0].Count, s.dimension, cellInFile(s.cell), s.ready})
	}
	for _, l := range p.losses {
		out.Losses = append(out.Losses, lossInFile{placeInFile(l.at), l.loaded, l.tries, l.deaths})
	}
	for _, d := range p.deaths {
		out.Deaths = append(out.Deaths, deathInFile{placeInFile(d.at), d.when})
	}
	return json.Marshal(out)
}

// allToFile by the dimension, nil when there are none.
func allToFile(cells map[string][]geom.Cell) (out map[string][]cellInFile) {
	for dimension, some := range cells {
		if out == nil {
			out = map[string][]cellInFile{}
		}
		out[dimension] = toFile(some)
	}
	return out
}

func allFromFile(cells map[string][]cellInFile) (out map[string][]geom.Cell) {
	for dimension, some := range cells {
		for _, cell := range some {
			out = withCell(out, dimension, geom.Cell(cell))
		}
	}
	return out
}

func toFile(cells []geom.Cell) []cellInFile {
	out := []cellInFile{}
	for _, cell := range cells {
		out = append(out, cellInFile(cell))
	}
	return out
}

// fromJSON changes nothing when there is an error. Mines, level tunnels, the blocks on its ways, the chest, the furnaces,
// the losses and the deaths came later than the rest, so they can be missing.
func (p *places) fromJSON(text []byte) error {
	var in remembered
	if err := json.Unmarshal(text, &in); err != nil {
		return err
	}
	if in.Version != memoryVersion {
		return fmt.Errorf("version %d", in.Version)
	}
	if in.Trails == nil || in.Named == nil {
		return errors.New("a part is missing")
	}
	named, all, mines := map[string]knownPlace{}, map[string]*trails{}, map[string][]geom.Cell{}
	for dimension, ways := range in.Trails {
		if ways == nil {
			return errors.New("ways are missing")
		}
		t := &trails{}
		for _, point := range ways.Points {
			t.add(geom.Cell(point))
		}
		for _, link := range ways.Links {
			if min(link[0], link[1]) < 0 || max(link[0], link[1]) >= len(t.points) {
				return fmt.Errorf("no point for %v", link)
			}
			t.link(link[0], link[1])
		}
		all[dimension] = t
	}
	for name, at := range in.Named {
		named[name] = knownPlace(at)
	}
	for dimension, cells := range in.Mines {
		for _, cell := range cells {
			mines[dimension] = append(mines[dimension], geom.Cell(cell))
		}
	}
	var levels map[string][]*level
	for dimension, all := range in.Levels {
		if levels == nil {
			levels = map[string][]*level{}
		}
		for _, l := range all {
			levels[dimension] = append(levels[dimension],
				&level{l.Item, geom.Cell(l.From), geom.Cell(l.To), l.Steps, l.Ore, l.IsEnded})
		}
	}
	var worn map[string][]wornStep
	for dimension, steps := range in.Worn {
		if worn == nil {
			worn = map[string][]wornStep{}
		}
		for _, w := range steps {
			worn[dimension] = append(worn[dimension], wornStep{geom.Cell(w.Low), geom.Cell(w.High), w.Walks})
		}
	}
	open := map[string]geom.Cell{}
	for dimension, cell := range in.Open {
		open[dimension] = geom.Cell(cell)
	}
	seen := places{}
	for _, one := range in.Things {
		t := &landmark{kind: one.Kind, knownPlace: knownPlace(one.At), isOwn: one.IsOwn, forWork: one.Work, seen: one.Seen, noWay: one.NoWay}
		if c := one.Chest; c != nil && c.Content != nil {
			t.store = &store{(*geom.Cell)(c.Half), c.Content, c.IsKnown, c.Slots, c.Free, c.Looked}
		} else if t.kind == aChest {
			return fmt.Errorf("the content of the chest at %v is missing", t.Cell)
		}
		seen.add(t)
	}
	if len(in.Things) == 0 && in.Home != nil { // of an older version
		mine := home(*in.Home)
		for i, kind := range []string{aTable, aFurnace, aBed} {
			seen.add(&landmark{kind: kind, knownPlace: knownPlace{mine.Dimension, mine.furniture()[i]}, isOwn: true})
		}
		if in.Chest != nil {
			seen.add(&landmark{kind: aChest, knownPlace: knownPlace{mine.Dimension, mine.chest()}, isOwn: true,
				store: &store{content: in.Chest}})
		}
	}
	burning := underWay{}
	if in.Burning == nil {
		in.Burning = &burningInFile{}
	}
	burning.last = in.Burning.Last
	for _, f := range in.Burning.Furnaces {
		if f.What == "" || f.Count < 1 {
			return fmt.Errorf("nothing is in the furnace at %v", f.Cell)
		}
		s := inFurnace(f.What, f.Count, geom.Cell(f.Cell), f.Ready)
		s.dimension = f.Dimension
		burning.all = append(burning.all, s)
	}
	p.losses = nil
	for _, l := range in.Losses {
		p.losses = append(p.losses, &loss{knownPlace(l.At), l.Loaded, l.Tries, l.Deaths})
	}
	p.field = in.Field.toField()
	p.deaths = nil
	for _, d := range in.Deaths {
		p.deaths = append(p.deaths, death{knownPlace(d.At), d.When})
	}
	p.underWay.all, p.underWay.last = burning.all, burning.last
	p.laid, p.made, p.levels, p.worn = allFromFile(in.Laid), in.Made, levels, worn
	p.named, p.trails, p.mines, p.things, p.home = named, all, mines, seen.things, (*home)(in.Home)
	p.respawn, p.open, p.broken = (*knownPlace)(in.Respawn), open, nil
	for _, cell := range in.Broken {
		if p.broken == nil {
			p.broken = map[geom.Cell]bool{}
		}
		p.broken[geom.Cell(cell)] = true
	}
	return nil
}
