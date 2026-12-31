package bot

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/gob"
	"fmt"
	"maps"
	"slices"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

// What the bot has seen, for when it is started again: which blocks, not what they are, because the server sends the
// world anew. And the signs, also those that are far away.

const (
	seenVersion  = 1
	mostSections = 256 // of a column, more than any world has
)

type seenInFile struct {
	Version    int
	Dimensions []dimensionInFile
}

type dimensionInFile struct {
	Name    string
	Columns []columnInFile
	Signs   []signInFile
}

type columnInFile struct {
	X, Z     int
	Sections []sectionInFile
}

type sectionInFile struct {
	Number int
	Bits   [64]uint64
}

type signInFile struct {
	Cell  geom.Cell
	Lines [4]string
}

// Seen returns a function that makes the text for a file. That takes a while, and can be done on another thread.
func (b *Bot) Seen() func() ([]byte, error) {
	here, view := b.Dimension.Name, b.known.Freeze()
	seen, signs := map[string]map[grid.Column]grid.Seen{here: {}}, map[string][]signInFile{}
	for name, columns := range b.seen {
		seen[name] = maps.Clone(columns)
	}
	for name, known := range b.signs {
		for _, sign := range known.signs {
			if name != here || known.isKnown(b.known, sign) {
				signs[name] = append(signs[name], signInFile{sign.Cell, sign.lines})
			}
		}
	}
	return func() ([]byte, error) {
		for _, column := range view.Columns() {
			seen[here][column] = grid.SeenOf(view.Chunk(column))
		}
		out := seenInFile{Version: seenVersion}
		for _, name := range slices.Sorted(maps.Keys(seen)) {
			out.Dimensions = append(out.Dimensions, dimensionInFile{name, columnsOf(seen[name]), signs[name]})
		}
		var text bytes.Buffer
		zipped, _ := gzip.NewWriterLevel(&text, gzip.BestSpeed)
		if err := gob.NewEncoder(zipped).Encode(out); err != nil {
			return nil, err
		}
		err := zipped.Close()
		return text.Bytes(), err
	}
}

// columnsOf in an order, so that the text is the same when nothing is new.
func columnsOf(seen map[grid.Column]grid.Seen) (out []columnInFile) {
	for column, sections := range seen {
		c := columnInFile{X: column.X, Z: column.Z}
		for number, bits := range sections {
			if bits != nil {
				c.Sections = append(c.Sections, sectionInFile{number, *bits})
			}
		}
		if len(c.Sections) > 0 {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b columnInFile) int { return cmp.Or(cmp.Compare(a.X, b.X), cmp.Compare(a.Z, b.Z)) })
	return out
}

// Remember what Seen has written, before the bot is in the world. It changes nothing when there is an error.
func (b *Bot) Remember(text []byte) (columns int, err error) {
	unzipped, err := gzip.NewReader(bytes.NewReader(text))
	if err != nil {
		return 0, err
	}
	var in seenInFile
	if err := gob.NewDecoder(unzipped).Decode(&in); err != nil {
		return 0, err
	}
	if in.Version != seenVersion {
		return 0, fmt.Errorf("version %d", in.Version)
	}
	seen, signs := map[string]map[grid.Column]grid.Seen{}, map[string]*Signs{}
	for _, d := range in.Dimensions {
		seen[d.Name], signs[d.Name] = map[grid.Column]grid.Seen{}, &Signs{}
		for _, c := range d.Columns {
			sections := grid.Seen{}
			for _, s := range c.Sections {
				if s.Number < len(sections) || s.Number >= mostSections {
					return 0, fmt.Errorf("section %d in column %d %d", s.Number, c.X, c.Z)
				}
				sections = append(sections, make(grid.Seen, s.Number+1-len(sections))...)
				sections[s.Number] = &s.Bits
			}
			seen[d.Name][grid.Column{X: c.X, Z: c.Z}] = sections
		}
		for _, sign := range d.Signs {
			signs[d.Name].update(sign.Cell, sign.Lines)
		}
		columns += len(d.Columns)
	}
	b.seen = seen
	for name, known := range signs {
		if b.signs[name] == nil {
			b.signs[name] = known
		} else {
			b.signs[name].signs = known.signs // b.Signs can be the same one
		}
	}
	return columns, nil
}
