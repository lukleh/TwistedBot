package main

import (
	"os"
	"testing"
)

func TestTheListsOfTrialsCanBeRead(t *testing.T) {
	for _, name := range []string{"using.txt", "entities.txt"} {
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		trials, err := parse(string(text))
		if err != nil {
			t.Fatal(name, err)
		}
		for _, trial := range trials {
			acts := 0
			for _, step := range trial.steps {
				if step.acts() {
					acts++
				}
			}
			if acts == 0 {
				t.Errorf("%s: the bot does nothing", trial.name)
			}
		}
	}
}

func TestAWrongLineIsNoTrial(t *testing.T) {
	for _, text := range []string{"use", "== a\nclick 1 2 up", "== a\nclick 1 2 z up", "== a\nthrow", "== a\ntimes 0", "== a\nmark now"} {
		if trials, err := parse(text); err == nil {
			t.Errorf("%q is read as %v", text, trials)
		}
	}
}
