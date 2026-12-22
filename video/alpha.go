package video

import (
	"image"
	"math/bits"
	"sort"
)

// The transparency of a lossy WebP frame is stored separately, as the green
// channel of an image in the lossless WebP format. This only uses the parts of
// that format that suit mostly uniform images: Huffman codes, and references to
// pixels nearby.

const (
	alphaLengths    = 24   // number of length prefixes, coming after the 256 values
	alphaMaxLength  = 4096 // longest reference
	alphaMinLength  = 3    // shorter references aren't worth it
	alphaDistances  = 40   // number of distance prefixes
	alphaCompressed = 1    // chunk header: lossless compression, no filter
)

// alphaChunk returns the contents of an ALPH chunk, or nil if the image is opaque.
func alphaChunk(img *image.RGBA) []byte {
	if img.Opaque() {
		return nil
	}
	size := img.Bounds().Size()
	alpha := make([]uint8, 0, size.X*size.Y)
	for y := 0; y < size.Y; y++ {
		for x := 0; x < size.X; x++ {
			alpha = append(alpha, img.Pix[y*img.Stride+x*4+3])
		}
	}

	// Either a value, or a reference with a length and distance code
	type symbol struct{ value, length, distance int }
	var symbols []symbol
	valueCounts := make([]int, 256+alphaLengths)
	distanceCounts := make([]int, alphaDistances)

	// The pixels above, left, above left and above right, in the order of
	// their distance codes, which start at 1
	distances := [4]int{size.X, 1, size.X + 1, size.X - 1}
	for pos := 0; pos < len(alpha); {
		best, code := 0, 0
		for i, d := range distances {
			if d < 1 || d > pos {
				continue
			}
			n := 0
			for n < alphaMaxLength && pos+n < len(alpha) && alpha[pos+n] == alpha[pos+n-d] {
				n++
			}
			if n > best {
				best, code = n, i+1
			}
		}
		if best >= alphaMinLength {
			symbols = append(symbols, symbol{length: best, distance: code})
			prefix, _, _ := prefixCode(best)
			valueCounts[256+prefix]++
			prefix, _, _ = prefixCode(code)
			distanceCounts[prefix]++
			pos += best
		} else {
			symbols = append(symbols, symbol{value: int(alpha[pos])})
			valueCounts[alpha[pos]]++
			pos++
		}
	}

	w := &lsbWriter{buf: []byte{alphaCompressed}}
	w.put(0, 1) // no transforms
	w.put(0, 1) // no color cache
	w.put(0, 1) // a single set of Huffman codes
	values := w.huffmanCode(valueCounts)
	for i := 0; i < 3; i++ {
		w.huffmanCode([]int{1}) // red, blue and alpha: always zero, which takes no bits
	}
	distanceCodes := w.huffmanCode(distanceCounts)
	for _, s := range symbols {
		if s.length == 0 {
			w.code(values[s.value])
			continue
		}
		prefix, extra, n := prefixCode(s.length)
		w.code(values[256+prefix])
		w.put(extra, n)
		prefix, extra, n = prefixCode(s.distance)
		w.code(distanceCodes[prefix])
		w.put(extra, n)
	}
	return w.finish()
}

// prefixCode splits a length or distance into a prefix and extra bits.
func prefixCode(v int) (prefix int, extra uint32, n uint) {
	v--
	if v < 4 {
		return v, 0, 0
	}
	n = uint(bits.Len(uint(v))) - 2
	return int(2*(n+1)) + v>>n&1, uint32(v & (1<<n - 1)), n
}

// lsbWriter writes bits, least significant first.
type lsbWriter struct {
	buf   []byte
	cache uint64
	n     uint
}

func (w *lsbWriter) put(v uint32, n uint) {
	w.cache |= uint64(v) << w.n
	w.n += n
	for w.n >= 8 {
		w.buf = append(w.buf, byte(w.cache))
		w.cache >>= 8
		w.n -= 8
	}
}

func (w *lsbWriter) finish() []byte {
	if w.n > 0 {
		w.put(0, 8-w.n)
	}
	return w.buf
}

// huffman is a Huffman code word, ready to be written.
type huffman struct {
	bits uint32
	n    uint
}

func (w *lsbWriter) code(c huffman) { w.put(c.bits, c.n) }

