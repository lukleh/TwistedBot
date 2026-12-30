"""Connection to the server: login, configuration, and what has to be answered at once.

It knows nothing about the bot. What the server says about the game goes decoded to a receiver, which has
    connected(connection)   the connection can be used for sending, once the game starts
    packet(name, fields)    a packet of the game, one of packets.CLIENTBOUND
    game_left()             the server configures the player again, the game goes on with the next login
    disconnected()
"""

import asyncio
import hashlib
import random
import struct
import time
import uuid

from . import config, control, gamedata, logbot, packets, utils, wire
from .frames import FrameDecoder, encode

log = logbot.getlogger("PROTOCOL")

SILENCE_TIMEOUT = 30  # seconds; the server sends keep_alive every 15
CONNECT_TIMEOUT = 30
DELAY_GROWTH = 2.7
STABLE_AFTER = 30  # seconds in the game, after which the next reconnection does not have to wait
WIN_GAME = 4  # among the types of game_event
COMPRESSION = 2  # among the options of login_finished
CHUNKS_PER_TICK = 9.0
# The others are not needed yet. The numbers of their entries depend on the server, the name is the first of an entry.
REGISTRIES = {f"minecraft:{name}" for name in (
    "dimension_type", "chat_type", "world_clock", "damage_type", "enchantment")}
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


class Connection(asyncio.Protocol):
    def __init__(self, host, port, name, receiver, broken):
        """In broken are the names of packets that have already caused a new connection."""
        self.host = host
        self.port = port
        self.name = name
        self.receiver = receiver
        self.broken = broken
        self.is_final = False  # connecting again would end the same way
        self.playing_since = None
        self.closed = asyncio.get_running_loop().create_future()  # gets the error, or None
        self.state = "handshake"
        self.decoder = FrameDecoder()
        self.offered_threshold = None
        self.threshold = None  # not None when the compression is on
        self.uuid = None
        self.registries = {}  # name -> [(name of the entry, its data)]
        self.tags = {}  # registry -> name of the tag -> numbers of what is in it
        self.signed_messages = 0

    # ---- connection

    def connection_made(self, transport):
        self.transport = transport
        self.silence = utils.do_later(SILENCE_TIMEOUT, self.on_silence)
        self.receiver.connected(self)
        self.send("intention", packets.intention(gamedata.PROTOCOL, self.host, self.port))
        self.state = "login"
        self.send("hello", wire.string(self.name) + offline_uuid(self.name).bytes)

    def on_silence(self):
        log.msg(f"Nothing came from the server for {SILENCE_TIMEOUT} seconds, disconnecting")
        self.transport.abort()

    def connection_lost(self, error):
        self.silence.cancel()
        self.receiver.disconnected()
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
        if self.state == "play":
            self.game_packet(name, reader)
        elif name in control.READERS:
            self.handle(name, read(control.READERS[name], reader))

    def handle(self, name, fields):
        """A packet of control.READERS, for example ping by on_ping."""
        getattr(self, f"on_{name}")(**fields)

    def game_packet(self, name, reader):
        """Of a packet that fails the bot does not know what it has missed, so it connects again, but only once."""
        try:
            if name in control.READERS:
                self.handle(name, read(control.READERS[name], reader))
            elif name in packets.CLIENTBOUND:
                self.pass_on(name, read(packets.CLIENTBOUND[name], reader))
        except Exception as e:
            log.err(e, f"cannot process {name}")
            if name not in self.broken:  # otherwise it would go on forever
                log.msg("What the bot knows about the world is wrong now, connecting again")
                self.broken.add(name)
                self.transport.close()

    def pass_on(self, name, fields):
        if name == "login":
            self.signed_messages = 0
            self.playing_since = self.playing_since or time.monotonic()
        elif name == "player_chat" and fields["signed"]:
            self.count_signed_message()
        elif name == "game_event" and fields["kind"] == WIN_GAME:
            self.send("client_command", b"\x00")  # the server waits until the player has seen the credits
        self.receiver.packet(name, fields)

    def disconnected(self, component):
        reason = component.get("translate") if isinstance(component, dict) else None
        log.msg(f"Server kicked me out with message: {wire.plain_text(component)}")
        self.leave(is_final=reason in FATAL_REASONS)

    def leave(self, is_final):
        self.is_final = is_final
        self.transport.close()

    # ---- login

    def on_login_disconnect(self, reason):
        self.disconnected(reason)

    def on_key(self):
        log.msg("The server is in online mode, which the bot does not support")
        self.leave(is_final=True)

    def on_setup_compression(self, threshold):
        self.offered_threshold = threshold

    def on_login_finished(self, uuid, options):
        self.uuid = uuid
        self.send("login_acknowledged")
        if options & COMPRESSION:
            self.threshold = self.offered_threshold
            self.decoder.compressed = True
        self.state = "configuration"
        self.send("client_information", packets.client_information(config.LOCALE, config.VIEW_DISTANCE))
        self.send("custom_payload", wire.string("minecraft:brand") + wire.string("twistedbot"))

    def on_custom_query(self, query):
        self.send("custom_query_answer", wire.varint(query) + wire.boolean(False))

    # ---- configuration

    def on_select_known_packs(self):
        """Knowing none makes the server send all the data."""
        self.send("select_known_packs", wire.varint(0))

    def on_registry_data(self, registry, entries):
        if registry in REGISTRIES:
            self.registries[registry] = entries

    def on_code_of_conduct(self):
        self.send("accept_code_of_conduct")

    def on_finish_configuration(self):
        self.send("finish_configuration")
        self.state = "play"

    # ---- also in the game

    def on_update_tags(self, tags):
        self.tags.update(tags)

    def on_keep_alive(self, number):
        self.send("keep_alive", number)

    def on_ping(self, number):
        self.send("pong", number)

    def on_cookie_request(self, cookie):
        self.send("cookie_response", wire.string(cookie) + wire.boolean(False))

    def on_resource_pack_push(self, pack):
        for answer in RESOURCE_PACK_ANSWERS:
            self.send("resource_pack", pack.bytes + wire.varint(answer))

    def on_transfer(self, host, port):
        log.msg(f"The server sends me to another server, {host}:{port}, which the bot does not support")
        self.leave(is_final=True)

    def on_disconnect(self, reason):
        self.disconnected(reason)

    # ---- only in the game

    def on_start_configuration(self):
        self.receiver.game_left()
        self.send("configuration_acknowledged")
        self.state = "configuration"

    def on_chunk_batch_finished(self):
        self.send("chunk_batch_received", struct.pack(">f", CHUNKS_PER_TICK))

    def count_signed_message(self):
        self.signed_messages += 1
        if self.signed_messages > UNREPORTED_MESSAGES:
            self.send("chat_ack", wire.varint(self.signed_messages))
            self.signed_messages = 0

    def send_chat(self, message):
        """Write to the public chat."""
        self.send("chat", packets.chat(utils.printable(message), int(time.time() * 1000), self.signed_messages))
        self.signed_messages = 0

    def send_command(self, command):
        """Run a command of the server, given without the slash."""
        self.send("chat_command", wire.string(utils.printable(command)))


