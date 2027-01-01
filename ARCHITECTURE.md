# How the bot decides

The goal is a bot that lives in the world on its own and helps the player, not one that waits for orders. A planner is its core: the bot has goals, knows actions, and works out which action comes next. This describes where the code is going. The last part says what is there already.

This holds for the bot in Go too. Its packages and rules are in GO.md.

## Layers

Each layer uses only those below it.

| | Layer | Answers | Example |
|---|---|---|---|
| 6 | Advice | which wish could come next? | "a farm would be good now" |
| 5 | Goals | what matters most now? | survive, protect the player, orders, own wishes |
| 4 | Planner | which steps lead there? | an axe needs sticks, those need planks |
| 3 | Actions | how is one step done? | cut 6 logs, craft an axe, sleep |
| 2 | Body | how does it move and use its hands? | a way over the hill, digging a block |
| 1 | World | what is there, as far as the bot knows? | blocks, mobs, inventory, time |

Beside them are the **reflexes**. They do not plan. They look at the world in every tick and interrupt whatever runs: out of the lava, away from the creeper. After that the bot plans again from where it is.

## Goals

There is one list, always in this order:

1. survive: food, a safe night, tools
2. protect the player
3. orders, such as `bring 10 logs`
4. own wishes, such as a better pickaxe

The planner goes through it from the top. What a goal needs is put aside, so an order never uses up the wood for the hut. An order is a goal like the others: the bot can eat first and still knows what it was asked for.

## Planner

A goal is taken apart by **methods**, as in a hierarchical task network. "A safe night" has two: a bed, or a hut. For items it searches backwards through the recipes and takes the cheapest way, as in goal-oriented action planning.

- **Only the first step is done**, then it plans again. So a plan may guess, and a pickaxe that breaks or a night that falls needs no code for repairing a plan.
- **What the bot does not know is not "none".** When it sees no sheep, it can look for some, at the price of the way.
- **Of use is only what brought what it was for.** Otherwise the step is put off for a while, and another way or another goal gets its turn.
- **The search has a limit** and runs in small parts between the ticks.

## Actions

An action does one thing, and says about itself:

- what it needs and whether that is used up
- what the bot has or knows after it
- how long it takes, first a guess, later measured

It checks with the server that it has worked, ends with a reason when it has not, and can be interrupted in every tick. **It does not decide what comes after it.** When an action starts to choose between ways, those are methods.

An example is a tree below a ledge. "Can I get back from there?" is a question to the body. "Take another way", "build steps" and "take another tree" are actions of their own, and the planner chooses.

## One geometry, one search

The world is geometry: a block is its shape and its effects. There is one search for a way, and all that the body can do is a step in it: to walk, jump, fall, climb and swim, and also to dig what is in the way and to place a block where one is missing. So a treetop, a pit and a closed cave are one question and have no code of their own.

What the bot may change is a rule beside the search, because no shape tells who has made a block. The search returns the cells and what to dig before which step. Before each block the body looks whether the rest of the way is still possible, and when it is not, it searches again. The parts that are still to come are in PLANNER.md.

## Where something belongs

- It must happen within a tick or the bot is hurt: a reflex.
- It is one thing that the body does, and a player would call it one: an action.
- It is a choice, an order of steps or a recipe: a method.
- It says what is worth having: a goal.

## Plugins

A plugin can add each of these with a decorator, and does not change the core: a goal, a method for one that is there, an action, a reflex, a command in the chat. When a method of a plugin fails with an error, the planner leaves it out and goes on.

## Learning and models

- Every step is recorded: for which goal, what was expected, what came, how long it took.
- The times and the chance of success replace the guesses in the prices. The rules stay the same, the choices get better.
- A model, small or large, may suggest wishes and their order. It is asked outside of the tick, the bot never waits for it, and it has no say in survival or reflexes.

## Tests

Each layer is tested without those above it.

| Layer | How |
|---|---|
| World, body | recordings of the official server, comparison with its physics, random ground |
| Actions | on the official server, each one alone |
| Methods, planner | without a server, in milliseconds: with the real recipes and random inventories, each planned step has to be possible and each goal reached |
| Goals, reflexes | without a server: what interrupts what, and what goes first |
| All of it | days alone in new worlds on the official server |

## Why did it do that

The bot decides, and beside it writes down why, into the debug log (`logbook.Debug`, one record per line, see cmd/debuglog). The reason has to come from the rule that decides, not from a second one beside it: `path.Space.WhyNot` is what the search asks, `judge` is what makes a mob a danger, and `soil.toDig` says which rule forbids to dig and because of which block. What waits longer than a moment says what for with `WaitingFor` or `WaitAfter`. A new rule gets a reason of its own there. When something ends badly, `Bot.Scene` keeps the blocks around, and that becomes the unit test.

Without the debug log a record is nil and costs nothing. What takes longer than a few microseconds is made in `logbook.DebugLater`, which does not run in the tick and so must not read the world.

## What is there, and what comes next

There are the world, the body, the reflexes (`@alarm` in jobs.py, and `@need`, which acts only between two parts of an action), and most actions for wood, stone, meat, crafting, smelting, sleeping and a hut (`@skill`). Orders run directly as skills, and some skills are still a whole plan in code, such as `bring`.

1. `live`: the bot lives alone, with a list of goals that is written in code.
2. The planner makes the steps for the hut and the tools.
3. Food, the bed and the night are planned too. Then the list in code goes.
4. Every step is recorded.
5. Orders and protecting the player become goals in the one list, and `live` is what the bot always does.
6. Needs and effects stand at the action and not at the method that uses it.
7. Stone and iron tools, and one after the other the rest of CHECKLIST.md, each as an action with its methods.
8. Prices from the records, then advice.
