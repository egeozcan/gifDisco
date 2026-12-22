package video

import (
	"math"
	"math/bits"
)

// boolEncoder is the arithmetic coder of VP8, from RFC 6386 section 7.
type boolEncoder struct {
	buf    []byte
	low    uint64
	bounds uint32 // size of the current interval, from 128 to 255
	n      uint   // number of bits in low above the 8 that line up with bounds
}

func newBoolEncoder() *boolEncoder { return &boolEncoder{bounds: 255} }

// put writes a bit that has a chance of prob/256 to be zero.
func (e *boolEncoder) put(bit bool, prob uint8) {
	split := 1 + (e.bounds-1)*uint32(prob)>>8
	if bit {
		e.low += uint64(split)
		e.bounds -= split
	} else {
		e.bounds = split
	}
	shift := uint(bits.LeadingZeros8(uint8(e.bounds)))
	e.bounds <<= shift
	e.shift(shift)
}

func (e *boolEncoder) shift(n uint) {
	e.low <<= n
	e.n += n
	for e.n >= 8 {
		if e.low>>(e.n+8) != 0 { // carry into the bytes already written
			i := len(e.buf) - 1
			for ; e.buf[i] == 0xFF; i-- {
				e.buf[i] = 0
			}
			e.buf[i]++
		}
		e.buf = append(e.buf, byte(e.low>>e.n))
		e.low &= 1<<e.n - 1
		e.n -= 8
	}
}

// bits writes the low n bits of v, most significant first, without modeling.
func (e *boolEncoder) bits(v uint32, n uint) {
	for n > 0 {
		n--
		e.put(v>>n&1 != 0, 128)
	}
}

// finish returns everything written.
func (e *boolEncoder) finish() []byte {
	e.shift(24) // includes a spare byte, so that decoders don't read past the end
	return e.buf
}

// bitCost is the cost of writing a bit in 1/256ths of a bit.
func bitCost(bit bool, prob uint8) int32 {
	p := float64(prob) / 256
	if bit {
		p = 1 - p
	}
	return int32(math.Round(-256 * math.Log2(p)))
}
