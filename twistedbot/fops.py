"""Comparisons of coordinates that ignore rounding errors.

The tolerance is absolute: a relative one grows with the distance from the world origin and would reach
several centimetres at coordinates that players do visit.
"""

TOLERANCE = 1e-6


def eq(a, b):
    return abs(a - b) <= TOLERANCE


def lt(a, b):
    return b - a > TOLERANCE


def gt(a, b):
    return a - b > TOLERANCE


def lte(a, b):
    return a - b <= TOLERANCE


def gte(a, b):
    return b - a <= TOLERANCE
