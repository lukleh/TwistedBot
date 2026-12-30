"""The bot and the proxy as a user starts them, against a server made of a socket. For what a real server does rarely.

The packets sent here have the layout of the official server.
"""

import asyncio
import json
import os
import random
import signal
import socket
import struct
import subprocess
import sys
import threading
import time
from pathlib import Path

import pytest
from builder import NO_LIGHT

from twistedbot import connection, gamedata, proxy, proxy_processors, wire
from twistedbot.frames import FrameDecoder

ROOT = Path(__file__).parents[2]
HOST = "127.0.0.1"


def frame(state, direction, name, body=b""):
    packet = wire.varint(gamedata.PACKET_IDS[state][direction][name]) + body
    return wire.varint(len(packet)) + packet


def nbt_text(text):
    return b"\x08" + struct.pack(">H", len(text)) + text.encode()


class Peer:
    """The other end of a connection: sends packets and waits for those that come."""

    def __init__(self, connection, direction):
        self.socket = connection
        self.socket.settimeout(15)
        self.direction = direction
        self.state = "handshake"
        self.decoder = FrameDecoder()

    def send(self, name, body=b""):
        other = {"serverbound": "clientbound", "clientbound": "serverbound"}[self.direction]
        self.socket.sendall(frame(self.state, other, name, body))

    def expect(self, name):
        """Body of the next packet with the name. The names of those before it are in self.skipped."""
        self.skipped = []
        while True:
            while (packet := self.decoder.next_packet()) is not None:
                came = gamedata.PACKET_NAMES[self.state][self.direction][packet[0]]
                if came == name:
                    return packet[1].rest()
                self.skipped.append(came)
            data = self.socket.recv(65536)
            assert data, f"closed instead of sending {name}"
            self.decoder.feed(data)

    def is_closed(self):
        try:
            while self.socket.recv(65536):
                pass
        except ConnectionResetError:
            pass
        return True


class Program:
    def __init__(self, *args, cwd=ROOT, **kwargs):
        self.lines = []
        self.process = subprocess.Popen([sys.executable, *args], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                        stderr=subprocess.STDOUT, encoding="utf-8", cwd=cwd, **kwargs)
        threading.Thread(target=lambda: self.lines.extend(iter(self.process.stdout.readline, "")), daemon=True).start()

    @property
    def log(self):
        return "".join(list(self.lines))

    def wait_for(self, text):
        end = time.monotonic() + 15
        while text not in self.log:
            assert time.monotonic() < end, f"no {text!r} in\n{self.log}"
            time.sleep(0.02)

    def stop(self):
        self.process.terminate()
        self.process.wait(10)


@pytest.fixture
def listener():
    with socket.create_server((HOST, 0)) as listener:
        listener.settimeout(15)
        yield listener


@pytest.fixture
def programs():
    programs = []

    def start(*args, **kwargs):
        programs.append(Program(*args, **kwargs))
        return programs[-1]
    yield start
    for program in programs:
        program.stop()


def accept(listener):
    server = Peer(listener.accept()[0], "serverbound")
    server.expect("intention")
    server.state = "login"
    return server


def configure(server):
    server.expect("hello")
    server.send("login_finished", bytes(16) + wire.string("twistedbot") + b"\0" + bytes(16) + b"\0")
    server.expect("login_acknowledged")
    server.state = "configuration"
    server.expect("client_information")


def enter_game(server, ticks=True):
    configure(server)
    dimension = wire.varint(0) + wire.string("minecraft:overworld")
    server.send("registry_data", wire.string("minecraft:dimension_type") + b"\x01" + wire.string("overworld")
                + b"\x01" + b"\x0a" + b"\x03" + struct.pack(">H", 5) + b"min_y" + struct.pack(">i", -64) + b"\0")
    server.send("finish_configuration")
    server.expect("finish_configuration")
    server.state = "play"
    server.send("login", struct.pack(">i", 1) + b"\0" + b"\0" + b"\x01\x01\x01" + b"\0\0\0" + dimension
                + b"\0\0\0\0\0\0" + b"\0\0")
    if ticks:
        server.expect("client_tick_end")


