"""The connection alone: it gets the bytes of a server and a receiver writes down what comes out."""

import asyncio
import json
import time

import pytest

from twistedbot import connection, gamedata, wire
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


@pytest.mark.parametrize("name,body", [
    ("update_tags", b"\0"), ("keep_alive", bytes(8)), ("ping", bytes(4)), ("chunk_batch_finished", b"\1"),
    ("resource_pack_push", bytes(16) + b"\0\0\0\0"), ("cookie_request", b"\1a"), ("start_configuration", b""),
])
def test_bytes_that_are_left_for_the_connection(name, body):
    """Also in what the connection answers itself."""
    @in_loop
    def test():
        session = Session().play()
        session.send(name, body)
        assert not session.transport.closing
        session = Session().play()
        session.send(name, body + b"\xff")
        assert session.transport.closing
    test()


@pytest.mark.parametrize("name,body", [
    ("select_known_packs", b"\1\1a\1b\1c"), ("code_of_conduct", b"\1a"), ("update_tags", b"\0"),
    ("registry_data", wire.string("minecraft:dimension_type") + b"\1\1a\0"),
])
def test_bytes_that_are_left_before_the_game(name, body):
    @in_loop
    def test():
        for more in (b"", b"\xff"):
            session = Session()
            session.sent()
            session.send("login_finished", bytes(16) + wire.string("bot") + b"\0" + bytes(16) + b"\0")
            session.send(name, body + more)
            assert session.transport.closing == bool(more)
    test()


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
