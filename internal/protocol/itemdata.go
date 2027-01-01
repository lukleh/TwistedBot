package protocol

import (
	"math"
	"slices"

	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/wire"
)

// What an item can do and how, from its data components. The function of each says whether the item has it at all.

// Enchantment of an item. Its name is in the registry of the server, see Registries.Name.
type Enchantment struct {
	ID    int // index to the registry enchantment
	Level int // from 1
}

func readEnchantments(r *reader) []Enchantment {
	return wire.List(r.Reader, func() Enchantment { return Enchantment{r.VarInt(), r.VarInt()} })
}

// Enchantments that work.
func (i Item) Enchantments() []Enchantment {
	out, _ := get(i, "enchantments", readEnchantments)
	return out
}

// StoredEnchantments are in a book, for the anvil.
func (i Item) StoredEnchantments() []Enchantment {
	out, _ := get(i, "stored_enchantments", readEnchantments)
	return out
}

// Enchantability is how good enchantments the item can get, 0 for none.
func (i Item) Enchantability() int { return i.number("enchantable", 0) }

// RepairCost is what the anvil adds to its price in levels.
func (i Item) RepairCost() int { return i.number("repair_cost", 0) }

// Has says whether the item has the component at all, for those of which that is what matters, such as
// "jukebox_playable" or "provides_trim_material". It panics when there is no such component.
func (i Item) Has(component string) bool {
	if _, ok := componentKinds()[component]; !ok {
		panic("no component " + component)
	}
	_, has := i.value(component)
	return has
}

// Number of a component that is only a number: an index to a registry or to a list of the game, such as "dye" or
// "sheep/color", or an amount. It panics for the other components.
func (i Item) Number(component string) (int, bool) {
	if !slices.Contains(numberComponents, component) {
		panic("no number in the component " + component)
	}
	return get(i, component, number)
}

func (i Item) IsUnbreakable() bool { return i.Has("unbreakable") }

// IsGlider says whether one can fly with it.
func (i Item) IsGlider() bool { return i.Has("glider") }

// SavesFromDeath like the totem.
func (i Item) SavesFromDeath() bool { return i.Has("death_protection") }

// RepairedBy are the items that repair it on the anvil.
func (i Item) RepairedBy() (IDs, bool) { return get(i, "repairable", readIDs) }

// Resists are the kinds of damage that do nothing to it when it lies on the ground, nor to its durability.
func (i Item) Resists() (IDs, bool) { return get(i, "damage_resistant", readIDs) }

// IsCompostable, IsFuel and IsBrewingFuel: how much they give the server does not say.
func (i Item) IsCompostable() bool { return i.Has("compostable") }
func (i Item) IsFuel() bool        { return i.Has("cooking_fuel") }
func (i Item) IsBrewingFuel() bool { return i.Has("brewing_fuel") }

// VillagerFood is how much a villager gets from it, 0 when it does not eat it.
func (i Item) VillagerFood() int { return i.number("villager_food", 0) }

// Remainder is what stays when the item is used up, such as a bowl.
func (i Item) Remainder() (Stack, bool) { return get(i, "use_remainder", readTemplate) }

// UseCooldown says how long the whole group cannot be used after one use.
type UseCooldown struct {
	Seconds float64
	Group   string // the same as in Cooldown
}

// UseCooldown has the group also for an item without a time of its own: the server can set one for it, like for a shield.
func (i Item) UseCooldown() (UseCooldown, bool) {
	out, has := get(i, "use_cooldown", readUseCooldown)
	if out.Group == "" {
		out.Group = i.Name()
	}
	return out, has
}

func readUseCooldown(r *reader) UseCooldown {
	out := UseCooldown{Seconds: r.float()}
	if group := wire.Optional(r.Reader, r.String); group != nil {
		out.Group = plain(*group)
	}
	return out
}

// Weapon says what a blow costs.
type Weapon struct {
	Wear             int     // of its durability
	DisablesBlocking float64 // seconds for which who is hit cannot use a shield
}

func (i Item) Weapon() (Weapon, bool) { return get(i, "weapon", readWeapon) }

func readWeapon(r *reader) Weapon { return Weapon{r.VarInt(), r.float()} }

