package bot

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/lukleh/TwistedBot/internal/logbook"
)

const (
	maxMessage = 256 // in units of UTF-16, as Java counts it

	// The server adds 20 for every message, takes 1 away every tick and kicks whoever gets over 200. Its ticks can be
	// slower than those of the bot and its limit can be set lower, so the bot stays far below: four lines at once,
	// enough for the longest help, and then one every two seconds.
	spamPerMessage = 20
	spamPerTick    = 0.5
	spamLimit      = 80
)

var (
	chatLog = logbook.Log("CHAT")
	colors  = regexp.MustCompile("\u00A7.")
)

// divide gives the parts of the line that fit in a message. None starts with a slash: some servers would take it for a
// command, and the text can come from a sign that anybody has written. Spaces at the start are left out, they could hide it.
func divide(line string, size int) (parts []string) {
	var part strings.Builder
	length := 0
	for _, c := range line {
		if c < ' ' || c == 0x7F || c == '\u00A7' { // the server disconnects who sends one of them
			continue
		}
		width := 1
		if c > 0xFFFF {
			width = 2
		}
		if length+width > size {
			parts = append(parts, part.String())
			part.Reset()
			length = 0
		}
		if length == 0 {
			if unicode.IsSpace(c) {
				continue
			}
			if c == '/' {
				part.WriteByte('.')
				length = 1
			}
		}
		part.WriteRune(c)
		length += width
	}
	if length > 0 {
		parts = append(parts, part.String())
	}
	return parts
}

type outgoing struct{ text, replaces string }

// Chat is what the bot says to the commander.
type Chat struct {
	Whisper   bool                  // answer only to the commander, not in the public chat
	send      func(to, text string) // to nobody is to the public chat
	commander func() (name string, inGame bool)
	waiting   []outgoing
	spam      float64
}

// size of the text that fits in a message.
func (c *Chat) size(name string) int {
	if c.Whisper {
		return maxMessage - len("/tell "+name+" ")
	}
	return maxMessage
}

func (c *Chat) tick() {
	c.spam = max(0, c.spam-spamPerTick)
	name, inGame := c.commander()
	if !inGame { // they have left since the lines were queued
		c.waiting = nil
	}
	if len(c.waiting) > 0 && c.spam+spamPerMessage <= spamLimit {
		c.spam += spamPerMessage
		if !c.Whisper {
			name = ""
		}
		c.send(name, c.waiting[0].text)
		c.waiting = c.waiting[1:]
	}
}

// Say queues lines for the commander. Without the commander around they are only logged.
func (c *Chat) Say(lines ...string) {
	for _, line := range lines {
		c.say(line, "")
	}
}

// SayInstead is for what changes often: the line takes the place of those of the same kind that have not been sent yet.
func (c *Chat) SayInstead(kind, line string) {
	c.waiting = slices.DeleteFunc(c.waiting, func(o outgoing) bool { return o.replaces == kind })
	c.say(line, kind)
}

// SayList puts as many of the parts on a line as fit, because the chat is slow.
func (c *Chat) SayList(parts []string) {
	name, _ := c.commander()
	line := ""
	for _, part := range parts {
		if line == "" {
			line = part
		} else if longer := line + ", " + part; len(longer) <= c.size(name) {
			line = longer
		} else {
			c.Say(line)
			line = part
		}
	}
	if line != "" {
		c.Say(line)
	}
}

func (c *Chat) say(line, kind string) {
	chatLog.Msg("out| %s", line)
	name, inGame := c.commander()
	if !inGame {
		c.waiting = nil
		return
	}
	for _, part := range divide(line, c.size(name)) {
		c.waiting = append(c.waiting, outgoing{part, kind})
	}
}

func (c *Chat) clear() { c.waiting, c.spam = nil, 0 }

// words of a command, without the colors of the chat.
func words(message string) []string {
	return strings.Fields(strings.ToLower(colors.ReplaceAllString(message, "")))
}
