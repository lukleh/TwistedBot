# Bot for Minecraft
Twitter [@lukleh](https://twitter.com/lukleh "@lukleh")
#### Technical info
- Support for Minecraft Java Edition 26.4.1, protocol version 779
- Written in Go, with nothing but its standard library. Go 1.27 or newer builds it, on macOS or Linux
- Works with servers in offline mode (`online-mode=false`). There is no Microsoft login and no encryption.

#### Installation
Build it once, and again after each update. All that it needs is in the program.

	go build -o bin/ ./cmd/twistedbot

#### Server
In `server.properties` set `online-mode=false`. New servers also have `white-list=true`, so either turn it off or add the bot with `whitelist add twistedbot`.

**A server in offline mode does not check who the players are.** Anyone who can connect to it can join under your name and command the bot. Do not open such a server to the internet.


## Bot
#### Features
- Client side artificial player for Minecraft that runs on a vanilla server. No modification on server/client side needed.
- Basic pathfinding
- Solid block awareness
- Avoiding lava, fire, web, cactus and other harmful blocks
- Reasonable handling of vines, ladders and water
- Cuts trees, hunts, digs stone, ore and earth, and brings it all to you. It can also place blocks, open doors, and use chests and furnaces, by itself or with the `debug` commands.
- Use signs to set up points to rotate  -> details below
- Configure using command line arguments
- Without an order it lives on its own, as with 'live' below, and it goes back to that after each order. After 'stop' it waits for the next order, and just looks at you. With `--idle` it does that from the start.
- After a death or a lost connection the bot comes back and continues, with following as soon as it sees you again. It ends when connecting again would not help: after a ban or a kick without a reason, when it is not on the whitelist, or when the server has another version or is in online mode. After a kick with a reason it comes back, because that is also how servers announce a restart.
- 'bring 10 logs' (or 'bring 5 birch logs') sends the bot to cut trees, pick up the logs and throw them to you. It uses the best tool it has. It takes only trees that have grown, not logs that are a part of a building. When it is not sure it leaves the tree alone: one that touches anything made of logs, one that a lying log joins with another tree, one with long branches, fallen ones and those in water. It also leaves a log that holds a sign, a ladder, a torch, a painting or an item frame. Logs of the same kind right at the trunk or among the leaves of a tree can still look like a part of it, such as a floor in a single tree, or one of standing logs between two. Logs it already has count too. It counts what the server says that you have picked up; when some did not get to you, it says how many and where they lie, and does not throw others for them.
- 'bring 12 cobblestone' does the same with what is in the ground: cobblestone, dirt, sand, gravel, clay, coal, raw iron and the other ores. The bot takes only blocks that it could see, not ores hidden in the rock. When there is no stone in sight it digs stairs, which it comes back up. It does not dig next to water or lava, under sand or gravel, nor what would drop nothing with the tools it has.
- 'bring 5 beef' sends it to hunt: beef, porkchop, mutton, chicken, rabbit, or just 'meat', also leather, feathers and wool of one colour. It leaves animals that somebody keeps: those with a name, on a lead, in a boat or a minecart, and in a pen. It leaves the young ones too.
- Eats when it is hungry, before it goes somewhere and while it has nothing to do. It takes what wastes the least. It does not eat what does harm, nor golden apples, and rotten flesh or raw chicken only when there is nothing else and it could not run any more.
- 'remember home' makes the place where the bot stands its home, and 'go home' brings it there again, over the ways that it has walked. Any name will do. A house that the bot has built is its home until you give that name to another place. It remembers them, the ways and its house when it is started again, in a file for each server in `~/.local/state/twistedbot/memory`, see `--memory` and `--forgets`. What it has seen is in a file beside it that ends with `.seen`. It knows only what a player would have seen from where it has been, not the ore inside the rock. After you have replaced the world of a server, delete both files.
- 'live' lets it live on its own: it gets wood, a pickaxe, a sword and an axe, and food, and a bed when it sees sheep, and in the evening it builds a closed room around its bed, or stays in a hut without one. After that it goes on with better tools, torches, a stock of food, wood and stone, and armor (PLANNER.md has the list). Its house does not wait for a bed: that comes in when the bot has one. When it has all that it gets more of everything, always of what it has the least of, and makes more chests for it. In the evening it puts a torch beside you when you stay in the dark. When it does not see what it needs, it goes some way to look for it. When it is stuck in a pit it digs itself out, through earth and stone as they are in nature. It goes on after it has died, until 'stop' or another order.
- 'debug shelter' builds a hut for the night: up to ten blocks of wood, earth or stone around the bot, so that nothing gets to it. It takes them away again in the morning, or before it does an order. After a lost connection it takes those that still are as it has left them; if another player has placed the same there in the meantime, it cannot know.
- 'debug explore' sends it about 40 blocks away, to where it has not been. It goes where it could come back from, and jumps down only when there is nothing else.
- Protects you: monsters within 16 blocks of you are an emergency, which goes before every order. It gives each of them a blow, so that they come after the bot and not after you, and then kills them. From a creeper it steps back after each blow, further than it explodes. It needs a sword or an axe for all that.
- Defends itself. It fights zombies and skeletons when its weapon and health are enough, and gets away from the others. That goes before every order, and the order goes on after it. With a sword or an axe and more than 10 health it goes for a creeper too: it hits it as soon as the sword reaches it, steps back while the blow throws it away, and comes again. Without them it gets away, and hits only when it has nowhere to go. When a danger drives it off the same way again and again, it gives up that way.
- The result of every command is added to `~/.local/state/twistedbot/attempts.jsonl`, see `--attempts`. Later the bot is to learn from it.
- Known limits: the bot does not run away from fire that comes to it, does not count its breath in long flooded tunnels, does not climb scaffolding, and waits when the commander flies.

#### Usage
By default connects to localhost

	bin/twistedbot --commandername YOUR_NAME

Possible flags

	bin/twistedbot -h

`go run ./cmd/twistedbot` with the same flags builds and starts it in one step.

#### In game commands
type "help" in chat to see available commands, then use "help command" for details.

If your username (commander) is set, then you can use chat to send commands to bot. You can also whisper them with `/msg twistedbot help`, or type them in the terminal where the bot runs. The bot answers only when you are near; with `--whisper` only you see the answers.

#### Sign waypoints
Use signs as a waypoints. When you want the sign to be part of waypoints that bot can travel between do the following, all without quotes, on the front side of the sign:

- place sign
- line 1: 'waypoint' 
- line 2: If number, for example '1', '2' or '3.5', it will be used as an order of how to sort the waypoints in group (if line 3 contains text). Otherwise parsed as a name that waypoint can be addressed directly. When more signs have the same name, the newest one is used, as far as the bot has seen them being placed; after it connects it cannot know which one is older.
- line 3: Groupname, if given number on line 2, this name groups waypoints.
- line 4: Name, if number on line 2 and groupname on line 3, then has same function as name in line 2.

#### Plugins
All that the bot can do is in plugins, and the list of them is in cmd/twistedbot/main.go. A plugin is a function that gets the bot. It can add a command in the chat with `b.Command`, handle events with `bot.On`, for example `bot.On(b, func(e protocol.SetHealth) { ... })`, add what the bot looks after itself for with `b.Need`, and what goes before everything else with `b.Alarm`. See internal/bot/plugins.go, internal/bot/jobs.go and the plugins in internal/skills, such as `Upkeep` and `Safety`. ARCHITECTURE.md has the rules for them.

## Development
Unit tests and lint. Those of internal/skills take the longest. The limit of 10 minutes for a package that `go test` has by itself is too short for a busy computer.

	go vet ./... && gofmt -l cmd internal tests tools
	go test -race -timeout 60m ./...

The live tests and some of the tools are in Python, 3.14 or newer, and drive the program from outside. With [uv](https://docs.astral.sh/uv/ "uv") nothing has to be installed beforehand. This tests and checks the tools:

	uv run pytest
	uv run ruff check .

The tests in tests/e2e run the bot against a real server. They build it from the code that is here. They need the official server, version 26.4.1, on localhost with `tests/e2e/server.properties` and an accepted EULA. **Use a new world, the tests overwrite blocks around its middle.** The password for RCON is public, so the server listens only on this computer (`server-ip`). In a container remove that line and publish the ports only to this computer, such as `-p 127.0.0.1:25565:25565`.

	uv run pytest tests/e2e -n 6

TWISTEDBOT_TEST_PORT, TWISTEDBOT_TEST_RCON_PORT and TWISTEDBOT_TEST_RCON_PASSWORD change where they connect, and TWISTEDBOT_TEST_PROGRAM has another program to test, with its options:

	TWISTEDBOT_TEST_PROGRAM="/path/to/twistedbot -log2file" uv run pytest tests/e2e/test_bot.py -k follow

#### Movement against the official code

The server repeats the movement of the bot and sends it back when the result differs, so internal/physics has to do the same as the official code. This lets a player of the official server and the body of the bot walk through the same random arenas and prints the first tick where they differ:

	uv run tools/physics_reference/run.py --eula

It covers every block with its own shape or movement but those that the bot avoids, and water, ladders, corners, edges, sneaking, the attributes that change the movement, and knockback. It needs Go and Docker, downloads the server from Mojang and opens no public port; `--eula` says that you agree to the [Minecraft EULA](https://aka.ms/MinecraftEULA). With `--java` and `--server` it uses your own Java (a JDK) and server instead. It prints which blocks are in no arena and which are compared but not counted. `--seed` and `--count` give other arenas and more of them.

Not always the same is the movement of a player with another size (`scale`), such as when it grows into soul sand, and of one who sneaks with a step height of zero. Only commands do that, so the random arenas leave it out. When the tool is killed (`kill -9`) its temporary directory stays. With `--count 0` nothing names the blocks that are compared but not counted.

The unit tests notice most mistakes, but not all of them, so after a change in internal/physics run it with a few seeds. `--save` writes some of the arenas to internal/physics/testdata/physics_cases.json.gz, which the unit tests repeat without Java.

#### Another version of Minecraft
Packet numbers, blocks, items and other registries are in internal/data/minecraft.json.gz, generated from the official server. Docker is needed.

	uv run tools/minecraft_data/update.py 26.4.1

The bytes that the tests read and write, and data that the server does not send, come from the official server too:

	uv run tools/minecraft_data/packets.py --server-jar /path/to/server.jar

`update.py` also makes internal/data/know.json.gz: all things of the game, what they are good for, and all ways to get them. The bot asks it through `internal/know`, people with `go run ./cmd/know get iron_pickaxe` and `go run ./cmd/know uses stick`; `go run ./cmd/know plan cake` prints the cheapest way from empty hands. [KNOWLEDGE.md](KNOWLEDGE.md), made by `go run ./cmd/know -write`, says how much of the game is known and shows some plans; read them after a change of the data. How common the blocks are was counted in worlds with random seeds by `tools/minecraft_data/count`. With `--work DIR` the output of the generators stays there, and `uv run tools/minecraft_data/know.py DIR` makes know.json.gz again without Docker.

The layout of packets, components of items and the physics are written by hand in internal/protocol and internal/physics, and the names of harmful blocks in internal/blocks, so check those against the new version too, the physics with tools/physics_reference/run.py. The unit tests find blocks, components, particles and values of entities that are missing or have another name, and components with a new layout when some item has them from the start.

#### Scenarios
The tests ask whether one action works. The scenarios ask how the bot copes when things come together: several minutes in a forest with a ravine and the house of a player, in a village, a swamp, on a snowy slope, at dusk, or beside a player whom zombies attack. The scores are what the server has counted: deaths, damage, when it had its tools, food and a bed, how long it was stuck, and what it has broken that somebody had built.

	uv run tools/scenarios/run.py --eula --java /path/to/java --server /path/to/server.jar --world ~/scenarios-world --repeat 3 --save before.json

Run it again after a change with `--compare before.json`. All runs start from a copy of the same saved world. With `--edit` you can walk into that world yourself and build in it. A single run says little, because the mobs are never the same.

ARCHITECTURE.md says how the bot decides what to do, where new code belongs, and the rules for it. CHECKLIST.md lists what a player can do or meet in the game, and what of it the bot can do. Most lines come from the official server. Written by hand in tools/minecraft_data/checklist.json are the lines that the server has no list of, what is done, with the live test that shows it, and what is left out on purpose.

	uv run tools/minecraft_data/checklist.py

How good the search for a way is shows without a server, on the ground of the same saved world. It searches the same ways each time and compares them with all that the bot could reach: whether the answer is right, how much longer the way is than the best one, and how long it computes. To compare with the version before, save the result of its own checkout.

	go run ./cmd/evaluate-search --world ~/scenarios-world --save before.json
	go run ./cmd/evaluate-search --world ~/scenarios-world --compare before.json

What happened in a run is in its log. This makes one line of numbers out of each: deaths, how long the bot stood, slow searches, steps that did not work, and when it had its first tools and a house. `--compare` puts earlier logs beside them.

	uv run tools/evaluate/logs.py bot_log.*.txt --why

`-log2file` writes a log to read, `bot_log.<time>.txt`, and a second file beside it, `bot_debug.<time>.jsonl.gz`, with everything that is needed to find out why the bot did something: what it does and waits for, each search with its answer and the steps that it refused, why it must not dig somewhere, each tick of a fight with who counts as a danger and why, who hurt it, each block that it dug or placed, its plans with their prices, and the blocks around it when something went wrong. It is one JSON object per line. When all these files together have more than 2 GB, the bot deletes the oldest ones and says so in the readable log. This reads them, also while the bot runs or after it was killed:

	go run ./cmd/debuglog explain -at 21:21:36 bot_debug.<time>.jsonl.gz
	go run ./cmd/debuglog show -from 21:21:30 -to 21:21:40 -kind search,dig bot_debug.<time>.jsonl.gz
	go run ./cmd/debuglog scenes bot_debug.<time>.jsonl.gz
	go run ./cmd/debuglog scene -number 1 bot_debug.<time>.jsonl.gz
	go run ./cmd/debuglog test -number 1 bot_debug.<time>.jsonl.gz > internal/path/scene_test.go

`explain` is the first to look at: it says in words what the bot did around that time and why. `scene` draws the blocks around the bot, and `test` writes them as a unit test with the same question to the search; when that test would pass, because the reason was something else than the blocks, it says so. The comment at the top of cmd/debuglog/main.go lists the kinds of lines.
