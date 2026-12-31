package geom

import (
	"math"
	"math/big"
	"testing"
)

func TestAngles(t *testing.T) {
	for _, c := range []struct {
		direction  Vec
		yaw, pitch float64
	}{
		{Vec{0, 0, 1}, 0, 0}, {Vec{-1, 0, 0}, 90, 0}, {Vec{1, 0, 0}, -90, 0}, {Vec{0, 1, 1}, 0, -45}, {Vec{0, -1, 1}, 0, 45},
		{Vec{0, 3, 4}, 0, -36.8699},
	} {
		yaw, pitch := c.direction.Angles()
		if math.Abs(yaw-c.yaw) > 1e-4 || math.Abs(pitch-c.pitch) > 1e-4 {
			t.Errorf("%v: %v %v", c.direction, yaw, pitch)
		}
		if back := Direction(yaw, pitch); back.Distance(c.direction.Normalized()) > 1e-6 {
			t.Errorf("%v is %v again", c.direction, back)
		}
	}
}

// Where one rounding instead of two gives another number, it has to be the one of two.
func TestProductsAreRoundedBeforeTheSum(t *testing.T) {
	differ := 0
	for i := range 1000 {
		v := Vec{0.1 + float64(i)/997, 0.3 + float64(i)/991, 0}
		x, y := big.NewFloat(v.X), big.NewFloat(v.Y)
		xx, _ := new(big.Float).SetPrec(200).Mul(x, x).Float64()
		yy, _ := new(big.Float).SetPrec(200).Mul(y, y).Float64()
		if want := xx + yy; v.SizeSquared() != want {
			t.Fatal(v, v.SizeSquared(), want)
		}
		if math.FMA(v.X, v.X, yy) != xx+yy {
			differ++
		}
	}
	if differ == 0 {
		t.Error("these numbers show nothing")
	}
}

func TestText(t *testing.T) {
	if got := (Vec{1, -0.5, 1e-7}).String() + (Cell{1, -2, 3}).String(); got != "<1.0 -0.5 1e-07><1 -2 3>" {
		t.Error(got)
	}
}

func TestBoxes(t *testing.T) {
	a := Box{0, 0, 0, 1, 1, 1}
	if a.Collides(a.Offset(1, 0, 0)) || a.Collides(a.Offset(1-1e-7, 0, 0)) || !a.Collides(a.Offset(0.99, 0, -0.99)) {
		t.Error("to touch is not to collide")
	}
	if got := a.ExtendTo(-1, 2, 0); got != (Box{-1, 0, 0, 1, 3, 1}) {
		t.Error(got)
	}
	for _, c := range []struct {
		low, high  float64
		first, end int
	}{{0, 1, 0, 1}, {0.5, 1.5, 0, 2}, {-0.3, 0.3, -1, 1}, {2, 2, 2, 3}, {1 - 1e-9, 2 + 1e-9, 1, 2}} {
		if first, end := Span(c.low, c.high); first != c.first || end != c.end {
			t.Errorf("%v: %d %d", c, first, end)
		}
	}
}
