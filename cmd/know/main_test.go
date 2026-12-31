package main

import (
	"encoding/json"
	"strings"
	"testing"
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
