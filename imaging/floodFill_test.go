package imaging

import (
	"image"
	"image/color"
	"testing"
)

func TestSmoothFloodFill(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	for y := 2; y < 8; y++ {
		for x := 2; x < 8; x++ {
			img.Set(x, y, color.White)
		}
	}

	// Use the legacy interface for testing
	result := SmoothFloodFillImage(img, 5, 5, color.RGBA{255, 0, 0, 255}, 100).(*image.RGBA)

	// Verify filled area
	for y := 2; y < 8; y++ {
		for x := 2; x < 8; x++ {
			r, g, b, _ := result.At(x, y).RGBA()
			if r>>8 != 255 || g>>8 != 0 || b>>8 != 0 {
				t.Errorf("Pixel at (%d,%d) not filled correctly", x, y)
			}
		}
	}

	// Verify boundaries
	boundaries := []image.Point{{1, 1}, {8, 8}, {2, 1}, {7, 8}}
	for _, pt := range boundaries {
		r, g, b, _ := result.At(pt.X, pt.Y).RGBA()
		if r != 0 || g != 0 || b != 0 {
			t.Errorf("Boundary pixel at (%d,%d) was modified", pt.X, pt.Y)
		}
	}
}

func TestSmoothFloodFillInPlace(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	for y := 2; y < 8; y++ {
		for x := 2; x < 8; x++ {
			img.Set(x, y, color.White)
		}
	}

	// Use the in-place version directly
	SmoothFloodFill(img, 5, 5, color.RGBA{255, 0, 0, 255}, 100)

	// Verify filled area
	for y := 2; y < 8; y++ {
		for x := 2; x < 8; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			if r>>8 != 255 || g>>8 != 0 || b>>8 != 0 {
				t.Errorf("Pixel at (%d,%d) not filled correctly", x, y)
			}
		}
	}

	// Verify boundaries remain black
	boundaries := []image.Point{{1, 1}, {8, 8}, {2, 1}, {7, 8}}
	for _, pt := range boundaries {
		r, g, b, _ := img.At(pt.X, pt.Y).RGBA()
		if r != 0 || g != 0 || b != 0 {
			t.Errorf("Boundary pixel at (%d,%d) was modified", pt.X, pt.Y)
		}
	}
}
