from . import config, fops, utils


class AABB:
    """ Axis aligned bounding box """
    def __init__(self, min_x, min_y, min_z, max_x, max_y, max_z):
        self.min_x = min_x
        self.min_y = min_y
        self.min_z = min_z
        self.max_x = max_x
        self.max_y = max_y
        self.max_z = max_z
        self.mins = [min_x, min_y, min_z]
        self.maxs = [max_x, max_y, max_z]

    def __add__(self, o):
        return self.offset(o.x, o.y, o.z)

    def __repr__(self):
        return f"AABB [{self.min_x}, {self.min_y}, {self.min_z} : {self.max_x}, {self.max_y}, {self.max_z}]"

    def __eq__(self, o):
        return self.min_x == o.min_x and \
            self.min_y == o.min_y and \
            self.min_z == o.min_z and \
            self.max_x == o.max_x and \
            self.max_y == o.max_y and \
            self.max_z == o.max_z

    def copy(self):
        return AABB(self.min_x,
                    self.min_y,
                    self.min_z,
                    self.max_x,
                    self.max_y,
                    self.max_z)

    @property
    def posx(self):
        return (self.min_x + self.max_x) / 2.0

    @property
    def posz(self):
        return (self.min_z + self.max_z) / 2.0

    @property
    def gridpos_x(self):
        return utils.grid_shift(self.posx)

    @property
    def gridpos_z(self):
        return utils.grid_shift(self.posz)

    @classmethod
    def from_player_coords(cls, coords):
        return cls(
            coords.x - config.PLAYER_RADIUS,
            coords.y,
            coords.z - config.PLAYER_RADIUS,
            coords.x + config.PLAYER_RADIUS,
            coords.y + config.PLAYER_HEIGHT,
            coords.z + config.PLAYER_RADIUS)

    def collides(self, bb):
        for i in range(3):
            if fops.lte(self.maxs[i], bb.mins[i]) or fops.gte(self.mins[i], bb.maxs[i]):
                return False
        return True

    def offset(self, dx=0, dy=0, dz=0):
        return AABB(self.min_x + dx,
                    self.min_y + dy,
                    self.min_z + dz,
                    self.max_x + dx,
                    self.max_y + dy,
                    self.max_z + dz)

    def extend_to(self, dx=0, dy=0, dz=0):
        return AABB(self.min_x if dx == 0 or dx > 0 else self.min_x + dx,
                    self.min_y if dy == 0 or dy > 0 else self.min_y + dy,
                    self.min_z if dz == 0 or dz > 0 else self.min_z + dz,
                    self.max_x if dx == 0 or dx < 0 else self.max_x + dx,
                    self.max_y if dy == 0 or dy < 0 else self.max_y + dy,
                    self.max_z if dz == 0 or dz < 0 else self.max_z + dz)

    def expand(self, dx=0, dy=0, dz=0):
        return AABB(self.min_x - dx,
                    self.min_y - dy,
                    self.min_z - dz,
                    self.max_x + dx,
                    self.max_y + dy,
                    self.max_z + dz)
