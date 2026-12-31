# The bot in Go

The bot moves from Python (`twistedbot/`) to Go (`internal/`, `cmd/`). The Python one stays as the reference until the Go one does at least as well in live runs, then it goes. This file goes with it.

## What is kept and what is not

Kept is the behaviour that was proven: the recordings of the official server, its physics digit for digit, the steps between cells, the scenes from live runs. The code is not translated line by line. For each part first ask what it is for, and whether Go needs it:

- What only divides work among ticks goes. A search runs on a thread of its own.
- What only makes Python faster goes, unless it is still needed by the numbers.
- Tests of a behaviour come along, as a behaviour. Tests of Python, asyncio or an internal helper go. What can go wrong only in Go gets new ones: races, a frozen world, the order of a map, rounding, a goroutine that never ends.

## Threads

- One goroutine has the world: the tick. Only it changes or reads `grid.Grid`, entities, inventory and the body.
- A connection has its own goroutines. They decode the packets and hand over finished values. The tick applies them.
- A search gets a `*grid.View` from `Freeze` and a `context.Context`. It gives back a result and touches nothing else.
- A skill is a coroutine in the tick (`iter.Pull`). Nothing runs between two ticks.
- `go test -race ./...` has to pass.

## Skills and plugins

- An order is made by a function with typed arguments, such as `Bring("logs", 10)`. There is no table of skills by name.
- A skill that cannot go on calls `routine.Fail`, and who can do something about it uses `routine.Try`. See the comment of `routine`.
- What takes long runs beside the skill: `routine.Compute` starts it, `Ready` asks, `Result` waits. The bot can walk the first part of a way meanwhile.
- `defer j.Doing("...")()` says what the bot is at. The log shows it when the bot stands still.
- A plugin is a function that gets the bot and registers commands, needs, alarms and handlers of events. There are no global tables, so each test has its own bot.
- A bug in a skill, an alarm or a plugin is written to the log with its place, and the bot goes on.

## Rules

- `x*y + z` may be rounded once instead of twice, on some processors. In the physics write `float64(x*y) + z`.
- The order of a map is random. Whatever the bot does next must not depend on it: sort, or keep a slice.
- `geom.Cell` is a block, `geom.Vec` a point, `geom.Box` a body or a shape. All are values, no pointers.
- No dependencies but the standard library.
- Comments and names in plain English, a comment says why. Line length about 120. `gofmt` and `go vet` are clean.
- Errors of the world, such as "no path", are values. A panic is a bug, but for `routine.Fail` in skills.
- Methods of the official server that the code follows stand in brackets in the comment, as in Python.

## Layers

| Package | What |
|---|---|
| `geom`, `gamedata`, `blocks`, `wire`, `grid` | points, facts of the version, states, primitive types, the blocks around |
| `protocol` | packets, components, the connection |
| `physics` | the body, one tick at a time |
| `routine`, `logbook` | a skill as a coroutine, the log |
| `path` | steps between cells and the search for a way |
| `bot` | the world, the tick, jobs, needs, alarms, the chat, plugins |
| `plan` | the planner: goals taken apart into steps, which knows only the recipes |
| `skills` | what the bot can do, its goals and the methods to reach them |

A package uses only those above it in this table.
