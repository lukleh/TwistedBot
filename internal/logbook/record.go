package logbook

import (
	"math"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/lukleh/TwistedBot/internal/geom"
)

// Record is one line of the debug log: a JSON object with the time, the tick, the kind, and fields of its own in the
// order in which they are added. It is nil when there is no debug log, and then all its methods do nothing:
//
//	logbook.Debug("dig").Cell("cell", cell).Text("was", state.Name).End()
//
// What takes long to find out belongs behind IsDebugging.
type Record struct{ text []byte }

const timeFormat = "2006-01-02T15:04:05.000"

func newRecord(kind string, now time.Time, tick int) *Record {
	r := &Record{append(make([]byte, 0, 512), `{"t":"`...)}
	r.text = append(now.AppendFormat(r.text, timeFormat), `","tick":`...)
	r.text = strconv.AppendInt(r.text, int64(tick), 10)
	return r.Text("kind", kind)
}

func (r *Record) name(name string) {
	if last := r.text[len(r.text)-1]; last != '{' {
		r.text = append(r.text, ',')
	}
	r.text = append(append(append(r.text, '"'), name...), `":`...)
}

func (r *Record) Text(name, value string) *Record {
	if r != nil {
		r.name(name)
		r.text = appendText(r.text, value)
	}
	return r
}

// Known is Text, but leaves out what is empty.
func (r *Record) Known(name, value string) *Record {
	if value == "" {
		return r
	}
	return r.Text(name, value)
}

func (r *Record) Texts(name string, values []string) *Record {
	return r.list(name, len(values), func(i int) { r.text = appendText(r.text, values[i]) })
}

func (r *Record) Int(name string, value int) *Record {
	if r != nil {
		r.name(name)
		r.text = strconv.AppendInt(r.text, int64(value), 10)
	}
	return r
}

func (r *Record) Ints(name string, values []int) *Record {
	return r.list(name, len(values), func(i int) { r.text = strconv.AppendInt(r.text, int64(values[i]), 10) })
}

// Num has three decimals. What is no number or infinite is null, JSON has neither.
func (r *Record) Num(name string, value float64) *Record {
	if r != nil {
		r.name(name)
		r.text = appendNumber(r.text, value)
	}
	return r
}

func (r *Record) Bool(name string, value bool) *Record {
	if r != nil {
		r.name(name)
		r.text = strconv.AppendBool(r.text, value)
	}
	return r
}

// Cell is a list of three whole numbers.
func (r *Record) Cell(name string, cell geom.Cell) *Record {
	if r != nil {
		r.name(name)
		r.text = appendCell(r.text, cell)
	}
	return r
}

func (r *Record) Cells(name string, cells []geom.Cell) *Record {
	return r.list(name, len(cells), func(i int) { r.text = appendCell(r.text, cells[i]) })
}

func (r *Record) Point(name string, at geom.Vec) *Record {
	if r != nil {
		r.name(name)
		for i, value := range [...]float64{at.X, at.Y, at.Z} {
			r.text = append(r.text, "[,,"[i])
			r.text = appendNumber(r.text, value)
		}
		r.text = append(r.text, ']')
	}
	return r
}

// Each is a list of objects. Fill adds the fields of one.
func (r *Record) Each(name string, count int, fill func(i int, r *Record)) *Record {
	return r.list(name, count, func(i int) {
		r.text = append(r.text, '{')
		fill(i, r)
		r.text = append(r.text, '}')
	})
}

func (r *Record) list(name string, count int, add func(i int)) *Record {
	if r == nil {
		return nil
	}
	r.name(name)
	r.text = append(r.text, '[')
	for i := range count {
		if i > 0 {
			r.text = append(r.text, ',')
		}
		add(i)
	}
	r.text = append(r.text, ']')
	return r
}

func appendCell(out []byte, c geom.Cell) []byte {
	out = strconv.AppendInt(append(out, '['), int64(c.X), 10)
	out = strconv.AppendInt(append(out, ','), int64(c.Y), 10)
	out = strconv.AppendInt(append(out, ','), int64(c.Z), 10)
	return append(out, ']')
}

func appendNumber(out []byte, value float64) []byte {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return append(out, "null"...)
	}
	return strconv.AppendFloat(out, math.Round(value*1000)/1000, 'f', -1, 64)
}

// appendText is not that of encoding/json, which writes the brackets of a cell as \u003c.
func appendText(out []byte, text string) []byte {
	const digits = "0123456789abcdef"
	out = append(out, '"')
	for _, c := range text { // what is no UTF-8 comes out as the character for that
		switch {
		case c == '"' || c == '\\':
			out = append(out, '\\', byte(c))
		case c == '\n':
			out = append(out, `\n`...)
		case c == '\t':
			out = append(out, `\t`...)
		case c < ' ':
			out = append(out, '\\', 'u', '0', '0', digits[c>>4], digits[c&15])
		default:
			out = utf8.AppendRune(out, c)
		}
	}
	return append(out, '"')
}
