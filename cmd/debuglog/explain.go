package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/lukleh/TwistedBot/internal/geom"
)

// explain what the bot did around a time: first what it was at, then everything that it has decided, in words.
func explain(s settings, out io.Writer) error {
	var begin, at time.Time
	var state, order, plan *record
	open := map[string]*record{} // needs and alarms that have not ended
	t := &teller{out: out}
	head := func() {
		if order != nil {
			fmt.Fprintf(out, "order since %s: %s\n", clock(order), order.text("title"))
		}
		for _, r := range []*record{open["need"], open["alarm"]} {
			if r != nil {
				fmt.Fprintf(out, "%s since %s: %s %s\n", r.text("type"), clock(r), r.text("name"), r.text("title"))
			}
		}
		if plan != nil {
			fmt.Fprintf(out, "plan of %s: %s\n", clock(plan), planText(plan))
		}
		if state != nil {
			fmt.Fprintf(out, "then, at %s:\n", clock(state))
			t.tellState(state)
		}
		fmt.Fprintln(out, "\nwhat came:")
	}
	hasBegun := false
	err := readAll(s.files, func(r *record) bool {
		if begin.IsZero() {
			begin = r.time
			at = s.at.after(begin)
		}
		if !hasBegun && !r.time.Before(at.Add(-s.around)) {
			hasBegun = true
			head()
		}
		if hasBegun {
			if r.time.After(at.Add(s.around)) {
				return false
			}
			t.tell(r)
			return true
		}
		switch kind := r.text("type"); {
		case r.kind == "state":
			state = r
		case r.kind == "plan":
			plan = r
		case r.kind == "job" && r.text("event") == "start" && kind == "order":
			order = r
		case r.kind == "job" && r.text("event") == "start":
			open[kind] = r
		case r.kind == "job" && kind == "order":
			order = nil
		case r.kind == "job":
			delete(open, kind)
		}
		return true
	})
	t.endFight()
	if err == nil && !hasBegun {
		return fmt.Errorf("the log ends before %s", s.at.at.Format("15:04:05"))
	}
	return err
}

func clock(r *record) string { return r.time.Format("15:04:05.000") }

// teller says the records in words. Ticks of a fight that are the same make one line.
type teller struct {
	out          io.Writer
	doing, waits string
	fight        string
	first, last  *record
	count        int
}

func (t *teller) line(r *record, format string, args ...any) {
	fmt.Fprintf(t.out, "%s %6d  %s\n", clock(r), r.tick, fmt.Sprintf(format, args...))
}

func (t *teller) more(format string, args ...any) {
	fmt.Fprintf(t.out, "%21s%s\n", "", fmt.Sprintf(format, args...))
}

func (t *teller) tell(r *record) {
	if r.kind == "fight" {
		t.tellFight(r)
		return
	}
	if r.kind != "state" || r.text("doing") != t.doing {
		t.endFight()
	}
	switch r.kind {
	case "text":
		t.line(r, "[%s] %s", r.text("from"), r.text("text"))
	case "state":
		if r.text("doing") != t.doing || r.text("waits") != t.waits || r.text("still") != "" || r.int("stands") >= 40 && r.tick%20 == 0 {
			t.line(r, "it does")
			t.tellState(r)
		}
	case "job":
		if r.text("event") == "start" {
			t.line(r, "%s starts: %s %s", r.text("type"), r.text("name"), r.text("title"))
		} else {
			t.line(r, "%s ends: %s %s, %s after %d ticks. %s", r.text("type"), r.text("name"), r.text("title"), r.text("result"),
				r.int("ticks"), r.text("detail"))
		}
	case "plan":
		t.line(r, "plan: %s", planText(r))
	case "search":
		t.tellSearch(r)
	case "look":
		t.line(r, "looks where it could see more: %s", r.text("why"))
		if to := r.cell("to"); to != nil {
			t.more("goes to %v, %d steps; what it has not seen is beside %v", *to, r.int("length"), *r.cell("unseen_beside"))
		}
	case "refuge":
		t.line(r, "safest place from %v is %v in %d steps, fear %.2f instead of %.2f", r.cell("from"), r.cell("to"), r.int("length"),
			r.num("fear"), r.num("fear_there"))
	case "dig", "place", "click":
		t.line(r, "%s %s at %v: %s, now %s. %s", r.kind, orThe(r.text("item"), r.text("was")), r.cell("cell"), orThe(r.text("result"), "done"),
			r.text("now"), r.text("detail"))
	case "items":
		t.line(r, "carries %s", strings.Join(r.texts("items"), ", "))
	case "scene":
		t.line(r, "scene: %s, %s", r.text("why"), r.text("detail"))
	case "lost":
		t.line(r, "%d lines of the log were lost here", r.int("count"))
	}
}

func orThe(text, other string) string {
	if text == "" {
		return other
	}
	return text
}

func (r *record) cell(name string) *geom.Cell {
	var c [3]int
	if !r.get(name, &c) {
		return nil
	}
	return &geom.Cell{X: c[0], Y: c[1], Z: c[2]}
}

