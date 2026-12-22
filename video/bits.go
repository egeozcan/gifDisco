package video

import "math/bits"

// bitWriter builds an H.264 raw byte sequence payload, most significant bit first.
type bitWriter struct {
	buf   []byte
	cache uint64
	n     uint // number of pending bits in cache, always < 8 between calls
}

// put writes the low n bits of v. n must be at most 32.
func (w *bitWriter) put(v uint32, n uint) {
	w.cache = w.cache<<n | uint64(v)&(1<<n-1)
	w.n += n
	for w.n >= 8 {
		w.n -= 8
		w.buf = append(w.buf, byte(w.cache>>w.n))
	}
}

func (w *bitWriter) flag(b bool) {
	if b {
		w.put(1, 1)
	} else {
		w.put(0, 1)
	}
}

// ue writes an unsigned Exp-Golomb code.
func (w *bitWriter) ue(v uint32) {
	n := uint(bits.Len32(v + 1))
	w.put(0, n-1)
	w.put(v+1, n)
}

// se writes a signed Exp-Golomb code.
func (w *bitWriter) se(v int) {
	if v > 0 {
		w.ue(uint32(2*v - 1))
	} else {
		w.ue(uint32(-2 * v))
	}
}

// nal terminates the payload and wraps it in a NAL unit with the given header
// byte, inserting the emulation prevention bytes the format requires.
func (w *bitWriter) nal(header byte) []byte {
	w.put(1, 1)
	if w.n > 0 {
		w.put(0, 8-w.n)
	}
	out := make([]byte, 0, len(w.buf)+len(w.buf)/64+1)
	out = append(out, header)
	zeros := 0
	for _, b := range w.buf {
		if zeros >= 2 && b <= 3 {
			out = append(out, 3)
			zeros = 0
		}
		out = append(out, b)
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}
