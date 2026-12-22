package video

import (
	"errors"
	"image"
	"math"
)

// VP8 prediction modes. The first four also apply to whole macroblocks.
const (
	vp8DC = iota
	vp8TrueMotion
	vp8Vertical
	vp8Horizontal
	vp8DownRight
	vp8VerticalRight
	vp8DownLeft
	vp8VerticalLeft
	vp8HorizontalDown
	vp8HorizontalUp

	vp8Modes
	vp8WholeModes = vp8Horizontal + 1
)

// vp8Tree lists the decisions that lead to each 4x4 mode, as pairs of an index
// in the probabilities and the bit to write.
var vp8Tree = [vp8Modes][][2]uint8{
	vp8DC:             {{0, 0}},
	vp8TrueMotion:     {{0, 1}, {1, 0}},
	vp8Vertical:       {{0, 1}, {1, 1}, {2, 0}},
	vp8Horizontal:     {{0, 1}, {1, 1}, {2, 1}, {3, 0}, {4, 0}},
	vp8DownRight:      {{0, 1}, {1, 1}, {2, 1}, {3, 0}, {4, 1}, {5, 0}},
	vp8VerticalRight:  {{0, 1}, {1, 1}, {2, 1}, {3, 0}, {4, 1}, {5, 1}},
	vp8DownLeft:       {{0, 1}, {1, 1}, {2, 1}, {3, 1}, {6, 0}},
	vp8VerticalLeft:   {{0, 1}, {1, 1}, {2, 1}, {3, 1}, {6, 1}, {7, 0}},
	vp8HorizontalDown: {{0, 1}, {1, 1}, {2, 1}, {3, 1}, {6, 1}, {7, 1}, {8, 0}},
	vp8HorizontalUp:   {{0, 1}, {1, 1}, {2, 1}, {3, 1}, {6, 1}, {7, 1}, {8, 1}},
}

// Likewise for whole macroblocks, but with the probabilities themselves
var vp8LumaTree = [vp8WholeModes][][2]uint8{
	vp8DC:         {{156, 0}, {163, 0}},
	vp8Vertical:   {{156, 0}, {163, 1}},
	vp8Horizontal: {{156, 1}, {128, 0}},
	vp8TrueMotion: {{156, 1}, {128, 1}},
}
var vp8ChromaTree = [vp8WholeModes][][2]uint8{
	vp8DC:         {{142, 0}},
	vp8Vertical:   {{142, 1}, {114, 0}},
	vp8Horizontal: {{142, 1}, {114, 1}, {183, 0}},
	vp8TrueMotion: {{142, 1}, {114, 1}, {183, 1}},
}

// Chance of a macroblock being predicted in 4x4 blocks
const vp8SplitProb = 145

// Costs of the above in 1/256ths of a bit. vp8ModeCost is indexed like
// vp8ModeProbs, and then by mode.
var vp8ModeCost, vp8LumaCost, vp8ChromaCost = func() (split [vp8Modes][vp8Modes][vp8Modes]int32, luma, chroma [vp8WholeModes]int32) {
	for above := range split {
		for left := range split[above] {
			for mode, path := range vp8Tree {
				for _, step := range path {
					split[above][left][mode] += bitCost(step[1] != 0, vp8ModeProbs[above][left][step[0]])
				}
			}
		}
	}
	for mode := range luma {
		for _, step := range vp8LumaTree[mode] {
			luma[mode] += bitCost(step[1] != 0, step[0])
		}
		for _, step := range vp8ChromaTree[mode] {
			chroma[mode] += bitCost(step[1] != 0, step[0])
		}
	}
	return split, luma, chroma
}()

// Token planes: which kind of block a coefficient belongs to
const (
	vp8LumaAC = iota
	vp8LumaDC
	vp8Chroma
	vp8Luma
)

// Band of each coefficient. The extra entry is for the end of the block.
var vp8Band = [17]int{0, 1, 2, 3, 6, 4, 5, 6, 6, 6, 6, 6, 6, 6, 6, 7, 0}

// Probabilities of the extra bits of large coefficients
var vp8ExtraBits = [4][]uint8{
	{173, 148, 140},
	{176, 155, 140, 135},
	{180, 157, 141, 134, 130},
	{254, 254, 243, 230, 196, 177, 153, 140, 133, 130, 129},
}

