package protocol

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// Item is a kind of things that can lie on one stack. Two are the same when == says so, and it can be a key of a map.
type Item struct {
	ID int // index to gamedata.Items
	// Changes are the data components in which it differs from others with the ID: for each its number, whether the item
	// has it, and its value as on the wire, ordered by the number. Empty for most.
	Changes string
}

// Stack of items. That of an empty slot is Stack{}.
type Stack struct {
	Item
	Count int
}

func (s Stack) IsEmpty() bool { return s.Count <= 0 }

func (s Stack) String() string {
	if s.IsEmpty() {
		return "nothing"
	}
	return fmt.Sprintf("%dx %s", s.Count, s.Name())
}

func (i Item) Name() string { return gamedata.Items[i.ID] }

// ItemNamed is the usual one with the name. It panics when there is none.
func ItemNamed(name string) Item {
	id, ok := gamedata.ItemIDs[name]
	if !ok {
		panic("no item " + name)
	}
	return Item{ID: id}
}

// ---- components

type component struct {
	kind  int
	has   bool // false for one that others with the ID have and this one does not
	value string
}

func join(components []component) string {
	slices.SortStableFunc(components, func(a, b component) int { return a.kind - b.kind })
	w := wire.Write()
	for i, c := range components {
		if i+1 < len(components) && components[i+1].kind == c.kind {
			continue // the last one counts
		}
		w.VarInt(c.kind).Bool(c.has).String(c.value)
	}
	return string(w.Done())
}

func (i Item) changes() (out []component) {
	if i.Changes == "" {
		return nil
	}
	for r := newReader([]byte(i.Changes)); r.Remaining() > 0; {
		out = append(out, component{r.VarInt(), r.Bool(), string(r.Bytes(r.VarInt()))})
	}
	return out
}

// With is the item with another value of a component, as on the wire. For tests above all.
func (i Item) With(name string, value []byte) Item {
	kind := slices.Index(gamedata.Components, name)
	if kind < 0 {
		panic("no component " + name)
	}
	return Item{i.ID, join(append(i.changes(), component{kind, true, string(value)}))}
}

var usualValues = sync.OnceValue(func() []component {
	out := make([]component, len(gamedata.ComponentValues))
	for i, text := range gamedata.ComponentValues {
		data, err := hex.DecodeString(text)
		if err != nil {
			panic(fmt.Sprintf("a component in the data of the game is broken: %v", err))
		}
		r := newReader(data)
		out[i] = component{r.VarInt(), true, string(r.Rest())}
	}
	return out
})

var componentKinds = sync.OnceValue(func() map[string]int {
	out := map[string]int{}
	for kind, name := range gamedata.Components {
		out[name] = kind
	}
	return out
})

func (i Item) value(name string) (string, bool) {
	kind := componentKinds()[name]
	for _, c := range i.changes() {
		if c.kind == kind {
			return c.value, c.has
		}
	}
	for _, index := range gamedata.ItemComponents[i.ID] {
		if c := usualValues()[index]; c.kind == kind {
			return c.value, true
		}
	}
	return "", false
}

func get[T any](i Item, name string, read func(*reader) T) (out T, has bool) {
	value, has := i.value(name)
	if has {
		out = read(newReader([]byte(value)))
	}
	return out, has
}

func number(r *reader) int { return r.VarInt() }

func (i Item) number(name string, otherwise int) int {
	if value, has := get(i, name, number); has {
		return value
	}
	return otherwise
}

func (i Item) MaxStack() int  { return i.number("max_stack_size", 1) }
func (i Item) MaxDamage() int { return i.number("max_damage", 0) } // 0 when it does not wear out
func (i Item) Damage() int    { return i.number("damage", 0) }

// CustomName is what somebody has written on it, empty when nobody has.
func (i Item) CustomName() string {
	name, _ := get(i, "custom_name", func(r *reader) string { return r.Text() })
	return name
}

type Food struct {
	Nutrition  int
	Saturation float64
	IsForFull  bool // can be eaten also by who is not hungry
}

func (i Item) Food() (Food, bool) { return get(i, "food", readFood) }

func readFood(r *reader) Food { return Food{r.VarInt(), r.float(), r.Bool()} }

// Consumable is how somebody eats or drinks the item.
type Consumable struct {
	Seconds  float64
	Effects  []string // names of the effects of a potion that it can have, see gamedata.Effects
	DoesMore bool     // also something else than give effects, for example a teleport
}

