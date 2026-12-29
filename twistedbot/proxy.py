"""Proxy that shows the packets between a Minecraft client and a server in offline mode.

The bytes are passed on as they come. Reading them is only for the log, so a packet that cannot be understood
does not break the connection.
"""

import argparse
import importlib
import sys

from twisted.internet import reactor
from twisted.internet.error import CannotListenError
from twisted.internet.protocol import ClientFactory, Factory, Protocol

from . import config, gamedata, logbot, packets, utils, wire
from .frames import FrameDecoder

log = logbot.getlogger("PROXY")

INTENTIONS = {1: "status", 2: "login", 3: "login"}
COMPRESSION = 2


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


class ServerConnection(Protocol):
    def __init__(self, client):
        self.client = client

    def connectionMade(self):
        self.client.server_connected(self)

    def dataReceived(self, data):
        self.client.transport.write(data)
        self.client.session.received("SERVER", data)

    def connectionLost(self, reason):
        log.msg(f"Lost connection from server: {reason.getErrorMessage()}")
        self.client.transport.unregisterProducer()  # otherwise the client is not closed while it reads slowly
        self.client.transport.loseConnection()


class ServerFactory(ClientFactory):
    noisy = False

    def __init__(self, client):
        self.client = client

    def buildProtocol(self, addr):
        return ServerConnection(self.client)

    def clientConnectionFailed(self, connector, reason):
        log.msg(f"Server connection failed: {reason.getErrorMessage()}")
        self.client.transport.loseConnection()


class ClientConnection(Protocol):
    """A client of the proxy, with a connection to the server of its own."""

    def __init__(self, factory):
        self.factory = factory
        self.session = Session(factory.processor)
        self.server = None
        self.connector = None

    def connectionMade(self):
        log.msg("Received connection from client")
        self.transport.pauseProducing()  # until there is someone to pass the data to
        self.connector = reactor.connectTCP(self.factory.host, self.factory.port, ServerFactory(self))

    def server_connected(self, server):
        log.msg("Made connection to server")
        self.server = server
        # A slow side makes the other one wait instead of filling the memory.
        self.transport.registerProducer(server.transport, True)
        server.transport.registerProducer(self.transport, True)
        self.transport.resumeProducing()

    def dataReceived(self, data):
        self.server.transport.write(data)
        self.session.received("CLIENT", data)

    def connectionLost(self, reason):
        log.msg(f"Lost connection from client: {reason.getErrorMessage()}")
        if self.server is not None:
            self.server.transport.unregisterProducer()
        self.connector.disconnect()


class ProxyFactory(Factory):
    def __init__(self, host, port, processor):
        self.host = host
        self.port = port
        self.processor = processor

    def buildProtocol(self, addr):
        return ClientConnection(self)

    def startFactory(self):
        log.msg("Proxy ready")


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
    args = parse_args()
    processor = args.processor
    processor.ignore_packets = args.ignore_packets
    processor.filter_packets = args.filter_packets
    if args.log2file:
        logbot.start_proxy_filelog()
    try:
        reactor.listenTCP(args.proxyport, ProxyFactory(args.serverhost, args.serverport, processor),
                          interface=args.proxyhost)
    except CannotListenError as e:
        sys.exit(str(e))
    reactor.addSystemEventTrigger("after", "shutdown", processor.finish)
    reactor.run()


if __name__ == "__main__":
    main()
