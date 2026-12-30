import re
from collections import deque

from . import config, logbot, utils

log = logbot.getlogger("CHAT")

MAX_LENGTH = 256  # in units of UTF-16, as Java counts it
# The server adds 20 for every message, takes 1 away every tick and kicks whoever gets over 200. Its ticks can be slower
# than those of the bot and its limit can be set lower, so the bot stays far below: four lines at once, enough for the
# longest help, and then one every two seconds.
SPAM_PER_MESSAGE = 20
SPAM_PER_TICK = 0.5
SPAM_LIMIT = 80


def divide(line, size):
    """Parts of the line that fit in a message. None starts with a slash: some servers would take it for a command,
    and the text can come from a sign that anybody has written. Spaces at the start are left out, they could hide it."""
    part, length = "", 0
    for c in utils.printable(line):
        width = 2 if c > "\uffff" else 1
        if length + width > size:
            yield part
            part, length = "", 0
        if not part:
            if c.isspace():
                continue
            if c == "/":
                part, length = ".", 1
        part += c
        length += width
    if part:
        yield part


class Chat:
    clean_colors_re = re.compile("\u00A7.")

    def __init__(self, world):
        self.world = world
        self.spam_count = 0
        self.outgoing = deque()  # (text, what it replaces)

    def tick(self):
        self.spam_count = max(0, self.spam_count - SPAM_PER_TICK)
        if not self.world.commander.in_game:  # they have left since the lines were queued
            self.outgoing.clear()
        if self.outgoing and self.spam_count + SPAM_PER_MESSAGE <= SPAM_LIMIT:
            self.spam_count += SPAM_PER_MESSAGE
            text, _ = self.outgoing.popleft()
            if config.WHISPER:
                self.world.protocol.send_command(self.whisper_prefix + text)
            else:
                self.world.protocol.send_chat(text)

    @property
    def whisper_prefix(self):
        return f"tell {self.world.commander.name} "

    @property
    def line_size(self):
        """How much text fits in one message."""
        return MAX_LENGTH - (len("/" + self.whisper_prefix) if config.WHISPER else 0)

    def send_chat_message(self, msg, replaces=None):
        """Queue a line, or a list of lines, for the commander. Without the commander around it is only logged.

        A line that replaces something takes the place of those with the same name that have not been sent yet.
        """
        if replaces is not None:
            self.outgoing = deque(item for item in self.outgoing if item[1] != replaces)
        for line in msg if isinstance(msg, list) else [msg]:
            log.msg(f"out| {line}")
            if not self.world.commander.in_game:
                self.outgoing.clear()
                continue
            self.outgoing.extend((part, replaces) for part in divide(line, self.line_size))

    def clear(self):
        self.outgoing.clear()
        self.spam_count = 0

    def on_chat(self, sender, message):
        if sender is None or not self.world.commander.is_name(sender):
            return
        log.msg(f"in # <{sender}> {message}")
        self.process_command_line(message)

    def process_command_line(self, msg):
        command = self.clean_colors_re.sub("", msg).lower().split()
        if not command:
            return
        log.msg(f"possible command >{' '.join(command)}<")
        verb, *args = command
        plugin = self.world.eventregister.chat_commands.get(verb)
        if plugin is None:
            self.send_chat_message(f"Unknown command: {' '.join(command)}")
            return
        if not self.world.logged_in:
            log.msg("not connected to the server")
            return
        try:
            plugin.command(verb, args)
        except Exception as e:
            log.err(e, f"error for command {verb}")
            self.send_chat_message("code error in this command")
