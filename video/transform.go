package video

// maxLevel is the largest coefficient magnitude that the 12-bit escape code
// of the Baseline profile can always represent.
const maxLevel = 2000

// block is a 4x4 block of residuals or coefficients in raster order.
type block [16]int32

var zigzag = [16]int{0, 1, 4, 8, 5, 2, 3, 6, 9, 12, 13, 10, 7, 11, 14, 15}

// Quantization factors by [qp%6][coefficient class]
var quantFactors = [6][3]int32{
	{13107, 5243, 8066}, {11916, 4660, 7490}, {10082, 4194, 6554},
	{9362, 3647, 5825}, {8192, 3355, 5243}, {7282, 2893, 4559},
}
var dequantFactors = [6][3]int32{
	{10, 16, 13}, {11, 18, 14}, {13, 20, 16},
	{14, 23, 18}, {16, 25, 20}, {18, 29, 23},
}

// Coefficient class by raster position
var coeffClass = [16]int{0, 2, 0, 2, 2, 1, 2, 1, 0, 2, 0, 2, 2, 1, 2, 1}

// Luma QP to chroma QP, for luma QPs from 30 up. Lower ones map to themselves.
var chromaQPTable = [22]int{29, 30, 31, 32, 32, 33, 34, 34, 35, 35, 36, 36, 37, 37, 37, 38, 38, 38, 39, 39, 39, 39}

func chromaQP(qp int) int {
	if qp < 30 {
		return qp
	}
	return chromaQPTable[qp-30]
}

// forward applies the 4x4 integer transform.
func (b *block) forward() {
	for i := 0; i < 16; i += 4 {
		s03, d03 := b[i]+b[i+3], b[i]-b[i+3]
		s12, d12 := b[i+1]+b[i+2], b[i+1]-b[i+2]
		b[i], b[i+1], b[i+2], b[i+3] = s03+s12, 2*d03+d12, s03-s12, d03-2*d12
	}
	for i := 0; i < 4; i++ {
		s03, d03 := b[i]+b[i+12], b[i]-b[i+12]
		s12, d12 := b[i+4]+b[i+8], b[i+4]-b[i+8]
		b[i], b[i+4], b[i+8], b[i+12] = s03+s12, 2*d03+d12, s03-s12, d03-2*d12
	}
}

// inverse applies the inverse transform, including the final scaling.
func (b *block) inverse() {
	for i := 0; i < 16; i += 4 {
		e, f := b[i]+b[i+2], b[i]-b[i+2]
		g, h := b[i+1]>>1-b[i+3], b[i+1]+b[i+3]>>1
		b[i], b[i+1], b[i+2], b[i+3] = e+h, f+g, f-g, e-h
	}
	for i := 0; i < 4; i++ {
		e, f := b[i]+b[i+8], b[i]-b[i+8]
		g, h := b[i+4]>>1-b[i+12], b[i+4]+b[i+12]>>1
		b[i], b[i+4], b[i+8], b[i+12] = (e+h+32)>>6, (f+g+32)>>6, (f-g+32)>>6, (e-h+32)>>6
	}
}

// hadamard applies the 4x4 Hadamard transform.
func (b *block) hadamard() {
	for i := 0; i < 16; i += 4 {
		s03, d03 := b[i]+b[i+3], b[i]-b[i+3]
		s12, d12 := b[i+1]+b[i+2], b[i+1]-b[i+2]
		b[i], b[i+1], b[i+2], b[i+3] = s03+s12, d03+d12, s03-s12, d03-d12
	}
	for i := 0; i < 4; i++ {
		s03, d03 := b[i]+b[i+12], b[i]-b[i+12]
		s12, d12 := b[i+4]+b[i+8], b[i+4]-b[i+8]
		b[i], b[i+4], b[i+8], b[i+12] = s03+s12, d03+d12, s03-s12, d03-d12
	}
}

// hadamard2x2 applies the 2x2 Hadamard transform used for chroma DC.
func hadamard2x2(b [4]int32) [4]int32 {
	return [4]int32{
		b[0] + b[1] + b[2] + b[3], b[0] - b[1] + b[2] - b[3],
		b[0] + b[1] - b[2] - b[3], b[0] - b[1] - b[2] + b[3],
	}
}

// quantize divides a coefficient by its quantizer step, rounding down
// from two thirds. shift is 15+qp/6, plus one for DC coefficients.
func quantize(v, factor int32, shift uint) int32 {
	round := int64(1<<shift) / 3
	abs := int64(v)
	if v < 0 {
		abs = -abs
	}
	q := int32((abs*int64(factor) + round) >> shift)
	if q > maxLevel {
		q = maxLevel
	}
	if v < 0 {
		return -q
	}
	return q
}

// quantize quantizes the coefficients from scan position first onwards.
// It stores the levels in scan order, leaves the dequantized coefficients in
// the block, and reports whether any level is nonzero.
func (b *block) quantize(levels *block, qp, first int) bool {
	shift := uint(15 + qp/6)
	quant, dequant := &quantFactors[qp%6], &dequantFactors[qp%6]
	coded := false
	for scan := first; scan < 16; scan++ {
		pos := zigzag[scan]
		class := coeffClass[pos]
		l := quantize(b[pos], quant[class], shift)
		levels[scan] = l
		b[pos] = l * dequant[class] << uint(qp/6)
		coded = coded || l != 0
	}
	return coded
}
