"""The packets that the bot can send and understand, against a real server. The program in the folder wire tells the
server one thing for each line and says what the bot knows. Whether it was right is asked over RCON."""

import json
import os
import subprocess
import time

import pytest
from conftest import BOT, COMMANDER, FLOOR, MIDDLE, PORT, Process, wait_until

pytestmark = pytest.mark.usefixtures("commander")
UP, NORTH = 1, 2  # faces of a block


@pytest.fixture(scope="session")
def program(tmp_path_factory):
    path = tmp_path_factory.mktemp("wire") / "wire"
    subprocess.run(["go", "build", "-o", path, "./tests/e2e/wire"], check=True,
                   cwd=os.path.join(os.path.dirname(__file__), "..", ".."))
    return str(path)


class Hands(Process):
    def __init__(self, program, server):
        self.server = server
        super().__init__([program], "--serverport", str(PORT), "--botname", BOT, "--commandername", COMMANDER)

    def said(self, kind):
        lines = [json.loads(line[5:]) for line in list(self.lines) if line.startswith("WIRE ")]
        return [line["is"] for line in lines if line["kind"] == kind]

    def ask(self, line):
        kind = line.split()[0]
        before = len(self.said(kind))
        self.write(line)
        wait_until(lambda: len(self.said(kind)) > before, 5, lambda: f"answer to {line}:\n{self.log[-2000:]}")
        return self.said(kind)[-1]

    def state(self):
        return self.ask("state")

    def tell(self, *lines, pause=0.3):
        for line in lines:
            self.write(line)
            time.sleep(pause)

    def know(self, condition, timeout=10):
        """Waits until what the bot knows is so."""
        return wait_until(lambda: (state := self.state()) and condition(state) and state, timeout,
                          lambda: f"{self.state()}\n{self.log[-2000:]}")

    def hear(self, kind, condition=lambda event: True):
        return wait_until(lambda: [event for event in self.said(kind) if condition(event)], 10,
                          lambda: f"{kind}:\n{self.log[-3000:]}")[-1]

    def opens(self, block, menu, z=2):
        """Puts a block in front and opens its window."""
        self.server(f"setblock ~0 {FLOOR} {z} {block}")
        time.sleep(0.3)
        self.write(f"useon {MIDDLE} {FLOOR} {z} {NORTH}")
        return self.know(lambda state: state.get("window", {}).get("menu") == menu and state["window"]["slots"])


@pytest.fixture
def hands(program, arena):
    bot = Hands(program, arena)
    try:
        wait_until(lambda: BOT in arena.players(), what=lambda: bot.log)
        time.sleep(1)
        # `give` fills the first slots of the row, so the first item is in the hand.
        arena(f"gamemode survival {BOT}", f"clear {BOT}", f"effect clear {BOT}",
              f"item replace entity {BOT} weapon.offhand with air", f"tp {BOT} ~0.5 {FLOOR} 0.5 0 0")
        bot.write("hold 0")
        time.sleep(1)
        yield bot
        assert "cannot process" not in bot.log
        assert "goroutine " not in bot.log
        assert '"kind":"error"' not in bot.log
    finally:
        print(bot.log)  # shown when the test fails
        bot.stop()
        wait_until(lambda: BOT not in arena.players(), what="the bot left")


def count(server, item, name=BOT):
    answer = server.rcon(f"clear {name} {item} 0")  # only counts
    return int(next((word for word in answer.split() if word.isdigit()), 0))


# ---- hands


def test_wire_feeds_a_cow(hands, arena):
    arena(f"give {BOT} wheat 3", "summon cow ~0.5 -60 2.5 {NoAI:1b}")
    time.sleep(0.5)
    hands.tell("interact cow")
    wait_until(lambda: count(arena, "wheat") == 2, what=lambda: arena.data(BOT, "Inventory"))
    hands.hear("EntityEvent", lambda event: event["Kind"] == 18)  # hearts


