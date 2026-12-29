"""A slow connection to the server."""

import socket
import threading
import time
from queue import SimpleQueue


class SlowConnection:
    """Listens on a port of its own and passes everything on, later by the delay in each direction."""

    def __init__(self, host, port, delay):
        self.target = host, port
        self.delay = delay
        self.listener = socket.create_server((host, 0))
        self.port = self.listener.getsockname()[1]
        threading.Thread(target=self._accept, daemon=True).start()

    def close(self):
        self.listener.close()

    def _accept(self):
        while True:
            try:
                client, _ = self.listener.accept()
            except OSError:  # closed
                return
            server = socket.create_connection(self.target)
            for source, target in ((client, server), (server, client)):
                queue = SimpleQueue()
                threading.Thread(target=self._read, args=(source, queue), daemon=True).start()
                threading.Thread(target=self._write, args=(target, queue), daemon=True).start()

    def _read(self, source, queue):
        data = True
        while data:
            try:
                data = source.recv(65536)
            except OSError:
                data = b""
            queue.put((time.monotonic() + self.delay, data))

    def _write(self, target, queue):
        while True:
            when, data = queue.get()
            time.sleep(max(0, when - time.monotonic()))
            try:
                if not data:
                    target.shutdown(socket.SHUT_WR)
                    return
                target.sendall(data)
            except OSError:  # the other side has left
                return
