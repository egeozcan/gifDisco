package video

import (
	"image"
	"math"
)

// The encoder produces an H.264 Constrained Baseline stream in which every
// frame is an independently coded IDR picture. Disco frames get new random
// colors each time, so there is little to gain from predicting one from another.
// It also means that the deblocking filter, which decoders apply after
// prediction, does not have to be implemented here.

// macroblock coding types
const (
	mbLuma4x4      = 0
	mbLuma16x16    = 1
	lumaBlocks     = 16
	idrSliceHeader = 0x65
	spsHeader      = 0x67
	ppsHeader      = 0x68
)

// Position of each 4x4 luma block, in pixels, in coding order
var blockX = [lumaBlocks]int{0, 4, 0, 4, 8, 12, 8, 12, 0, 4, 0, 4, 8, 12, 8, 12}
var blockY = [lumaBlocks]int{0, 0, 4, 4, 0, 0, 4, 4, 8, 8, 12, 12, 8, 8, 12, 12}

// codedBlockPatternCode maps a coded block pattern to its Exp-Golomb code number.
var codedBlockPatternCode = func() (codes [48]uint32) {
	patterns := [48]int{
		47, 31, 15, 0, 23, 27, 29, 30, 7, 11, 13, 14, 39, 43, 45, 46,
		16, 3, 5, 10, 12, 19, 21, 26, 28, 35, 37, 42, 44, 1, 2, 4,
		8, 17, 18, 20, 24, 6, 9, 22, 25, 32, 33, 34, 36, 40, 38, 41,
	}
	for code, pattern := range patterns {
		codes[pattern] = uint32(code)
	}
	return codes
}()

// frameEncoder encodes a single picture.
type frameEncoder struct {
	bitWriter
	mbW, mbH int
	qp, qpc  int
	lambda   int32 // cost of one bit, in units of transformed pixel difference

	src, rec [3]plane   // Y, Cb, Cr: input, and what a decoder will reconstruct
	nonzero  [3][]uint8 // coefficient count of each 4x4 block
	modes    []int8     // prediction mode of each 4x4 luma block
}

func newFrameEncoder(img *image.RGBA, qp int) *frameEncoder {
	size := img.Bounds().Size()
	e := &frameEncoder{
		mbW:    (size.X + 15) / 16,
		mbH:    (size.Y + 15) / 16,
		qp:     qp,
		qpc:    chromaQP(qp),
		lambda: int32(math.Round(math.Max(1, math.Pow(2, float64(qp-12)/6)))),
	}
	mbs := e.mbW * e.mbH
	for i := range e.src {
		stride, perMB := e.mbW*16, 256
		if i > 0 {
			stride, perMB = e.mbW*8, 64
		}
		e.src[i] = plane{make([]uint8, mbs*perMB), stride}
		e.rec[i] = plane{make([]uint8, mbs*perMB), stride}
		e.nonzero[i] = make([]uint8, mbs*perMB/16)
	}
	e.modes = make([]int8, mbs*lumaBlocks)
	e.convert(img)
	return e
}

// convert fills the source planes with the image in limited range BT.709,
// repeating its last row and column to fill up the macroblocks.
func (e *frameEncoder) convert(img *image.RGBA) {
	bounds := img.Bounds()
	last := bounds.Size().Sub(image.Pt(1, 1))
	pixel := func(x, y int) (r, g, b int32) {
		if x > last.X {
			x = last.X
		}
		if y > last.Y {
			y = last.Y
		}
		p := img.Pix[y*img.Stride+x*4:]
		return int32(p[0]), int32(p[1]), int32(p[2])
	}

	yp, cb, cr := &e.src[0], &e.src[1], &e.src[2]
	for y := 0; y < e.mbH*16; y += 2 {
		for x := 0; x < e.mbW*16; x += 2 {
			var sr, sg, sb int32
			for i := 0; i < 4; i++ {
				px, py := x+i&1, y+i>>1
				r, g, b := pixel(px, py)
				// 16.16 fixed point
				yp.pix[py*yp.stride+px] = uint8((11966*r + 40254*g + 4064*b + 16<<16 + 1<<15) >> 16)
				sr, sg, sb = sr+r, sg+g, sb+b
			}
			// The sums are over 4 pixels, which adds 2 bits
			off := y/2*cb.stride + x/2
			cb.pix[off] = uint8((-6596*sr - 22188*sg + 28784*sb + 128<<18 + 1<<17) >> 18)
			cr.pix[off] = uint8((28784*sr - 26145*sg - 2639*sb + 128<<18 + 1<<17) >> 18)
		}
	}
}

