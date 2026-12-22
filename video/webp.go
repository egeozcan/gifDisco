package video

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
)

const (
	// webpQuality is the VP8 quantizer index, from 0 (best) to 127 (worst).
	// 20 looks about the same as quality 80 does in libwebp.
	webpQuality = 20

	webpMaxSize = 16383

	webpHasAnimation = 1 << 1 // in the VP8X chunk
	webpHasAlpha     = 1 << 4
	webpNoBlend      = 1 << 1 // in an ANMF chunk
)

// EncodeWebP writes the frames to w as an animated WebP that loops forever. All
// frames must have the same size and are shown for delay 100ths of a second.
func EncodeWebP(w io.Writer, frames []*image.RGBA, delay int) error {
	size, err := checkFrames(frames, delay, webpMaxSize)
	if err != nil {
		return err
	}

	chunks := make([][]byte, len(frames))
	alpha := make([]bool, len(frames))
	errs := make([]error, len(frames))
	parallel(len(frames), func(i int) {
		picture, err := newVP8Encoder(frames[i], webpQuality).encode()
		if err != nil {
			errs[i] = err
			return
		}
		header := make([]byte, 16) // position, size, duration, flags
		putU24(header[6:], size.X-1)
		putU24(header[9:], size.Y-1)
		putU24(header[12:], delay*10)
		header[15] = webpNoBlend
		var transparency []byte
		if a := alphaChunk(frames[i]); a != nil {
			alpha[i] = true
			transparency = chunk("ALPH", a)
		}
		chunks[i] = chunk("ANMF", header, transparency, chunk("VP8 ", picture))
	})

	extended := make([]byte, 10) // flags, canvas size
	extended[0] = webpHasAnimation
	total := int64(0)
	for i := range frames {
		if errs[i] != nil {
			return errs[i]
		}
		if alpha[i] {
			extended[0] |= webpHasAlpha
		}
		total += int64(len(chunks[i]))
	}
	putU24(extended[4:], size.X-1)
	putU24(extended[7:], size.Y-1)

	start := append([]byte("WEBP"), chunk("VP8X", extended)...)
	start = append(start, chunk("ANIM", make([]byte, 6))...) // no background, loop forever
	total += int64(len(start))
	if total > math.MaxUint32-1 {
		return errors.New("video: output is too large for a WebP file")
	}
	riff := binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(total))
	if _, err := w.Write(append(riff, start...)); err != nil {
		return err
	}
	for _, c := range chunks {
		if _, err := w.Write(c); err != nil {
			return err
		}
	}
	return nil
}

func putU24(b []byte, v int) { b[0], b[1], b[2] = byte(v), byte(v>>8), byte(v>>16) }

// chunk builds a RIFF chunk out of its contents.
func chunk(name string, contents ...[]byte) []byte {
	b := append([]byte(name), 0, 0, 0, 0)
	for _, c := range contents {
		b = append(b, c...)
	}
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	if len(b)%2 != 0 {
		b = append(b, 0)
	}
	return b
}

// checkFrames validates the input of an encoder and returns the frame size.
func checkFrames(frames []*image.RGBA, delay, maxSize int) (image.Point, error) {
	if len(frames) == 0 {
		return image.Point{}, errors.New("video: no frames")
	}
	if delay <= 0 {
		return image.Point{}, fmt.Errorf("video: invalid frame delay %d", delay)
	}
	size := frames[0].Bounds().Size()
	if size.X < 1 || size.Y < 1 || size.X > maxSize || size.Y > maxSize {
		return size, fmt.Errorf("video: unsupported frame size %dx%d", size.X, size.Y)
	}
	for i, f := range frames {
		if f.Bounds().Size() != size {
			return size, fmt.Errorf("video: frame %d is %v, but frame 0 is %v", i, f.Bounds().Size(), size)
		}
	}
	return size, nil
}
