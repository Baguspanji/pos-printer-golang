package posprinter

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func mustEncode(t *testing.T, img *image.Gray, threshold uint8) []byte {
	t.Helper()
	out, err := EncodeRasterESCPos(img, threshold)
	if err != nil {
		t.Fatalf("EncodeRasterESCPos: unexpected error: %v", err)
	}
	return out
}

func TestEncodeRasterSingleDot(t *testing.T) {
	// 8x1 image, first pixel black, rest white.
	img := image.NewGray(image.Rect(0, 0, 8, 1))
	for x := 0; x < 8; x++ {
		img.SetGray(x, 0, color.Gray{Y: 255})
	}
	img.SetGray(0, 0, color.Gray{Y: 0})

	out := mustEncode(t, img, 128)

	// ESC @ | GS v 0 0 xL=1 xH=0 yL=1 yH=0 | 0x80 | ESC d 3 | ESC i
	want := []byte{0x1B, '@', 0x1D, 'v', '0', 0x00, 0x01, 0x00, 0x01, 0x00, 0x80, 0x1B, 'd', 0x03, 0x1B, 'i'}
	if !bytes.Equal(out, want) {
		t.Fatalf("got  %v\nwant %v", out, want)
	}
}

func TestEncodeRasterChunking(t *testing.T) {
	// 1x300 all-white image → two GS v 0 chunks (255 + 45 rows).
	img := image.NewGray(image.Rect(0, 0, 1, 300))
	for y := 0; y < 300; y++ {
		img.SetGray(0, y, color.Gray{Y: 255})
	}

	out := mustEncode(t, img, 128)

	// Count GS v 0 headers.
	count := 0
	for i := 0; i+3 < len(out); i++ {
		if out[i] == 0x1D && out[i+1] == 'v' && out[i+2] == '0' {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("expected 2 raster chunks, got %d (len=%d)", count, len(out))
	}
}

func TestEncodeRasterRejectsTooWide(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, maxRasterWidth+1, 1))
	if _, err := EncodeRasterESCPos(img, 128); err == nil {
		t.Fatal("expected error for width > maxRasterWidth, got nil")
	}
}

func TestEncodeRasterRejectsTooTall(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 8, maxRasterHeight+1))
	if _, err := EncodeRasterESCPos(img, 128); err == nil {
		t.Fatal("expected error for height > maxRasterHeight, got nil")
	}
}

func TestImageToRasterESCPosFromPNG(t *testing.T) {
	// Build a tiny PNG in memory: 16x2, left half black.
	img := image.NewRGBA(image.Rect(0, 0, 16, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 16; x++ {
			c := color.RGBA{255, 255, 255, 255}
			if x < 8 {
				c = color.RGBA{0, 0, 0, 255}
			}
			img.Set(x, y, c)
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}

	out, err := ImageToRasterESCPos(buf.Bytes(), 128, "80mm")
	if err != nil {
		t.Fatalf("ImageToRasterESCPos: %v", err)
	}

	// Header: ESC @ + GS v 0 0, bytesPerRow=2, rows=2.
	wantPrefix := []byte{0x1B, '@', 0x1D, 'v', '0', 0x00, 0x02, 0x00, 0x02, 0x00}
	if !bytes.HasPrefix(out, wantPrefix) {
		t.Fatalf("bad prefix: got %v want %v", out[:len(wantPrefix)], wantPrefix)
	}
	// First data row: 0xFF 0x00 (left byte fully black, right byte white).
	dataStart := 2 + 8
	if out[dataStart] != 0xFF || out[dataStart+1] != 0x00 {
		t.Fatalf("first row bits: got %02x %02x, want ff 00", out[dataStart], out[dataStart+1])
	}
	// Ends with feed + cut.
	wantSuffix := []byte{0x1B, 'd', 0x03, 0x1B, 'i'}
	if !bytes.HasSuffix(out, wantSuffix) {
		t.Fatalf("bad suffix: got %v want %v", out[len(out)-5:], wantSuffix)
	}
}

func TestDownscaleToWidthBoxAverage(t *testing.T) {
	// 4x1 source: black, white, black, white → downscale to 2 wide:
	// each output pixel averages a 2x1 block: (0+255)/2=127, (0+255)/2=127.
	src := image.NewGray(image.Rect(0, 0, 4, 1))
	vals := []uint8{0, 255, 0, 255}
	for x, v := range vals {
		src.SetGray(x, 0, color.Gray{Y: v})
	}

	dst := downscaleToWidth(src, 2)
	if got := dst.Bounds().Dx(); got != 2 {
		t.Fatalf("width: got %d, want 2", got)
	}
	for x := 0; x < 2; x++ {
		if got := dst.GrayAt(x, 0).Y; got != 127 {
			t.Fatalf("pixel %d: got %d, want 127 (box average)", x, got)
		}
	}

	// Already at/below target width → unchanged.
	same := downscaleToWidth(src, 4)
	if same != src {
		t.Fatal("downscale to same width should return source unchanged")
	}
}

func TestImageToRasterDownscales2xCapture58mm(t *testing.T) {
	// Simulate a scale-2 capture of a 384-wide template: 768x2, left half black.
	img := image.NewRGBA(image.Rect(0, 0, 768, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 768; x++ {
			c := color.RGBA{255, 255, 255, 255}
			if x < 384 {
				c = color.RGBA{0, 0, 0, 255}
			}
			img.Set(x, y, c)
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}

	out, err := ImageToRasterESCPos(buf.Bytes(), 0, "58mm")
	if err != nil {
		t.Fatalf("ImageToRasterESCPos: %v", err)
	}

	// 384 dots = 48 bytes/row. Height scales with width: 2 rows -> 1 row.
	// Header: ESC @ + GS v 0 0 xL=48 xH=0 yL=1 yH=0.
	wantPrefix := []byte{0x1B, '@', 0x1D, 'v', '0', 0x00, 48, 0x00, 0x01, 0x00}
	if !bytes.HasPrefix(out, wantPrefix) {
		t.Fatalf("bad prefix: got %v want %v", out[:10], wantPrefix)
	}
	// Left half of the 768px source is black -> left half of the 384-dot
	// output (bytes 0..23) is black; byte 24 (dot 192) is the first white byte.
	dataStart := 2 + 8
	if out[dataStart] != 0xFF || out[dataStart+23] != 0xFF || out[dataStart+24] != 0x00 {
		t.Fatalf("expected black/white boundary at byte 24, got %02x %02x %02x",
			out[dataStart], out[dataStart+23], out[dataStart+24])
	}
}

func TestImageToRasterRejectsGarbage(t *testing.T) {
	if _, err := ImageToRasterESCPos([]byte("not an image"), 128, "58mm"); err == nil {
		t.Fatal("expected error for garbage input, got nil")
	}
}