def test_wire_uses_the_other_hand_and_sneaks(hands, arena):
    arena("summon cow ~0.5 -60 2.5 {NoAI:1b}", f"item replace entity {BOT} weapon.offhand with wheat 3",
          "summon villager ~-1.5 -60 2.5 {NoAI:1b,VillagerData:{profession:\"minecraft:farmer\",level:1}}")
    time.sleep(0.5)
    hands.tell("interact cow off")
    wait_until(lambda: count(arena, "wheat") == 2)
    # The server believes the click about sneaking.
    hands.tell("interact cow off sneak")
    assert sneaks(arena)
    hands.tell("interact cow off")
    assert not sneaks(arena)
    arena(f"item replace entity {BOT} weapon.offhand with snowball 5")
    time.sleep(0.3)
    hands.tell("look 0 -60", "use off")
    wait_until(lambda: count(arena, "snowball") == 4)
    arena(f"item replace entity {BOT} weapon.offhand with stone 5")
    time.sleep(0.3)
    hands.tell(f"useon {MIDDLE + 2} {FLOOR - 1} 2 {UP} off")
    wait_until(lambda: "passed" in arena(f"execute if block ~2 {FLOOR} 2 stone"))


def test_wire_swaps_hands_and_drops(hands, arena):
    arena(f"give {BOT} diamond 5", f"item replace entity {BOT} weapon.offhand with bread")
    time.sleep(0.5)
    hands.tell("swap")
    wait_until(lambda: "bread" in arena.data(BOT, "SelectedItem"))
    assert "diamond" in arena.data(BOT, "equipment.offhand")
    assert hands.state()["held"] == "1x bread"
    hands.tell("swap", "look 180 0", "drop")
    wait_until(lambda: count(arena, "diamond") == 4)
    hands.tell("drop all")
    wait_until(lambda: count(arena, "diamond") == 0)


def test_wire_lets_go_of_a_bow(hands, arena):
    arena(f"give {BOT} bow", f"give {BOT} arrow 5")
    time.sleep(0.5)
    hands.tell("look 0 -20", "use")
    time.sleep(1)
    hands.tell("cancel")
    assert count(arena, "arrow") == 5, "it shot although it only stopped"
    hands.tell("use")
    time.sleep(1)
    hands.tell("letgo")
    wait_until(lambda: count(arena, "arrow") == 4)


def test_wire_stabs(hands, arena):
    arena(f"give {BOT} iron_spear", "summon cow ~0.5 -60 3.5 {NoAI:1b}")
    time.sleep(1.5)  # for the full strength
    before = arena.health("@e[type=cow,limit=1,sort=nearest]")
    hands.tell("look 0 25", "stab")
    wait_until(lambda: arena.health("@e[type=cow,limit=1,sort=nearest]") < before)


# ---- windows


def test_wire_presses_a_button(hands, arena):
    pages = ",".join(f'"{n}"' for n in range(4))
    # The first click opens the book on the lectern; button 2 is the next page.
    hands.opens(f"lectern[has_book=true]{{Book:{{id:writable_book,count:1,components:{{writable_book_content:{{pages:[{pages}]"
                "}}},Page:0}", "lectern")
    hands.tell("button 2", "button 2")
    wait_until(lambda: "2" in arena(f"data get block ~0 {FLOOR} 2 Page").partition("data:")[2])
    window = hands.state()["window"]
    assert (window["data"], window["slots"]) == ({"0": 2}, ["1x writable_book"])


def test_wire_renames_on_an_anvil(hands, arena):
    arena(f"give {BOT} diamond_sword", f"xp set {BOT} 10 levels")
    window = hands.opens("anvil", "anvil")["window"]
    first = len(window["slots"]) + 27  # the row at the bottom is after the main part
    hands.tell(f"clickwindow {first} 0 1", "rename Čepel Big", "clickwindow 2 0 1")
    wait_until(lambda: "Čepel Big" in arena.data(BOT, "Inventory"), what=lambda: arena.data(BOT, "Inventory"))
    hands.tell("close")


def test_wire_trades(hands, arena):
    offers = ('{buy:{id:emerald,count:1},sell:{id:bread,count:6},maxUses:12,uses:0},'
              '{buy:{id:emerald,count:2},buyB:{id:book,count:1},sell:{id:diamond,count:1},maxUses:3,uses:0,xp:7}')
    arena(f"give {BOT} emerald 5", f"give {BOT} book 2", "summon villager ~0.5 -60 2.5 {NoAI:1b,VillagerData:"
          f'{{profession:"minecraft:farmer",level:2,type:"minecraft:plains"}},Offers:{{Recipes:[{offers}]}}}}')
    time.sleep(0.5)
    hands.tell("interact villager")
    offers = hands.know(lambda s: s.get("window", {}).get("offers"))["window"]["offers"]
    assert offers["Level"] == 2 and offers["IsVillager"]
    prices = [[o[part]["Count"] for part in ("First", "Second", "Result")] + [o["MaxUses"]] for o in offers["Offers"]]
    assert prices == [[1, 0, 6, 12], [2, 1, 1, 3]]
    hands.tell("trade 1")
    hands.know(lambda s: s["window"]["slots"][:3] == ["5x emerald", "2x book", "1x diamond"])
    hands.tell("clickwindow 2 0 0")
    hands.tell("click 40 0 0", "close")
    wait_until(lambda: count(arena, "emerald") == 3 and count(arena, "book") == 1 and count(arena, "diamond") == 1)
    # This one has no mind, so it does not say the offers again before the next window.
    hands.tell("interact villager")
    offers = hands.know(lambda s: s.get("window", {}).get("offers"))["window"]["offers"]["Offers"]
    assert [offer["Uses"] for offer in offers] == [0, 1]