// huffmanCode builds and writes a code for symbols that occur counts times.
func (w *lsbWriter) huffmanCode(counts []int) []huffman {
	var used []int
	for s, n := range counts {
		if n > 0 {
			used = append(used, s)
		}
	}
	if len(used) <= 2 && (len(used) == 0 || used[len(used)-1] < 256) {
		// There is a short form for codes with one or two symbols
		if len(used) == 0 {
			used = []int{0}
		}
		w.put(1, 1)
		w.put(uint32(len(used)-1), 1)
		w.put(1, 1) // the first symbol has 8 bits
		for _, s := range used {
			w.put(uint32(s), 8)
		}
		codes := make([]huffman, len(counts))
		if len(used) == 2 {
			codes[used[0]], codes[used[1]] = huffman{0, 1}, huffman{1, 1}
		}
		return codes
	}

	// Code lengths are run-length encoded, and those symbols Huffman coded too
	lengths := huffmanLengths(counts, 15)
	type run struct {
		symbol int
		extra  uint32
		n      uint
	}
	var runs []run
	for i := 0; i < len(lengths); {
		n := 1
		for i+n < len(lengths) && lengths[i+n] == lengths[i] {
			n++
		}
		switch {
		case lengths[i] == 0 && n >= 11:
			if n > 138 {
				n = 138
			}
			runs = append(runs, run{18, uint32(n - 11), 7})
		case lengths[i] == 0 && n >= 3:
			runs = append(runs, run{17, uint32(n - 3), 3})
		case i > 0 && lengths[i] != 0 && lengths[i] == lengths[i-1] && n >= 3:
			if n > 6 {
				n = 6
			}
			runs = append(runs, run{16, uint32(n - 3), 2})
		default:
			n = 1
			runs = append(runs, run{symbol: lengths[i]})
		}
		i += n
	}
	runCounts := make([]int, 19)
	for _, r := range runs {
		runCounts[r.symbol]++
	}
	runLengths := huffmanLengths(runCounts, 7)
	runCodes := canonicalCodes(runLengths)

	order := [19]int{17, 18, 0, 1, 2, 3, 4, 5, 16, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	n := len(order)
	for n > 4 && runLengths[order[n-1]] == 0 {
		n--
	}
	w.put(0, 1) // not the short form
	w.put(uint32(n-4), 4)
	for _, s := range order[:n] {
		w.put(uint32(runLengths[s]), 3)
	}
	w.put(0, 1) // lengths for all symbols follow
	for _, r := range runs {
		w.code(runCodes[r.symbol])
		w.put(r.extra, r.n)
	}
	return canonicalCodes(lengths)
}

// huffmanLengths returns the optimal code lengths for the symbol counts, as
// long as they don't exceed the limit, or else approximately so.
func huffmanLengths(counts []int, limit int) []int {
	type node struct{ count, left, right int } // children, or a symbol and -1
	for floor := 1; ; floor *= 2 {
		var nodes []node
		for s, n := range counts {
			if n > 0 {
				if n < floor {
					n = floor // makes the tree flatter
				}
				nodes = append(nodes, node{n, s, -1})
			}
		}
		lengths := make([]int, len(counts))
		if len(nodes) == 1 {
			lengths[nodes[0].left] = 1
			return lengths
		}

		// Merged nodes are created in order of their count, so there are two
		// sorted queues to pick the smallest node from
		sort.SliceStable(nodes, func(i, j int) bool { return nodes[i].count < nodes[j].count })
		leaves := len(nodes)
		leaf, merged := 0, leaves
		next := func() int {
			if merged == len(nodes) || leaf < leaves && nodes[leaf].count <= nodes[merged].count {
				leaf++
				return leaf - 1
			}
			merged++
			return merged - 1
		}
		for len(nodes) < 2*leaves-1 {
			a := next()
			b := next()
			nodes = append(nodes, node{nodes[a].count + nodes[b].count, a, b})
		}

		longest := 0
		var walk func(n, depth int)
		walk = func(n, depth int) {
			if nodes[n].right < 0 {
				lengths[nodes[n].left] = depth
				if depth > longest {
					longest = depth
				}
				return
			}
			walk(nodes[n].left, depth+1)
			walk(nodes[n].right, depth+1)
		}
		walk(len(nodes)-1, 0)
		if longest <= limit {
			return lengths
		}
	}
}

// canonicalCodes assigns code words to code lengths.
func canonicalCodes(lengths []int) []huffman {
	codes := make([]huffman, len(lengths))
	used := 0
	next := uint32(0)
	for n := uint(1); n <= 15; n++ {
		next <<= 1
		for s, l := range lengths {
			if uint(l) == n {
				codes[s] = huffman{bits.Reverse32(next) >> (32 - n), n}
				next++
				used++
			}
		}
	}
	if used == 1 { // a lone symbol takes no bits
		return make([]huffman, len(lengths))
	}
	return codes
}