const vp8MaxLevel = 2047

// vp8Token is a coefficient bit to be written once the probabilities are known.
// It is either a fixed probability or an index into vp8TokenProbs, and the bit.
type vp8Token uint16

const vp8FixedToken vp8Token = 1 << 15

// vp8Quant is a quantizer step and rounding offset for DC and AC coefficients.
type vp8Quant struct{ step, round [2]int32 }

func newVP8Quant(dc, ac int32) vp8Quant {
	return vp8Quant{[2]int32{dc, ac}, [2]int32{dc * 3 / 8, ac * 3 / 8}}
}

type vp8Macroblock struct {
	split      bool // predicted in 4x4 blocks
	skip       bool // has no coefficients
	mode       uint8
	modes      [16]uint8 // if split
	chromaMode uint8
}

// vp8Encoder encodes a picture as a VP8 key frame. Like with H.264, prediction
// comes before the deblocking filter, so that is left to the decoder.
type vp8Encoder struct {
	width, height        int
	mbW, mbH             int
	index                int // quantizer index, from 0 (best) to 127
	luma, lumaDC, chroma vp8Quant
	lambda               int32 // cost of one bit, in units of transformed pixel difference
	noSplit              bool  // only predict whole macroblocks

	src plane3
	// The reconstruction has a border of one pixel above and to the left
	rec plane3

	macroblocks []vp8Macroblock
	modes       []uint8 // prediction mode of each 4x4 luma block

	tokens []vp8Token
	counts [vp8Planes * vp8Bands * vp8Contexts * vp8Probs][2]uint32

	// Whether the blocks above and to the left have coefficients: 4 luma,
	// 2 of each chroma component, and the luma DC
	above [][9]uint8
	left  [9]uint8
}

type plane3 [3]plane

func newVP8Encoder(img *image.RGBA, index int) *vp8Encoder {
	size := img.Bounds().Size()
	e := &vp8Encoder{
		width: size.X, height: size.Y,
		mbW: (size.X + 15) / 16, mbH: (size.Y + 15) / 16,
		index: index,
	}

	dc, ac := vp8StepDC[index], vp8StepAC[index]
	acDC, chromaDC := ac*155/100, dc
	if acDC < 8 {
		acDC = 8
	}
	if chromaDC > 132 {
		chromaDC = 132
	}
	e.luma = newVP8Quant(dc, ac)
	e.lumaDC = newVP8Quant(dc*2, acDC)
	e.chroma = newVP8Quant(chromaDC, ac)
	e.lambda = 1 + ac/4

	for i := range e.src {
		w, h := e.mbW*16, e.mbH*16
		if i > 0 {
			w, h = w/2, h/2
		}
		e.src[i] = plane{make([]uint8, w*h), w}
	}
	e.convert(img)
	return e
}

// convert fills the source planes with the image in limited range BT.601, as
// WebP requires, repeating its last row and column to fill up the macroblocks.
func (e *vp8Encoder) convert(img *image.RGBA) {
	y0, cb, cr := &e.src[0], &e.src[1], &e.src[2]
	for y := 0; y < e.mbH*16; y += 2 {
		for x := 0; x < e.mbW*16; x += 2 {
			var sr, sg, sb, visible int32
			for i := 0; i < 4; i++ {
				px, py := x+i&1, y+i>>1
				ix, iy := px, py
				if ix >= e.width {
					ix = e.width - 1
				}
				if iy >= e.height {
					iy = e.height - 1
				}
				p := img.Pix[iy*img.Stride+ix*4:][:4]
				r, g, b := int32(p[0]), int32(p[1]), int32(p[2])
				if a := int32(p[3]); a > 0 {
					if a < 255 {
						r, g, b = unmultiply(r, a), unmultiply(g, a), unmultiply(b, a)
					}
					// Don't let the color of invisible pixels bleed into visible ones
					sr, sg, sb = sr+r, sg+g, sb+b
					visible++
				} else {
					r, g, b = 0, 0, 0
				}
				y0.pix[py*y0.stride+px] = uint8((16839*r + 33059*g + 6420*b + 16<<16 + 1<<15) >> 16)
			}
			if visible > 0 {
				half := visible / 2
				sr, sg, sb = (sr*4+half)/visible, (sg*4+half)/visible, (sb*4+half)/visible
			}
			// The sums are over 4 pixels, which adds 2 bits
			off := y/2*cb.stride + x/2
			cb.pix[off] = uint8((-9719*sr - 19081*sg + 28800*sb + 128<<18 + 1<<17) >> 18)
			cr.pix[off] = uint8((28800*sr - 24116*sg - 4684*sb + 128<<18 + 1<<17) >> 18)
		}
	}
}

