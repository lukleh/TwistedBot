# What the planner knows

The planner (`internal/plan`, with the goals in `internal/skills/goals.go`) takes a goal apart into things to have and
steps, does the first step, and plans again. The recipes of the game are built in, so only what comes from the world needs
a method of its own.
CHECKLIST.md has all mechanics of the game, this has only what the bot plans.

[x] works, [~] built but not yet tried for long on a real server, [ ] to do.

## Goals, the most important one first

A goal gets only what the goals before it do not need.

- [~] hunger: when what it carries and what is in its stomach fill less than 18, it gets food before all else
- [x] pickaxe: of whatever there is, before the planks of the hut. With it the bot gets on with stone where there are no more
  trees, and works under the ground at night
- [x] hut: 10 planks for a shelter, or 10 stones
- [x] bed, now only when it sees sheep for it. To look for sheep comes after the house. String makes wool too, when it has some
- [x] tools: a sword and an axe, of whatever there is
- [x] food: enough to fill 24
- [x] shelter: 20 blocks for a closed room around the bed, which it builds at dusk; without a bed it has a hut
- [~] stone tools: pickaxe, sword, axe
- [~] torches: 16
- [~] stock: food that fills 60, 32 logs, 64 cobblestone. It fills up logs or stone when half of them are gone
- [~] iron tools: pickaxe, sword, axe
- [~] armor: of iron, or better, and it wears the best that it has
- [x] shield, right after the iron pickaxe; a new one when it breaks
- [x] bow, right after the shield, when it has the string for it. It does not hunt spiders for that
- [~] arrows: 16 when it has a bow and fewer than 8 are left, after the armor. From flint, sticks and feathers; it also
      picks up its own ones and those that a skeleton drops, when they lie within 8 blocks after a fight
- [~] bucket, after the armor, when there is no place for a field without one. It fills it on the way to the field
- [ ] shears
- [~] cooked food: cooking is one more way to it, compared by time with hunting
- [~] a field with wheat (`internal/skills/growing.go`): near its home, by water or with a bucket. It goes on with other
      work, takes what is ripe when it is around anyway, plants again, bakes bread and puts what is too much into its
      chest. It hunts for its stock only what the field does not give soon. It does not come home for any of it, unless it
      is hungry and that is the nearest food
- [~] the first seeds come from grass that is worth the way: on average up to 400 ticks for each of the first 4, without which
      there is no field, and 200 for up to 6 more. The harvest gives the rest. Why it makes no field is once in the log
- [~] trees near its home (`internal/skills/grove.go`): it takes the saplings that lie within 8 blocks of way where it cuts, and
      plants them when it is around its home, until 12 trees stand there. What has grown it cuts like any other tree. No
      propagules, and it does not get saplings back out of its chest
- [ ] animals to breed
- [x] places that it knows, such as home, and the ways between them; it fetches its things after it has died
- [x] it leaves out what is under the ground where it has died there: for a day after the first death, twice as long after each
  further one. Its things it fetches once, its home it never gives up, and ways are only more expensive there (perils.go)
- [ ] a chest at home for what it does not carry, a mine to come back to
- [~] home: a house that stays, with a door, light, a table and a furnace. It sleeps and makes things there. It does not
      wait for a bed: the place for that stays free, and the bed comes in when the bot has one and is at home
- [ ] a chest in it
- [~] diamond tools and armor, when it has all of iron: pickaxe, sword, boots, chestplate, helmet, leggings. It takes iron for
      another pickaxe with it, makes each thing where it is as soon as it has the diamonds, and wears it
- [ ] enchanting: lapis, books, a table, experience; anvil and repair
- [ ] Nether, brewing, End
- [~] more stock, without an end (`internal/skills/stocks.go`): a little of each thing, then twice as much of each, and so on.
      So it works for what it has the least of. What is in its chests counts, also in those far away. It has wood, stone,
      coal, iron, ingots, meat, cooked food, torches, shields, spare tools and armor of iron, and a chest to take along.
      Another thing, such as gold or wheat, is one line there. What is made is never ahead of what it is made of. What it
      does not get here it leaves out, until the rest is three doublings ahead. Then it goes to look for it, with the price
      of a search, so after each one in vain it works longer with what there is. A weak bot adds the danger to that price and
      goes later. It goes home before it is so far away that
      it would live without one. At night it goes on with what can be done inside