def chunk_with(number):
    """A chunk with one section and two kinds of blocks, 0 and 1. The last block is the number."""
    longs = struct.pack(">256Q", *[0x1111111111111111] * 255, number << 60 | 0x111111111111111)
    section = b"\0\1\0\0" + b"\x04\x02\x00\x01" + longs + b"\0\0"
    return struct.pack(">ii", 0, 0) + b"\0" + wire.varint(len(section)) + section + b"\0" + NO_LIGHT


def start_bot(programs, listener, *args, **kwargs):
    return programs(str(ROOT / "bot.py"), "--serverport", str(listener.getsockname()[1]), *args, **kwargs)


# ---- bot

@pytest.mark.parametrize("reason", [
    "not_whitelisted", "outdated_client", "incompatible", "banned.reason", "duplicate_login",
])
def test_bot_ends_when_not_welcome(programs, listener, reason):
    """Even when the server forgets to close the connection."""
    bot = start_bot(programs, listener)
    server = accept(listener)
    server.send("login_disconnect", wire.string(json.dumps({"translate": f"multiplayer.disconnect.{reason}"})))
    assert bot.process.wait(10) == 1
    assert reason in bot.log


def test_bot_ends_in_online_mode(programs, listener):
    bot = start_bot(programs, listener)
    accept(listener).send("key", wire.string("") + b"\x01\0" + b"\x01\0" + b"\x01")
    assert bot.process.wait(10) == 1
    assert "online mode" in bot.log


def test_bot_returns_after_other_reasons(programs, listener):
    start_bot(programs, listener)
    accept(listener).send("login_disconnect", wire.string(json.dumps({"text": "restarting"})))
    accept(listener).expect("hello")


def test_reads_nothing_after_a_kick(programs, listener):
    bot = start_bot(programs, listener)
    server = accept(listener)
    server.socket.sendall(frame("login", "clientbound", "login_disconnect", wire.string(json.dumps({"text": "bye"})))
                          + b"\x02\xff\x7f")  # no packet has this number
    accept(listener)
    assert "bye" in bot.log
    assert "cannot understand the server" not in bot.log


def test_answers_during_configuration(programs, listener):
    start_bot(programs, listener)
    server = accept(listener)
    configure(server)
    server.send("ping", b"\1\2\3\4")
    assert server.expect("pong") == b"\1\2\3\4"
    server.send("cookie_request", wire.string("a:b"))
    assert server.expect("cookie_response") == wire.string("a:b") + b"\0"
    server.send("resource_pack_push", bytes(range(16)) + wire.string("http://localhost") + wire.string("") + b"\1\0")
    assert [server.expect("resource_pack") for _ in range(3)] == [bytes(range(16)) + bytes([n]) for n in (3, 4, 0)]
    server.send("finish_configuration")
    server.expect("finish_configuration")
    server.state = "play"
    server.send("start_configuration")
    server.expect("configuration_acknowledged")
    server.state = "configuration"
    server.send("keep_alive", bytes(8))
    assert server.expect("keep_alive") == bytes(8)


def test_accepts_the_code_of_conduct(programs, listener):
    start_bot(programs, listener)
    server = accept(listener)
    configure(server)
    server.send("code_of_conduct", wire.string("be nice"))
    assert server.expect("accept_code_of_conduct") == b""


def test_bot_ends_when_sent_to_another_server(programs, listener):
    bot = start_bot(programs, listener)
    server = accept(listener)
    configure(server)
    server.send("transfer", wire.string("example.org") + wire.varint(25565))
    assert bot.process.wait(10) == 1
    assert "example.org:25565" in bot.log


