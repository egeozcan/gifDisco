// Package video encodes animations as MP4 files with H.264 video, without
// any external dependencies.
package video

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"runtime"
	"sync"
)

const (
	timescale  = 100 // delays are in 100ths of a second, like in GIFs
	colorBT709 = 1

	// quality is the H.264 quantization parameter, from 0 (best) to 51 (worst).
	// 24 looks about the same as x264 does at its "visually lossless" CRF 18.
	quality = 24
)

// EncodeMP4 writes the frames to w as an MP4 video. All frames must have the
// same size and are shown for delay 100ths of a second. H.264 needs even
// dimensions, so odd ones are rounded up by repeating the last row or column.
//
// The index comes before the video data, so w doesn't need to be seekable and
// players can start before they have the whole file.
func EncodeMP4(w io.Writer, frames []*image.RGBA, delay int) error {
	if len(frames) == 0 {
		return errors.New("video: no frames")
	}
	if delay <= 0 {
		return fmt.Errorf("video: invalid frame delay %d", delay)
	}
	size := frames[0].Bounds().Size()
	if size.X < 1 || size.Y < 1 || size.X > math.MaxUint16-1 || size.Y > math.MaxUint16-1 {
		return fmt.Errorf("video: unsupported frame size %dx%d", size.X, size.Y)
	}
	for i, f := range frames {
		if f.Bounds().Size() != size {
			return fmt.Errorf("video: frame %d is %v, but frame 0 is %v", i, f.Bounds().Size(), size)
		}
	}

	samples := encodeFrames(frames)
	total, largest := 0, 0
	for _, s := range samples {
		total += len(s) + 4
		if len(s) > largest {
			largest = len(s)
		}
	}
	if int64(total) > math.MaxUint32-1<<20 {
		return errors.New("video: output is too large for an MP4 file")
	}

	width, height := size.X+size.X&1, size.Y+size.Y&1
	level := chooseLevel((width+15)/16, (height+15)/16, delay, largest)
	sps := sequenceParameterSet(width, height, delay, level)
	pps := pictureParameterSet()

	// The index holds the position of the data, which depends on the index size
	fileType := box("ftyp", []byte("isom"), u32(0x200), []byte("isomiso2avc1mp41"))
	index := movie(width, height, delay, sps, pps, samples, 0)
	index = movie(width, height, delay, sps, pps, samples, uint32(len(fileType)+len(index)+8))

	for _, b := range [][]byte{fileType, index, u32(uint32(total + 8)), []byte("mdat")} {
		if _, err := w.Write(b); err != nil {
			return err
		}
	}
	for _, s := range samples {
		if _, err := w.Write(u32(uint32(len(s)))); err != nil {
			return err
		}
		if _, err := w.Write(s); err != nil {
			return err
		}
	}
	return nil
}

// encodeFrames encodes the frames in parallel.
func encodeFrames(frames []*image.RGBA) [][]byte {
	samples := make([][]byte, len(frames))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for i := 0; i < runtime.GOMAXPROCS(0); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				// Consecutive IDR pictures must have different IDs
				samples[idx] = newFrameEncoder(frames[idx], quality).encode(uint32(idx & 1))
			}
		}()
	}
	for i := range frames {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return samples
}

func u16(v uint16) []byte { return binary.BigEndian.AppendUint16(nil, v) }
func u32(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }

// box builds an MP4 box out of its contents.
func box(name string, contents ...[]byte) []byte {
	b := append(u32(0), name...)
	for _, c := range contents {
		b = append(b, c...)
	}
	binary.BigEndian.PutUint32(b, uint32(len(b)))
	return b
}

// movie builds the index of the file. dataOffset is the file position of the
// first sample.
func movie(width, height, delay int, sps, pps []byte, samples [][]byte, dataOffset uint32) []byte {
	duration := u32(uint32(delay * len(samples)))
	zeros := func(n int) []byte { return make([]byte, n) }
	matrix := make([]byte, 36) // identity
	binary.BigEndian.PutUint32(matrix[0:], 1<<16)
	binary.BigEndian.PutUint32(matrix[16:], 1<<16)
	binary.BigEndian.PutUint32(matrix[32:], 1<<30)

	sampleSizes := make([]byte, 0, 4*len(samples))
	for _, s := range samples {
		sampleSizes = binary.BigEndian.AppendUint32(sampleSizes, uint32(len(s)+4))
	}
	count := u32(uint32(len(samples)))

	config := box("avcC",
		[]byte{1, sps[1], sps[2], sps[3], 0xFF}, // version, profile, 4-byte sample lengths
		[]byte{0xE1}, u16(uint16(len(sps))), sps,
		[]byte{1}, u16(uint16(len(pps))), pps)
	color := box("colr", []byte("nclx"), u16(colorBT709), u16(colorBT709), u16(colorBT709), []byte{0})
	sampleEntry := box("avc1",
		zeros(6), u16(1), // data reference
		zeros(16), u16(uint16(width)), u16(uint16(height)),
		u32(72<<16), u32(72<<16), zeros(4), // resolution
		u16(1), zeros(32), // frames per sample, compressor name
		u16(24), u16(0xFFFF), // depth, no color table
		config, color)

	sampleTable := box("stbl",
		box("stsd", u32(0), u32(1), sampleEntry),
		box("stts", u32(0), u32(1), count, u32(uint32(delay))),
		box("stsc", u32(0), u32(1), u32(1), count, u32(1)), // everything in one chunk
		box("stsz", u32(0), u32(0), count, sampleSizes),
		box("stco", u32(0), u32(1), u32(dataOffset)))

	media := box("mdia",
		box("mdhd", zeros(12), u32(timescale), duration, u16(0x55C4), zeros(2)), // language: undetermined
		box("hdlr", zeros(8), []byte("vide"), zeros(12), []byte("VideoHandler\x00")),
		box("minf",
			box("vmhd", u32(1), zeros(8)),
			box("dinf", box("dref", u32(0), u32(1), box("url ", u32(1)))), // data is in this file
			sampleTable))

	return box("moov",
		box("mvhd", zeros(12), u32(timescale), duration,
			u32(1<<16), u16(1<<8), zeros(10), // normal speed, full volume
			matrix, zeros(24), u32(2)), // next track ID
		box("trak",
			box("tkhd", u32(3), zeros(8), u32(1), zeros(4), duration, // enabled, track ID
				zeros(16), matrix, u32(uint32(width)<<16), u32(uint32(height)<<16)),
			media))
}