- [ ] the night in its house: when nothing is left to make there it sleeps, also when somebody else is awake and the night
      does not go by. It goes to its mine only in the evening, and when that is near. Without one near it could dig one

## Steps that get something from the world

- [x] cut trees, for logs
- [x] hunt, for meat and wool
- [x] take its own bed again
- [x] explore, for what it does not see: animals, sheep, and trees, stone or room for a table when there are none here
- [~] dig cobblestone, coal and raw iron, with the pickaxe that is needed
- [x] smelt charcoal and iron
- [~] it leaves the furnace alone meanwhile and does something else near it (`internal/skills/underway.go`)
- [~] what it has placed stays, and it uses it again when the way is shorter than what a new one costs
      (`internal/skills/workshop.go`). It takes along only what is worth more than the time for that: a table where it has
      found no trees. `worthOf` is the one place for this worth. Only what it has placed for its own work, after
      it has emptied it, and nothing of its house or that somebody has told it to place. It fills some furnaces with all its
      raw iron, and a plan waits only for the pieces that it needs
- [ ] use a table or a furnace that it finds, such as in a village: it cannot tell them from those of a player
- [ ] it goes home to its table and furnace from up to 64 blocks, also where a new one would cost less than the way
- [x] mine down to where ores are, instead of only those in sight
- [~] dig gravel for flint, hunt chickens for feathers
- [ ] other ores, sand, clay
- [~] cook what fills more then (`internal/skills/cooking.go`): only in a furnace that is there, and a part at a time, so that
      it can eat and get well meanwhile. Iron gets another furnace then, when the bot has the stone. Smokers and
      campfires are not used yet
- [ ] fetch food that it has left in a furnace more than 64 blocks away when it is hungry and sees no animals
- [ ] with an empty stomach hunt the animal in sight, and not wait for the meat in the furnace
- [ ] the bot does not go to new land while something is in the furnace, so it waits up to 80 s for meat
      and 160 s for iron when there is nothing to do near
- [~] gather plants, seeds, sugar cane; plant and harvest: wheat from the grass to the bread
- [ ] shear, milk, breed, fish, trade, open chests that it finds

## From recipes, without a method

- [x] everything that is crafted by hand or at a table
- [ ] smithing table, stonecutter

## Still beside the planner

- [x] what to do at night: what is under the open sky costs the time until the morning too and is left for the day. The rest
      goes on, under the ground, at home or in a hut, and the bot sleeps when nothing of it is left. In bed it asks again
      now and then. Who comes in from outside and has not slept for two days lies down first, because of the
      phantoms. Who is in its mine all the time needs no sleep: they come only under the open sky
- [ ] the way under a roof before the night, as a goal that is due at dusk
- [x] a torch beside the player in the evening, where there is no light
- [ ] protecting the player and itself: alarms, which stay faster than a plan; to plan is what comes before, such as
      light, armor and a safe place
- [ ] orders, such as "bring 10 logs", as goals

## All that there is in the game

`internal/know` has every item, block, mob, effect, enchantment and place, and the ways to them, see KNOWLEDGE.md. It finds a
plan over all of that, for whoever decides.

- [x] nothing is missing: for everything there is a chain from empty hands, or a reason why there is none in survival
- [x] what the bot has code for, and which action would open the most items next (`internal/skills/abilities.go`)
- [x] in tests it is asked beside the methods here, and gets to the same goals with steps that the bot can do
- [x] which pickaxe a block needs, what a furnace makes and what burns come from `know` and not from tables of the bot
- [ ] the methods for stone, coal, iron, wood, earth, wool and food go away, and `know` says how
- [ ] what the bot has seen goes into the question, so that iron in view beats iron to look for
- [x] how deep something lies, in which land, in which light a mob comes and what waits at a place is told with the way.
      Whoever decides has to look at it: only the danger is in the price
- [ ] times from the logbook in place of guesses
- [ ] danger on the way to a far land. Only that of the place, of a fight and of looking under the ground is counted
- [ ] some of one wood and some of another count together for one need

## How it chooses

