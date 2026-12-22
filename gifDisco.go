package main

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/color/palette"
	"image/draw"
	"image/gif"
	"image/png"
	"io"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/egeozcan/gifDisco/imaging"

	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
)

const (
	totalFrames = 30
	frameDelay  = 8
)

// Supported output formats
const (
	FormatGIF  = "gif"
	FormatWebP = "webp"
	FormatMP4  = "mp4"
	FormatPNG  = "png"
)

var (
	inputFile    = flag.String("input", "", "Input image file (default: input.png or stdin)")
	outputFormat = flag.String("format", "gif", "Output format: gif, webp, mp4, or png (sequence)")
	outputName   = flag.String("output", "", "Output filename (without extension)")
	mercyMode    = flag.Bool("mercy", false, "Show mercy on my eyes: gentler colors, no flashing, smoother transitions")
)

func main() {
	flag.Parse()

	// Validate format
	format := *outputFormat
	switch format {
	case FormatGIF, FormatWebP, FormatMP4, FormatPNG:
		// Valid format
	default:
		fmt.Fprintf(os.Stderr, "Invalid format: %s. Use gif, webp, mp4, or png\n", format)
		os.Exit(1)
	}

	// Load input image
	img := loadInputImage()
	bounds := img.Bounds()

	// Convert to RGBA once for faster access
	rgbaOrig := image.NewRGBA(bounds)
	draw.Draw(rgbaOrig, bounds, img, bounds.Min, draw.Src)

	// Process frames concurrently - keep RGBA for quality
	rgbaFrames := make([]*image.RGBA, totalFrames)
	var wg sync.WaitGroup
	wg.Add(totalFrames)

	for i := 0; i < totalFrames; i++ {
		go func(frameNum int) {
			defer wg.Done()
			// Each goroutine gets its own random source for thread safety
			rng := rand.New(rand.NewSource(time.Now().UnixNano() + int64(frameNum)))
			rgbaFrames[frameNum] = processFrameRGBA(frameNum, rgbaOrig, bounds, rng, *mercyMode)
		}(i)
	}

	wg.Wait()
	if !*mercyMode {
		addLightConesToRGBA(rgbaFrames, bounds)
	}

	// Generate output filename
	outputBase := *outputName
	useDefaultName := outputBase == ""
	pipeOutput := outputBase == "-"

	if useDefaultName {
		outputBase = time.Now().Format("20060102150405") + "_disco"
	}

	// Validate: can't pipe PNG sequence
	if pipeOutput && format == FormatPNG {
		fmt.Fprintf(os.Stderr, "Error: cannot pipe PNG sequence to stdout (it's multiple files)\n")
		os.Exit(1)
	}

	// Save in the requested format
	switch format {
	case FormatGIF:
		if pipeOutput {
			saveGIFToWriter(rgbaFrames, os.Stdout)
		} else {
			filename := outputBase + ".gif"
			if useDefaultName {
				filename = findUniqueFilename(filename)
			}
			saveGIF(rgbaFrames, filename)
		}
	case FormatWebP:
		if pipeOutput {
			saveWebPToStdout(rgbaFrames)
		} else {
			filename := outputBase + ".webp"
			if useDefaultName {
				filename = findUniqueFilename(filename)
			}
			saveWebP(rgbaFrames, filename)
		}
	case FormatMP4:
		if pipeOutput {
			saveMP4ToStdout(rgbaFrames)
		} else {
			filename := outputBase + ".mp4"
			if useDefaultName {
				filename = findUniqueFilename(filename)
			}
			saveMP4(rgbaFrames, filename)
		}
	case FormatPNG:
		dir := outputBase
		if useDefaultName {
			dir = findUniqueDir(dir)
		}
		savePNGSequence(rgbaFrames, dir)
	}
}

func loadInputImage() image.Image {
	// Check for piped input first (unless -input flag is specified)
	if *inputFile == "" {
		stat, _ := os.Stdin.Stat()
		if (stat.Mode() & os.ModeCharDevice) == 0 {
			img, _, err := image.Decode(os.Stdin)
			if err != nil {
				panic("Error decoding piped input: " + err.Error())
			}
			return img
		}
	}

	// Determine input filename
	filename := *inputFile
	if filename == "" {
		filename = "input.png"
	}

	file, err := os.Open(filename)
	if err != nil {
		panic("Failed to open input file: " + err.Error())
	}
	defer file.Close()

	img, _, err := image.Decode(file)
	if err != nil {
		panic("Error decoding " + filename + ": " + err.Error())
	}
	return img
}

