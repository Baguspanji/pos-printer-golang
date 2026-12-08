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

// EncodeRasterESCPos converts a grayscale image into ESC/POS raster commands
// (GS v 0) in column-chunks of at most 255 rows each, so arbitrary heights
// work in a single job. Bits are MSB-first per byte; a set bit prints a dot.
// threshold is a luminance cutoff (0..255): pixels darker than it print.
func EncodeRasterESCPos(img *image.Gray, threshold uint8) ([]byte, error) {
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

	bytesPerRow := (width + 7) / 8
	var out []byte

	// ESC @ — initialise printer.
	out = append(out, escByte, '@')

	const maxChunkRows = 255
	for start := 0; start < height; start += maxChunkRows {
		rows := height - start
		if rows > maxChunkRows {
			rows = maxChunkRows
		}

		// GS v 0 m xL xH yL yH d1..dk
		// m=0 (normal mode), x = bytes per row, y = rows in this chunk.
		out = append(out, gsByte, 'v', '0', 0x00)
		out = append(out, byte(bytesPerRow&0xFF), byte((bytesPerRow>>8)&0xFF))
		out = append(out, byte(rows&0xFF), byte((rows>>8)&0xFF))

		for y := start; y < start+rows; y++ {
			for col := 0; col < bytesPerRow; col++ {
				var bits byte
				for bit := 0; bit < 8; bit++ {
					x := col*8 + bit
					if x >= width {
						break
					}
					if img.GrayAt(x, y).Y < threshold {
						bits |= 1 << (7 - uint(bit))
					}
				}
				out = append(out, bits)
			}
		}
	}

	// ESC d 3 — feed a few lines so the last row clears the cutter.
	out = append(out, escByte, 'd', 3)
	// ESC i — full cut.
	out = append(out, escByte, 'i')

	return out, nil
}

// defaultThreshold is the luminance cutoff used when the client does not
// send one. 180 (instead of mid-gray 128) keeps anti-aliased glyph cores
// solid after box-average downscaling from a 2x capture.
const defaultThreshold = 180

// ImageToRasterESCPos decodes PNG/JPEG bytes, downscales them to the
// print-head width for the given paper size, and encodes ESC/POS raster
// commands. threshold 0 defaults to defaultThreshold; paperSize "" or an
// unknown value defaults to 80mm.
func ImageToRasterESCPos(data []byte, threshold uint8, paperSize string) ([]byte, error) {
	if threshold == 0 {
		threshold = defaultThreshold
	}
	gray, err := decodeImageToGray(data)
	if err != nil {
		return nil, err
	}
	gray = downscaleToWidth(gray, paperSizeToHeadWidth(paperSize))
	return EncodeRasterESCPos(gray, threshold)
}

// Printable width references (203 dpi thermal heads):
//
//	80mm paper ≈ 576 dots printable (72mm)
//	58mm paper ≈ 384 dots printable (48mm)