- [x] the way that takes the least time, by guesses for each step
- [~] what it first has to look for waits, see below
- [ ] times from the records of what the bot has done, so that it learns
- [~] danger as a price (`internal/skills/danger.go`): a way to ore in caves or deep down costs the more the weaker the bot is,
      by its health, food, armor and weapon, and nothing when it is well equipped. Before such a step the bot first gets what
      makes it safer, when that saves more than it takes: armor of the iron that it has, a sword, or food. Meanwhile it does
      what is safe. It takes nothing for that from a goal before it which is safe too: three ingots are for the first iron
      pickaxe, and not for a sword. What goes before it and is quicker comes first too: a shield of the first ingot of a full
      furnace does not wait for the chestplate. With nothing of that it goes, with the same plan as without danger: to wait
      makes nothing safer. Ore under the open sky near it has no such price. That of the night on the ground is the time until the morning
- [~] a step is left at a safe place when the bot is hurt without food to get well, or much weaker than when it began, also a
      step of the night
- [ ] distance as a part of the cost
- [ ] the danger of the one place to which a step leads, such as light and depth. Now it is the same for all ore
- [ ] a log of plan, step and result, one line each

### What is not here waits

In the first ten minutes a player cuts trees, makes tools of wood and stone, and digs coal. He takes the sheep and cows that he
meets, and goes to look for a bed while it is still day. He does not walk through the country without a pickaxe because he has
seen no sheep. Eight bots did: of 308 minutes awake 159 went for meat and wool, and three of them had no pickaxe for 49 minutes and more.

- [~] a step for which there is nothing here has a price for the search beside its own time. For animals and wool the bot sees
      that before it goes; for trees, stone, ore and room for a table it knows it after it has tried
- [~] while a goal waits for a search, the planner goes on with the next ones: with each of which it can do what can be done here
      in less time than the price. So tools of stone and torches come before the first look for sheep, and iron for armor does not
- [~] the price is 3600 ticks for a thing and 600 for room. It falls with the time from the first wish on, or many short things
      would put the search off for ever
- [~] a search is 8 legs of a way, about 35 blocks each, because one alone finds little. Between them comes only what takes a
      moment. After each search in vain the price is twice as high, up to 28800, so each side gets its turn
- [~] a leg that did not work is one in vain. The next one goes to another side; without it the bot would begin long work, also
      while it starves
- [~] goals without an end, such as more stock, do not count, or it would never go. In the evening and at night they do, and it
      goes to look only when nothing else can be done
- [~] one way is for all that is missing, because it sees all of it on the way
- [~] what comes into sight has no such price any more, so its goal is in its old order again with the next step. Of white sheep
      it takes also one or two, and looks for the rest later
- [~] a reserve that is not full waits like the rest. Hunger does not: its search costs 60 ticks, so only what takes a moment
      comes before it. That doubles too, so where there are no animals at all the bot still gets its tools. For hunger it also
      goes away from a furnace that works, which goes on when it comes back
- [ ] a step in hand is not broken off when a sheep comes into sight, nor is a way that it explores
- [ ] the price is a guess. It could come from how long it took before, and be lower where there is grass

## Ways: a graph over the search

The search for a way looks at single cells, so a long way takes seconds, and that there is none takes longest of all.

- [x] each section of 16 x 16 x 16 blocks is divided into areas in which the bot can walk everywhere. A cave and the
      ground above it are two areas
- [x] areas that touch are linked, to all six sides. A drop is a link in one direction only
- [ ] a long way is first a way through the areas, then a search over cells for the next stretch, while the bot walks
- [x] "there is no way" is an answer of the graph, for everything that is loaded
- [x] when a block changes, its section is forgotten, and divided again only when a search comes there
- [ ] the ways that the bot has walked stay in the graph when the chunks are gone
- [ ] a mesh in pieces, one for each 16x16x16 blocks. A piece has the places where the bot can stand, joined to
      areas in which it can get from each place to each other, and the ways out to the neighbours with their price.
      One-way steps, such as a fall of three blocks, are one-way links
- [ ] a piece is made on another thread when the bot has seen its blocks, and made again only when a block in it or at its
      border changes, or more of it is seen. Then its links to the neighbours are made again too
