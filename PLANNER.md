# What the planner knows

The planner (`twistedbot/planning.py`) takes a goal apart into things to have and steps, does the first step, and plans
again. The recipes of the game are built in, so only what comes from the world needs a method of its own.
CHECKLIST.md has all mechanics of the game, this has only what the bot plans.

[x] works, [~] built but not yet tried for long on a real server, [ ] to do.

## Goals, the most important one first

A goal gets only what the goals before it do not need.

- [x] hut: 10 planks for a shelter
- [x] tools: a sword and an axe, of whatever there is
- [x] food: enough to fill 24
- [x] bed
- [x] shelter: 20 blocks for a closed room around the bed, which it builds at dusk; without a bed it has a hut
- [~] stone tools: pickaxe, sword, axe
- [~] torches: 16
- [~] stock: food that fills 60, 32 logs, 64 cobblestone
- [~] iron tools: pickaxe, sword, axe
- [~] armor: of iron, or better
- [ ] shield, bucket, shears, bow and arrows
- [ ] cooked food, a field with wheat, animals to breed
- [x] places that it knows, such as home, and the ways between them; it fetches its things after it has died
- [ ] a chest at home for what it does not carry, a mine to come back to
- [ ] a house with light, a door, chests and a furnace, also for the player
- [ ] diamond tools and armor
- [ ] enchanting: lapis, books, a table, experience; anvil and repair
- [ ] Nether, brewing, End
- [ ] something to do when all is there: more of what is used up the fastest

## Steps that get something from the world

- [x] cut trees, for logs
- [x] hunt, for meat and wool
- [x] take its own bed again
- [x] explore, for what it does not see
- [~] dig cobblestone, coal and raw iron, with the pickaxe that is needed
- [x] smelt charcoal and iron
- [ ] mine down to where ores are, instead of only those in sight
- [ ] other ores, sand, clay, gravel for flint
- [ ] cook meat
- [ ] gather plants, seeds, sugar cane; plant and harvest
- [ ] shear, milk, breed, fish, trade, open chests that it finds

## From recipes, without a method

- [x] everything that is crafted by hand or at a table
- [ ] smithing table, stonecutter

## Still beside the planner

- [ ] the night, as a goal that is due at dusk
- [x] a torch beside the player in the evening, where there is no light
- [ ] protecting the player and itself: alarms, which stay faster than a plan; to plan is what comes before, such as
      light, armor and a safe place
- [ ] orders, such as "bring 10 logs", as goals

## How it chooses

- [x] the way that takes the least time, by guesses for each step
- [ ] times from the records of what the bot has done, so that it learns
- [ ] danger and distance as a part of the cost
- [ ] a log of plan, step and result, one line each