func (i Item) Consumable() (Consumable, bool) { return get(i, "consumable", readConsumable) }

func readConsumable(r *reader) (out Consumable) {
	out.Seconds = r.float()
	varInt(r) // animation
	optional(sound)(r)
	boolean(r) // particles
	for count := r.Count(); count > 0 && r.Err() == nil; count-- {
		if kind := r.VarInt(); kind == 0 {
			out.Effects = append(out.Effects, wire.List(r.Reader, func() string {
				name := r.nameOf("effect", gamedata.Effects)
				effectDetails(r)
				return name
			})...)
			r.F32() // probability
		} else {
			out.DoesMore = true
			otherConsumeEffect(r, kind)
		}
	}
	return out
}

func otherConsumeEffect(r *reader, kind int) {
	switch kind {
	case 1:
		readIDs(r) // effects that it takes away
	case 2: // all of them
	case 3:
		all(float32s, boolean)(r) // teleport
	case 4:
		sound(r)
	default:
		r.Fail("unknown effect of an item %d", kind)
	}
}

// IDs are numbers in a registry, or all that have a tag, see Tags.
type IDs struct {
	Tag     string // without "minecraft:", empty when the numbers are given
	Numbers []int
}

// readIDs reads the number of the numbers plus one and them, or 0 and a tag.
func readIDs(r *reader) (out IDs) {
	count := r.VarInt()
	if count == 0 {
		out.Tag = plain(r.String())
		return out
	}
	if count < 0 || count-1 > r.Remaining() {
		r.Fail("set of %d does not fit in %d bytes", count-1, r.Remaining())
	}
	for ; count > 1 && r.Err() == nil; count-- {
		out.Numbers = append(out.Numbers, r.VarInt())
	}
	return out
}

// Tool says how quickly an item breaks blocks. For the speed the first rule counts that has the block and says a speed,
// and the same for whether the block drops something.
type Tool struct {
	Rules []ToolRule
	Speed float64 // with other blocks
}

type ToolRule struct {
	Blocks  IDs
	Speed   *float64
	IsRight *bool
}

func (i Item) Tool() (Tool, bool) { return get(i, "tool", readTool) }

func readTool(r *reader) Tool {
	out := Tool{Rules: wire.List(r.Reader, func() ToolRule {
		return ToolRule{readIDs(r), wire.Optional(r.Reader, r.float), wire.Optional(r.Reader, r.Bool)}
	}), Speed: r.float()}
	varInt(r)  // damage for a block
	boolean(r) // breaks blocks in the creative mode
	return out
}

// Modifier of an attribute, for example a sword of the damage. Those with Operation 0 are added, then those with 1
// multiply the base and those with 2 the total.
type Modifier struct {
	Name      string // without "minecraft:"
	Amount    float64
	Operation int
}

type ItemModifier struct {
	Attribute string // see gamedata.Attributes
	Modifier
}

func (i Item) Modifiers() []ItemModifier {
	out, _ := get(i, "attribute_modifiers", readItemModifiers)
	return out
}

func readItemModifiers(r *reader) []ItemModifier {
	return wire.List(r.Reader, func() ItemModifier {
		out := ItemModifier{r.nameOf("attribute", gamedata.Attributes), readModifier(r)}
		varInt(r) // where it has to be
		oneOf(nothing, nothing, nbt)(r)
		return out
	})
}

func readModifier(r *reader) Modifier { return Modifier{plain(r.String()), r.F64(), r.VarInt()} }

// Inside are the stacks in a shulker box, in the order of the slots.
func (i Item) Inside() []Stack {
	out, _ := get(i, "container", func(r *reader) []Stack {
		return wire.List(r.Reader, func() (out Stack) {
			if r.Bool() {
				out = readTemplate(r)
			}
			return out
		})
	})
	return out
}

// ---- reading

func readStack(r *reader) Stack {
	count := r.VarInt()
	if count <= 0 {
		return Stack{}
	}
	return Stack{readItem(r), count}
}

// readTemplate reads a stack inside of a component; unlike elsewhere the item is before the count.
func readTemplate(r *reader) Stack {
	id, count := readItemID(r), r.VarInt()
	return Stack{Item{id, readChanges(r)}, count}
}

func readItem(r *reader) Item { return Item{readItemID(r), readChanges(r)} }

func readItemID(r *reader) int {
	id := r.VarInt()
	if id < 0 || id >= len(gamedata.Items) {
		r.Fail("unknown item %d", id)
		return 0
	}
	return id
}