@pytest.mark.parametrize("name,body", [
    ("set_health", b"\0"),  # for the bot
    ("game_event", b""),  # for the connection itself
    ("block_update", bytes(8) + wire.varint(gamedata.STATE_COUNT)),  # no such block
    ("level_chunk_with_light", chunk_with(2)),  # there are only 0 and 1 in the palette
])
def test_packet_it_cannot_decode(programs, listener, name, body):
    """The bot does not know what it has missed, so it connects again. But it does not do that forever."""
    bot = start_bot(programs, listener)
    first = accept(listener)
    enter_game(first)
    first.send(name, body)
    assert first.is_closed()
    server = accept(listener)
    enter_game(server)
    server.send(name, body)
    server.send("system_chat", nbt_text("still here") + b"\0")
    bot.wait_for("server: still here")
    assert bot.log.count(f"cannot process {name}") == 2
    server.send("ping", b"\1\2\3\4")
    assert server.expect("pong") == b"\1\2\3\4"


def test_chunk_with_good_blocks(programs, listener):
    bot = start_bot(programs, listener)
    server = accept(listener)
    enter_game(server)
    server.send("level_chunk_with_light", chunk_with(1))
    server.send("ping", b"\1\2\3\4")
    assert server.expect("pong") == b"\1\2\3\4"
    assert "cannot process" not in bot.log


def test_leaves_when_the_stream_is_broken(programs, listener):
    """What follows cannot be found, so only a new connection helps."""
    bot = start_bot(programs, listener)
    server = accept(listener)
    enter_game(server)
    server.socket.sendall(b"\x02\xff\x7f")  # no packet has this number
    start = time.monotonic()
    assert server.is_closed()
    assert time.monotonic() - start < 10  # not only because of the silence
    accept(listener)
    assert "cannot understand the server" in bot.log


def test_watches_the_credits(programs, listener):
    """Only type 4 of game_event is about them; 1 is the start of rain."""
    start_bot(programs, listener)
    server = accept(listener)
    enter_game(server)
    server.send("game_event", b"\x01" + struct.pack(">f", 0))
    server.send("ping", b"\1\2\3\4")
    server.expect("pong")
    assert "client_command" not in server.skipped
    server.send("game_event", b"\x04" + struct.pack(">f", 1))
    assert server.expect("client_command") == b"\0"


@pytest.mark.parametrize("place", ["botentity.BotEntity.tick", "behavior_tree.BehaviorTree.check_new_command"])
def test_error_in_the_game_is_a_failure(programs, listener, place):
    """Whoever starts the bot can see that it has not ended on its own."""
    code = f"""
import twistedbot.botentity, twistedbot.cli
def broken(self):
    raise ValueError("mine")
twistedbot.botentity.BotEntity.is_ready = True
twistedbot.{place} = broken
twistedbot.cli.main()"""
    bot = programs("-c", code, "--serverport", str(listener.getsockname()[1]))
    server = accept(listener)
    enter_game(server, ticks=False)
    assert bot.process.wait(10) == 1
    assert "ValueError: mine" in bot.log


def test_error_of_a_behaviour_is_not_the_fault_of_a_packet(programs, listener):
    """The bot cancels what it does when the server sends it elsewhere."""
    code = """
import twistedbot.behavior_tree as t, twistedbot.cli
class Broken(t.Idle):
    def cancel(self):
        raise ValueError("mine")
t.BehaviorTree.check_new_command = lambda self: None
t.BehaviorTree.tick = lambda self: None
prepare = t.BehaviorTree.__init__
def init(self, world, bot):
    prepare(self, world, bot)
    world.bot = bot
    self.bqueue.append(Broken(world))
t.BehaviorTree.__init__ = init
twistedbot.cli.main()"""
    bot = programs("-c", code, "--serverport", str(listener.getsockname()[1]))
    enter_game(accept(listener), ticks=False)
    assert bot.process.wait(10) == 1
    assert "ValueError: mine" in bot.log
    assert "cannot process" not in bot.log


def test_interrupted_bot_has_not_failed(programs, listener):
    bot = start_bot(programs, listener)
    accept(listener)
    bot.process.send_signal(signal.SIGTERM)
    assert bot.process.wait(10) == 0