// unmultiply reverts alpha premultiplication.
func unmultiply(v, a int32) int32 {
	v = (v*255 + a/2) / a
	if v > 255 {
		return 255
	}
	return v
}

// encode returns the picture as the contents of a "VP8 " chunk.
func (e *vp8Encoder) encode() ([]byte, error) {
	header := e.encodeMacroblocks()
	if len(header) >= 1<<19 {
		// The format limits the size of the modes. Use fewer of them.
		e.noSplit = true
		header = e.encodeMacroblocks()
		if len(header) >= 1<<19 {
			return nil, errors.New("video: image is too large for lossy WebP")
		}
	}

	// Frame tag: key frame, version 0, shown, size of the first partition
	tag := uint32(1<<4 | len(header)<<5)
	out := []byte{
		byte(tag), byte(tag >> 8), byte(tag >> 16),
		0x9D, 0x01, 0x2A,
		byte(e.width), byte(e.width >> 8), byte(e.height), byte(e.height >> 8),
	}
	out = append(out, header...)
	probs, _ := e.chooseProbs()
	return append(out, e.writeTokens(&probs)...), nil
}

// encodeMacroblocks encodes the picture. It collects the tokens, and returns
// the first partition, which holds everything else.
func (e *vp8Encoder) encodeMacroblocks() []byte {
	for i := range e.rec {
		w, h := e.src[i].stride+1, len(e.src[i].pix)/e.src[i].stride+1
		pix := make([]uint8, w*h)
		for x := 0; x < w; x++ {
			pix[x] = 127
		}
		for y := 1; y < h; y++ {
			pix[y*w] = 129
		}
		e.rec[i] = plane{pix, w}
	}
	e.macroblocks = make([]vp8Macroblock, e.mbW*e.mbH)
	e.modes = make([]uint8, e.mbW*e.mbH*16)
	e.above = make([][9]uint8, e.mbW)
	e.tokens = e.tokens[:0]
	e.counts = [len(e.counts)][2]uint32{}

	skipped := 0
	for y := 0; y < e.mbH; y++ {
		e.left = [9]uint8{}
		for x := 0; x < e.mbW; x++ {
			mb := &e.macroblocks[y*e.mbW+x]
			e.macroblock(x, y, mb)
			if mb.skip {
				skipped++
			}
		}
	}
	return e.writeHeader(skipped)
}

func (e *vp8Encoder) writeHeader(skipped int) []byte {
	w := newBoolEncoder()
	w.bits(0, 2)                       // color space, clamping required
	w.bits(0, 1)                       // no segmentation
	w.bits(0, 1)                       // normal loop filter
	w.bits(uint32(e.filterLevel()), 6) // filter level
	w.bits(0, 3)                       // filter sharpness
	w.bits(0, 1)                       // no filter adjustments
	w.bits(0, 2)                       // one token partition
	w.bits(uint32(e.index), 7)         // quantizer index
	w.bits(0, 5)                       // no quantizer adjustments
	w.bits(0, 1)                       // refresh entropy: irrelevant for one frame

	probs, updated := e.chooseProbs()
	for i := range probs {
		for j := range probs[i] {
			for k := range probs[i][j] {
				for l, p := range probs[i][j][k] {
					w.put(updated[i][j][k][l], vp8UpdateProbs[i][j][k][l])
					if updated[i][j][k][l] {
						w.bits(uint32(p), 8)
					}
				}
			}
		}
	}

	w.put(skipped > 0, 128)
	total := len(e.macroblocks)
	skipProb := uint8(1 + 254*(total-skipped)/total)
	if skipped > 0 {
		w.bits(uint32(skipProb), 8)
	}

	stride := e.mbW * 4
	for i := range e.macroblocks {
		mb := &e.macroblocks[i]
		if skipped > 0 {
			w.put(mb.skip, skipProb)
		}
		w.put(!mb.split, vp8SplitProb)
		if mb.split {
			at := i/e.mbW*4*stride + i%e.mbW*4
			for j, mode := range mb.modes {
				above, left := e.neighborModes(at + j/4*stride + j%4)
				probs := &vp8ModeProbs[above][left]
				for _, step := range vp8Tree[mode] {
					w.put(step[1] != 0, probs[step[0]])
				}
			}
		} else {
			for _, step := range vp8LumaTree[mb.mode] {
				w.put(step[1] != 0, step[0])
			}
		}
		for _, step := range vp8ChromaTree[mb.chromaMode] {
			w.put(step[1] != 0, step[0])
		}
	}
	return w.finish()
}

