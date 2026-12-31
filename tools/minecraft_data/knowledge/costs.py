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
LURE = 1500  # a mob to a place, or two mobs to each other
