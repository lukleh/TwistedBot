"""The connection alone: it gets the bytes of a server and a receiver writes down what comes out."""

import asyncio
import json
import struct
import time

import pytest

from twistedbot import connection, control, gamedata, wire
from twistedbot.frames import FrameDecoder


class Transport:
    def __init__(self):
        self.decoder = FrameDecoder()
        self.closing = False

    def write(self, data):
        self.decoder.feed(data)

    def is_closing(self):
        return self.closing

    def close(self):
        self.closing = True


class Receiver:
    def __init__(self):
        self.seen = []

    def connected(self, connection):
        self.seen.append("connected")

    def packet(self, name, fields):
        self.seen.append((name, fields))
        if fields.get("active_slot") == 9:
            raise ValueError("mine")

    def game_left(self):
        self.seen.append("game_left")

    def disconnected(self):
        self.seen.append("disconnected")


class Session:
    """The server's side of one connection."""

    def __init__(self, broken=()):
        self.receiver = Receiver()
        self.transport = Transport()
        self.connection = connection.Connection("example.org", 1234, "bot", self.receiver, set(broken))
        self.connection.connection_made(self.transport)
        self.state = "handshake"

    def sent(self):
        """Names and bodies of what the bot has sent since the last time."""
        out = []
        while (packet := self.transport.decoder.next_packet()) is not None:
            name = gamedata.PACKET_NAMES[self.state]["serverbound"][packet[0]]
            out.append((name, packet[1].rest()))
            if name == "intention":
                self.state = "login"
            elif name in ("login_acknowledged", "configuration_acknowledged"):
                self.state = "configuration"
            elif name == "finish_configuration":
                self.state = "play"
        return out

    def send(self, name, body=b""):
        packet = wire.varint(gamedata.PACKET_IDS[self.connection.state]["clientbound"][name]) + body
        self.connection.data_received(wire.varint(len(packet)) + packet)
        return [name for name, _ in self.sent()]

    def play(self):
        self.sent()
        self.send("login_finished", bytes(16) + wire.string("bot") + b"\0" + bytes(16) + b"\0")
        self.send("finish_configuration")
        assert self.connection.state == "play"
        return self


def in_loop(test):
    def run():
        async def body():
            test()
        asyncio.run(body())
    run.__name__ = test.__name__
    return run


@in_loop
def test_introduces_itself():
    session = Session()
    (intention, where), (hello, who) = session.sent()
    r = wire.Reader(where)
    assert (intention, r.varint(), r.string(), r.u16(), r.varint()) == (
        "intention", gamedata.PROTOCOL, "example.org", 1234, 2)
    assert (hello, who) == ("hello", wire.string("bot") + connection.offline_uuid("bot").bytes)
    assert session.receiver.seen == ["connected"]


@in_loop
def test_passes_the_game_on():
    session = Session().play()
    session.send("set_held_slot", b"\3")
    assert session.receiver.seen == ["connected", ("set_held_slot", {"active_slot": 3})]
    assert session.send("start_configuration") == ["configuration_acknowledged"]
    assert session.receiver.seen[-1] == "game_left"
    assert session.send("finish_configuration") == ["finish_configuration"]
    session.connection.connection_lost(None)
    assert session.receiver.seen[-1] == "disconnected"


@in_loop
def test_tags():
    """They can change during the game; only the registries that come do."""
    def tags(registry, name, *ids):
        return wire.string(registry) + b"\1" + wire.string(name) + bytes([len(ids), *ids])
    session = Session().play()
    logs, items = tags("minecraft:block", "minecraft:logs", 5, 6), tags("minecraft:item", "a", 1)
    session.send("update_tags", b"\2" + logs + items)
    session.send("update_tags", b"\1" + tags("minecraft:block", "minecraft:logs", 7))
    assert session.connection.tags == {"minecraft:block": {"minecraft:logs": {7}}, "minecraft:item": {"a": {1}}}


@in_loop
def test_bytes_that_are_left():
    """The bot would think that it has understood."""
    session = Session().play()
    session.send("set_held_slot", b"\1\0")
    assert session.transport.closing
    assert session.receiver.seen[-1] != ("set_held_slot", {"active_slot": 1})