// filterLevel is the strength of the deblocking filter, from 0 to 63.
func (e *vp8Encoder) filterLevel() int32 {
	level := e.luma.step[1] / 4
	if level > 63 {
		level = 63
	}
	return level
}

// neighborModes returns the modes of the blocks next to a 4x4 luma block.
func (e *vp8Encoder) neighborModes(at int) (above, left uint8) {
	stride := e.mbW * 4
	if at >= stride {
		above = e.modes[at-stride]
	}
	if at%stride > 0 {
		left = e.modes[at-1]
	}
	return above, left // outside the picture, it's vp8DC
}

// chooseProbs finds the coefficient probabilities that are worth updating.
func (e *vp8Encoder) chooseProbs() (probs vp8TokenProbs, updated [vp8Planes][vp8Bands][vp8Contexts][vp8Probs]bool) {
	probs = vp8DefaultProbs
	for n, count := range e.counts {
		zeros, ones := int64(count[0]), int64(count[1])
		if zeros+ones == 0 {
			continue
		}
		i, j, k, l := n/(vp8Bands*vp8Contexts*vp8Probs), n/(vp8Contexts*vp8Probs)%vp8Bands, n/vp8Probs%vp8Contexts, n%vp8Probs
		cost := func(p uint8) int64 {
			return zeros*int64(bitCost(false, p)) + ones*int64(bitCost(true, p))
		}
		p := uint8(1 + 254*zeros/(zeros+ones))
		update := vp8UpdateProbs[i][j][k][l]
		overhead := int64(8*256 + bitCost(true, update) - bitCost(false, update))
		if cost(p)+overhead < cost(probs[i][j][k][l]) {
			probs[i][j][k][l] = p
			updated[i][j][k][l] = true
		}
	}
	return probs, updated
}

func (e *vp8Encoder) writeTokens(probs *vp8TokenProbs) []byte {
	var flat [len(e.counts)]uint8
	for n := range flat {
		flat[n] = probs[n/(vp8Bands*vp8Contexts*vp8Probs)][n/(vp8Contexts*vp8Probs)%vp8Bands][n/vp8Probs%vp8Contexts][n%vp8Probs]
	}
	w := newBoolEncoder()
	for _, t := range e.tokens {
		if t&vp8FixedToken != 0 {
			w.put(t&1 != 0, uint8(t>>1))
		} else {
			w.put(t&1 != 0, flat[t>>1])
		}
	}
	return w.finish()
}