// encode returns the picture as a NAL unit.
func (e *frameEncoder) encode(idrID uint32) []byte {
	// Slice header
	e.ue(0)         // first_mb_in_slice
	e.ue(7)         // slice_type: all slices are I
	e.ue(0)         // pic_parameter_set_id
	e.put(0, 4)     // frame_num
	e.ue(idrID)     // idr_pic_id
	e.put(0, 2)     // no_output_of_prior_pics_flag, long_term_reference_flag
	e.se(e.qp - 26) // slice_qp_delta

	for y := 0; y < e.mbH; y++ {
		for x := 0; x < e.mbW; x++ {
			e.macroblock(x, y)
		}
	}
	return e.nal(idrSliceHeader)
}

// chromaResidual holds the quantized chroma of a macroblock.
type chromaResidual struct {
	mode    int
	dc      [2][4]int32
	ac      [2][4]block
	pattern int // 0: nothing, 1: DC only, 2: DC and AC
}

func (e *frameEncoder) macroblock(mbX, mbY int) {
	x, y := mbX*16, mbY*16

	mode16, cost16, pred16 := e.chooseLuma16(x, y)

	var levels [lumaBlocks]block
	var modeBits [lumaBlocks]int // -1: the predicted mode, else rem_intra4x4_pred_mode
	pattern, ok := e.encodeLuma4(x, y, cost16, &levels, &modeBits)
	if ok {
		chroma := e.encodeChroma(mbX*8, mbY*8)
		pattern |= chroma.pattern << 4

		e.ue(mbLuma4x4)
		for _, m := range modeBits {
			if m < 0 {
				e.put(1, 1)
			} else {
				e.put(uint32(m), 4)
			}
		}
		e.ue(uint32(chroma.mode))
		e.ue(codedBlockPatternCode[pattern])
		if pattern != 0 {
			e.se(0) // mb_qp_delta
		}
		for i := range levels {
			e.writeBlock(0, x+blockX[i], y+blockY[i], levels[i][:], pattern>>uint(i/4)&1 != 0)
		}
		e.writeChroma(mbX*8, mbY*8, chroma)
		return
	}

	dc, hasAC := e.encodeLuma16(x, y, pred16, &levels)
	chroma := e.encodeChroma(mbX*8, mbY*8)

	mbType := mbLuma16x16 + mode16 + 4*chroma.pattern
	if hasAC {
		mbType += 12
	}
	e.ue(uint32(mbType))
	e.ue(uint32(chroma.mode))
	e.se(0) // mb_qp_delta
	e.residual(dc[:], e.predictNonzero(0, x, y))
	for i := range levels {
		e.writeBlock(0, x+blockX[i], y+blockY[i], levels[i][1:], hasAC)
	}
	e.writeChroma(mbX*8, mbY*8, chroma)
}

// predictNonzero predicts the coefficient count of the 4x4 block at (x, y)
// from the blocks above and to the left of it.
func (e *frameEncoder) predictNonzero(component, x, y int) int {
	stride := e.src[component].stride / 4
	i := y/4*stride + x/4
	counts := e.nonzero[component]
	switch {
	case x > 0 && y > 0:
		return (int(counts[i-1]) + int(counts[i-stride]) + 1) >> 1
	case x > 0:
		return int(counts[i-1])
	case y > 0:
		return int(counts[i-stride])
	}
	return 0
}

// writeBlock writes a 4x4 block if it is coded, and records its coefficient count.
func (e *frameEncoder) writeBlock(component, x, y int, levels []int32, coded bool) {
	count := 0
	if coded {
		count = e.residual(levels, e.predictNonzero(component, x, y))
	}
	e.nonzero[component][y/4*(e.src[component].stride/4)+x/4] = uint8(count)
}

func (e *frameEncoder) writeChroma(x, y int, c *chromaResidual) {
	if c.pattern > 0 {
		e.residual(c.dc[0][:], chromaDC)
		e.residual(c.dc[1][:], chromaDC)
	}
	for i := range c.ac {
		for j := range c.ac[i] {
			e.writeBlock(1+i, x+j%2*4, y+j/2*4, c.ac[i][j][1:], c.pattern == 2)
		}
	}
}

