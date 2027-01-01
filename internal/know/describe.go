package know

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// mostNames are written out, the others only counted.
const mostNames = 4

// String is for people. Programs read the fields, or the JSON.
func (w *Way) String() string {
	var out strings.Builder
	if w.Action != 0 { // that is "none"
		out.WriteString(w.Action.String() + ": ")
	}
	for i, g := range w.Gives {
		if i > 0 {
			out.WriteString(", ")
		}
		out.WriteString(number(g.Mean) + " " + g.Thing.String())
		if g.Chance < 1 && g.Chance != g.Mean {
			fmt.Fprintf(&out, " (chance %s)", number(g.Chance))
		}
	}
	for i, n := range w.Needs {
		out.WriteString(joined(i, n.Stays) + n.String())
	}
	if w.Itself > 0 {
		fmt.Fprintf(&out, "; %s of it have to be there first", number(w.Itself))
	}
	for _, part := range []struct {
		name  string
		value float64
	}{{"once", w.Once}, {"ticks", w.Ticks}, {"wait", w.Wait}, {"grows", w.Grows}, {"danger", w.Danger}} {
		if part.value > 0 {
			fmt.Fprintf(&out, "; %s %s", part.name, number(part.value))
		}
	}
	for _, c := range w.When {
		out.WriteString("; " + c.String())
	}
	return out.String() + " [" + w.Source + "]"
}

// joined is what stands before a need: "from 3 planks, with a table", but "with a table" when that is all.
func joined(i int, stays bool) string {
	switch {
	case i > 0:
		return ", "
	case stays:
		return " "
	}
	return " from "
}

func (n Need) String() string {
	var names []string
	for i, t := range n.Of {
		if i == mostNames && len(n.Of) > mostNames+1 {
			names = append(names, fmt.Sprintf("%d others", len(n.Of)-i))
			break
		}
		names = append(names, t.String())
	}
	out := strings.Join(names, " or ")
	switch {
	case n.Share:
		return "with one for " + number(1/n.Count) + " of " + out
	case n.Stays && n.Count == 1:
		return "with " + out
	case n.Stays:
		return "with " + number(n.Count) + " " + out
	}
	return number(n.Count) + " " + out
}

func (c Condition) String() string {
	out := c.Kind
	if c.Low != 0 || c.High != 0 {
		out += " " + number(c.Low)
		if c.High != c.Low {
			out += " to " + number(c.High)
		}
	}
	if len(c.Names) > 0 {
		names := c.Names
		if len(names) > mostNames+1 {
			names = append(slices.Clone(names[:mostNames]), fmt.Sprintf("%d others", len(c.Names)-mostNames))
		}
		out += " " + strings.Join(names, " or ")
	}
	return out
}

func number(value float64) string { return strconv.FormatFloat(value, 'g', 4, 64) }

// In JSON a thing and an action are their names.

func (t Thing) MarshalText() ([]byte, error)  { return []byte(t.String()), nil }
func (a Action) MarshalText() ([]byte, error) { return []byte(a.String()), nil }

func (c Condition) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Kind      string
		Low, High float64
		Names     []string `json:",omitempty"`
	}{c.Kind, c.Low, c.High, c.Names})
}
