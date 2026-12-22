package video

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// decode runs ffmpeg as an independent decoder and returns raw frames.
func decode(t *testing.T, video []byte, pixFmt string, inputArgs ...string) []byte {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is needed to verify the video")
	}
	filename := filepath.Join(t.TempDir(), "video") // ffmpeg detects the format
	if err := os.WriteFile(filename, video, 0644); err != nil {
		t.Fatal(err)
	}
	args := append([]string{"-v", "error", "-err_detect", "explode"}, inputArgs...)
	args = append(args, "-i", filename, "-f", "rawvideo", "-pix_fmt", pixFmt, "pipe:1")
	cmd := exec.Command("ffmpeg", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil || stderr.Len() > 0 {
		t.Fatalf("decoding video: %v\n%s", err, stderr.String())
	}
	return out
}

// testFrame draws noise, gradients and flat areas, to exercise every
// prediction mode and all sizes of coefficients.
func testFrame(w, h int, seed int64) *image.RGBA {
	rng := rand.New(rand.NewSource(seed))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	const cell = 24
	for cy := 0; cy < h; cy += cell {
		for cx := 0; cx < w; cx += cell {
			kind := rng.Intn(5)
			amplitude := 1 << uint(rng.Intn(9))
			var base, dx, dy [3]int
			for c := range base {
				base[c], dx[c], dy[c] = rng.Intn(256), rng.Intn(17)-8, rng.Intn(17)-8
			}
			for y := cy; y < cy+cell && y < h; y++ {
				for x := cx; x < cx+cell && x < w; x++ {
					p := img.Pix[img.PixOffset(x, y):]
					for c := range base {
						v := base[c]
						switch kind {
						case 1: // gradient
							v += dx[c]*(x-cx) + dy[c]*(y-cy)
						case 2: // noise
							v += rng.Intn(amplitude) - amplitude/2
						case 3: // hard diagonal edges
							if dx[c]*(x-cx) > dy[c]*(y-cy) {
								v = 255 - v
							}
						case 4: // black and white noise, for the largest coefficients
							v = 255 * rng.Intn(2)
						}
						p[c] = clip(int32(v))
					}
					p[3] = 255
				}
			}
		}
	}
	return img
}

func TestDecodesToReconstruction(t *testing.T) {
	sizes := []image.Point{{1, 1}, {2, 2}, {15, 17}, {16, 16}, {33, 47}, {309, 376}, {640, 360}}
	for _, size := range sizes {
		size := size
		t.Run(fmt.Sprintf("%dx%d", size.X, size.Y), func(t *testing.T) {
			t.Parallel()
			var frames []*image.RGBA
			var want []byte
			w, h := size.X+size.X&1, size.Y+size.Y&1
			for i := 0; i < 5; i++ {
				img := testFrame(size.X, size.Y, int64(i))
				frames = append(frames, img)
				e := newFrameEncoder(img, quality)
				e.encode(0)
				for c, p := range e.rec {
					pw, ph := w, h
					if c > 0 {
						pw, ph = w/2, h/2
					}
					for y := 0; y < ph; y++ {
						want = append(want, p.pix[y*p.stride:][:pw]...)
					}
				}
			}

			var buf bytes.Buffer
			if err := EncodeMP4(&buf, frames, 8); err != nil {
				t.Fatal(err)
			}
			got := decode(t, buf.Bytes(), "yuv420p", "-skip_loop_filter", "all")
			if !bytes.Equal(got, want) {
				t.Fatalf("decoded video differs from the encoder's reconstruction (%d and %d bytes)", len(got), len(want))
			}
		})
	}
}

// Every quantizer has its own scaling factors, so check them all.
func TestAllQuantizers(t *testing.T) {
	img := testFrame(160, 160, 1)
	const delay = 4 // ffmpeg assumes 25 fps for raw streams
	for qp := 12; qp <= 51; qp++ {
		qp := qp
		t.Run(fmt.Sprint(qp), func(t *testing.T) {
			t.Parallel()
			e := newFrameEncoder(img, qp)
			sample := e.encode(0)
			var stream []byte
			for _, nal := range [][]byte{sequenceParameterSet(160, 160, delay, 40), pictureParameterSet(), sample} {
				stream = append(append(stream, 0, 0, 0, 1), nal...)
			}
			var want []byte
			for _, p := range e.rec {
				want = append(want, p.pix...)
			}
			got := decode(t, stream, "yuv420p", "-skip_loop_filter", "all", "-f", "h264")
			if !bytes.Equal(got, want) {
				i := 0
				for i < len(got) && i < len(want) && got[i] == want[i] {
					i++
				}
				t.Fatalf("decoded video differs from the encoder's reconstruction at %d (%d and %d bytes)", i, len(got), len(want))
			}
		})
	}
}

