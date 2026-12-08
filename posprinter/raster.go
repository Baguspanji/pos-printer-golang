package posprinter

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
)

// maxRasterHeight bounds a single print job (dots). Receipts are a few
// thousand dots tall at most; anything beyond this is rejected instead of
// being fed to the printer.
const maxRasterHeight = 20000

// maxRasterWidth bounds a single print job (dots). 576 = 80mm @ 203dpi.
const maxRasterWidth = 576

// Printable head widths at 203 dpi (dots).
const (
	headWidth80mm = 576 // 72mm printable
	headWidth58mm = 384 // 48mm printable
)

// paperSizeToHeadWidth maps the client's paper_size ("80mm"/"58mm") to the
// printable width in dots. Unknown/empty values default to 80mm.
func paperSizeToHeadWidth(paperSize string) int {
	if paperSize == "58mm" {
		return headWidth58mm
	}
	return headWidth80mm
}

// decodeImageToGray decodes PNG or JPEG bytes into an 8-bit grayscale image.
// Colour screenshots are reduced to luminance; the caller thresholds.
// The source may be wider than the printable head (e.g. a scale-2 capture);
// width validation happens after downscaling in ImageToRasterESCPos.
func decodeImageToGray(data []byte) (*image.Gray, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("empty image (%dx%d)", w, h)
	}
	if h > maxRasterHeight*4 {
		return nil, fmt.Errorf("image height %d exceeds max %d dots", h, maxRasterHeight*4)
	}

	gray := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			gray.Set(x, y, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return gray, nil
}

// downscaleToWidth resizes src to targetWidth dots using box averaging
// (each output pixel is the mean of its source block). Height scales by the
// same factor so glyphs keep their aspect ratio. When src is already at or
// below the target width it is returned unchanged.
//
// Box averaging before thresholding is what makes small anti-aliased text
// survive: a 2x capture's soft gray edges average into solid dark cores
// instead of being sliced away by a hard luminance cutoff.
func downscaleToWidth(src *image.Gray, targetWidth int) *image.Gray {
	if src == nil || targetWidth <= 0 {
		return src
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= targetWidth {
		return src
	}

	scale := float64(sw) / float64(targetWidth)
	th := int(float64(sh)/scale + 0.5)
	if th < 1 {
		th = 1
	}
	if th > maxRasterHeight {
		th = maxRasterHeight
	}

	dst := image.NewGray(image.Rect(0, 0, targetWidth, th))
	for dy := 0; dy < th; dy++ {
		y0 := int(float64(dy) * scale)
		y1 := int(float64(dy+1) * scale)
		if y1 <= y0 {
			y1 = y0 + 1
		}
		if y1 > sh {
			y1 = sh
		}
		for dx := 0; dx < targetWidth; dx++ {
			x0 := int(float64(dx) * scale)
			x1 := int(float64(dx+1) * scale)
			if x1 <= x0 {
				x1 = x0 + 1
			}
			if x1 > sw {
				x1 = sw
			}
			sum := 0
			n := 0
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					sum += int(src.GrayAt(xx, yy).Y)
					n++
				}
			}
			if n == 0 {
				n = 1
			}
			dst.SetGray(dx, dy, grayOf(sum/n))
		}
	}
	return dst
}

func grayOf(v int) color.Gray {
	if v < 0 {
		v = 0
	}
	if v > 255 {
		v = 255
	}
	return color.Gray{Y: uint8(v)}
}