- [ ] the mesh grows from where the bot stands: over the exits of the pieces it has, into the next one, and there only the
      areas that those exits lead to. A cave deep below, with no way in, costs nothing until something opens it
- [ ] what is seen but not joined to the mesh, such as the other side of a ravine, is known as "seen, no way yet". It is
      joined when a bridge, a stair or a dug block makes a link, or when the bot gets there another way
- [ ] a piece depends on nothing but its blocks and those just outside its border. After a change it is thrown away and made
      again when it is needed, never repaired
- [ ] whether the bot can get to an area is not stored. It is worked out over the links when somebody asks. So nothing has
      to be deleted when a wall cuts a part off, and nothing found again when the wall is gone
- [ ] the test comes first: thousands of random changes in small worlds and in recorded ones (blocks placed and dug, doors,
      water, chunks gone and back). After each, the mesh has to be the same as one made from nothing, and has to say
      "there is a way" exactly where the exact search finds one
- [ ] when the chunk is unloaded, the piece stays, marked as "as it was then". So a way can lead through land that is not
      loaded. It is checked when the chunk comes back. How many to keep is a limit; saving to a file only if it pays
- [ ] a search goes over the areas first and then finds the exact steps, a piece at a time while the bot walks. The exact
      search stays the judge, with its prices for doors, danger and the way back; the mesh only says where to look
- [ ] "no way" comes from the mesh without a search. For ore, trees and animals too: only those in an area that the bot can get to
- [ ] an area with an edge to unseen blocks is a place to explore
- [ ] measured with the recorded searches and the natural rounds: the same ways, or at most a few percent longer, and less
      time for the long and the failing ones. Without that gain it does not go in

## While something is under way

A step ends when its result is there, so the bot stands at the furnace until everything is smelted. Much in the game goes on without it: smelting, crops, young animals, saplings, leaves that decay after a tree is cut.

- [ ] a step can start something and end. What will come of it, where and when, is kept, also over a restart
- [ ] the planner counts on it: it does not start the same again, and plans what needs it for later
- [ ] fetching it is a step of its own, worth it when the bot needs it or comes near anyway. Time to wait has a price like all other time, so it waits only when nothing else is worth doing, or for a few seconds
- [~] it does not leave for its work when something is ready sooner than it would be back. What it can do right there goes first
- [ ] most of it goes on only while the bot is near enough for the server to keep that part of the world running. So for the wait it chooses work nearby
- [ ] what it left can be gone, taken by somebody or not ready: then it plans again
- [~] a night without a bed is such a wait too: closed in, it crafts by hand. When it could do more under the ground it digs
      down through the floor of its hut (`internal/skills/cellar.go`), and takes the hut along in the morning. It looks
      beside it what is below, and stays in the hut where it would not get out again, such as under sand. It
      takes a place for the hut from which it can dig down, not one beside its house. From a room with its bed or from its
      house it does not dig. When its house has no bed it goes out for that, also in the dark, when there is nothing left to
      do inside and it has the blocks for a hut. Without them it is in the house, safe but with less to do
- [ ] when all goals that are left were just refused, it does not wait to try them again: there is always something that can
  be done, such as more stock, a better home or a look at new land. It stood at a mountain with "no way to helmet now"
- [ ] standing and waiting is counted in `tools/evaluate/logs.py` apart from standing while it searches

## One geometry, one search

No more routines for single places, such as a treetop, a pit, a cave or a shaft.

A block is its shape and its effects: slippery, sticky, climbable, fluid, harmful, falls, and how long it takes to dig. No rule
about ways asks for the name of a block, only for these.

- [ ] one list of moves for every search: walk, jump, fall, climb, swim, and with them dig a block or place one. Each has what it
      needs, what it changes, and a price in ticks. Health lost in a fall is a price too
- [ ] a move is good when the exact physics gets there. What the search allows by a quick rule is held against the physics in
      random worlds from all blocks, in both directions: steps that do not arrive, and steps that it does not know
- [ ] getting out of a tree, a pit and a cave, stairs to ore, and the way out of a night room are then the same question with other
      goals. The searches in `tunnel.go` and `shutin.go` go away, as that in `leaves.go` has
