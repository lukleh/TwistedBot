package main

import (
	"crypto/sha512"
	"math/bits"
	"slices"
)

// random gives the same numbers as random.Random of Python, a Mersenne Twister, for a text as the seed. The ways to
// measure are chosen with it, so they are those that the Python bot was measured with.
type random struct {
	state [624]uint32
	next  int
}

func newRandom(seed string) *random {
	sum := sha512.Sum512([]byte(seed))
	number := append([]byte(seed), sum[:]...) // a big one, its last byte is the lowest
	slices.Reverse(number)
	var key []uint32
	for i, b := range number {
		if i%4 == 0 {
			key = append(key, 0)
		}
		key[i/4] |= uint32(b) << (i % 4 * 8)
	}
	r := &random{next: 624}
	s := &r.state
	s[0] = 19650218
	for i := 1; i < 624; i++ {
		s[i] = 1812433253*(s[i-1]^s[i-1]>>30) + uint32(i)
	}
	i, j := 1, 0
	step := func(factor uint32) {
		s[i] ^= (s[i-1] ^ s[i-1]>>30) * factor
	}
	turn := func() {
		if i++; i == 624 {
			s[0], i = s[623], 1
		}
	}
	for range max(624, len(key)) {
		step(1664525)
		s[i] += key[j] + uint32(j)
		turn()
		j = (j + 1) % len(key)
	}
	for range 623 {
		step(1566083941)
		s[i] -= uint32(i)
		turn()
	}
	s[0] = 1 << 31
	return r
}

func (r *random) bits(count int) int {
	s := &r.state
	if r.next == 624 {
		for i := range s {
			y := s[i]&(1<<31) | s[(i+1)%624]&(1<<31-1)
			s[i] = s[(i+397)%624] ^ y>>1 ^ y&1*0x9908b0df
		}
		r.next = 0
	}
	y := s[r.next]
	r.next++
	y ^= y >> 11
	y ^= y << 7 & 0x9d2c5680
	y ^= y << 15 & 0xefc60000
	y ^= y >> 18
	return int(y >> (32 - count))
}

func (r *random) below(n int) int {
	for {
		if v := r.bits(bits.Len(uint(n))); v < n {
			return v
		}
	}
}

func choice[T any](r *random, from []T) T { return from[r.below(len(from))] }

// sample of at most 5, for which Python has these two ways.
func sample[T any](r *random, from []T, count int) (out []T) {
	if len(from) <= 21 {
		pool := slices.Clone(from)
		for i := range count {
			j := r.below(len(pool) - i)
			out = append(out, pool[j])
			pool[j] = pool[len(pool)-i-1]
		}
		return out
	}
	chosen := map[int]bool{}
	for range count {
		j := r.below(len(from))
		for chosen[j] {
			j = r.below(len(from))
		}
		chosen[j] = true
		out = append(out, from[j])
	}
	return out
}