func processFrameRGBA(frameNum int, orig *image.RGBA, bounds image.Rectangle, rng *rand.Rand, mercy bool) *image.RGBA {
	// Create base image by copying original
	img := image.NewRGBA(bounds)
	copy(img.Pix, orig.Pix)

	// Apply flood fills (in-place for performance)
	numFills := 60
	if mercy {
		numFills = 40 // Fewer fills for gentler effect
	}

	for j := 0; j < numFills; j++ {
		var c color.RGBA
		if mercy {
			// Mercy mode: use gentle, harmonious colors based on frame progression
			c = randomGentleColor(rng, frameNum)
		} else if frameNum%2 == 0 {
			c = randomPastelColor(rng)
		} else {
			c = randomDarkColor(rng)
		}
		x := rng.Intn(bounds.Dx())
		y := rng.Intn(bounds.Dy())
		imaging.SmoothFloodFill(img, x, y, c, 800)
	}

	// Invert colors for first half of frames (skip in mercy mode - this causes flashing!)
	if !mercy && frameNum < totalFrames/2 {
		invertImage(img)
	}

	fmt.Fprintf(os.Stderr, "Processed frame %d\n", frameNum)
	return img
}

// Thread-safe random color functions
func randomPastelColor(rng *rand.Rand) color.RGBA {
	return color.RGBA{
		R: uint8(rng.Intn(128) + 128),
		G: uint8(rng.Intn(128) + 128),
		B: uint8(rng.Intn(128) + 128),
		A: 255,
	}
}

func randomDarkColor(rng *rand.Rand) color.RGBA {
	return color.RGBA{
		R: uint8(rng.Intn(128)),
		G: uint8(rng.Intn(128)),
		B: uint8(rng.Intn(128)),
		A: 255,
	}
}

// randomGentleColor generates soft, eye-friendly colors that shift smoothly based on frame number
func randomGentleColor(rng *rand.Rand, frameNum int) color.RGBA {
	// Use HSL-like approach: rotate hue based on frame, keep saturation low, lightness medium-high
	// This creates a gentle color progression without harsh contrasts

	// Base hue rotates with frame number for smooth transitions
	baseHue := float64(frameNum) / float64(totalFrames) * 360.0
	// Add some randomness but keep it subtle
	hue := math.Mod(baseHue+float64(rng.Intn(60)-30), 360.0)
	if hue < 0 {
		hue += 360
	}

	// Low saturation (0.25-0.45) for soft colors
	saturation := 0.25 + rng.Float64()*0.20
	// High lightness (0.65-0.85) for gentle, not-too-bright colors
	lightness := 0.65 + rng.Float64()*0.20

	r, g, b := hslToRGB(hue, saturation, lightness)
	return color.RGBA{R: r, G: g, B: b, A: 255}
}

// hslToRGB converts HSL values to RGB
func hslToRGB(h, s, l float64) (uint8, uint8, uint8) {
	var r, g, b float64

	if s == 0 {
		r, g, b = l, l, l
	} else {
		var q float64
		if l < 0.5 {
			q = l * (1 + s)
		} else {
			q = l + s - l*s
		}
		p := 2*l - q
		r = hueToRGB(p, q, h/360+1.0/3.0)
		g = hueToRGB(p, q, h/360)
		b = hueToRGB(p, q, h/360-1.0/3.0)
	}

	return uint8(r * 255), uint8(g * 255), uint8(b * 255)
}

func hueToRGB(p, q, t float64) float64 {
	if t < 0 {
		t += 1
	}
	if t > 1 {
		t -= 1
	}
	if t < 1.0/6.0 {
		return p + (q-p)*6*t
	}
	if t < 1.0/2.0 {
		return q
	}
	if t < 2.0/3.0 {
		return p + (q-p)*(2.0/3.0-t)*6
	}
	return p
}

func invertImage(img *image.RGBA) {
	pix := img.Pix
	for i := 0; i < len(pix); i += 4 {
		pix[i] = 255 - pix[i]
		pix[i+1] = 255 - pix[i+1]
		pix[i+2] = 255 - pix[i+2]
	}
}

