"""Connection to the server: login, configuration, and passing the packets of the game to the event handlers."""

import asyncio
import hashlib
import json
import random
import struct
import time
import uuid

from . import config, gamedata, logbot, packets, utils, wire
from .frames import FrameDecoder, encode

log = logbot.getlogger("PROTOCOL")

SILENCE_TIMEOUT = 30  # seconds; the server sends keep_alive every 15
CONNECT_TIMEOUT = 30
DELAY_GROWTH = 2.7
STABLE_AFTER = 30  # seconds in the game, after which the next reconnection does not have to wait
WIN_GAME = 4  # among the types of game_event
COMPRESSION = 2  # among the options of login_finished
CHUNKS_PER_TICK = 9.0
CHAT_TYPES = {"minecraft:chat", "minecraft:msg_command_incoming"}
UNREPORTED_MESSAGES = 64  # signed messages received, after which the server wants to know about them
# answers to a resource pack: accepted, downloaded, loaded
RESOURCE_PACK_ANSWERS = (3, 4, 0)

# Reasons to be disconnected that would only repeat
FATAL_REASONS = {f"multiplayer.disconnect.{reason}" for reason in (
    "banned", "banned.reason", "banned_ip.reason", "duplicate_login", "incompatible", "ip_banned", "kicked",
    "name_taken", "not_whitelisted", "outdated_client", "outdated_server", "unverified_username",
)}


def offline_uuid(name):
    """Identity that servers in offline mode give to a player."""
    digest = bytearray(hashlib.md5(b"OfflinePlayer:" + name.encode()).digest())
    digest[6] = digest[6] & 0x0F | 0x30
    digest[8] = digest[8] & 0x3F | 0x80
    return uuid.UUID(bytes=bytes(digest))


