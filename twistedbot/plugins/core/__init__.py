from twistedbot import logbot
from twistedbot.plugins.base import load

log = logbot.getlogger(f"{__name__.rpartition('.')[2].upper()} PLUGINS")
plugs = load(log, __path__, __name__)