// difference loads the residual of a 4x4 block. pred is a prediction of the
// surrounding area with the given stride.
func (p *plane) difference(x, y int, pred []uint8, stride int) (b block) {
	for j := 0; j < 4; j++ {
		s := p.pix[(y+j)*p.stride+x:][:4]
		q := pred[j*stride:][:4]
		for i := range s {
			b[j*4+i] = int32(s[i]) - int32(q[i])
		}
	}
	return b
}

// reconstruct stores the sum of a 4x4 prediction and decoded residual.
func (p *plane) reconstruct(x, y int, pred []uint8, stride int, b *block) {
	b.inverse()
	for j := 0; j < 4; j++ {
		d := p.pix[(y+j)*p.stride+x:][:4]
		q := pred[j*stride:][:4]
		for i := range d {
			d[i] = clip(int32(q[i]) + b[j*4+i])
		}
	}
}

// cost estimates how expensive a 4x4 residual is to code.
func (p *plane) cost(x, y int, pred []uint8, stride int) int32 {
	b := p.difference(x, y, pred, stride)
	b.hadamard()
	sum := int32(0)
	for _, v := range b {
		if v < 0 {
			v = -v
		}
		sum += v
	}
	return sum / 2
}

// chooseLuma16 finds the best 16x16 prediction for a macroblock.
func (e *frameEncoder) chooseLuma16(x, y int) (mode int, cost int32, pred *[256]uint8) {
	var candidates [2][256]uint8
	pred, next := &candidates[0], &candidates[1]
	cost = math.MaxInt32
	for m := luma16Vertical; m <= luma16Plane; m++ {
		if !e.rec[0].predictLuma16(x, y, m, next) {
			continue
		}
		c := int32(0)
		for i := range blockX {
			c += e.src[0].cost(x+blockX[i], y+blockY[i], next[blockY[i]*16+blockX[i]:], 16)
		}
		if c < cost {
			mode, cost = m, c
			pred, next = next, pred
		}
	}
	return mode, cost, pred
}

// encodeLuma16 quantizes and reconstructs a macroblock with a 16x16 prediction.
func (e *frameEncoder) encodeLuma16(x, y int, pred *[256]uint8, levels *[lumaBlocks]block) (dcLevels block, hasAC bool) {
	var coeffs [lumaBlocks]block
	var dc block
	for i := range coeffs {
		bx, by := blockX[i], blockY[i]
		coeffs[i] = e.src[0].difference(x+bx, y+by, pred[by*16+bx:], 16)
		coeffs[i].forward()
		dc[by+bx/4] = coeffs[i][0]
		levels[i][0] = 0
		if coeffs[i].quantize(&levels[i], e.qp, 1) {
			hasAC = true
		}
	}

	// The DC coefficients go through a second transform
	dc.hadamard()
	shift := uint(16 + e.qp/6)
	for scan, pos := range zigzag {
		dc[pos] = quantize((dc[pos]+1)>>1, quantFactors[e.qp%6][0], shift)
		dcLevels[scan] = dc[pos]
	}
	dc.hadamard()
	for i := range coeffs {
		bx, by := blockX[i], blockY[i]
		coeffs[i][0] = (dc[by+bx/4]*dequantFactors[e.qp%6][0]<<uint(e.qp/6) + 2) >> 2
		e.rec[0].reconstruct(x+bx, y+by, pred[by*16+bx:], 16, &coeffs[i])
		e.modes[(y+by)/4*e.mbW*4+(x+bx)/4] = luma4DC // what neighbors assume
	}
	return dcLevels, hasAC
}

