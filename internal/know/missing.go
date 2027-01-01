package know

import (
	"context"
	"slices"
)

// Missing says what the asker would have to learn for this wish: actions of the best plan of the whole game that Can
// refuses, and without which there is no way. Nothing when it can get there with what it can do now, though that may take longer. Not ok when nobody
// can fulfil the wish.
func Missing(ctx context.Context, now *Now, wish []Need) (actions []Action, ok bool) {
	if now == nil || now.Can == nil {
		_, cannot := Find(ctx, now, wish)
		return nil, len(cannot) == 0
	}
	if Quick(now, wish) != nil {
		return nil, true
	}
	anybody := *now
	anybody.Can = nil
	plan, cannot := Find(ctx, &anybody, wish)
	if len(cannot) > 0 {
		return nil, false
	}
	for _, s := range plan.Steps {
		if !now.Can(s.Way) {
			actions = append(actions, s.Way.Action)
		}
	}
	slices.Sort(actions)
	actions = slices.Compact(actions)
	for _, a := range slices.Clone(actions) { // the best plan can take one that is only a little quicker
		others := slices.DeleteFunc(slices.Clone(actions), func(other Action) bool { return other == a })
		with := *now
		with.Can = func(w *Way) bool { return now.Can(w) || slices.Contains(others, w.Action) }
		if Quick(&with, wish) != nil {
			actions = others
		}
	}
	return actions, true
}
