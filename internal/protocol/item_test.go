package protocol

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/wire"
)

func kindOf(name string) int { return slices.Index(gamedata.Components, name) }

// The shortest and the longest value among those that items have from the start, written by the official server.
func TestComponents(t *testing.T) {
	for name, values := range examples(t, "components.json") {
		for _, text := range values {
			r := newReader(fromHex(t, text))
			kind := readKind(r)
			skipValue(r, kind)
			if err := r.End(); err != nil || gamedata.Components[kind] != name {
				t.Errorf("%s %s: %v", name, text, err)
			}
		}
	}
}

func TestUsualComponentsOfAllItems(t *testing.T) {
	for i, value := range usualValues() {
		r := newReader([]byte(value.value))
		skipValue(r, value.kind)
		if err := r.End(); err != nil {
			t.Errorf("%d, %s: %v", i, gamedata.Components[value.kind], err)
		}
	}
	for id, name := range gamedata.Items {
		if most := (Item{ID: id}).MaxStack(); most != 1 && most != 16 && most != 64 {
			t.Error(name, most)
		}
	}
}

// From the Minecraft Wiki.
func TestFactsAboutItems(t *testing.T) {
	axe := ItemNamed("iron_axe")
	if axe.MaxDamage() != 250 || axe.Damage() != 0 || axe.With("damage", []byte{10}).Damage() != 10 {
		t.Error(axe.MaxDamage(), axe.Damage())
	}
	if _, ok := axe.Food(); ok {
		t.Error("nobody eats an axe")
	}
	tool, ok := axe.Tool()
	var found bool
	for _, rule := range tool.Rules {
		found = found || rule.Blocks.Tag == "mineable/axe" && *rule.Speed == 6 && *rule.IsRight
	}
	if !ok || !found {
		t.Errorf("%+v", tool)
	}
	var damage, speed float64
	for _, modifier := range ItemNamed("iron_sword").Modifiers() {
		switch modifier.Attribute {
		case "attack_damage":
			damage += modifier.Amount
		case "attack_speed":
			speed += modifier.Amount
		}
	}
	if damage+1 != 6 || speed+4 < 1.59 || speed+4 > 1.61 { // a fist has 1 and 4
		t.Error(damage, speed)
	}

	apple, _ := ItemNamed("apple").Food()
	if apple.Nutrition != 4 || apple.Saturation < 2.39 || apple.Saturation > 2.41 || apple.IsForFull {
		t.Error(apple)
	}
	for name, want := range map[string]Consumable{
		"apple":        {Seconds: 1.6},
		"rotten_flesh": {Seconds: 1.6, Effects: []string{"hunger"}},
		"chorus_fruit": {Seconds: 1.6, DoesMore: true},
	} {
		got, ok := ItemNamed(name).Consumable()
		if !ok || got.Seconds < want.Seconds-0.01 || got.Seconds > want.Seconds+0.01 || got.DoesMore != want.DoesMore ||
			!slices.Equal(got.Effects, want.Effects) {
			t.Errorf("%s %+v", name, got)
		}
	}
}

func stackOf(t *testing.T, body *wire.Writer) Stack {
	t.Helper()
	r := newReader(body.Done())
	stack := readStack(r)
	if err := r.End(); err != nil {
		t.Fatal(err)
	}
	return stack
}

func TestStack(t *testing.T) {
	name, lore := kindOf("custom_name"), kindOf("lore")
	stone := func() *wire.Writer { return wire.Write().VarInt(5).VarInt(ItemNamed("stone").ID) }
	stack := stackOf(t, stone().Bytes(1, 1).VarInt(name).Bytes(nbtText("x")...).VarInt(lore))
	if stack.String() != "5x stone" || stack.CustomName() != "x" || stack.MaxStack() != 64 {
		t.Error(stack, stack.CustomName(), stack.MaxStack())
	}
	if _, has := stack.value("lore"); has {
		t.Error("it was taken away")
	}
	if _, has := ItemNamed("stone").value("lore"); !has {
		t.Error("others have it")
	}
	if empty := stackOf(t, wire.Write().VarInt(0)); empty != (Stack{}) || !empty.IsEmpty() || stack.IsEmpty() {
		t.Error(empty)
	}
	// The order in which the server sends them says nothing.
	damage, cost := kindOf("damage"), kindOf("repair_cost")
	a := stackOf(t, stone().Bytes(2, 0).VarInt(damage).Bytes(1).VarInt(cost).Bytes(2))
	b := stackOf(t, stone().Bytes(2, 0).VarInt(cost).Bytes(2).VarInt(damage).Bytes(1))
	c := stackOf(t, stone().Bytes(2, 0).VarInt(cost).Bytes(2).VarInt(damage).Bytes(2))
	if a != b || a == c || a.Item != ItemNamed("stone").With("repair_cost", []byte{2}).With("damage", []byte{1}) {
		t.Error(a, b, c)
	}
}

// A shulker box with a diamond pickaxe that has damage 7.
func TestItemsInside(t *testing.T) {
	pickaxe := ItemNamed("diamond_pickaxe")
	box := stackOf(t, wire.Write().Bytes(1).VarInt(ItemNamed("shulker_box").ID).Bytes(1, 0).VarInt(kindOf("container")).
		Bytes(2, 0, 1).VarInt(pickaxe.ID).Bytes(1, 1, 0).VarInt(kindOf("damage")).Bytes(7))
	want := []Stack{{}, {pickaxe.With("damage", []byte{7}), 1}}
	if got := box.Inside(); !slices.Equal(got, want) || got[1].Damage() != 7 {
		t.Errorf("%+v", got)
	}
}

func TestWrongItems(t *testing.T) {
	deep := wire.Write().Bytes(1).VarInt(1).Bytes(1, 0)
	for range 1_000_000 {
		deep.VarInt(kindOf("bundle_contents")).Bytes(1, 1, 1, 1, 0)
	}
	for what, body := range map[string][]byte{
		"no item":      wire.Write().Bytes(1).VarInt(len(gamedata.Items)).Bytes(0, 0).Done(),
		"negative":     wire.Write().Bytes(1).VarInt(-1).Bytes(0, 0).Done(),
		"no component": wire.Write().Bytes(1, 1, 1, 0).VarInt(len(gamedata.Components)).Bytes(0).Done(),
		"also taken":   wire.Write().Bytes(1, 1, 0, 1).VarInt(len(gamedata.Components)).Done(),
		"many":         wire.Write().Bytes(1, 1).VarInt(1 << 30).Bytes(0).Done(),
		"too deep":     deep.Done(),
	} {
		r := newReader(body)
		if readStack(r); r.Err() == nil {
			t.Error(what)
		} else if what == "too deep" && !strings.Contains(r.Err().Error(), "nested") {
			t.Error("the whole was read before the error:", r.Err())
		}
	}
}

func TestDataOfAnotherVersion(t *testing.T) {
	names := gamedata.Components
	for want, changed := range map[string][]string{
		": new":              append(slices.Clone(names), "new"),
		": custom_data":      names[1:],
		": custom_data, new": append([]string{"new"}, names[1:]...),
	} {
		func() {
			defer func() {
				if text, _ := recover().(string); !strings.HasSuffix(text, want) {
					t.Errorf("%q does not say %q", text, want)
				}
			}()
			byNumber("components", changed, maps.Clone(componentReaders()))
		}()
	}
}