func addLightConesToRGBA(frames []*image.RGBA, bounds image.Rectangle) {
	height := bounds.Dy()
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))

	// Process light cone groups in parallel
	var wg sync.WaitGroup
	for i := 0; i < len(frames); i += 10 {
		wg.Add(1)
		go func(startIdx int) {
			defer wg.Done()
			localRng := rand.New(rand.NewSource(time.Now().UnixNano() + int64(startIdx)))

			targetY := height
			if height > 90 {
				targetY = height - 10
			}

			startX := localRng.Intn(bounds.Dx() / 2)
			if (startIdx/10)%2 == 0 {
				startX += bounds.Dx() / 2
			}
			endX := localRng.Intn(bounds.Dx())

			for y := 0; y < 10 && startIdx+y < len(frames); y++ {
				if frames[startIdx+y] != nil {
					addLightCone(frames[startIdx+y], startX, 0, endX, targetY, 255)
				}
			}
		}(i)
	}
	wg.Wait()
	_ = rng // silence unused warning
}

func addLightCone(img *image.RGBA, x1, y1, x2, y2 int, maxAlpha uint8) {
	dx := float64(x2 - x1)
	dy := float64(y2 - y1)
	distanceSquared := dx*dx + dy*dy
	if distanceSquared == 0 {
		return
	}

	distance := math.Sqrt(distanceSquared)
	dirX, dirY := dx/distance, dy/distance
	cosTheta := math.Cos(math.Pi / 8)

	bounds := img.Bounds()
	stride := img.Stride
	pix := img.Pix
	maxAlphaF := float64(maxAlpha)

	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			ldx := float64(x - x1)
			ldy := float64(y - y1)
			ldSquared := ldx*ldx + ldy*ldy

			if ldSquared > distanceSquared {
				continue
			}

			ld := math.Sqrt(ldSquared)
			offset := (y-bounds.Min.Y)*stride + (x-bounds.Min.X)*4

			if ld == 0 {
				pix[offset] = 255 - pix[offset]
				pix[offset+1] = 255 - pix[offset+1]
				pix[offset+2] = 255 - pix[offset+2]
				continue
			}

			dot := (ldx*dirX + ldy*dirY) / ld
			if dot >= cosTheta {
				alpha := (1 - (ld / distance)) * maxAlphaF
				if alpha > 0 {
					alphaI := int32(alpha)
					r := int32(pix[offset])
					g := int32(pix[offset+1])
					b := int32(pix[offset+2])

					pix[offset] = uint8(r + ((255-r)*alphaI)/255)
					pix[offset+1] = uint8(g + ((255-g)*alphaI)/255)
					pix[offset+2] = uint8(b + ((255-b)*alphaI)/255)
				}
			}
		}
	}
}

// saveGIF saves frames as an animated GIF with parallel palette conversion
func saveGIF(frames []*image.RGBA, filename string) {
	palettedFrames := make([]*image.Paletted, len(frames))
	delays := make([]int, len(frames))

	// Parallel palette conversion
	var wg sync.WaitGroup
	wg.Add(len(frames))
	for i, frame := range frames {
		go func(idx int, f *image.RGBA) {
			defer wg.Done()
			paletted := image.NewPaletted(f.Bounds(), palette.Plan9)
			draw.Draw(paletted, paletted.Bounds(), f, f.Bounds().Min, draw.Src)
			palettedFrames[idx] = paletted
			delays[idx] = frameDelay
		}(i, frame)
	}
	wg.Wait()

	f, err := os.Create(filename)
	if err != nil {
		panic(err)
	}
	defer f.Close()

	if err := gif.EncodeAll(f, &gif.GIF{
		Image:     palettedFrames,
		Delay:     delays,
		LoopCount: 0,
	}); err != nil {
		panic(err)
	}
	fmt.Fprintf(os.Stderr, "Saved GIF: %s\n", filename)
}

// saveGIFToWriter saves frames as an animated GIF to any io.Writer (e.g., stdout)
func saveGIFToWriter(frames []*image.RGBA, w io.Writer) {
	palettedFrames := make([]*image.Paletted, len(frames))
	delays := make([]int, len(frames))

	// Parallel palette conversion
	var wg sync.WaitGroup
	wg.Add(len(frames))
	for i, frame := range frames {
		go func(idx int, f *image.RGBA) {
			defer wg.Done()
			paletted := image.NewPaletted(f.Bounds(), palette.Plan9)
			draw.Draw(paletted, paletted.Bounds(), f, f.Bounds().Min, draw.Src)
			palettedFrames[idx] = paletted
			delays[idx] = frameDelay
		}(i, frame)
	}
	wg.Wait()

	if err := gif.EncodeAll(w, &gif.GIF{
		Image:     palettedFrames,
		Delay:     delays,
		LoopCount: 0,
	}); err != nil {
		panic(err)
	}
	fmt.Fprintf(os.Stderr, "Wrote GIF to stdout\n")
}

