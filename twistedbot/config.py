import math

DEBUG = False  # log every packet
WHISPER = False  # answer with /tell instead of public chat

COMMANDER = "lukleh"
USERNAME = "twistedbot"

ATTEMPTS = "~/.local/state/twistedbot/attempts.jsonl"  # what the bot has tried and how it ended
MEMORY = "~/.local/state/twistedbot/memory"  # a folder, for what it remembers when it is started again

SERVER_HOST = "127.0.0.1"
SERVER_PORT = 25565
PROXY_PORT = 25566

LOCALE = "en_gb"
VIEW_DISTANCE = 8  # in chunks, the server may lower it
CONNECTION_MAX_DELAY = 5
CONNECTION_INITIAL_DELAY = 0.1

# Floats in the official code, so these are the doubles that it computes with
PLAYER_HEIGHT = 1.7999999523162842
PLAYER_SNEAKING_HEIGHT = 1.5
PLAYER_LYING_HEIGHT = 0.6000000238418579  # where it does not fit even crouched
PLAYER_EYELEVEL = 1.62
PLAYER_SNEAKING_EYELEVEL = 1.27
PLAYER_LYING_EYELEVEL = 0.4
PLAYER_RADIUS = 0.30000001192092896

MAX_JUMP_HEIGHT = 1.25
STEP_HEIGHT = 0.6  # what the bot gets on without a jump

TIME_STEP = 0.05

COST_CLIMB = 0.5  # added to the distance when going up
COST_FALL = 0.3
COST_FARMLAND = 20  # rather this many blocks around than to fall on a field
COST_WATER = 4  # rather this many blocks more on land than one in the water, where it is slow and has mobs under it
COST_DIRECT = 1
COST_DIAGONAL = math.sqrt(2) * COST_DIRECT
PATHFIND_LIMIT = 400  # roughly in blocks
PATHFIND_MIN_LIMIT = 150  # for near goals, which can have a long way around
PATHFIND_MAX_NODES = 8000
