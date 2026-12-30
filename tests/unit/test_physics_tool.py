"""How tools/physics_reference/run.py ends when something goes wrong. A script takes the place of Java."""

import os
import signal
import subprocess
import sys
import time
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[2]


@pytest.fixture
def start(tmp_path):
    """Start the tool with a script instead of Java. Its temporary directory is made in tmp_path / "work"."""
    started = []

    def run(script):
        java = tmp_path / "java"
        java.write_text(f"#!/bin/sh\n{script}\n")
        java.chmod(0o755)
        for name in ("server/versions", "server/libraries", "work"):
            (tmp_path / name).mkdir(parents=True)
        started.append(subprocess.Popen(
            [sys.executable, ROOT / "tools/physics_reference/run.py", "--eula", "--count", "0", "--java", java,
             "--server", tmp_path / "server"], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True,
            env={**os.environ, "PYTHONPATH": str(ROOT), "TMPDIR": str(tmp_path / "work")}))
        return started[0]
    yield run
    started[0].kill()
    started[0].communicate()


@pytest.mark.parametrize("number", [signal.SIGTERM, signal.SIGHUP])
def test_stopped_from_outside(start, tmp_path, number):
    """Nothing is left behind, neither the server nor its directory."""
    pid_file = tmp_path / "pid"
    tool = start(f"echo $$ > {pid_file}.new; mv {pid_file}.new {pid_file}; exec sleep 60")
    end = time.monotonic() + 30
    while not pid_file.exists() and time.monotonic() < end:
        time.sleep(0.05)
    tool.send_signal(number)
    assert tool.wait(10) == 128 + number
    with pytest.raises(ProcessLookupError):
        os.kill(int(pid_file.read_text()), 0)
    assert not list((tmp_path / "work").iterdir())


def test_the_reason_of_a_failure_is_shown(start):
    """Also with an answer, which may be only a part of it."""
    tool = start("echo A > answers.txt; echo FAILED TO BIND; exit 1")
    output, _ = tool.communicate(timeout=30)
    assert tool.returncode == 1
    assert "FAILED TO BIND" in output
    assert "Traceback" not in output
