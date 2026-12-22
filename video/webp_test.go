package video

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"math/rand"
	"testing"
)

// addAlpha makes parts of an image transparent: some smoothly, some abruptly,
// and some in noisy ways.
func addAlpha(img *image.RGBA, seed int64) {
	rng := rand.New(rand.NewSource(seed))
	size := img.Bounds().Size()
	kind := rng.Intn(4)
	for y := 0; y < size.Y; y++ {
		for x := 0; x < size.X; x++ {
			a := 255
			switch {
			case kind == 0:
				a = rng.Intn(256)
			case kind == 1 && x > y:
				a = 0
			case kind == 2:
				a = (x + 2*y) & 255
			case kind == 3 && (x/20+y/20)%2 == 0:
				a = 40 * rng.Intn(3)
			}
			p := img.Pix[img.PixOffset(x, y):][:4]
			for i := range p {
				p[i] = uint8(int(p[i]) * a / 255) // premultiplied
			}
		}
	}
}

// still wraps a single frame in a WebP file, as ffmpeg can't decode animations.
func still(t *testing.T, e *vp8Encoder, alpha []byte) []byte {
	t.Helper()
	picture, err := e.encode()
	if err != nil {
		t.Fatal(err)
	}
	contents := chunk("VP8 ", picture)
	if alpha != nil {
		extended := make([]byte, 10)
		extended[0] = webpHasAlpha
		putU24(extended[4:], e.width-1)
		putU24(extended[7:], e.height-1)
		contents = append(append(chunk("VP8X", extended), chunk("ALPH", alpha)...), contents...)
	}
	return chunk("RIFF", []byte("WEBP"), contents)
}

// planes returns what a decoder should produce without its deblocking filter.
func (e *vp8Encoder) planes() []byte {
	var out []byte
	for i, p := range e.rec {
		w, h := e.width, e.height
		if i > 0 {
			w, h = (w+1)/2, (h+1)/2
		}
		for y := 1; y <= h; y++ {
			out = append(out, p.pix[y*p.stride+1:][:w]...)
		}
	}
	return out
}

func compare(t *testing.T, got, want []byte) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("decoded %d bytes, want %d", len(got), len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("decoded picture differs from the encoder's reconstruction at %d of %d", i, len(got))
		}
	}
}

func TestVP8DecodesToReconstruction(t *testing.T) {
	sizes := []image.Point{{1, 1}, {2, 2}, {15, 17}, {16, 16}, {33, 47}, {309, 376}, {640, 360}}
	for _, size := range sizes {
		for _, noSplit := range []bool{false, true} {
			size, noSplit := size, noSplit
			t.Run(fmt.Sprintf("%dx%d,%v", size.X, size.Y, noSplit), func(t *testing.T) {
				t.Parallel()
				e := newVP8Encoder(testFrame(size.X, size.Y, 3), webpQuality)
				e.noSplit = noSplit
				file := still(t, e, nil)
				compare(t, decode(t, file, "yuv420p", "-skip_loop_filter", "all"), e.planes())
			})
		}
	}
}

func TestVP8Quantizers(t *testing.T) {
	img := testFrame(160, 160, 1)
	for index := 0; index < 128; index += 3 {
		index := index
		t.Run(fmt.Sprint(index), func(t *testing.T) {
			t.Parallel()
			e := newVP8Encoder(img, index)
			file := still(t, e, nil)
			compare(t, decode(t, file, "yuv420p", "-skip_loop_filter", "all"), e.planes())
		})
	}
}

// Uniform pictures have macroblocks without any coefficients.
func TestVP8Skip(t *testing.T) {
	img := testFrame(160, 160, 1)
	for i := range img.Pix[:len(img.Pix)*2/3] {
		img.Pix[i] = 255
	}
	e := newVP8Encoder(img, webpQuality)
	file := still(t, e, nil)
	skipped := 0
	for _, mb := range e.macroblocks {
		if mb.skip {
			skipped++
		}
	}
	if skipped == 0 {
		t.Error("no macroblocks were skipped")
	}
	compare(t, decode(t, file, "yuv420p", "-skip_loop_filter", "all"), e.planes())
}