func TestCodesArePrefixFree(t *testing.T) {
	check := func(name string, lens, bits []uint8) {
		t.Helper()
		if len(lens) != len(bits) {
			t.Errorf("%s: %d lengths but %d codes", name, len(lens), len(bits))
			return
		}
		for i := range lens {
			if lens[i] == 0 {
				continue
			}
			if int(bits[i]) >= 1<<lens[i] {
				t.Errorf("%s: code %d does not fit its length", name, i)
			}
			for j := range lens {
				if i != j && lens[j] >= lens[i] && bits[j]>>(lens[j]-lens[i]) == bits[i] {
					t.Errorf("%s: code %d is a prefix of code %d", name, i, j)
				}
			}
		}
	}
	for i := range coeffTokenLen {
		check(fmt.Sprintf("coeff_token %d", i), coeffTokenLen[i][:], coeffTokenBits[i][:])
	}
	check("chroma DC coeff_token", chromaDCTokenLen[:], chromaDCTokenBits[:])
	for i := range totalZerosLen {
		check(fmt.Sprintf("total_zeros %d", i), totalZerosLen[i], totalZerosBits[i])
	}
	for i := range chromaDCTotalZerosLen {
		check(fmt.Sprintf("chroma DC total_zeros %d", i), chromaDCTotalZerosLen[i], chromaDCTotalZerosBits[i])
	}
	for i := range runBeforeLen {
		check(fmt.Sprintf("run_before %d", i), runBeforeLen[i], runBeforeBits[i])
	}
}

func TestEmulationPrevention(t *testing.T) {
	var w bitWriter
	for _, b := range []uint32{0, 0, 0, 0, 0, 1, 0, 0, 4} {
		w.put(b, 8)
	}
	want := []byte{0x65, 0, 0, 3, 0, 0, 3, 0, 1, 0, 0, 4, 0x80}
	if got := w.nal(0x65); !bytes.Equal(got, want) {
		t.Errorf("got % x, want % x", got, want)
	}
}

// The index must point at the samples, whose lengths must fill the file exactly.
func TestFileLayout(t *testing.T) {
	var buf bytes.Buffer
	if err := EncodeMP4(&buf, []*image.RGBA{testFrame(40, 40, 1), testFrame(40, 40, 2)}, 8); err != nil {
		t.Fatal(err)
	}
	file := buf.Bytes()

	var names []string
	for off := 0; off < len(file); {
		names = append(names, string(file[off+4:off+8]))
		off += int(binary.BigEndian.Uint32(file[off:]))
		if off > len(file) {
			t.Fatal("box extends beyond the file")
		}
	}
	if got := fmt.Sprint(names); got != "[ftyp moov mdat]" {
		t.Fatalf("unexpected boxes: %s", got)
	}

	field := func(name string, offset int) int {
		i := bytes.Index(file, []byte(name)) + 4 + offset
		return int(binary.BigEndian.Uint32(file[i:]))
	}
	pos := field("stco", 8)
	for i := 0; i < 2; i++ {
		size := field("stsz", 12+4*i)
		if nal := int(binary.BigEndian.Uint32(file[pos:])); nal != size-4 {
			t.Fatalf("sample %d has a length of %d, but the index says %d", i, nal, size-4)
		}
		if file[pos+4] != idrSliceHeader {
			t.Fatalf("sample %d does not start with an IDR slice", i)
		}
		pos += size
	}
	if pos != len(file) {
		t.Fatalf("samples end at %d, but the file at %d", pos, len(file))
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestErrors(t *testing.T) {
	encoders := map[string]func(io.Writer, []*image.RGBA, int) error{"MP4": EncodeMP4, "WebP": EncodeWebP}
	frame := func(w, h int) *image.RGBA { return image.NewRGBA(image.Rect(0, 0, w, h)) }
	tests := []struct {
		name   string
		frames []*image.RGBA
		delay  int
	}{
		{"no frames", nil, 8},
		{"no delay", []*image.RGBA{frame(4, 4)}, 0},
		{"empty frame", []*image.RGBA{frame(0, 4)}, 8},
		{"huge frame", []*image.RGBA{frame(65535, 1)}, 8},
		{"size change", []*image.RGBA{frame(4, 4), frame(4, 6)}, 8},
	}
	for format, encode := range encoders {
		for _, tt := range tests {
			if err := encode(&bytes.Buffer{}, tt.frames, tt.delay); err == nil {
				t.Errorf("%s: %s: expected an error", format, tt.name)
			}
		}
		want := errors.New("disk full")
		if err := encode(failingWriter{want}, []*image.RGBA{frame(4, 4)}, 8); err != want {
			t.Errorf("%s: got %v, want the writer's error", format, err)
		}
	}
}

func BenchmarkMP4Frame(b *testing.B) {
	img := testFrame(640, 360, 1)
	b.SetBytes(640 * 360)
	for i := 0; i < b.N; i++ {
		newFrameEncoder(img, quality).encode(0)
	}
}

func BenchmarkWebPFrame(b *testing.B) {
	img := testFrame(640, 360, 1)
	b.SetBytes(640 * 360)
	for i := 0; i < b.N; i++ {
		if _, err := newVP8Encoder(img, webpQuality).encode(); err != nil {
			b.Fatal(err)
		}
	}
}
