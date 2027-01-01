package main

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
)

// console of the server, over RCON.
type console struct{ net.Conn }

const (
	loginKind   = 3
	commandKind = 2
)

func dial(address, password string) (*console, error) {
	to, err := net.Dial("tcp", address)
	if err != nil {
		return nil, err
	}
	c := &console{to}
	if _, err := c.ask(loginKind, password); err != nil {
		to.Close()
		return nil, err
	}
	return c, nil
}

// ask takes turns with the tests in tests/e2e: the server has one buffer for the answers to all its consoles.
func (c *console) ask(kind uint32, text string) (string, error) {
	lock, err := os.Create(filepath.Join(os.TempDir(), "twistedbot_test_rcon.lock"))
	if err != nil {
		return "", err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return "", err
	}
	body := binary.LittleEndian.AppendUint32(nil, uint32(len(text)+10))
	body = binary.LittleEndian.AppendUint32(body, 1)
	body = binary.LittleEndian.AppendUint32(body, kind)
	if _, err := c.Write(append(append(body, text...), 0, 0)); err != nil {
		return "", err
	}
	var size uint32
	if err := binary.Read(c, binary.LittleEndian, &size); err != nil {
		return "", err
	}
	answer := make([]byte, size)
	if _, err := io.ReadFull(c, answer); err != nil {
		return "", err
	}
	if size < 10 || int32(binary.LittleEndian.Uint32(answer)) == -1 {
		return "", errors.New("wrong password of RCON")
	}
	return string(answer[8 : size-2]), nil
}
