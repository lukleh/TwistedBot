"""Proxy that shows the packets between a Minecraft client and a server in offline mode.

The bytes are passed on as they come. Reading them is only for the log, so a packet that cannot be understood
does not break the connection.
"""

import argparse
import asyncio
import functools
import importlib
import sys

from . import config, gamedata, logbot, packets, utils, wire
from .frames import FrameDecoder

log = logbot.getlogger("PROXY")

INTENTIONS = {1: "status", 2: "login", 3: "login"}
COMPRESSION = 2
READ_SIZE = 65536
MAX_EARLY = 1024 * 1024  # a client sends only a few bytes before the server answers


class Session:
    """What both directions of one connection have in common: the phase and the compression.

    Each direction changes its phase on its own, with a packet that it sends.
    """

    def __init__(self, processor):
        self.processor = processor
        self.sides = {"CLIENT": Side("CLIENT", "serverbound"), "SERVER": Side("SERVER", "clientbound")}
        self.compress = False
        self.readable = True

    def received(self, source, data):
        if not self.readable:
            return
        side = self.sides[source]
        try:
            side.decoder.feed(data)
            while self.readable and (packet := side.decoder.next_packet()) is not None:
                self.packet(side, *packet)
        except Exception as e:
            log.err(e, f"cannot read what the {source.lower()} sends, passing it on without showing it")
            self.readable = False

    def packet(self, side, packet_id, reader):
        name = gamedata.PACKET_NAMES[side.state][side.direction].get(packet_id)
        if name is None:
            raise wire.WireError(f"unknown packet {packet_id} in {side.state}")
        state, body = side.state, reader.rest()
        self.follow(side, name, body)
        try:
            self.processor.process_packet(side.source, state, name, packet_id, body)
        except Exception as e:
            log.err(e, f"error in the processor for {name}")

    def follow(self, side, name, body):
        client, server = self.sides["CLIENT"], self.sides["SERVER"]
        r = wire.Reader(body)
        match side.state, side.direction, name:
            case "handshake", "serverbound", "intention":
                r.varint(), r.string(), r.u16()
                client.state = server.state = INTENTIONS[r.varint()]
            case "login", "clientbound", "key":
                log.msg("the connection is going to be encrypted, passing it on without showing it")
                self.readable = False
            case "login", "clientbound", "login_finished":
                r.uuid(), packets.game_profile(r), r.uuid()
                self.compress = bool(r.u8() & COMPRESSION)
                server.state = "configuration"
                server.decoder.compressed = self.compress
            case "login", "serverbound", "login_acknowledged":
                client.state = "configuration"
                client.decoder.compressed = self.compress
            case "configuration", _, "finish_configuration":
                side.state = "play"
            case "play", "clientbound", "start_configuration":
                side.state = "configuration"
            case "play", "serverbound", "configuration_acknowledged":
                side.state = "configuration"


class Side:
    def __init__(self, source, direction):
        self.source = source
        self.direction = direction
        self.state = "handshake"
        self.decoder = FrameDecoder()


async def pass_on(session, source, reader, target, writer):
    """Returns whose connection has ended, and why."""
    side = source
    try:
        while data := await reader.read(READ_SIZE):
            writer.write(data)
            session.received(source, data)
            side = target
            await writer.drain()  # a slow side makes the other one wait instead of filling the memory
            side = source
    except OSError as e:
        return side, e
    return side, "closed"


async def connect_for(client_reader, host, port):
    """Connects to the server for a client. Returns also what the client has sent before that.

    None when the client leaves earlier or sends too much.
    """
    connecting = asyncio.create_task(asyncio.open_connection(host, port))
    sent = b""
    try:
        while not connecting.done():
            reading = asyncio.create_task(client_reader.read(READ_SIZE))
            await asyncio.wait([connecting, reading], return_when=asyncio.FIRST_COMPLETED)
            if connecting.done() and not reading.done():
                reading.cancel()
                await asyncio.wait([reading])  # only one can read at a time
            elif reading.exception() is None and (data := reading.result()):
                sent += data
                if len(sent) > MAX_EARLY:
                    log.msg("The client sends too much before there is a connection to the server")
                    return None
            elif not connecting.done():
                return None
        return *await connecting, sent
    finally:
        connecting.cancel()