TAG = b"\1" + wire.string("minecraft:block") + b"\1" + wire.string("minecraft:logs") + b"\1"
CONTROL = {  # state -> whole packets, by the official StreamCodecs of 26.4.1
    "login": {
        "login_disconnect": wire.string(json.dumps({"text": "bye"})),
        "key": bytes(8) + b"\0" + b"\2ab" + b"\1",
        "setup_compression": b"\x05",
        "login_finished": bytes(16) + wire.string("bot") + b"\1\1a\1b\1\1c" + bytes(16) + b"\0",
        "custom_query": b"\7" + wire.string("a:b"),
        "cookie_request": wire.string("a:b"),
    },
    "configuration": {
        "select_known_packs": b"\1\1a\1b\1c",
        "registry_data": wire.string("minecraft:chat_type") + b"\1" + wire.string("minecraft:chat") + b"\1\x0a\0",
        "code_of_conduct": wire.string("be nice"),
        "finish_configuration": b"",
    },
    "play": {
        "start_configuration": b"",
        "chunk_batch_finished": b"\1",
    },
}
COMMON = {
    "update_tags": TAG + b"\x07",
    "keep_alive": b"abcdefgh",
    "ping": b"abcd",
    "cookie_request": wire.string("a:b"),
    "resource_pack_push": bytes(16) + wire.string("http://a") + b"\0\1" + b"\1\x08\0\1a",
    "transfer": wire.string("example.org") + wire.varint(25565) + b"\1\1a\1b",
    "disconnect": b"\x08\0\1a",
}
CONTROL_CASES = [(state, name, body) for state, bodies in CONTROL.items()
                 for name, body in {**bodies, **({} if state == "login" else COMMON)}.items()]


ANSWERS = {  # what the official client sends back
    "custom_query": [("custom_query_answer", b"\7\0")],
    "cookie_request": [("cookie_response", wire.string("a:b") + b"\0")],
    "select_known_packs": [("select_known_packs", b"\0")],
    "code_of_conduct": [("accept_code_of_conduct", b"")],
    "finish_configuration": [("finish_configuration", b"")],
    "start_configuration": [("configuration_acknowledged", b"")],
    "chunk_batch_finished": [("chunk_batch_received", struct.pack(">f", 9.0))],
    "keep_alive": [("keep_alive", b"abcdefgh")],
    "ping": [("pong", b"abcd")],
    "resource_pack_push": [("resource_pack", bytes(16) + bytes([answer])) for answer in (3, 4, 0)],
}


@pytest.mark.parametrize("state,name,body", [case for case in CONTROL_CASES if case[1] != "login_finished"])
def test_answer(state, name, body):
    @in_loop
    def test():
        session = session_in(state)
        packet = wire.varint(gamedata.PACKET_IDS[state]["clientbound"][name]) + body
        session.connection.data_received(wire.varint(len(packet)) + packet)
        assert session.sent() == ANSWERS.get(name, [])
    test()


@pytest.mark.parametrize("options,compressed", [(b"\0", False), (b"\2", True)])
def test_compression_only_when_the_server_says_so(options, compressed):
    @in_loop
    def test():
        session = session_in("login")
        session.send("setup_compression", b"\5")
        body = CONTROL["login"]["login_finished"][:-1] + options
        packet = wire.varint(gamedata.PACKET_IDS["login"]["clientbound"]["login_finished"]) + body
        session.connection.data_received(wire.varint(len(packet)) + packet)
        assert (session.connection.threshold, session.connection.decoder.compressed) == (
            5 if compressed else None, compressed)
    test()


def session_in(state, broken=()):
    session = Session(broken)
    session.sent()
    if state != "login":
        session.send("login_finished", CONTROL["login"]["login_finished"])
        session.send("update_tags", TAG + b"\5")
    if state == "play":
        session.send("finish_configuration")
    return session


def what_it_knows(session):
    c = session.connection
    return (c.state, c.is_final, c.uuid, c.offered_threshold, c.threshold, c.decoder.compressed, dict(c.registries),
            dict(c.tags), c.signed_messages, c.playing_since, list(session.receiver.seen))


def test_every_packet_of_the_connection_is_tried():
    assert {name for _, name, _ in CONTROL_CASES} == set(control.READERS)


@pytest.mark.parametrize("state,name,body", CONTROL_CASES)
def test_packet_of_the_connection(state, name, body):
    """A whole one does something, except for data that are not needed."""
    @in_loop
    def test():
        session = session_in(state)
        before = what_it_knows(session)
        sent = session.send(name, body)
        assert sent or session.transport.closing or what_it_knows(session) != before
        assert name in ("key", "login_disconnect", "disconnect", "transfer") or not session.transport.closing
        assert not session.connection.broken
    test()


@pytest.mark.parametrize("broken", [False, True], ids=["first time", "again"])
@pytest.mark.parametrize("state,name,body", CONTROL_CASES)
def test_wrong_packet_of_the_connection_changes_nothing(state, name, body, broken):
    """It is too long or ends anywhere. In the game the bot connects again, but only once."""
    wrong = [body + b"\xff"] + [body[:i] for i in range(len(body))]
    if name == "custom_query":  # it ends with something of any length
        wrong = [body[:i] for i in range(len(body))]

    @in_loop
    def test():
        for data in wrong:
            session = session_in(state, {name} if broken else ())
            before = what_it_knows(session)
            assert session.send(name, data) == [], data
            assert what_it_knows(session) == before, data
            assert session.transport.closing == (state != "play" or not broken), data
    test()


