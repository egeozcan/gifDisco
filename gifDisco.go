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
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/egeozcan/gifDisco/colorutils"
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
)

func main() {
	flag.Parse()
	rand.Seed(time.Now().UnixNano())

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

	// Process frames concurrently - keep RGBA for quality
	rgbaFrames := make([]*image.RGBA, totalFrames)
	var wg sync.WaitGroup
	wg.Add(totalFrames)

	for i := 0; i < totalFrames; i++ {
		go func(frameNum int) {
			defer wg.Done()
			rgbaFrames[frameNum] = processFrameRGBA(frameNum, img, bounds)
		}(i)
	}

	wg.Wait()
	addLightConesToRGBA(rgbaFrames, bounds)

	// Generate output filename
	outputBase := *outputName
	useDefaultName := outputBase == ""
	if useDefaultName {
		outputBase = time.Now().Format("20060102150405") + "_disco"
	}

	// Save in the requested format
	switch format {
	case FormatGIF:
		filename := outputBase + ".gif"
		if useDefaultName {
			filename = findUniqueFilename(filename)
		}
		saveGIF(rgbaFrames, filename)
	case FormatWebP:
		filename := outputBase + ".webp"
		if useDefaultName {
			filename = findUniqueFilename(filename)
		}
		saveWebP(rgbaFrames, filename)
	case FormatMP4:
		filename := outputBase + ".mp4"
		if useDefaultName {
			filename = findUniqueFilename(filename)
		}
		saveMP4(rgbaFrames, filename)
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

func processFrameRGBA(frameNum int, orig image.Image, bounds image.Rectangle) *image.RGBA {
	// Create base image
	img := image.NewRGBA(bounds)
	draw.Draw(img, bounds, orig, bounds.Min, draw.Src)

	// Apply 60 flood fills
	for j := 0; j < 60; j++ {
		var c color.RGBA
		if frameNum%2 == 0 {
			c = colorutils.RandomPastelColor()
		} else {
			c = colorutils.RandomDarkColor()
		}
		x := rand.Intn(bounds.Dx())
		y := rand.Intn(bounds.Dy())
		filled := imaging.SmoothFloodFill(img, x, y, c, 800)
		draw.Draw(img, bounds, filled, image.Point{}, draw.Over)
	}

	// Invert colors for first half of frames
	if frameNum < totalFrames/2 {
		invertImage(img)
	}

	fmt.Printf("Processed frame %d\n", frameNum)
	return img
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
	for i := 0; i < len(frames); i += 10 {
		targetY := height
		if height > 90 {
			targetY = height - 10
		}

		startX := rand.Intn(bounds.Dx() / 2)
		if (i/10)%2 == 0 {
			startX += bounds.Dx() / 2
		}
		endX := rand.Intn(bounds.Dx())

		for y := 0; y < 10 && i+y < len(frames); y++ {
			if frames[i+y] != nil {
				addLightCone(frames[i+y], startX, 0, endX, targetY, 255)
			}
		}
	}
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

	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			ldx := float64(x - x1)
			ldy := float64(y - y1)
			ldSquared := ldx*ldx + ldy*ldy

			if ldSquared > distanceSquared {
				continue
			}

			ld := math.Sqrt(ldSquared)
			if ld == 0 {
				offset := (y-bounds.Min.Y)*stride + (x-bounds.Min.X)*4
				pix[offset] = 255 - pix[offset]
				pix[offset+1] = 255 - pix[offset+1]
				pix[offset+2] = 255 - pix[offset+2]
				continue
			}

			dot := (ldx*dirX + ldy*dirY) / ld
			if dot >= cosTheta {
				alpha := uint8((1 - (ld / distance)) * float64(maxAlpha))
				if alpha > 0 {
					offset := (y-bounds.Min.Y)*stride + (x-bounds.Min.X)*4
					r := pix[offset]
					g := pix[offset+1]
					b := pix[offset+2]

					pix[offset] = uint8(float64(r) + (float64(255-r)*float64(alpha))/255)
					pix[offset+1] = uint8(float64(g) + (float64(255-g)*float64(alpha))/255)
					pix[offset+2] = uint8(float64(b) + (float64(255-b)*float64(alpha))/255)
				}
			}
		}
	}
}

