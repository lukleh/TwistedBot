// Package wire has the primitive types of the Minecraft protocol: numbers, strings, positions, NBT and text components.
package wire

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/lukleh/TwistedBot/internal/geom"
)

const maxNBTDepth = 512

// Error means that the data does not follow the protocol.
type Error struct{ Text string }

func (e *Error) Error() string { return e.Text }

// Reader of one packet. After the first error it reads only zeros, so it is enough to ask for the error at the end.
type Reader struct {
	data []byte
	err  error
}

func NewReader(data []byte) *Reader { return &Reader{data: data} }

func (r *Reader) Err() error     { return r.err }
func (r *Reader) Remaining() int { return len(r.data) }

// Fail is for whoever finds that a value makes no sense. The first error stays.
func (r *Reader) Fail(format string, args ...any) {
	if r.err == nil {
		r.err = &Error{fmt.Sprintf(format, args...)}
	}
	r.data = nil
}

// End is the error, also when something is left: then the packet was understood wrongly.
func (r *Reader) End() error {
	if r.err == nil && len(r.data) > 0 {
		r.Fail("%d bytes are left", len(r.data))
	}
	return r.err
}

// Bytes are a part of the data and not a copy. nil after an error.
func (r *Reader) Bytes(count int) []byte {
	if r.err != nil {
		return nil
	}
	if count < 0 || count > len(r.data) {
		r.Fail("need %d bytes, %d left", count, len(r.data))
		return nil
	}
	out := r.data[:count:count]
	r.data = r.data[count:]
	return out
}

func (r *Reader) Rest() []byte { return r.Bytes(len(r.data)) }

var zeros [8]byte

func (r *Reader) fixed(count int) []byte {
	if out := r.Bytes(count); out != nil {
		return out
	}
	return zeros[:count]
}

func (r *Reader) U8() uint8    { return r.fixed(1)[0] }
func (r *Reader) I8() int8     { return int8(r.U8()) }
func (r *Reader) Bool() bool   { return r.U8() != 0 }
func (r *Reader) U16() uint16  { return binary.BigEndian.Uint16(r.fixed(2)) }
func (r *Reader) I16() int16   { return int16(r.U16()) }
func (r *Reader) I32() int32   { return int32(binary.BigEndian.Uint32(r.fixed(4))) }
func (r *Reader) U64() uint64  { return binary.BigEndian.Uint64(r.fixed(8)) }
func (r *Reader) I64() int64   { return int64(r.U64()) }
func (r *Reader) F32() float32 { return math.Float32frombits(uint32(r.I32())) }
func (r *Reader) F64() float64 { return math.Float64frombits(r.U64()) }

func (r *Reader) variable(most int) (value uint64) {
	for i := range most {
		b := r.U8()
		value |= uint64(b&0x7f) << (7 * i)
		if b&0x80 == 0 {
			return value
		}
	}
	r.Fail("variable length number is too long")
	return 0
}

func (r *Reader) VarInt() int    { return int(int32(r.variable(5))) }
func (r *Reader) VarLong() int64 { return int64(r.variable(10)) }

func (r *Reader) String() string { return strings.ToValidUTF8(string(r.Bytes(r.VarInt())), "\uFFFD") }

type UUID [16]byte

func (u UUID) String() string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[:4], u[4:6], u[6:8], u[8:10], u[10:])
}

func (r *Reader) UUID() (out UUID) {
	copy(out[:], r.Bytes(16))
	return out
}

// Position of a block, packed in 64 bits: x 26, z 26, y 12.
func (r *Reader) Position() geom.Cell {
	v := r.I64()
	return geom.Cell{X: int(v >> 38), Y: int(v << 52 >> 52), Z: int(v << 26 >> 38)}
}

// Angle in degrees, sent as 1/256 of a turn.
func (r *Reader) Angle() float64 { return float64(r.I8()) * 360 / 256 }

// Count of a list. Every element takes at least one byte.
func (r *Reader) Count() int {
	count := r.VarInt()
	if count < 0 || count > len(r.data) {
		r.Fail("list of %d elements does not fit in %d bytes", count, len(r.data))
		return 0
	}
	return count
}

// List reads a count and so many elements.
func List[T any](r *Reader, read func() T) []T {
	count := r.Count()
	out := make([]T, 0, min(count, 1024))
	for i := 0; i < count && r.err == nil; i++ {
		out = append(out, read())
	}
	return out
}

// Optional is nil when there is none.
func Optional[T any](r *Reader, read func() T) *T {
	if !r.Bool() {
		return nil
	}
	value := read()
	return &value
}

// NBT as sent over the network: the root tag has no name. Numbers are int8, int16, int32, int64, float32 and float64,
// the others string, []byte, []int32, []int64, []any and map[string]any. nil when there is nothing.
func (r *Reader) NBT() any {
	tag := r.U8()
	if tag == 0 {
		return nil
	}
	return r.payload(tag, 0)
}