// addBlock appends the tokens of a block, given in scan order from coefficient
// first on. context is how many of the neighboring blocks have coefficients.
// It returns 1 if this one has any, or else 0.
func (e *vp8Encoder) addBlock(levels *block, first, kind int, context uint8) uint8 {
	base := func(n int, context uint8) int {
		return ((kind*vp8Bands+vp8Band[n])*vp8Contexts + int(context)) * vp8Probs
	}
	put := func(index int, bit bool) {
		t := vp8Token(index << 1)
		if bit {
			t |= 1
			e.counts[index][1]++
		} else {
			e.counts[index][0]++
		}
		e.tokens = append(e.tokens, t)
	}
	putFixed := func(prob uint8, bit bool) {
		t := vp8FixedToken | vp8Token(prob)<<1
		if bit {
			t |= 1
		}
		e.tokens = append(e.tokens, t)
	}

	last := 15
	for last >= first && levels[last] == 0 {
		last--
	}
	p := base(first, context)
	put(p, last >= first)
	if last < first {
		return 0
	}

	for n := first; n <= last; n++ {
		v := levels[n]
		negative := v < 0
		if negative {
			v = -v
		}
		put(p+1, v > 0)
		if v == 0 {
			p = base(n+1, 0)
			continue // the end can't follow a zero, so there is no bit for it
		}
		put(p+2, v > 1)
		context = 1
		if v > 1 {
			context = 2
			put(p+3, v > 4)
			switch {
			case v <= 4:
				put(p+4, v > 2)
				if v > 2 {
					put(p+5, v > 3)
				}
			case v <= 10:
				put(p+6, false)
				put(p+7, v > 6)
				if v <= 6 {
					putFixed(159, v == 6)
				} else {
					putFixed(165, v >= 9)
					putFixed(145, v&1 == 0)
				}
			default:
				put(p+6, true)
				category := 0
				for category < 3 && v >= 3+16<<uint(category) {
					category++
				}
				put(p+8, category >= 2)
				put(p+9+category/2, category&1 != 0)
				extra := v - (3 + 8<<uint(category))
				probs := vp8ExtraBits[category]
				for i, prob := range probs {
					putFixed(prob, extra>>uint(len(probs)-1-i)&1 != 0)
				}
			}
		}
		putFixed(128, negative)
		p = base(n+1, context)
		if n < 15 {
			put(p, n < last)
		}
	}
	return 1
}

func (e *vp8Encoder) macroblock(mbX, mbY int, mb *vp8Macroblock) {
	x, y := mbX*16, mbY*16
	mode16, cost16, pred16 := e.chooseLuma(x, y)

	var levels, chroma [16]block
	var dc block
	coded := false
	if !e.noSplit {
		mb.split, coded = e.encodeSplit(mbX, mbY, cost16, &levels, &mb.modes)
	}
	if !mb.split {
		mb.mode = uint8(mode16)
		coded = e.encodeWhole(x, y, pred16, &levels, &dc)
		for i := 0; i < 16; i++ {
			e.modes[(mbY*4+i/4)*e.mbW*4+mbX*4+i%4] = mb.mode
		}
	}
	if e.encodeChroma(mbX*8, mbY*8, &chroma, mb) {
		coded = true
	}

	above, left := &e.above[mbX], &e.left
	if !coded {
		mb.skip = true
		dcAbove, dcLeft := above[8], left[8]
		*above, *left = [9]uint8{}, [9]uint8{}
		if mb.split { // has no DC block, so the state of that doesn't change
			above[8], left[8] = dcAbove, dcLeft
		}
		return
	}

	first, kind := 0, vp8Luma
	if !mb.split {
		first, kind = 1, vp8LumaAC
		has := e.addBlock(&dc, 0, vp8LumaDC, above[8]+left[8])
		above[8], left[8] = has, has
	}
	for i := range levels {
		a, l := &above[i%4], &left[i/4]
		has := e.addBlock(&levels[i], first, kind, *a+*l)
		*a, *l = has, has
	}
	for i := range chroma[:8] {
		a, l := &above[4+i/4*2+i%2], &left[4+i/4*2+i%4/2]
		has := e.addBlock(&chroma[i], 0, vp8Chroma, *a+*l)
		*a, *l = has, has
	}
}

// predictWhole predicts a square block of 8 or 16 pixels.
func (e *vp8Encoder) predictWhole(component, x, y, size, mode int, dst []uint8) {
	rec := &e.rec[component]
	bx, by := x+1, y+1 // skip the border
	switch mode {
	case vp8DC:
		dc := rec.average(bx, by, size, y > 0, x > 0)
		for i := range dst[:size*size] {
			dst[i] = dc
		}
	case vp8Vertical, vp8Horizontal:
		rec.predictDirect(bx, by, size, mode == vp8Vertical, dst)
	case vp8TrueMotion:
		above := rec.pix[(by-1)*rec.stride+bx-1:][:size+1]
		corner := int32(above[0])
		for j := 0; j < size; j++ {
			left := int32(rec.pix[(by+j)*rec.stride+bx-1]) - corner
			for i, v := range above[1:] {
				dst[j*size+i] = clip(left + int32(v))
			}
		}
	}
}

