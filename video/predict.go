package video

// Intra prediction modes. The values are the ones used in the bitstream.
const (
	luma4Vertical = iota
	luma4Horizontal
	luma4DC
	luma4DownLeft
	luma4DownRight
	luma4VerticalRight
	luma4HorizontalDown
	luma4VerticalLeft
	luma4HorizontalUp
)

const (
	luma16Vertical = iota
	luma16Horizontal
	luma16DC
	luma16Plane
)

const (
	chromaPredDC = iota
	chromaPredHorizontal
	chromaPredVertical
	chromaPredPlane
)

// plane is one color component of a picture.
type plane struct {
	pix    []uint8
	stride int
}

func clip(v int32) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

// edge4 holds the pixels around a 4x4 block, running from the bottom of the
// left column, through the corner at index 4, to the end of the above-right row.
type edge4 struct {
	p         [13]int32
	left, top bool
}

func (rec *plane) edge4(x, y int, topRight bool) edge4 {
	e := edge4{left: x > 0, top: y > 0}
	off := y*rec.stride + x
	if e.left {
		for i := 0; i < 4; i++ {
			e.p[3-i] = int32(rec.pix[off+i*rec.stride-1])
		}
	}
	if e.top {
		above := off - rec.stride
		if e.left {
			e.p[4] = int32(rec.pix[above-1])
		}
		for i := 0; i < 8; i++ {
			if i < 4 || topRight {
				e.p[5+i] = int32(rec.pix[above+i])
			} else {
				e.p[5+i] = e.p[8]
			}
		}
	}
	return e
}

// available reports whether the pixels that a mode predicts from exist.
func (e *edge4) available(mode int) bool {
	switch mode {
	case luma4DC:
		return true
	case luma4Vertical, luma4DownLeft, luma4VerticalLeft:
		return e.top
	case luma4Horizontal, luma4HorizontalUp:
		return e.left
	}
	return e.left && e.top
}

// predict computes a 4x4 luma prediction.
func (e *edge4) predict(mode int, dst *[16]uint8) {
	p := &e.p
	// Two and three tap filters along the edge
	f2 := func(i int) int32 { return (p[i] + p[i+1] + 1) >> 1 }
	f3 := func(i int) int32 { return (p[i-1] + 2*p[i] + p[i+1] + 2) >> 2 }

	dc := int32(128)
	if mode == luma4DC {
		left := p[0] + p[1] + p[2] + p[3]
		top := p[5] + p[6] + p[7] + p[8]
		switch {
		case e.left && e.top:
			dc = (left + top + 4) >> 3
		case e.left:
			dc = (left + 2) >> 2
		case e.top:
			dc = (top + 2) >> 2
		}
	}

	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			var v int32
			switch mode {
			case luma4Vertical:
				v = p[5+x]
			case luma4Horizontal:
				v = p[3-y]
			case luma4DC:
				v = dc
			case luma4DownLeft:
				if x+y == 6 {
					v = (p[11] + 3*p[12] + 2) >> 2
				} else {
					v = f3(6 + x + y)
				}
			case luma4DownRight:
				v = f3(4 + x - y)
			case luma4VerticalRight:
				switch z := 2*x - y; {
				case z < -1:
					v = f3(5 - y)
				case z&1 == 0:
					v = f2(4 + x - y>>1)
				default:
					v = f3(4 + x - y>>1)
				}
			case luma4HorizontalDown:
				switch z := 2*y - x; {
				case z < -1:
					v = f3(3 + x)
				case z&1 == 0:
					v = f2(3 - y + x>>1)
				default:
					v = f3(4 - y + x>>1)
				}
			case luma4VerticalLeft:
				if y&1 == 0 {
					v = f2(5 + x + y>>1)
				} else {
					v = f3(6 + x + y>>1)
				}
			case luma4HorizontalUp:
				i := y + x>>1
				switch z := x + 2*y; {
				case z > 5:
					v = p[0]
				case z == 5:
					v = (p[1] + 3*p[0] + 2) >> 2
				case z&1 == 0:
					v = f2(2 - i)
				default:
					v = f3(2 - i)
				}
			}
			dst[y*4+x] = uint8(v)
		}
	}
}