// nbtString is in the UTF-8 of Java, where characters above U+FFFF are two surrogates and zero is C0 80.
func (r *Reader) nbtString() string {
	data := r.Bytes(int(r.U16()))
	if utf8.Valid(data) {
		return string(data)
	}
	var units []uint16
	for i := 0; i < len(data); {
		switch b := data[i]; {
		case b < 0x80:
			units, i = append(units, uint16(b)), i+1
		case b&0xe0 == 0xc0 && i+1 < len(data) && data[i+1]&0xc0 == 0x80:
			units, i = append(units, uint16(b&0x1f)<<6|uint16(data[i+1]&0x3f)), i+2
		case b&0xf0 == 0xe0 && i+2 < len(data) && data[i+1]&0xc0 == 0x80 && data[i+2]&0xc0 == 0x80:
			units = append(units, uint16(b&0xf)<<12|uint16(data[i+1]&0x3f)<<6|uint16(data[i+2]&0x3f))
			i += 3
		default:
			units, i = append(units, 0xfffd), i+1
		}
	}
	return string(utf16.Decode(units))
}

func (r *Reader) nbtCount(size int) int {
	count := int(r.I32())
	if count < 0 || count*size > len(r.data) {
		r.Fail("NBT array of %d elements does not fit", count)
		return 0
	}
	return count
}

func (r *Reader) payload(tag uint8, depth int) any {
	if depth > maxNBTDepth {
		r.Fail("NBT is nested too deeply")
	}
	if r.err != nil {
		return nil
	}
	switch tag {
	case 1:
		return r.I8()
	case 2:
		return r.I16()
	case 3:
		return r.I32()
	case 4:
		return r.I64()
	case 5:
		return r.F32()
	case 6:
		return r.F64()
	case 7:
		return append([]byte{}, r.Bytes(r.nbtCount(1))...)
	case 8:
		return r.nbtString()
	case 9:
		element, count := r.U8(), int(r.I32())
		out := []any{}
		if element == 0 || count <= 0 {
			return out
		}
		if count > len(r.data) {
			r.Fail("NBT list of %d elements does not fit", count)
		}
		for i := 0; i < count && r.err == nil; i++ {
			out = append(out, r.payload(element, depth+1))
		}
		return out
	case 10:
		out := map[string]any{}
		for r.err == nil {
			child := r.U8()
			if child == 0 {
				break
			}
			name := r.nbtString()
			out[name] = r.payload(child, depth+1)
		}
		return out
	case 11:
		out := make([]int32, r.nbtCount(4))
		for i := range out {
			out[i] = r.I32()
		}
		return out
	case 12:
		out := make([]int64, r.nbtCount(8))
		for i := range out {
			out[i] = r.I64()
		}
		return out
	}
	r.Fail("unknown NBT tag %d", tag)
	return nil
}

// Text component as plain text.
func (r *Reader) Text() string { return PlainText(r.NBT()) }

// PlainText is the readable part of a text component. Translations stay as their key followed by the arguments.
func PlainText(component any) string {
	switch c := component.(type) {
	case nil:
		return ""
	case string:
		return c
	case []any:
		var out strings.Builder
		for _, part := range c {
			out.WriteString(PlainText(part))
		}
		return out.String()
	case map[string]any:
		if inner, ok := c[""]; ok { // element of a mixed NBT list
			return PlainText(inner)
		}
		out := ""
		if text, ok := c["text"]; ok {
			out = fmt.Sprint(text)
		}
		if key, ok := c["translate"]; ok {
			out = fmt.Sprint(key)
			if fallback, _ := c["fallback"].(string); fallback != "" {
				out = fallback
			}
			var args []string
			with, _ := c["with"].([]any)
			for _, arg := range with {
				args = append(args, PlainText(arg))
			}
			if len(args) > 0 {
				out += " [" + strings.Join(args, ", ") + "]"
			}
		}
		return out + PlainText(c["extra"])
	}
	return fmt.Sprint(component)
}

// Writer of the body of one packet. All methods return it, so they can be joined to a chain.
type Writer struct{ data []byte }

func Write() *Writer { return &Writer{} }

func (w *Writer) Done() []byte { return w.data }

func (w *Writer) Bytes(data ...byte) *Writer {
	w.data = append(w.data, data...)
	return w
}

func (w *Writer) VarInt(value int) *Writer {
	v := uint32(value)
	for v > 0x7f {
		w.data = append(w.data, byte(v)|0x80)
		v >>= 7
	}
	w.data = append(w.data, byte(v))
	return w
}

func (w *Writer) String(text string) *Writer { return w.VarInt(len(text)).Bytes([]byte(text)...) }

func (w *Writer) Bool(value bool) *Writer {
	if value {
		return w.Bytes(1)
	}
	return w.Bytes(0)
}

func (w *Writer) U16(v uint16) *Writer {
	w.data = binary.BigEndian.AppendUint16(w.data, v)
	return w
}

func (w *Writer) I32(v int32) *Writer {
	w.data = binary.BigEndian.AppendUint32(w.data, uint32(v))
	return w
}

func (w *Writer) I64(v int64) *Writer {
	w.data = binary.BigEndian.AppendUint64(w.data, uint64(v))
	return w
}

func (w *Writer) F32(v float32) *Writer { return w.I32(int32(math.Float32bits(v))) }
func (w *Writer) F64(v float64) *Writer { return w.I64(int64(math.Float64bits(v))) }

func (w *Writer) Position(c geom.Cell) *Writer {
	return w.I64(int64(uint64(c.X&0x3ffffff)<<38 | uint64(c.Z&0x3ffffff)<<12 | uint64(c.Y&0xfff)))
}