// chooseLuma finds the best way to predict a whole luma macroblock.
func (e *vp8Encoder) chooseLuma(x, y int) (mode int, cost int32, pred *[256]uint8) {
	var candidates [2][256]uint8
	pred, next := &candidates[0], &candidates[1]
	cost = math.MaxInt32
	for m := 0; m < vp8WholeModes; m++ {
		e.predictWhole(0, x, y, 16, m, next[:])
		c := (e.lambda*vp8LumaCost[m] + 128) >> 8
		for i := 0; i < 16; i++ {
			bx, by := i%4*4, i/4*4
			c += e.src[0].cost(x+bx, y+by, next[by*16+bx:], 16)
		}
		if c < cost {
			mode, cost = m, c
			pred, next = next, pred
		}
	}
	return mode, cost, pred
}

// encodeWhole quantizes and reconstructs a macroblock that is predicted as a
// whole. It reports whether it has any coefficients.
func (e *vp8Encoder) encodeWhole(x, y int, pred *[256]uint8, levels *[16]block, dcLevels *block) (coded bool) {
	var coeffs [16]block
	var dc block
	for i := range coeffs {
		bx, by := i%4*4, i/4*4
		coeffs[i] = e.src[0].difference(x+bx, y+by, pred[by*16+bx:], 16)
		coeffs[i].forwardVP8()
		dc[i] = coeffs[i][0]
		levels[i][0] = 0
		if e.luma.quantize(&coeffs[i], &levels[i], 1) {
			coded = true
		}
	}
	dc.forwardWHT()
	if e.lumaDC.quantize(&dc, dcLevels, 0) {
		coded = true
	}
	dc.inverseWHT()
	for i := range coeffs {
		bx, by := i%4*4, i/4*4
		coeffs[i][0] = dc[i]
		e.rec[0].reconstructVP8(x+bx+1, y+by+1, pred[by*16+bx:], 16, &coeffs[i])
	}
	return coded
}

// edges returns the pixels around a 4x4 luma block.
func (e *vp8Encoder) edges(mbX, mbY, i int) edge4 {
	rec := &e.rec[0]
	x, y := mbX*16+i%4*4+1, mbY*16+i/4*4+1
	edge := edge4{left: true, top: true} // thanks to the border
	for j := 0; j < 4; j++ {
		edge.p[3-j] = int32(rec.pix[(y+j)*rec.stride+x-1])
	}
	above := rec.pix[(y-1)*rec.stride+x-1:]
	for j := 0; j < 5; j++ {
		edge.p[4+j] = int32(above[j])
	}

	// Blocks on the right side of the macroblock can't use the ones to their
	// right yet, so they all use the row above the macroblock. At the right
	// side of the picture, that repeats its last pixel.
	right, repeat := above[5:], false
	if i%4 == 3 {
		right = rec.pix[mbY*16*rec.stride+x+3:]
		repeat = mbX == e.mbW-1
	}
	for j := 0; j < 4; j++ {
		switch {
		case repeat:
			edge.p[9+j] = int32(right[0])
		case i%4 == 3:
			edge.p[9+j] = int32(right[1+j])
		default:
			edge.p[9+j] = int32(right[j])
		}
	}
	return edge
}

// H.264 modes that predict the same as VP8's. vp8VerticalLeft is slightly different.
var vp8SharedModes = [vp8Modes]int{
	vp8DC: luma4DC, vp8DownRight: luma4DownRight, vp8VerticalRight: luma4VerticalRight,
	vp8DownLeft: luma4DownLeft, vp8VerticalLeft: luma4VerticalLeft,
	vp8HorizontalDown: luma4HorizontalDown, vp8HorizontalUp: luma4HorizontalUp,
}

