// Package geom has points, cells and boxes.
//
// The physics has to compute the same doubles as the official code. On some processors Go joins x*y + z into one
// operation that rounds only once, which gives another last digit. A conversion forbids it, so products that are added
// to something are written as float64(x*y) + z, here and in the physics.
package geom

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Tolerance of comparisons. It is absolute: a relative one grows with the distance from the origin of the world and
// would reach several centimetres at coordinates that players do visit.
const Tolerance = 1e-6

func Eq(a, b float64) bool  { return math.Abs(a-b) <= Tolerance }
func Lt(a, b float64) bool  { return b-a > Tolerance }
func Gt(a, b float64) bool  { return a-b > Tolerance }
func Lte(a, b float64) bool { return a-b <= Tolerance }
func Gte(a, b float64) bool { return b-a <= Tolerance }

// farthest coordinate of a cell, much more than a world has. Beyond the range of an int each processor makes another
// number of it, and a loop up to the highest one never ends.
const farthest = 1 << 40

// Floor is the number of the cell with this coordinate.
func Floor(v float64) int { return int(math.Floor(max(-farthest, min(farthest, v)))) }

// Vec is a point or a direction.
type Vec struct{ X, Y, Z float64 }

func (v Vec) Add(o Vec) Vec              { return Vec{v.X + o.X, v.Y + o.Y, v.Z + o.Z} }
func (v Vec) Sub(o Vec) Vec              { return Vec{v.X - o.X, v.Y - o.Y, v.Z - o.Z} }
func (v Vec) Mul(m float64) Vec          { return Vec{v.X * m, v.Y * m, v.Z * m} }
func (v Vec) Offset(x, y, z float64) Vec { return Vec{v.X + x, v.Y + y, v.Z + z} }
func (v Vec) SizeSquared() float64       { return float64(v.X*v.X) + float64(v.Y*v.Y) + float64(v.Z*v.Z) }
func (v Vec) Size() float64              { return math.Sqrt(v.SizeSquared()) }
func (v Vec) Distance(o Vec) float64     { return v.Sub(o).Size() }

// Cell is the one with the point in it.
func (v Vec) Cell() Cell { return Cell{Floor(v.X), Floor(v.Y), Floor(v.Z)} }

// Normalized has the size 1, or 0 when it was nearly that.
func (v Vec) Normalized() Vec {
	size := v.Size()
	if size < 0.0001 {
		return Vec{}
	}
	return Vec{v.X / size, v.Y / size, v.Z / size}
}

func (v Vec) String() string {
	return "<" + number(v.X) + " " + number(v.Y) + " " + number(v.Z) + ">"
}

// number always has a decimal point, so a log shows whether something is a place or a cell.
func number(v float64) string {
	text := strconv.FormatFloat(v, 'g', -1, 64)
	if v == math.Trunc(v) && math.Abs(v) < 1e15 {
		text = strconv.FormatFloat(v, 'f', 1, 64)
	}
	return text
}

// Cell are the coordinates of a block.
type Cell struct{ X, Y, Z int }

func (c Cell) Offset(x, y, z int) Cell { return Cell{c.X + x, c.Y + y, c.Z + z} }
func (c Cell) Add(o Cell) Cell         { return Cell{c.X + o.X, c.Y + o.Y, c.Z + o.Z} }
func (c Cell) Sub(o Cell) Cell         { return Cell{c.X - o.X, c.Y - o.Y, c.Z - o.Z} }

// Vec is the corner with the lowest coordinates.
func (c Cell) Vec() Vec { return Vec{float64(c.X), float64(c.Y), float64(c.Z)} }

// Distance between two cells, corner to corner.
func (c Cell) Distance(o Cell) float64 { return c.Vec().Distance(o.Vec()) }
func (c Cell) String() string          { return fmt.Sprintf("<%d %d %d>", c.X, c.Y, c.Z) }

// Less orders cells by x, y and z, for results that do not depend on the order of a map.
func (c Cell) Less(o Cell) bool {
	if c.X != o.X {
		return c.X < o.X
	}
	if c.Y != o.Y {
		return c.Y < o.Y
	}
	return c.Z < o.Z
}

// Vec2 is a direction on the ground.
type Vec2 struct{ X, Z float64 }

func (v Vec2) Sub(o Vec2) Vec2 { return Vec2{v.X - o.X, v.Z - o.Z} }
func (v Vec2) Size() float64   { return math.Hypot(v.X, v.Z) }

func (v Vec2) Normalized() Vec2 {
	size := v.Size()
	if size < 0.0001 {
		return Vec2{}
	}
	return Vec2{v.X / size, v.Z / size}
}

// Radians and Degrees multiply and divide in the order in which the formulas elsewhere expect it.
func Radians(degrees float64) float64 { return degrees * (math.Pi / 180) }
func Degrees(radians float64) float64 { return radians * (180 / math.Pi) }

// Angles in degrees: yaw 0 is south (+z) and 90 west (-x), pitch 90 is down.
func (v Vec) Angles() (yaw, pitch float64) {
	return Degrees(math.Atan2(-v.X, v.Z)), -Degrees(math.Atan2(v.Y, math.Hypot(v.X, v.Z)))
}

// Direction has the size 1.
func Direction(yaw, pitch float64) Vec {
	yaw, pitch = Radians(yaw), Radians(pitch)
	return Vec{-math.Cos(pitch) * math.Sin(yaw), -math.Sin(pitch), math.Cos(pitch) * math.Cos(yaw)}
}

// Rotated first by the pitch and then by the yaw, in degrees. [Vec3.xRot, Vec3.yRot]
func (v Vec) Rotated(yaw, pitch float64) Vec {
	cos, sin := math.Cos(Radians(pitch)), math.Sin(Radians(pitch))
	v = Vec{v.X, float64(v.Y*cos) + float64(v.Z*sin), float64(v.Z*cos) - float64(v.Y*sin)}
	cos, sin = math.Cos(Radians(yaw)), math.Sin(Radians(yaw))
	return Vec{float64(v.X*cos) + float64(v.Z*sin), v.Y, float64(v.Z*cos) - float64(v.X*sin)}
}

// Join is for log lines.
func Join[T fmt.Stringer](values []T) string {
	texts := make([]string, len(values))
	for i, v := range values {
		texts[i] = v.String()
	}
	return strings.Join(texts, ", ")
}
