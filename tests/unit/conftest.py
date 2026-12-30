import pytest
from fakes import Recorder

from twistedbot.entities import PLAYER, EntityPlayer
from twistedbot.utils import Vector
from twistedbot.world import World


@pytest.fixture
def world():
    world = World("Boss", "bot")
    world.protocol = Recorder()
    world.logged_in = True
    world.entities.add(EntityPlayer(username="Boss", eid=5, etype=PLAYER, position=Vector(0, 0, 0)))
    return world
