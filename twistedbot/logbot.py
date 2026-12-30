
import os
import sys
from datetime import datetime

from twisted.internet import error, reactor
from twisted.python import log, util

failed = False  # whether the program ends because of an error


def exit_on_error(_stuff=None, _why=None):
    global failed
    failed = True
    log.err(_stuff=_stuff, _why=_why)
    try:
        reactor.stop()
    except error.ReactorNotRunning:
        pass


class MinecraftLogObserver:

    def __init__(self, f):
        self.write = f.write
        self.flush = f.flush

    def formatTime(self, when):
        t = datetime.fromtimestamp(when)
        return t.strftime("%H:%M:%S.%f")

    def emit(self, eventDict):
        if "isError" in eventDict and \
                eventDict["isError"] and \
                "header" not in eventDict:
            eventDict["header"] = "-"
        if "header" not in eventDict:
            return
        text = log.textFromEventDict(eventDict)
        if text is None:
            return
        timeStr = self.formatTime(eventDict['time'])
        fmtDict = {'header': eventDict['header'], 'text':
                   text.replace("\n", "\n\t")}
        msgStr = log._safeFormat("[%(header)s] %(text)s\n", fmtDict)
        util.untilConcludes(self.write, timeStr + " " + msgStr)
        util.untilConcludes(self.flush)


class Logger:

    def __init__(self, name):
        self.name = name

    def msg(self, *args, **kwargs):
        if "header" not in kwargs:
            kwargs["header"] = self.name
        log.msg(*args, **kwargs)

    def err(self, *args, **kwargs):
        if "header" not in kwargs:
            kwargs["header"] = self.name
        log.err(*args, **kwargs)


loggers = {}


def getlogger(name):
    if name not in loggers:
        loggers[name] = Logger(name)
    return loggers[name]


def start_filelog(filename=None, kind="other_log"):
    if filename is None:
        filename = "{}.{}.txt".format(kind, datetime.now().strftime("%Y.%m.%d_%H.%M.%S"))
    fullfile = os.path.abspath(filename)
    try:
        f = open(filename, "w", encoding="utf-8")
    except OSError as e:
        msg(f"Cannot open log file {fullfile} for writing")
        msg(f"{e}")
        msg("Exiting...")
        sys.exit(1)
    log.addObserver(MinecraftLogObserver(f).emit)
    msg(f"Started logging to file {fullfile}")


def start_bot_filelog():
    start_filelog(kind="bot_log")


def start_proxy_filelog():
    start_filelog(kind="proxy_log")


if hasattr(sys.stdout, "reconfigure"):  # a character that the terminal does not know must not lose the line
    sys.stdout.reconfigure(errors="backslashreplace")
log.startLoggingWithObserver(MinecraftLogObserver(sys.stdout).emit, setStdout=0)
default_logger = getlogger("-")
default_logger.msg("Start logging")
msg = default_logger.msg
err = default_logger.err