// predictVP8 computes a 4x4 luma prediction.
func (e *edge4) predictVP8(mode int, dst *[16]uint8) {
	p := &e.p
	smooth := func(a, b, c int32) uint8 { return uint8((a + 2*b + c + 2) >> 2) }
	switch mode {
	case vp8TrueMotion:
		for i := range dst {
			dst[i] = clip(p[3-i/4] + p[5+i%4] - p[4])
		}
	case vp8Vertical:
		for i := range dst {
			dst[i] = smooth(p[4+i%4], p[5+i%4], p[6+i%4])
		}
	case vp8Horizontal:
		for i := range dst {
			if y := i / 4; y < 3 {
				dst[i] = smooth(p[4-y], p[3-y], p[2-y])
			} else {
				dst[i] = smooth(p[1], p[0], p[0])
			}
		}
	default:
		e.predict(vp8SharedModes[mode], dst)
		if mode == vp8VerticalLeft {
			dst[11] = smooth(p[9], p[10], p[11])
			dst[15] = smooth(p[10], p[11], p[12])
		}
	}
}

// encodeSplit predicts, quantizes and reconstructs a macroblock in 4x4 blocks.
// It gives up once that turns out costlier than maxCost.
func (e *vp8Encoder) encodeSplit(mbX, mbY int, maxCost int32, levels *[16]block, modes *[16]uint8) (ok, coded bool) {
	stride := e.mbW * 4
	total := 2 * e.lambda
	for i := range levels {
		x, y := mbX*16+i%4*4, mbY*16+i/4*4
		edge := e.edges(mbX, mbY, i)
		at := y/4*stride + x/4
		above, left := e.neighborModes(at)
		modeCost := &vp8ModeCost[above][left]

		var candidates [2][16]uint8
		pred, next := &candidates[0], &candidates[1]
		mode, cost := 0, int32(math.MaxInt32)
		for m := 0; m < vp8Modes; m++ {
			edge.predictVP8(m, next)
			c := e.src[0].cost(x, y, next[:], 4) + (e.lambda*modeCost[m]+128)>>8
			if c < cost {
				mode, cost = m, c
				pred, next = next, pred
			}
		}
		total += cost
		if total >= maxCost {
			return false, false
		}
		modes[i] = uint8(mode)
		e.modes[at] = uint8(mode)

		b := e.src[0].difference(x, y, pred[:], 4)
		b.forwardVP8()
		if e.luma.quantize(&b, &levels[i], 0) {
			coded = true
		}
		e.rec[0].reconstructVP8(x+1, y+1, pred[:], 4, &b)
	}
	return true, coded
}

// encodeChroma predicts, quantizes and reconstructs both chroma components.
// It reports whether they have any coefficients.
func (e *vp8Encoder) encodeChroma(x, y int, levels *[16]block, mb *vp8Macroblock) (coded bool) {
	var candidates [2][2][64]uint8
	pred, next := &candidates[0], &candidates[1]
	best := int32(math.MaxInt32)
	for mode := 0; mode < vp8WholeModes; mode++ {
		cost := (e.lambda*vp8ChromaCost[mode] + 128) >> 8
		for c := range next {
			e.predictWhole(1+c, x, y, 8, mode, next[c][:])
			for i := 0; i < 4; i++ {
				bx, by := i%2*4, i/2*4
				cost += e.src[1+c].cost(x+bx, y+by, next[c][by*8+bx:], 8)
			}
		}
		if cost < best {
			mb.chromaMode, best = uint8(mode), cost
			pred, next = next, pred
		}
	}
	for c := range pred {
		for i := 0; i < 4; i++ {
			bx, by := i%2*4, i/2*4
			b := e.src[1+c].difference(x+bx, y+by, pred[c][by*8+bx:], 8)
			b.forwardVP8()
			if e.chroma.quantize(&b, &levels[c*4+i], 0) {
				coded = true
			}
			e.rec[1+c].reconstructVP8(x+bx+1, y+by+1, pred[c][by*8+bx:], 8, &b)
		}
	}
	return coded
}

// quantize quantizes the coefficients from scan position first onwards. It
// stores the levels in scan order, leaves the dequantized coefficients in the
// block, and reports whether any level is nonzero.
func (q *vp8Quant) quantize(b, levels *block, first int) bool {
	coded := false
	for scan := first; scan < 16; scan++ {
		pos := zigzag[scan]
		kind := 1
		if scan == 0 {
			kind = 0
		}
		v := b[pos]
		negative := v < 0
		if negative {
			v = -v
		}
		l := (v + q.round[kind]) / q.step[kind]
		if l > vp8MaxLevel {
			l = vp8MaxLevel
		}
		if negative {
			l = -l
		}
		levels[scan] = l
		b[pos] = l * q.step[kind]
		coded = coded || l != 0
	}
	return coded
}