// encodeLuma4 predicts, quantizes and reconstructs a macroblock in 4x4 blocks.
// It gives up and returns false once that turns out costlier than maxCost.
func (e *frameEncoder) encodeLuma4(x, y int, maxCost int32, levels *[lumaBlocks]block, modeBits *[lumaBlocks]int) (pattern int, ok bool) {
	stride := e.mbW * 4
	total := 8 * e.lambda // extra overhead compared to a 16x16 prediction
	for i := range levels {
		bx, by := x+blockX[i], y+blockY[i]

		// Above-right pixels are only usable if they have been coded already
		topRight := by > 0
		switch i {
		case 3, 7, 11, 13, 15:
			topRight = false
		case 5:
			topRight = topRight && bx+4 < e.mbW*16
		}
		edge := e.rec[0].edge4(bx, by, topRight)

		at := by/4*stride + bx/4
		predicted := luma4DC
		if bx > 0 && by > 0 {
			predicted = int(e.modes[at-1])
			if above := int(e.modes[at-stride]); above < predicted {
				predicted = above
			}
		}

		var candidates [2][16]uint8
		pred, next := &candidates[0], &candidates[1]
		mode, cost := 0, int32(math.MaxInt32)
		for m := luma4Vertical; m <= luma4HorizontalUp; m++ {
			if !edge.available(m) {
				continue
			}
			edge.predict(m, next)
			c := e.src[0].cost(bx, by, next[:], 4) + e.lambda
			if m != predicted {
				c += 3 * e.lambda
			}
			if c < cost {
				mode, cost = m, c
				pred, next = next, pred
			}
		}
		total += cost
		if total >= maxCost {
			return 0, false
		}

		e.modes[at] = int8(mode)
		switch {
		case mode == predicted:
			modeBits[i] = -1
		case mode < predicted:
			modeBits[i] = mode
		default:
			modeBits[i] = mode - 1
		}

		b := e.src[0].difference(bx, by, pred[:], 4)
		b.forward()
		if b.quantize(&levels[i], e.qp, 0) {
			pattern |= 1 << uint(i/4)
		}
		e.rec[0].reconstruct(bx, by, pred[:], 4, &b)
	}
	return pattern, true
}

// encodeChroma predicts, quantizes and reconstructs both chroma components.
func (e *frameEncoder) encodeChroma(x, y int) *chromaResidual {
	var candidates [2][2][64]uint8
	pred, next := &candidates[0], &candidates[1]
	c := &chromaResidual{}
	best := int32(math.MaxInt32)
	for mode := chromaPredDC; mode <= chromaPredPlane; mode++ {
		if !e.rec[1].predictChroma(x, y, mode, &next[0]) {
			continue
		}
		e.rec[2].predictChroma(x, y, mode, &next[1])
		cost := int32(0)
		if mode != chromaPredDC {
			cost = 3 * e.lambda
		}
		for i := range next {
			for j := 0; j < 4; j++ {
				bx, by := j%2*4, j/2*4
				cost += e.src[1+i].cost(x+bx, y+by, next[i][by*8+bx:], 8)
			}
		}
		if cost < best {
			c.mode, best = mode, cost
			pred, next = next, pred
		}
	}

	shift := uint(16 + e.qpc/6)
	for i := range pred {
		var coeffs [4]block
		var dc [4]int32
		for j := range coeffs {
			bx, by := j%2*4, j/2*4
			coeffs[j] = e.src[1+i].difference(x+bx, y+by, pred[i][by*8+bx:], 8)
			coeffs[j].forward()
			dc[j] = coeffs[j][0]
			if coeffs[j].quantize(&c.ac[i][j], e.qpc, 1) {
				c.pattern = 2
			}
		}

		dc = hadamard2x2(dc)
		for j := range dc {
			dc[j] = quantize(dc[j], quantFactors[e.qpc%6][0], shift)
			if dc[j] != 0 && c.pattern == 0 {
				c.pattern = 1
			}
		}
		c.dc[i] = dc
		dc = hadamard2x2(dc)
		for j := range coeffs {
			bx, by := j%2*4, j/2*4
			coeffs[j][0] = dc[j] * dequantFactors[e.qpc%6][0] << uint(e.qpc/6) >> 1
			e.rec[1+i].reconstruct(x+bx, y+by, pred[i][by*8+bx:], 8, &coeffs[j])
		}
	}
	return c
}

// H.264 levels and their limits, from table A-1
var h264Levels = []struct {
	idc         byte
	mbPerSecond int
	mbPerFrame  int
	kbitRate    int
}{
	{10, 1485, 99, 64}, {11, 3000, 396, 192}, {12, 6000, 396, 384},
	{13, 11880, 396, 768}, {20, 11880, 396, 2000}, {21, 19800, 792, 4000},
	{22, 20250, 1620, 4000}, {30, 40500, 1620, 10000}, {31, 108000, 3600, 14000},
	{32, 216000, 5120, 20000}, {40, 245760, 8192, 20000}, {41, 245760, 8192, 50000},
	{42, 522240, 8704, 50000}, {50, 589824, 22080, 135000}, {51, 983040, 36864, 240000},
	{52, 2073600, 36864, 240000}, {60, 4177920, 139264, 240000}, {61, 8355840, 139264, 480000},
	{62, 16711680, 139264, 800000},
}

