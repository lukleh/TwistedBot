import signal
import socket
import sys

import pytest
from conftest import BOT, FLOOR, HOST, PORT, STRANGER, WORKER, Process, join, wait_until
from player import Player

PROXY_PORT = 25600 + WORKER


def start_proxy(*args, serverport=PORT):
    program = [sys.executable, "proxy.py"]
    proxy = Process(program, "--serverport", str(serverport), "--proxyport", str(PROXY_PORT), *args)
    proxy.wait_for("Proxy ready")
    return proxy


@pytest.fixture
def proxy():
    proxy = start_proxy("--ignore_packets", "level_chunk_with_light", "play/serverbound/client_tick_end")
    yield proxy
    proxy.stop()


def test_shows_packets_of_two_clients(arena, proxy):
    bot = join(arena, port=PROXY_PORT)
    player = Player(HOST, PROXY_PORT, STRANGER)
    try:
        player.say("hello through the proxy")
        proxy.wait_for("message: hello through the proxy")
        proxy.wait_for("[CLIENT] id 0 login hello")
        proxy.wait_for("[SERVER] id 2 login login_finished")
        proxy.wait_for("configuration registry_data")
        proxy.wait_for("play move_player_pos_rot")
        # One client that leaves does not take the other one with it.
        player.close()
        wait_until(lambda: STRANGER not in arena.players())
        arena(f"tp {BOT} ~3.5 {FLOOR} 0.5")
        wait_until(lambda: arena.cell() == (3, FLOOR, 0))
        bot.wait_for("received location")
        assert BOT in arena.players()
    finally:
        bot.stop()
    proxy.stop()
    assert "play level_chunk_with_light\n" not in proxy.log
    statistics = proxy.log.partition("STATISTICS")[2]
    assert "play/clientbound/level_chunk_with_light" in statistics
    assert "play/serverbound/client_tick_end" in statistics
    assert "Traceback" not in proxy.log
    assert "passing it on without showing it" not in proxy.log


def test_filter(arena):
    proxy = start_proxy("--filter_packets", "set_health")
    bot = join(arena, port=PROXY_PORT)
    try:
        proxy.wait_for("health: 20.0")
    finally:
        bot.stop()
        proxy.stop()
    shown = [line for line in proxy.log.splitlines() if "[SERVER] id" in line or "[CLIENT] id" in line]
    assert shown and all(line.endswith("play set_health") for line in shown)


def test_closes_client_without_server():
    with socket.socket() as unused:
        unused.bind((HOST, 0))
        proxy = start_proxy(serverport=unused.getsockname()[1])
        try:
            with socket.create_connection((HOST, PROXY_PORT), timeout=5) as client:
                client.sendall(b"\x01\x00")
                proxy.wait_for("Server connection failed")
                assert client.recv(1) == b""
        finally:
            proxy.stop()


def test_bot_reconnects(arena, commander):
    """The connection breaks, there is nobody to connect to for a while, and then the bot is back and follows."""
    proxy = start_proxy("--filter_packets", "set_health")
    bot = join(arena, port=PROXY_PORT)
    try:
        commander.say("follow")
        wait_until(lambda: arena.distance(0.5, -8.5) < 3.5, what="the bot comes to the commander")
        proxy.stop()
        wait_until(lambda: BOT not in arena.players())
        bot.wait_for("Connection failed")
        proxy = start_proxy("--filter_packets", "set_health")
        wait_until(lambda: BOT in arena.players(), what="the bot connected again")
        arena(f"tp {commander.name} ~10.5 {FLOOR} 8.5")
        wait_until(lambda: arena.distance(10.5, 8.5) < 3.5,
                   what="the bot comes to the commander again")
        bot.process.send_signal(signal.SIGINT)
        assert bot.process.wait(10) == 0
    finally:
        print(bot.log)
        bot.stop()
        proxy.stop()
    assert "Traceback" not in bot.log