- [ ] what the bot may dig or place is a rule of its own beside the moves: nothing that a player has built, nothing that lets water or lava in
- [ ] a live problem is first a world for the general test. Only when the model of the world is right and the bot still fails is it
      something else

How a search digs and places (`internal/path/change.go`):

- `path.Query` can have `Hands`: how many ticks each block takes, infinite when the bot must not touch it, and how much a fall may
  hurt. They are a rule from outside, the search knows no names of blocks. Without them it is the search as before.
- A step for which something has to go is a step like the others. The blocks are taken out of the world and the usual rules say
  whether the bot can go there, and back when it has to come back. What the way has dug before counts too.
- The world after a way is another one for each way. The search keeps the best way to each cell, with what that one has dug. So each
  way that it returns is right, but it can miss one, and "nothing found" is never "there is no way".
- A block is placed under the feet, from the ground in a jump or from water, or it is the floor of a cell beside: a bridge, or a
  step up. It needs a side to click on, and only so many are placed as the bot carries. For those beside, the bot has to stand on dry
  ground.
- In water it digs too, five times slower with the eyes under water and five times slower without ground. The breath that it has is
  a limit of the way like the blocks: with less than two seconds left it may not go on. It sinks slowly, 40 ticks for a block.
- How much room a step needs follows from the height of the floor on both sides, so mud and slabs are no cases of their own.
- The hand hits the outline of a block, also of what stops nobody, such as grass or a vine. The search looks from the eyes as the
  walker does (`grid.View.Aim`), and what is before a block goes first and has its price.
- Where a block with water in it or beside it goes, there is water then.
- What the bot has not seen counts as stone. It lets itself fall only onto ground that it has seen.
- The goal `Out` is any place from which it can walk far. To look in the right direction it guesses what the way through the rock
  or over a gap costs to the nearest such place that it knows. In the place where it is caught it does not guess, there it can walk
  to where the work is least. When it knows none around, it looks above, up to the top of the world. When there is nothing either,
  such as after a new start in a cave, it goes eight blocks up and searches again from there.
- Out is only where it can breathe. From under water it can often swim to more places than from any of them, and would dive again
  and again.
- Caught is who cannot get to the goal and whose search has looked at everything that it can walk to, however much that is. Then it
  works its way to where it can walk to more than now (`Trip.Go`, `getOutOf`). A step that it could not take it does not try again
  as long as it is caught.
- Placing is allowed only while the bot lives alone, with stone and earth, and never beside something that is not there by nature
  (`skills/laying.go`). What it has placed itself it knows, and may use and dig.
- To dig where somebody has built right beside costs a lot, so the bot goes around a house and deeper under the wall of a yard. Its
  own home it never digs under. A wall of plain stone or earth looks like nature, so it goes through that.
- At night it does not begin a way out over the open ground for its work, only for a need.
- The result says which blocks go before which step. The walker (`Trip.walkAndWork`) goes over the whole rest of the way with
  `path.Check` before it breaks anything and after each block, and searches again when the world is not as it was thought.

Known limits of this part:

- It does not get out of a place where it is stuck in a cobweb, and not from inside of a scaffolding or from a ladder without a
  floor.
- Sand, gravel, ore and cobblestone that it has not placed itself stay closed, until the rule for what may be dug has effects and not names.
- A house of nothing but natural blocks is not recognised as one.
- Under a wide lake or a layer that it cannot dig, and that it has not seen, it goes on digging for a long time.
- What it has not seen counts as whole blocks. When it is mud, the way ends one step later and it looks for a new one, so
  it needs some more steps. When it knows no land around and none above, it only knows that it has to go up.
- It does not foresee that water flows on through what it has opened.
- In water its feet are hardly over the block that it places. About one time in ten the block comes when it has sunk again, and
  the server lifts it. A player's game shows the block at once, the bot waits for the server.
- From hidden ground it can end in a place that is no better, with its blocks used up, and wait there.

- [x] first part: digging, and out of a tree, a pit and a cave
- [ ] second: the rule for what may be dug in one place, `skills/changing.go`, with the walls of a room for the night. A block
      `Falls` as an effect instead of three lists of names
