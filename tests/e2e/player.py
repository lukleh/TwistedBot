"""A player for the tests. It stays where the server puts it, writes to the chat and remembers what others write."""

import socket
import struct
import threading
import time

from twistedbot import gamedata, packets, wire
from twistedbot.connection import offline_uuid
from twistedbot.frames import FrameDecoder, encode


class Player:
    def __init__(self, host, port, name):
        self.name = name
        self.state = "handshake"
        self.threshold = None
        self.decoder = FrameDecoder()
        self.place = (0.0, 0.0, 0.0, 0.0, 0.0)  # x, y, z, yaw, pitch
        self.names = {}
        self.chat = []  # (name, message)
        self.kicked = None
        self.in_game = threading.Event()
        self.socket = socket.create_connection((host, port), timeout=60)
        self.send("intention", packets.intention(gamedata.PROTOCOL, host, port))
        self.state = "login"
        self.send("hello", wire.string(name) + offline_uuid(name).bytes)
        threading.Thread(target=self.read, daemon=True).start()
        if not self.in_game.wait(30):
            raise ConnectionError(f"{name} did not get into the game: {self.kicked}")

    def send(self, name, body=b""):
        self.socket.sendall(encode(self.state, name, body, self.threshold))

    def read(self):
        try:
            while data := self.socket.recv(65536):
                self.decoder.feed(data)
                while (packet := self.decoder.next_packet()) is not None:
                    packet_id, r = packet
                    self.received(gamedata.PACKET_NAMES[self.state]["clientbound"][packet_id], r)
        except OSError:  # closed by the test
            pass

    def received(self, name, r):
        match name:
            case "setup_compression":
                self.threshold_offered = r.varint()
            case "login_finished":
                self.send("login_acknowledged")
                self.threshold = self.threshold_offered
                self.decoder.compressed = True
                self.state = "configuration"
                self.send("client_information", packets.client_information("en_us", 4))
            case "select_known_packs":
                self.send("select_known_packs", b"\0")
            case "finish_configuration":
                self.send("finish_configuration")
                self.state = "play"
            case "keep_alive":
                self.send("keep_alive", r.rest())
            case "chunk_batch_finished":
                self.send("chunk_batch_received", b"\x41\x10\0\0")
            case "player_position":
                p = packets.player_position(r)
                given = (*p["position"].tuple, p["yaw"], p["pitch"])
                self.place = tuple(value + (old if p["relative"] & 1 << i else 0)
                                   for i, (value, old) in enumerate(zip(given, self.place, strict=True)))
                self.send("accept_teleportation", wire.varint(p["teleport_id"]) + struct.pack(">dddff", *self.place))
                if not self.in_game.is_set():
                    self.send("player_loaded")
                self.in_game.set()
            case "set_health":
                if packets.set_health(r)["health"] <= 0:  # also when it was dead since the test before
                    self.send("client_command", b"\0")
            case "player_info_update":
                self.names.update(packets.player_info_update(r)["names"])
            case "player_chat":
                chat = packets.player_chat(r)
                self.chat.append((self.names.get(chat["sender"]), chat["message"]))
            case "disguised_chat":  # what somebody whispers with an unsigned command, as the bot does
                message = r.text()
                r.varint()  # type
                self.chat.append((r.text(), message))
            case "disconnect" | "login_disconnect":
                self.kicked = r.rest()

    def say(self, message):
        """Returns the number of chat messages before this one, for wait_for_chat."""
        count = len(self.chat)
        self.send("chat", packets.chat(message, int(time.time() * 1000), 0))
        return count

    def whisper(self, to, message):
        count = len(self.chat)
        # Without the signatures of the arguments, as the official client does it on a server in offline mode.
        self.send("chat_command_signed", wire.string(f"tell {to} {message}")
                  + struct.pack(">qq", int(time.time() * 1000), 0) + b"\0" + b"\0" + b"\0\0\0" + b"\x01")
        return count

    def turn(self, yaw, pitch):
        self.send("move_player_rot", struct.pack(">ffB", yaw, pitch, 1))
        self.send("client_tick_end")

    def sneak(self, on):
        self.send("player_input", packets.player_input(jump=False, sneak=on))
        self.send("client_tick_end")

    def close(self):
        if self.socket.fileno() == -1:  # a test has closed it already
            return
        self.socket.shutdown(socket.SHUT_RDWR)
        self.socket.close()