// forwardVP8 applies an approximation of the discrete cosine transform.
func (b *block) forwardVP8() {
	for i := 0; i < 16; i += 4 {
		s03, d03 := b[i]+b[i+3], b[i]-b[i+3]
		s12, d12 := b[i+1]+b[i+2], b[i+1]-b[i+2]
		b[i], b[i+2] = (s03+s12)*8, (s03-s12)*8
		b[i+1] = (d12*2217 + d03*5352 + 1812) >> 9
		b[i+3] = (d03*2217 - d12*5352 + 937) >> 9
	}
	for i := 0; i < 4; i++ {
		s03, d03 := b[i]+b[i+12], b[i]-b[i+12]
		s12, d12 := b[i+4]+b[i+8], b[i+4]-b[i+8]
		b[i], b[i+8] = (s03+s12+7)>>4, (s03-s12+7)>>4
		b[i+4] = (d12*2217 + d03*5352 + 12000) >> 16
		if d03 != 0 {
			b[i+4]++
		}
		b[i+12] = (d03*2217 - d12*5352 + 51000) >> 16
	}
}

// reconstructVP8 stores the sum of a 4x4 prediction and dequantized residual.
func (p *plane) reconstructVP8(x, y int, pred []uint8, stride int, b *block) {
	const (
		c1 = 85627 // 65536 * cos(pi/8) * sqrt(2)
		c2 = 35468 // 65536 * sin(pi/8) * sqrt(2)
	)
	for i := 0; i < 4; i++ {
		s, d := b[i]+b[i+8], b[i]-b[i+8]
		g := b[i+4]*c2>>16 - b[i+12]*c1>>16
		h := b[i+4]*c1>>16 + b[i+12]*c2>>16
		b[i], b[i+4], b[i+8], b[i+12] = s+h, d+g, d-g, s-h
	}
	for j := 0; j < 4; j++ {
		r := b[j*4:][:4]
		s, d := r[0]+4+r[2], r[0]+4-r[2]
		g := r[1]*c2>>16 - r[3]*c1>>16
		h := r[1]*c1>>16 + r[3]*c2>>16
		dst, q := p.pix[(y+j)*p.stride+x:][:4], pred[j*stride:][:4]
		dst[0] = clip(int32(q[0]) + (s+h)>>3)
		dst[1] = clip(int32(q[1]) + (d+g)>>3)
		dst[2] = clip(int32(q[2]) + (d-g)>>3)
		dst[3] = clip(int32(q[3]) + (s-h)>>3)
	}
}

// forwardWHT applies the Walsh-Hadamard transform for the DC coefficients.
func (b *block) forwardWHT() {
	for i := 0; i < 16; i += 4 {
		s02, d02 := b[i]+b[i+2], b[i]-b[i+2]
		s13, d13 := b[i+1]+b[i+3], b[i+1]-b[i+3]
		b[i], b[i+1], b[i+2], b[i+3] = s02+s13, d02+d13, d02-d13, s02-s13
	}
	for i := 0; i < 4; i++ {
		s02, d02 := b[i]+b[i+8], b[i]-b[i+8]
		s13, d13 := b[i+4]+b[i+12], b[i+4]-b[i+12]
		b[i], b[i+4], b[i+8], b[i+12] = (s02+s13)>>1, (d02+d13)>>1, (d02-d13)>>1, (s02-s13)>>1
	}
}

func (b *block) inverseWHT() {
	for i := 0; i < 4; i++ {
		s03, d03 := b[i]+b[i+12], b[i]-b[i+12]
		s12, d12 := b[i+4]+b[i+8], b[i+4]-b[i+8]
		b[i], b[i+4], b[i+8], b[i+12] = s03+s12, d03+d12, s03-s12, d03-d12
	}
	for i := 0; i < 16; i += 4 {
		s03, d03 := b[i]+3+b[i+3], b[i]+3-b[i+3]
		s12, d12 := b[i+1]+b[i+2], b[i+1]-b[i+2]
		b[i], b[i+1], b[i+2], b[i+3] = (s03+s12)>>3, (d03+d12)>>3, (s03-s12)>>3, (d03-d12)>>3
	}
}
