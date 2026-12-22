package video

// Variable length code tables from ITU-T H.264 section 9.2. Each table is a
// pair of code lengths and code values.

// coeff_token, indexed by [table][4*totalCoeff+trailingOnes]
var coeffTokenLen = [4][68]uint8{
	{
		1, 0, 0, 0,
		6, 2, 0, 0, 8, 6, 3, 0, 9, 8, 7, 5, 10, 9, 8, 6,
		11, 10, 9, 7, 13, 11, 10, 8, 13, 13, 11, 9, 13, 13, 13, 10,
		14, 14, 13, 11, 14, 14, 14, 13, 15, 15, 14, 14, 15, 15, 15, 14,
		16, 15, 15, 15, 16, 16, 16, 15, 16, 16, 16, 16, 16, 16, 16, 16,
	},
	{
		2, 0, 0, 0,
		6, 2, 0, 0, 6, 5, 3, 0, 7, 6, 6, 4, 8, 6, 6, 4,
		8, 7, 7, 5, 9, 8, 8, 6, 11, 9, 9, 6, 11, 11, 11, 7,
		12, 11, 11, 9, 12, 12, 12, 11, 12, 12, 12, 11, 13, 13, 13, 12,
		13, 13, 13, 13, 13, 14, 13, 13, 14, 14, 14, 13, 14, 14, 14, 14,
	},
	{
		4, 0, 0, 0,
		6, 4, 0, 0, 6, 5, 4, 0, 6, 5, 5, 4, 7, 5, 5, 4,
		7, 5, 5, 4, 7, 6, 6, 4, 7, 6, 6, 4, 8, 7, 7, 5,
		8, 8, 7, 6, 9, 8, 8, 7, 9, 9, 8, 8, 9, 9, 9, 8,
		10, 9, 9, 9, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10,
	},
	{
		6, 0, 0, 0,
		6, 6, 0, 0, 6, 6, 6, 0, 6, 6, 6, 6, 6, 6, 6, 6,
		6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6,
		6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6,
		6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6,
	},
}

var coeffTokenBits = [4][68]uint8{
	{
		1, 0, 0, 0,
		5, 1, 0, 0, 7, 4, 1, 0, 7, 6, 5, 3, 7, 6, 5, 3,
		7, 6, 5, 4, 15, 6, 5, 4, 11, 14, 5, 4, 8, 10, 13, 4,
		15, 14, 9, 4, 11, 10, 13, 12, 15, 14, 9, 12, 11, 10, 13, 8,
		15, 1, 9, 12, 11, 14, 13, 8, 7, 10, 9, 12, 4, 6, 5, 8,
	},
	{
		3, 0, 0, 0,
		11, 2, 0, 0, 7, 7, 3, 0, 7, 10, 9, 5, 7, 6, 5, 4,
		4, 6, 5, 6, 7, 6, 5, 8, 15, 6, 5, 4, 11, 14, 13, 4,
		15, 10, 9, 4, 11, 14, 13, 12, 8, 10, 9, 8, 15, 14, 13, 12,
		11, 10, 9, 12, 7, 11, 6, 8, 9, 8, 10, 1, 7, 6, 5, 4,
	},
	{
		15, 0, 0, 0,
		15, 14, 0, 0, 11, 15, 13, 0, 8, 12, 14, 12, 15, 10, 11, 11,
		11, 8, 9, 10, 9, 14, 13, 9, 8, 10, 9, 8, 15, 14, 13, 13,
		11, 14, 10, 12, 15, 10, 13, 12, 11, 14, 9, 12, 8, 10, 13, 8,
		13, 7, 9, 12, 9, 12, 11, 10, 5, 8, 7, 6, 1, 4, 3, 2,
	},
	{
		3, 0, 0, 0,
		0, 1, 0, 0, 4, 5, 6, 0, 8, 9, 10, 11, 12, 13, 14, 15,
		16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31,
		32, 33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 46, 47,
		48, 49, 50, 51, 52, 53, 54, 55, 56, 57, 58, 59, 60, 61, 62, 63,
	},
}

var chromaDCTokenLen = [20]uint8{2, 0, 0, 0, 6, 1, 0, 0, 6, 6, 3, 0, 6, 7, 7, 6, 6, 8, 8, 7}
var chromaDCTokenBits = [20]uint8{1, 0, 0, 0, 7, 1, 0, 0, 4, 6, 1, 0, 3, 3, 2, 5, 2, 3, 2, 0}

// total_zeros, indexed by [totalCoeff-1][totalZeros]
var totalZerosLen = [15][]uint8{
	{1, 3, 3, 4, 4, 5, 5, 6, 6, 7, 7, 8, 8, 9, 9, 9},
	{3, 3, 3, 3, 3, 4, 4, 4, 4, 5, 5, 6, 6, 6, 6},
	{4, 3, 3, 3, 4, 4, 3, 3, 4, 5, 5, 6, 5, 6},
	{5, 3, 4, 4, 3, 3, 3, 4, 3, 4, 5, 5, 5},
	{4, 4, 4, 3, 3, 3, 3, 3, 4, 5, 4, 5},
	{6, 5, 3, 3, 3, 3, 3, 3, 4, 3, 6},
	{6, 5, 3, 3, 3, 2, 3, 4, 3, 6},
	{6, 4, 5, 3, 2, 2, 3, 3, 6},
	{6, 6, 4, 2, 2, 3, 2, 5},
	{5, 5, 3, 2, 2, 2, 4},
	{4, 4, 3, 3, 1, 3},
	{4, 4, 2, 1, 3},
	{3, 3, 1, 2},
	{2, 2, 1},
	{1, 1},
}

