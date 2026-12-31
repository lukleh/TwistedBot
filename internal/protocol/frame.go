package protocol

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"io"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/wire"
)

const maxPacket = 8 * 1024 * 1024

// frameReader cuts a stream of bytes into packets: every one starts with its length and may be compressed.
type frameReader struct {
	in           *bufio.Reader
	isCompressed bool
	frame        []byte // used again for each
	packet       []byte
	zlib         io.ReadCloser
}

func newFrameReader(in io.Reader) *frameReader {
	return &frameReader{in: bufio.NewReaderSize(in, 1<<16)}
}

func bad(text string) error { return &wire.Error{Text: text} }

func resize(buffer *[]byte, size int) []byte {
	if cap(*buffer) < size {
		*buffer = make([]byte, size)
	}
	return (*buffer)[:size]
}

// next packet: its number and the rest. The data are valid until the next call.
func (f *frameReader) next() (id int, body []byte, err error) {
	length := 0
	for i := 0; ; i++ {
		if i == 3 {
			return 0, nil, bad("frame is too long")
		}
		b, err := f.in.ReadByte()
		if err != nil {
			return 0, nil, err
		}
		length |= int(b&0x7f) << (7 * i)
		if b&0x80 == 0 {
			break
		}
	}
	if length == 0 {
		return 0, nil, bad("empty frame")
	}
	data := resize(&f.frame, length)
	if _, err := io.ReadFull(f.in, data); err != nil {
		return 0, nil, err
	}
	r := wire.NewReader(data)
	if f.isCompressed {
		if size := r.VarInt(); size != 0 {
			data, err := f.inflate(r.Rest(), size)
			if err != nil {
				return 0, nil, err
			}
			r = wire.NewReader(data)
		}
	}
	id = r.VarInt()
	return id, r.Rest(), r.Err()
}

func (f *frameReader) inflate(data []byte, size int) ([]byte, error) {
	if size < 0 || size > maxPacket {
		return nil, bad("packet is too long")
	}
	var err error
	if f.zlib == nil {
		f.zlib, err = zlib.NewReader(bytes.NewReader(data))
	} else {
		err = f.zlib.(zlib.Resetter).Reset(bytes.NewReader(data), nil)
	}
	if err != nil {
		return nil, bad("cannot decompress a packet: " + err.Error())
	}
	out := resize(&f.packet, size)
	if _, err := io.ReadFull(f.zlib, out); err != nil {
		return nil, bad("cannot decompress a packet: " + err.Error())
	}
	if n, err := io.ReadFull(f.zlib, make([]byte, 1)); n != 0 || err != io.EOF {
		return nil, bad("packet does not have the size that it says")
	}
	return out, nil
}

// frameWriter makes frames of serverbound packets.
type frameWriter struct {
	threshold int // compresses those that are at least so long; -1 until the compression is on
	packed    bytes.Buffer
	zlib      *zlib.Writer
}

func (f *frameWriter) frame(state, name string, body []byte) []byte {
	id, ok := gamedata.PacketIDs[state]["serverbound"][name]
	if !ok {
		panic("no packet " + name + " in " + state)
	}
	packet := wire.Write().VarInt(int(id)).Bytes(body...).Done()
	if f.threshold < 0 {
		return wire.Write().VarInt(len(packet)).Bytes(packet...).Done()
	}
	size := 0
	if len(packet) >= f.threshold {
		size = len(packet)
		f.packed.Reset()
		if f.zlib == nil {
			f.zlib = zlib.NewWriter(&f.packed)
		} else {
			f.zlib.Reset(&f.packed)
		}
		f.zlib.Write(packet) // to memory, so there is no error
		f.zlib.Close()
		packet = f.packed.Bytes()
	}
	inner := wire.Write().VarInt(size).Bytes(packet...).Done()
	return wire.Write().VarInt(len(inner)).Bytes(inner...).Done()
}