func readChanges(r *reader) string {
	added, removed := r.VarInt(), r.VarInt()
	var out []component
	for ; added > 0 && r.Err() == nil; added-- {
		kind := readKind(r)
		out = append(out, component{kind, true, r.raw(func(r *reader) { skipValue(r, kind) })})
	}
	for ; removed > 0 && r.Err() == nil; removed-- {
		out = append(out, component{kind: readKind(r)})
	}
	if out == nil || r.Err() != nil {
		return ""
	}
	return join(out)
}

func readKind(r *reader) int {
	kind := r.VarInt()
	if kind < 0 || kind >= len(components) {
		r.Fail("unknown data component %d", kind)
		return 0
	}
	return kind
}

func skipValue(r *reader, kind int) { r.nested(func() { components[kind](r) }) }

func skipComponent(r *reader) { skipValue(r, readKind(r)) }

func template(r *reader) {
	readItemID(r)
	r.VarInt()
	added, removed := r.VarInt(), r.VarInt()
	for ; added > 0 && r.Err() == nil; added-- {
		skipComponent(r)
	}
	for ; removed > 0 && r.Err() == nil; removed-- {
		readKind(r)
	}
}

func effectDetails(r *reader) {
	all(varInt, varInt, boolean, boolean, boolean)(r)
	if r.Bool() { // the weaker one that comes back after it
		r.nested(func() { effectDetails(r) })
	}
}

var (
	idSet         = drop(readIDs)
	sound         = holder(all(text, optional(float32s)))
	effect        = all(varInt, effectDetails)
	consumeEffect = func(r *reader) {
		if kind := r.VarInt(); kind == 0 {
			all(list(effect), float32s)(r)
		} else {
			otherConsumeEffect(r, kind)
		}
	}
	properties = list(all(text, text, optional(text)))
	profile    = all(either(all(uuid, text, properties), all(optional(text), optional(uuid), properties)),
		optional(text), optional(text), optional(text), optional(boolean))
	kinetic       = optional(all(varInt, float32s, float32s))
	explosion     = all(varInt, list(int32s), list(int32s), boolean, boolean)
	trimMaterial  = holder(all(text, nbt))
	painting      = holder(all(varInt, varInt, text, optional(nbt), optional(nbt)))
	sign          = all(nbt, nbt, nbt, nbt, optional(all(nbt, nbt, nbt, nbt)), varInt, boolean)
	numberOrName  = either(int32s, text)
	floatOrName   = either(float32s, text)
	enchantments  = list(all(varInt, varInt))
	blockPatterns = list(all(optional(idSet),
		optional(list(all(text, either(text, all(optional(text), optional(text)))))),
		optional(nbt), list(skipComponent), list(all(either(varInt, varInt), nbt))))
)