// AttackRange in blocks from the eyes, for an item that has another one than the hand.
type AttackRange struct {
	Min, Max                     float64
	MinInCreative, MaxInCreative float64
	Margin                       float64 // the boxes of others are so much bigger
	MobFactor                    float64 // for a mob that holds it
}

func (i Item) AttackRange() (AttackRange, bool) { return get(i, "attack_range", readAttackRange) }

func readAttackRange(r *reader) AttackRange {
	return AttackRange{r.float(), r.float(), r.float(), r.float(), r.float(), r.float()}
}

// MinimumCharge is the part of the full strength without which the item does not attack.
func (i Item) MinimumCharge() float64 {
	out, _ := get(i, "minimum_attack_charge", (*reader).float)
	return out
}

// Wearable says where the item is worn and by whom.
type Wearable struct {
	Slot          string // as in Equipment
	By            *IDs   // kinds of entities, nil for all
	CanDispense   bool
	CanSwap       bool // a use puts it on instead of what is there
	WearsOut      bool // when its bearer is hurt
	ByInteracting bool // a click with it puts it on somebody else
	CanBeSheared  bool
}

func (i Item) Wearable() (Wearable, bool) { return get(i, "equippable", readWearable) }

// wearableSlots have other numbers here than in the packet about equipment.
var wearableSlots = []string{"mainhand", "feet", "legs", "chest", "head", "offhand", "body", "saddle"}

func readWearable(r *reader) (out Wearable) {
	out.Slot = r.nameOf("equipment slot", wearableSlots)
	all(optional(sound), optional(text), optional(text))(r) // how it sounds and looks
	out.By = wire.Optional(r.Reader, func() IDs { return readIDs(r) })
	out.CanDispense, out.CanSwap, out.WearsOut = r.Bool(), r.Bool(), r.Bool()
	out.ByInteracting, out.CanBeSheared = r.Bool(), r.Bool()
	optional(sound)(r)
	return out
}

// Blocking is what a shield does.
type Blocking struct {
	Delay         float64 // seconds until it protects
	CooldownScale float64 // of Weapon.DisablesBlocking
	Reductions    []BlockedDamage
	WearFrom      float64 // damage from which it wears out, by WearBase + WearFactor*damage
	WearBase      float64
	WearFactor    float64
	BypassedBy    *IDs // kinds of damage
}

// BlockedDamage is Base + Factor*damage, but not more than all.
type BlockedDamage struct {
	Angle        float64 // degrees, to both sides of where one looks
	Kinds        *IDs    // of damage, nil for all
	Base, Factor float64
}

func (i Item) Blocking() (Blocking, bool) { return get(i, "blocks_attacks", readBlocking) }

func readBlocking(r *reader) Blocking {
	ids := func() *IDs { return wire.Optional(r.Reader, func() IDs { return readIDs(r) }) }
	out := Blocking{Delay: r.float(), CooldownScale: r.float(), Reductions: wire.List(r.Reader, func() BlockedDamage {
		return BlockedDamage{r.float(), ids(), r.float(), r.float()}
	})}
	out.WearFrom, out.WearBase, out.WearFactor = r.float(), r.float(), r.float()
	out.BypassedBy = ids()
	all(optional(sound), optional(sound))(r)
	return out
}

// Piercing is for Game.Stab: it goes through all in the way.
type Piercing struct{ KnocksBack, Dismounts bool }

func (i Item) Piercing() (Piercing, bool) { return get(i, "piercing_weapon", readPiercing) }

func readPiercing(r *reader) Piercing {
	out := Piercing{r.Bool(), r.Bool()}
	all(optional(sound), optional(sound))(r)
	return out
}

// Charging is the attack of a held spear that is used while its bearer moves.
type Charging struct {
	ContactTicks int // before the same one can be hit again
	DelayTicks   int // from the start of the use
	Dismounts    *ChargeCondition
	KnocksBack   *ChargeCondition
	Hurts        *ChargeCondition
	Forward      float64
	Damage       float64 // times the speed
}

// ChargeCondition: it works up to so many ticks after the delay. The speeds are in blocks per second.
type ChargeCondition struct {
	MostTicks        int
	MinSpeed         float64 // of the bearer
	MinRelativeSpeed float64 // against the one who is hit
}