def test_wire_hears_the_offers_again(hands, arena):
    offer = "{buy:{id:emerald,count:1},sell:{id:bread,count:6},maxUses:12,uses:0,rewardExp:1b,xp:1}"
    arena(f"give {BOT} emerald 5", f"fill ~-1 {FLOOR} 1 ~1 {FLOOR} 3 oak_fence", f"setblock ~0 {FLOOR} 2 air",
          f'summon villager ~0.5 {FLOOR} 2.5 {{Xp:20,VillagerData:{{profession:"minecraft:farmer",level:2,'
          f'type:"minecraft:plains"}},Offers:{{Recipes:[{offer}]}}}}')
    time.sleep(0.5)
    hands.tell("interact villager")
    offers = hands.know(lambda s: s.get("window", {}).get("offers"))["window"]["offers"]["Offers"]
    assert offers[0]["Uses"] == 0
    hands.tell("trade 0")
    hands.know(lambda s: s["window"]["slots"][2] == "6x bread")
    hands.tell("clickwindow 2 0 0")
    hands.know(lambda s: s["window"]["offers"]["Offers"][0]["Uses"] == 1, 5)
    hands.tell("click 40 0 0", "close")


def test_wire_sets_a_beacon(hands, arena):
    # More than one ingot would not go in with shift.
    arena(f"fill ~-1 {FLOOR - 1} 1 ~1 {FLOOR - 1} 3 iron_block", f"give {BOT} iron_ingot")
    window = hands.opens("beacon", "beacon")["window"]
    wait_until(lambda: "1" in arena(f"data get block ~0 {FLOOR} 2 Levels").partition("data:")[2])
    hands.tell(f"clickwindow {len(window['slots']) + 27} 0 1", "beacon speed")
    wait_until(lambda: "speed" in arena(f"data get block ~0 {FLOOR} 2 primary_effect"))
    ends = hands.know(lambda s: "speed" in s["effects"])["ends"]
    assert 0 < ends["speed"] <= 340  # the server gives 9 seconds and 2 for each level, again and again
    assert hands.ask(f"at {MIDDLE} {FLOOR} 2")["data"]["Kind"] == "beacon"


def test_wire_sets_a_crafter(hands, arena):
    hands.opens("crafter", "crafter_3x3")
    hands.tell("crafter 4", "crafter 6")
    wait_until(lambda: "[I; 4, 6]" in arena(f"data get block ~0 {FLOOR} 2 disabled_slots"))
    hands.tell("crafter 4 open")
    wait_until(lambda: "[I; 6]" in arena(f"data get block ~0 {FLOOR} 2 disabled_slots"))


def test_wire_takes_the_selected_item_from_a_bundle(hands, arena):
    inside = ",".join(f"{{id:{name},count:1}}" for name in ("apple", "bread", "stick"))
    arena(f"give {BOT} bundle[bundle_contents=[{inside}]]")
    time.sleep(0.5)
    hands.tell("bundle 36 1", "click 36 1 0")  # the right button takes out the selected one, otherwise the first
    assert hands.state()["cursor"] == "1x bread"
    hands.tell("click 37 0 0")
    wait_until(lambda: count(arena, "bread") == 1)


# ---- writing


