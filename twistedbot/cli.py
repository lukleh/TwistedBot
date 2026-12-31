import argparse
import asyncio
import os
import sys
from pathlib import Path

from . import config, gamedata, logbot, utils
from .connection import stay_connected
from .memory import Memory
from .world import World

log = logbot.getlogger("MAIN")

MAX_LINE = 16384


class Console:
    """Commands from the terminal."""

    def __init__(self, world):
        self.world = world
        self.rest = b""
        self.skipping = False  # the rest of a line that is too long

    def start(self):
        try:
            self.input = sys.stdin.fileno()
            asyncio.get_running_loop().add_reader(self.input, self.read)
        except (AttributeError, OSError, ValueError) as e:  # for example when the input is a file or closed
            log.msg(f"no terminal chat available: {e}")
        else:
            log.msg("terminal chat available")

    def read(self):
        try:
            data = os.read(self.input, 65536)
        except OSError as e:  # the terminal is gone
            log.msg(f"cannot read the terminal: {e}")
            data = b""
        if not data:
            asyncio.get_running_loop().remove_reader(self.input)
            log.msg("terminal chat has ended")
            return
        *lines, self.rest = (self.rest + data).split(b"\n")
        for line in lines:
            self.line_received(line)
        if len(self.rest) > MAX_LINE:
            if not self.skipping:
                log.msg("the line is too long, ignoring it")
            self.skipping = True
            self.rest = b""

    def line_received(self, line):
        if self.skipping:
            self.skipping = False
        elif len(line) > MAX_LINE:
            log.msg("the line is too long, ignoring it")
        else:
            self.world.chat.process_command_line(line.decode("utf-8", "replace"))


def bot_name(name):
    if not 0 < len(name) <= 16 or not all(" " < c <= "~" for c in name):
        raise argparse.ArgumentTypeError("the name must have 1 to 16 characters, without spaces and accents")
    return name


def attempts_file(name):
    path = Path(name).expanduser()
    try:
        path.parent.mkdir(parents=True, exist_ok=True)
        return path.open("a", encoding="utf-8")
    except OSError as e:
        raise argparse.ArgumentTypeError(str(e)) from None


def parse_args(argv=None):
    parser = argparse.ArgumentParser(description=f"Bot for Minecraft {gamedata.VERSION} servers in offline mode.")
    parser.add_argument("--serverhost", default=config.SERVER_HOST, help="Minecraft server host")
    parser.add_argument("--serverport", type=utils.port_number, default=config.SERVER_PORT,
                        help="Minecraft server port")
    parser.add_argument("--botname", type=bot_name, default=config.USERNAME,
                        help="username that will be used by the bot")
    parser.add_argument("--commandername", default=config.COMMANDER, help="your username that you use in Minecraft")
    parser.add_argument("--idle", action="store_true",
                        help="wait for your orders, otherwise the bot lives on its own when it has none")
    parser.add_argument("--whisper", action="store_true", help="answer only to you, not in the public chat")
    parser.add_argument("--log2file", action="store_true", help="save log data to file")
    parser.add_argument("--attempts", type=attempts_file, default=config.ATTEMPTS, metavar="FILE",
                        help="where to add the result of every command (default: %(default)s)")
    parser.add_argument("--memory", type=lambda name: Path(name).expanduser(), default=config.MEMORY, metavar="FOLDER",
                        help="where to keep what the bot remembers of each server (default: %(default)s)")
    parser.add_argument("--forgets", action="store_true", help="remember nothing from before, and keep nothing")
    parser.add_argument("--debug", action="store_true", help="log every packet")
    return parser.parse_args(argv)


async def run(args):
    """Returns the exit code."""
    failed = False
    stop = asyncio.Event()

    def on_error(loop, context):
        nonlocal failed
        log.err(context.get("exception"), context["message"])
        if "transport" not in context:  # otherwise only that connection ends
            failed = True
            stop.set()

    asyncio.get_running_loop().set_exception_handler(on_error)
    utils.stop_on_signals(stop)
    world = World(commander_name=args.commandername, bot_name=args.botname, attempts=args.attempts)
    world.bot.jobs.lives_by_default = not args.idle
    if not args.forgets:
        world.bot.memory = Memory.of(args.memory, args.serverhost, args.serverport, args.botname)
        world.bot.memory.load(world.bot.places)
    Console(world).start()
    clock = utils.spawn(world.run())
    connection = utils.spawn(stay_connected(args.serverhost, args.serverport, args.botname, world.updates))
    connection.add_done_callback(lambda task: stop.set())
    await stop.wait()
    log.msg("Shutdown")
    for task in (clock, connection):
        task.cancel()
    await asyncio.wait([clock, connection])
    if world.bot.memory is not None:
        world.bot.memory.save(world.bot.places)
    world.bot.jobs.close("the bot has ended because of an error" if failed else "the bot has ended")
    return 1 if failed or not connection.cancelled() else 0


def main():
    logbot.start()
    args = parse_args()
    if args.log2file:
        logbot.start_filelog("bot_log")
    config.WHISPER = args.whisper
    config.DEBUG = args.debug
    sys.exit(asyncio.run(run(args)))


if __name__ == "__main__":
    main()
