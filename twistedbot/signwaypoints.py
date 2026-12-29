"""Waypoints: places that players mark with signs. The format of the text is described in README."""

import re

from . import logbot

log = logbot.getlogger("SIGNS")

NUMBER = re.compile(r"-?\d+([.,]\d+)?")


class Sign:
    def __init__(self, coords, lines):
        lines = [" ".join(line.lower().split()) for line in lines]
        self.coords = coords
        self.lines = lines
        self.is_waypoint = lines[0] == "waypoint"
        self.group = lines[2]
        if NUMBER.fullmatch(lines[1]):
            self.value = float(lines[1].replace(",", "."))
            self.name = lines[3] or ("" if self.group else lines[1])
        else:
            self.value = None
            self.name = lines[1]

    @property
    def is_groupable(self):
        return bool(self.group) and self.value is not None

    @property
    def order(self):
        return self.value, self.coords.tuple  # signs with the same number still have an order

    def __repr__(self):
        return f"$coords:{self.coords} group:{self.group} value:{self.value} name:{self.name}$"


class SignWayPoints:
    def __init__(self, grid):
        self.grid = grid
        self.signs = {}

    def update_sign(self, coords, lines):
        sign = Sign(coords, lines)
        known = self.signs.get(coords)
        if known is not None and known.lines == sign.lines:  # sent again with the chunk, that does not make it newer
            return
        self.signs.pop(coords, None)
        if sign.is_waypoint:
            self.signs[coords] = sign

    def forget_broken(self, coords):
        """One in a part of the world that is not loaded is believed to be still there."""
        if (coords in self.signs and self.grid.is_loaded(coords.x, coords.z)
                and not self.grid.get_state(*coords.tuple).is_sign):
            del self.signs[coords]

    def check_sign(self, sign):
        """Whether the sign is still there."""
        self.forget_broken(sign.coords)
        return sign.coords in self.signs

    def existing(self):
        """Signs that are still there, the newest first."""
        return [s for s in reversed(list(self.signs.values())) if self.check_sign(s)]

    def group(self, name):
        """Signs of the group in their order."""
        return sorted((s for s in self.existing() if s.is_groupable and s.group == name), key=lambda s: s.order)

    def has_group(self, name):
        return bool(self.group(name))

    def find(self, name):
        """Sign with the name, or with the group and order separated by a space. None when there is not any."""
        for sign in self.existing():
            if sign.name and sign.name == name:
                return sign
        group, _, order = name.rpartition(" ")
        if NUMBER.fullmatch(order):
            value = float(order.replace(",", "."))
            return next((s for s in self.group(group) if s.value == value), None)
        return None

    def next_rotate(self, group, current, forward):
        """After the last sign goes the first one. Returns the sign and the direction."""
        signs = self.group(group)
        if current is None:
            return signs[0], forward
        return next((s for s in signs if s.order > current.order), signs[0]), forward

    def next_circulate(self, group, current, forward):
        """At the end turns back. Returns the sign and the direction."""
        signs = self.group(group)
        if current is None:
            return signs[0], forward
        after = [s for s in signs if s.order > current.order]
        before = [s for s in signs if s.order < current.order]
        if forward and not after or not forward and not before:
            forward = not forward
        if forward and after:
            return after[0], forward
        if not forward and before:
            return before[-1], forward
        return signs[0], forward