- [ ] third: ore and stairs down, with goals inside rock and a guess for the way through rock to them. `tunnel.go` goes away
- [x] fourth: placing blocks, recorded on the real server with `tools/placing_reference`: out of pits, water and caves
- [ ] placing and digging on the usual ways, when the bot is not caught: a bridge that saves a long way around
- [ ] the constants of `path` in ticks

First measurement, 31 December: 378,762 steps in 7,659 random worlds, walked with the physics. 527 do not arrive (0.14 %), most of
them diagonals beside thin things such as panes and bars. Of 69,920 straight steps that the search refuses, the physics makes 6,336
(9 %); some of those are refused on purpose, because they touch something harmful. Closed doors, and starts in water or on a
ladder, were not a part of it.

## The price of digging and building

The search takes the world as it is. To reach ore it asks for one block after another whether there is a way, and only then digs stairs somewhere. It cannot see that three blocks of a bridge are better than eighty steps around.

- [x] one price for the work: ticks, for a block to dig with the tool that the bot has, and for one to place and to get again
- [ ] the search from cell to cell can dig and place, and says which blocks. It goes over the areas in the same way: a wall between two areas has a price too
- [ ] what cannot be undone or is worth something costs more: what a player has built never, its own house never, the only way back never
- [ ] what it has placed on its way it takes with it only when it needs it. A bridge or stairs that it will use again stay, and are known as ways
- [ ] it checks before each block that there is still a way back, by the same search
- [ ] `cmd/evaluate-search` gets ways that need digging or a bridge, with the best price

Cases from runs that this has to solve, and that get no patch of their own:

