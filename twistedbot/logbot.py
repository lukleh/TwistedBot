import logging
import os
import sys
from datetime import datetime

root = logging.getLogger("twistedbot")
root.setLevel(logging.INFO)


class Formatter(logging.Formatter):
    def format(self, record):
        time = datetime.fromtimestamp(record.created).strftime("%H:%M:%S.%f")
        return f"{time} [{record.header}] " + super().format(record).replace("\n", "\n\t")


class Logger:

    def __init__(self, name):
        self.name = name

    def msg(self, text, header=None):
        root.info("%s", text, extra={"header": header or self.name})

    def err(self, error, text):
        """Shows also where the error comes from."""
        root.error("%s", text, extra={"header": self.name}, exc_info=error)


loggers = {}


def getlogger(name):
    if name not in loggers:
        loggers[name] = Logger(name)
    return loggers[name]


def add_output(stream):
    handler = logging.StreamHandler(stream)
    handler.setFormatter(Formatter())
    root.addHandler(handler)


def start():
    """Log to the terminal. Without this only errors are shown."""
    if hasattr(sys.stdout, "reconfigure"):  # a character that the terminal does not know must not lose the line
        sys.stdout.reconfigure(errors="backslashreplace")
    add_output(sys.stdout)
    msg("Start logging")


def start_filelog(kind):
    filename = "{}.{}.txt".format(kind, datetime.now().strftime("%Y.%m.%d_%H.%M.%S"))
    fullfile = os.path.abspath(filename)
    try:
        f = open(filename, "w", encoding="utf-8")
    except OSError as e:
        msg(f"Cannot open log file {fullfile} for writing")
        msg(f"{e}")
        msg("Exiting...")
        sys.exit(1)
    add_output(f)
    msg(f"Started logging to file {fullfile}")


msg = getlogger("-").msg