func (t *teller) tellState(r *record) {
	var at [3]float64
	r.get("at", &at)
	t.doing, t.waits = r.text("doing"), r.text("waits")
	t.more("doing: %s", t.doing)
	t.more("at %.2f %.2f %.2f, health %g, food %g, holds %s, keys %q", at[0], at[1], at[2], r.num("health"), r.num("food"),
		orThe(r.text("held"), "nothing"), r.text("keys"))
	if most := r.int("waits_most"); t.waits != "" && most > 0 {
		t.more("waits for: %s, at most %d ticks", t.waits, most)
	} else if t.waits != "" {
		t.more("waits for: %s", t.waits)
	}
	if still := r.text("still"); still != "" {
		t.more("cannot do anything: %s", still)
	}
	if ticks := r.int("stands"); ticks >= 40 {
		t.more("has got nowhere for %.1f s", float64(ticks)/20)
	}
	if code := r.text("code"); code != "" {
		t.more("in the code: %s", code)
	}
	if other := r.text("interrupted"); other != "" {
		t.more("instead of: %s", other)
	}
}

func planText(r *record) string {
	var steps []struct {
		Step  string
		Ticks int
	}
	r.get("steps", &steps)
	var texts []string
	for _, s := range steps[:min(len(steps), 6)] {
		texts = append(texts, fmt.Sprintf("%s (%d ticks)", s.Step, s.Ticks))
	}
	if len(steps) > 6 {
		texts = append(texts, fmt.Sprintf("%d more", len(steps)-6))
	}
	text := fmt.Sprintf("%s; for %s", orThe(strings.Join(texts, ", "), "nothing to do"), strings.Join(r.texts("for"), ", "))
	if next := r.text("next"); next != "" {
		text = "next " + next + "; " + text
	}
	if refused := r.texts("refused"); len(refused) > 0 {
		text += "; put off, because it did not work: " + strings.Join(refused, ", ")
	}
	return text
}

func (t *teller) tellSearch(r *record) {
	var goals [][3]int
	r.get("goals", &goals)
	to := fmt.Sprintf("%d cells", r.int("goal_count"))
	if len(goals) == 1 {
		to = geom.Cell{X: goals[0][0], Y: goals[0][1], Z: goals[0][2]}.String()
	} else if len(goals) == 0 {
		to = "all around"
	}
	text := fmt.Sprintf("search (%s) from %v to %s, back %s: %s, %d cells in %.1f ms", r.text("for"), r.cell("start"), to,
		r.text("return"), r.text("outcome"), r.int("cells"), r.num("ms"))
	if r.text("outcome") == "found" {
		text += fmt.Sprintf(", %d steps for %.1f", r.int("length"), r.num("price"))
	}
	t.line(r, "%s", text)
	var places []struct {
		Cell                   [3]int
		Why, Head, Feet, Below string
	}
	r.get("goal_places", &places)
	for _, p := range places {
		t.more("goal %v: %s; at the head %s, at the feet %s, below %s", p.Cell, p.Why, p.Head, p.Feet, p.Below)
	}
	var nearest []struct {
		Cell            [3]int
		Price, Distance float64
	}
	r.get("nearest", &nearest)
	for _, n := range nearest[:min(len(nearest), 3)] {
		t.more("gets to %v, %.1f from the goal", n.Cell, n.Distance)
	}
	var refused []struct {
		From, To [3]int
		Why      string
		Reached  bool
	}
	r.get("refused", &refused)
	for _, s := range refused {
		reached := ""
		if !s.Reached {
			reached = " (it does not get there)"
		}
		t.more("not from %v%s to %v: %s", s.From, reached, s.To, s.Why)
	}
}

// ---- fights

type mob struct {
	ID       int
	Name     string
	Distance float64
	Seen     bool
	Danger   bool
	Why      string
}

func (t *teller) tellFight(r *record) {
	var mobs []mob
	r.get("mobs", &mobs)
	key := r.text("step") + fmt.Sprint(r.is("can_win"), r.is("aside"))
	for _, m := range mobs {
		key += fmt.Sprint(m.ID, m.Danger, m.Seen, m.Why)
	}
	if key != t.fight {
		t.endFight()
		t.fight, t.first, t.count = key, r, 0
	}
	t.last = r
	t.count++
}

func (t *teller) endFight() {
	if t.first == nil {
		return
	}
	r := t.first
	t.first, t.fight = nil, ""
	if strings.HasPrefix(r.text("step"), "ends") {
		t.line(r, "%s %s", r.text("what"), r.text("step"))
	} else {
		chance := "can win"
		if !r.is("can_win") {
			chance = "cannot win"
		}
		if why := r.text("chance"); why != "" {
			chance += ", " + why
		} else {
			chance += fmt.Sprintf(", it would cost %.1f of %.1f and %.1f must be left", r.num("loses"), r.num("health"), r.num("reserve"))
		}
		t.line(r, "%s, %d ticks: %s; %s", r.text("what"), t.count, r.text("step"), chance)
		if r.is("aside") {
			t.more("not along the way: harm %.1f there, %.1f aside", r.num("way_harm"), r.num("harm"))
		}
	}
	var mobs, after []mob
	r.get("mobs", &mobs)
	t.last.get("mobs", &after)
	for _, m := range mobs {
		counts, seen, moved := "does not count", "", ""
		if m.Danger {
			counts = "danger"
		}
		if !m.Seen {
			seen = ", not in sight"
		}
		if i := slices.IndexFunc(after, func(o mob) bool { return o.ID == m.ID }); i >= 0 && after[i].Distance != m.Distance {
			moved = fmt.Sprintf(" to %.1f", after[i].Distance)
		}
		t.more("%s %d, %.1f%s blocks%s: %s, %s", m.Name, m.ID, m.Distance, moved, seen, counts, m.Why)
	}
}
