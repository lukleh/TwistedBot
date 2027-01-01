"""A player for the tests. It stays where the server puts it, writes to the chat and remembers what others write.

It knows only the packets that it needs, and nothing of the bot, so that a mistake there does not hide here.
"""

import gzip
import json
import socket
import struct
import threading
import time
import zlib
from pathlib import Path

DATA = Path(__file__).resolve().parents[2] / "internal" / "data" / "minecraft.json.gz"


def varint(value):
    out = bytearray()
    while value > 0x7F:
        out.append(value & 0x7F | 0x80)
        value >>= 7
    return bytes([*out, value])


def string(text):
    return varint(len(text.encode())) + text.encode()


class Reader:
    """Takes one value after the other from a packet."""

    def __init__(self, data):
        self.data = data

    def bytes(self, count):
        if count > len(self.data):
            raise ValueError(f"{count} bytes are needed, {len(self.data)} are left")
        out, self.data = self.data[:count], self.data[count:]
        return out

    def number(self, kind):
        return struct.unpack(f">{kind}", self.bytes(struct.calcsize(f">{kind}")))[0]

    def varint(self):
        value = shift = 0
        while (byte := self.number("B")) > 0x7F:
            value |= (byte & 0x7F) << shift
            shift += 7
        return value | byte << shift

    def nbt(self, kind=None):
        """Without a kind it is the whole one, which begins with it."""
        match self.number("B") if kind is None else kind:
            case 0:
                return None
            case 7 | 11 | 12 as kind:
                return [self.number({7: "b", 11: "i", 12: "q"}[kind]) for _ in range(self.number("i"))]
            case 8:
                return self.bytes(self.number("H")).decode(errors="replace")
            case 9:
                kind = self.number("B")
                return [self.nbt(kind) for _ in range(self.number("i"))]
            case 10:
                out = {}
                while child := self.number("B"):
                    name = self.nbt(8)
                    out[name] = self.nbt(child)
                return out
            case kind:
                return self.number(" bhiqfd"[kind])

    def text(self):
        return plain(self.nbt())


def plain(component):
    """What can be read of a text. The bot and the names in the tests need no translations."""
    match component:
        case list():
            return "".join(map(plain, component))
        case dict():
            return component.get("text", component.get("", "")) + plain(component.get("extra", []))
    return str(component)


class Player:
    def __init__(self, host, port, name):
        data = json.loads(gzip.decompress(DATA.read_bytes()))
        self.numbers = {state: sides["serverbound"] for state, sides in data["packets"].items()}
        self.names = {state: {number: name for name, number in sides.get("clientbound", {}).items()}
                      for state, sides in data["packets"].items()}
        self.name = name
        self.state = "handshake"
        self.is_compressed = False
        self.place = (0.0, 0.0, 0.0, 0.0, 0.0)  # x, y, z, yaw, pitch
        self.chat = []  # (name, message)
        self.kicked = None
        self.in_game = threading.Event()
        self.socket = socket.create_connection((host, port), timeout=60)
        self.send("intention", varint(data["protocol"]) + string(host) + struct.pack(">H", port) + b"\2")
        self.state = "login"
        # An empty identity: the server in offline mode makes its own from the name.
        self.send("hello", string(name) + bytes(16))
        threading.Thread(target=self.read, daemon=True).start()
        if not self.in_game.wait(30):
            raise ConnectionError(f"{name} did not get into the game: {self.kicked}")

    def send(self, name, body=b""):
        packet = varint(self.numbers[self.state][name]) + body
        if self.is_compressed:  # short ones are sent as they are
            packet = varint(len(packet)) + zlib.compress(packet) if len(packet) >= self.threshold else b"\0" + packet
        self.socket.sendall(varint(len(packet)) + packet)

    def take(self, count):
        out = b""
        while len(out) < count:
            if not (data := self.socket.recv(count - len(out))):
                raise ConnectionError("the server has closed the connection")
            out += data
        return out

    def read(self):
        try:
            while True:
                size = b""  # of the packet, a varint
                while not size or size[-1] > 0x7F:
                    size += self.take(1)
                r = Reader(self.take(Reader(size).varint()))
                if self.is_compressed and r.varint():
                    r = Reader(zlib.decompress(r.data))
                self.received(self.names[self.state][r.varint()], r)
        except OSError:  # closed, by the test or by the server
            pass

    def received(self, name, r):
        match name:
            case "setup_compression":
                self.threshold = r.varint()
            case "login_finished":
                self.send("login_acknowledged")
                self.is_compressed = True
                self.state = "configuration"
                # language, chunks around, all chat with colours, all of the skin, right hand, no filter, listed, few
                # particles
                self.send("client_information", string("en_us") + b"\4\0\1\x7f\1\0\1\2")
            case "select_known_packs":
                self.send("select_known_packs", b"\0")
            case "finish_configuration":
                self.send("finish_configuration")
                self.state = "play"
            case "keep_alive":
                self.send("keep_alive", r.data)
            case "chunk_batch_finished":
                self.send("chunk_batch_received", b"\x41\x10\0\0")
            case "player_position":
                teleport = r.varint()
                x, y, z, _, _, _, yaw, pitch, relative = (r.number(kind) for kind in "ddddddffi")
                given = enumerate(zip((x, y, z, yaw, pitch), self.place, strict=True))
                self.place = tuple(value + (old if relative & 1 << i else 0) for i, (value, old) in given)
                self.send("accept_teleportation", varint(teleport) + struct.pack(">dddff", *self.place))
                if not self.in_game.is_set():
                    self.send("player_loaded")
                self.in_game.set()
            case "set_health":
                if r.number("f") <= 0:  # also when it was dead since the test before
                    self.send("client_command", b"\0")
            case "player_chat":
                r.varint(), r.bytes(16), r.varint()  # its number, the sender and the number among theirs
                if r.number("?"):
                    r.bytes(256)  # the signature
                message = r.bytes(r.varint()).decode()
                r.bytes(16)  # time and salt
                for _ in range(r.varint()):  # messages before it
                    if r.varint() == 0:
                        r.bytes(256)
                if r.number("?"):
                    r.nbt()  # how the server has changed it
                if r.varint() == 2:
                    r.bytes(8 * r.varint())  # letters that are filtered out
                r.varint()  # type
                self.chat.append((r.text(), message))
            case "disguised_chat":  # what somebody whispers with an unsigned command, as the bot does
                message = r.text()
                r.varint()  # type
                self.chat.append((r.text(), message))
            case "disconnect" | "login_disconnect":
                self.kicked = r.data

    def say(self, message):
        """Returns the number of chat messages before this one, for wait_for_chat."""
        count = len(self.chat)
        # Without a signature, and with no messages seen
        self.send("chat", string(message) + struct.pack(">qq", int(time.time() * 1000), 0) + b"\0\0\0\0\0\1")
        return count

    def whisper(self, to, message):
        count = len(self.chat)
        # Without the signatures of the arguments, as the official client does it on a server in offline mode.
        self.send("chat_command_signed", string(f"tell {to} {message}")
                  + struct.pack(">qq", int(time.time() * 1000), 0) + b"\0\0\0\0\0\1")
        return count

    def turn(self, yaw, pitch):
        self.send("move_player_rot", struct.pack(">ffB", yaw, pitch, 1))
        self.send("client_tick_end")

    def sneak(self, on):
        self.send("player_input", bytes([on << 5]))
        self.send("client_tick_end")

    def close(self):
        if self.socket.fileno() == -1:  # a test has closed it already
            return
        self.socket.shutdown(socket.SHUT_RDWR)
        self.socket.close()
