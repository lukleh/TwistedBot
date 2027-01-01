package skills

import "testing"

func TestRoomForRubbleInTheChest(t *testing.T) {
	// what was in the chest of a bot that could put nothing away any more
	full := map[string]int{"cobblestone": 256, "andesite": 128, "cobbled_deepslate": 128, "diorite": 128, "dirt": 64,
		"granite": 64, "raw_copper": 51, "arrow": 5}
	for _, c := range []struct {
		what  string
		there map[string]int
		name  string
		room  int
	}{
		{"what it uses has its own room", full, "dirt", 192},
		{"which can be used up", map[string]int{"cobblestone": 256}, "cobblestone", 0},
		{"the stones for tools count together", full, "cobblestone", 256 - 384},
		{"also for the other kind", map[string]int{"cobblestone": 200}, "cobbled_deepslate", 56},
		{"the other kinds share theirs", full, "granite", 64 - 320},
		{"also one that is not there yet", full, "tuff", 64 - 320},
		{"nothing is there", map[string]int{}, "granite", 64},
		{"what is no rubble does not count", map[string]int{"raw_copper": 640, "cobblestone": 256}, "granite", 64},
		{"what is there of another kind counts", map[string]int{"diorite": 60}, "granite", 4},
		{"too much of what it uses", map[string]int{"cobblestone": 300}, "cobblestone", -44},
	} {
		if room := roomForRubble(c.there, c.name); room != c.room {
			t.Errorf("%s: room for %d %s, not %d", c.what, room, c.name, c.room)
		}
	}
}
