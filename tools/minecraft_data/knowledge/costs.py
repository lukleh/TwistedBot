"""What a way costs, where the data of the game do not say it. All guesses stand here, in ticks unless it says so."""

CRAFT = 20  # in the own window
CRAFT_AT_TABLE = 60  # to open the table, place all and take the result
CUT_STONE = 5  # each click in the stonecutter gives one
SMITH = 60
PLACE = 10  # a block, with the look at the place
USE = 10  # one click on a block or a mob near by, with the look at it
LOAD_FURNACE = 2  # for each piece: the furnace is loaded and emptied by the stack
CAMPFIRE_SLOTS = 4  # known: so many cook at once
EAT = 32  # known: the time that the hand is held, the same for most food
NEXT_BLOCK = 8  # to go on to the next block, for each that is dug
APPROACH = 30  # to a mob that is near already
BLOWS_THAT_HIT = 0.3  # of a monster that strikes once in a second, the bot gets so many
OPEN = 60  # a chest, and take all out
BRUSH = 120  # to clean one block, with the way to the next
BARTER = 130  # a piglin looks at the gold for six seconds
FISH = 450  # known: a bite comes after 100 to 600 ticks, and then the hand is quick
SHEAR = 30
# The health that a fight costs when the mob does it with something else than its blow: arrows, fire, magic, explosions.
DANGER = {"creeper": 6, "skeleton": 6, "stray": 7, "bogged": 6, "parched": 6, "illusioner": 10, "blaze": 12, "ghast": 8,
          "witch": 8, "pillager": 8, "evoker": 20, "shulker": 10, "guardian": 15, "elder_guardian": 40, "wither": 100,
          "ender_dragon": 60, "breeze": 10, "warden": 400}
BREW = 400  # known
LOAD_STAND = 60  # to put in the bottles and what goes on top, and take them out
ENCHANT = 60  # to use the table or the anvil
TRADE = 40  # each click
OTHER_VILLAGER = 400  # to give it another job, or to go to the next one
LEVEL_UP = 6000  # some trades, and until it has its things again
RESTOCK = 6000  # it sells everything twice or three times a day
TAKES_JOB = 600
BOOK_PRICE = 21  # emeralds for a book, from EnchantRandomlyFunction: 2 to 71 by level, and a cheap one is taken
LURE = 1500  # a mob to a place, or two mobs to each other
POUR = 60  # water over lava, and take it back
TRIAL = 800  # until a trial spawner has called its six mobs, beside the blows
TRIAL_DANGER = 12  # all of them together
BREED = 200  # to feed both, and until they have found each other
HIVE_FULL = 6000  # three bees that stay 2400 ticks in the hive after each flower, for five times

# ---- finding. All of these are guesses until the logbook says better.
WALK = 5  # for one block
SEEN = 160  # how wide a strip of the land the bot sees on its way
SEEN_UNDERGROUND = 32
PATCH = 500  # a biome is about so many blocks wide
CAVE_BIOMES = 0.15  # those under the ground count so much less
FAR = 400000  # nobody goes on looking longer than this
HIDDEN = {"buried_treasure": 20}  # these are not seen by who walks over them
ON_THE_MAP = 1000  # blocks to a place that a map shows
LOOK_AROUND = 200  # in a structure that is found
EYES_THROWN = 2  # of those that break on the way to the stronghold
IN_STRUCTURE = 40  # to a block of it
CHESTS = 3  # of one kind in one structure
MOBS = 3  # that a structure has at once
PORTAL = 2000  # to build one and go through
IN_CODE = 12  # blocks of one kind in a structure that is built by code, and not from templates
IN_VIEW = 80  # by the number of blocks in a chunk that touch air: until the next one is seen
TUNNEL = 12288  # by the number in the best 16 layers of a chunk: a tunnel of one step shows ten blocks for two dug
DIG_DOWN = 600  # to the layers where it is
RARE_GROUND = 20000  # until a part of the land is found that has this ground, when nobody has counted it
NEXT_PLANT = 40  # by the root of the number in a chunk
NEXT_MOB = 200  # by the root of its share of all mobs of its kind
AT_SPAWNER = 300  # where they come again and again
ROOM = 12000  # until a room with a spawner is found under the ground. There is one in fifty chunks, by counted.json