// savePNGSequence saves frames as individual PNG files with parallel encoding
func savePNGSequence(frames []*image.RGBA, baseDir string) {
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		panic("Failed to create output directory: " + err.Error())
	}

	var wg sync.WaitGroup
	wg.Add(len(frames))

	for i, frame := range frames {
		go func(idx int, f *image.RGBA) {
			defer wg.Done()
			filename := filepath.Join(baseDir, fmt.Sprintf("frame_%04d.png", idx))
			file, err := os.Create(filename)
			if err != nil {
				panic("Failed to create frame file: " + err.Error())
			}
			defer file.Close()

			if err := png.Encode(file, f); err != nil {
				panic("Failed to encode frame: " + err.Error())
			}
		}(i, frame)
	}
	wg.Wait()
	fmt.Fprintf(os.Stderr, "Saved PNG sequence: %s/ (%d frames)\n", baseDir, len(frames))
}

// encodePNGsToDir encodes frames to PNG files in parallel and returns when done
func encodePNGsToDir(frames []*image.RGBA, dir string) {
	numWorkers := runtime.NumCPU()
	jobs := make(chan int, len(frames))
	var wg sync.WaitGroup

	// Start workers
	for w := 0; w < numWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				framePath := filepath.Join(dir, fmt.Sprintf("frame_%04d.png", idx))
				f, err := os.Create(framePath)
				if err != nil {
					panic("Failed to create frame file: " + err.Error())
				}
				if err := png.Encode(f, frames[idx]); err != nil {
					f.Close()
					panic("Failed to encode frame: " + err.Error())
				}
				f.Close()
			}
		}()
	}

	// Send jobs
	for i := range frames {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
}

// saveWebP saves frames as an animated WebP using ffmpeg
func saveWebP(frames []*image.RGBA, filename string) {
	if err := checkFFmpeg(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: %v\nFalling back to GIF format\n", err)
		saveGIF(frames, filename[:len(filename)-5]+".gif")
		return
	}

	// Create temp directory for frames
	tempDir, err := os.MkdirTemp("", "gifDisco_")
	if err != nil {
		panic("Failed to create temp directory: " + err.Error())
	}
	defer os.RemoveAll(tempDir)

	// Encode PNGs in parallel
	encodePNGsToDir(frames, tempDir)

	// Calculate framerate from delay (frameDelay is in centiseconds)
	fps := 100.0 / float64(frameDelay)

	// Use ffmpeg to create animated WebP
	cmd := exec.Command("ffmpeg",
		"-y",
		"-framerate", fmt.Sprintf("%.2f", fps),
		"-i", filepath.Join(tempDir, "frame_%04d.png"),
		"-vf", "format=rgba",
		"-loop", "0",
		"-lossless", "0",
		"-quality", "80",
		"-compression_level", "6",
		filename,
	)

	output, err := cmd.CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ffmpeg output: %s\n", output)
		panic("Failed to create WebP: " + err.Error())
	}
	fmt.Fprintf(os.Stderr, "Saved WebP: %s\n", filename)
}

// saveMP4 saves frames as an MP4 video using ffmpeg
func saveMP4(frames []*image.RGBA, filename string) {
	if err := checkFFmpeg(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: %v\nFalling back to GIF format\n", err)
		saveGIF(frames, filename[:len(filename)-4]+".gif")
		return
	}

	if err := encodeMP4(frames, filename); err != nil {
		panic("Failed to create MP4: " + err.Error())
	}
	fmt.Fprintf(os.Stderr, "Saved MP4: %s\n", filename)
}