def test_wire_writes_a_sign(hands, arena):
    arena(f"setblock ~0 {FLOOR} 2 oak_sign[rotation=8]")
    time.sleep(0.3)
    hands.tell(f"useon {MIDDLE} {FLOOR} 2 {NORTH}")
    editor = hands.know(lambda s: s["editor"])["editor"]
    assert editor["Cell"] == {"X": MIDDLE, "Y": FLOOR, "Z": 2} and editor["IsFront"]
    hands.tell("sign one,,Třetí,4")
    path = f"data get block ~0 {FLOOR} 2"
    wait_until(lambda: "one" in arena(f"{path} front_text.messages"))
    assert '["one", "", "Třetí", "4"]' in arena(f"{path} front_text.messages")
    data = hands.ask(f"at {MIDDLE} {FLOOR} 2")["data"]
    assert data["Data"]["front_text"]["messages"] == ["one", "", "Třetí", "4"]

    hands.server(f"tp {BOT} ~0.5 {FLOOR} 4.5 180 0")
    time.sleep(0.5)
    hands.tell(f"useon {MIDDLE} {FLOOR} 2 3")
    hands.know(lambda s: s["editor"] and not s["editor"]["IsFront"])
    hands.tell("sign back,2,3,4")
    wait_until(lambda: '["back", "2", "3", "4"]' in arena(f"{path} back_text.messages"))
    assert "one" in arena(f"{path} front_text.messages")


def test_wire_writes_a_book(hands, arena):
    arena(f"give {BOT} writable_book")
    time.sleep(0.5)
    hands.tell("book 0,,first page,second")
    wait_until(lambda: "second" in arena.data(BOT, "SelectedItem"))
    assert "written_book" not in arena.data(BOT, "SelectedItem")
    hands.tell("book 0,My Title,only one")
    wait_until(lambda: "My Title" in arena.data(BOT, "SelectedItem"))
    assert "written_book" in arena.data(BOT, "SelectedItem") and "only one" in arena.data(BOT, "SelectedItem")


# ---- keys, riding and flying


def test_wire_all_keys(hands, arena):
    keys = ("forward", "backward", "left", "right", "jump", "sneak", "sprint")
    for key in keys:
        hands.tell(f"keys {key}")
        for other in keys:
            pressed = is_so(arena, f'{{"type_specific/player":{{input:{{{other}:true}}}}}}')
            assert pressed == (key == other), (key, other)
    hands.tell("keys")


def is_so(server, predicate):
    """Whether the predicate of the game about an entity holds for the bot."""
    condition = f"{{type:entity_properties,entity:this,predicate:{predicate}}}"
    return "passed" in server(f"execute as {BOT} if predicate {condition}")


def rides(server):
    return is_so(server, "{vehicle:{}}")


def sneaks(server):
    return is_so(server, "{flags:{is_sneaking:true}}")


def test_wire_gets_off_a_boat(hands, arena):
    arena("summon oak_boat ~0.5 -60 4.5")
    time.sleep(0.5)
    arena(f"ride {BOT} mount @e[type=oak_boat,limit=1,sort=nearest]")
    hands.hear("SetPassengers")
    wait_until(lambda: not rides(arena), 5, "it is out")
    assert hands.know(lambda s: s["riding"] == "")
    assert "I ride oak_boat" in hands.log and "I am off oak_boat" in hands.log
    time.sleep(1)
    assert not sneaks(arena)
    # And one into which it gets by its own click.
    hands.tell("interact oak_boat")
    wait_until(lambda: len(hands.said("SetPassengers")) >= 2)
    wait_until(lambda: not rides(arena), 5, "it is out again")


def test_wire_joins_in_a_boat(program, arena):
    """The server says first that the bot rides, and only then what."""
    first = Hands(program, arena)
    try:
        wait_until(lambda: BOT in arena.players(), what=lambda: first.log)
        time.sleep(1)
        arena(f"tp {BOT} ~0.5 {FLOOR} 0.5 0 0", "summon oak_boat ~0.5 -60 4.5")
        time.sleep(0.5)
        first.tell("stay", "interact oak_boat")
        wait_until(lambda: rides(arena))
    finally:
        first.stop()
    wait_until(lambda: BOT not in arena.players())
    again = Hands(program, arena)
    try:
        wait_until(lambda: "I am off oak_boat" in again.log, what=lambda: again.log)
        assert "what I ride is oak_boat" in again.log
        wait_until(lambda: not rides(arena))
    finally:
        print(again.log)
        again.stop()
        wait_until(lambda: BOT not in arena.players(), what="the bot left")


