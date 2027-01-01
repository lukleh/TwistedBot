package protocol

import (
	"bytes"
	"io"
	"net"
	"reflect"
	"sync"
	"testing"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// A whole connection from both sides: the tap passes every byte on, and tells only what belongs to the game.
func TestTapPassesEverythingAndTellsTheGame(t *testing.T) {
	client, clientEnd := net.Pipe()
	server, serverEnd := net.Pipe()
	var mutex sync.Mutex
	var told []Packet
	done := make(chan struct{})
	go func() {
		defer close(done)
		Tap(clientEnd, serverEnd, func(packet Packet) {
			mutex.Lock()
			defer mutex.Unlock()
			told = append(told, packet)
		})
	}()
	pass := func(from, to net.Conn, frames ...[]byte) {
		for _, frame := range frames {
			go from.Write(frame)
			got := make([]byte, len(frame))
			if _, err := io.ReadFull(to, got); err != nil || !bytes.Equal(got, frame) {
				t.Fatalf("%x came as %x, %v", frame, got, err)
			}
		}
	}
	plain, packed := &frameWriter{threshold: -1}, &frameWriter{threshold: 20}
	from := func(writer *frameWriter, state, name string, body *wire.Writer) []byte {
		return bytes.Clone(writer.frame(state, name, body.Done()))
	}
	// what the server sends has other numbers than what the client does
	fromServer := func(isPacked bool, state, name string, body *wire.Writer) []byte {
		packet := wire.Write().VarInt(idOf(t, state, name)).Bytes(body.Done()...).Done()
		if isPacked {
			packet = append([]byte{0}, packet...)
		}
		return wire.Write().VarInt(len(packet)).Bytes(packet...).Done()
	}
	long := wire.Write().String("minecraft:a_long_one_that_is_compressed").Bytes(1, 2, 3)
	profile := wire.Write().Bytes(make([]byte, 16)...).String("me").VarInt(0).Bytes(make([]byte, 16)...).Bytes(compression)
	pass(client, server, from(plain, "handshake", "intention", wire.Write()), from(plain, "login", "hello", wire.Write()))
	pass(server, client, fromServer(false, "login", "login_finished", profile))
	pass(client, server, from(plain, "login", "login_acknowledged", wire.Write()))
	pass(server, client, fromServer(true, "configuration", "finish_configuration", wire.Write()))
	pass(client, server, from(packed, "configuration", "custom_payload", long),
		from(packed, "configuration", "finish_configuration", wire.Write()))
	pass(server, client, fromServer(true, "play", "block_changed_ack", wire.Write().VarInt(7)))
	pass(client, server, from(packed, "play", "custom_payload", long))
	client.Close()
	server.Close()
	<-done
	want := []Packet{{FromServer: true, Name: "block_changed_ack", Body: []byte{7}, Event: BlockChangedAck{7}},
		{Name: "custom_payload", Body: long.Done()}}
	if len(told) == 2 && !told[0].FromServer { // they go on threads of their own
		told[0], told[1] = told[1], told[0]
	}
	if !reflect.DeepEqual(told, want) {
		t.Errorf("told %+v", told)
	}
}

func idOf(t *testing.T, state, name string) int {
	id, ok := gamedata.PacketIDs[state]["clientbound"][name]
	if !ok {
		t.Fatalf("no packet %s in %s", name, state)
	}
	return int(id)
}