- iron in sight, 45 to 54 cells beside it, no way to any: 5 to 18 seconds for each group, 89 seconds of standing (the bot on a player's server)
- coal everywhere in a mountain: 108 seconds of choosing among blocks that it cannot get to
- its own stairs, closed at the top by its night room: the way out was a routine of its own
- "there is no room for my crafting table" in a tunnel one block wide: a niche costs two blocks
- ore that it cannot come back from, tried again some minutes later: what was refused is forgotten with each new step
- raw iron that has fallen one lower into the hole of the dug ore: no way to it, though one block dug beside it would do. Six times
  in half an hour on a player's server, and it walked 60 seconds to a place where it had given up the same iron before
- standing at 40 cells beside iron without a way to any, twice in a row, 26 and 37 seconds, and then 24 more

## Mining, and home before dark

Hours of the bot on a player's server went into one mountain with little iron.

- [x] an ore that it does not see it looks for with level tunnels, `levels.go`, where that ore is common, `oredepth.go`. The
      planner knows that as a step of its own, "look under the ground for". It is done under the ground, so also at night
- [x] the price of that step is the ticks until the bot is at a good height, and for each block of ore the steps until a wall
      shows one, by the height, times the ticks of a step with its tools. Tunnels near there that gave less make it dearer
- [x] rock that it has seen from a tunnel counts as searched. A new level tunnel starts where most of the rock is still unseen,
      and 4 blocks or more beside old ones. It goes on with the same tunnel until the rock lets it go no
      farther. Both hold after a restart
- [ ] a mine that has ended is used up with all ends of the same tunnels, and stays so. No new stairs run into old ones
- [ ] after it has given up, the next try is somewhere else, far enough, and farther each time
- [ ] remembered iron without a known way costs more after each failure
- [ ] the time to be home, dusk without the way home, is a deadline that each search and each step gets
- [x] stairs and tunnels go on over a hole: the bot lays the floor, `whyNotLay` in `tunnel.go`. At most 4 blocks wide, because on
      a bridge nothing is beside it, never over lava or beside water, and only while it lives alone
- [x] ore in the floor and under its own stairs: the bot digs it from the edge, jumps in for what falls, and puts a block where
  the ore was (`skills/hole.go`). What one more of the ore is worth is in `worthOf`, in ticks; a planner that weighs gain
  against time puts its own number there
- [x] a way that it has walked before, such as its stairs, and that is broken now, it mends when it goes there (`mends` in
      `places.go`), so that it can go there and back from then on
- [x] light where it digs and goes again: `lightsTheWay` in `lighting.go` puts up a torch when the next one would leave a place
      with no light of blocks between, at most 26 cells apart. Monsters come only there. 3 stay for its home, and where
      it does not go again 8. None on a way in an order, and none beside what somebody has built
- [x] good ways where it goes again, `goodways.go`. Not counted: what the way is for says how many walks are to come, up to 128
      blocks from its home 30, elsewhere 10, and none in an order, for what it has lost or while it looks for something. Who has
      made the way does not matter; what somebody has built, and what touches it, stays, and so do walls and rooms of plain earth
      or stone, which it knows by their shape. At most 20 s of work on one trip, so a way gets better a piece at a time. Not at
      night under the open sky
    - stairs of stair blocks and room over the head, `stairs.go`, under the ground or between two walls. It lays them as it
      comes along and behind itself where it digs down. The goal `stairs` only makes the blocks. The less stone is left,
      the more that is worth
    - the piece of a way that loses the most against the straight one, over water, a bump or around something, is asked again
      of the search with `Hands`, whose work is shared out among the walks (`Hands.Walks`)
- [ ] the same under the ground and through a hill, where a tunnel is the shorter way; stairs on an open slope, and winding
      stairs made straight
- [x] a night in its mine is time to dig on from there. One in a hut on the ground is not yet
- [~] wear has a price for each block. Stairs and stone are dug with stone, iron is for what needs it, and it has a spare
      pickaxe before it goes down. So far only on the way to diamonds, where it takes up to three pickaxes of stone along: for iron
      and coal it digs with the quickest one that it has
- [ ] a refused step is tried again when its reason is gone, such as at another place, not after a time

- [x] diamonds are an ore like the others, only that the bot does not count on seeing one by chance. The most are at the bottom,
      but there the caves are full of lava: a level tunnel comes to it once in 220 steps up to y -54, and once in 2000 above.
      The 4 % more diamonds are not worth that, so the price of lava keeps the tunnels at y -53
- [ ] found while it dug for diamonds: when it gets out of a hole, or makes room over new stairs, it digs below blocks that it
      does not see. Gravel came down on its head and killed it twice. Now it gets out of that, see `hazards.go`, but the
      hole is full of gravel
- [ ] with the bag full deep down it throws rubble away in its tunnel, takes it up again on its way back, and then has to stop
      looking for ore for some seconds
- [ ] on long stairs there is no place near to throw rubble away, because all of it would fall back to its feet. When its work
      ends there with a full bag it goes home with that by day
- [ ] cinnabar and sulfur are rock like the others, but it takes them for what somebody has built: in caves of sulfur its stairs
      came down only 15 blocks in 25 minutes
- [ ] the last tunnels at one height can be cut off by caves. Then it digs at the nearest height where there is rock, and not
      farther to the side
- [ ] in the dark many skeletons at once are still too much for it in full iron, and the price of a height knows nothing of monsters
- [ ] after a death at night it waits for the morning before it gets its things, which now can be diamonds and full iron
- [ ] any place with rock up to 128 blocks above it, and around it, counts as under the ground, also below a high overhang

Known limits of the level tunnels: only in the overworld; no emeralds, which are only in mountains; the numbers leave out the
few very big veins of iron and copper; and the price takes the ticks to dig stairs to the height also when there are some. It
digs no stairs up to above y 20, because over that can be the ground of the sea, so coal it looks for lower than where most of it
is. Lava and water that a dug step opens it shuts out with a block, but not when it digs itself out of a pit. A tunnel goes on to
its end also when the bot begins to starve.

Cases from runs:

- three mines that ended were gone back to, one of them three times, each for minutes and without any iron
- exploring went 50 to 60 blocks and then led back to the same mountain
- both good pickaxes wore out on the stairs, and an iron pickaxe was made to dig what a stone one could
- three nights in a row in a hole, 4 to 9 minutes each, because it left home or searched on just before dark

## What it has seen and where

The bot knows only what a player would have seen, so what it has seen is worth remembering. A waypoint can carry it:

- [~] coal, iron and diamonds that it has seen near it are in a list, `internal/skills/finds.go`: each vein with the way there, what
      it is worth, or why it does not get it. The debug log has it as "finds"
- [~] it goes for such a find when that is quicker now, there and back, than it usually is later. The more it has of it the less
      that counts. For that it leaves its step at a safe place, but not for what the step gets anyway. Hunger that is due, the
      night, every order, and what it makes in a moment go before it. To one in the dark the way has the same price of danger
      as in a plan. While the bot is on a way to ore anyway, only the time that it stays longer counts
- [ ] a thing worth coming back for, seen on the way and not taken: ore, a tree in a bare country, water, lava, a village, a
      chest, a cave that goes on. It has a kind, a place, a time, and the nearest waypoint, which gives the way back
- [ ] animals and monsters were "around here, at that time". That counts less with each minute, and is gone when the bot comes
      back and sees none
- [ ] what the bot takes, or finds gone, is forgotten
- [ ] the planner compares the way to iron that it remembers with the cost of looking for new iron
- [ ] ends of what it has seen are places to explore, the near ones first; a dead end is remembered as one

## What it remembers over a restart

A restart, a crash or a lost connection must not cost the bot what it knows.

- [x] trails, places with a name, the home, its mines, what is in its chest
- [x] what it has seen, for each chunk, and the signs
- [ ] what it was doing: the order or the goal, the step, and why. After the start it looks first whether that still makes
      sense, at this time of the day and with what it carries, and goes on or plans again
- [ ] what it has started: smelting, a field, a room for the night with the way out of it
- [ ] what did not work, where and why, so that it does not go down the same dead end again
- [ ] what it has built itself, so that it knows what it may take down
- [ ] the test: kill the bot without a warning in the middle of each kind of step, start it again, and it finishes the step

## Light

The bot sees in the dark, so it digs without torches. A player sees next to nothing there.

- [ ] a block is seen only when light falls on the side that the bot looks at, or when it shines itself. Dark air is known
      only when something lit is seen through it
- [ ] what counts is how bright the game draws it: light from blocks from about level 3 on, light from the sky in the day
      the same, and at night only under the open sky or close to it. In the Nether and the End there is always some
- [ ] the blocks that the body touches are known without light, so that it can get out of a dark hole
- [ ] mobs in the dark are noticed only from close by, or when they hit
- [ ] the server sends the light with each new chunk. To find out: whether it also sends it after a torch or a dug block.
      If not, the bot has to work it out around the change, from how much each block gives and lets through
- [ ] torches become a need: some before it goes down, one whenever it gets too dark to see where it digs, charcoal when
      there is no coal. A dark cave is a place to light up, not to walk into
- [ ] the same light says where monsters can appear

## Water and falls

Cases from runs, for when swimming is done:

- down a shaft of water of 25 blocks to ore: "come up for air" took it up again each time, twelve times in 35 seconds. Then it left
  the water at the side and fell to its death from full health. The way down has to count the air that it needs, or not be taken
- at sea without trees: hit by a polar bear and by a trident from below, with no boat and no land as a goal
- on top of a tree whose leaves decay

## Building, after the first home

The first home has one fixed shape. That is to get a bot that settles, not how it should build.

- [ ] a house from what it is for: rooms and things as needs (sleep, store, make, a field, animals, the player), and
      the bot finds a shape for them
- [ ] the site decides too: slopes, water, trees, a hill to dig into, instead of only level ground
- [ ] material by what is there and what it is for, with a look that is the same all over the house
- [ ] rules that every design has to pass, whoever has made it: closed, lit, all reachable, stands without help,
      nothing of a player is changed. They are checked on the plan, before the first block
- [ ] the same planner in space: a task such as "a house" divides into rooms, a room into walls, roof, door, light and
      furniture (HTN). Each part has needs in space: a bed at a wall, a door that can be reached, light everywhere
- [ ] the order of the blocks from what each needs: something that holds it, and a place to put it from (GOAP)
- [ ] hard rules for the inside: free paths, nothing in front of the door, and every thing can be used from a cell where
      the bot, or a player, can stand and which it can reach
- [ ] scores for the inside: things that are used together are close (chests beside the crafting table and the furnace),
      short ways, symmetry, materials that match, even light, no clutter
- [ ] shape and position are a search on the real ground, which the planner asks as it asks the search for a way
- [ ] many designs, a score, the best one: a search, so that no template is needed. Later the scores can be learned
- [ ] to build any plan of blocks in an order in which each can be placed and reached, with scaffolding
- [ ] to add a room to a house that stands, and to repair it
