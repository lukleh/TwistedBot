package sight

import (
	"math"
	"math/rand/v2"
	"slices"

	"github.com/lukleh/TwistedBot/internal/blocks"
	"github.com/lukleh/TwistedBot/internal/gamedata"
	"github.com/lukleh/TwistedBot/internal/geom"
	"github.com/lukleh/TwistedBot/internal/grid"
)

// A look asks for millions of blocks, and nearly all are air or known already. So it goes by sections of 16x16x16
// blocks: in one of nothing but air that is known, a ray only counts its steps. What one sees is the same, and in the
// same order, as with look and canSee for each block. The tests compare them.

// Look returns the blocks that one sees from there and that are other than what is known. Many looks from one place find
// more than one: far away a ray does not hit each block, and near it tries other parts of each. The seed is another one
// for each look.
func Look(world, known *grid.View, eyes geom.Vec, seed uint64) []geom.Cell {
	if world.IsChanged() || known.IsChanged() {
		panic("only the world as it is can be looked at")
	}
	s := newScene(world, known, eyes)
	random := rand.New(rand.NewPCG(seed, 1))
	for range rays {
		up := random.Float64()*2 - 1
		if random.IntN(3) > 0 {
			up *= 0.35
		}
		turn, across := random.Float64()*2*math.Pi, math.Sqrt(1-up*up)
		s.far(geom.Vec{X: across * math.Cos(turn), Y: up, Z: across * math.Sin(turn)})
	}
	s.near(random)
	return s.news
}

// What a block does to a ray, by the number of its state.
const (
	letsThrough = iota
	stops
	stopsByShape
)

var does = func() []uint8 {
	out := make([]uint8, gamedata.StateCount+1)
	for id := range out {
		switch state := blocks.Of(id); {
		case state.IsSeeThrough:
			out[id] = letsThrough
		case state.IsFull || state.IsLava:
			out[id] = stops
		default:
			out[id] = stopsByShape
		}
	}
	return out
}()

const (
	size      = 16
	notLoaded = -1 // instead of the number of a state
)

const (
	notChecked = iota
	isSame
	isOther
)

// section has what is there and what is known of it.
type section struct {
	world, known       *[size * size * size]uint16 // nil when all are the one
	oneWorld, oneKnown int
	isClear            bool // one sees through all of it
	sameness           uint8
	found              *[size * size * size / 64]uint64 // what is among the news already
}

func (s *section) at(i int) int {
	if s.world != nil {
		return int(s.world[i])
	}
	return s.oneWorld
}

func (s *section) knownAt(i int) int {
	if s.known != nil {
		return int(s.known[i])
	}
	return s.oneKnown
}

// isKnown is whether nothing in it is other than what is known.
func (s *section) isKnown() bool {
	if s.sameness == notChecked {
		s.sameness = isOther
		if s.compare() {
			s.sameness = isSame
		}
	}
	return s.sameness == isSame
}

func (s *section) compare() bool {
	switch {
	case s.world == nil && s.known == nil:
		return s.oneWorld == s.oneKnown
	case s.world != nil && s.known != nil:
		return s.world == s.known || *s.world == *s.known
	case s.world != nil:
		return isAll(s.world, s.oneKnown)
	}
	return isAll(s.known, s.oneWorld)
}

func isAll(states *[size * size * size]uint16, one int) bool {
	return !slices.ContainsFunc(states[:], func(id uint16) bool { return int(id) != one })
}

// scene is all that can be seen from a place: a cube of sections around it.
type scene struct {
	eyes     geom.Vec
	low      geom.Cell // the first section, its place divided by 16
	count    int       // in each direction
	sections []section // by x, z and y; nothing is loaded where oneWorld is notLoaded
	clearUp  int       // from this y on there is only air that is known
	news     []geom.Cell
}