// chooseLevel returns the lowest level that allows the given stream. delay is
// the frame duration in 100ths of a second. Oversized pictures get the highest
// level: many decoders don't enforce the limits.
func chooseLevel(mbW, mbH, delay, maxFrameBytes int) byte {
	mbs := mbW * mbH
	for _, l := range h264Levels {
		if mbs <= l.mbPerFrame && mbW*mbW <= 8*l.mbPerFrame && mbH*mbH <= 8*l.mbPerFrame &&
			mbs*100 <= l.mbPerSecond*delay && maxFrameBytes*8*100 <= l.kbitRate*1000*delay {
			return l.idc
		}
	}
	return h264Levels[len(h264Levels)-1].idc
}

// sequenceParameterSet describes a stream of width x height pixels, which must
// be even.
func sequenceParameterSet(width, height, delay int, level byte) []byte {
	mbW, mbH := (width+15)/16, (height+15)/16
	var w bitWriter
	w.put(66, 8)            // profile_idc: Baseline
	w.put(0xC0, 8)          // constraint_set0 and 1: Constrained Baseline
	w.put(uint32(level), 8) // level_idc
	w.ue(0)                 // seq_parameter_set_id
	w.ue(0)                 // log2_max_frame_num_minus4
	w.ue(2)                 // pic_order_cnt_type: output order is decoding order
	w.ue(1)                 // max_num_ref_frames
	w.flag(false)           // gaps_in_frame_num_value_allowed_flag
	w.ue(uint32(mbW - 1))
	w.ue(uint32(mbH - 1))
	w.flag(true) // frame_mbs_only_flag
	w.flag(true) // direct_8x8_inference_flag

	cropX, cropY := (mbW*16-width)/2, (mbH*16-height)/2
	w.flag(cropX > 0 || cropY > 0)
	if cropX > 0 || cropY > 0 {
		w.ue(0)
		w.ue(uint32(cropX))
		w.ue(0)
		w.ue(uint32(cropY))
	}

	w.flag(true)  // vui_parameters_present_flag
	w.flag(true)  // aspect_ratio_info_present_flag
	w.put(1, 8)   // square pixels
	w.flag(false) // overscan_info_present_flag
	w.flag(true)  // video_signal_type_present_flag
	w.put(5, 3)   // video_format: unspecified
	w.flag(false) // video_full_range_flag
	w.flag(true)  // colour_description_present_flag
	w.put(colorBT709, 8)
	w.put(colorBT709, 8)
	w.put(colorBT709, 8)
	w.flag(true) // chroma_loc_info_present_flag
	w.ue(1)      // chroma samples are centered between luma samples
	w.ue(1)
	w.flag(true)             // timing_info_present_flag
	w.put(uint32(delay), 32) // num_units_in_tick
	w.put(2*timescale, 32)   // time_scale: two ticks per frame
	w.flag(true)             // fixed_frame_rate_flag
	w.flag(false)            // nal_hrd_parameters_present_flag
	w.flag(false)            // vcl_hrd_parameters_present_flag
	w.flag(false)            // pic_struct_present_flag
	w.flag(true)             // bitstream_restriction_flag
	w.flag(true)             // motion_vectors_over_pic_boundaries_flag
	w.ue(0)                  // max_bytes_per_pic_denom
	w.ue(0)                  // max_bits_per_mb_denom
	w.ue(16)                 // log2_max_mv_length_horizontal
	w.ue(16)                 // log2_max_mv_length_vertical
	w.ue(0)                  // max_num_reorder_frames
	w.ue(1)                  // max_dec_frame_buffering
	return w.nal(spsHeader)
}

func pictureParameterSet() []byte {
	var w bitWriter
	w.ue(0)       // pic_parameter_set_id
	w.ue(0)       // seq_parameter_set_id
	w.flag(false) // entropy_coding_mode_flag: CAVLC
	w.flag(false) // bottom_field_pic_order_in_frame_present_flag
	w.ue(0)       // num_slice_groups_minus1
	w.ue(0)       // num_ref_idx_l0_default_active_minus1
	w.ue(0)       // num_ref_idx_l1_default_active_minus1
	w.flag(false) // weighted_pred_flag
	w.put(0, 2)   // weighted_bipred_idc
	w.se(0)       // pic_init_qp_minus26
	w.se(0)       // pic_init_qs_minus26
	w.se(0)       // chroma_qp_index_offset
	w.flag(false) // deblocking_filter_control_present_flag
	w.flag(false) // constrained_intra_pred_flag
	w.flag(false) // redundant_pic_cnt_present_flag
	return w.nal(ppsHeader)
}