def test_wire_steers_a_boat(hands, arena):
    hands.tell("stay")
    arena("summon oak_boat ~0.5 -60 4.5")
    time.sleep(0.5)
    hands.tell("interact oak_boat")
    wait_until(lambda: rides(arena))
    boat = "@e[type=oak_boat,limit=1,sort=nearest]"
    before = arena.position(boat)
    hands.tell("keys forward", "paddle left right")
    time.sleep(0.3)
    data = hands.ask("entity oak_boat")["data"]
    assert "paddle_left:true" in data and "paddle_right:true" in data
    hands.tell("paddle left")
    assert "paddle_right:false" in hands.ask("entity oak_boat")["data"]
    hands.tell("drive 2 0 0", "drive 2 0 0")
    after = arena.position(boat)
    assert after[0] > before[0] + 0.15 and rides(arena), (before, after)
    # Through the ground is no way. The server says where the boat is.
    hands.tell("drive 0 -20 0")
    hands.hear("VehicleMoved")
    hands.tell("leave", "keys sneak")
    wait_until(lambda: not rides(arena))


def test_wire_rides_a_horse(hands, arena):
    arena('summon horse ~0.5 -60 3.5 {Tame:1b,equipment:{saddle:{id:saddle,count:1}}}')
    time.sleep(0.5)
    hands.tell("stay", "interact horse")
    wait_until(lambda: rides(arena))
    hands.tell("open")
    wait_until(lambda: "window" in hands.state())
    hands.tell("close", "jump 90", "stopjump", "leave", "keys sneak")
    wait_until(lambda: not rides(arena))


def test_wire_glides(hands, arena):
    arena(f"item replace entity {BOT} armor.chest with elytra", f"tp {BOT} ~0.5 {FLOOR + 40} 0.5 0 0",
          f"effect give {BOT} slow_falling 10")
    time.sleep(1.5)
    assert "0b" in arena.data(BOT, "FallFlying")
    hands.write("glide")
    wait_until(lambda: "1b" in arena.data(BOT, "FallFlying"), 5)


# ---- what comes


@pytest.fixture
def dangerous(arena):
    """In a peaceful world there are no monsters."""
    old = arena("difficulty").rpartition(" ")[2].strip(".").lower()
    arena("difficulty easy")
    yield arena
    arena(f"difficulty {old}")


@pytest.mark.alone
def test_wire_kind_of_damage(hands, dangerous):
    arena = dangerous
    arena("summon zombie ~0.5 -60 6.5 {NoAI:1b,equipment:{head:{id:stone,count:1}}}")
    time.sleep(0.5)
    arena(f"damage {BOT} 1 cactus")
    assert hands.know(lambda s: s.get("harm"))["harm"] == {"kind": "cactus", "by": ""}
    time.sleep(1)  # nobody can be hurt again at once
    arena(f"execute as @e[type=zombie,limit=1,sort=nearest] run damage {BOT} 1 mob_attack by @s")
    hands.know(lambda s: s["harm"] == {"kind": "mob_attack", "by": "zombie"})


def test_wire_end_of_an_effect(hands, arena):
    arena(f"effect give {BOT} speed 5 1", f"effect give {BOT} haste infinite")
    state = hands.know(lambda s: {"speed", "haste"} <= set(s["effects"]))
    assert state["effects"]["speed"] == 1 and state["ends"]["haste"] == -1
    left = state["ends"]["speed"]
    assert 60 < left <= 100
    time.sleep(2)
    assert 30 <= left - hands.state()["ends"]["speed"] <= 50
    hands.know(lambda s: "speed" not in s["effects"] and "haste" in s["effects"], 5)


@pytest.fixture
def lit_arena(arena):
    """A torch under a roof, there before the bot comes."""
    arena(f"setblock ~0 {FLOOR} 3 torch", f"fill ~-3 {FLOOR + 3} 0 ~3 {FLOOR + 3} 6 stone")
    time.sleep(0.5)
    return arena


def test_wire_light(lit_arena, hands):
    def light(x, z):
        known = wait_until(lambda: (said := hands.ask(f"at {MIDDLE + x} {FLOOR} {z}"))["known"] and said)
        return known["blocks"], known["sky"]

    assert light(0, 3)[0] == 14 and light(2, 3)[0] == 12 and light(8, 9) == (0, 15)
    assert 0 < light(0, 3)[1] < 15
    # Of a change the server tells only at the edge of what it sends. Where that is depends on its settings.
    try:
        for chunk in range(3, 10):
            lit_arena.rcon(f"setblock {MIDDLE} {FLOOR} {chunk * 16 + 8} torch")
        wait_until(lambda: hands.said("LightChanged"))
        assert all(column["Z"] >= 3 for column in hands.said("LightChanged"))
    finally:
        for chunk in range(3, 10):
            lit_arena.rcon(f"setblock {MIDDLE} {FLOOR} {chunk * 16 + 8} air")


