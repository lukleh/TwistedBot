package bot

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"
)

func (h *harness) said() (all []string) {
	h.Chat.send = func(to, text string) {
		if to != "" {
			text = "/tell " + to + " " + text
		}
		all = append(all, text)
	}
	for range 3000 {
		h.Chat.tick()
	}
	return all
}

func TestLongLine(t *testing.T) {
	for _, whisper := range []bool{false, true} {
		h := newHarness(t)
		h.Chat.Whisper = whisper
		text := strings.Repeat("až🏠", 200)
		h.Chat.Say(text)
		joined := ""
		for _, part := range h.said() {
			if len(utf16.Encode([]rune(part))) > 256 || whisper != strings.HasPrefix(part, "/tell Boss ") {
				t.Error(part)
			}
			joined += strings.TrimPrefix(part, "/tell Boss ")
		}
		if joined != text {
			t.Error(joined)
		}
	}
}

func TestNothingIsACommandOfTheServer(t *testing.T) {
	for text, want := range map[string]string{"/op me": "./op me", "  /op": "./op", "\x01\u00A7/op": "./op", "a\n/b": "a/b",
		strings.Repeat("x", 256) + "/y": strings.Repeat("x", 256) + "|./y"} {
		if got := strings.Join(divide(text, 256), "|"); got != want {
			t.Errorf("%q: %q", text, got)
		}
	}
}

// Who gets over 200 is kicked: 20 for each message, less 1 for each tick.
func TestIsNotKicked(t *testing.T) {
	h := newHarness(t)
	for range 100 {
		h.Chat.Say("hello")
	}
	spam, most, sent := 0, 0, 0
	h.Chat.send = func(string, string) { spam += 20; sent++ }
	for range 5000 {
		h.Chat.tick()
		most = max(most, spam)
		spam = max(0, spam-1)
	}
	if most > 100 || sent != 100 {
		t.Error(most, sent)
	}
}

func TestReplacesWhatIsOld(t *testing.T) {
	h := newHarness(t)
	h.Chat.SayInstead("cursor", "at 1")
	h.Chat.Say("hello")
	h.Chat.SayInstead("cursor", "at 2")
	if got := h.said(); !reflect.DeepEqual(got, []string{"hello", "at 2"}) {
		t.Error(got)
	}
	h.commanderLeaves()
	h.Chat.Say("nobody")
	h.commanderComes()
	if got := h.said(); got != nil {
		t.Error(got)
	}
}

func TestCommands(t *testing.T) {
	var got []string
	h := newHarness(t, func(b *Bot) {
		b.Command(Command{Verb: "bring", Aliases: []string{"get"}, Do: func(args []string) { got = args }})
		b.Command(Command{Verb: "bad", Do: func([]string) { panic("oh") }})
	})
	h.Obey(" §aGet  10 LOGS ")
	if !reflect.DeepEqual(got, []string{"10", "logs"}) {
		t.Error(got)
	}
	h.Obey("")
	h.Obey("dance now")
	h.Obey("bad")
	h.LoggedIn = false
	got = nil
	h.Obey("bring 1")
	if said := h.said(); got != nil || !reflect.DeepEqual(said, []string{"Unknown command: dance", "code error in this command"}) {
		t.Error(got, said)
	}
}

func TestEvents(t *testing.T) {
	var got []string
	h := newHarness(t, func(b *Bot) {
		On(b, func(Heard) { panic("one plugin") })
		On(b, func(e Heard) { got = append(got, e.Sender+": "+e.Message) })
		On(b, func(Died) { got = append(got, "died") })
	})
	h.fire(Heard{"A", "hi"})
	h.fire(NewSurroundings{})
	if strings.Join(got, ",") != "A: hi" {
		t.Error(got)
	}
}