// predictPlane computes a plane prediction for a square block of 8 or 16 pixels.
func (rec *plane) predictPlane(x, y, size int, dst []uint8) {
	off := y*rec.stride + x
	above := rec.pix[off-rec.stride-1:] // starts at the corner
	left := func(i int) int32 { return int32(rec.pix[off+i*rec.stride-1]) }

	half := size / 2
	var h, v int32
	for i := 1; i <= half; i++ {
		h += int32(i) * (int32(above[half+i]) - int32(above[half-i]))
		v += int32(i) * (left(half-1+i) - left(half-1-i))
	}
	if size == 16 {
		h = (5*h + 32) >> 6
		v = (5*v + 32) >> 6
	} else {
		h = (34*h + 32) >> 6
		v = (34*v + 32) >> 6
	}
	base := 16*(left(size-1)+int32(above[size])) + 16
	for j := 0; j < size; j++ {
		for i := 0; i < size; i++ {
			dst[j*size+i] = clip((base + h*int32(i-half+1) + v*int32(j-half+1)) >> 5)
		}
	}
}

// predictDirect copies the row above (vertical) or the left column
// (horizontal) across a square block.
func (rec *plane) predictDirect(x, y, size int, vertical bool, dst []uint8) {
	off := y*rec.stride + x
	for j := 0; j < size; j++ {
		row := dst[j*size : (j+1)*size]
		if vertical {
			copy(row, rec.pix[off-rec.stride:])
		} else {
			v := rec.pix[off+j*rec.stride-1]
			for i := range row {
				row[i] = v
			}
		}
	}
}

// average returns the rounded mean of the n pixels above and/or left of (x, y).
func (rec *plane) average(x, y, n int, top, left bool) uint8 {
	sum, count := 0, 0
	off := y*rec.stride + x
	if top {
		for i := 0; i < n; i++ {
			sum += int(rec.pix[off-rec.stride+i])
		}
		count += n
	}
	if left {
		for i := 0; i < n; i++ {
			sum += int(rec.pix[off+i*rec.stride-1])
		}
		count += n
	}
	if count == 0 {
		return 128
	}
	return uint8((sum + count/2) / count)
}

// predictLuma16 computes a 16x16 luma prediction. It returns false if the mode
// needs pixels from outside the picture.
func (rec *plane) predictLuma16(x, y, mode int, dst *[256]uint8) bool {
	left, top := x > 0, y > 0
	switch mode {
	case luma16Vertical:
		if !top {
			return false
		}
		rec.predictDirect(x, y, 16, true, dst[:])
	case luma16Horizontal:
		if !left {
			return false
		}
		rec.predictDirect(x, y, 16, false, dst[:])
	case luma16DC:
		dc := rec.average(x, y, 16, top, left)
		for i := range dst {
			dst[i] = dc
		}
	case luma16Plane:
		if !left || !top {
			return false
		}
		rec.predictPlane(x, y, 16, dst[:])
	}
	return true
}

// predictChroma computes an 8x8 chroma prediction. It returns false if the
// mode needs pixels from outside the picture.
func (rec *plane) predictChroma(x, y, mode int, dst *[64]uint8) bool {
	left, top := x > 0, y > 0
	switch mode {
	case chromaPredVertical:
		if !top {
			return false
		}
		rec.predictDirect(x, y, 8, true, dst[:])
	case chromaPredHorizontal:
		if !left {
			return false
		}
		rec.predictDirect(x, y, 8, false, dst[:])
	case chromaPredDC:
		for by := 0; by < 8; by += 4 {
			for bx := 0; bx < 8; bx += 4 {
				// The two off-diagonal blocks only use their nearest edge, if they can
				useTop, useLeft := top, left
				if bx > by && top {
					useLeft = false
				} else if by > bx && left {
					useTop = false
				}
				sum, count := 0, 0
				if useTop {
					for i := 0; i < 4; i++ {
						sum += int(rec.pix[(y-1)*rec.stride+x+bx+i])
					}
					count += 4
				}
				if useLeft {
					for i := 0; i < 4; i++ {
						sum += int(rec.pix[(y+by+i)*rec.stride+x-1])
					}
					count += 4
				}
				dc := uint8(128)
				if count > 0 {
					dc = uint8((sum + count/2) / count)
				}
				for j := by; j < by+4; j++ {
					for i := bx; i < bx+4; i++ {
						dst[j*8+i] = dc
					}
				}
			}
		}
	case chromaPredPlane:
		if !left || !top {
			return false
		}
		rec.predictPlane(x, y, 8, dst[:])
	}
	return true
}
