"""Console of the Minecraft server over the network. The tests use it to set up the world and to check the bot."""

import fcntl
import os
import socket
import struct
import tempfile


class Rcon:
    def __init__(self, host, port, password):
        self.socket = socket.create_connection((host, port), timeout=10)
        if self._request(3, password)[0] == -1:
            raise ConnectionError("wrong RCON password")

    def _request(self, kind, text):
        body = struct.pack("<ii", 1, kind) + text.encode() + b"\0\0"
        self.socket.sendall(struct.pack("<i", len(body)) + body)
        size = struct.unpack("<i", self._read(4))[0]
        answer = self._read(size)
        return struct.unpack("<i", answer[:4])[0], answer[8:-2].decode()

    def _read(self, count):
        data = b""
        while len(data) < count:
            part = self.socket.recv(count - len(data))
            if not part:
                raise ConnectionError("the server closed RCON")
            data += part
        return data

    def __call__(self, command):
        # The server has one buffer for the answers to all the clients, so tests running together must take turns.
        with open(os.path.join(tempfile.gettempdir(), "twistedbot_test_rcon.lock"), "w") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            return self._request(2, command)[1]

    def close(self):
        self.socket.close()