// saveGIF saves frames as an animated GIF (original behavior)
func saveGIF(frames []*image.RGBA, filename string) {
	palettedFrames := make([]*image.Paletted, len(frames))
	delays := make([]int, len(frames))

	for i, frame := range frames {
		paletted := image.NewPaletted(frame.Bounds(), palette.Plan9)
		draw.Draw(paletted, paletted.Bounds(), frame, frame.Bounds().Min, draw.Src)
		palettedFrames[i] = paletted
		delays[i] = frameDelay
	}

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
	fmt.Printf("Saved GIF: %s\n", filename)
}

// savePNGSequence saves frames as individual PNG files
func savePNGSequence(frames []*image.RGBA, baseDir string) {
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		panic("Failed to create output directory: " + err.Error())
	}

	for i, frame := range frames {
		filename := filepath.Join(baseDir, fmt.Sprintf("frame_%04d.png", i))
		f, err := os.Create(filename)
		if err != nil {
			panic("Failed to create frame file: " + err.Error())
		}

		if err := png.Encode(f, frame); err != nil {
			f.Close()
			panic("Failed to encode frame: " + err.Error())
		}
		f.Close()
	}
	fmt.Printf("Saved PNG sequence: %s/ (%d frames)\n", baseDir, len(frames))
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

	// Save frames as PNG
	for i, frame := range frames {
		framePath := filepath.Join(tempDir, fmt.Sprintf("frame_%04d.png", i))
		f, err := os.Create(framePath)
		if err != nil {
			panic("Failed to create frame file: " + err.Error())
		}
		if err := png.Encode(f, frame); err != nil {
			f.Close()
			panic("Failed to encode frame: " + err.Error())
		}
		f.Close()
	}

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
	fmt.Printf("Saved WebP: %s\n", filename)
}

// saveMP4 saves frames as an MP4 video using ffmpeg
func saveMP4(frames []*image.RGBA, filename string) {
	if err := checkFFmpeg(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: %v\nFalling back to GIF format\n", err)
		saveGIF(frames, filename[:len(filename)-4]+".gif")
		return
	}

	// Create temp directory for frames
	tempDir, err := os.MkdirTemp("", "gifDisco_")
	if err != nil {
		panic("Failed to create temp directory: " + err.Error())
	}
	defer os.RemoveAll(tempDir)

	// Save frames as PNG
	for i, frame := range frames {
		framePath := filepath.Join(tempDir, fmt.Sprintf("frame_%04d.png", i))
		f, err := os.Create(framePath)
		if err != nil {
			panic("Failed to create frame file: " + err.Error())
		}
		if err := png.Encode(f, frame); err != nil {
			f.Close()
			panic("Failed to encode frame: " + err.Error())
		}
		f.Close()
	}

	// Calculate framerate from delay (frameDelay is in centiseconds)
	fps := 100.0 / float64(frameDelay)

	// Use ffmpeg to create MP4 with H.264 codec
	cmd := exec.Command("ffmpeg",
		"-y",
		"-framerate", fmt.Sprintf("%.2f", fps),
		"-i", filepath.Join(tempDir, "frame_%04d.png"),
		"-c:v", "libx264",
		"-pix_fmt", "yuv420p",
		"-crf", "18",
		"-preset", "slow",
		"-movflags", "+faststart",
		filename,
	)

	output, err := cmd.CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ffmpeg output: %s\n", output)
		panic("Failed to create MP4: " + err.Error())
	}
	fmt.Printf("Saved MP4: %s\n", filename)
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
