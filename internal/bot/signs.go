package bot

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

var number = regexp.MustCompile(`^-?\d+([.,]\d+)?$`)

func asNumber(text string) (float64, bool) {
	if !number.MatchString(text) {
		return 0, false
	}
	value, err := strconv.ParseFloat(strings.Replace(text, ",", ".", 1), 64)
	return value, err == nil
}

// Sign is a place that a player has marked. The format of the text is described in README.
type Sign struct {
	Cell      geom.Cell
	Name      string
	Group     string
	Value     float64
	Groupable bool // it has a group and a number in it
	lines     [4]string
}

func newSign(cell geom.Cell, lines [4]string) Sign {
	s := Sign{Cell: cell, lines: lines, Group: lines[2], Name: lines[1]}
	if value, ok := asNumber(lines[1]); ok {
		s.Value, s.Groupable, s.Name = value, s.Group != "", lines[3]
		if s.Name == "" && s.Group == "" {
			s.Name = lines[1]
		}
	}
	return s
}

func (s Sign) compare(other Sign) int {
	a, b := s.Cell, other.Cell // signs with the same number still have an order
	return cmp.Or(cmp.Compare(s.Value, other.Value), cmp.Compare(a.X, b.X), cmp.Compare(a.Y, b.Y), cmp.Compare(a.Z, b.Z))
}

// Signs of one dimension, the newest last.
type Signs struct{ signs []Sign }

func (s *Signs) index(cell geom.Cell) int {
	return slices.IndexFunc(s.signs, func(sign Sign) bool { return sign.Cell == cell })
}

func (s *Signs) update(cell geom.Cell, lines [4]string) {
	for i, line := range lines {
		lines[i] = strings.Join(strings.Fields(strings.ToLower(line)), " ")
	}
	if i := s.index(cell); i >= 0 {
		if s.signs[i].lines == lines { // sent again with the chunk, that does not make it newer
			return
		}
		s.signs = slices.Delete(s.signs, i, i+1)
	}
	if lines[0] == "waypoint" {
		s.signs = append(s.signs, newSign(cell, lines))
	}
}

// At is the sign as it is now. One in a part of the world that is not loaded is believed to be still there.
func (s *Signs) At(g *grid.Grid, cell geom.Cell) (Sign, bool) {
	i := s.index(cell)
	if i < 0 {
		return Sign{}, false
	}
	return s.signs[i], s.isKnown(g, s.signs[i])
}

// isKnown: the server sends the text also of a sign out of sight. So it is kept, but nobody knows of it before it is
// seen.
func (*Signs) isKnown(g *grid.Grid, sign Sign) bool {
	return !g.IsLoaded(sign.Cell.X, sign.Cell.Z) || g.At(sign.Cell).IsSign
}

// forget those that are gone or have never been seen, when the column goes out of range. It comes with their text again.
func (s *Signs) forget(g *grid.Grid, column grid.Column) {
	s.signs = slices.DeleteFunc(s.signs, func(sign Sign) bool {
		return grid.ColumnOf(sign.Cell.X, sign.Cell.Z) == column && !g.At(sign.Cell).IsSign
	})
}

func (s *Signs) existing(g *grid.Grid) (found []Sign) {
	for _, sign := range slices.Backward(slices.Clone(s.signs)) {
		if _, ok := s.At(g, sign.Cell); ok {
			found = append(found, sign)
		}
	}
	return found
}

// InGroup are the signs of the group in their order.
func (s *Signs) InGroup(g *grid.Grid, name string) []Sign {
	signs := slices.DeleteFunc(s.existing(g), func(sign Sign) bool { return !sign.Groupable || sign.Group != name })
	slices.SortFunc(signs, Sign.compare)
	return signs
}

// Find is the newest sign with the name, or the one with the group and the number, separated by a space.
func (s *Signs) Find(g *grid.Grid, name string) (Sign, bool) {
	for _, sign := range s.existing(g) {
		if sign.Name != "" && sign.Name == name {
			return sign, true
		}
	}
	if i := strings.LastIndex(name, " "); i >= 0 {
		if value, ok := asNumber(name[i+1:]); ok {
			for _, sign := range s.InGroup(g, name[:i]) {
				if sign.Value == value {
					return sign, true
				}
			}
		}
	}
	return Sign{}, false
}

func (s Sign) String() string {
	return fmt.Sprintf("coords:%v group:%s value:%v name:%s", s.Cell, s.Group, s.Value, s.Name)
}

// Tour goes over the signs of a group in their order, also when they change meanwhile.
type Tour struct {
	Group    string
	GoesBack bool // at the end it turns, otherwise the first sign comes after the last

	current    *Sign
	isBackward bool
}

// Next sign of the tour. IsOther is false when there is only the one where the tour is, and ok when there is a group.
func (t *Tour) Next(s *Signs, g *grid.Grid) (next Sign, isOther, ok bool) {
	signs := s.InGroup(g, t.Group)
	if len(signs) == 0 {
		return Sign{}, false, false
	}
	if t.current == nil {
		t.current = &signs[0]
		return signs[0], true, true
	}
	last := *t.current
	if i := slices.IndexFunc(signs, func(sign Sign) bool { return sign.Cell == last.Cell }); i >= 0 {
		last = signs[i] // its number may have been changed
	}
	after := slices.IndexFunc(signs, func(sign Sign) bool { return sign.compare(last) > 0 }) // -1 when it is the last
	before := -1
	for i, sign := range signs {
		if sign.compare(last) < 0 {
			before = i
		}
	}
	if !t.isBackward && after < 0 || t.isBackward && before < 0 {
		t.isBackward = t.GoesBack && !t.isBackward
	}
	i := after
	if t.isBackward {
		i = before
	}
	next = signs[max(0, i)]
	t.current = &next
	return next, next.Cell != last.Cell, true
}
