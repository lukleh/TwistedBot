"""Events and the plugins that handle them.

There is an event for every packet of the play phase that packets.CLIENTBOUND can decode, on_ and the name of the
packet, and a few more in OTHER_EVENTS. Handlers get by name those arguments that they have, or all with **kwargs, so
an event can get more of them later.
"""

import inspect

from . import logbot, packets
from .plugins import core, custom
from .plugins.base import PluginChatBase

log = logbot.getlogger("EVENTREGISTER")

OTHER_EVENTS = [
    "on_connection_made",
    "on_connection_lost",
    "on_chat",  # sender, message: a player has written to the public chat or whispered to the bot
    "on_death",
]


class EventHook:
    def __init__(self, name):
        self.name = name
        self.handlers = []

    def fire(self, **kwargs):
        """An error in one plugin must not stop the others."""
        for handler, wanted in self.handlers:
            try:
                handler(**(kwargs if wanted is None else {name: kwargs[name] for name in wanted & kwargs.keys()}))
            except Exception as e:
                log.err(e, f"error in {getattr(handler, '__qualname__', handler)}")

    def subscribe(self, f):
        self.handlers.append((f, arguments_of(f)))


def arguments_of(f):
    """Names of the arguments, None when it takes all of them or when it is not known, for example for dict.update."""
    try:
        parameters = inspect.signature(f).parameters.values()
    except (TypeError, ValueError):
        return None
    return None if any(p.kind is p.VAR_KEYWORD for p in parameters) else {p.name for p in parameters}


class EventRegister:
    def __init__(self, world):
        self.world = world
        self.chat_commands = {}
        self.events = {name: EventHook(name) for name in [f"on_{p}" for p in packets.CLIENTBOUND] + OTHER_EVENTS}

    def setup(self):
        for plugin_cls in core.plugs + custom.plugs:
            self.register_plugin(plugin_cls)

    def fire(self, name, **kwargs):
        self.events[name].fire(**kwargs)

    def register_chat_command(self, command, plugin):
        if command not in self.chat_commands:
            self.chat_commands[command] = plugin
        else:
            log.msg(f"command verb {command} already registered")

    def register_plugin(self, plugin_cls):
        try:
            plugin = plugin_cls(self.world)
            verbs = [plugin.command_verb, *plugin.aliases] if isinstance(plugin, PluginChatBase) else []
            handlers = {name: getattr(plugin, name) for name in plugin.handlers}
        except Exception as e:  # skipped, like a module that cannot be loaded
            log.err(e, f"could not create plugin {plugin_cls.__name__}")
            return
        for verb in verbs:
            self.register_chat_command(verb, plugin)
        for name, handler in handlers.items():
            if name in self.events:
                self.events[name].subscribe(handler)
            else:
                log.msg(f"no event {name} handled by {plugin}")
