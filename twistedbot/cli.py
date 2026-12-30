import argparse
import os
import sys

from twisted.internet import reactor, stdio
from twisted.protocols import basic

from . import config, gamedata, logbot, utils
from .factory import MineCraftFactory
from .world import World

log = logbot.getlogger("MAIN")


class ConsoleChat(basic.LineReceiver):
    delimiter = os.linesep.encode()

    def __init__(self, world):
        self.world = world
        self.skipping = False  # the rest of a line that is too long

    def connectionMade(self):
        log.msg("terminal chat available")

    def connectionLost(self, reason):
        log.msg("terminal chat has ended")

    def lineLengthExceeded(self, line):
        log.msg("the line is too long, ignoring it")
        _, end, rest = line.partition(self.delimiter)
        self.skipping = not end
        if rest:
            utils.do_later(0, self.dataReceived, rest)

    def lineReceived(self, line):
        if self.skipping:
            self.skipping = False
            return
        self.world.chat.process_command_line(line.decode("utf-8", "replace"))


def bot_name(name):
    if not 0 < len(name) <= 16 or not all(" " < c <= "~" for c in name):
        raise argparse.ArgumentTypeError("the name must have 1 to 16 characters, without spaces and accents")
    return name


def parse_args(argv=None):
    parser = argparse.ArgumentParser(description=f"Bot for Minecraft {gamedata.VERSION} servers in offline mode.")
    parser.add_argument("--serverhost", default=config.SERVER_HOST, help="Minecraft server host")
    parser.add_argument("--serverport", type=utils.port_number, default=config.SERVER_PORT,
                        help="Minecraft server port")
    parser.add_argument("--botname", type=bot_name, default=config.USERNAME,
                        help="username that will be used by the bot")
    parser.add_argument("--commandername", default=config.COMMANDER, help="your username that you use in Minecraft")
    parser.add_argument("--whisper", action="store_true", help="answer only to you, not in the public chat")
    parser.add_argument("--log2file", action="store_true", help="save log data to file")
    parser.add_argument("--debug", action="store_true", help="log every packet")
    return parser.parse_args(argv)


def main():
    args = parse_args()
    if args.log2file:
        logbot.start_bot_filelog()
    config.WHISPER = args.whisper
    config.DEBUG = args.debug
    world = World(host=args.serverhost, port=args.serverport,
                  commander_name=args.commandername, bot_name=args.botname)
    factory = MineCraftFactory(world)
    try:
        stdio.StandardIO(ConsoleChat(world))
    except OSError as e:  # for example when the input is a file
        log.msg(f"no terminal chat available: {e}")
    reactor.connectTCP(args.serverhost, args.serverport, factory)
    reactor.addSystemEventTrigger("before", "shutdown", world.on_shutdown)
    reactor.run()
    sys.exit(1 if factory.gave_up or logbot.failed else 0)


if __name__ == "__main__":
    main()