def test_silent_server_is_left(programs, listener):
    code = "import twistedbot.connection as n, twistedbot.cli as c; n.SILENCE_TIMEOUT = 1; c.main()"
    bot = programs("-c", code, "--serverport", str(listener.getsockname()[1]))
    first = accept(listener)
    configure(first)
    for i in range(8):  # not silent
        time.sleep(0.25)
        first.send("ping", struct.pack(">i", i))
        assert first.expect("pong") == struct.pack(">i", i)
    assert "Nothing came" not in bot.log
    accept(listener)
    assert "Nothing came from the server" in bot.log
    assert first.is_closed()


def test_waits_longer_after_repeated_kicks(programs, listener):
    """Getting into the game must not make the next attempt immediate."""
    start_bot(programs, listener)
    times = []
    for _ in range(5):
        server = accept(listener)
        times.append(time.monotonic())
        enter_game(server)
        server.send("disconnect", nbt_text("no"))
        assert server.is_closed()
    assert times[4] - times[3] > 0.8


def test_console_survives_a_long_line(programs, listener):
    bot = start_bot(programs, listener)
    accept(listener)
    bot.wait_for("connected to")
    for line in ("x" * 20000, "x" * 200000, "nonsense"):
        bot.process.stdin.write(line + "\n")
        bot.process.stdin.flush()
    bot.wait_for("possible command >nonsense<")
    assert "possible command >x" not in bot.log


def test_console_reads_what_comes_in_pieces(programs, listener):
    bot = start_bot(programs, listener)
    accept(listener)
    bot.wait_for("connected to")
    for piece in ("non", "sense\nfool", "ish\n"):
        bot.process.stdin.write(piece)
        bot.process.stdin.flush()
        time.sleep(0.1)
    bot.wait_for("possible command >foolish<")
    assert "possible command >nonsense<" in bot.log


def test_goes_on_without_a_console(programs, listener):
    bot = start_bot(programs, listener)
    accept(listener)
    bot.process.stdin.close()
    bot.wait_for("terminal chat has ended")
    accept(listener).expect("hello")
    assert "Traceback" not in bot.log
    assert bot.log.count("terminal chat has ended") == 1


def test_leaves_the_terminal_as_it_was(listener):
    """The output often goes to the same terminal, and there every write has to succeed."""
    ours, theirs = os.openpty()
    try:
        bot = subprocess.Popen([sys.executable, "bot.py", "--serverport", str(listener.getsockname()[1])], cwd=ROOT,
                               stdin=theirs, stdout=subprocess.DEVNULL)
        try:
            accept(listener).expect("hello")
            assert os.get_blocking(theirs)
        finally:
            bot.terminate()
            assert bot.wait(10) == 0
    finally:
        os.close(ours)
        os.close(theirs)


def test_does_not_wait_forever_for_a_connection(monkeypatch, caplog):
    """Some firewalls do not answer at all."""
    async def connect():
        loop = asyncio.get_running_loop()
        monkeypatch.setattr(loop, "create_connection", lambda *args: asyncio.sleep(60))
        await asyncio.wait_for(connection.connect("localhost", 1, "bot", None, set()), 5)
    monkeypatch.setattr(connection, "CONNECT_TIMEOUT", 0.05)
    asyncio.run(connect())
    assert "Connection failed, reason: no answer" in caplog.text


@pytest.mark.parametrize("port", ["0", "-5", "99999", "abc"])
@pytest.mark.parametrize("script,option", [
    ("bot.py", "--serverport"), ("proxy.py", "--serverport"), ("proxy.py", "--proxyport"),
])
def test_wrong_port(programs, script, option, port):
    program = programs(str(ROOT / script), f"{option}={port}")
    assert program.process.wait(10) == 2


# ---- log

@pytest.mark.parametrize("script", ["bot.py", "proxy.py"])
def test_log_file(programs, listener, tmp_path, script):
    option = "--serverport" if script == "bot.py" else "--proxyport"
    with socket.socket() as unused:
        unused.bind((HOST, 0))
        port = str((listener if script == "bot.py" else unused).getsockname()[1])
    program = programs(str(ROOT / script), "--log2file", option, port, cwd=tmp_path)
    program.wait_for("connected to" if script == "bot.py" else "Proxy ready")
    file, = tmp_path.iterdir()
    assert ("connected to" if script == "bot.py" else "Proxy ready") in file.read_text("utf-8")


