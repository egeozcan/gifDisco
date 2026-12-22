package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func requireFFmpeg(t *testing.T) {
	t.Helper()
	if err := checkFFmpeg(); err != nil {
		t.Skip(err)
	}
}

// solidFrames returns one single-colored frame per color.
func solidFrames(w, h int, colors ...color.RGBA) []*image.RGBA {
	frames := make([]*image.RGBA, len(colors))
	for i, c := range colors {
		frames[i] = image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(frames[i], frames[i].Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	}
	return frames
}

// checkVideo decodes an MP4 and verifies its frame size, count and colors.
func checkVideo(t *testing.T, filename string, w, h int, colors ...color.RGBA) {
	t.Helper()

	// Decoding to PPM keeps the dimensions in each frame's header
	cmd := exec.Command("ffmpeg", "-v", "error", "-i", filename,
		"-f", "image2pipe", "-c:v", "ppm", "pipe:1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("decoding video: %v\n%s", err, stderr.String())
	}

	header := []byte(fmt.Sprintf("P6\n%d %d\n255\n", w, h))
	frameSize := len(header) + w*h*3
	if len(out) != frameSize*len(colors) {
		t.Fatalf("decoded %d bytes, want %d frames of %dx%d (%d bytes)",
			len(out), len(colors), w, h, frameSize*len(colors))
	}

	for i, c := range colors {
		frame := out[i*frameSize : (i+1)*frameSize]
		if !bytes.HasPrefix(frame, header) {
			t.Fatalf("frame %d: header %q, want %q", i, frame[:len(header)], header)
		}
		// Check every pixel, so that a border added by padding would be caught
		pix := frame[len(header):]
		want := [3]uint8{c.R, c.G, c.B}
		for p, got := range pix {
			if diff := int(got) - int(want[p%3]); diff < -12 || diff > 12 {
				t.Fatalf("frame %d, pixel %d: channel %d is %d, want about %d",
					i, p/3, p%3, got, want[p%3])
			}
		}
	}
}

var testColors = []color.RGBA{
	{R: 200, G: 60, B: 60, A: 255},
	{R: 60, G: 200, B: 60, A: 255},
	{R: 60, G: 60, B: 200, A: 255},
}

func TestEncodeMP4(t *testing.T) {
	requireFFmpeg(t)

	tests := []struct{ w, h, wantW, wantH int }{
		{64, 48, 64, 48},
		{63, 48, 64, 48},
		{64, 47, 64, 48},
		{63, 47, 64, 48},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(fmt.Sprintf("%dx%d", tt.w, tt.h), func(t *testing.T) {
			t.Parallel()
			filename := filepath.Join(t.TempDir(), "out.mp4")
			if err := encodeMP4(solidFrames(tt.w, tt.h, testColors...), filename); err != nil {
				t.Fatal(err)
			}
			checkVideo(t, filename, tt.wantW, tt.wantH, testColors...)
		})
	}
}

func TestWriteMP4(t *testing.T) {
	requireFFmpeg(t)
	t.Parallel()

	var buf bytes.Buffer
	if err := writeMP4(solidFrames(63, 47, testColors...), &buf); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(t.TempDir(), "piped.mp4")
	if err := os.WriteFile(filename, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	checkVideo(t, filename, 64, 48, testColors...)
}
