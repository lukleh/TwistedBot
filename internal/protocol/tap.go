package protocol

import (
	"bufio"
	"io"
	"net"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// Packet of the game that went through a Tap, in one of the directions.
type Packet struct {
	FromServer bool
	Name       string
	Body       []byte
	Event      Event // what the bot makes of it, nil when it skips it
	Err        error // why it could not read it
}

// Tap stands between one client and the server, passes everything on and tells about each packet of the game, in the
// order in which they came. It is for finding out what the server does, also what the bot skips. It returns when the
// connection has ended. tell is called from two goroutines, one for each direction.
func Tap(client, server net.Conn, tell func(Packet)) {
	isOn := make(chan bool, 1) // whether the rest is compressed, as the server has said; known before the client goes on
	done := make(chan struct{})
	go func() {
		defer close(done)
		tapClient(client, server, isOn, tell)
		server.Close()
	}()
	tapServer(server, client, isOn, tell)
	client.Close()
	<-done
}

// passing gives what it reads also to the other side, at once, so that it only listens and delays nothing.
func passing(from io.Reader, to io.Writer) *frameReader {
	return &frameReader{in: bufio.NewReaderSize(io.TeeReader(from, to), 1<<16)}
}

func tapServer(from, to net.Conn, isOn chan<- bool, tell func(Packet)) {
	defer close(isOn)
	frames := passing(from, to)
	state := "login"
	known := &connection{registries: Registries{}} // only what the packets after it need
	for {
		id, body, err := frames.next()
		if err != nil {
			return
		}
		name := gamedata.PacketNames[state]["clientbound"][int32(id)]
		r := &reader{Reader: wire.NewReader(body), registries: known.registries, minY: known.minY}
		switch {
		case name == "login_finished":
			r.UUID()
			readProfile(r)
			uuid(r)
			frames.isCompressed = r.U8()&compression != 0
			isOn <- frames.isCompressed
			state = "configuration"
		case name == "registry_data":
			if keep := known.control(name, r); r.End() == nil {
				_ = keep()
			}
		case name == "finish_configuration":
			state = "play"
		case name == "start_configuration":
			state = "configuration"
		case state == "play":
			packet := Packet{FromServer: true, Name: name, Body: append([]byte(nil), body...)}
			if read := clientbound[name]; read != nil {
				if packet.Event = read(r); r.End() != nil {
					packet.Event, packet.Err = nil, r.End()
				}
			}
			switch e := packet.Event.(type) {
			case Login:
				known.minY = e.Dimension.MinY
			case Respawn:
				known.minY = e.Dimension.MinY
			}
			tell(packet)
		}
	}
}

func tapClient(from, to net.Conn, isOn <-chan bool, tell func(Packet)) {
	frames := passing(from, to)
	state := "handshake"
	for {
		id, body, err := frames.next()
		if err != nil {
			return
		}
		name := gamedata.PacketNames[state]["serverbound"][int32(id)]
		switch {
		case name == "intention":
			state = "login"
		case name == "login_acknowledged":
			frames.isCompressed = <-isOn
			state = "configuration"
		case name == "finish_configuration":
			state = "play"
		case name == "configuration_acknowledged":
			state = "configuration"
		case state == "play":
			tell(Packet{Name: name, Body: append([]byte(nil), body...)})
		}
	}
}