// encodeMP4 encodes frames as an H.264 MP4 file using ffmpeg
func encodeMP4(frames []*image.RGBA, filename string) error {
	// Create temp directory for frames
	tempDir, err := os.MkdirTemp("", "gifDisco_")
	if err != nil {
		return fmt.Errorf("creating temp directory: %w", err)
	}
	defer os.RemoveAll(tempDir)

	// Encode PNGs in parallel
	encodePNGsToDir(frames, tempDir)

	// Calculate framerate from delay (frameDelay is in centiseconds)
	fps := 100.0 / float64(frameDelay)

	// Use ffmpeg to create MP4 with H.264 codec
	cmd := exec.Command("ffmpeg",
		"-y",
		"-framerate", fmt.Sprintf("%.2f", fps),
		"-i", filepath.Join(tempDir, "frame_%04d.png"),
		// yuv420p requires even dimensions. Round odd ones up by one pixel;
		// nearest-neighbor repeats a row/column instead of blurring the frame.
		// The explicit rgb24 keeps nearest-neighbor out of the chroma conversion.
		"-vf", "scale=ceil(iw/2)*2:ceil(ih/2)*2:flags=neighbor,format=rgb24",
		"-c:v", "libx264",
		"-pix_fmt", "yuv420p",
		"-crf", "18",
		"-preset", "medium",
		"-movflags", "+faststart",
		filename,
	)

	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg: %w\n%s", err, output)
	}
	return nil
}

// saveWebPToStdout saves frames as animated WebP piped to stdout
func saveWebPToStdout(frames []*image.RGBA) {
	if err := checkFFmpeg(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: %v\nFalling back to GIF format\n", err)
		saveGIFToWriter(frames, os.Stdout)
		return
	}

	// Create temp directory for frames
	tempDir, err := os.MkdirTemp("", "gifDisco_")
	if err != nil {
		panic("Failed to create temp directory: " + err.Error())
	}
	defer os.RemoveAll(tempDir)

	// Encode PNGs in parallel
	encodePNGsToDir(frames, tempDir)

	// Calculate framerate from delay (frameDelay is in centiseconds)
	fps := 100.0 / float64(frameDelay)

	// Use ffmpeg to create animated WebP, output to stdout
	cmd := exec.Command("ffmpeg",
		"-y",
		"-framerate", fmt.Sprintf("%.2f", fps),
		"-i", filepath.Join(tempDir, "frame_%04d.png"),
		"-vf", "format=rgba",
		"-loop", "0",
		"-lossless", "0",
		"-quality", "80",
		"-compression_level", "6",
		"-f", "webp",
		"pipe:1",
	)

	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		panic("Failed to create WebP: " + err.Error())
	}
	fmt.Fprintf(os.Stderr, "Wrote WebP to stdout\n")
}

// saveMP4ToStdout saves frames as MP4 piped to stdout
func saveMP4ToStdout(frames []*image.RGBA) {
	if err := checkFFmpeg(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: %v\nFalling back to GIF format\n", err)
		saveGIFToWriter(frames, os.Stdout)
		return
	}

	if err := writeMP4(frames, os.Stdout); err != nil {
		panic("Failed to create MP4: " + err.Error())
	}
	fmt.Fprintf(os.Stderr, "Wrote MP4 to stdout\n")
}

// writeMP4 encodes frames as MP4 to any io.Writer (e.g., stdout).
// The MP4 muxer needs a seekable output, so ffmpeg can't write to a pipe
// directly: encode to a temp file first, then copy it.
func writeMP4(frames []*image.RGBA, w io.Writer) error {
	tempDir, err := os.MkdirTemp("", "gifDisco_")
	if err != nil {
		return fmt.Errorf("creating temp directory: %w", err)
	}
	defer os.RemoveAll(tempDir)

	filename := filepath.Join(tempDir, "disco.mp4")
	if err := encodeMP4(frames, filename); err != nil {
		return err
	}

	f, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer f.Close()

	_, err = io.Copy(w, f)
	return err
}

// checkFFmpeg verifies ffmpeg is installed
func checkFFmpeg() error {
	_, err := exec.LookPath("ffmpeg")
	if err != nil {
		return fmt.Errorf("ffmpeg not found in PATH. Install ffmpeg to use WebP/MP4 output")
	}
	return nil
}

// findUniqueFilename returns a filename that doesn't exist.
// If the file exists, appends _1, _2, etc. before the extension.
func findUniqueFilename(filename string) string {
	if _, err := os.Stat(filename); os.IsNotExist(err) {
		return filename
	}

	ext := filepath.Ext(filename)
	base := filename[:len(filename)-len(ext)]

	for i := 1; ; i++ {
		candidate := fmt.Sprintf("%s_%d%s", base, i, ext)
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
}

// findUniqueDir returns a directory name that doesn't exist.
// If the directory exists, appends _1, _2, etc.
func findUniqueDir(dir string) string {
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return dir
	}

	for i := 1; ; i++ {
		candidate := fmt.Sprintf("%s_%d", dir, i)
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
}