func (i Item) Charging() (Charging, bool) { return get(i, "kinetic_weapon", readCharging) }

func readCharging(r *reader) Charging {
	condition := func() *ChargeCondition {
		return wire.Optional(r.Reader, func() ChargeCondition { return ChargeCondition{r.VarInt(), r.float(), r.float()} })
	}
	out := Charging{r.VarInt(), r.VarInt(), condition(), condition(), condition(), r.float(), r.float()}
	all(optional(sound), optional(sound))(r)
	return out
}

// Using is what the use does to the movement.
type Using struct {
	CanSprint bool
	Speed     float64 // times the usual one
}

// Using is ok for every item; without its own data it is as usual.
func (i Item) Using() Using {
	if out, has := get(i, "use_effects", readUsing); has {
		return out
	}
	return Using{Speed: 0.2} // [UseEffects.DEFAULT]
}

func readUsing(r *reader) Using {
	out := Using{CanSprint: r.Bool()}
	boolean(r) // whether sculk hears it
	out.Speed = r.float()
	return out
}

type Effect = gamedata.Effect

func readEffect(r *reader) Effect {
	out := Effect{Name: r.nameOf("effect", gamedata.Effects), Strength: r.VarInt(), Duration: r.VarInt()}
	all(boolean, boolean, boolean)(r) // how it is shown
	if r.Bool() {
		r.nested(func() { effectDetails(r) })
	}
	return out
}

// Potion in a bottle, or on an arrow.
type Potion struct {
	Kind    string   // such as "strong_healing" or "water", empty when it has only its own effects or nobody knows it
	Effects []Effect // all, those of the kind first. They last as long as the item says, see DurationScale.
}

func (i Item) Potion() (Potion, bool) {
	out, has := get(i, "potion_contents", readPotion)
	scale := i.DurationScale()
	for n, effect := range out.Effects { // [MobEffectInstance.withScaledDuration]
		if effect.Duration > 0 {
			out.Effects[n].Duration = max(1, int(math.Floor(float64(float32(effect.Duration)*float32(scale)))))
		}
	}
	return out, has
}

// DurationScale is how long the effects of a potion last in this item: shorter on an arrow and in a cloud.
func (i Item) DurationScale() float64 {
	if scale, has := get(i, "potion_duration_scale", (*reader).float); has {
		return scale
	}
	return 1
}

func readPotion(r *reader) (out Potion) {
	if r.Bool() {
		if number := r.VarInt(); number >= 0 && number < len(gamedata.Potions) {
			kind := gamedata.Potions[number]
			out.Kind, out.Effects = kind.Name, slices.Clone(kind.Effects)
		}
	}
	optional(int32s)(r) // colour
	out.Effects = append(out.Effects, wire.List(r.Reader, func() Effect { return readEffect(r) })...)
	optional(text)(r) // name
	return out
}

// StewEffects are those of a suspicious stew. The server tells them, although a player does not see them.
func (i Item) StewEffects() []Effect {
	out, _ := get(i, "suspicious_stew_effects", readStewEffects)
	return out
}

func readStewEffects(r *reader) []Effect {
	return wire.List(r.Reader, func() Effect {
		return Effect{Name: r.nameIfKnown(gamedata.Effects), Duration: r.VarInt()}
	})
}

// OmenStrength is that of the bad omen in an ominous bottle, 0 is the weakest.
func (i Item) OmenStrength() (int, bool) { return get(i, "ominous_bottle_amplifier", number) }

// Kept is an entity or the data of a block that is in an item, or that the item makes.
type Kept struct {
	Kind string         // see gamedata.Entities or gamedata.BlockEntities
	Data map[string]any // see wire.Reader.NBT; nobody changes it
}

func readKept(kinds []string) func(*reader) Kept {
	return func(r *reader) (out Kept) {
		out.Kind = r.nameIfKnown(kinds)
		out.Data, _ = r.NBT().(map[string]any)
		return out
	}
}

var readKeptEntity, readKeptBlock = readKept(gamedata.Entities), readKept(gamedata.BlockEntities)

// MadeEntity is what appears when the item is used, such as a boat.
func (i Item) MadeEntity() (Kept, bool) { return get(i, "entity_data", readKeptEntity) }