func newScene(world, known *grid.View, eyes geom.Vec) *scene {
	most := max(int(math.Ceil(farthest)), nearAcross, nearUp) + 2 // a ray ends in the cell after
	here := eyes.Cell()
	s := &scene{eyes: eyes, low: geom.Cell{X: (here.X - most) >> 4, Y: (here.Y - most) >> 4, Z: (here.Z - most) >> 4}}
	s.count = (2*most)/size + 2
	s.sections = make([]section, s.count*s.count*s.count)
	s.clearUp = math.MinInt
	for x := range s.count {
		for z := range s.count {
			column := grid.Column{X: s.low.X + x, Z: s.low.Z + z}
			there, old := world.Chunk(column), known.Chunk(column)
			if there != nil && there.MinY%size != 0 || old != nil && old.MinY%size != 0 {
				panic("the world has to begin at a multiple of 16") // the game allows no other
			}
			for y := range s.count {
				p := &s.sections[(x*s.count+z)*s.count+y]
				p.oneWorld, p.oneKnown = notLoaded, notLoaded
				if there == nil {
					continue
				}
				bottom := (s.low.Y + y) * size
				p.oneWorld, p.world = there.Section(bottom)
				if old != nil {
					p.oneKnown, p.known = old.Section(bottom)
				}
				p.isClear = p.world == nil && does[p.oneWorld] == letsThrough
				if !p.isClear || p.known != nil || p.oneWorld != p.oneKnown {
					s.clearUp = max(s.clearUp, bottom+size)
				}
			}
		}
	}
	return s
}

func (s *scene) section(x, y, z int) *section {
	return &s.sections[((x>>4-s.low.X)*s.count+z>>4-s.low.Z)*s.count+y>>4-s.low.Y]
}

// state is that of the world, notLoaded where there is none.
func (s *scene) state(x, y, z int) int { return s.section(x, y, z).at(index(x, y, z)) }

func index(x, y, z int) int { return y&15<<8 | z&15<<4 | x&15 }

func (s *scene) isFound(p *section, i int) bool {
	return p.found != nil && p.found[i/64]>>(i%64)&1 != 0
}

func (s *scene) seen(p *section, x, y, z int) {
	i := index(x, y, z)
	if p.found == nil {
		p.found = new([size * size * size / 64]uint64)
	}
	if p.found[i/64]>>(i%64)&1 == 0 {
		p.found[i/64] |= 1 << (i % 64)
		s.news = append(s.news, geom.Cell{X: x, Y: y, Z: z})
	}
}

// ray is at one cell after the other, as in walk, with the very same rounding.
type ray struct {
	x, y, z             int
	stepX, stepY, stepZ int
	borderX, perX       float64
	borderY, perY       float64
	borderZ, perZ       float64
}

func along(origin, direction geom.Vec) (r ray) {
	cell := origin.Cell()
	r.x, r.y, r.z = cell.X, cell.Y, cell.Z
	r.stepX, r.perX, r.borderX = onAxis(cell.X, origin.X, direction.X)
	r.stepY, r.perY, r.borderY = onAxis(cell.Y, origin.Y, direction.Y)
	r.stepZ, r.perZ, r.borderZ = onAxis(cell.Z, origin.Z, direction.Z)
	return r
}

func onAxis(cell int, start, d float64) (step int, perCell, border float64) {
	switch {
	case d > 0:
		return 1, 1 / d, (float64(cell) + 1 - start) / d
	case d < 0:
		return -1, -1 / d, (float64(cell) - start) / d
	}
	return 0, math.Inf(1), math.Inf(1)
}

// next cell, and how far it is. Changed has bits above the lowest four when it is in another section.
func (r *ray) next() (travelled float64, changed int) {
	if r.borderY < r.borderX {
		if r.borderZ < r.borderY {
			return r.nextZ()
		}
		travelled, changed = r.borderY, r.y
		r.borderY += r.perY
		r.y += r.stepY
		return travelled, changed ^ r.y
	}
	if r.borderZ < r.borderX {
		return r.nextZ()
	}
	travelled, changed = r.borderX, r.x
	r.borderX += r.perX
	r.x += r.stepX
	return travelled, changed ^ r.x
}

func (r *ray) nextZ() (travelled float64, changed int) {
	travelled, changed = r.borderZ, r.z
	r.borderZ += r.perZ
	r.z += r.stepZ
	return travelled, changed ^ r.z
}

