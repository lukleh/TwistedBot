package wire

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"math"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/geom"
)

// Values from the documentation of the protocol.
func TestVarInt(t *testing.T) {
	for value, want := range map[int]string{0: "00", 127: "7f", 128: "8001", 255: "ff01", 25565: "ddc701",
		math.MaxInt32: "ffffffff07", -1: "ffffffff0f", math.MinInt32: "8080808008"} {
		data := Write().VarInt(value).Done()
		r := NewReader(data)
		if hex.EncodeToString(data) != want || r.VarInt() != value || r.End() != nil {
			t.Error(value, hex.EncodeToString(data))
		}
	}
	for _, data := range []string{"\x80", "\xff\xff\xff\xff\xff\x01"} {
		if r := NewReader([]byte(data)); r.VarInt() != 0 || r.Err() == nil {
			t.Errorf("%x is no number", data)
		}
	}
}

// Encoded by the classes of the official server.
func TestPosition(t *testing.T) {
	for cell, want := range map[geom.Cell]string{{X: -1, Y: 64, Z: -1}: "fffffffffffff040", {X: 100, Y: -60, Z: -200}: "0000193ffff38fc4"} {
		data := Write().Position(cell).Done()
		if got := NewReader(data).Position(); hex.EncodeToString(data) != want || got != cell {
			t.Error(cell, got, hex.EncodeToString(data))
		}
	}
}

func TestListLongerThanTheData(t *testing.T) {
	for _, count := range []int{-1, 3, math.MaxInt32} {
		r := NewReader(Write().VarInt(count).Bytes(0, 0).Done())
		if got := List(r, r.U8); len(got) != 0 || r.Err() == nil {
			t.Error(count, got)
		}
	}
}

func TestFirstErrorStays(t *testing.T) {
	r := NewReader([]byte{1, 2})
	r.I64()
	first := r.Err()
	if r.U8() != 0 || r.String() != "" || r.NBT() != nil || r.Err() != first || first == nil {
		t.Error(first, r.Err())
	}
	r = NewReader([]byte{1, 2})
	r.U8()
	if r.End() == nil {
		t.Error("one byte is left")
	}
}

func text(s string) string { return string(binary.BigEndian.AppendUint16(nil, uint16(len(s)))) + s }

func TestText(t *testing.T) {
	// {text: "a", extra: [{"": "b"}, {translate: "k", with: [5]}]}
	mixed := "\x0a\x08" + text("text") + text("a") + "\x09" + text("extra") + "\x0a\x00\x00\x00\x02" +
		"\x08" + text("") + text("b") + "\x00" +
		"\x08" + text("translate") + text("k") + "\x09" + text("with") + "\x03\x00\x00\x00\x01\x00\x00\x00\x05\x00\x00"
	// Java writes an emoji as two surrogates of three bytes, and the zero as two bytes
	java := "\x08" + text("\xed\xa0\xbc\xed\xbf\xa0\xc0\x80ž")
	for data, want := range map[string]string{mixed: "abk [5]", "\x08" + text("žluťoučký"): "žluťoučký",
		java: "\U0001f3e0\x00ž", "\x08" + text("a\xff\xed\xa0\xbc"): "a\uFFFD\uFFFD"} {
		r := NewReader([]byte(data))
		if got := r.Text(); got != want || r.End() != nil {
			t.Errorf("%q instead of %q, %v", got, want, r.Err())
		}
	}
}

func TestBadNBT(t *testing.T) {
	for _, data := range []string{"\x0d", "\x07\x7f\xff\xff\xff", "\x0c\xff\xff\xff\xff", "\x09\x01\x7f\xff\xff\xff", "\x0a\x01",
		"\x09" + strings.Repeat("\x09\x00\x00\x00\x01", 600)} {
		r := NewReader([]byte(data))
		if r.NBT(); r.Err() == nil {
			t.Errorf("%x", data[:min(len(data), 8)])
		}
	}
}

// Whatever comes, the reader ends and does not take much memory.
func FuzzNBT(f *testing.F) {
	f.Add([]byte("\x0a\x08" + text("text") + text("a") + "\x00"))
	f.Add(bytes.Repeat([]byte("\x09\x09\x00\x00\x00\x02"), 40))
	f.Fuzz(func(t *testing.T, data []byte) { NewReader(data).Text() })
}