@pytest.mark.parametrize("script", ["bot.py", "proxy.py"])
def test_log_file_that_cannot_be_created(programs, tmp_path, script):
    tmp_path.chmod(0o500)
    refused = programs(str(ROOT / script), "--log2file", cwd=tmp_path)
    assert refused.process.wait(10) == 1


def test_character_unknown_to_the_terminal(programs, listener):
    bot = start_bot(programs, listener, env={**os.environ, "PYTHONIOENCODING": "ascii"})
    accept(listener).send("login_disconnect", wire.string(json.dumps({"text": "bye 你"})))
    bot.wait_for(r"bye \u4f60")
    assert "Traceback" not in bot.log


# ---- proxy

@pytest.fixture
def through_proxy(programs, listener):
    """Starts the proxy and returns it with a client and the server connected through it."""
    def start(*args, code=None):
        with socket.socket() as unused:
            unused.bind((HOST, 0))
            port = unused.getsockname()[1]
        proxy = programs(*(["-c", code] if code else [str(ROOT / "proxy.py")]), "--proxyport", str(port),
                         "--serverport", str(listener.getsockname()[1]), *args)
        proxy.wait_for("Proxy ready")
        client = Peer(socket.create_connection((HOST, port), timeout=15), "clientbound")
        server = Peer(listener.accept()[0], "serverbound")
        return proxy, client, server
    return start


def intention(client, server, phase, number):
    client.send("intention", wire.varint(gamedata.PROTOCOL) + wire.string("localhost") + b"\0\1" + bytes([number]))
    server.expect("intention")
    client.state = server.state = phase


def test_proxy_shows_status(through_proxy):
    proxy, client, server = through_proxy()
    intention(client, server, "status", 1)
    client.send("status_request")
    server.expect("status_request")
    server.send("status_response", wire.string("{}"))
    client.expect("status_response")
    proxy.wait_for("status status_response")


def test_proxy_passes_encrypted_data(through_proxy):
    proxy, client, server = through_proxy()
    intention(client, server, "login", 2)
    server.send("key", wire.string("") + b"\x01\0" + b"\x01\0" + b"\x01")
    client.expect("key")
    noise = bytes(range(256)) * 40
    client.socket.sendall(noise)
    server.socket.sendall(noise[::-1])
    for peer, data in ((server, noise), (client, noise[::-1])):
        received = b""
        while len(received) < len(data):
            received += peer.socket.recv(65536)
        assert received == data
    assert "going to be encrypted" in proxy.log
    assert "Traceback" not in proxy.log


def test_proxy_goes_on_after_error_in_processor(through_proxy):
    code = """
import twistedbot.proxy as p, twistedbot.proxy_processors.default as d
old = d.process_packet
def process(source, state, name, packet_id, body):
    if name == "status_request":
        raise ValueError("mine")
    old(source, state, name, packet_id, body)
d.process_packet = process
p.main()"""
    proxy, client, server = through_proxy(code=code)
    intention(client, server, "status", 1)
    client.send("status_request")
    client.send("ping_request", bytes(8))
    proxy.wait_for("status ping_request")
    assert "ValueError: mine" in proxy.log


@pytest.mark.parametrize("broken", ["server", "client"])
def test_proxy_closes_the_slow_side(through_proxy, broken):
    """One side sends more than the other reads, and then its connection breaks."""
    proxy, client, server = through_proxy()
    fast, slow = (server, client) if broken == "server" else (client, server)
    fast.socket.settimeout(1)
    try:
        while True:
            fast.socket.sendall(bytes(65536))
    except TimeoutError:
        pass
    fast.socket.setsockopt(socket.SOL_SOCKET, socket.SO_LINGER, struct.pack("ii", 1, 0))
    fast.socket.close()
    time.sleep(0.2)
    slow.socket.sendall(b"\x01\x00")
    proxy.wait_for(f"Lost connection from {broken}")
    assert slow.is_closed()