func TestAlpha(t *testing.T) {
	for _, size := range []image.Point{{1, 1}, {1, 40}, {2, 3}, {40, 1}, {309, 76}} {
		for seed := int64(0); seed < 8; seed++ {
			size, seed := size, seed
			t.Run(fmt.Sprintf("%dx%d,%d", size.X, size.Y, seed), func(t *testing.T) {
				t.Parallel()
				img := testFrame(size.X, size.Y, seed)
				addAlpha(img, seed)
				alpha := alphaChunk(img)
				if alpha == nil {
					if !img.Opaque() {
						t.Fatal("transparency is missing")
					}
					return
				}
				e := newVP8Encoder(img, webpQuality)
				file := still(t, e, alpha)
				all := e.planes()
				for i := 3; i < len(img.Pix); i += 4 {
					all = append(all, img.Pix[i])
				}
				compare(t, decode(t, file, "yuva420p", "-skip_loop_filter", "all"), all)
			})
		}
	}
	if alphaChunk(testFrame(20, 20, 1)) != nil {
		t.Error("an opaque image has an alpha chunk")
	}
}

// Skewed counts lead to long codes, which must be limited but still complete.
func TestHuffmanLengths(t *testing.T) {
	counts := make([]int, 40)
	a, b := 1, 1
	for i := range counts {
		counts[i] = a
		a, b = b, a+b
	}
	for _, limit := range []int{7, 15} {
		sum := 0
		for s, n := range huffmanLengths(counts, limit) {
			if n < 1 || n > limit {
				t.Fatalf("symbol %d has a length of %d, over the limit of %d", s, n, limit)
			}
			sum += 1 << uint(limit-n)
		}
		if sum != 1<<uint(limit) {
			t.Errorf("code with limit %d is not complete", limit)
		}
	}
}

func TestWebPLayout(t *testing.T) {
	opaque, transparent := testFrame(41, 40, 1), testFrame(41, 40, 2)
	transparent.Pix[3] = 0
	for _, tt := range []struct {
		frames []*image.RGBA
		flags  byte
		want   string
	}{
		{[]*image.RGBA{opaque, opaque}, 0x02, "VP8X ANIM ANMF(VP8 ) ANMF(VP8 )"},
		{[]*image.RGBA{opaque, transparent}, 0x12, "VP8X ANIM ANMF(VP8 ) ANMF(ALPH VP8 )"},
	} {
		var buf bytes.Buffer
		if err := EncodeWebP(&buf, tt.frames, 8); err != nil {
			t.Fatal(err)
		}
		file := buf.Bytes()
		if string(file[:4]) != "RIFF" || string(file[8:12]) != "WEBP" || int(binary.LittleEndian.Uint32(file[4:])) != len(file)-8 {
			t.Fatalf("bad file header % x", file[:12])
		}

		var walk func(b []byte) string
		walk = func(b []byte) string {
			var names []byte
			for len(b) > 0 {
				name, size := string(b[:4]), int(binary.LittleEndian.Uint32(b[4:]))
				if len(names) > 0 {
					names = append(names, ' ')
				}
				names = append(names, name...)
				data := b[8:][:size]
				switch name {
				case "VP8X":
					if data[0] != tt.flags {
						t.Errorf("flags are %#x, want %#x", data[0], tt.flags)
					}
				case "ANMF":
					if ms := int(data[12]) | int(data[13])<<8; ms != 80 {
						t.Errorf("frame lasts %d ms, want 80", ms)
					}
					names = append(names, "("+walk(data[16:])+")"...)
				}
				b = b[8+size+size%2:]
			}
			return string(names)
		}
		if got := walk(file[12:]); got != tt.want {
			t.Errorf("chunks are %q, want %q", got, tt.want)
		}
	}
}