var totalZerosBits = [15][]uint8{
	{1, 3, 2, 3, 2, 3, 2, 3, 2, 3, 2, 3, 2, 3, 2, 1},
	{7, 6, 5, 4, 3, 5, 4, 3, 2, 3, 2, 3, 2, 1, 0},
	{5, 7, 6, 5, 4, 3, 4, 3, 2, 3, 2, 1, 1, 0},
	{3, 7, 5, 4, 6, 5, 4, 3, 3, 2, 2, 1, 0},
	{5, 4, 3, 7, 6, 5, 4, 3, 2, 1, 1, 0},
	{1, 1, 7, 6, 5, 4, 3, 2, 1, 1, 0},
	{1, 1, 5, 4, 3, 3, 2, 1, 1, 0},
	{1, 1, 1, 3, 3, 2, 2, 1, 0},
	{1, 0, 1, 3, 2, 1, 1, 1},
	{1, 0, 1, 3, 2, 1, 1},
	{0, 1, 1, 2, 1, 3},
	{0, 1, 1, 1, 1},
	{0, 1, 1, 1},
	{0, 1, 1},
	{0, 1},
}

var chromaDCTotalZerosLen = [3][]uint8{{1, 2, 3, 3}, {1, 2, 2}, {1, 1}}
var chromaDCTotalZerosBits = [3][]uint8{{1, 1, 1, 0}, {1, 1, 0}, {1, 0}}

// run_before, indexed by [min(zerosLeft,7)-1][runBefore]
var runBeforeLen = [7][]uint8{
	{1, 1},
	{1, 2, 2},
	{2, 2, 2, 2},
	{2, 2, 2, 3, 3},
	{2, 2, 3, 3, 3, 3},
	{2, 3, 3, 3, 3, 3, 3},
	{3, 3, 3, 3, 3, 3, 3, 4, 5, 6, 7, 8, 9, 10, 11},
}

var runBeforeBits = [7][]uint8{
	{1, 0},
	{1, 1, 0},
	{3, 2, 1, 0},
	{3, 2, 1, 1, 0},
	{3, 2, 3, 2, 1, 0},
	{3, 0, 1, 3, 2, 5, 4},
	{7, 6, 5, 4, 3, 2, 1, 1, 1, 1, 1, 1, 1, 1, 1},
}

// chromaDC is the nC value that selects the chroma DC tables.
const chromaDC = -1

// residual writes one block of quantized coefficients, given in scan order,
// and returns how many of them are nonzero. nC is the coefficient count
// predicted from the neighboring blocks, or chromaDC.
func (w *bitWriter) residual(coeffs []int32, nC int) int {
	// Collect the nonzero levels and the zero runs before them, last one first
	var levels [16]int32
	var runs [16]int
	total, totalZeros := 0, 0
	for i := len(coeffs) - 1; i >= 0; i-- {
		if coeffs[i] != 0 {
			levels[total] = coeffs[i]
			total++
		} else if total > 0 {
			runs[total-1]++
			totalZeros++
		}
	}

	trailingOnes := 0
	for trailingOnes < total && trailingOnes < 3 &&
		(levels[trailingOnes] == 1 || levels[trailingOnes] == -1) {
		trailingOnes++
	}

	token := 4*total + trailingOnes
	if nC == chromaDC {
		w.put(uint32(chromaDCTokenBits[token]), uint(chromaDCTokenLen[token]))
	} else {
		table := 3
		switch {
		case nC < 2:
			table = 0
		case nC < 4:
			table = 1
		case nC < 8:
			table = 2
		}
		w.put(uint32(coeffTokenBits[table][token]), uint(coeffTokenLen[table][token]))
	}
	if total == 0 {
		return 0
	}

	for _, l := range levels[:trailingOnes] {
		w.flag(l < 0)
	}

	suffixLen := uint(0)
	if total > 10 && trailingOnes < 3 {
		suffixLen = 1
	}
	for i, l := range levels[trailingOnes:total] {
		abs := l
		code := 2*l - 2
		if l < 0 {
			abs = -l
			code = -2*l - 1
		}
		if i == 0 && trailingOnes < 3 {
			code -= 2 // can't be ±1, or it would have been a trailing one
		}
		w.level(uint32(code), suffixLen)

		if suffixLen == 0 {
			suffixLen = 1
		}
		if abs > 3<<(suffixLen-1) && suffixLen < 6 {
			suffixLen++
		}
	}

	if total < len(coeffs) {
		if nC == chromaDC {
			w.put(uint32(chromaDCTotalZerosBits[total-1][totalZeros]), uint(chromaDCTotalZerosLen[total-1][totalZeros]))
		} else {
			w.put(uint32(totalZerosBits[total-1][totalZeros]), uint(totalZerosLen[total-1][totalZeros]))
		}
	}
	zerosLeft := totalZeros
	for i := 0; i < total-1 && zerosLeft > 0; i++ {
		table := zerosLeft - 1
		if table > 6 {
			table = 6
		}
		w.put(uint32(runBeforeBits[table][runs[i]]), uint(runBeforeLen[table][runs[i]]))
		zerosLeft -= runs[i]
	}
	return total
}

// level writes a level_prefix and level_suffix pair.
func (w *bitWriter) level(code uint32, suffixLen uint) {
	switch {
	case suffixLen == 0 && code < 14:
		w.put(1, uint(code)+1)
	case suffixLen == 0 && code < 30:
		w.put(1, 15)
		w.put(code-14, 4)
	case suffixLen > 0 && code < 15<<suffixLen:
		w.put(1, uint(code>>suffixLen)+1)
		w.put(code, suffixLen)
	default:
		// 12-bit escape. maxLevel keeps levels within its range.
		if suffixLen == 0 {
			code -= 30
		} else {
			code -= 15 << suffixLen
		}
		w.put(1, 16)
		w.put(code, 12)
	}
}
