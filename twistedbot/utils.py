import asyncio
import math
import signal

cross = [(i, j) for i in (-1, 0, 1) for j in (-1, 0, 1) if ((i == 0) or (j == 0)) and (j != i)]
corners = [(i, j) for i in (-1, 0, 1) for j in (-1, 0, 1) if (i != 0) and (j != 0)]
adjacency = cross + corners


def do_later(delay, fn, *args):
    return asyncio.get_running_loop().call_later(delay, fn, *args)


def spawn(coroutine):
    """Run it as a task of its own. Its error goes at once to the exception handler of the loop.

    Whoever calls this keeps the task, the loop itself does not.
    """
    task = asyncio.create_task(coroutine)
    task.add_done_callback(lambda task: task.cancelled() or task.result())
    return task


def fail(error, message):
    """The same as an error in a task: the program ends."""
    asyncio.get_running_loop().call_exception_handler({"message": message, "exception": error})


def stop_on_signals(stop):
    for number in (signal.SIGINT, signal.SIGTERM):
        asyncio.get_running_loop().add_signal_handler(number, stop.set)


def port_number(text):
    """Type of an argument on the command line."""
    port = int(text)
    if not 0 < port < 65536:
        raise ValueError(text)
    return port


def printable(text):
    """Without the characters for which the server disconnects."""
    return "".join(c for c in text if c >= " " and c not in "\x7f\u00a7")


def grid_shift(v):
    return int(math.floor(v))


def vector_to_yaw_pitch(x, y, z):
    """Angles in degrees: yaw 0 is south (+z) and 90 west (-x), pitch 90 is down."""
    yaw = math.degrees(math.atan2(-x, z))
    pitch = -math.degrees(math.atan2(y, math.hypot(x, z)))
    return yaw, pitch


def yaw_pitch_to_vector(yaw, pitch):
    yaw = math.radians(yaw)
    pitch = math.radians(pitch)
    return Vector(-math.cos(pitch) * math.sin(yaw), -math.sin(pitch), math.cos(pitch) * math.cos(yaw))


class Vector:
    def __init__(self, x, y, z):
        self.x = x
        self.y = y
        self.z = z

    def __hash__(self):
        return hash((self.x, self.y, self.z))

    def __eq__(self, o):
        return isinstance(o, Vector) and self.x == o.x and self.y == o.y and self.z == o.z

    def __ne__(self, o):
        return not self.__eq__(o)

    def __add__(self, v):
        return Vector(self.x + v.x, self.y + v.y, self.z + v.z)

    def __sub__(self, v):
        return Vector(self.x - v.x, self.y - v.y, self.z - v.z)

    def __mul__(self, m):
        return Vector(self.x * m, self.y * m, self.z * m)

    def __truediv__(self, d):
        return Vector(self.x / d, self.y / d, self.z / d)

    def __repr__(self):
        return f"<{self.x} {self.y} {self.z}>"

    @property
    def tuple(self):
        return (self.x, self.y, self.z)

    @property
    def size(self):
        return math.sqrt(pow(self.x, 2) + pow(self.y, 2) + pow(self.z, 2))

    @property
    def manhatan_size(self):
        return abs(self.x) + abs(self.y) + abs(self.z)

    def normalize(self):
        d = self.size
        if d < 0.0001:
            self.x = 0
            self.y = 0
            self.z = 0
        else:
            self.x = self.x / d
            self.y = self.y / d
            self.z = self.z / d

    @property
    def size_pow(self):
        return pow(self.x, 2) + pow(self.y, 2) + pow(self.z, 2)

    def offset(self, dx=0, dy=0, dz=0):
        return Vector(self.x + dx, self.y + dy, self.z + dz)

    def copy(self):
        return Vector(self.x, self.y, self.z)

    def grid_shift(self):
        return Vector(grid_shift(self.x), grid_shift(self.y), grid_shift(self.z))

    def distance(self, v):
        return (self - v).size


class Vector2D:
    def __init__(self, x, z):
        self.x = x
        self.z = z

    def __repr__(self):
        return f"<{self.x} {self.z}>"

    def __sub__(self, v):
        return Vector2D(self.x - v.x, self.z - v.z)

    @property
    def size(self):
        return math.hypot(self.x, self.z)

    def normalize(self):
        d = self.size
        if d < 0.0001:
            self.x = 0
            self.z = 0
        else:
            self.x = self.x / d
            self.z = self.z / d


def rotate_vector(v, yaw, pitch):
    """Turn a vector first by the pitch and then by the yaw, in degrees. [Vec3.xRot, Vec3.yRot]"""
    cos, sin = math.cos(math.radians(pitch)), math.sin(math.radians(pitch))
    v = Vector(v.x, v.y * cos + v.z * sin, v.z * cos - v.y * sin)
    cos, sin = math.cos(math.radians(yaw)), math.sin(math.radians(yaw))
    return Vector(v.x * cos + v.z * sin, v.y, v.z * cos - v.x * sin)