// isHit is whether the ray meets the shape of a block that does not fill its cell.
func isHit(id int, r *ray, eyes, direction geom.Vec) bool {
	for _, box := range blocks.Of(id).Outline {
		if box.At(geom.Cell{X: r.x, Y: r.y, Z: r.z}).Hits(eyes, direction) {
			return true
		}
	}
	return false
}

// far is look for one of the many rays.
func (s *scene) far(direction geom.Vec) {
	r := along(s.eyes, direction)
	p := s.section(r.x, r.y, r.z)
	isBoring := p.isClear && p.isKnown()
	for travelled, changed := 0.0, 0; travelled <= farthest; travelled, changed = r.next() {
		if changed > 15 || changed < 0 {
			if r.y >= s.clearUp && r.stepY >= 0 {
				return
			}
			p = s.section(r.x, r.y, r.z)
			isBoring = p.isClear && p.isKnown()
		}
		if isBoring {
			continue
		}
		i := index(r.x, r.y, r.z)
		id := p.at(i)
		if id == notLoaded {
			return
		}
		does := does[id]
		if does == stopsByShape && !isHit(id, &r, s.eyes, direction) {
			continue
		}
		if p.knownAt(i) != id {
			s.seen(p, r.x, r.y, r.z)
		}
		if does != letsThrough {
			return
		}
	}
}

// reaches is the function of this name, for the scene.
func (s *scene) reaches(point geom.Vec, cell geom.Cell) bool {
	direction := point.Sub(s.eyes)
	r := along(s.eyes, direction)
	p := s.section(r.x, r.y, r.z)
	for travelled, changed := 0.0, 0; travelled <= 1+inside; travelled, changed = r.next() {
		if changed > 15 || changed < 0 {
			p = s.section(r.x, r.y, r.z)
		}
		isThere := r.x == cell.X && r.y == cell.Y && r.z == cell.Z
		if p.isClear && !isThere {
			continue
		}
		id := p.at(index(r.x, r.y, r.z))
		if id == notLoaded {
			return false
		}
		does := does[id]
		if does == stopsByShape && !isHit(id, &r, s.eyes, direction) {
			continue
		}
		if isThere || does != letsThrough {
			return isThere
		}
	}
	return false
}

// near looks at each block around by itself.
func (s *scene) near(random *rand.Rand) {
	here := s.eyes.Cell()
	for x := here.X - nearAcross; x <= here.X+nearAcross; x++ {
		for z := here.Z - nearAcross; z <= here.Z+nearAcross; z++ {
			for y := here.Y - nearUp; y <= here.Y+nearUp; y++ {
				p := s.section(x, y, z)
				if p.oneWorld == notLoaded || p.isKnown() {
					y |= 15 // to the next one
					continue
				}
				i := index(x, y, z)
				id := p.at(i)
				if p.knownAt(i) == id || s.isFound(p, i) || !s.isOpen(x, y, z, id) {
					continue
				}
				part := geom.Vec{X: random.Float64(), Y: random.Float64(), Z: random.Float64()}
				cell := geom.Cell{X: x, Y: y, Z: z}
				if sidesInSight(s.eyes, cell, blocks.Of(id), s.reaches, func(yield func(geom.Vec) bool) {
					_ = yield(geom.Vec{X: .5, Y: .5, Z: .5}) && yield(part)
				}) {
					s.seen(p, x, y, z)
				}
			}
		}
	}
}

// isOpen is the function of this name, for the scene.
func (s *scene) isOpen(x, y, z, id int) bool {
	isFull := func(id int) bool { return id != notLoaded && does[id] != letsThrough && blocks.Of(id).IsFull }
	if !isFull(id) {
		return true
	}
	at := s.eyes.Cell()
	wayX, wayY, wayZ := sign(at.X-x), sign(at.Y-y), sign(at.Z-z)
	return wayX != 0 && !isFull(s.state(x+wayX, y, z)) || wayY != 0 && !isFull(s.state(x, y+wayY, z)) ||
		wayZ != 0 && !isFull(s.state(x, y, z+wayZ))
}