def test_wire_biomes(hands, arena):
    at = f"at {MIDDLE} {FLOOR} 3"
    old = hands.ask(at)["biome"]
    assert old
    try:
        arena(f"fillbiome ~0 {FLOOR} 0 ~3 {FLOOR + 3} 3 desert")
        wait_until(lambda: hands.ask(at)["biome"] == "desert", what=lambda: hands.ask(at))
        assert hands.ask(f"at {MIDDLE - 2} {FLOOR} 3")["biome"] == old
    finally:
        arena(f"fillbiome ~0 {FLOOR} 0 ~3 {FLOOR + 3} 3 {old}")


def test_wire_sounds_and_events(hands, arena):
    arena(f"playsound entity.creeper.primed hostile {BOT} ~3 {FLOOR} 4 0.5 1.5")
    sound = hands.hear("Sound", lambda event: event["Name"] == "entity.creeper.primed")
    assert (sound["Source"], sound["Volume"], sound["Pitch"]) == ("hostile", 0.5, 1.5)
    assert sound["Position"] == {"X": MIDDLE + 3, "Y": FLOOR, "Z": 4.5}
    arena(f"playsound other:hum ui {BOT} ~3 {FLOOR} 4")
    hands.hear("Sound", lambda event: event["Name"] == "other:hum" and event["Source"] == "ui")

    hands.opens("chest", "generic_9x3")
    event = hands.hear("BlockEvent")
    assert (event["Block"], event["Kind"], event["Value"]) == ("chest", 1, 1)
    hands.tell("close")

    arena(f"setblock ~4 {FLOOR} 4 dispenser[facing=up]", f"setblock ~5 {FLOOR} 4 redstone_block")
    event = hands.hear("LevelEvent", lambda event: event["Kind"] == 1001)  # it is empty
    assert event["Cell"] == {"X": MIDDLE + 4, "Y": FLOOR, "Z": 4}

    arena(f"setblock ~-4 {FLOOR} 4 campfire{{Items:[{{Slot:1b,id:beef,count:1}}],"
          "CookingTotalTimes:[I;600,600,600,600]}")
    data = wait_until(lambda: hands.ask(f"at {MIDDLE - 4} {FLOOR} 4")["data"]["Data"])
    assert data["Items"][0]["id"] == "minecraft:beef"

    arena(f"give {BOT} totem_of_undying")
    time.sleep(0.5)
    arena(f"damage {BOT} 100 magic")
    hands.hear("EntityEvent", lambda event: event["Kind"] == 35)
    assert arena.health() > 0


def test_wire_explosion(hands, arena):
    arena(f"effect give {BOT} resistance 10 4", f"summon tnt ~0.5 {FLOOR + 5} 8.5 {{fuse:2}}")
    event = hands.hear("Explosion")
    assert event["Radius"] == 4 and event["Sound"] == "entity.generic.explode"
    assert abs(event["Center"]["X"] - MIDDLE - 0.5) < 0.5 and 7.5 < event["Center"]["Z"] < 9.5


def test_wire_cooldown_and_enchantments(hands, arena):
    arena(f"give {BOT} ender_pearl 2", f"give {BOT} diamond_sword[enchantments={{sharpness:5,mending:1}}]")
    time.sleep(0.5)
    hands.tell("look 0 -80", "use", pause=0.1)
    assert hands.hear("Cooldown") == {"Group": "ender_pearl", "Ticks": 20}
    assert 0 < hands.ask("item")["cooldown"] <= 20
    time.sleep(1.2)
    hands.tell("hold 1")
    item = hands.ask("item")
    assert (item["cooldown"], item["enchantments"]) == (0, {"sharpness": 5, "mending": 1})


def test_wire_potions(hands, arena):
    arena(f"give {BOT} tipped_arrow[potion_contents={{potion:long_swiftness}}]",
          f"give {BOT} splash_potion[potion_contents=strong_healing]")
    time.sleep(0.5)
    assert hands.ask("item")["potion"] == {
        "Kind": "long_swiftness", "Effects": [{"Name": "speed", "Strength": 0, "Duration": 1200}]}  # an eighth of it
    hands.tell("hold 1")
    assert hands.ask("item")["potion"]["Kind"] == "strong_healing"


