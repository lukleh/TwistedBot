import abc
import importlib
import pkgutil


class PluginBase:
    def __init__(self, world):
        self.world = world

    @property
    def handlers(self):
        """Names of the methods that handle events."""
        return [name for name in dir(type(self)) if name.startswith("on_") and callable(getattr(type(self), name))]


class PluginChatBase(PluginBase, abc.ABC):
    def send_chat_message(self, msg):
        self.world.chat.send_chat_message(msg)

    @property
    @abc.abstractmethod
    def command_verb(self):
        pass

    @property
    def aliases(self):
        return []

    @property
    @abc.abstractmethod
    def help(self):
        pass

    @abc.abstractmethod
    def command(self, verb, args):
        pass


class PluginEventHandlerBase(PluginBase):
    pass


def load(log, path, package):
    """Plugin classes from the modules of a package. A broken module is skipped."""
    plugs = []
    for info in pkgutil.iter_modules(path):
        name = f"{package}.{info.name}"
        try:
            plugin_class = getattr(importlib.import_module(name), "plugin", None)
        except Exception as e:
            log.err(e, f"could not load plugin {name}")
            continue
        if isinstance(plugin_class, type) and issubclass(plugin_class, PluginBase):
            log.msg(f"loaded plugin {name}.{plugin_class.__name__}")
            plugs.append(plugin_class)
        else:
            log.msg(f"module {name} does not include a plugin")
    return plugs