// PlacedData are what the block gets when the item is placed.
func (i Item) PlacedData() (Kept, bool) { return get(i, "block_entity_data", readKeptBlock) }

// PlacedState are the properties that the block gets when the item is placed, such as the honey in a hive.
func (i Item) PlacedState() map[string]string {
	out, _ := get(i, "block_state", func(r *reader) map[string]string {
		out := map[string]string{}
		for count := r.Count(); count > 0 && r.Err() == nil; count-- {
			name := r.String()
			out[name] = r.String()
		}
		return out
	})
	return out
}

// InBucket are the data of the animal in a bucket. Its kind is in the name of the item.
func (i Item) InBucket() (map[string]any, bool) {
	return get(i, "bucket_entity_data", func(r *reader) map[string]any {
		out, _ := r.NBT().(map[string]any)
		return out
	})
}

// Bee in a hive that is an item.
type Bee struct {
	Kept
	Ticks    int // since when it is there
	MinTicks int // before it comes out
}

func (i Item) Bees() []Bee {
	out, _ := get(i, "bees", readBees)
	return out
}

func readBees(r *reader) []Bee {
	return wire.List(r.Reader, func() Bee { return Bee{readKeptEntity(r), r.VarInt(), r.VarInt()} })
}

// DamageType of a blow with the item, for one that has another than the hand: an index to the registry damage_type.
func (i Item) DamageType() (int, bool) { return get(i, "damage_type", number) }

// Hiding is how the item on the head hides its bearer.
type Hiding struct {
	From    IDs     // kinds of entities
	Visible float64 // times the distance from which they notice it
}

func (i Item) Hiding() (Hiding, bool) { return get(i, "mob_visibility", readHiding) }

func readHiding(r *reader) Hiding { return Hiding{readIDs(r), r.float()} }

// Instrument of a horn: an index to the registry instrument, -1 when the item describes it itself.
func (i Item) Instrument() (int, bool) { return get(i, "instrument", (*reader).numberOrNone) }

func readTemplates(r *reader) []Stack {
	return wire.List(r.Reader, func() Stack { return readTemplate(r) })
}

// Loaded are the arrows in a crossbow.
func (i Item) Loaded() []Stack {
	out, _ := get(i, "charged_projectiles", readTemplates)
	return out
}

// InBundle are the stacks in a bundle, the last one that was put there is the first.
func (i Item) InBundle() []Stack {
	out, _ := get(i, "bundle_contents", readTemplates)
	return out
}

// Flight is how long a rocket flies, 0 when it is none.
func (i Item) Flight() int {
	out, _ := get(i, "fireworks", number)
	return out
}

// Pages of a book that has not been signed.
func (i Item) Pages() []string {
	out, _ := get(i, "writable_book_content", func(r *reader) []string {
		return wire.List(r.Reader, func() string {
			page := r.String()
			optional(text)(r) // without bad words
			return page
		})
	})
	return out
}

// Book that has been signed.
type Book struct {
	Title, Author string
	Generation    int // 0 for the original, 1 for a copy, 2 for a copy of a copy
	Pages         []string
}

func (i Item) Book() (Book, bool) { return get(i, "written_book_content", readBook) }

func readBook(r *reader) Book {
	out := Book{Title: r.String()}
	optional(text)(r)
	out.Author, out.Generation = r.String(), r.VarInt()
	out.Pages = wire.List(r.Reader, func() string {
		page := r.Text()
		optional(nbt)(r)
		return page
	})
	boolean(r)
	return out
}

// Lodestone is where a compass points. Not ok when it is a usual one or the lodestone is gone.
type Lodestone struct {
	Dimension string
	Cell      geom.Cell
}

func (i Item) Lodestone() (Lodestone, bool) {
	out, _ := get(i, "lodestone_tracker", func(r *reader) *Lodestone {
		return wire.Optional(r.Reader, func() Lodestone { return Lodestone{plain(r.String()), r.Position()} })
	})
	if out == nil {
		return Lodestone{}, false
	}
	return *out, true
}

// Map is the number of a filled map.
func (i Item) Map() (int, bool) { return get(i, "map_id", number) }