async def serve_client(args, client_reader, client_writer):
    """A client of the proxy gets a connection to the server of its own."""
    log.msg("Received connection from client")
    writers, tasks = [client_writer], []
    try:
        try:
            server = await connect_for(client_reader, args.serverhost, args.serverport)
        except OSError as e:
            log.msg(f"Server connection failed: {e}")
            return
        if server is None:
            log.msg("Lost connection from client before there was one to the server")
            return
        log.msg("Made connection to server")
        server_reader, server_writer, sent = server
        writers.append(server_writer)
        session = Session(args.processor)
        if sent:
            server_writer.write(sent)
            session.received("CLIENT", sent)
        tasks = [asyncio.create_task(pass_on(session, "CLIENT", client_reader, "SERVER", server_writer)),
                 asyncio.create_task(pass_on(session, "SERVER", server_reader, "CLIENT", client_writer))]
        ended, _ = await asyncio.wait(tasks, return_when=asyncio.FIRST_COMPLETED)
        side, reason = ended.pop().result()
        log.msg(f"Lost connection from {side.lower()}: {reason}")
    finally:
        for task in tasks:
            task.cancel()
        for writer in writers:
            writer.close()  # after what is still to be sent


async def run(args):
    stop = asyncio.Event()
    utils.stop_on_signals(stop)
    asyncio.get_running_loop().set_exception_handler(
        lambda loop, context: log.err(context.get("exception"), context["message"]))
    try:
        server = await asyncio.start_server(functools.partial(serve_client, args), args.proxyhost, args.proxyport)
    except OSError as e:
        sys.exit(str(e))
    log.msg("Proxy ready")
    await stop.wait()
    server.close()


def packet_name(text):
    """Name of a packet; it can have the state and the direction before it, such as play/clientbound/login."""
    known = {"/".join(parts) for state, sides in gamedata.PACKET_IDS.items() for direction, names in sides.items()
             for name in names for parts in ((name,), (direction, name), (state, direction, name))}
    if text not in known:
        raise argparse.ArgumentTypeError(f"unknown packet {text}")
    return text


def parse_args(argv=None):
    parser = argparse.ArgumentParser(
        description=f"Shows packets between a Minecraft {gamedata.VERSION} client and server in offline mode.")
    parser.add_argument("--serverhost", default=config.SERVER_HOST, help="Minecraft server host")
    parser.add_argument("--serverport", type=utils.port_number, default=config.SERVER_PORT,
                        help="Minecraft server port")
    parser.add_argument("--proxyhost", default="127.0.0.1", help="address where the proxy listens")
    parser.add_argument("--proxyport", type=utils.port_number, default=config.PROXY_PORT,
                        help="port where the proxy listens")
    parser.add_argument("--processor", default="default", metavar="MODULE",
                        help="module in twistedbot.proxy_processors that prints, saves or analyzes the packets")
    parser.add_argument("--log2file", action="store_true", help="save log data to file")
    parser.add_argument("--ignore_packets", default=[], nargs="+", type=packet_name, metavar="PACKET",
                        help="do not show these packets, for example rotate_head play/serverbound/keep_alive")
    parser.add_argument("--filter_packets", default=[], nargs="+", type=packet_name, metavar="PACKET",
                        help="show only these packets")
    args = parser.parse_args(argv)
    full_name = f"{__package__}.proxy_processors.{args.processor}"
    try:  # not in a type function, argparse would hide errors in the module
        args.processor = importlib.import_module(full_name)
    except ModuleNotFoundError as e:
        if e.name != full_name:  # something that the processor needs
            raise
        parser.error(f"there is no module {full_name}")
    return args


def main():
    logbot.start()
    args = parse_args()
    args.processor.ignore_packets = args.ignore_packets
    args.processor.filter_packets = args.filter_packets
    if args.log2file:
        logbot.start_filelog("proxy_log")
    asyncio.run(run(args))
    args.processor.finish()


if __name__ == "__main__":
    main()
