package bot

import "reflect"

// State is the one value of its type that belongs to the bot. Plugins and skills keep there what they remember. It is
// made when it is first asked for, with all fields empty.
//
//	func placesOf(b *bot.Bot) *places { return bot.State[places](b) }
func State[T any](b *Bot) *T {
	kind := reflect.TypeFor[T]()
	if b.states[kind] == nil {
		if b.states == nil {
			b.states = map[reflect.Type]any{}
		}
		b.states[kind] = new(T)
	}
	return b.states[kind].(*T)
}
