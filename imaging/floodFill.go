package imaging

import (
	"image"
	"image/color"
)

// SmoothFloodFill performs an in-place flood fill on an RGBA image.
// It modifies the image directly for better performance.
func SmoothFloodFill(img *image.RGBA, x, y int, fill color.RGBA, tolerance float64) {
	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()

	if x < 0 || x >= width || y < 0 || y >= height {
		return
	}

	pix := img.Pix
	stride := img.Stride

	// Get original color at seed point
	origOffset := y*stride + x*4
	origR := pix[origOffset]
	origG := pix[origOffset+1]
	origB := pix[origOffset+2]

	// Pre-calculate tolerance squared (using 8-bit values)
	tolSq := int32(tolerance)

	// Fill color components
	fillR := fill.R
	fillG := fill.G
	fillB := fill.B

	// Visited bitmap - use a slice of bools (more cache-friendly than map)
	visited := make([]bool, width*height)

	// Pre-allocate queue with reasonable capacity
	queue := make([]int32, 0, 1024)
	queue = append(queue, int32(x), int32(y))

	for len(queue) > 0 {
		// Pop from queue
		cy := queue[len(queue)-1]
		cx := queue[len(queue)-2]
		queue = queue[:len(queue)-2]

		if cx < 0 || cx >= int32(width) || cy < 0 || cy >= int32(height) {
			continue
		}

		idx := cy*int32(width) + cx
		if visited[idx] {
			continue
		}
		visited[idx] = true

		// Get current pixel color
		offset := int(cy)*stride + int(cx)*4
		currR := pix[offset]
		currG := pix[offset+1]
		currB := pix[offset+2]

		// Calculate color distance squared (8-bit precision)
		dr := int32(currR) - int32(origR)
		dg := int32(currG) - int32(origG)
		db := int32(currB) - int32(origB)
		distSq := dr*dr + dg*dg + db*db

		if distSq > tolSq {
			continue
		}

		// Blend based on distance (0 = full fill, tolerance = no change)
		// t ranges from 0 (at seed) to 1 (at tolerance boundary)
		if distSq == 0 {
			// At seed point or exact match - full fill color
			pix[offset] = fillR
			pix[offset+1] = fillG
			pix[offset+2] = fillB
		} else {
			// Blend: closer to original = more fill color
			// Using integer math for speed
			t := (distSq * 255) / tolSq // 0-255 range
			invT := 255 - t
			pix[offset] = uint8((int32(fillR)*invT + int32(currR)*t) / 255)
			pix[offset+1] = uint8((int32(fillG)*invT + int32(currG)*t) / 255)
			pix[offset+2] = uint8((int32(fillB)*invT + int32(currB)*t) / 255)
		}

		// Add neighbors (using stack-like behavior for better cache locality)
		queue = append(queue, cx-1, cy, cx+1, cy, cx, cy-1, cx, cy+1)
	}
}

// SmoothFloodFillImage is the legacy interface that returns a new image.
// Kept for backwards compatibility with tests.
func SmoothFloodFillImage(src image.Image, x, y int, fill color.Color, tolerance float64) image.Image {
	bounds := src.Bounds()
	dst := image.NewRGBA(bounds)

	// Copy source to destination
	for py := bounds.Min.Y; py < bounds.Max.Y; py++ {
		for px := bounds.Min.X; px < bounds.Max.X; px++ {
			dst.Set(px, py, src.At(px, py))
		}
	}

	// Convert fill color
	fr, fg, fb, fa := fill.RGBA()
	fillRGBA := color.RGBA{
		R: uint8(fr >> 8),
		G: uint8(fg >> 8),
		B: uint8(fb >> 8),
		A: uint8(fa >> 8),
	}

	SmoothFloodFill(dst, x-bounds.Min.X, y-bounds.Min.Y, fillRGBA, tolerance)
	return dst
}