def test_proxy_without_a_server(programs):
    """The client is not cut off, although it has sent something that nobody has read."""
    with socket.socket() as nobody, socket.socket() as unused:
        nobody.bind((HOST, 0))
        unused.bind((HOST, 0))
        port = unused.getsockname()[1]
        unused.close()
        proxy = programs(str(ROOT / "proxy.py"), "--proxyport", str(port),
                         "--serverport", str(nobody.getsockname()[1]))
        proxy.wait_for("Proxy ready")
        with socket.create_connection((HOST, port), timeout=15) as client:
            client.sendall(b"\x01\x00")
            assert client.recv(1) == b""
        assert "Server connection failed" in proxy.log
        proxy.process.send_signal(signal.SIGINT)
        assert proxy.process.wait(10) == 0
    assert "STATISTICS" in proxy.log and "Traceback" not in proxy.log


SLOW_SERVER = """
import asyncio, os, sys, twistedbot.proxy as p
connect = asyncio.open_connection
async def slow(*args):
    try:
        while not os.path.exists(FILE):
            await asyncio.sleep(0.02)
    except asyncio.CancelledError:
        print("gave up", flush=True)
        raise
    return await connect(*args)
asyncio.open_connection = slow
p.CONNECT_TIMEOUT = 3
p.main()"""


@pytest.fixture
def waiting_proxy(programs, listener, tmp_path):
    """The proxy with a client, connected to the server only after the file is made."""
    file = tmp_path / "connect"
    with socket.socket() as unused:
        unused.bind((HOST, 0))
        port = unused.getsockname()[1]
    proxy = programs("-c", f"FILE = {str(file)!r}" + SLOW_SERVER, "--proxyport", str(port),
                     "--serverport", str(listener.getsockname()[1]))
    proxy.wait_for("Proxy ready")
    return proxy, Peer(socket.create_connection((HOST, port), timeout=15), "clientbound"), file


def test_proxy_gives_up_a_server_that_does_not_answer(waiting_proxy):
    proxy, client, _ = waiting_proxy
    proxy.wait_for("Server connection failed: no answer")
    proxy.wait_for("gave up")
    assert client.is_closed()


def test_proxy_keeps_what_the_client_sends_early(waiting_proxy, listener):
    proxy, client, file = waiting_proxy
    data = random.randbytes(5_000_000)
    sender = threading.Thread(target=client.socket.sendall, args=[data])
    sender.start()
    time.sleep(0.2)
    file.touch()
    server = listener.accept()[0]
    server.settimeout(10)
    received = b""
    while len(received) < len(data):
        part = server.recv(65536)
        assert part, f"closed after {len(received)} bytes"
        received += part
    sender.join(10)
    assert received == data


def test_proxy_start_mistakes(programs, listener):
    taken = programs(str(ROOT / "proxy.py"), "--proxyport", str(listener.getsockname()[1]))
    assert taken.process.wait(10) == 1
    missing = programs(str(ROOT / "proxy.py"), "--processor", "nope")
    assert missing.process.wait(10) == 2
    time.sleep(0.1)
    assert "in use" in taken.log and "Traceback" not in taken.log
    assert "no module twistedbot.proxy_processors.nope" in missing.log and "Traceback" not in missing.log


def test_error_in_processor_is_shown(monkeypatch, tmp_path):
    """And not only that the argument is wrong."""
    (tmp_path / "broken.py").write_text('int("abc")')
    monkeypatch.setattr(proxy_processors, "__path__", [str(tmp_path)])
    with pytest.raises(ValueError, match="abc"):
        proxy.parse_args(["--processor", "broken"])


def test_server_for_tests_is_only_local():
    """It has no accounts and a public password for RCON."""
    path = Path(__file__).parent.parent / "e2e" / "server.properties"
    assert "server-ip=127.0.0.1" in path.read_text().splitlines()