@in_loop
def test_reason_that_is_not_json():
    session = session_in("login")
    session.send("login_disconnect", wire.string("bye"))
    assert session.transport.closing and not session.connection.is_final


@in_loop
def test_data_that_are_not_needed_have_to_be_right_too():
    session = session_in("configuration")
    biomes = wire.string("minecraft:worldgen/biome") + b"\1" + wire.string("minecraft:plains") + b"\0"
    session.send("registry_data", biomes)
    assert not session.transport.closing and not session.connection.registries
    session.send("registry_data", biomes + b"\xff")
    assert session.transport.closing


@in_loop
def test_the_game_goes_on_after_a_new_configuration():
    login = (b"\0\0\0\1" + b"\0" + b"\0" + b"\1\1\1" + b"\0\0\0" + b"\0" + wire.string("minecraft:overworld")
             + b"\0\0\0\0\0\0" + b"\0\0")
    session = Session().play()
    before = time.monotonic()
    session.send("login", login)
    since = session.connection.playing_since
    assert before <= since <= time.monotonic()
    session.send("start_configuration")
    session.send("finish_configuration")
    session.send("login", login)
    assert session.connection.playing_since == since


@in_loop
def test_keeps_registries():
    session = Session()
    session.sent()
    session.send("login_finished", bytes(16) + wire.string("bot") + b"\0" + bytes(16) + b"\0")
    session.send("registry_data", wire.string("minecraft:chat_type") + b"\2" + wire.string("minecraft:chat") + b"\0"
                 + wire.string("other") + b"\0")
    session.send("registry_data", wire.string("minecraft:painting_variant") + b"\0")
    assert session.connection.registries == {"minecraft:chat_type": [("minecraft:chat", None), ("other", None)]}


@pytest.mark.parametrize("body", [b"\x09", b""], ids=["cannot be applied", "cannot be decoded"])
def test_starts_again_when_the_world_is_wrong(body):
    @in_loop
    def once():
        session = Session().play()
        session.send("set_held_slot", body)
        assert session.transport.closing and not session.connection.is_final
        assert session.connection.broken == {"set_held_slot"}
        # the same in the next connection
        session = Session(broken=session.connection.broken).play()
        session.send("set_held_slot", body)
        assert not session.transport.closing
        session.send("set_held_slot", b"\3")
        assert session.receiver.seen[-1] == ("set_held_slot", {"active_slot": 3})
    once()


@pytest.mark.parametrize("reason,is_final", [("multiplayer.disconnect.banned", True), ("anything", False)])
def test_whether_to_come_back(reason, is_final):
    @in_loop
    def once():
        session = Session()
        session.send("login_disconnect", wire.string(json.dumps({"translate": reason})))
        assert session.transport.closing and session.connection.is_final == is_final
    once()


def signed_chat():
    return (b"\0" + bytes(16) + b"\0" + b"\1" + bytes(256) + wire.string("hi") + bytes(16) + b"\0" + b"\0" + b"\0"
            + b"\1" + b"\x08\0\0" + b"\0")


@in_loop
def test_acknowledges_signed_messages():
    session = Session().play()
    sent = [session.send("player_chat", signed_chat()) for _ in range(65)]
    assert sent == [[]] * 64 + [["chat_ack"]]
    assert session.receiver.seen[-1][1]["message"] == "hi"


def run_attempts(monkeypatch, seconds_in_game):
    """Delays before the attempts to connect, the last of which is final."""
    delays, clock = [], [100.0]

    async def connect(host, port, name, receiver, broken):
        made = connection.Connection(host, port, name, receiver, broken)
        played = seconds_in_game[len(delays)] if len(delays) < len(seconds_in_game) else None
        if played is None:
            made.is_final = True
        else:
            made.playing_since = clock[0]
            clock[0] += played
        return made

    async def sleep(seconds):
        delays.append(seconds)

    monkeypatch.setattr(connection, "connect", connect)
    monkeypatch.setattr(connection.asyncio, "sleep", sleep)
    monkeypatch.setattr(connection.time, "monotonic", lambda: clock[0])
    monkeypatch.setattr(connection.random, "uniform", lambda a, b: 1)
    asyncio.run(connection.stay_connected("example.org", 1, "bot", None))
    return delays


def test_waits_longer_and_longer(monkeypatch):
    assert run_attempts(monkeypatch, [1] * 6) == pytest.approx([0.27, 0.729, 1.9683, 5, 5, 5])


def test_comes_back_soon_after_a_long_game(monkeypatch):
    assert run_attempts(monkeypatch, [1, 1, 3600, 1]) == pytest.approx([0.27, 0.729, 0.27, 0.729])
