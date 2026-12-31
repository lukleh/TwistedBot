// Package logbook writes lines such as "14:02:11.123456 [JOBS] start: follow". tools/evaluate/logs.py reads them. Beside
// them is the debug log, which is not for reading but for finding out why, see debug.go.
package logbook

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	lock    sync.Mutex
	outputs []io.Writer
)

// AddOutput writes everything from now on there too. Without any, nothing is written.
func AddOutput(w io.Writer) {
	lock.Lock()
	defer lock.Unlock()
	outputs = append(outputs, w)
}

// AddFile starts a new file in the folder, with the time in its name, and returns that.
func AddFile(folder, kind string, now time.Time) (string, error) {
	name, err := filepath.Abs(filepath.Join(folder, fmt.Sprintf("%s.%s.txt", kind, now.Format(fileTime))))
	if err != nil {
		return "", err
	}
	file, err := os.Create(name)
	if err != nil {
		return "", err
	}
	AddOutput(file)
	return name, nil
}

// Log is the part of the bot that writes.
type Log string

// Msg writes one message, also to the debug log. More lines of it stay together.
func (l Log) Msg(format string, args ...any) {
	text := format
	if len(args) > 0 {
		text = fmt.Sprintf(format, args...)
	}
	Debug("text").Text("from", string(l)).Text("text", text).End()
	line := fmt.Sprintf("%s [%s] %s\n", time.Now().Format("15:04:05.000000"), string(l), strings.ReplaceAll(text, "\n", "\n\t"))
	lock.Lock()
	defer lock.Unlock()
	for _, w := range outputs {
		io.WriteString(w, line) // a full disk must not end the bot
	}
}