class MineCraftProtocol(asyncio.Protocol):
    def __init__(self, world, factory):
        self.world = world
        self.factory = factory
        self.closed = asyncio.get_running_loop().create_future()  # gets the error, or None
        self.state = "handshake"
        self.decoder = FrameDecoder()
        self.offered_threshold = None
        self.threshold = None  # not None when the compression is on
        self.uuid = None
        self.dimension_types = []
        self.chat_types = []
        self.signed_messages = 0

    # ---- connection

    def connection_made(self, transport):
        self.transport = transport
        self.silence = utils.do_later(SILENCE_TIMEOUT, self.on_silence)
        self.world.protocol = self
        self.world.eventregister.fire("on_connection_made")
        self.send("intention", packets.intention(gamedata.PROTOCOL, self.world.server_host, self.world.server_port))
        self.state = "login"
        name = self.world.bot.name
        self.send("hello", wire.string(name) + offline_uuid(name).bytes)

    def on_silence(self):
        log.msg(f"Nothing came from the server for {SILENCE_TIMEOUT} seconds, disconnecting")
        self.transport.abort()

    def connection_lost(self, error):
        self.silence.cancel()
        self.world.eventregister.fire("on_connection_lost")
        if not self.closed.cancelled():  # when the program ends
            self.closed.set_result(error)

    def data_received(self, data):
        self.silence.cancel()
        self.silence = utils.do_later(SILENCE_TIMEOUT, self.on_silence)
        self.decoder.feed(data)
        try:
            while (packet := self.decoder.next_packet()) is not None:
                self.packet_received(*packet)
                if self.transport.is_closing():
                    return
        except wire.WireError as e:
            log.err(e, "cannot understand the server, disconnecting")
            self.transport.close()

    def send(self, name, body=b""):
        if config.DEBUG:
            log.msg(f"sent {name} {body[:40].hex()}")
        self.transport.write(encode(self.state, name, body, self.threshold))

    def packet_received(self, packet_id, reader):
        name = gamedata.PACKET_NAMES[self.state]["clientbound"].get(packet_id)
        if name is None:
            raise wire.WireError(f"unknown packet {packet_id} in {self.state}")
        if config.DEBUG:
            log.msg(f"received {name}, {reader.remaining} bytes")
        handler = getattr(self, f"{self.state}_{name}", None)
        if handler is None and self.state != "login":
            handler = getattr(self, f"common_{name}", None)
        if handler is not None:
            handler(reader)
        elif self.state == "play" and name in packets.CLIENTBOUND:
            try:
                arguments = packets.CLIENTBOUND[name](reader)
            except Exception as e:  # the next packet starts at a known place
                log.err(e, f"cannot decode {name}")
                return
            self.world.eventregister.fire(f"on_{name}", **arguments)

    def disconnected(self, component):
        reason = component.get("translate") if isinstance(component, dict) else None
        log.msg(f"Server kicked me out with message: {wire.plain_text(component)}")
        if reason in FATAL_REASONS:
            self.factory.give_up()
        self.transport.close()

    # ---- login

    def login_login_disconnect(self, r):
        self.disconnected(json.loads(r.string()))

    def login_key(self, r):
        log.msg("The server is in online mode, which the bot does not support")
        self.factory.give_up()
        self.transport.close()

    def login_setup_compression(self, r):
        self.offered_threshold = r.varint()

    def login_login_finished(self, r):
        self.uuid = r.uuid()
        packets.game_profile(r)
        r.uuid()  # session
        options = r.u8()
        self.send("login_acknowledged")
        if options & COMPRESSION:
            self.threshold = self.offered_threshold
            self.decoder.compressed = True
        self.state = "configuration"
        self.send("client_information", packets.client_information(config.LOCALE, config.VIEW_DISTANCE))
        self.send("custom_payload", wire.string("minecraft:brand") + wire.string("twistedbot"))

    def login_custom_query(self, r):
        self.send("custom_query_answer", wire.varint(r.varint()) + wire.boolean(False))

    def login_cookie_request(self, r):
        self.common_cookie_request(r)

    # ---- configuration

    def configuration_select_known_packs(self, r):
        """Knowing none makes the server send all the data."""
        self.send("select_known_packs", wire.varint(0))

    def configuration_registry_data(self, r):
        registry = r.string()
        if registry == "minecraft:dimension_type":
            self.dimension_types = [data for _, data in self.registry_entries(r)]
        elif registry == "minecraft:chat_type":
            self.chat_types = [name for name, _ in self.registry_entries(r)]

    @staticmethod
    def registry_entries(r):
        return r.list(lambda: (r.string(), r.optional(r.nbt)))

    def configuration_code_of_conduct(self, r):
        self.send("accept_code_of_conduct")

    def configuration_finish_configuration(self, r):
        self.send("finish_configuration")
        self.state = "play"

    # ---- configuration and play

    def common_keep_alive(self, r):
        self.send("keep_alive", r.rest())

    def common_ping(self, r):
        self.send("pong", r.rest())

    def common_cookie_request(self, r):
        self.send("cookie_response", wire.string(r.string()) + wire.boolean(False))

    def common_resource_pack_push(self, r):
        pack = r.uuid().bytes
        for answer in RESOURCE_PACK_ANSWERS:
            self.send("resource_pack", pack + wire.varint(answer))

    def common_transfer(self, r):
        log.msg(f"The server sends me to another server, {r.string()}:{r.varint()}, which the bot does not support")
        self.factory.give_up()
        self.transport.close()

    def common_disconnect(self, r):
        self.disconnected(r.nbt())

    # ---- play

    def play_start_configuration(self, r):
        self.world.logged_in = False
        self.send("configuration_acknowledged")
        self.state = "configuration"

    def play_login(self, r):
        self.signed_messages = 0
        utils.do_later(STABLE_AFTER, self.on_stable)
        self.world.eventregister.fire("on_login", **packets.login(r))

    def on_stable(self):
        """Not earlier, otherwise the bot would come back several times a second to a server that kicks it."""
        if self.world.protocol is self and not self.factory.gave_up:
            self.factory.reset_delay()

    def play_game_event(self, r):
        """After the first way out of the End the server waits until the player has seen the credits."""
        if r.u8() == WIN_GAME:
            self.send("client_command", b"\x00")

    def play_chunk_batch_finished(self, r):
        self.send("chunk_batch_received", struct.pack(">f", CHUNKS_PER_TICK))

    def play_player_chat(self, r):
        chat = packets.player_chat(r)
        if chat["signed"]:
            self.signed_messages += 1
            if self.signed_messages > UNREPORTED_MESSAGES:
                self.send("chat_ack", wire.varint(self.signed_messages))
                self.signed_messages = 0
        self.world.eventregister.fire("on_player_chat", **chat)
        chat_type = chat["chat_type"]
        if chat["sender"] != self.uuid and 0 <= chat_type < len(self.chat_types) \
                and self.chat_types[chat_type] in CHAT_TYPES:
            self.world.eventregister.fire(
                "on_chat", sender=self.world.players.get(chat["sender"]), message=chat["message"])

    def send_chat(self, message):
        """Write to the public chat."""
        self.send("chat", packets.chat(utils.printable(message), int(time.time() * 1000), self.signed_messages))
        self.signed_messages = 0

    def send_command(self, command):
        """Run a command of the server, given without the slash."""
        self.send("chat_command", wire.string(utils.printable(command)))


class MineCraftFactory:
    """Connects again and again, until it would not help."""

    def __init__(self, world):
        self.world = world
        self.world.factory = self
        self.delay = config.CONNECTION_INITIAL_DELAY
        self.gave_up = False

    def give_up(self):
        """Connecting again would end the same way."""
        self.gave_up = True

    def reset_delay(self):
        self.delay = config.CONNECTION_INITIAL_DELAY

    async def run(self):
        while True:
            await self.connect()
            if self.gave_up:
                log.msg("Not connecting again")
                return
            self.delay = min(self.delay * DELAY_GROWTH, config.CONNECTION_MAX_DELAY)
            await asyncio.sleep(self.delay * random.uniform(0.9, 1.1))  # not everyone at once after a restart

    async def connect(self):
        """Until the connection ends."""
        host, port = self.world.server_host, self.world.server_port
        log.msg(f"started connecting to {host}:{port}")
        try:
            async with asyncio.timeout(CONNECT_TIMEOUT):
                transport, protocol = await asyncio.get_running_loop().create_connection(
                    lambda: MineCraftProtocol(self.world, self), host, port)
        except OSError as e:
            log.msg(f"Connection failed, reason: {str(e) or 'no answer'}")
            return
        log.msg(f"connected to {host}:{port}")
        try:
            error = await protocol.closed
        finally:
            transport.close()
        log.msg(f"Connection lost, reason: {error or 'closed'}")