def read(decode, reader):
    """Bytes that are left mean that the packet was understood wrongly."""
    fields = decode(reader)
    if reader.remaining:
        raise wire.WireError(f"{reader.remaining} bytes are left")
    return fields


async def stay_connected(host, port, name, receiver):
    """Connects again and again, until it would not help."""
    broken = set()
    delay = config.CONNECTION_INITIAL_DELAY
    while True:
        connection = await connect(host, port, name, receiver, broken)
        if connection is not None and connection.is_final:
            log.msg("Not connecting again")
            return
        # Getting into the game is not enough, otherwise the bot would come back several times a second to a server
        # that kicks it.
        since = connection and connection.playing_since
        if since is not None and time.monotonic() - since > STABLE_AFTER:
            delay = config.CONNECTION_INITIAL_DELAY
        delay = min(delay * DELAY_GROWTH, config.CONNECTION_MAX_DELAY)
        await asyncio.sleep(delay * random.uniform(0.9, 1.1))  # not everyone at once after a restart


async def connect(host, port, name, receiver, broken):
    """Returns the connection when it has ended, None when there was none."""
    log.msg(f"started connecting to {host}:{port}")
    try:
        async with asyncio.timeout(CONNECT_TIMEOUT):
            transport, connection = await asyncio.get_running_loop().create_connection(
                lambda: Connection(host, port, name, receiver, broken), host, port)
    except OSError as e:
        log.msg(f"Connection failed, reason: {str(e) or 'no answer'}")
        return None
    log.msg(f"connected to {host}:{port}")
    try:
        error = await connection.closed
    finally:
        transport.close()
    log.msg(f"Connection lost, reason: {error or 'closed'}")
    return connection