@pytest.mark.alone
def test_wire_weather(hands, arena):
    assert not hands.state()["raining"]
    try:
        arena("weather rain")
        state = hands.know(lambda s: s["raining"], 20)
        assert state["weather"]["Thunder"] == 0
        arena("weather thunder")
        hands.know(lambda s: s["weather"]["Thunder"] > 0.5, 20)
    finally:
        arena("weather clear")
    hands.know(lambda s: s["weather"] == {"Rain": 0, "Thunder": 0}, 20)


@pytest.mark.alone
def test_wire_difficulty_and_dimension(hands, arena):
    names = ("peaceful", "easy", "normal", "hard")
    old = arena("difficulty").rpartition(" ")[2].strip(".").lower()
    assert hands.state()["difficulty"] == old
    arena(f"give {BOT} snowball[use_cooldown={{seconds:100}}] 2")
    time.sleep(0.5)
    hands.tell("look 0 -60", "use")
    wait_until(lambda: count(arena, "snowball") == 1)
    dimension = hands.state()["dimension"]
    assert {key: dimension[key] for key in ("Name", "MinY", "Height", "Scale", "HasSky", "WaterEvaporates")} == {
        "Name": "overworld", "MinY": -64, "Height": 384, "Scale": 1, "HasSky": True, "WaterEvaporates": False}
    try:
        for name in names[1:]:
            arena(f"difficulty {name}")
            hands.know(lambda s, name=name: s["difficulty"] == name)
    finally:
        arena(f"difficulty {old}")
    try:
        arena(f"effect give {BOT} resistance 20 4", f"execute in the_nether run tp {BOT} 0 200 0")
        dimension = hands.know(lambda s: s["dimension"]["Name"] == "the_nether")["dimension"]
        assert (dimension["Scale"], dimension["LogicalHeight"], dimension["WaterEvaporates"]) == (8, 128, True)
        assert dimension["bed"]["explodes"] and dimension["anchor_works"]
        # No light comes from the sky there. The bot falls onto the roof, where it looks around.
        wait_until(lambda: arena.cell()[1] == 128)
        x, y, z = arena.cell()
        cell = f"{MIDDLE + x} {y} {z}"
        known = wait_until(lambda: (said := hands.ask(f"at {cell}"))["known"] and said)
        assert (known["blocks"], known["sky"]) == (0, 0)
        dark = "{condition:location_check,predicate:{light:{light:0}}}"
        assert "passed" in arena.rcon(f"execute in the_nether positioned {cell} if predicate {dark}")
        # The server remembers the cooldown, but does not say it again.
        assert hands.ask("item")["cooldown"] > 1500
    finally:
        arena(f"execute in overworld run tp {BOT} ~0.5 {FLOOR} 0.5")
    hands.know(lambda s: s["dimension"]["Name"] == "overworld")


@pytest.mark.alone
def test_wire_border_and_start(hands, arena):
    state = hands.state()
    size, start = state["border"], state["start"]
    assert start["Dimension"] == "overworld"
    try:
        arena("worldborder set 1000")
        hands.know(lambda s: s["border"] == 1000)
        arena("worldborder set 800 4s")
        moving = hands.know(lambda s: s["to"] == 800)
        assert 800 < moving["border"] <= 1000
        hands.know(lambda s: s["border"] == 800, 6)
        assert "currently 800 block" in arena("worldborder get")
        arena("worldborder center 10 -20", "worldborder warning distance 7", "worldborder warning time 210")
        assert hands.hear("BorderMoved") == {"X": 10.5, "Z": -19.5}
        assert hands.hear("BorderWarningDistance") == {"Blocks": 7}
        assert hands.hear("BorderWarningTime") == {"Ticks": 210}
        arena(f"setworldspawn 5 {FLOOR} 6")
        hands.know(lambda s: s["start"]["Cell"] == {"X": 5, "Y": FLOOR, "Z": 6})
    finally:
        cell = start["Cell"]
        arena("worldborder center 0.0 0.0", f"worldborder set {size:.0f}", "worldborder warning distance 5",
              "worldborder warning time 300",
              f"setworldspawn {cell['X']} {cell['Y']} {cell['Z']} {start['Yaw']} {start['Pitch']}")
