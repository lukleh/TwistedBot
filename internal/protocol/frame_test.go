package protocol

import (
	"bytes"
	"compress/zlib"
	"io"
	"slices"
	"testing"
	"testing/iotest"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/wire"
)

func TestFramesInPieces(t *testing.T) {
	for _, threshold := range []int{-1, 0, 64} {
		bodies := [][]byte{{}, []byte("12345678"), bytes.Repeat([]byte("x"), 1000), bytes.Repeat([]byte("y"), 300)}
		writer := frameWriter{threshold: threshold}
		var stream []byte
		for _, body := range bodies {
			stream = append(stream, writer.frame("play", "keep_alive", body)...)
		}
		if threshold >= 0 && len(stream) > 200 {
			t.Error("not compressed", len(stream))
		}
		reader := newFrameReader(iotest.OneByteReader(bytes.NewReader(stream)))
		reader.isCompressed = threshold >= 0
		for _, want := range bodies {
			id, body, err := reader.next()
			if err != nil || int32(id) != gamedata.PacketIDs["play"]["serverbound"]["keep_alive"] || !bytes.Equal(body, want) {
				t.Fatal(threshold, id, len(body), err)
			}
		}
		if _, _, err := reader.next(); err != io.EOF {
			t.Error(err)
		}
	}
}

func TestSmallPacketsAreNotCompressed(t *testing.T) {
	writer := frameWriter{threshold: 256}
	if frame := writer.frame("play", "keep_alive", []byte("12345678")); frame[1] != 0 {
		t.Error(frame)
	}
}

func packed(data string) []byte {
	var out bytes.Buffer
	w := zlib.NewWriter(&out)
	w.Write([]byte(data))
	w.Close()
	return out.Bytes()
}

func TestBadFrames(t *testing.T) {
	sized := func(size int) []byte {
		data := append(wire.Write().VarInt(size).Done(), packed("abcdef")...)
		return append(wire.Write().VarInt(len(data)).Done(), data...)
	}
	for _, test := range []struct {
		what         string
		isCompressed bool
		data         []byte
	}{
		{"empty", false, []byte{0}},
		{"length in four bytes", false, []byte{0xff, 0xff, 0xff, 1}},
		{"not zlib", true, []byte{3, 5, 1, 2}},
		{"longer than it says", true, sized(5)},
		{"shorter", true, sized(7)},
		{"would need two gigabytes", true, []byte{5, 0xff, 0xff, 0xff, 0xff, 7}},
	} {
		reader := newFrameReader(bytes.NewReader(slices.Concat(test.data, make([]byte, 100))))
		reader.isCompressed = test.isCompressed
		if _, _, err := reader.next(); err == nil {
			t.Error(test.what)
		}
	}
	reader := newFrameReader(bytes.NewReader(sized(6)))
	reader.isCompressed = true
	if id, body, err := reader.next(); id != 'a' || string(body) != "bcdef" || err != nil {
		t.Error("a good one", id, body, err)
	}
}