// The values have no length on the wire, so every kind has to be understood to get behind it.
func componentReaders() map[string]skip {
	readers := map[string]skip{
		"custom_data":                nbt,
		"unbreakable":                nothing,
		"use_effects":                all(boolean, boolean, float32s),
		"custom_name":                nbt,
		"minimum_attack_charge":      float32s,
		"item_name":                  nbt,
		"item_model":                 text,
		"lore":                       list(nbt),
		"enchantments":               enchantments,
		"can_place_on":               blockPatterns,
		"can_break":                  blockPatterns,
		"attribute_modifiers":        drop(readItemModifiers),
		"custom_model_data":          all(list(float32s), list(boolean), list(text), list(int32s)),
		"tooltip_display":            all(boolean, boolean, list(varInt)),
		"creative_slot_lock":         nothing,
		"enchantment_glint_override": boolean,
		"intangible_projectile":      nbt,
		"food":                       drop(readFood),
		"consumable":                 drop(readConsumable),
		"use_remainder":              template,
		"use_cooldown":               all(float32s, optional(text)),
		"damage_resistant":           idSet,
		"tool":                       drop(readTool),
		"weapon":                     all(varInt, float32s),
		"attack_range":               all(float32s, float32s, float32s, float32s, float32s, float32s),
		"equippable": all(varInt, optional(sound), optional(text), optional(text), optional(idSet), boolean, boolean,
			boolean, boolean, boolean, optional(sound)),
		"repairable":       idSet,
		"glider":           nothing,
		"tooltip_style":    text,
		"death_protection": list(consumeEffect),
		"blocks_attacks": all(float32s, float32s, list(all(float32s, optional(idSet), float32s, float32s)), float32s,
			float32s, float32s, optional(idSet), optional(sound), optional(sound)),
		"piercing_weapon": all(boolean, boolean, optional(sound), optional(sound)),
		"kinetic_weapon": all(varInt, varInt, kinetic, kinetic, kinetic, float32s, float32s, optional(sound),
			optional(sound)),
		"attack_animation":        all(varInt, varInt),
		"interact_animation":      all(varInt, varInt),
		"dispense_behavior":       nbt,
		"stored_enchantments":     enchantments,
		"dyed_color":              int32s,
		"map_decorations":         nbt,
		"charged_projectiles":     list(template),
		"bundle_contents":         list(template),
		"potion_contents":         all(optional(varInt), optional(int32s), list(effect), optional(text)),
		"potion_duration_scale":   float32s,
		"suspicious_stew_effects": list(all(varInt, varInt)),
		"writable_book_content":   list(all(text, optional(text))),
		"written_book_content": all(text, optional(text), text, varInt, list(all(nbt, optional(nbt))),
			boolean),
		"trim":                     all(trimMaterial, holder(all(text, nbt, boolean))),
		"debug_stick_state":        nbt,
		"entity_data":              all(varInt, nbt),
		"bucket_entity_data":       nbt,
		"block_entity_data":        all(varInt, nbt),
		"instrument":               holder(all(sound, float32s, float32s, varInt, nbt)),
		"provides_trim_material":   trimMaterial,
		"jukebox_playable":         holder(all(sound, nbt, float32s, varInt)),
		"provides_banner_patterns": idSet,
		"recipes":                  nbt,
		"lodestone_tracker":        all(optional(all(text, position)), boolean),
		"firework_explosion":       explosion,
		"fireworks":                all(varInt, list(explosion)),
		"profile":                  profile,
		"note_block_sound":         text,
		"banner_patterns":          list(all(holder(all(text, text)), varInt)),
		"pot_decorations":          all(optional(template), optional(template), optional(template), optional(template)),
		"container":                list(optional(template)),
		"block_state":              list(all(text, text)),
		"bees":                     list(all(varInt, nbt, varInt, varInt)),
		"sulfur_cube_content":      template,
		"lock":                     nbt,
		"container_loot":           nbt,
		"break_sound":              sound,
		"compostable":              numberOrName,
		"cooking_fuel":             all(numberOrName, floatOrName),
		"brewing_fuel":             all(numberOrName, floatOrName),
		"mob_visibility":           all(idSet, float32s),
		"painting/variant":         painting,
		"sign_text_front":          sign,
		"sign_text_back":           sign,
		"waxed":                    nothing,
	}
	for name := range strings.FieldsSeq(`max_stack_size max_damage damage damage_type rarity repair_cost enchantable
		additional_trade_cost block_transformer villager_food dye map_id map_post_processing ominous_bottle_amplifier
		base_color villager/variant wolf/variant wolf/sound_variant wolf/collar fox/variant salmon/size parrot/variant
		tropical_fish/pattern tropical_fish/base_color tropical_fish/pattern_color mooshroom/variant rabbit/variant
		pig/variant pig/sound_variant cow/variant cow/sound_variant chicken/variant chicken/sound_variant
		zombie_nautilus/variant frog/variant horse/variant llama/variant axolotl/variant cat/variant cat/sound_variant
		cat/collar sheep/color shulker/color provides_pottery_pattern cushion/color`) {
		readers[name] = varInt // one number
	}
	return readers
}

var components []skip // by the number on the wire

func init() {
	components = byNumber("components", gamedata.Components, componentReaders())
	entityValues = byNumber("values of entities", gamedata.EntityValueKinds, entityValueReaders())
}

// byNumber fails when the data are of another version of the game than the readers, and says what is different.
func byNumber[T any](what string, names []string, readers map[string]T) []T {
	out := make([]T, len(names))
	var different []string
	for i, name := range names {
		read, ok := readers[name]
		if !ok {
			different = append(different, name)
		}
		out[i] = read
	}
	for name := range readers {
		if !slices.Contains(names, name) {
			different = append(different, name)
		}
	}
	if len(different) > 0 {
		slices.Sort(different)
		panic(fmt.Sprintf("the program and the data of the game differ in %s: %s", what, strings.Join(different, ", ")))
	}
	return out
}