// EncodeRasterESCPos converts a grayscale image into ESC/POS bit-image
// commands (ESC * m nL nH d...), m=33 (24-dot triple-density).
//
// GS v 0 is deliberately NOT used: many generic USB thermal heads (and the
// CUPS drivers paired with them) silently ignore GS v 0 and print its
// payload bytes as text — exactly the garbage seen on the Xprinter. ESC *
// bit-image is the near-universally supported raster mode on ESC/POS
// firmware.
//
// m=33 (single-pass triple density) is retained on purpose. An m=32
// (double-density) experiment was tried on the Xprinter XP-58 and reverted:
// double-density makes this firmware fire each dot row in two passes, and
// the second pass is not synchronised with the first — output starts small
// and grows overlapped/thicker toward the bottom of the sheet within a
// single job, which is purely a function of vertical position, not of the
// image data. m=33 single-pass produced clean receipts on the same head.
// Heights are padded to a multiple of 24 with white rows; each band carries
// 3 bytes per column (top/middle/bottom thirds).
//
// Band advance is made deterministic with the canonical ESC/POS column
// bit-image recipe (as used by python-escpos bitImageColumn): ESC 3 16
// sets the line spacing to exactly one 24-dot band height, each band is
// terminated by LF (0x0A — an unconditional feed), and ESC 2 restores the
// default spacing afterwards. The previous CR (0x0D) terminator fed paper
// by the *default* line spacing (CR only feeds at all when the firmware's
// auto-feed flag is on), so every band advanced by a spacing the image
// never asked for: bands overlapped or gap-shifted by a few dots, which
// prints as horizontal streaks through glyphs, ghost copies of strokes,
// and torn lines wherever a band boundary happened to cut a text line.
// Because the boundary phase drifts a few dots per band relative to the
// text lines, whole sections whose lines fall inside a band printed
// clean while sections the boundary cut through (typically the dense
// item rows in the middle of the receipt) looked broken.
//
// The image is binarised with the caller's threshold (pixels darker than
// the threshold print; see ImageToRasterESCPos for the automatic Otsu cut
// used when threshold is 0), then passed through repairDashedStrokes,
// which reconnects strokes the 1-bit cut broke (see its doc comment).
// Bits are MSB-first within each byte; a set bit prints a dot.
//
// density selects ESC 7 + DC2 # head-heating parameters (see
// print_density.go, which also scales the threshold for the bitmap).
// DensityNormal emits no command; the other presets are emitted right after
// ESC @, which resets the head parameters at the start of every job.
func EncodeRasterESCPos(img *image.Gray, threshold uint8, density PrintDensity) ([]byte, error) {
	if img == nil {
		return nil, fmt.Errorf("nil image")
	}
	b := img.Bounds()
	width := b.Dx()
	height := b.Dy()
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("empty image (%dx%d)", width, height)
	}
	if width > maxRasterWidth {
		return nil, fmt.Errorf("image width %d exceeds max %d dots", width, maxRasterWidth)
	}
	if height > maxRasterHeight {
		return nil, fmt.Errorf("image height %d exceeds max %d dots", height, maxRasterHeight)
	}

	binary := repairDashedStrokes(binarize(img, threshold), width, height)

	isBlack := func(x, y int) bool {
		if x >= width || y >= height {
			return false // padding rows/columns are white
		}
		return binary[y*width+x]
	}

	var out []byte

	// ESC @ — initialise printer.
	out = append(out, escByte, '@')

	// ESC 7 n1 n2 n3 — reduce head heating when a lighter print is
	// requested (dot-gain compensation, see print_density.go). Nothing is
	// emitted for the default density.
	out = append(out, density.escposCommand()...)

	// ESC 3 16 — line spacing := 16/180" = height of one 24-dot
	// triple-density band, so the LF after each band advances the paper
	// by exactly one band (see the doc comment above).
	out = append(out, escByte, '3', 16)

	const bandHeight = 24
	const bandMode = 33 // ESC * m: 24-dot triple-density bit image

	for bandTop := 0; bandTop < height; bandTop += bandHeight {
		// ESC * m nL nH — n = number of columns.
		out = append(out, escByte, '*', bandMode, byte(width&0xFF), byte((width>>8)&0xFF))

		for x := 0; x < width; x++ {
			// 3 bytes per column: rows bandTop..+7, +8..+15, +16..+23.
			for third := 0; third < 3; third++ {
				var bits byte
				for bit := 0; bit < 8; bit++ {
					if isBlack(x, bandTop+third*8+bit) {
						bits |= 1 << (7 - uint(bit))
					}
				}
				out = append(out, bits)
			}
		}

		// LF — print the band and advance one band height (line spacing
		// was set to exactly that above). LF, not CR: CR's feed action
		// depends on the firmware auto-feed flag.
		out = append(out, 0x0A)
	}

	// ESC 2 — restore the default line spacing.
	out = append(out, escByte, '2')

	// ESC d 3 — feed a few lines so the last band clears the cutter.
	out = append(out, escByte, 'd', 3)
	// ESC i — full cut.
	out = append(out, escByte, 'i')

	return out, nil
}

