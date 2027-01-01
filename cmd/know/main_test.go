package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/know"
)

func output(t *testing.T, args ...string) string {
	t.Helper()
	var out strings.Builder
	if err := run(&out, args); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestText(t *testing.T) {
	if got := output(t, "get", "cake"); !strings.Contains(got, "3 item:milk_bucket") || !strings.Contains(got, "3 item:bucket") {
		t.Error(got)
	}
	if got := output(t, "uses", "blaze_powder"); !strings.Contains(got, "item:ender_eye") {
		t.Error(got)
	}
}

func TestJSON(t *testing.T) {
	var got struct {
		Thing string
		Ways  []struct{ Action string }
	}
	if err := json.Unmarshal([]byte(output(t, "-json", "get", "item:cake")), &got); err != nil {
		t.Fatal(err)
	}
	if got.Thing != "item:cake" || got.Ways[0].Action != "craft" {
		t.Errorf("%+v", got)
	}
}

func TestWrongNames(t *testing.T) {
	err := run(&strings.Builder{}, []string{"get", "pickaxe"})
	if err == nil || !strings.Contains(err.Error(), "item:iron_pickaxe") {
		t.Errorf("it does not say what is there: %v", err)
	}
	if err := run(&strings.Builder{}, []string{"what"}); err != errUsage {
		t.Error(err)
	}
}

func TestPlan(t *testing.T) {
	got := output(t, "-has", "iron_ingot=2", "plan", "2", "stick,", "bucket")
	if !strings.Contains(got, "smelt 1 item:iron_ingot") || !strings.Contains(got, "item:stick") {
		t.Errorf("one ingot is missing: %s", got)
	}
	if got := output(t, "-has", "bucket", "plan", "bucket"); got != "" {
		t.Errorf("it is there already: %s", got)
	}
	for _, args := range [][]string{{"plan", "x", "bucket"}, {"plan", "0", "bucket"}, {"-has", "nothing=1", "plan", "bucket"}} {
		if err := run(&strings.Builder{}, args); err == nil {
			t.Errorf("%v is wrong", args)
		}
	}
}

func TestWhy(t *testing.T) {
	if got := output(t, "why", "bucket"); !strings.Contains(got, "can be had") {
		t.Error(got)
	}
	if got := output(t, "why", "place:the_void"); !strings.Contains(got, "no dimension") {
		t.Error(got)
	}
}

// So a change of the data shows as a change of plans.
func TestTableIsNew(t *testing.T) {
	written, err := os.ReadFile("../../KNOWLEDGE.md")
	if err != nil || string(written) != table() {
		t.Errorf("KNOWLEDGE.md is old, make it with: go run ./cmd/know -write (%v)", err)
	}
}

// The table of all plans shows the same as somebody gets who asks for one of them. The quick plan for flint and steel is dearer.
func TestAllArePlansAsAsked(t *testing.T) {
	names := []string{"item:flint_and_steel", "item:bedrock", "item:stick"}
	plans := plansFor(&know.Now{}, names)
	if plans[1] != nil {
		t.Errorf("there is no bedrock: %v", plans[1])
	}
	for _, i := range []int{0, 2} {
		thing, _ := know.Named(names[i])
		wish := []know.Need{{Of: []know.Thing{thing}, Count: 1}}
		asked, _ := know.Find(t.Context(), &know.Now{}, wish)
		if plans[i].Ticks != asked.Ticks {
			t.Errorf("%s: %v ticks here and %v when it is asked", names[i], plans[i].Ticks, asked.Ticks)
		}
		if quick := know.Quick(nil, wish); i == 0 && quick.Ticks <= asked.Ticks {
			t.Errorf("this test needs another thing: the quick plan for %s is as good", names[i])
		}
	}
}