// binarize thresholds img into a row-major bool slice (width*height):
// pixels darker than threshold are black (true).
func binarize(img *image.Gray, threshold uint8) []bool {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := make([]bool, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			out[y*w+x] = img.GrayAt(b.Min.X+x, b.Min.Y+y).Y < threshold
		}
	}
	return out
}

// Repair limits for repairDashedStrokes.
const (
	// maxBridgeGap is the longest vertical white run (dots) flanked by
	// black on both sides that gets filled. 2 dots reconnects a stroke
	// broken across a band boundary without bridging the much taller
	// white runs inside glyph counters or between text lines.
	maxBridgeGap = 2
	// A row is treated as a separator (rule) when at least 40% of it is
	// black in runs averaging [separatorMinMeanRun] dots or longer.
	// Text rows fail the run test: their black runs are individual
	// glyph strokes (roughly 2-4 dots wide), however dense the line is.
	separatorMinCoverage = 0.40
	separatorMinMeanRun  = 6.0
)

// repairDashedStrokes reconnects strokes that the hard 1-bit threshold
// (and the 2x-capture box-average downscale before it) broke into dashes.
// Two snapshot-based repairs are applied — every decision reads the input
// bitmap, never partially repaired output, so repairs cannot creep:
//
//  1. Vertical bridging: a white run of at most maxBridgeGap dots in a
//     column, flanked by black above and below, is filled. This is the
//     break seen where a glyph crosses a 24-dot band boundary or where a
//     horizontal stroke loses a row to anti-aliasing. Horizontal bridging
//     is deliberately NOT done: inter-letter gaps are themselves only
//     1-2 dots wide, so filling them would weld glyphs together.
//  2. Separator completion: a row classified as a separator (see the
//     constants above) has every gap between its first and last black
//     dot filled, turning a dashed rule into a solid line of any dash
//     period. Text rows never classify as separators and are untouched.
//     Completion additionally requires a classified neighbour row: real
//     rules are 3 dots tall, while a lone classified row is a text row
//     whose crossbars passed the test by chance.
func repairDashedStrokes(src []bool, width, height int) []bool {
	if width <= 0 || height <= 0 || len(src) < width*height {
		return src
	}
	out := make([]bool, len(src))
	copy(out, src)

	// 1. Vertical bridging of white runs up to maxBridgeGap dots.
	for x := 0; x < width; x++ {
		y := 0
		for y < height {
			if src[y*width+x] {
				y++
				continue
			}
			start := y
			for y < height && !src[y*width+x] {
				y++
			}
			// y is now the first black below the run (or height).
			if start > 0 && y < height && y-start <= maxBridgeGap {
				for yy := start; yy < y; yy++ {
					out[yy*width+x] = true
				}
			}
		}
	}

	// 2. Separator-row completion. Classification is two-pass: a row is
	// only completed when a neighbouring row is also classified as a
	// separator. Real rules are 3 dots tall, so their rows always come in
	// runs; a single classified row is a text row whose glyph crossbars
	// happened to pass the coverage/run test (seen at 24px body font,
	// where it drew a spurious line through "Metode Pembayaran:").
	sepRows := make([]bool, height)
	for y := 0; y < height; y++ {
		black, runs := 0, 0
		inRun := false
		for x := 0; x < width; x++ {
			if src[y*width+x] {
				black++
				if !inRun {
					runs++
					inRun = true
				}
			} else {
				inRun = false
			}
		}
		if black == 0 || runs == 0 {
			continue
		}
		coverage := float64(black) / float64(width)
		meanRun := float64(black) / float64(runs)
		sepRows[y] = coverage >= separatorMinCoverage && meanRun >= separatorMinMeanRun
	}
	for y := 0; y < height; y++ {
		if !sepRows[y] {
			continue
		}
		if (y == 0 || !sepRows[y-1]) && (y == height-1 || !sepRows[y+1]) {
			continue // isolated row: text, not a rule
		}
		first, last := -1, -1
		for x := 0; x < width; x++ {
			if src[y*width+x] {
				if first < 0 {
					first = x
				}
				last = x
			}
		}
		for x := first; x <= last; x++ {
			out[y*width+x] = true
		}
	}

	return out
}

// defaultThreshold is only a fallback when an image is degenerate (single
// tone). Normal images use the per-image Otsu cutoff instead — see
// otsuThreshold.
const defaultThreshold = 200

// otsuThreshold computes a luminance cutoff for one image using Otsu's
// method (maximise between-class variance over the 256-bin histogram), then
// clamps the result into [140, 220] so a pathological histogram can neither
// slice glyph cores away nor flood the paper. A fixed cutoff was the direct
// cause of broken/thin strokes that repeated identically on every reprint:
// anti-aliased edge pixels from a 2x capture happen to sit near the cutoff.
func otsuThreshold(img *image.Gray) uint8 {
	if img == nil {
		return defaultThreshold
	}

	var hist [256]int
	total := 0
	sum := 0.0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			v := int(img.GrayAt(x, y).Y)
			hist[v]++
			total++
			sum += float64(v)
		}
	}
	if total == 0 {
		return defaultThreshold
	}

	bestVar := -1.0
	bestT := defaultThreshold
	w0 := 0
	sum0 := 0.0
	for t := 0; t < 256; t++ {
		w0 += hist[t]
		if w0 == 0 {
			continue
		}
		w1 := total - w0
		if w1 == 0 {
			break
		}
		sum0 += float64(t) * float64(hist[t])
		m0 := sum0 / float64(w0)
		m1 := (sum - sum0) / float64(w1)
		between := float64(w0) * float64(w1) * (m0 - m1) * (m0 - m1)
		if between > bestVar {
			bestVar = between
			bestT = t
		}
	}

	// The encoder prints pixels with Y < threshold (strict), so the class
	// boundary value itself must be included: return bestT+1.
	bestT++
	if bestT < 140 {
		return 140
	}
	if bestT > 220 {
		return 220
	}
	return uint8(bestT)
}

// ImageToRasterESCPos decodes PNG/JPEG bytes, downscales them to the
// print-head width for the given paper size, and encodes ESC/POS raster
// commands. threshold 0 selects an automatic per-image Otsu cutoff;
// paperSize "" or an unknown value defaults to 80mm. density selects the
// head-heating preset (DensityNormal leaves the printer untouched).
func ImageToRasterESCPos(data []byte, threshold uint8, paperSize string, density PrintDensity) ([]byte, error) {
	gray, err := decodeImageToGray(data)
	if err != nil {
		return nil, err
	}
	gray = downscaleToWidth(gray, paperSizeToHeadWidth(paperSize))
	if threshold == 0 {
		threshold = otsuThreshold(gray)
	}
	threshold = density.scaledThreshold(threshold)
	return EncodeRasterESCPos(gray, threshold, density)
}

// Printable width references (203 dpi thermal heads):
//
//	80mm paper ≈ 576 dots printable (72mm)
//	58mm paper ≈ 384 dots printable (48mm)
